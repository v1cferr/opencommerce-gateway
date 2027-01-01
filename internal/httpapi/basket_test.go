package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// shelf is a shop that has everything of the example, but cream only in a
// carton. It does not say what delivery costs.
func shelf() fakeSearch {
	var res federation.Result
	for id, p := range map[string]struct {
		title string
		price int64
	}{
		"1": {"Leite Condensado Aurora Lata 395g", 790},
		"2": {"Creme de Leite Aurora Caixinha 200g", 350},
		"3": {"Suco Concentrado de Maracujá Vale 500ml", 1290},
		"4": {"Leite Condensado Serra", 500}, // how much?
	} {
		o := searchOffer("lomadee", "lomadee:"+id, p.price, commerce.StockInStock)
		title := commerce.Known(commerce.StatusVerified, p.title, "e1")
		o.Title = &title
		res.Offers = append(res.Offers, o)
	}
	res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK, Offers: 4}}
	return fakeSearch{res: res}
}

func exampleList(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../examples/mcp-client/basket.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// honors checks a document against a schema of the REST contract.
func honors(t *testing.T, component, doc string) error {
	t.Helper()
	s, err := api.CompileOpenAPIV1(component)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		t.Fatalf("%v in %s", err, doc)
	}
	return s.Validate(v)
}

func TestPlanBasketHonorsContract(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(shelf()))
	list := exampleList(t)
	if err := honors(t, "BasketInput", list); err != nil {
		t.Errorf("the contract refuses the example: %v", err)
	}
	plan := func(list string) (out service.BasketOutput) {
		rec, body := post(h, "/v1/baskets/plan", list)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, body)
		}
		if err := honors(t, "BasketOutput", body); err != nil {
			t.Errorf("the contract refuses the answer: %v\n%s", err, body)
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// Nobody knows the fees, so there is no total, and the answer says why.
	// Cream in a carton waits for the person.
	out := plan(list)
	if out.Best != nil || len(out.Markets) != 1 || out.Markets[0].Total != nil || len(out.Markets[0].Problems) != 2 || !slices.Contains(out.Caveats, service.CaveatTerms) {
		t.Errorf("%+v, %+v, %q", out.Best, out.Markets, out.Caveats)
	}
	if !slices.Equal(out.Markets[0].Missing, []int{1}) || out.Markets[0].Substitutes || len(out.ToApprove) != 1 || out.ToApprove[0].Need != "creme de leite" {
		t.Errorf("%+v, %+v", out.Markets[0], out.ToApprove)
	}
	if len(out.ToCheck) != 1 || len(out.Amounts) != 1 || out.Approval != service.Approval {
		t.Errorf("%+v, %+v, %q", out.ToCheck, out.Amounts, out.Approval)
	}
	out = plan(strings.Replace(list, `"why"`, `"approved": true, "why"`, 1))
	if len(out.Markets) != 1 || len(out.Markets[0].Missing) > 0 || !out.Markets[0].Substitutes || len(out.ToApprove) > 0 {
		t.Errorf("%+v, %+v", out.Markets, out.ToApprove)
	}
}

type freeDelivery struct{}

func (freeDelivery) Terms(context.Context, string, commerce.CEP) (basket.Terms, error) {
	zero, _ := commerce.New(0, commerce.BRL)
	return basket.Terms{DeliveryFee: &zero, ServiceFee: &zero}, nil
}

// With the fees there is a total, also for what the person has yet to accept.
func TestPlanBasketWithATotalHonorsContract(t *testing.T) {
	svc := svcFor(shelf())
	svc.Terms = freeDelivery{}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svc)
	_, body := post(h, "/v1/baskets/plan", exampleList(t))
	if err := honors(t, "BasketOutput", body); err != nil {
		t.Errorf("the contract refuses the answer: %v\n%s", err, body)
	}
	var out service.BasketOutput
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if out.Best == nil || out.Best.Total.AmountMinor != 2080 || out.IfApproved == nil || out.IfApproved.Total.AmountMinor != 2780 {
		t.Errorf("%+v, %+v", out.Best, out.IfApproved)
	}
}

// The contract and the gateway both refuse these.
func TestPlanBasketRefuses(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(shelf()))
	need := func(s string) string { return `{"needs":[{"name":"leite","query":"leite","amount":"1 l"` + s + `}]}` }
	var many []string
	for i := range 15 {
		many = append(many, fmt.Sprintf(`{"name":"leite %d","query":"leite","amount":"1 l"}`, i))
	}
	for name, list := range map[string]string{
		"nothing":               `{"needs":[]}`,
		"no list":               `{}`,
		"too many things":       `{"needs":[` + strings.Join(many, ",") + `]}`,
		"too many markets":      `{"max_markets":4,` + need("")[1:],
		"an unknown field":      need(`,"buy":true`),
		"no amount":             `{"needs":[{"name":"leite","query":"leite"}]}`,
		"a long name":           `{"needs":[{"name":"` + strings.Repeat("a", 101) + `","query":"leite","amount":"1 l"}]}`,
		"a long query":          `{"needs":[{"name":"leite","query":"` + strings.Repeat("a", 201) + `","amount":"1 l"}]}`,
		"many words to avoid":   need(`,"not":[` + strings.Repeat(`"a",`, 30) + `"a"]`),
		"many substitutes":      need(`,"substitutes":[` + strings.Repeat(`{"why":"x","query":"leite","amount":"1 l"},`, 5) + `{"why":"x","query":"leite","amount":"1 l"}]`),
		"a substitute for what": need(`,"substitutes":[{"query":"leite","amount":"1 l"}]`),
		"a spoon of what":       need(`,"recipe":{"count":2,"measure":"colher de sopa"}`),
		"a CEP":                 `{"cep":"123",` + need("")[1:],
	} {
		if honors(t, "BasketInput", list) == nil {
			t.Errorf("%s: the contract allows it", name)
		}
		if rec, body := post(h, "/v1/baskets/plan", list); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, body)
		}
	}
}
