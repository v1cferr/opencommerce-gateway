package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// The store's own page and an affiliate network's copy of it are one supplier,
// and the person is told that the copy states another price.
func TestOneStoreFromTwoSources(t *testing.T) {
	page := titled(offer("jsonld-verifier", "url:https://loja.example/p/falco-v3", "loja.example", 34990, commerce.StatusVerified), "Mouse Zentro Falco V3")
	copied := jar("loja.example", "Mouse Zentro Falco V3", 29990, commerce.StatusVerified)
	page.URL, copied.URL = "https://www.loja.example/p/falco-v3", "https://loja.example/p/falco-v3?utm_source=rede"
	copied.ObservedAt = page.ObservedAt.Add(-3 * time.Hour)

	s, _ := svc(copied, page)
	found, err := s.SearchProducts(context.Background(), SearchInput{Query: "zentro falco v3"})
	if err != nil || len(found.Offers) != 1 || len(found.Offers[0].Evidence) != 2 {
		t.Fatalf("%+v, %v", found.Offers, err)
	}
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "zentro falco v3"})
	if err != nil || out.Pick == nil {
		t.Fatalf("%+v, %v", out, err)
	}
	if out.Pick.Price.AmountMinor != 34990 || out.Pick.OtherMerchants != 0 || len(out.Alternatives) != 0 || !slices.Contains(out.Pick.Uncertain, uncertainOverruled) {
		t.Errorf("%+v", out.Pick)
	}

	// Seen together, nothing says which price is right: no pick, and both shown.
	copied.ObservedAt = page.ObservedAt
	s, _ = svc(copied, page)
	out, err = s.RecommendProducts(context.Background(), RecommendInput{Query: "zentro falco v3"})
	if err != nil || out.Pick != nil || len(out.ToCheck) != 1 || len(out.ToCheck[0].Offer.ListPrice.Candidates) != 2 {
		t.Errorf("%+v, %v", out, err)
	}
}
