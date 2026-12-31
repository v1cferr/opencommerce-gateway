package bench

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Report writes a run for a person to read.
func Report(w io.Writer, c Case, r Result) error {
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	p("%s, %s, strategy %s, %s (%s, %s)", c.ID, r.Split, r.Strategy, r.Mode, r.Extractor, r.Revision)
	p("%s\n", c.Title)
	for _, v := range r.Verdicts {
		mark := "PASS"
		if !v.Pass {
			mark = "FAIL"
		}
		if c.Basket != nil {
			p("%s  %s, day %d", mark, v.Scenario, v.Step)
			if !v.Pass {
				p("      plan   %s\n      wanted %s", v.GotPick, v.WantPick)
			}
			continue
		}
		p("%s  %s, day %d: alerts %v", mark, v.Scenario, v.Step, v.GotAlerts)
		if !v.Pass {
			p("      pick   %s\n      wanted %s, alerts %v", v.GotPick, v.WantPick, v.WantAlerts)
		}
	}
	if r.Mode != "deterministic" {
		for _, a := range r.Answers {
			p("Found by the gateway: %s", a.Query)
			for i, x := range shown(a.Output) {
				p("  %d. %s%s", i+1, line(x.Offer), uncertain(x))
			}
			for _, x := range a.Output.ToCheck {
				p("  to check (%s): %s", x.Code, line(x.Offer))
			}
			for _, s := range a.Output.Sources {
				if s.Offers == 0 {
					p("  %s: %s, no offers. %s", s.ProviderID, s.Outcome, s.Error)
				}
			}
			p("")
		}
		for _, g := range r.Given {
			if g.Offer != nil {
				p("Pointed to, not found: %s", line(*g.Offer))
			} else {
				p("Pointed to, not read: %s: %s", g.URL, g.Error)
			}
		}
	}
	for i, a := range c.Assumptions {
		if i == 0 {
			p("\nAssumed, and not confirmed by the person")
		}
		p("  %s", a)
	}
	if len(r.Criteria) > 0 {
		p("\nAcceptance")
		for _, a := range r.Criteria {
			p("  %-12s %s: %s", a.State, a.ID, a.Text)
		}
	}
	m := r.Metrics
	share := func(name string, s Share) {
		if s.Of > 0 {
			p("  %-28s %d of %d", name, s.Right, s.Of)
		}
	}
	p("\nMeasured")
	for _, s := range shares {
		share(s.name, s.of(m))
	}
	if m.Success.Of > 0 {
		p("  %-28s %d wrong, %d missed; cost of each task done: %s", "recommendations", m.FalsePositives, m.FalseNegatives, costPerSuccess(r))
	}
	if m.Scenarios.Of > 0 && c.Basket == nil {
		p("  %-28s %d right, %d false, %d missed, %d repeated", "alerts", m.AlertsRight, m.AlertsFalse, m.AlertsMissed, m.AlertsDuplicate)
	}
	for _, q := range c.Queries {
		m := r.ByQuery[q.Name]
		if m.PrecisionAt1.N+m.Abstained.Of == 0 {
			continue
		}
		p("  %s", q.Name)
		if m.PrecisionAt1.N > 0 {
			p("    P@1 %.2f  P@5 %.2f  R@5 %.2f  nDCG@5 %.2f over %d answers; entity F1 %.2f", m.PrecisionAt1.Value, m.PrecisionAt5.Value, m.RecallAt5.Value, m.NDCGAt5.Value, m.PrecisionAt1.N, m.EntityF1)
		}
		p("    right: price %d/%d, stock %d/%d, shipping %d/%d, total %d/%d, instalments %d/%d, said nothing when it should %d/%d",
			m.Price.Right, m.Price.Of, m.Stock.Right, m.Stock.Of, m.Shipping.Right, m.Shipping.Of, m.Total.Right, m.Total.Of,
			m.Instalments.Right, m.Instalments.Of, m.Abstained.Right, m.Abstained.Of)
	}
	if !Recorded(r.Strategy) {
		if r.Inference != nil && r.Inference.Replayed > 0 {
			p("  %-28s not measured: %d of %d answers of the model were kept ones", "time per query", r.Inference.Replayed, r.Inference.Calls)
		} else {
			p("  %-28s p50 %.1f ms, p95 %.1f ms", "time per query", m.LatencyP50, m.LatencyP95)
			if m.FirstUseful != nil {
				p("  %-28s %.1f ms", "first useful answer", *m.FirstUseful)
			}
		}
		p("  %-28s %d (paid: %d)", "requests", r.Requests, m.PaidRequests)
		p("  %-28s %.1f MiB of heap, %.2f s of CPU", "resources", m.HeapMiB, m.CPUSeconds)
	}
	if u := r.Inference; u != nil {
		p("  %-28s %s, effort %s: %d questions, %d tokens in and %d out, %s", "inference", u.Model, u.Effort, u.Calls,
			u.Tokens.Input+u.Tokens.CacheWrite+u.Tokens.CacheRead, u.Tokens.Output, usd(u.CostMicroUSD))
	}
	// Stores write the titles: keep them from driving the terminal.
	_, err := io.WriteString(w, printable(b.String()))
	return err
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

func line(o commerce.Offer) string {
	var parts []string
	add := func(name string, f commerce.Field[commerce.Money]) {
		if f.Value != nil {
			parts = append(parts, name+" "+f.Value.String())
		}
	}
	add("Pix", o.PixPrice)
	add("card", o.ListPrice)
	if p := o.Installments.Value; p != nil {
		parts = append(parts, fmt.Sprintf("%dx %s = %s", p.Count, p.Installment, p.Total))
	}
	for _, q := range o.Shipping {
		add("delivery", q.Cost)
	}
	if len(o.Shipping) == 0 {
		parts = append(parts, "delivery not stated")
	}
	if o.Stock.Value != nil {
		parts = append(parts, string(*o.Stock.Value))
	}
	if o.WarrantyMonths != nil && o.WarrantyMonths.Value != nil {
		parts = append(parts, fmt.Sprintf("%d months of warranty", *o.WarrantyMonths.Value))
	}
	title := o.URL
	if o.Title != nil && o.Title.Value != nil {
		title = *o.Title.Value
	}
	return fmt.Sprintf("%s [%s] %s\n       %s, read %s", title, o.Merchant.Name, o.URL, strings.Join(parts, "; "), o.ObservedAt.Format("2006-01-02 15:04 MST"))
}

func uncertain(c service.Choice) string {
	if len(c.Uncertain) == 0 {
		return ""
	}
	return "\n       uncertain: " + strings.Join(c.Uncertain, "; ")
}

// List writes the cases as a table.
func List(w io.Writer, cs []Case) error {
	rows := [][]string{{"Case", "Status", "Split", "Domain", "Category", "Scenarios", "Title"}}
	for _, c := range cs {
		n, split := "-", "-"
		if c.Ready() {
			n, split = fmt.Sprint(len(c.Scenarios)), c.Split
		}
		rows = append(rows, []string{c.ID, c.Status, split, c.Domain, c.Category, n, c.Title})
	}
	_, err := io.WriteString(w, table(rows))
	return err
}

// ListStrategies writes the ways to meet a need that can be compared.
func ListStrategies(w io.Writer) error {
	rows := [][]string{{"Strategy", "What", "Answers", "State"}}
	for _, s := range Strategies {
		how := "recorded"
		if s.Runs {
			how = "run here"
		}
		rows = append(rows, []string{s.ID, s.Name, how, s.Note})
	}
	_, err := io.WriteString(w, table(rows))
	return err
}

// Markdown writes the results of one case, side by side, with what a person
// said about them. It has no titles or addresses of real stores.
func Markdown(w io.Writer, c Case, rs []Result, h Human) error {
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	p("# %s: %s\n", c.ID, c.Title)
	p("> %s\n", strings.TrimSpace(c.Request))
	if len(c.Assumptions) > 0 {
		p("Assumed, and not confirmed by the person:\n")
		for _, a := range c.Assumptions {
			p("- %s", a)
		}
		p("")
	}
	p("## Runs\n")
	rows := [][]string{{"Run", "Strategy", "Mode", "Split", "Case version", "At", "Revision"}}
	for i, r := range rs {
		what := r.System
		for _, s := range Strategies {
			if s.ID == r.Strategy {
				what = strings.TrimSuffix(s.ID+", "+s.Name+": "+r.System, ": ")
			}
		}
		rows = append(rows, []string{fmt.Sprint(i + 1), cell(what), r.Mode, r.Split, fmt.Sprint(r.CaseVersion), r.StartedAt.Format("2006-01-02 15:04 MST"), cell(r.Revision)})
	}
	b.WriteString(table(rows))
	p("\n## Acceptance\n")
	rows = [][]string{{"Criterion", "State", "What"}}
	state := map[string]string{}
	for i, r := range rs {
		for _, a := range r.Criteria {
			if state[a.ID] != "" {
				state[a.ID] += "; "
			}
			state[a.ID] += fmt.Sprintf("run %d: %s", i+1, a.State)
		}
	}
	for _, a := range c.Acceptance {
		s := state[a.ID]
		if s == "" {
			s = "not measured"
		}
		if a.Needs == "human" && h.Reviewed == 0 {
			s = "not judged by a person"
		} else if a.Needs != "" {
			s = "to be judged from the runs"
		}
		rows = append(rows, []string{a.ID, s, cell(a.Text)})
	}
	b.WriteString(table(rows))
	p("\n## Measured\n")
	p("In brackets, the 95%% confidence interval: what so few examples allow to say.\n")
	head := []string{"Measure"}
	for i := range rs {
		head = append(head, fmt.Sprintf("Run %d", i+1))
	}
	rows = [][]string{head}
	add := func(name string, v func(Result) string) {
		row := []string{name}
		for _, r := range rs {
			row = append(row, v(r))
		}
		rows = append(rows, row)
	}
	for _, s := range shares {
		add(s.name, func(r Result) string { return s.of(r.Metrics).text() })
	}
	for _, m := range others {
		add(m.name, m.v)
	}
	b.WriteString(table(rows))
	p("\n## What a person said\n")
	if h.Reviewed == 0 {
		p("Nothing yet.")
	} else {
		p("%d of %d offers were judged, without knowing where each came from.\n", h.Reviewed, h.Of)
		rows = [][]string{{"Question", "Yes"}}
		for _, q := range questions {
			rows = append(rows, []string{strings.ReplaceAll(q, "_", " "), h.Overall[q].text()})
		}
		b.WriteString(table(rows))
	}
	_, err := io.WriteString(w, printable(b.String()))
	return err
}

// cell keeps text from ending its cell of a table.
func cell(s string) string { return strings.NewReplacer("|", "/", "\n", " ").Replace(s) }
