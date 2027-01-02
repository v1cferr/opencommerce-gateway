package provider

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

type base struct{ id string }

func (b base) Info() Info { return Info{ID: b.id, Name: b.id, Kind: KindFeed} }

// searchOnly supports search and nothing else.
type searchOnly struct{ base }

func (searchOnly) Search(context.Context, SearchQuery) ([]commerce.Offer, error) { return nil, nil }

// full supports every capability.
type full struct{ searchOnly }

func (full) LookupOffer(context.Context, OfferRef) (commerce.Offer, error) {
	return commerce.Offer{}, ErrNotFound
}

func (full) QuoteShipping(context.Context, ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	return nil, nil, ErrUnavailable
}

func TestCapabilitiesFollowImplementation(t *testing.T) {
	if got := Capabilities(searchOnly{base{"a"}}); len(got) != 1 || got[0] != CapSearch {
		t.Errorf("searchOnly = %v", got)
	}
	if got := Capabilities(full{searchOnly{base{"b"}}}); len(got) != 3 {
		t.Errorf("full = %v", got)
	}
	if got := Capabilities(base{"c"}); len(got) != 0 {
		t.Errorf("base = %v", got)
	}
}

func TestRegistry(t *testing.T) {
	r := NewRegistry()
	for _, p := range []Provider{full{searchOnly{base{"zeta-store"}}}, searchOnly{base{"alpha-feed"}}} {
		if err := r.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.With(CapShippingQuote); len(got) != 1 || got[0].Info().ID != "zeta-store" {
		t.Errorf("shipping providers = %v", got)
	}
	s := r.Searchers()
	if len(s) != 2 || s[0].Info().ID != "alpha-feed" {
		t.Errorf("searchers not sorted by id: %v", s)
	}

	for name, tc := range map[string]struct {
		p    Provider
		want string
	}{
		"duplicate":     {searchOnly{base{"alpha-feed"}}, "already registered"},
		"no capability": {base{"bare"}, "implements no capability"},
		"bad id":        {searchOnly{base{"Bad ID"}}, "lowercase"},
	} {
		if err := r.Register(tc.p); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestShippingRequestValidate(t *testing.T) {
	value, _ := commerce.New(34990, commerce.BRL)
	ok := ShippingRequest{
		Origin: "01001000", Destination: "20040002",
		Parcel: Parcel{WidthCM: 15, HeightCM: 10, LengthCM: 20, WeightGrams: 400, DeclaredValue: value},
	}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := ok
	bad.Origin = "123"
	bad.Parcel.WeightGrams = 0
	bad.Parcel.WidthCM = 500
	bad.Parcel.DeclaredValue = commerce.Money{AmountMinor: -1, Currency: commerce.BRL}
	err := bad.Validate()
	for _, want := range []string{"origin", "weight", "width", "declared value"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

type ruled struct {
	base
	rule DataRule
}

func (r ruled) Info() Info { return Info{ID: r.id, Name: r.id, Kind: KindFeed, Rule: r.rule} }

func TestRulesHasOnlyTheSourcesWithARule(t *testing.T) {
	strict := DataRule{NoStore: true, MaxAge: time.Minute}
	got := Rules(base{id: "free"}, ruled{base{id: "strict"}, strict})
	if len(got) != 1 || got["strict"] != strict {
		t.Errorf("rules = %+v", got)
	}
}
