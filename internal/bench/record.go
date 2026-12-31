package bench

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// recorded is what a person writes down about a strategy that this program
// does not run.
type recorded struct {
	Case          string    `yaml:"case"`
	Strategy      string    `yaml:"strategy"`
	System        string    `yaml:"system"`
	At            time.Time `yaml:"at"`
	HumanMinutes  *float64  `yaml:"human_minutes"`
	Interventions *int      `yaml:"interventions"`
	CostUSD       string    `yaml:"cost_usd"`
	Offers        []struct {
		URL       string `yaml:"url"`
		Title     string `yaml:"title"`
		ItemPrice string `yaml:"item_price"`
		Shipping  string `yaml:"shipping"`
		InStock   *bool  `yaml:"in_stock"`
	} `yaml:"offers"`
	Notes string `yaml:"notes"`
}

// AnswersTemplate is an empty file for ReadAnswers.
func AnswersTemplate(c Case, strategy string) string {
	return fmt.Sprintf(`# %s
# %s
# Best offer first. Leave out what the page did not say: do not guess.
case: %s
strategy: %s
system: ""          # who or what answered, with its version
at:                 # 2027-01-31T15:04:05-03:00
human_minutes:      # of your attention, by the clock
interventions:      # times you had to correct it or do a step for it
cost_usd: "0"       # paid for this answer
offers: []
#  - url: https://...
#    title: ...
#    item_price: "389.99"
#    shipping: "15.00"
#    in_stock: true
notes: ""
`, c.Title, strings.ReplaceAll(c.Request, "\n", " "), c.ID, strategy)
}

// ReadAnswers turns what a person wrote down into a result like the others.
// No offers is an answer too: nothing was found.
func ReadAnswers(r io.Reader, c Case, truth []Truth) (Result, error) {
	var in recorded
	d := yaml.NewDecoder(r)
	d.KnownFields(true)
	if err := d.Decode(&in); err != nil {
		return Result{}, fmt.Errorf("bench: answers: %w", err)
	}
	fail := func(f string, a ...any) (Result, error) { return Result{}, fmt.Errorf("bench: answers: "+f, a...) }
	switch {
	case c.Basket != nil:
		return fail("a basket cannot be recorded by hand yet")
	case in.Case != c.ID:
		return fail("they are for %q, not %s", in.Case, c.ID)
	case !Recorded(in.Strategy):
		return fail("strategy %q is not one that is recorded by hand", in.Strategy)
	case strings.TrimSpace(in.System) == "" || in.HumanMinutes == nil || *in.HumanMinutes < 0:
		return fail("system and human_minutes are needed")
	}
	res := newResult(c, "recorded")
	res.Strategy, res.System, res.Extractor, res.Revision = in.Strategy, in.System, "", ""
	if !in.At.IsZero() {
		res.StartedAt = in.At.UTC()
	}
	res.Effort = Effort{HumanMinutes: in.HumanMinutes, Interventions: in.Interventions}
	res.Effort.CostUnknown = in.CostUSD == ""
	if in.CostUSD != "" {
		usd, err := ParseMicroUSD(in.CostUSD)
		if err != nil {
			return fail("%w", err)
		}
		res.Effort.CostMicroUSD = usd
	}
	// It is judged by what the case asks for, like the first query.
	a := Answer{Query: "recorded", Truth: truth, Output: service.RecommendOutput{PriceBasis: service.BasisItem}}
	if len(c.Queries) > 0 {
		a.MaxPrice, a.Output.PriceBasis = c.Queries[0].MaxPrice, cmp.Or(c.Queries[0].PriceBasis, service.BasisItem)
	}
	for i, o := range in.Offers {
		ch, err := choiceOf(o.URL, o.Title, o.ItemPrice, o.Shipping, o.InStock)
		if err != nil {
			return fail("offer %d: %w", i+1, err)
		}
		if i == 0 {
			a.Output.Pick = &ch
		} else {
			a.Output.Alternatives = append(a.Output.Alternatives, ch)
		}
	}
	res.Answers = []Answer{a}
	res.finish()
	return res, nil
}

func choiceOf(page, title, price, shipping string, inStock *bool) (service.Choice, error) {
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return service.Choice{}, errors.New("url must be the https address of a page")
	}
	item, err := commerce.Parse(price, commerce.BRL)
	if err != nil {
		return service.Choice{}, fmt.Errorf("item_price: %w", err)
	}
	// Reported by somebody, with no page kept to check it against.
	ch := service.Choice{Price: item, Offer: commerce.Offer{URL: page, Merchant: commerce.Merchant{Name: u.Host, Domain: u.Host},
		ListPrice: commerce.Known(commerce.StatusInferred, item), PixPrice: commerce.Unknown[commerce.Money](), Stock: commerce.Unknown[commerce.StockState]()}}
	if title != "" {
		t := commerce.Known(commerce.StatusInferred, title)
		ch.Offer.Title = &t
	}
	if inStock != nil {
		s := commerce.StockOutOfStock
		if *inStock {
			s = commerce.StockInStock
		}
		ch.Offer.Stock = commerce.Known(commerce.StatusInferred, s)
	}
	if shipping != "" {
		cost, err := commerce.Parse(shipping, commerce.BRL)
		if err != nil {
			return ch, fmt.Errorf("shipping: %w", err)
		}
		total, err := item.Add(cost)
		if err != nil {
			return ch, err
		}
		ch.Total, ch.Shipping = &total, &commerce.ShippingQuote{Cost: commerce.Known(commerce.StatusInferred, cost)}
		ch.Offer.Shipping = []commerce.ShippingQuote{*ch.Shipping}
	}
	return ch, nil
}

// ParseMicroUSD reads dollars with up to six decimals, exactly.
func ParseMicroUSD(s string) (int64, error) {
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 6 || len(whole) > 9 {
		return 0, fmt.Errorf("%q is not an amount in dollars", s)
	}
	var v int64
	digits := whole + frac + strings.Repeat("0", 6-len(frac))
	if whole == "" {
		return 0, fmt.Errorf("%q is not an amount in dollars", s)
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%q is not an amount in dollars", s)
		}
		v = v*10 + int64(c-'0')
	}
	return v, nil
}
