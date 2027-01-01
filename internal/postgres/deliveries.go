package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

var _ service.DeliveryStore = (*OfferStore)(nil)

// A row is added only when the cost changed, and nothing is kept of a place
// for which the shop never stated one. An observation older than the latest
// says nothing about now and is left out.
const insertDelivery = `
WITH latest AS (
    SELECT id, observed_at, cost_minor FROM commerce.delivery_observations
    WHERE offer_id = $1 AND destination = $2 ORDER BY observed_at DESC, id DESC LIMIT 1
), confirmed AS (
    UPDATE commerce.delivery_observations d SET observed_at = $4
    FROM latest
    WHERE d.id = latest.id AND latest.cost_minor IS NOT DISTINCT FROM $3 AND d.observed_at < $4
)
INSERT INTO commerce.delivery_observations (offer_id, destination, cost_minor, observed_at)
SELECT $1, $2, $3, $4
WHERE EXISTS (SELECT 1 FROM latest WHERE observed_at <= $4 AND cost_minor IS DISTINCT FROM $3)
   OR $3::bigint IS NOT NULL AND NOT EXISTS (SELECT 1 FROM latest)`

// RecordDeliveries keeps what shops stated, in one batch.
func (s *OfferStore) RecordDeliveries(ctx context.Context, ds []service.Delivery) error {
	ds = slices.Clone(ds)
	// Batches that overlap lock their offers in the same order.
	slices.SortStableFunc(ds, func(a, b service.Delivery) int { return strings.Compare(a.OfferID, b.OfferID) })
	b := &pgx.Batch{}
	for _, d := range ds {
		b.Queue(lockOffer, d.OfferID)
		b.Queue(insertDelivery, d.OfferID, d.Destination, minorPtr(d.Cost), d.ObservedAt)
	}
	if err := s.pool.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("postgres: record deliveries: %w", err)
	}
	return nil
}

// DeliveryHistory returns up to limit observations of an offer's delivery, to
// any place, newest first.
func (s *OfferStore) DeliveryHistory(ctx context.Context, offerID string, limit int) ([]service.PastDelivery, error) {
	rows, err := s.pool.Query(ctx, `
SELECT destination, cost_minor, observed_at, recorded_at FROM commerce.delivery_observations
WHERE offer_id = $1 ORDER BY observed_at DESC, id DESC LIMIT $2`, offerID, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: delivery history: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.PastDelivery, error) {
		d := service.PastDelivery{Delivery: service.Delivery{OfferID: offerID}}
		var cost *int64
		err := row.Scan(&d.Destination, &cost, &d.ObservedAt, &d.Since)
		d.Cost, d.ObservedAt, d.Since = brlPtr(cost), d.ObservedAt.UTC(), d.Since.UTC()
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: delivery history: %w", err)
	}
	return out, nil
}
