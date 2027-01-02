package postgres

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// OfferStore keeps offer observations in commerce.offer_observations.
type OfferStore struct{ pool *pgxpool.Pool }

// NewOfferStore returns a store over pool.
func NewOfferStore(pool *pgxpool.Pool) *OfferStore { return &OfferStore{pool: pool} }

// Deliveries are not part of the substance: they depend on the place, and are
// kept apart by RecordDeliveries.
//
// A row is added only when the offer's substance changed; otherwise every
// search would add one per offer. An unchanged offer refreshes its latest
// row instead, so observed_at says when the values were last confirmed, and
// recorded_at when they were first seen.
const insertObservation = `
WITH latest AS (
    SELECT id, observed_at, substance FROM commerce.offer_observations
    WHERE offer_id = $1 ORDER BY observed_at DESC, id DESC LIMIT 1
), confirmed AS (
    UPDATE commerce.offer_observations o SET observed_at = $2, document = $10
    FROM latest
    WHERE o.id = latest.id AND latest.substance = $9 AND o.observed_at < $2
)
INSERT INTO commerce.offer_observations
    (offer_id, observed_at, merchant_domain, url, list_price_minor, pix_price_minor, currency, stock, substance, document)
SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
WHERE NOT EXISTS (SELECT 1 FROM latest WHERE latest.substance = $9)
  AND NOT EXISTS ( -- an outdated observation of values already in the history
    SELECT 1 FROM commerce.offer_observations o, latest
    WHERE o.offer_id = $1 AND o.observed_at >= $2 AND o.substance = $9
      AND latest.observed_at > $2)`

// lockOffer makes concurrent recordings of one offer take turns, so each
// sees the row the other wrote. The batch is one transaction: the lock is
// held until it ends.
const lockOffer = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`

// distinct returns the newest observation of each offer, sorted by ID.
// Recordings that overlap then lock their offers in the same order and
// cannot deadlock.
func distinct(offers []commerce.Offer) []commerce.Offer {
	out := slices.Clone(offers)
	slices.SortStableFunc(out, func(a, b commerce.Offer) int {
		return cmp.Or(strings.Compare(a.ID, b.ID), b.ObservedAt.Compare(a.ObservedAt))
	})
	return slices.CompactFunc(out, func(a, b commerce.Offer) bool { return a.ID == b.ID })
}

// RecordOffers appends one observation per changed offer and refreshes the
// unchanged ones, in one batch.
func (s *OfferStore) RecordOffers(ctx context.Context, offers []commerce.Offer) error {
	b := &pgx.Batch{}
	for _, o := range distinct(offers) {
		doc, err := json.Marshal(o)
		if err != nil {
			return fmt.Errorf("postgres: encode offer: %w", err)
		}
		sub, err := substance(o)
		if err != nil {
			return err
		}
		list, listCur := money(o.ListPrice)
		pix, pixCur := money(o.PixPrice)
		cur := listCur
		if cur == nil {
			cur = pixCur
		}
		var stock *string
		if o.Stock.Value != nil {
			v := string(*o.Stock.Value)
			stock = &v
		}
		b.Queue(lockOffer, o.ID)
		b.Queue(insertObservation, o.ID, o.ObservedAt, o.Merchant.Domain, o.URL, list, pix, cur, stock, sub[:], doc)
	}
	if err := s.pool.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("postgres: record offers: %w", err)
	}
	return nil
}

// LatestOffer returns the newest observation of id.
func (s *OfferStore) LatestOffer(ctx context.Context, id string) (commerce.Offer, error) {
	var doc []byte
	err := s.pool.QueryRow(ctx, `
SELECT document FROM commerce.offer_observations
WHERE offer_id = $1 ORDER BY observed_at DESC, id DESC LIMIT 1`, id).Scan(&doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return commerce.Offer{}, fmt.Errorf("%w: offer has not been observed", provider.ErrNotFound)
	}
	if err != nil {
		return commerce.Offer{}, fmt.Errorf("postgres: latest offer: %w", err)
	}
	var o commerce.Offer
	if err := json.Unmarshal(doc, &o); err != nil {
		return commerce.Offer{}, fmt.Errorf("postgres: decode offer: %w", err)
	}
	return o, nil
}

// listingAge is how long a page that nobody saw again is still worth a look.
const listingAge = 180 * 24 * time.Hour

// maxLookedAt bounds how many observations are compared, the latest first: each
// costs reading its whole document.
const maxLookedAt = 40_000

// plainTitle is the title of an offer as terms are written: in lower case,
// without accents, and without what separates words.
const plainTitle = `regexp_replace(translate(lower(document->'title'->>'value'), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'), '[^a-z0-9]', '', 'g')`

// KnownListings finds the pages of offers whose title has all the terms, the
// latest seen first.
func (s *OfferStore) KnownListings(ctx context.Context, terms []string, limit int) ([]provider.Listing, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	has := make([]string, len(terms))
	for i, t := range terms {
		has[i] = "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(t) + "%"
	}
	rows, err := s.pool.Query(ctx, `
SELECT url, title FROM (
    SELECT DISTINCT ON (url) url, document->'title'->>'value' AS title, observed_at
    FROM (
        SELECT url, document, observed_at FROM commerce.offer_observations
        WHERE observed_at > $2 ORDER BY observed_at DESC LIMIT $4
    ) recent
    WHERE `+plainTitle+` LIKE ALL ($1)
    ORDER BY url, observed_at DESC
) latest ORDER BY observed_at DESC LIMIT $3`, has, time.Now().Add(-listingAge), limit, maxLookedAt)
	if err != nil {
		return nil, fmt.Errorf("postgres: known listings: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[provider.Listing])
	if err != nil {
		return nil, fmt.Errorf("postgres: known listings: %w", err)
	}
	return out, nil
}

// substance hashes what a buyer would notice changing. Evidence times and
// the observation time are left out on purpose.
func substance(o commerce.Offer) ([32]byte, error) {
	b, err := json.Marshal(struct {
		URL       string
		List, Pix commerce.Field[commerce.Money]
		Stock     commerce.Field[commerce.StockState]
	}{o.URL, stripEvidence(o.ListPrice), stripEvidence(o.PixPrice), stripEvidence(o.Stock)})
	if err != nil {
		return [32]byte{}, fmt.Errorf("postgres: offer substance: %w", err)
	}
	return sha256.Sum256(b), nil
}

func stripEvidence[T any](f commerce.Field[T]) commerce.Field[T] {
	f.Evidence = nil
	// How fresh or how well supported a value is does not change the value.
	if f.Value != nil {
		f.Status = commerce.StatusVerified
	}
	// A copy: the candidates slice is shared with the caller's offer.
	cs := make([]commerce.Candidate[T], len(f.Candidates))
	for i, c := range f.Candidates {
		cs[i] = commerce.Candidate[T]{Value: c.Value}
	}
	f.Candidates = cs
	return f
}

func money(f commerce.Field[commerce.Money]) (*int64, *string) {
	if f.Value == nil {
		return nil, nil
	}
	c := string(f.Value.Currency)
	return &f.Value.AmountMinor, &c
}

// OfferHistory returns up to limit observations of id, newest first.
func (s *OfferStore) OfferHistory(ctx context.Context, id string, limit int) ([]service.PastOffer, error) {
	rows, err := s.pool.Query(ctx, `
SELECT document, recorded_at FROM commerce.offer_observations
WHERE offer_id = $1 ORDER BY observed_at DESC, id DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: offer history: %w", err)
	}
	defer rows.Close()
	var out []service.PastOffer
	for rows.Next() {
		var doc []byte
		var since time.Time
		if err := rows.Scan(&doc, &since); err != nil {
			return nil, fmt.Errorf("postgres: offer history: %w", err)
		}
		var o commerce.Offer
		if err := json.Unmarshal(doc, &o); err != nil {
			return nil, fmt.Errorf("postgres: decode offer: %w", err)
		}
		out = append(out, service.PastOffer{Offer: o, Since: since.UTC()})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: offer history: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: offer has not been observed", provider.ErrNotFound)
	}
	return out, nil
}

// PurgeObservations deletes observations last confirmed before cutoff, except
// each offer's latest, so get_offer keeps working. Nothing needs an old
// delivery, which says where someone lives, so all of those go. It returns the
// count of both.
func (s *OfferStore) PurgeObservations(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
DELETE FROM commerce.offer_observations o
WHERE o.observed_at < $1
  AND o.id <> (
    SELECT l.id FROM commerce.offer_observations l
    WHERE l.offer_id = o.offer_id ORDER BY l.observed_at DESC, l.id DESC LIMIT 1
  )`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("postgres: purge observations: %w", err)
	}
	old, err := s.pool.Exec(ctx, `DELETE FROM commerce.delivery_observations WHERE observed_at < $1`, cutoff)
	if err != nil {
		return tag.RowsAffected(), fmt.Errorf("postgres: purge deliveries: %w", err)
	}
	return tag.RowsAffected() + old.RowsAffected(), nil
}
