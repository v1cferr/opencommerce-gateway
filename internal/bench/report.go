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
	p("%s, %s (%s, %s)", c.ID, r.Mode, r.Extractor, r.Revision)
	p("%s\n", c.Title)
	for _, v := range r.Verdicts {
		mark := "PASS"
		if !v.Pass {
			mark = "FAIL"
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
	m := r.Metrics
	share := func(name string, s Share) {
		if s.Of > 0 {
			p("  %-28s %d of %d", name, s.Right, s.Of)
		}
	}
	p("\nMeasured")
	share("scenario steps", m.Scenarios)
	share("sources that answered", m.SourcesAnswered)
	if m.Scenarios.Of > 0 {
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
	p("  %-28s p50 %.1f ms, p95 %.1f ms", "time per query", m.LatencyP50, m.LatencyP95)
	if m.FirstUseful != nil {
		p("  %-28s %.1f ms", "first useful answer", *m.FirstUseful)
	}
	p("  %-28s %d (paid: %d)", "requests", r.Requests, m.PaidRequests)
	p("  %-28s %.1f MiB of heap, %.2f s of CPU", "resources", m.HeapMiB, m.CPUSeconds)
	// Stores write the titles: keep them from driving the terminal.
	_, err := io.WriteString(w, strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, b.String()))
	return err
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
