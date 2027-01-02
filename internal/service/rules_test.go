package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// A source may forbid keeping its data. People still see the offers, also when
// another source has the same one, and the database never does.
func TestOffersThatMayNotBeKeptAreShownAndNotRecorded(t *testing.T) {
	const cep = "13560000"
	secret := offer("no-copy", "gtin:7891234567895", "a.example", 34990, commerce.StatusVerified)
	open := offer("open", "gtin:7891234567895", "b.example", 35990, commerce.StatusVerified)
	shared := offer("open", "gtin:7891234567895", "a.example", 34990, commerce.StatusVerified)
	for name, tc := range map[string]struct {
		rules  map[string]provider.DataRule
		offers []commerce.Offer
		shown  int
		want   []string // the merchants in the database
	}{
		"no rule":              {nil, []commerce.Offer{secret, open}, 2, []string{"a.example", "b.example"}},
		"one source":           {map[string]provider.DataRule{"no-copy": {NoStore: true}}, []commerce.Offer{secret, open}, 2, []string{"b.example"}},
		"a part of an offer":   {map[string]provider.DataRule{"no-copy": {NoStore: true}}, []commerce.Offer{secret, shared, open}, 2, []string{"b.example"}},
		"only an age":          {map[string]provider.DataRule{"no-copy": {MaxAge: time.Hour}}, []commerce.Offer{secret, open}, 2, []string{"a.example", "b.example"}},
		"nothing left to keep": {map[string]provider.DataRule{"no-copy": {NoStore: true}}, []commerce.Offer{secret}, 1, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var offers []commerce.Offer
			for _, o := range tc.offers {
				offers = append(offers, ship(o, cep, 1500, commerce.StatusVerified))
			}
			s, _ := svc(offers...)
			mem, deliveries := &memStore{}, []PastDelivery{}
			s.Store, s.Rules = deliveryStore{historyStore{mem, nil}, &deliveries}, tc.rules
			out, err := s.SearchProducts(context.Background(), SearchInput{Query: "fone", CEP: cep})
			if err != nil || len(out.Offers) != tc.shown {
				t.Fatalf("%d offers shown, %v", len(out.Offers), err)
			}
			var got []string
			for _, o := range mem.recorded() {
				got = append(got, o.Merchant.Domain)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) || len(deliveries) != len(tc.want) {
				t.Errorf("kept %q and %d deliveries, want %q", got, len(deliveries), tc.want)
			}
		})
	}
}

// A page that is read again follows the same rule.
func TestAVerifiedPageThatMayNotBeKept(t *testing.T) {
	s, _, _ := monitored()
	mem := &memStore{}
	s.Store, s.Rules = mem, map[string]provider.DataRule{"jsonld-verifier": {NoStore: true}}
	if _, err := s.VerifyOffer(context.Background(), VerifyInput{URL: "https://loja.example/p/t480"}); err != nil {
		t.Fatal(err)
	}
	if len(mem.offers) != 0 {
		t.Errorf("kept %+v", mem.offers)
	}
}

// A source may say how old a shown value may be. The gateway's own limits hold
// for the others, and a source cannot loosen them.
func TestTheLimitOfASourceMakesValuesStale(t *testing.T) {
	aged := func(age time.Duration) commerce.Offer {
		o := offer("quick", "gtin:7891234567895", "a.example", 34990, commerce.StatusVerified)
		o.ObservedAt = now.Add(-age)
		o.Evidence[0].RetrievedAt = o.ObservedAt
		return ship(o, "13560000", 1500, commerce.StatusVerified)
	}
	const fresh, stale = commerce.StatusVerified, commerce.StatusStale
	for name, tc := range map[string]struct {
		rule                   provider.DataRule
		age                    time.Duration
		price, stock, delivery commerce.Status
	}{
		"no rule":             {provider.DataRule{}, 5 * time.Hour, fresh, fresh, fresh},
		"within its limit":    {provider.DataRule{MaxAge: 10 * time.Minute}, 10 * time.Minute, fresh, fresh, fresh},
		"past its limit":      {provider.DataRule{MaxAge: 10 * time.Minute}, 11 * time.Minute, stale, stale, stale},
		"longer than our own": {provider.DataRule{MaxAge: 48 * time.Hour}, 25 * time.Hour, stale, stale, stale},
	} {
		t.Run(name, func(t *testing.T) {
			o := aged(tc.age)
			s, _ := svc(o)
			s.Rules = map[string]provider.DataRule{"quick": tc.rule}
			sent := brl(1500)
			s.Store = deliveryStore{historyStore{&memStore{offers: map[string]commerce.Offer{o.ID: o}}, []PastOffer{{o, o.ObservedAt}}},
				&[]PastDelivery{{Delivery: Delivery{OfferID: o.ID, Destination: "13560-***", Cost: &sent, ObservedAt: o.ObservedAt}}}}
			check := func(way string, price, stock commerce.Status) {
				t.Helper()
				if price != tc.price || stock != tc.stock {
					t.Errorf("%s: price %s, stock %s, want %s, %s", way, price, stock, tc.price, tc.stock)
				}
			}
			found, err := s.SearchProducts(context.Background(), SearchInput{Query: "fone"})
			if err != nil {
				t.Fatal(err)
			}
			check("search", found.Offers[0].ListPrice.Status, found.Offers[0].Stock.Status)
			if got := found.Offers[0].Shipping[0].Cost.Status; got != tc.delivery {
				t.Errorf("delivery %s, want %s", got, tc.delivery)
			}
			kept, err := s.GetOffer(context.Background(), GetOfferInput{ID: o.ID})
			if err != nil {
				t.Fatal(err)
			}
			check("get_offer", kept.Offer.ListPrice.Status, kept.Offer.Stock.Status)
			past, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: o.ID})
			if err != nil {
				t.Fatal(err)
			}
			check("price_history", past.Points[0].ListPrice.Status, past.Points[0].Stock.Status)
			ds := past.Deliveries[0].Points
			if got := ds[len(ds)-1].Status; got != tc.delivery {
				t.Errorf("past delivery %s, want %s", got, tc.delivery)
			}
		})
	}
}

// A watch keeps the last price and its alerts keep more, so it follows only
// offers that may be kept.
func TestWatchesLeaveOutWhatMayNotBeKept(t *testing.T) {
	s, f := svc(
		titled(offer("no-copy", "gtin:7891234567895", "a.example", 100000, commerce.StatusVerified), "ThinkPad T480"),
		titled(offer("open", "gtin:7891234567895", "b.example", 189900, commerce.StatusVerified), "ThinkPad T480"),
	)
	f.res.Sources = []federation.SourceReport{{ProviderID: "open", Outcome: federation.OutcomeOK}}
	s.Rules = map[string]provider.DataRule{"no-copy": {NoStore: true}, "jsonld-verifier": {NoStore: true}}
	r, err := s.CheckWatch(context.Background(), monitor.Watch{Kind: monitor.KindQuery, Target: "thinkpad t480", PriceBasis: BasisItem})
	if err != nil || r.Price == nil || r.Price.AmountMinor != 189900 {
		t.Errorf("query watch = %+v, %v", r, err)
	}
	if !f.got.Kept {
		t.Error("the router was not told that the answer is kept")
	}
	// A person who asks still gets the cheaper one.
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if err != nil || out.Pick == nil || out.Pick.Price.AmountMinor != 100000 {
		t.Errorf("pick = %+v, %v", out.Pick, err)
	}
	s.Verifier = &shop{price: 1, at: now, stock: commerce.StockInStock}
	if r, err := s.CheckWatch(context.Background(), monitor.Watch{Kind: monitor.KindPage, Target: "https://loja.example/p/t480"}); !errors.Is(err, ErrMayNotKeep) {
		t.Errorf("page watch = %+v, %v", r, err)
	} else if _, said := Describe(err); said != ErrMayNotKeep.Error() {
		t.Errorf("the watch says %q", said)
	}
}
