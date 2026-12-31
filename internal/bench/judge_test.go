package bench

import (
	"bytes"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// An answer is judged by what the case asks for, not by what it chose to say.
func TestARecordedAnswerMeetsTheCase(t *testing.T) {
	yes, no := true, false
	truth := func(stock *bool) []Truth {
		return []Truth{{URL: "https://loja.example/p", Match: true, Price: minor("280.00"), Shipping: minor("15.00"), InStock: stock}}
	}
	delivered := Case{ID: "OCB-BR-HW-001", Version: 1, Queries: []Query{{Name: "q", RecommendInput: service.RecommendInput{PriceBasis: service.BasisDelivered, MaxPrice: "300.00"}}}}
	for _, tc := range []struct {
		name, offer string
		truth       []Truth
		want        Share
	}{
		{"all that was asked for", `item_price: "280.00", shipping: "15.00", in_stock: true`, truth(&yes), Share{1, 1}},
		{"no delivery", `item_price: "280.00", in_stock: true`, truth(&yes), Share{0, 1}},
		{"no stock", `item_price: "280.00", shipping: "15.00"`, truth(&yes), Share{0, 1}},
		{"sold out, and says so", `item_price: "280.00", shipping: "15.00", in_stock: false`, truth(&no), Share{0, 1}},
		{"over the budget with delivery", `item_price: "290.00", shipping: "15.00", in_stock: true`,
			[]Truth{{URL: "https://loja.example/p", Match: true, Price: minor("290.00"), Shipping: minor("15.00"), InStock: &yes}}, Share{0, 1}},
	} {
		in := "case: OCB-BR-HW-001\nstrategy: G\nsystem: somebody\nhuman_minutes: 5\noffers:\n  - {url: 'https://loja.example/p', " + tc.offer + "}\n"
		r, err := ReadAnswers(strings.NewReader(in), delivered, tc.truth)
		if err != nil {
			t.Fatal(err)
		}
		if r.Metrics.Success != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, r.Metrics.Success, tc.want)
		}
	}
}

// Recommending a page that nobody judged is not saying nothing.
func TestAnUnjudgedPickIsNotAnAbstention(t *testing.T) {
	a := Answer{Truth: []Truth{{URL: "https://a.example/p"}}, Output: service.RecommendOutput{
		Pick: &service.Choice{Offer: commerce.Offer{URL: "https://b.example/p"}}}}
	if m := measure([]Answer{a}); m.Abstained != (Share{}) {
		t.Errorf("%+v", m.Abstained)
	}
	a.Output.Pick = nil
	if m := measure([]Answer{a}); m.Abstained != (Share{1, 1}) {
		t.Errorf("%+v", m.Abstained)
	}
}

func TestWhatWasNotMeasuredIsNotZero(t *testing.T) {
	r, err := ReadAnswers(strings.NewReader("case: X\nstrategy: G\nsystem: somebody\nhuman_minutes: 5\n"), Case{ID: "X"}, []Truth{{URL: "https://a.example/p"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range others {
		switch m.name {
		case "time per query, p50", "time per query, p95", "requests", "cost", "cost per successful task":
			if got := m.v(r); got != "not measured" {
				t.Errorf("%s: %s", m.name, got)
			}
		}
	}
	var b bytes.Buffer
	if err := Report(&b, Case{ID: "X"}, r); err != nil || strings.Contains(b.String(), "0.0 ms") || strings.Contains(b.String(), "MiB") || strings.Contains(b.String(), "requests") {
		t.Errorf("%v\n%s", err, b.String())
	}
}
