package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Store keeps the offers the gateway has observed, as returned to
// clients. It holds public offer data only: never the query, a whole CEP, a
// token or who asked.
type Store interface {
	// RecordOffers keeps observations. When the substance of an offer has
	// not changed, it may refresh the latest one instead of adding another.
	RecordOffers(ctx context.Context, offers []commerce.Offer) error
	// LatestOffer returns the most recent observation of an offer, or an
	// error matching provider.ErrNotFound.
	LatestOffer(ctx context.Context, id string) (commerce.Offer, error)
}

// Delivery is what the shop of an offer stated about its delivery to one
// place.
type Delivery struct {
	OfferID string
	// Destination is CEP.Masked. The whole CEP is personal and is never here.
	Destination string
	// Cost is the cheapest delivery stated, or nil when the shop stated none
	// for certain: that is unknown, and not free.
	Cost       *commerce.Money
	ObservedAt time.Time
}

// PastDelivery is a delivery as it was from Since until its ObservedAt.
type PastDelivery struct {
	Delivery
	Since time.Time
}

// DeliveryStore is implemented by stores that keep deliveries over time.
type DeliveryStore interface {
	// RecordDeliveries keeps what changed. A place for which no cost was ever
	// stated may be left out.
	RecordDeliveries(ctx context.Context, ds []Delivery) error
	// DeliveryHistory returns up to limit deliveries of an offer, to any
	// place, newest first.
	DeliveryHistory(ctx context.Context, offerID string, limit int) ([]PastDelivery, error)
}

// deliveriesTo returns what each offer says of its delivery to cep. Estimates
// are not what the shop states. An outdated quote says nothing about now.
func deliveriesTo(offers []commerce.Offer, cep commerce.CEP) []Delivery {
	to := cep.Masked()
	if to == "" {
		return nil
	}
	var out []Delivery
	for _, o := range offers {
		if slices.ContainsFunc(o.Shipping, func(q commerce.ShippingQuote) bool { return q.Cost.Status == commerce.StatusStale }) {
			continue
		}
		d := Delivery{OfferID: o.ID, Destination: to, ObservedAt: o.ObservedAt}
		if stated, _ := shippingTo(o, cep); stated != nil {
			d.Cost = stated.Cost.Value
		}
		out = append(out, d)
	}
	return out
}

// recordTimeout bounds how long a read operation waits for the store.
const recordTimeout = 2 * time.Second

// MaxOfferIDBytes bounds get_offer's input. Offer IDs embed URLs.
const MaxOfferIDBytes = MaxURLBytes + 64

// record keeps offers when a store is configured, and their delivery when it
// was asked for. Recording is a side effect of a read: its failure is reported
// to OnStoreError and never fails the read.
//
// This is the only place that writes offers, so the rules of the sources are
// applied here.
func (s *Service) record(ctx context.Context, offers []commerce.Offer, cep commerce.CEP) {
	if s.Store == nil {
		return
	}
	if offers = s.keepable(offers); len(offers) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	err := s.Store.RecordOffers(ctx, withoutShipping(offers))
	if ds, ok := s.Store.(DeliveryStore); ok && err == nil {
		if to := deliveriesTo(offers, cep); len(to) > 0 {
			err = ds.RecordDeliveries(ctx, to)
		}
	}
	if err != nil && s.OnStoreError != nil {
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
	return GetOfferOutput{Notice: Notice, Offer: sanitize(resolve.Freshen(o, s.now(), s.ttlOf(o)))}, nil
}
