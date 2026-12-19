// Package monitor runs durable price and stock watches. Jobs live in the
// database, so a restart loses nothing: a job whose worker died is taken
// again once its lease expires. Alerts fire only on confirmed values
// (verified or corroborated) and are deduplicated by the store.
package monitor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Kind is what a watch follows.
type Kind string

const (
	// KindPage re-reads one product page through the verifier.
	KindPage Kind = "page"
	// KindQuery follows the best confirmed price for a product query.
	KindQuery Kind = "query"
)

// AlertKind is what changed.
type AlertKind string

const (
	AlertPriceDrop   AlertKind = "price_drop"
	AlertBelowTarget AlertKind = "below_target"
	AlertBackInStock AlertKind = "back_in_stock"
)

// ErrNotFound is returned for an unknown watch.
var ErrNotFound = errors.New("monitor: watch not found")

// State is the last confirmed state of a watch. Nil means never confirmed.
type State struct {
	OfferID   string          `json:"offer_id,omitempty"`
	Price     *commerce.Money `json:"price,omitempty"`
	Available *bool           `json:"available,omitempty"`
}

// Watch is a durable monitoring job.
type Watch struct {
	ID          int64           `json:"id"`
	Kind        Kind            `json:"kind"`
	Target      string          `json:"target"`
	TargetPrice *commerce.Money `json:"target_price,omitempty"`
	Active      bool            `json:"active"`
	CreatedAt   time.Time       `json:"created_at"`

	BaseInterval    time.Duration `json:"-"`
	CurrentInterval time.Duration `json:"-"`
	NextRunAt       time.Time     `json:"next_run_at"`
	LastRunAt       *time.Time    `json:"last_run_at,omitempty"`
	LastSuccessAt   *time.Time    `json:"last_success_at,omitempty"`
	Failures        int           `json:"failures"`
	LastError       string        `json:"last_error,omitempty"`

	Last State `json:"last"`
}

// Result is what one check confirmed. Price and Available are nil when
// the source did not confirm them.
type Result struct {
	OfferID    string
	Price      *commerce.Money
	Available  *bool
	ObservedAt time.Time
}

// Alert is one finding of a watch.
type Alert struct {
	ID            int64           `json:"id"`
	WatchID       int64           `json:"watch_id"`
	Kind          AlertKind       `json:"kind"`
	OfferID       string          `json:"offer_id"`
	Price         *commerce.Money `json:"price,omitempty"`
	PreviousPrice *commerce.Money `json:"previous_price,omitempty"`
	ObservedAt    time.Time       `json:"observed_at"`
	CreatedAt     time.Time       `json:"created_at"`
	DedupKey      string          `json:"-"`
}

// Store keeps watches and alerts.
type Store interface {
	// CreateWatch inserts w, or returns the active watch with the same
	// kind and target.
	CreateWatch(ctx context.Context, w Watch) (Watch, error)
	ListWatches(ctx context.Context) ([]Watch, error)
	CountActiveWatches(ctx context.Context) (int, error)
	// DeactivateWatch stops a watch; its alerts are kept.
	DeactivateWatch(ctx context.Context, id int64) error
	// Claim leases up to n active watches due at now.
	Claim(ctx context.Context, now time.Time, lease time.Duration, n int) ([]Watch, error)
	// Complete stores the outcome of a check and its alerts atomically,
	// and releases the lease. Alerts whose dedup key exists are skipped.
	Complete(ctx context.Context, w Watch, alerts []Alert) error
	// ListAlerts returns alerts newer than afterID, oldest first.
	ListAlerts(ctx context.Context, afterID int64, limit int) ([]Alert, error)
}

// Evaluate compares a check with the last confirmed state. It returns the
// alerts to raise and the new state. Unconfirmed values never raise an
// alert and never erase what was confirmed before.
func Evaluate(w Watch, r Result) ([]Alert, State) {
	prev, next := w.Last, w.Last
	var alerts []Alert
	add := func(kind AlertKind) {
		a := Alert{WatchID: w.ID, Kind: kind, OfferID: r.OfferID, Price: r.Price, PreviousPrice: prev.Price, ObservedAt: r.ObservedAt}
		a.DedupKey = dedupKey(w.ID, kind, r)
		alerts = append(alerts, a)
	}
	if r.Price != nil {
		if prev.Price != nil {
			if c, err := r.Price.Cmp(*prev.Price); err == nil && c < 0 {
				add(AlertPriceDrop)
			}
		}
		if w.TargetPrice != nil {
			if c, err := r.Price.Cmp(*w.TargetPrice); err == nil && c <= 0 && !atOrBelow(prev.Price, *w.TargetPrice) {
				add(AlertBelowTarget)
			}
		}
		p := *r.Price
		next.Price, next.OfferID = &p, r.OfferID
	}
	if r.Available != nil {
		if *r.Available && prev.Available != nil && !*prev.Available {
			add(AlertBackInStock)
		}
		v := *r.Available
		next.Available = &v
	}
	return alerts, next
}

func atOrBelow(p *commerce.Money, target commerce.Money) bool {
	if p == nil {
		return false
	}
	c, err := p.Cmp(target)
	return err == nil && c <= 0
}

// dedupKey names one finding: the same observation of the same offer can
// alert once per kind, however many times it is checked.
func dedupKey(watch int64, kind AlertKind, r Result) string {
	price := "-"
	if r.Price != nil {
		price = fmt.Sprint(r.Price.AmountMinor)
	}
	return fmt.Sprintf("%d|%s|%s|%s|%s", watch, kind, r.OfferID, price, r.ObservedAt.UTC().Format(time.RFC3339Nano))
}

// Schedule bounds.
const (
	MaxBackoff = 24 * time.Hour
	// MaxIntervalFactor caps how far an unchanged watch slows down.
	MaxIntervalFactor = 8
)

// Reschedule sets the next run after a check at now. A change resets the
// interval to the base; no change doubles it up to MaxIntervalFactor times
// the base; a failure backs off exponentially up to MaxBackoff without
// touching the interval.
func Reschedule(w Watch, now time.Time, changed bool, checkErr error) Watch {
	w.LastRunAt = &now
	if checkErr != nil {
		w.Failures++
		w.LastError = checkErr.Error()
		backoff := w.BaseInterval << min(w.Failures, 16)
		if backoff <= 0 || backoff > MaxBackoff {
			backoff = MaxBackoff
		}
		w.NextRunAt = now.Add(backoff)
		return w
	}
	w.Failures, w.LastError = 0, ""
	w.LastSuccessAt = &now
	switch {
	case changed || w.CurrentInterval <= 0:
		w.CurrentInterval = w.BaseInterval
	default:
		w.CurrentInterval = min(w.CurrentInterval*2, w.BaseInterval*MaxIntervalFactor)
	}
	w.NextRunAt = now.Add(w.CurrentInterval)
	return w
}

// changedState reports whether the confirmed state moved.
func changedState(a, b State) bool {
	eqMoney := func(x, y *commerce.Money) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	eqBool := func(x, y *bool) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.OfferID != b.OfferID || !eqMoney(a.Price, b.Price) || !eqBool(a.Available, b.Available)
}
