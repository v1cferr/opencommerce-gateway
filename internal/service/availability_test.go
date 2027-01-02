package service

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// card is an offer of a graphics card with a stock; "" is not known.
func card(domain, title string, stock commerce.StockState) commerce.Offer {
	o := offer("store", domain+":1", domain, 189900, commerce.StatusVerified)
	known := commerce.Known(commerce.StatusVerified, title, "e1")
	o.Title, o.Stock = &known, commerce.Unknown[commerce.StockState]()
	if stock != "" {
		o.Stock = commerce.Known(commerce.StatusVerified, stock, "e1")
	}
	return o
}

const steel = "Placa de Vídeo ASRock Intel Arc B580 Steel Legend 12G OC, 12GB GDDR6, 90-GA5CZZ-00UANF"

// A product that exists and is sold out everywhere is not one that nobody has.
func TestSearchTellsSoldOutFromNotFound(t *testing.T) {
	out := card("loja-norte.example", steel, commerce.StockOutOfStock)
	quiet := card("loja-sul.example", steel, "")
	order := card("loja-leste.example", steel, commerce.StockPreorder)
	buy := card("loja-oeste.example", steel, commerce.StockLimited)
	fan := card("loja-azul.example", "Cooler para placa de vídeo", commerce.StockInStock)
	for name, c := range map[string]struct {
		offers                   []commerce.Offer
		inStock                  bool
		want                     string
		available, soldOut, none []string
		left                     int
	}{
		"all kinds":              {[]commerce.Offer{out, quiet, buy, order}, false, FoundAvailable, []string{buy.ID}, []string{out.ID}, []string{quiet.ID, order.ID}, 0},
		"sold out":               {[]commerce.Offer{out}, false, FoundSoldOut, nil, []string{out.ID}, nil, 0},
		"not known":              {[]commerce.Offer{out, quiet}, false, FoundUnknown, nil, []string{out.ID}, []string{quiet.ID}, 0},
		"sold out, filtered":     {[]commerce.Offer{out}, true, FoundSoldOut, nil, nil, nil, 1},
		"nothing":                {nil, false, FoundNothing, nil, nil, nil, 0},
		"another thing for sale": {[]commerce.Offer{out, fan}, false, FoundSoldOut, []string{fan.ID}, []string{out.ID}, nil, 0},
	} {
		s, _ := svc(c.offers...)
		got, err := s.SearchProducts(context.Background(), SearchInput{Query: "intel arc b580", InStock: c.inStock})
		if err != nil {
			t.Fatal(err)
		}
		a := got.Availability
		for _, ids := range [][]string{c.available, c.soldOut, c.none, a.Available, a.SoldOut, a.Unknown} {
			slices.Sort(ids)
		}
		if a.Conclusion != c.want || !slices.Equal(a.Available, c.available) || !slices.Equal(a.SoldOut, c.soldOut) || !slices.Equal(a.Unknown, c.none) || a.SoldOutLeftOut != c.left {
			t.Errorf("%s: %+v", name, a)
		}
		if c.inStock && len(got.Offers) != 0 {
			t.Errorf("%s: in_stock let %d through", name, len(got.Offers))
		}
		if a.Meaning == "" {
			t.Errorf("%s: no meaning", name)
		}
	}
}

// Nothing found says what was looked through, and never that nobody has it.
func TestNothingFoundSaysWhatWasNotSeen(t *testing.T) {
	s, f := svc()
	f.res.Sources = []federation.SourceReport{
		{ProviderID: "store-a", Outcome: federation.OutcomeOK, Coverage: &provider.Coverage{Listed: 10, ForSaleOnly: true}},
		{ProviderID: "store-b", Outcome: federation.OutcomeTimeout},
	}
	got, err := s.SearchProducts(context.Background(), SearchInput{Query: "intel arc b580"})
	if err != nil {
		t.Fatal(err)
	}
	a := got.Availability
	if !strings.Contains(a.Meaning, "does not say that no store has it") {
		t.Errorf("meaning: %s", a.Meaning)
	}
	if len(a.Limits) != 2 || !strings.Contains(a.Limits[0], "store-a") || !strings.Contains(a.Limits[1], "store-b") {
		t.Errorf("limits: %q", a.Limits)
	}
}

func TestSoldOutIsShownAndNotRecommended(t *testing.T) {
	out := card("loja-norte.example", steel, commerce.StockOutOfStock)
	s, f := svc(out, card("loja-azul.example", "Cooler para placa de vídeo", commerce.StockOutOfStock))
	f.res.Sources = []federation.SourceReport{{ProviderID: "store", Outcome: federation.OutcomeOK, Offers: 2}}
	got, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "intel arc b580", MPN: "90-GA5CZZ-00UANF"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pick != nil || len(got.Alternatives) != 0 || len(got.ToCheck) != 0 {
		t.Errorf("recommended what is sold out: %+v", got)
	}
	if len(got.SoldOut) != 1 || got.SoldOut[0].OfferID != out.ID || got.SoldOut[0].URL != out.URL || got.SoldOut[0].Title != steel || got.SoldOut[0].Price == nil || got.Availability.Conclusion != FoundSoldOut {
		t.Errorf("sold out: %+v, %+v", got.SoldOut, got.Availability)
	}
	if !slices.Contains(got.Caveats, CaveatSoldOut) {
		t.Errorf("caveats: %q", got.Caveats)
	}
}

type listingStore struct {
	memStore
	terms []string
}

func (l *listingStore) KnownListings(_ context.Context, terms []string, _ int) ([]provider.Listing, error) {
	l.terms = terms
	return []provider.Listing{{URL: "https://loja-norte.example/p/1", Title: steel}}, l.err
}

// What was read before tells the sources where to look again.
func TestSearchGivesTheListingsThatAreKnown(t *testing.T) {
	s, f := svc()
	store := &listingStore{}
	s.Store = store
	if _, err := s.SearchProducts(context.Background(), SearchInput{Query: "Intel Arc B580"}); err != nil {
		t.Fatal(err)
	}
	if len(f.got.Known) != 1 || !slices.Contains(store.terms, "b580") {
		t.Errorf("known %v, asked with %q", f.got.Known, store.terms)
	}
	store.err = context.DeadlineExceeded
	var told error
	s.OnStoreError = func(err error) { told = err }
	if _, err := s.SearchProducts(context.Background(), SearchInput{Query: "Intel Arc B580"}); err != nil || told == nil {
		t.Errorf("a search failed with the database: %v, told %v", err, told)
	}
}

// Another model of the same line, for sale, does not make this one available.
func TestTheConclusionIsOfThePartNumber(t *testing.T) {
	mine := card("loja-norte.example", steel, commerce.StockOutOfStock)
	twin := card("loja-sul.example", "Placa de Vídeo ASRock Intel Arc B580 Challenger 12G OC, 90-GA5LZZ-00UANF", commerce.StockInStock)
	for name, c := range map[string]struct {
		offers []commerce.Offer
		want   string
		limits int
	}{
		"both":          {[]commerce.Offer{mine, twin}, FoundSoldOut, 1},
		"only the twin": {[]commerce.Offer{twin}, FoundNothing, 1},
	} {
		s, f := svc(c.offers...)
		f.res.Sources = []federation.SourceReport{{ProviderID: "store", Outcome: federation.OutcomeOK}}
		got, err := s.SearchProducts(context.Background(), SearchInput{Query: "asrock arc b580", MPN: "90-GA5CZZ-00UANF"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Availability.Conclusion != c.want || len(got.Availability.Limits) != c.limits {
			t.Errorf("%s: %+v, %+v", name, got.Availability, got.Assessments)
		}
	}
}
