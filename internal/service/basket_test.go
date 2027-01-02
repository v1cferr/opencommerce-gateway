package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
		t[m] = basket.Terms{DeliveryFee: &zero, ServiceFee: &zero}
	}
	return t
}

func TestWhatFillsANeed(t *testing.T) {
	cream := BasketWant{Query: "creme de leite", Packaging: "lata", Amount: "300 g"}
	sugar := BasketWant{Query: "açúcar", Not: []string{"mascavo", "confeiteiro"}, Amount: "100 g"}
	fresh := BasketWant{Query: "creme de leite", Not: []string{"leite condensado", "soro"}, Amount: "300 g"}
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
		{cream, "Creme de Leite Aurora Lata 300g Caixinha", resolve.Unclear}, // it states two
		{fresh, "Creme de Leite Aurora 300g", resolve.Same},                  // "leite" alone is not what was excluded
		{fresh, "Creme de Leite com Leite Condensado 300g", resolve.Different},
		{fresh, "Creme de Leite com Soro 300g", resolve.Different},
		{sugar, "Açúcar Refinado Serra 1kg", resolve.Same},
		{sugar, "Açúcar Mascavo Serra 1kg", resolve.Different},
		{sugar, "Biscoito Zero Açúcar 100g", resolve.Unclear},
		{eggs, "Ovos Brancos Granja Sol 12 unidades", resolve.Same},
		{eggs, "Ovo de Páscoa Lume 200g", resolve.Unclear}, // not counted in pieces
	} {
		if got, _, reason := tc.want.fit(tc.title, "", ""); got != tc.fit || (got == resolve.Unclear) != (reason != "") {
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
	// The other market has everything only with something else, and nobody
	// agreed to that. The list can be bought without it, so nobody is asked.
	if len(out.Markets) != 2 || out.Markets[1].Substitutes || !slices.Equal(out.Markets[1].Missing, []int{0}) || out.IfApproved != nil || len(out.ToApprove) != 0 {
		t.Errorf("%+v, %+v, %+v", out.Markets, out.IfApproved, out.ToApprove)
	}
	if _, ok := out.Offers["milk"]; !ok || len(out.Offers) != 3 {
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
		"too much":   func(in *BasketInput) { in.Needs[0].Amount = "200 kg" },
		"packaging":  func(in *BasketInput) { in.Needs[0].Packaging = "nice" },
		"substitute": func(in *BasketInput) { in.Needs[0].Substitutes[0].Why = "" },
		"a spoon without a weight": func(in *BasketInput) {
			in.Needs[1].Amount, in.Needs[1].Recipe = "", &Recipe{Count: 4, Measure: "colher de sopa"}
		},
		"a spoon without a source": func(in *BasketInput) {
			in.Needs[1].Amount, in.Needs[1].Recipe = "", &Recipe{Count: 4, Measure: "colher de sopa", Each: "16 g"}
		},
		"no spoons": func(in *BasketInput) {
			in.Needs[1].Recipe = &Recipe{Measure: "colher de sopa", Each: "16 ml", Source: "a table"}
		},
		"a range that goes down": func(in *BasketInput) {
			in.Needs[1].Recipe = &Recipe{Count: 4, UpTo: 3, Measure: "colher de sopa", Each: "16 ml", Source: "a table"}
		},
		"too many spoons": func(in *BasketInput) {
			in.Needs[1].Amount, in.Needs[1].Recipe = "", &Recipe{Count: 1<<60 + 1, Measure: "colher de sopa", Each: "16 ml", Source: "a table"}
		},
		"both kinds of recipe": func(in *BasketInput) {
			in.Needs[1].Recipe = &Recipe{Amount: "10 ml", Count: 1, Measure: "colher de sopa", Each: "16 ml", Source: "a table"}
		},
		"an empty recipe":             func(in *BasketInput) { in.Needs[1].Recipe = &Recipe{} },
		"less to buy than it uses":    func(in *BasketInput) { in.Needs[1].Recipe = &Recipe{Amount: "1501 ml"} },
		"bought and used differently": func(in *BasketInput) { in.Needs[1].Recipe = &Recipe{Amount: "1 kg"} },
		"markets":                     func(in *BasketInput) { in.MaxMarkets = basket.MaxMarkets + 1 },
		"cep":                         func(in *BasketInput) { in.CEP = "1" },
		"query":                       func(in *BasketInput) { in.Needs[0].Query = " " },
	} {
		in := list()
		change(&in)
		if _, err := s.PlanBasket(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Another product is not proposed when it gets the person no further.
func TestASubstituteForNothingIsNotProposed(t *testing.T) {
	s, _ := svc(
		jar("a.example", "Creme de Leite Aurora Lata 300g", 900, commerce.StatusVerified),
		jar("b.example", "Creme de Leite Aurora Caixinha 200g", 300, commerce.StatusVerified))
	s.Terms = deliveredFree("a.example", "b.example") // and nobody sells milk
	out, err := s.PlanBasket(context.Background(), list())
	if err != nil || out.Best == nil || len(out.Best.Missing) != 1 || out.IfApproved != nil {
		t.Errorf("%+v, %+v, %v", out.Best, out.IfApproved, err)
	}
}

// What only a model rejects is always shown, however much is to check.
func TestDisputedOffersOfAListAreAlwaysShown(t *testing.T) {
	var jars []commerce.Offer
	for i := range maxBasketChecks + 1 {
		jars = append(jars, jar(string(rune('a'+i))+".example", "Leite Integral Vale", int64(100+i), commerce.StatusVerified))
	}
	s, _ := svc(append(jars, jar("real.example", "Leite Integral Vale 1L", 500, commerce.StatusVerified))...)
	s.Meaning = meaning(func(_ string, titles []string) ([]resolve.Sameness, error) {
		out := make([]resolve.Sameness, len(titles))
		for i, title := range titles {
			if out[i] = resolve.Same; strings.HasSuffix(title, "1L") {
				out[i] = resolve.Different
			}
		}
		return out, nil
	})
	in := list()
	in.Needs = in.Needs[1:]
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || len(out.ToCheck) != maxBasketChecks+1 || out.ToCheck[maxBasketChecks].Offer.Merchant.Domain != "real.example" {
		t.Errorf("%d to check, %v", len(out.ToCheck), err)
	}
}

// One odd offer does not spoil the list, and is not hidden.
func TestOddOffersAreToCheck(t *testing.T) {
	dollars := jar("c.example", "Leite Integral Serra 1L", 500, commerce.StatusVerified)
	dollars.ListPrice.Value.Currency = "USD"
	s, _ := svc(
		jar("a.example", "Leite Integral Vale 1L", 500, commerce.StatusVerified),
		jar("b.example", "Leite Integral Lume 1L", 0, commerce.StatusVerified),
		dollars,
	)
	s.Terms = deliveredFree("a.example", "b.example", "c.example")
	in := list()
	in.Needs = in.Needs[1:]
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || out.Best == nil || *out.Best.Total != brl(1000) {
		t.Fatalf("%+v, %v", out.Best, err)
	}
	if len(out.ToCheck) != 2 {
		t.Errorf("%+v", out.ToCheck)
	}
}

func TestAPixPriceInAPlanIsSaid(t *testing.T) {
	o := jar("a.example", "Leite Integral Vale 1L", 1000, commerce.StatusVerified)
	in := list()
	in.Needs = in.Needs[1:]
	plan := func() BasketOutput {
		s, _ := svc(o)
		s.Terms = deliveredFree("a.example")
		out, err := s.PlanBasket(context.Background(), in)
		if err != nil || out.Best == nil {
			t.Fatalf("%+v, %v", out.Best, err)
		}
		return out
	}
	if out := plan(); slices.Contains(out.Caveats, CaveatPix) || out.Best.Orders[0].Lines[0].Picks[0].PriceKind != "list" {
		t.Errorf("%q, %+v", out.Caveats, out.Best)
	}
	pix := brl(700)
	o.PixPrice = commerce.Field[commerce.Money]{Status: commerce.StatusVerified, Value: &pix}
	if out := plan(); !slices.Contains(out.Caveats, CaveatPix) || out.Best.Orders[0].Lines[0].Picks[0].PriceKind != "pix" || *out.Best.Total != brl(1400) {
		t.Errorf("%q, %+v", out.Caveats, out.Best)
	}
}

func TestAPlanThatIsNotTheBestIsSaid(t *testing.T) {
	var jars []commerce.Offer
	for k := range 40 {
		o := jar("a.example", fmt.Sprintf("Leite Integral Vale %dml", 31+k), int64(100+k*k*7), commerce.StatusVerified)
		o.ID = fmt.Sprint("milk", k)
		o.VariantID, o.URL = "lomadee:"+o.ID, "https://a.example/p/"+o.ID
		jars = append(jars, o)
	}
	s, _ := svc(jars...)
	zero, fee, from := brl(0), brl(90000), brl(90000)
	s.Terms = marketTerms{"a.example": {DeliveryFee: &fee, ServiceFee: &zero, FreeDeliveryFrom: &from}}
	in := list()
	in.Needs = in.Needs[1:]
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || out.Best == nil || !slices.Contains(out.Caveats, CaveatLimited) {
		t.Errorf("%+v, %q, %v", out.Best, out.Caveats, err)
	}
}

func TestAServiceFeeThatIsNotKnown(t *testing.T) {
	s, _ := svc(jar("a.example", "Leite Integral Vale 1L", 500, commerce.StatusVerified))
	zero := brl(0)
	s.Terms = marketTerms{"a.example": {DeliveryFee: &zero}}
	in := list()
	in.Needs = in.Needs[1:]
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || out.Best != nil || !slices.Contains(out.Caveats, CaveatTerms) {
		t.Errorf("%+v, %v", out, err)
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

// What a recipe uses, what the list says to buy, and what is in the packs are
// three amounts. A spoon has a weight only from a reference for that food.
func TestARecipeIsNotWhatIsBought(t *testing.T) {
	at := func(id, title string) commerce.Offer {
		o := jar("a.example", title, 500, commerce.StatusVerified)
		o.ID, o.VariantID, o.URL = id, "lomadee:"+id, "https://a.example/p/"+id
		return o
	}
	s, _ := svc(at("milk", "Leite Integral Vale 200ml"), at("sugar", "Açúcar Refinado Serra 250g"))
	s.Terms = deliveredFree("a.example")
	in := BasketInput{Needs: []BasketNeed{
		{Name: "milk", BasketWant: BasketWant{Query: "leite integral", Amount: "1 l"}, Recipe: &Recipe{Amount: "720 ml"}},
		{Name: "sugar", BasketWant: BasketWant{Query: "açúcar"}, Recipe: &Recipe{Count: 14, UpTo: 16, Measure: "colher de sopa", Each: "24 g", Source: "a table"}},
	}}
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || out.Best == nil {
		t.Fatalf("%+v, %v", out.Best, err)
	}
	g := func(n int64) basket.Amount { return basket.Amount{N: n, Unit: basket.Gram} }
	ml := func(n int64) basket.Amount { return basket.Amount{N: n, Unit: basket.Millilitre} }
	bought, left, sugar, rest := ml(1000), ml(280), g(500), g(116)
	want := []BasketAmount{
		{Need: "milk", Recipe: "720 ml", UsesFrom: ml(720), UsesTo: ml(720), ToBuy: ml(1000), Bought: &bought, Left: &left},
		{Need: "sugar", Recipe: "14 to 16 x colher de sopa", UsesFrom: g(336), UsesTo: g(384), ToBuy: g(384), Reference: "24 g each: a table", Bought: &sugar, Left: &rest},
	}
	if !reflect.DeepEqual(out.Amounts, want) {
		t.Errorf("got  %+v\nwant %+v", out.Amounts, want)
	}
	if in.Needs[1].Amount != "" {
		t.Error("the list of the caller was changed")
	}
}

// Something that was not asked for is in no plan before a person agrees.
func TestASubstituteWaitsForThePerson(t *testing.T) {
	s, _ := svc(jar("a.example", "Creme de Leite Aurora Caixinha 200g", 300, commerce.StatusVerified))
	s.Terms = deliveredFree("a.example")
	in := list()
	in.Needs = in.Needs[:1]
	out, err := s.PlanBasket(context.Background(), in)
	if err != nil || out.Best != nil || len(out.Markets) != 0 {
		t.Fatalf("%+v, %+v, %v", out.Best, out.Markets, err)
	}
	if p := out.IfApproved; p == nil || !p.Substitutes || *p.Total != brl(600) || !slices.Equal(out.ToApprove, []BasketApproval{{Need: "cream", Why: "in a carton"}}) {
		t.Errorf("%+v, %+v", p, out.ToApprove)
	}
	if !slices.Contains(out.Caveats, CaveatSubstitute) || len(out.Offers) != 1 {
		t.Errorf("%q, %d offers", out.Caveats, len(out.Offers))
	}
	s.Terms = nil // no total, and still something to ask
	out, err = s.PlanBasket(context.Background(), in)
	if err != nil || out.IfApproved != nil || len(out.ToApprove) != 1 || !slices.Contains(out.Caveats, CaveatSubstitute) {
		t.Errorf("%+v, %+v, %v", out.IfApproved, out.ToApprove, err)
	}
	s.Terms = deliveredFree("a.example")
	in.Needs[0].Substitutes[0].Approved = true
	out, err = s.PlanBasket(context.Background(), in)
	if err != nil || out.Best == nil || !out.Best.Substitutes || *out.Best.Total != brl(600) || out.IfApproved != nil || len(out.ToApprove) != 0 {
		t.Errorf("%+v, %+v, %v", out.Best, out.IfApproved, err)
	}
}

// Real agents write 12.5 g for a spoon of sugar, which was refused.
func TestASpoonMayHoldAFractionOfAGram(t *testing.T) {
	s, _ := svc()
	out, err := s.PlanBasket(context.Background(), BasketInput{Needs: []BasketNeed{
		{Name: "sugar", BasketWant: BasketWant{Query: "açúcar"}, Recipe: &Recipe{Count: 15, UpTo: 16, Measure: "colher de sopa", Each: "12.5 g", Source: "a table"}},
	}})
	if err != nil || len(out.Amounts) != 1 {
		t.Fatalf("%+v, %v", out.Amounts, err)
	}
	a := out.Amounts[0]
	if a.UsesFrom.String() != "188 g" || a.UsesTo.String() != "200 g" || a.ToBuy.String() != "200 g" || a.Reference != "12.5 g each: a table" {
		t.Errorf("%+v", a)
	}
}

// Two words of the same line name two things that are never in one pack. A
// title with both, or with the brand before the product, is not the same case.
func TestTitlesOfRealMarkets(t *testing.T) {
	beans := BasketWant{Query: "feijão carioca", Amount: "1 kg"}
	milk := BasketWant{Query: "leite integral", Amount: "1 l"}
	sugar := BasketWant{Query: "açúcar", Amount: "1 kg"}
	for _, tc := range []struct {
		want         BasketWant
		title, brand string
		fit          resolve.Sameness
	}{
		{beans, "Feijão Carioca Serra 1kg", "", resolve.Same},
		{beans, "Feijão Serra 1kg - Carioca", "", resolve.Same},
		{beans, "Feijão Preto Caldo Carioca 1kg", "", resolve.Unclear},
		{milk, "Leite Semidesnatado Linha Integral Vale 1L", "", resolve.Unclear},
		{milk, "Leite Semi-Desnatado Integral Vale 1L", "", resolve.Unclear},
		{sugar, "Açúcar Cristal Serra 1kg", "", resolve.Same}, // the list did not say which
		{milk, "Vale Leite Integral 1L", "Vale", resolve.Same},
		{milk, "Serra do Vale Leite Integral 1L", "SERRA DO VALE", resolve.Same},
		{milk, "Vale Leite Integral 1L", "", resolve.Unclear},
		{milk, "Biscoito Vale Leite Integral 1L", "Vale", resolve.Unclear},
		{milk, "Vale Biscoito Leite Integral 1L", "Vale", resolve.Unclear},
		{milk, "Biscoito Leite Integral 1L", "Biscoito Leite Integral 1L", resolve.Unclear}, // no brand
	} {
		if got, _, reason := tc.want.fit(tc.title, tc.brand, ""); got != tc.fit || (got == resolve.Unclear) != (reason != "") {
			t.Errorf("%s (%s) for %s: %s (%s), want %s", tc.title, tc.brand, tc.want.Query, got, reason, tc.fit)
		}
	}
}
