package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

type memStore struct {
	offers map[string]commerce.Offer
	err    error
	calls  int
}

func (m *memStore) RecordOffers(_ context.Context, os []commerce.Offer) error {
	m.calls++
	if m.err != nil {
		return m.err
	}
	if m.offers == nil {
		m.offers = map[string]commerce.Offer{}
	}
	for _, o := range os {
		m.offers[o.ID] = o
	}
	return nil
}

func (m *memStore) LatestOffer(_ context.Context, id string) (commerce.Offer, error) {
	o, ok := m.offers[id]
	if !ok {
		return commerce.Offer{}, provider.ErrNotFound
	}
	return o, nil
}

func TestSearchAndVerifyRecordWhatTheyReturn(t *testing.T) {
	s, _ := svc(offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified))
	store := &memStore{}
	s.Store, s.Verifier = store, fakeVerifier{}

	res, err := s.SearchProducts(context.Background(), SearchInput{Query: "fone"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetOffer(context.Background(), GetOfferInput{ID: res.Offers[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	// Stored as returned: already sanitized.
	if strings.ContainsAny(got.Offer.Merchant.Name, "\u202e\x07") || got.Notice != Notice {
		t.Errorf("stored offer not sanitized: %q", got.Offer.Merchant.Name)
	}
	if _, err := s.VerifyOffer(context.Background(), VerifyInput{URL: "https://a.example/p/1"}); err != nil {
		t.Fatal(err)
	}
	if store.calls != 2 {
		t.Errorf("store calls = %d", store.calls)
	}
}

// A stored observation is re-assessed when read: an old price is stale.
func TestGetOfferMarksOldFieldsStale(t *testing.T) {
	old := offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified)
	old.ObservedAt = now.Add(-72 * time.Hour)
	old.Evidence[0].RetrievedAt = old.ObservedAt
	s, _ := svc()
	s.Store = &memStore{offers: map[string]commerce.Offer{old.ID: old}}
	got, err := s.GetOffer(context.Background(), GetOfferInput{ID: old.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Offer.ListPrice.Status != commerce.StatusStale {
		t.Errorf("72h-old price status = %s, want stale", got.Offer.ListPrice.Status)
	}
}

func TestStoreFailureDoesNotFailReads(t *testing.T) {
	s, _ := svc(offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified))
	var reported error
	s.Store = &memStore{err: errors.New("db down")}
	s.OnStoreError = func(err error) { reported = err }
	if _, err := s.SearchProducts(context.Background(), SearchInput{Query: "fone"}); err != nil {
		t.Fatalf("search failed because recording failed: %v", err)
	}
	if reported == nil {
		t.Error("recording failure was not reported")
	}
}

func TestGetOfferInput(t *testing.T) {
	s, _ := svc()
	if _, err := s.GetOffer(context.Background(), GetOfferInput{ID: "x"}); !errors.Is(err, ErrDisabled) {
		t.Errorf("without a store: %v", err)
	}
	s.Store = &memStore{}
	for _, id := range []string{"", "  ", "a\nb", strings.Repeat("a", MaxOfferIDBytes+1)} {
		if _, err := s.GetOffer(context.Background(), GetOfferInput{ID: id}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("id %.20q: %v", id, err)
		}
	}
	if _, err := s.GetOffer(context.Background(), GetOfferInput{ID: "lomadee:nope"}); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

func (m *memStore) recorded() (out []commerce.Offer) {
	for _, o := range m.offers {
		out = append(out, o)
	}
	return out
}
