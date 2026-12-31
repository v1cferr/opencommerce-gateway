package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

type marketTerms map[string]basket.Terms

func (t marketTerms) Terms(_ context.Context, market string, _ commerce.CEP) (basket.Terms, error) {
	x, ok := t[market]
	if !ok {
		return x, errors.New("unknown")
	}
	return x, nil
}

func deliveredFree(markets ...string) marketTerms {
	zero, t := brl(0), marketTerms{}
	for _, m := range markets {
		t[m] = basket.Terms{DeliveryFee: &zero}
	}
	return t
}

func TestWhatFillsANeed(t *testing.T) {
	cream := BasketWant{Query: "creme de leite", Packaging: "lata", Amount: "300 g"}
	sugar := BasketWant{Query: "açúcar", Not: []string{"mascavo", "confeiteiro"}, Amount: "100 g"}
	eggs := BasketWant{Query: "ovos", Amount: "3 un"}
	for _, tc := range []struct {
		want  BasketWant
		title string
		fit   resolve.Sameness
	}{
		{cream, "Creme de Leite Aurora Lata 300g", resolve.Same},
		{cream, "Creme de Leite Aurora com Soro Latas 300g", resolve.Same},
		{cream, "Creme de Leite Aurora Caixinha 200g", resolve.Different},
		{cream, "Creme de Leite Aurora Tetra Pak 200g", resolve.Different},
		{cream, "Creme de Leite Aurora 300g", resolve.Unclear}, // which packaging?
		{cream, "Leite Condensado Aurora Lata 395g", resolve.Different},
		{cream, "Creme de Leite Aurora Lata", resolve.Unclear}, // how much?
		{cream, "Molho Branco com Creme de Leite Lata 300g", resolve.Unclear},
		{sugar, "Açúcar Refinado Serra 1kg", resolve.Same},
		{sugar, "Açúcar Mascavo Serra 1kg", resolve.Different},
		{sugar, "Biscoito Zero Açúcar 100g", resolve.Unclear},
		{eggs, "Ovos Brancos Granja Sol 12 unidades", resolve.Same},
		{eggs, "Ovo de Páscoa Lume 200g", resolve.Unclear}, // not counted in pieces
	} {
		if got, _, reason := tc.want.fit(tc.title, ""); got != tc.fit || (got == resolve.Unclear) != (reason != "") {
			t.Errorf("%s for %s: %s (%s), want %s", tc.title, tc.want.Query, got, reason, tc.fit)
		}
	}
}

func list() BasketInput {
	return BasketInput{Needs: []BasketNeed{
		{Name: "cream", BasketWant: BasketWant{Query: "creme de leite", Packaging: "lata", Amount: "300 g"},
			Substitutes: []Substitute{{Why: "in a carton", BasketWant: BasketWant{Query: "creme de leite", Packaging: "caixinha", Amount: "400 g"}}}},
		{Name: "milk", BasketWant: BasketWant{Query: "leite integral", Amount: "1500 ml"}},
	}}
}

func TestPlanBasket(t *testing.T) {
	s, _ := svc(
		jar("a.example", "Creme de Leite Aurora Lata 300g", 900, commerce.StatusVerified),
		jar("a2.example", "Creme de Leite Aurora Caixinha 200g", 300, commerce.StatusVerified),
		jar("b.example", "Creme de Leite Aurora 300g", 100, commerce.StatusVerified),
	)
	at := func(id, domain, title string, minor int64, status commerce.Status) commerce.Offer {
		o := jar(domain, title, minor, status)
		o.ID, o.VariantID, o.URL = id, "lomadee:"+id, "https://"+domain+"/p/"+id
		return o
	}
	milk := at("milk", "a.example", "Leite Integral Vale 1L", 500, commerce.StatusVerified)
	carton := at("milk2", "a2.example", "Leite Integral Vale 1L", 500, commerce.StatusVerified)
	guess := at("guess", "a.example", "Leite Integral Serra 1L", 100, commerce.StatusInferred)
	gone := soldOut(at("gone", "a.example", "Leite Integral Lume 1L", 100, commerce.StatusVerified))
	f := s.Searcher.(*fakeSearch)
	f.res.Offers = append(f.res.Offers, milk, carton, guess, gone)
	s.Terms = deliveredFree("a.example", "a2.example", "b.example")

	out, err := s.PlanBasket(context.Background(), list())
	if err != nil {
		t.Fatal(err)
	}
	if out.Best == nil || out.Best.Total == nil || *out.Best.Total != brl(1900) || out.Best.Substitutes || out.Best.Orders[0].Market != "a.example" {
		t.Fatalf("%+v", out.Best)
	}
	if out.Approval != Approval || !strings.Contains(out.Approval, "person") || out.Notice != Notice {
		t.Errorf("%q", out.Approval)
	}
	// The other market has everything only with something else.
	if len(out.Markets) != 2 || !out.Markets[1].Substitutes || *out.Markets[1].Total != brl(1600) || !slices.Contains(out.Caveats, CaveatSubstitute) {
		t.Errorf("%+v, %q", out.Markets, out.Caveats)
	}
	if _, ok := out.Offers["milk"]; !ok || len(out.Offers) != 4 {
		t.Errorf("%d offers", len(out.Offers))
	}
	var check []string
	for _, c := range out.ToCheck {
		check = append(check, c.Need+" "+c.Offer.Merchant.Domain+" "+c.Offer.ID)
	}
	if want := []string{"cream b.example lomadee:b.example:lomadee:b.example", "milk a.example guess"}; !slices.Equal(check, want) {
		t.Errorf("to check %q", check)
	}
}

func TestBasketWithoutTermsHasNoTotal(t *testing.T) {
	s, _ := svc(jar("a.example", "Leite Integral Vale 1L", 500, commerce.StatusVerified))
	in := list()
	in.Needs = in.Needs[1:]
	for name, src := range map[string]MarketTerms{"no source": nil, "source fails": marketTerms{}} {
		s.Terms = src
		out, err := s.PlanBasket(context.Background(), in)
		if err != nil || out.Best != nil || len(out.Markets) != 1 || out.Markets[0].Total != nil || !slices.Contains(out.Caveats, CaveatTerms) {
			t.Errorf("%s: %+v, %v", name, out, err)
		}
	}
}

func TestBasketInputIsChecked(t *testing.T) {
	s, _ := svc()
	for name, change := range map[string]func(*BasketInput){
		"empty":      func(in *BasketInput) { in.Needs = nil },
		"long":       func(in *BasketInput) { in.Needs = make([]BasketNeed, basket.MaxNeeds+1) },
		"no name":    func(in *BasketInput) { in.Needs[0].Name = "" },
		"twice":      func(in *BasketInput) { in.Needs[1].Name = in.Needs[0].Name },
		"amount":     func(in *BasketInput) { in.Needs[0].Amount = "some" },
		"packaging":  func(in *BasketInput) { in.Needs[0].Packaging = "nice" },
		"substitute": func(in *BasketInput) { in.Needs[0].Substitutes[0].Why = "" },
		"markets":    func(in *BasketInput) { in.MaxMarkets = basket.MaxMarkets + 1 },
		"cep":        func(in *BasketInput) { in.CEP = "1" },
		"query":      func(in *BasketInput) { in.Needs[0].Query = " " },
	} {
		in := list()
		change(&in)
		if _, err := s.PlanBasket(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A model may say what a title is. How much is in the pack is still read.
func TestBasketWithMeaning(t *testing.T) {
	s, _ := svc(
		jar("a.example", "Nata Láctea Aurora Lt 300g", 900, commerce.StatusVerified),
		jar("b.example", "Creme de Leite Aurora Lata", 100, commerce.StatusVerified),
		jar("c.example", "Creme de Leite Aurora Lata 300g", 100, commerce.StatusVerified),
	)
	s.Terms = deliveredFree("a.example", "b.example", "c.example")
	s.Meaning = meaning(func(wanted string, titles []string) ([]resolve.Sameness, error) {
		if wanted != "creme de leite, lata" {
			t.Errorf("asked for %q", wanted)
		}
		out := make([]resolve.Sameness, len(titles))
		for i, title := range titles {
			out[i] = resolve.Same
			if strings.HasSuffix(title, "Lata 300g") {
				out[i] = resolve.Different
			}
		}
		return out, nil
	})
	in := list()
	in.Needs = in.Needs[:1]
	in.Needs[0].Substitutes = nil
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || out.Best == nil || out.Best.Orders[0].Market != "a.example" || !slices.Contains(out.Caveats, CaveatMeaning) {
		t.Errorf("%+v, %v", out.Best, err)
	}
	// Alone it does not hide what the words accept.
	if len(out.ToCheck) != 2 || out.ToCheck[0].Offer.Merchant.Domain != "b.example" || out.ToCheck[1].Offer.Merchant.Domain != "c.example" {
		t.Errorf("%+v", out.ToCheck)
	}
}
