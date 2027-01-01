package postgres

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
)

// MonitorStore keeps watches and alerts in commerce.watches and
// commerce.alerts.
type MonitorStore struct{ pool *pgxpool.Pool }

// NewMonitorStore returns a store over pool.
func NewMonitorStore(pool *pgxpool.Pool) *MonitorStore { return &MonitorStore{pool: pool} }

var _ monitor.Store = (*MonitorStore)(nil)

const watchColumns = `id, kind, target, target_price_minor, active, created_at,
	base_interval, current_interval, next_run_at, last_run_at, last_success_at,
	last_confirmed_at, failures, coalesce(last_error, ''), last_offer_id, last_item,
	last_price_minor, last_available, last_target_met, lease_until,
	price_basis, cep, mpn, new_only, last_item_target_met, coalesce(last_item_offer_id, ''), last_item_seen_at`

func scanWatch(row pgx.Row) (monitor.Watch, error) {
	var (
		w                    monitor.Watch
		kind                 string
		target, last         *int64
		offerID, item        *string
		confirmed, lease     *time.Time
		itemSeen             *time.Time
		base, current        time.Duration
		lastRun, lastSuccess *time.Time
	)
	err := row.Scan(&w.ID, &kind, &w.Target, &target, &w.Active, &w.CreatedAt,
		&base, &current, &w.NextRunAt, &lastRun, &lastSuccess,
		&confirmed, &w.Failures, &w.LastError, &offerID, &item,
		&last, &w.Last.Available, &w.Last.TargetMet, &lease,
		&w.PriceBasis, &w.CEP, &w.MPN, &w.NewOnly, &w.Last.ItemTargetMet, &w.Last.ItemOffer, &itemSeen)
	if err != nil {
		return w, err
	}
	w.Kind, w.BaseInterval, w.CurrentInterval = monitor.Kind(kind), base, current
	w.TargetPrice, w.Last.Price = brlPtr(target), brlPtr(last)
	if offerID != nil {
		w.Last.OfferID = *offerID
	}
	if item != nil {
		w.Last.Item = *item
	}
	w.LastRunAt, w.LastSuccessAt = utc(lastRun), utc(lastSuccess)
	w.LastConfirmedAt, w.LeaseUntil = utc(confirmed), utc(lease)
	w.Last.ItemSeenAt = utc(itemSeen)
	w.CreatedAt, w.NextRunAt = w.CreatedAt.UTC(), w.NextRunAt.UTC()
	return w, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func brlPtr(minor *int64) *commerce.Money {
	if minor == nil {
		return nil
	}
	m, err := commerce.New(*minor, commerce.BRL)
	if err != nil {
		return nil
	}
	return &m
}

func minorPtr(m *commerce.Money) *int64 {
	if m == nil {
		return nil
	}
	v := m.AmountMinor
	return &v
}

// CreateWatch inserts a watch, or returns the active one with the same
// kind, target and context (watching twice is the same watch). A different target
// price replaces the old one and ends the lease of a check in progress,
// which was judging the old one.
func (s *MonitorStore) CreateWatch(ctx context.Context, w monitor.Watch, limit int) (monitor.Watch, error) {
	var got monitor.Watch
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// One creation at a time, or two could both take the last place.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, createWatchLock); err != nil {
			return err
		}
		basis := cmp.Or(w.PriceBasis, "item")
		target := []any{string(w.Kind), w.Target, basis, string(w.CEP), w.MPN, w.NewOnly}
		var active, same int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE `+sameTarget+`) FROM commerce.watches WHERE active`,
			target...).Scan(&active, &same); err != nil {
			return err
		}
		if same == 0 && limit > 0 && active >= limit {
			return monitor.ErrLimit
		}
		var err error
		got, err = scanWatch(tx.QueryRow(ctx, `
INSERT INTO commerce.watches (kind, target, price_basis, cep, mpn, new_only, target_price_minor, base_interval, current_interval, next_run_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $9)
ON CONFLICT (kind, target, price_basis, cep, mpn, new_only) WHERE active DO UPDATE SET
    target_price_minor = EXCLUDED.target_price_minor, last_target_met = false, last_item_target_met = false,
    next_run_at = EXCLUDED.next_run_at, lease_until = NULL
WHERE EXCLUDED.target_price_minor IS NOT NULL
  AND watches.target_price_minor IS DISTINCT FROM EXCLUDED.target_price_minor
RETURNING `+watchColumns, append(slices.Clone(target), minorPtr(w.TargetPrice), w.BaseInterval, w.NextRunAt)...))
		if errors.Is(err, pgx.ErrNoRows) {
			got, err = scanWatch(tx.QueryRow(ctx, `SELECT `+watchColumns+` FROM commerce.watches WHERE `+sameTarget+` AND active`, target...))
		}
		return err
	})
	if err != nil {
		return monitor.Watch{}, fmt.Errorf("postgres: create watch: %w", err)
	}
	return got, nil
}

// sameTarget selects the watches that monitor.SameTarget matches.
const sameTarget = `kind = $1 AND target = $2 AND price_basis = $3 AND cep = $4 AND mpn = $5 AND new_only = $6`

// createWatchLock is an arbitrary key for the lock in CreateWatch.
const createWatchLock = 7_305_512

// ListWatches returns active watches, oldest first.
func (s *MonitorStore) ListWatches(ctx context.Context) ([]monitor.Watch, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+watchColumns+` FROM commerce.watches WHERE active ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list watches: %w", err)
	}
	defer rows.Close()
	var out []monitor.Watch
	for rows.Next() {
		w, err := scanWatch(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: list watches: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// DeactivateWatch stops a watch; its alerts stay.
func (s *MonitorStore) DeactivateWatch(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE commerce.watches SET active = false, lease_until = NULL WHERE id = $1 AND active`, id)
	if err != nil {
		return fmt.Errorf("postgres: deactivate watch: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return monitor.ErrNotFound
	}
	return nil
}

// Claim leases due watches. SKIP LOCKED lets several workers claim
// concurrently without taking the same watch; an expired lease (a worker
// that died) makes the watch claimable again.
func (s *MonitorStore) Claim(ctx context.Context, now time.Time, lease time.Duration, n int) ([]monitor.Watch, error) {
	rows, err := s.pool.Query(ctx, `
UPDATE commerce.watches SET lease_until = $1::timestamptz + $2::interval
WHERE id IN (
    SELECT id FROM commerce.watches
    WHERE active AND next_run_at <= $1 AND (lease_until IS NULL OR lease_until < $1)
    ORDER BY last_run_at NULLS FIRST, id
    LIMIT $3
    FOR UPDATE SKIP LOCKED
)
RETURNING `+watchColumns, now, lease, n)
	if err != nil {
		return nil, fmt.Errorf("postgres: claim watches: %w", err)
	}
	defer rows.Close()
	var out []monitor.Watch
	for rows.Next() {
		w, err := scanWatch(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: claim watches: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: claim watches: %w", err)
	}
	// RETURNING does not follow ORDER BY.
	slices.SortFunc(out, func(a, b monitor.Watch) int {
		var x, y time.Time // the zero time sorts first, as NULLS FIRST does
		if a.LastRunAt != nil {
			x = *a.LastRunAt
		}
		if b.LastRunAt != nil {
			y = *b.LastRunAt
		}
		return cmp.Or(x.Compare(y), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// clip bounds a message without splitting a character, and drops what a
// text column cannot hold.
func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.ToValidUTF8(s[:min(len(s), n)], "")
}

// text is s, or NULL when it is empty.
func text(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Complete stores a check's outcome and alerts in one transaction and
// releases the lease. It stores nothing when the lease is not the one w was
// claimed with.
func (s *MonitorStore) Complete(ctx context.Context, w monitor.Watch, alerts []monitor.Alert) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: complete watch: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
UPDATE commerce.watches SET
    current_interval = $2, next_run_at = $3, lease_until = NULL,
    last_run_at = $4, last_success_at = $5, failures = $6, last_error = $7,
    last_offer_id = $8, last_price_minor = $9, last_available = $10,
    last_confirmed_at = $11, last_item = $12, last_target_met = $13,
    last_item_target_met = $15, last_item_offer_id = $16, last_item_seen_at = $17
WHERE id = $1 AND lease_until = $14`, w.ID, w.CurrentInterval, w.NextRunAt, w.LastRunAt, w.LastSuccessAt, w.Failures, text(clip(w.LastError, 500)),
		text(w.Last.OfferID), minorPtr(w.Last.Price), w.Last.Available,
		w.LastConfirmedAt, text(w.Last.Item), w.Last.TargetMet, w.LeaseUntil, w.Last.ItemTargetMet, text(w.Last.ItemOffer), w.Last.ItemSeenAt)
	if err != nil {
		return fmt.Errorf("postgres: complete watch: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return monitor.ErrLeaseLost
	}
	for _, a := range alerts {
		if _, err := tx.Exec(ctx, `
INSERT INTO commerce.alerts (watch_id, kind, offer_id, price_minor, previous_price_minor, observed_at, dedup_key)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (dedup_key) DO NOTHING`, a.WatchID, string(a.Kind), a.OfferID, minorPtr(a.Price), minorPtr(a.PreviousPrice), a.ObservedAt, a.DedupKey); err != nil {
			return fmt.Errorf("postgres: record alert: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: complete watch: %w", err)
	}
	return nil
}

// ListAlerts returns alerts after afterID, oldest first.
func (s *MonitorStore) ListAlerts(ctx context.Context, afterID int64, limit int) ([]monitor.Alert, error) {
	rows, err := s.pool.Query(ctx, `
SELECT a.id, a.watch_id, a.kind, a.offer_id, a.price_minor, a.previous_price_minor, a.observed_at, a.created_at, w.price_basis
FROM commerce.alerts a JOIN commerce.watches w ON w.id = a.watch_id
WHERE a.id > $1 ORDER BY a.id LIMIT $2`, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list alerts: %w", err)
	}
	defer rows.Close()
	var out []monitor.Alert
	for rows.Next() {
		var (
			a           monitor.Alert
			kind        string
			price, prev *int64
		)
		if err := rows.Scan(&a.ID, &a.WatchID, &kind, &a.OfferID, &price, &prev, &a.ObservedAt, &a.CreatedAt, &a.PriceBasis); err != nil {
			return nil, fmt.Errorf("postgres: list alerts: %w", err)
		}
		a.Kind, a.Price, a.PreviousPrice = monitor.AlertKind(kind), brlPtr(price), brlPtr(prev)
		a.ObservedAt, a.CreatedAt = a.ObservedAt.UTC(), a.CreatedAt.UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}
