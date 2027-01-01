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
	// AlertItemBelowTarget is for watches of the delivered price: the item
	// alone is at or below the target, but the shop does not state what the
	// delivery costs. The total is not confirmed.
	AlertItemBelowTarget AlertKind = "item_below_target"
)

var (
	// ErrNotFound is returned for an unknown watch.
	ErrNotFound = errors.New("monitor: watch not found")
	// ErrLimit means there are already as many active watches as allowed.
	ErrLimit = errors.New("monitor: too many active watches")
	// ErrBusy means a check did not run, because of a rate limit or a pause
	// after a provider's failures. The watch is tried again shortly, and it
	// does not count as a failure.
	ErrBusy = errors.New("monitor: source is busy")
	// ErrLeaseLost means the watch changed hands during a check: its lease
	// expired, or someone stopped it or changed its target price. The
	// outcome is dropped.
	ErrLeaseLost = errors.New("monitor: lease lost")
)

// State is the last confirmed state of a watch. Nil means never confirmed.
type State struct {
	OfferID string `json:"offer_id,omitempty"`
	// Item identifies the product a page showed ("gtin:<GTIN-14>"), when the
	// page says.
	Item      string          `json:"item,omitempty"`
	Price     *commerce.Money `json:"price,omitempty"`
	Available *bool           `json:"available,omitempty"`
	// TargetMet is true once below_target was raised, until the price goes
	// above the target again or the target changes.
	TargetMet bool `json:"-"`
	// ItemTargetMet is the same for item_below_target.
	ItemTargetMet bool `json:"-"`
	// ItemOffer is the offer that ItemTargetMet is about, and ItemSeenAt the
	// last check that found it.
	ItemOffer  string     `json:"-"`
	ItemSeenAt *time.Time `json:"-"`
}

// Watch is a durable monitoring job.
type Watch struct {
	ID          int64           `json:"id"`
	Kind        Kind            `json:"kind"`
	Target      string          `json:"target"`
	TargetPrice *commerce.Money `json:"target_price,omitempty"`
	// PriceBasis is "item" or "delivered": whether prices include the delivery
	// to CEP. Destination shows a part of the CEP, which is personal.
	PriceBasis  string       `json:"price_basis"`
	CEP         commerce.CEP `json:"-"`
	Destination string       `json:"destination,omitempty"`
	// MPN and NewOnly narrow a query watch to one item.
	MPN     string `json:"mpn,omitempty"`
	NewOnly bool   `json:"new_only,omitempty"`

	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`

	BaseInterval    time.Duration `json:"-"`
	CurrentInterval time.Duration `json:"-"`
	NextRunAt       time.Time     `json:"next_run_at"`
	LastRunAt       *time.Time    `json:"last_run_at,omitempty"`
	LastSuccessAt   *time.Time    `json:"last_success_at,omitempty"`
	// LastConfirmedAt is the last check that confirmed something about the
	// offer: a price, or that it is out of stock. A check can succeed
	// without it.
	LastConfirmedAt *time.Time `json:"last_confirmed_at,omitempty"`
	Failures        int        `json:"failures"`
	LastError       string     `json:"last_error,omitempty"`
	// LeaseUntil is set on a claimed watch and identifies the claim.
	LeaseUntil *time.Time `json:"-"`

	Last State `json:"last"`
}

// SameTarget reports whether a and b follow the same thing.
func SameTarget(a, b Watch) bool {
	return a.Kind == b.Kind && a.Target == b.Target && a.PriceBasis == b.PriceBasis && a.CEP == b.CEP && a.MPN == b.MPN && a.NewOnly == b.NewOnly
}

// Result is what one check confirmed. Price and Available are nil when
// the source did not confirm them.
type Result struct {
	OfferID    string
	Item       string // see State.Item
	Price      *commerce.Money
	Available  *bool
	ObservedAt time.Time
	// Undelivered is the cheapest offer that only lacks its delivery cost.
	Undelivered *Lead
	// Unseen: the offer behind the last price could not be looked at, because
	// a source failed. What is dearer than it is not news: it may still be
	// there. LeadUnseen is the same for the last Undelivered.
	Unseen, LeadUnseen bool
	// LeadFound: the offer behind the last Undelivered was found, at any price.
	LeadFound bool
	// LeadWithin: the last Undelivered states its delivery now, the item alone
	// is still within the target, and the total is not.
	LeadWithin bool
	// LeadHidden: Undelivered is nil only because something cheaper was
	// confirmed. An item within the target still lacks its delivery.
	LeadHidden bool
}

// Lead is an offer whose item price is confirmed and whose total is not.
type Lead struct {
	OfferID    string
	Price      commerce.Money
	ObservedAt time.Time
}

// confirmed reports whether the check says what a watch is for. Being in
// stock without a price does not. The price of an item whose delivery the shop
// does not state does.
func (r Result) confirmed() bool {
	return r.Price != nil || r.Undelivered != nil || r.Available != nil && !*r.Available
}

// Alert is one finding of a watch.
type Alert struct {
	ID            int64           `json:"id"`
	WatchID       int64           `json:"watch_id"`
	Kind          AlertKind       `json:"kind"`
	OfferID       string          `json:"offer_id"`
	Price         *commerce.Money `json:"price,omitempty"`
	PreviousPrice *commerce.Money `json:"previous_price,omitempty"`
	// PriceBasis is the watch's: with "delivered", prices include delivery,
	// except in item_below_target.
	PriceBasis string    `json:"price_basis"`
	ObservedAt time.Time `json:"observed_at"`
	CreatedAt  time.Time `json:"created_at"`
	DedupKey   string    `json:"-"`
}

// Store keeps watches and alerts.
type Store interface {
	// CreateWatch inserts w, or returns the active watch with the same
	// kind, target, price basis, CEP, part number and condition. A different target price replaces that watch's own,
	// makes it due at w.NextRunAt and drops a check in progress. A new
	// watch beyond limit active ones is refused with ErrLimit; 0 is no limit.
	CreateWatch(ctx context.Context, w Watch, limit int) (Watch, error)
	ListWatches(ctx context.Context) ([]Watch, error)
	// DeactivateWatch stops a watch; its alerts are kept.
	DeactivateWatch(ctx context.Context, id int64) error
	// Claim leases up to n active watches due at now, those checked longest
	// ago first: a deferred watch keeps its place.
	Claim(ctx context.Context, now time.Time, lease time.Duration, n int) ([]Watch, error)
	// Complete stores the outcome of a check and its alerts atomically,
	// and releases the lease. Alerts whose dedup key exists are skipped.
	// Without the lease that w was claimed with, it stores nothing and
	// returns ErrLeaseLost.
	Complete(ctx context.Context, w Watch, alerts []Alert) error
	// ListAlerts returns alerts newer than afterID, oldest first.
	ListAlerts(ctx context.Context, afterID int64, limit int) ([]Alert, error)
}

// maxUnseen is how long a watch waits for the shop of its last price.
const maxUnseen = 48 * time.Hour

// waits reports whether what was last seen at since may still be there.
func waits(w Watch, since, now time.Time) bool {
	return now.Sub(since) < max(maxUnseen, 2*w.CurrentInterval)
}

// waitsForItem is waits for the last item within the target. Watches from
// before its time was stored start to wait now.
func waitsForItem(w Watch, now time.Time) bool {
	return w.Last.ItemTargetMet && (w.Last.ItemSeenAt == nil || waits(w, *w.Last.ItemSeenAt, now))
}

// kept reports whether a check says less than what is known: the shop of the
// last price, or of the last item within the target, could not be read, and
// what was found is dearer. After a while that shop no longer counts. The two
// are timed apart: one of them may be confirmed again and again while the shop
// of the other is gone.
func kept(w Watch, r Result, now time.Time) (price, lead bool) {
	over := func(p, than *commerce.Money) bool {
		if p == nil || than == nil {
			return false
		}
		c, err := p.Cmp(*than)
		return err == nil && c > 0
	}
	if l := r.Undelivered; l != nil {
		lead = r.LeadUnseen && waitsForItem(w, now) && over(&l.Price, w.TargetPrice)
	}
	price = r.Unseen && w.LastConfirmedAt != nil && waits(w, *w.LastConfirmedAt, now) && over(r.Price, w.Last.Price)
	return price, lead
}

// Evaluate compares a check made at now with the last confirmed state. It
// returns the alerts to raise and the new state. Unconfirmed values never
// raise an alert and never erase what was confirmed before. A price is no news
// while the offer cannot be bought: price alerts wait until it is back in
// stock, and compare with the last price it could be bought at.
func Evaluate(w Watch, r Result, now time.Time) ([]Alert, State) {
	prev, next := w.Last, w.Last
	var alerts []Alert
	add := func(kind AlertKind) {
		a := Alert{WatchID: w.ID, Kind: kind, OfferID: r.OfferID, Price: r.Price, PreviousPrice: prev.Price, ObservedAt: r.ObservedAt}
		a.DedupKey = dedupKey(w, kind, r)
		alerts = append(alerts, a)
	}
	available := r.Available
	if available == nil {
		available = prev.Available
	}
	buyable := available == nil || *available
	if r.Item != "" {
		next.Item = r.Item
	}
	priceKept, leadKept := kept(w, r, now)
	if r.Price != nil {
		if prev.Price != nil && buyable {
			if c, err := r.Price.Cmp(*prev.Price); err == nil && c < 0 {
				add(AlertPriceDrop)
			}
		}
		if w.TargetPrice != nil {
			switch c, err := r.Price.Cmp(*w.TargetPrice); {
			case err != nil:
			case c > 0:
				next.TargetMet = next.TargetMet && priceKept
			case buyable && !prev.TargetMet:
				add(AlertBelowTarget)
				next.TargetMet = true
			}
		}
		if buyable && !priceKept {
			p := *r.Price
			next.Price, next.OfferID = &p, r.OfferID
		}
	}
	waiting := waitsForItem(w, now)
	if prev.ItemTargetMet && (r.LeadFound || prev.ItemSeenAt == nil) {
		next.ItemSeenAt = &now
	}
	if l := r.Undelivered; l != nil && w.TargetPrice != nil {
		same := r.LeadFound || l.OfferID == prev.ItemOffer || prev.ItemOffer == ""
		switch c, err := l.Price.Cmp(*w.TargetPrice); {
		case err != nil:
		case c > 0:
			next.ItemTargetMet = prev.ItemTargetMet && (leadKept || r.LeadWithin)
		case !prev.ItemTargetMet || !same && !waiting:
			lead := Result{OfferID: l.OfferID, Price: &l.Price, ObservedAt: l.ObservedAt}
			alerts = append(alerts, Alert{
				WatchID: w.ID, Kind: AlertItemBelowTarget, OfferID: l.OfferID, Price: &l.Price, ObservedAt: l.ObservedAt,
				DedupKey: dedupKey(w, AlertItemBelowTarget, lead),
			})
			next.ItemTargetMet, next.ItemOffer, next.ItemSeenAt = true, l.OfferID, &now
		case same:
			next.ItemOffer, next.ItemSeenAt = l.OfferID, &now
		}
	} else if r.Price != nil && (!r.LeadUnseen || !waiting) && !r.LeadHidden && !r.LeadWithin {
		// A price was confirmed, and the item within the target is gone or
		// dearer. The next one is news again.
		next.ItemTargetMet, next.ItemOffer, next.ItemSeenAt = false, "", nil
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

// dedupKey names one finding: the same observation of the same offer can
// alert once per kind, and once per target price, however many times it is
// checked.
func dedupKey(w Watch, kind AlertKind, r Result) string {
	price := "-"
	if r.Price != nil {
		price = fmt.Sprint(r.Price.AmountMinor)
	}
	key := fmt.Sprintf("%d|%s|%s|%s|%s", w.ID, kind, r.OfferID, price, r.ObservedAt.UTC().Format(time.RFC3339Nano))
	if (kind == AlertBelowTarget || kind == AlertItemBelowTarget) && w.TargetPrice != nil {
		key += fmt.Sprintf("|%d", w.TargetPrice.AmountMinor)
	}
	return key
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
