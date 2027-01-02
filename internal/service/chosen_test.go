package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
)

func TestWhatServesAQuestion(t *testing.T) {
	good := titled(offer("p", "url:1", "loja.example", 9000, commerce.StatusVerified), "Furadeira de Impacto Exemplo 650W")
	with := func(change func(*commerce.Offer)) commerce.Offer {
		o := good
		change(&o)
		return o
	}
	max := SearchInput{Query: "furadeira de impacto", MaxPrice: "80.00"}
	plain := SearchInput{Query: "furadeira de impacto"}
	item := SearchInput{Query: "qualquer coisa", GTIN: "7891234567895"}
	for name, x := range map[string]struct {
		in    SearchInput
		offer commerce.Offer
		want  bool
	}{
		"the product":          {plain, good, true},
		"over the limit":       {max, good, false},
		"another product":      {SearchInput{Query: "lixadeira"}, good, false},
		"no title":             {plain, with(func(o *commerce.Offer) { o.Title = nil }), false},
		"the price is a guess": {plain, with(func(o *commerce.Offer) { o.ListPrice.Status = commerce.StatusInferred }), false},
		"the stock is unknown": {plain, with(func(o *commerce.Offer) { o.Stock = commerce.Unknown[commerce.StockState]() }), false},
		"sold out": {plain, with(func(o *commerce.Offer) {
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
		}), false},
		"the exact item":        {item, with(func(o *commerce.Offer) { o.VariantID = "gtin:7891234567895" }), true},
		"not known if the item": {item, good, false},
		"used, and new only": {SearchInput{Query: "furadeira de impacto", NewOnly: true},
			titled(good, "Furadeira de Impacto Exemplo 650W Usada"), false},
	} {
		t.Run(name, func(t *testing.T) {
			s, f := svc()
			if _, err := s.SearchProducts(context.Background(), x.in); err != nil {
				t.Fatal(err)
			}
			said, err := x.in.Serves()
			if err != nil || f.got.Aim.Serves(x.offer) != x.want || said(x.offer) != x.want {
				t.Errorf("serves: %v, %v, want %v", f.got.Aim.Serves(x.offer), err, x.want)
			}
		})
	}
}

// Every answer names the stores that were not asked.
func TestAnswersSayWhichStoresWereNotAsked(t *testing.T) {
	read := now.Add(-time.Hour)
	left := []federation.NotAsked{{ProviderID: "store-b", Reason: federation.ReasonNothingListed, AsOf: &read}}
	s, f := svc(titled(offer("store-a", "gtin:7891234567895", "a.example", 9000, commerce.StatusVerified), "Furadeira Exemplo"))
	f.res.NotAsked, f.res.Sources = left, []federation.SourceReport{{ProviderID: "store-a", Outcome: federation.OutcomeOK, Offers: 1}}
	ctx := context.Background()
	searched, err1 := s.SearchProducts(ctx, SearchInput{Query: "furadeira"})
	compared, err2 := s.CompareOffers(ctx, CompareInput{Query: "furadeira", GTIN: "7891234567895"})
	best, err3 := s.RecommendProducts(ctx, RecommendInput{Query: "furadeira"})
	list, err4 := s.PlanBasket(ctx, BasketInput{Needs: []BasketNeed{{Name: "um", BasketWant: BasketWant{Query: "furadeira", Amount: "1 un"}}, {Name: "dois", BasketWant: BasketWant{Query: "furadeira exemplo", Amount: "1 un"}}}})
	for name, x := range map[string]struct {
		got []federation.NotAsked
		err error
	}{"search": {searched.NotAsked, err1}, "compare": {compared.NotAsked, err2}, "recommend": {best.NotAsked, err3}, "basket": {list.NotAsked, err4}} {
		if x.err != nil || !slices.Equal(x.got, left) {
			t.Errorf("%s: %+v, %v", name, x.got, x.err)
		}
	}
	if best.Pick == nil || !slices.Contains(best.Caveats, CaveatNotAsked) || !slices.Contains(list.Caveats, CaveatNotAsked) {
		t.Errorf("%q, %q", best.Caveats, list.Caveats)
	}
}

// Nothing found, and a shop that was not asked: both are in one place.
func TestAvailabilitySaysThatShopsWereNotAsked(t *testing.T) {
	s, f := svc()
	f.res.NotAsked = []federation.NotAsked{{ProviderID: "store-a", Reason: federation.ReasonSharedLimit}}
	got, err := s.SearchProducts(context.Background(), SearchInput{Query: "intel arc b580"})
	if err != nil || !slices.Contains(got.Availability.Limits, "sources that were not asked: 1, see not_asked") {
		t.Errorf("%+v %v", got.Availability, err)
	}
}
