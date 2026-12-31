package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Store keeps the offers the gateway has observed, as returned to
// clients. It holds public offer data only: never the query, the CEP, a
// token or who asked.
type Store interface {
	// RecordOffers keeps observations. When the substance of an offer has
	// not changed, it may refresh the latest one instead of adding another.
	RecordOffers(ctx context.Context, offers []commerce.Offer) error
	// LatestOffer returns the most recent observation of an offer, or an
	// error matching provider.ErrNotFound.
	LatestOffer(ctx context.Context, id string) (commerce.Offer, error)
}

// recordTimeout bounds how long a read operation waits for the store.
const recordTimeout = 2 * time.Second

// MaxOfferIDBytes bounds get_offer's input. Offer IDs embed URLs.
const MaxOfferIDBytes = MaxURLBytes + 64

// record keeps offers when a store is configured. Recording is a side
// effect of a read: its failure is reported to OnStoreError and never
// fails the read.
func (s *Service) record(ctx context.Context, offers []commerce.Offer) {
	if s.Store == nil || len(offers) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := s.Store.RecordOffers(ctx, withoutShipping(offers)); err != nil && s.OnStoreError != nil {
		s.OnStoreError(err)
	}
}

// --- get_offer ---

// GetOfferInput names an offer returned by an earlier search or verify.
type GetOfferInput struct {
	ID string `json:"id" jsonschema:"offer id from an earlier search_products, compare_offers or verify_offer result"`
}

// GetOfferOutput is the latest observation of the offer, re-assessed for
// freshness now: fields past their freshness window are stale.
type GetOfferOutput struct {
	Notice string         `json:"notice"`
	Offer  commerce.Offer `json:"offer"`
}

// GetOffer returns the most recent stored observation of an offer. It
// does not contact the source; use verify_offer to re-read a page.
func (s *Service) GetOffer(ctx context.Context, in GetOfferInput) (GetOfferOutput, error) {
	if s.Store == nil {
		return GetOfferOutput{}, fmt.Errorf("%w: get_offer needs the database", ErrDisabled)
	}
	id := strings.TrimSpace(in.ID)
	if id == "" || len(id) > MaxOfferIDBytes || strings.ContainsFunc(id, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return GetOfferOutput{}, invalid("id must be 1 to %d bytes without control characters", MaxOfferIDBytes)
	}
	o, err := s.Store.LatestOffer(ctx, id)
	if err != nil {
		return GetOfferOutput{}, err
	}
	return GetOfferOutput{Notice: Notice, Offer: sanitize(resolve.Freshen(o, s.now(), s.ttl()))}, nil
}
