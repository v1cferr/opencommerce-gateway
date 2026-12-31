package bench

import (
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

const answers = `
case: OCB-BR-HW-001
strategy: G
system: a person with a browser
human_minutes: 25
interventions: 0
cost_usd: "0.05"
offers:
  - {url: "https://www.loja.example/p", title: Mouse, item_price: "389.99", shipping: "10.00", in_stock: true}
  - {url: "https://b.example/p", item_price: "400.00"}
`

func TestReadAnswers(t *testing.T) {
	c := Case{ID: "OCB-BR-HW-001", Version: 3, Split: Development}
	r, err := ReadAnswers(strings.NewReader(answers), c, []Truth{{URL: "https://www.loja.example/p", Match: true, Price: minor("389.99"), Shipping: minor("10.00")}})
	if err != nil {
		t.Fatal(err)
	}
	p := r.Answers[0].Output.Pick
	if r.Strategy != "G" || r.CaseVersion != 3 || p.Total == nil || p.Total.AmountMinor != 39999 || p.Offer.Merchant.Name != "www.loja.example" ||
		p.Offer.Stock.Value == nil || *p.Offer.Stock.Value != commerce.StockInStock {
		t.Errorf("%+v", r)
	}
	if o := r.Answers[0].Output.Alternatives[0]; o.Total != nil || o.Offer.Stock.Value != nil {
		t.Errorf("what nobody said is stated: %+v", o)
	}
	if *r.Effort.HumanMinutes != 25 || *r.Effort.Interventions != 0 || r.Effort.CostMicroUSD != 50000 {
		t.Errorf("%+v", r.Effort)
	}
	if r.Metrics.Success != (Share{1, 1}) {
		t.Errorf("%+v", r.Metrics)
	}
	for name, edit := range map[string][2]string{
		"another case":           {"HW-001", "HW-002"},
		"a strategy we run":      {"strategy: G", "strategy: A"},
		"an unknown strategy":    {"strategy: G", "strategy: Z"},
		"nobody's name":          {"system: a person with a browser", "system: ''"},
		"a price that is not":    {`"400.00"`, `"cheap"`},
		"a misspelled field":     {"human_minutes", "minutes"},
		"time that was not told": {"human_minutes: 25\n", ""},
		"a page that is not one": {"https://b.example/p", "b.example"},
	} {
		if _, err := ReadAnswers(strings.NewReader(strings.Replace(answers, edit[0], edit[1], 1)), c, nil); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// The template is not an answer until somebody fills it in.
	if _, err := ReadAnswers(strings.NewReader(AnswersTemplate(c, "G")), c, nil); err == nil {
		t.Error("an empty template was accepted")
	}
}
