package bench

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// KnownFailures are the scenarios that fail today, by case.
type KnownFailures map[string][]string

// LoadKnownFailures reads known-failures.yaml, next to the folder of the
// cases. Without the file there are none.
func LoadKnownFailures(casesDir string) (KnownFailures, error) {
	k := KnownFailures{}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Clean(casesDir)), "known-failures.yaml")) //nolint:gosec // G304: the operator chooses the folder.
	if os.IsNotExist(err) {
		return k, nil
	}
	if err == nil {
		err = yaml.Unmarshal(b, &k)
	}
	if err != nil {
		return nil, fmt.Errorf("bench: known failures: %w", err)
	}
	return k, nil
}

// Check lists the scenarios of r that fail and were not known to, and those
// that were known to fail and pass now.
func (k KnownFailures) Check(r Result) (fresh, gone []string) {
	pass := map[string]bool{}
	var order []string
	for _, v := range r.Verdicts {
		was, seen := pass[v.Scenario]
		if !seen {
			order = append(order, v.Scenario)
		}
		pass[v.Scenario] = v.Pass && (was || !seen)
	}
	for _, name := range order {
		switch known := slices.Contains(k[r.Case], name); {
		case !pass[name] && !known:
			fresh = append(fresh, name)
		case pass[name] && known:
			gone = append(gone, name)
		}
	}
	return fresh, gone
}

// Interval is Wilson's 95% confidence interval of the share: what a count
// this small allows to say about the next ones.
func (s Share) Interval() (lo, hi float64) {
	if s.Of == 0 {
		return 0, 1
	}
	const z = 1.959964
	n, p := float64(s.Of), float64(s.Right)/float64(s.Of)
	mid, half := p+z*z/(2*n), z*math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
	return max((mid-half)/(1+z*z/n), 0), min((mid+half)/(1+z*z/n), 1)
}

// Diff is what changed between two results of one case.
type Diff struct {
	Old, New Result
	// Lost are the days of scenarios that passed and fail now. Won, the
	// opposite.
	Lost, Won []string
	// MoneySaved is how much less the best offer of New costs, on the basis
	// "delivered" or "item"; nil when one of them has none to compare. It is
	// less than zero when New costs more.
	MoneySaved *commerce.Money
	Basis      string
	// Judged: somebody checked that both offers are of the right product.
	Judged       bool
	MinutesSaved *float64
}

// Compare compares two results of the same case and right answers: before and
// after a change, or two strategies.
func Compare(old, fresh Result) (Diff, error) {
	d := Diff{Old: old, New: fresh}
	if old.Case != fresh.Case || old.CaseVersion != fresh.CaseVersion {
		return d, fmt.Errorf("bench: %s version %d and %s version %d do not have the same right answers", old.Case, old.CaseVersion, fresh.Case, fresh.CaseVersion)
	}
	was := map[string]bool{}
	day := func(v Verdict) string { return fmt.Sprintf("%s, day %d", v.Scenario, v.Step) }
	for _, v := range old.Verdicts {
		was[day(v)] = v.Pass
	}
	for _, v := range fresh.Verdicts {
		if before, ok := was[day(v)]; ok && before != v.Pass {
			if before {
				d.Lost = append(d.Lost, day(v))
			} else {
				d.Won = append(d.Won, day(v))
			}
		}
	}
	// In invented stores nothing is saved.
	if len(old.Answers) > 0 && len(fresh.Answers) > 0 && old.Mode != "deterministic" && fresh.Mode != "deterministic" {
		for _, basis := range []string{"delivered", "item"} {
			a, okA := best(old, basis)
			b, okB := best(fresh, basis)
			if a == nil || b == nil {
				continue
			}
			m := commerce.Money{AmountMinor: a.AmountMinor - b.AmountMinor, Currency: a.Currency}
			d.MoneySaved, d.Basis, d.Judged = &m, basis, okA && okB
			break
		}
	}
	if a, b := old.Effort.HumanMinutes, fresh.Effort.HumanMinutes; a != nil && b != nil {
		saved := *a - *b
		d.MinutesSaved = &saved
	}
	return d, nil
}

// best is the least that r found the product for, leaving out offers that are
// known to be of something else, and whether somebody judged that offer.
func best(r Result, basis string) (price *commerce.Money, judged bool) {
	for _, a := range r.Answers {
		for _, c := range shown(a.Output) {
			p := &c.Price
			if basis == "delivered" {
				p = c.Total
			}
			if p == nil {
				continue
			}
			i := slices.IndexFunc(a.Truth, func(t Truth) bool { return t.URL == c.Offer.URL })
			if i >= 0 && (!a.Truth[i].Match || a.Truth[i].Hidden) {
				continue
			}
			if price == nil || p.AmountMinor < price.AmountMinor {
				v := *p
				price, judged = &v, i >= 0
			}
		}
	}
	return price, judged
}

// Print writes the comparison for a person to read.
func (d Diff) Print(w io.Writer) error {
	name := func(r Result) string {
		return strings.TrimSpace(fmt.Sprintf("%s %s %.12s", r.Strategy, r.Mode, r.Revision))
	}
	rows := [][]string{{"Measure", name(d.Old), name(d.New)}}
	share := func(what string, of func(Metrics) Share) {
		a, b := of(d.Old.Metrics), of(d.New.Metrics)
		if a.Of+b.Of > 0 {
			rows = append(rows, []string{what, a.text(), b.text()})
		}
	}
	for _, s := range shares {
		share(s.name, s.of)
	}
	a, b := d.Old, d.New
	for _, x := range others {
		rows = append(rows, []string{x.name, x.v(a), x.v(b)})
	}
	out := table(rows)
	for _, l := range []struct {
		name string
		days []string
	}{{"Fails now", d.Lost}, {"Passes now", d.Won}} {
		for _, s := range l.days {
			out += fmt.Sprintf("\n%s: %s", l.name, s)
		}
	}
	if d.MoneySaved != nil {
		note := ""
		if !d.Judged {
			note = " (nobody judged that both are the right product)"
		}
		out += fmt.Sprintf("\nMoney saved, %s price: %s%s", d.Basis, d.MoneySaved, note)
	}
	if d.MinutesSaved != nil {
		out += fmt.Sprintf("\nMinutes of a person saved: %.0f", *d.MinutesSaved)
	}
	_, err := io.WriteString(w, printable(out)+"\n")
	return err
}

func (s Share) text() string {
	if s.Of == 0 {
		return "not measured"
	}
	lo, hi := s.Interval()
	return fmt.Sprintf("%d of %d (%.0f%% to %.0f%%)", s.Right, s.Of, 100*lo, 100*hi)
}

func usd(micro int64) string { return fmt.Sprintf("US$ %.4f", float64(micro)/1e6) }

func optional[T any](v *T, f string) string {
	if v == nil {
		return "not measured"
	}
	return fmt.Sprintf(f, *v)
}

// mistakes is n, when there was a truth to be mistaken about.
func (m Metrics) mistakes(n int) string {
	if m.Success.Of == 0 {
		return "not measured"
	}
	return fmt.Sprint(n)
}

// ran is what was measured while a strategy ran here. Of answers that were
// written down there is no such measure.
func ran(v func(Result) string) func(Result) string {
	return func(r Result) string {
		if Recorded(r.Strategy) {
			return "not measured"
		}
		return v(r)
	}
}

// ownTime is ran, for the time. Kept answers of a model come back at once, which
// says nothing about how long the model takes.
func ownTime(v func(Result) string) func(Result) string {
	return ran(func(r Result) string {
		if r.Inference != nil && r.Inference.Replayed > 0 {
			return "not measured"
		}
		return v(r)
	})
}

func costPerSuccess(r Result) string {
	if r.Metrics.Success.Of == 0 || r.Effort.CostUnknown {
		return "not measured"
	}
	if r.Metrics.Success.Right == 0 {
		return "no success"
	}
	return usd(r.Effort.CostMicroUSD / int64(r.Metrics.Success.Right))
}

// shares are the counts that a comparison and a report show.
var shares = []struct {
	name string
	of   func(Metrics) Share
}{
	{"scenario days", func(m Metrics) Share { return m.Scenarios }},
	{"tasks done", func(m Metrics) Share { return m.Success }},
	{"exact item recommended", func(m Metrics) Share { return m.ExactMatch }},
	{"rightly recommended nothing", func(m Metrics) Share { return m.Abstained }},
	{"suppliers found", func(m Metrics) Share { return m.SuppliersFound }},
	{"sources that answered", func(m Metrics) Share { return m.SourcesAnswered }},
	{"price right", func(m Metrics) Share { return m.Price }},
	{"stock right", func(m Metrics) Share { return m.Stock }},
	{"delivery right", func(m Metrics) Share { return m.Shipping }},
	{"delivered total right", func(m Metrics) Share { return m.Total }},
}

// others are the measures that are not counts out of a total.
var others = []struct {
	name string
	v    func(Result) string
}{
	{"wrong recommendations", func(r Result) string { return r.Metrics.mistakes(r.Metrics.FalsePositives) }},
	{"missed recommendations", func(r Result) string { return r.Metrics.mistakes(r.Metrics.FalseNegatives) }},
	{"time per query, p50", ownTime(func(r Result) string { return fmt.Sprintf("%.1f ms", r.Metrics.LatencyP50) })},
	{"time per query, p95", ownTime(func(r Result) string { return fmt.Sprintf("%.1f ms", r.Metrics.LatencyP95) })},
	{"requests", ran(func(r Result) string { return fmt.Sprint(r.Requests) })},
	{"cost", func(r Result) string {
		if r.Effort.CostUnknown {
			return "not measured"
		}
		return usd(r.Effort.CostMicroUSD)
	}},
	{"cost per successful task", costPerSuccess},
	{"minutes of a person", func(r Result) string { return optional(r.Effort.HumanMinutes, "%.0f") }},
	{"times a person stepped in", func(r Result) string { return optional(r.Effort.Interventions, "%d") }},
}

// table writes rows as a Markdown table with its columns aligned.
func table(rows [][]string) string {
	width := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			width[i] = max(width[i], len([]rune(c)))
		}
	}
	var b strings.Builder
	line := func(r []string) {
		for i, c := range r {
			b.WriteString("| " + c + strings.Repeat(" ", width[i]-len([]rune(c))) + " ")
		}
		b.WriteString("|\n")
	}
	line(rows[0])
	rule := make([]string, len(width))
	for i, n := range width {
		rule[i] = strings.Repeat("-", n)
	}
	line(rule)
	for _, r := range rows[1:] {
		line(r)
	}
	return b.String()
}
