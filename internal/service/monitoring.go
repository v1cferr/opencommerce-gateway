package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Monitoring defaults and bounds.
const (
	DefaultWatchInterval = 6 * time.Hour
	DefaultMaxWatches    = 100
	MaxAlertsPerPage     = 100
	MaxHistory           = 200
)

// ErrTooManyWatches means the configured cap on active watches is reached.
var ErrTooManyWatches = errors.New("too many active watches")

// HistoryStore is implemented by stores that keep every observation.
type HistoryStore interface {
	OfferHistory(ctx context.Context, id string, limit int) ([]commerce.Offer, error)
}

func (s *Service) watchInterval() time.Duration {
	if s.WatchInterval > 0 {
		return s.WatchInterval
	}
	return DefaultWatchInterval
}

func (s *Service) maxWatches() int {
	if s.MaxWatches > 0 {
		return s.MaxWatches
	}
	return DefaultMaxWatches
}

func (s *Service) monitorStore() (monitor.Store, error) {
	if s.Monitor == nil {
		return nil, fmt.Errorf("%w: monitoring needs the database", ErrDisabled)
	}
	return s.Monitor, nil
}

// --- watch_product ---

// WatchInput starts monitoring a product page or a product query.
type WatchInput struct {
	URL         string `json:"url,omitempty" jsonschema:"https product page on an allowed domain; give url or query, not both"`
	Query       string `json:"query,omitempty" jsonschema:"product query whose best confirmed price is followed; give url or query, not both"`
	TargetPrice string `json:"target_price,omitempty" jsonschema:"optional price in BRL (decimal string) that raises a below_target alert when reached"`
}

// WatchOutput is the watch, new or existing: watching twice is one watch.
type WatchOutput struct {
	Watch monitor.Watch `json:"watch"`
}

// WatchProduct creates a durable watch. It changes only the gateway's own
// state: nothing is bought, reserved or sent to a third party. The first
// check runs at the next scheduler tick.
func (s *Service) WatchProduct(ctx context.Context, in WatchInput) (WatchOutput, error) {
	st, err := s.monitorStore()
	if err != nil {
		return WatchOutput{}, err
	}
	w := monitor.Watch{BaseInterval: s.watchInterval(), CurrentInterval: s.watchInterval(), NextRunAt: s.now()}
	rawURL, query := strings.TrimSpace(in.URL), strings.TrimSpace(in.Query)
	switch {
	case (rawURL == "") == (query == ""):
		return WatchOutput{}, invalid("give exactly one of url or query")
	case rawURL != "":
		if s.Verifier == nil {
			return WatchOutput{}, fmt.Errorf("%w: page watches need OCG_EGRESS_ALLOWED_DOMAINS", ErrDisabled)
		}
		u, err := url.Parse(rawURL)
		if err != nil || len(rawURL) > MaxURLBytes || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return WatchOutput{}, invalid("url must be an https URL without credentials, at most %d bytes", MaxURLBytes)
		}
		w.Kind, w.Target = monitor.KindPage, u.String()
	default:
		if n := utf8.RuneCountInString(query); n > MaxQueryRunes || strings.ContainsFunc(query, func(r rune) bool { return r < 0x20 }) {
			return WatchOutput{}, invalid("query must be 1 to %d characters without control characters", MaxQueryRunes)
		}
		w.Kind, w.Target = monitor.KindQuery, strings.ToLower(query)
	}
	if raw := strings.TrimSpace(in.TargetPrice); raw != "" {
		m, err := commerce.Parse(raw, commerce.BRL)
		if err != nil || m.AmountMinor <= 0 {
			return WatchOutput{}, invalid("target_price must be a positive BRL decimal such as 1800.00")
		}
		w.TargetPrice = &m
	}
	n, err := st.CountActiveWatches(ctx)
	if err != nil {
		return WatchOutput{}, err
	}
	if n >= s.maxWatches() {
		existing, _ := findWatch(ctx, st, w.Kind, w.Target)
		if existing == nil {
			return WatchOutput{}, fmt.Errorf("%w: limit is %d", ErrTooManyWatches, s.maxWatches())
		}
		return WatchOutput{Watch: *existing}, nil
	}
	got, err := st.CreateWatch(ctx, w)
	if err != nil {
		return WatchOutput{}, err
	}
	return WatchOutput{Watch: got}, nil
}

func findWatch(ctx context.Context, st monitor.Store, kind monitor.Kind, target string) (*monitor.Watch, error) {
	ws, err := st.ListWatches(ctx)
	if err != nil {
		return nil, err
	}
	for _, w := range ws {
		if w.Kind == kind && w.Target == target {
			return &w, nil
		}
	}
	return nil, nil
}

// --- list_watches ---

// ListWatchesInput has no parameters.
type ListWatchesInput struct{}

// WatchStatus is a watch with a freshness verdict: stale means the last
// successful check is older than twice its current interval.
type WatchStatus struct {
	monitor.Watch
	Stale bool `json:"stale"`
}

// ListWatchesOutput lists active watches.
type ListWatchesOutput struct {
	Watches []WatchStatus `json:"watches"`
}

// ListWatches returns the active watches and whether each is stale.
func (s *Service) ListWatches(ctx context.Context, _ ListWatchesInput) (ListWatchesOutput, error) {
	st, err := s.monitorStore()
	if err != nil {
		return ListWatchesOutput{}, err
	}
	ws, err := st.ListWatches(ctx)
	if err != nil {
		return ListWatchesOutput{}, err
	}
	out := ListWatchesOutput{Watches: make([]WatchStatus, 0, len(ws))}
	now := s.now()
	for _, w := range ws {
		interval := max(w.CurrentInterval, w.BaseInterval)
		stale := w.LastSuccessAt != nil && now.Sub(*w.LastSuccessAt) > 2*interval
		if w.LastSuccessAt == nil && now.Sub(w.CreatedAt) > 2*interval {
			stale = true // never succeeded
		}
		w.Target = clean(w.Target)
		out.Watches = append(out.Watches, WatchStatus{Watch: w, Stale: stale})
	}
	return out, nil
}

// --- unwatch ---

// UnwatchInput names a watch to stop.
type UnwatchInput struct {
	ID int64 `json:"id" jsonschema:"watch id from watch_product or list_watches"`
}

// UnwatchOutput confirms the stop.
type UnwatchOutput struct {
	Stopped int64 `json:"stopped"`
}

// Unwatch stops a watch. Its alerts stay.
func (s *Service) Unwatch(ctx context.Context, in UnwatchInput) (UnwatchOutput, error) {
	st, err := s.monitorStore()
	if err != nil {
		return UnwatchOutput{}, err
	}
	if in.ID <= 0 {
		return UnwatchOutput{}, invalid("id must be a positive watch id")
	}
	if err := st.DeactivateWatch(ctx, in.ID); err != nil {
		if errors.Is(err, monitor.ErrNotFound) {
			return UnwatchOutput{}, fmt.Errorf("%w: no active watch %d", provider.ErrNotFound, in.ID)
		}
		return UnwatchOutput{}, err
	}
	return UnwatchOutput{Stopped: in.ID}, nil
}

// --- list_alerts ---

// ListAlertsInput pages through alerts by id.
type ListAlertsInput struct {
	After int64 `json:"after,omitempty" jsonschema:"return alerts with an id greater than this (default 0)"`
	Limit int   `json:"limit,omitempty" jsonschema:"1 to 100 (default 50)"`
}

// ListAlertsOutput is a page of alerts, oldest first. Pass Next as After
// to continue.
type ListAlertsOutput struct {
	Notice string          `json:"notice"`
	Alerts []monitor.Alert `json:"alerts"`
	Next   int64           `json:"next"`
}

// ListAlerts returns alerts raised by watches.
func (s *Service) ListAlerts(ctx context.Context, in ListAlertsInput) (ListAlertsOutput, error) {
	st, err := s.monitorStore()
	if err != nil {
		return ListAlertsOutput{}, err
	}
	limit := in.Limit
	if limit == 0 {
		limit = 50
	}
	if limit < 0 || limit > MaxAlertsPerPage || in.After < 0 {
		return ListAlertsOutput{}, invalid("limit must be 1 to %d and after non-negative", MaxAlertsPerPage)
	}
	as, err := st.ListAlerts(ctx, in.After, limit)
	if err != nil {
		return ListAlertsOutput{}, err
	}
	out := ListAlertsOutput{Notice: Notice, Alerts: []monitor.Alert{}, Next: in.After}
	for _, a := range as {
		out.Alerts = append(out.Alerts, a)
		out.Next = a.ID
	}
	return out, nil
}

// --- price_history ---

// PriceHistoryInput names an offer.
type PriceHistoryInput struct {
	ID    string `json:"id" jsonschema:"offer id from an earlier result"`
	Limit int    `json:"limit,omitempty" jsonschema:"1 to 200 observations (default 50)"`
}

// PricePoint is one observation, re-assessed for freshness now.
type PricePoint struct {
	ObservedAt time.Time                           `json:"observed_at"`
	ListPrice  commerce.Field[commerce.Money]      `json:"list_price"`
	PixPrice   commerce.Field[commerce.Money]      `json:"pix_price"`
	Stock      commerce.Field[commerce.StockState] `json:"stock"`
}

// PriceHistoryOutput lists observations, newest first. Rows are written
// only when prices, stock or URL change, so each point is a change.
type PriceHistoryOutput struct {
	OfferID string       `json:"offer_id"`
	Points  []PricePoint `json:"points"`
}

// PriceHistory returns how an offer's price and stock changed.
func (s *Service) PriceHistory(ctx context.Context, in PriceHistoryInput) (PriceHistoryOutput, error) {
	h, ok := s.Store.(HistoryStore)
	if !ok || s.Store == nil {
		return PriceHistoryOutput{}, fmt.Errorf("%w: price_history needs the database", ErrDisabled)
	}
	id := strings.TrimSpace(in.ID)
	if id == "" || len(id) > MaxOfferIDBytes {
		return PriceHistoryOutput{}, invalid("id must be 1 to %d bytes", MaxOfferIDBytes)
	}
	limit := in.Limit
	switch {
	case limit == 0:
		limit = 50
	case limit < 0 || limit > MaxHistory:
		return PriceHistoryOutput{}, invalid("limit must be 1 to %d", MaxHistory)
	}
	offers, err := h.OfferHistory(ctx, id, limit)
	if err != nil {
		return PriceHistoryOutput{}, err
	}
	out := PriceHistoryOutput{OfferID: id, Points: make([]PricePoint, 0, len(offers))}
	now, ttl := s.now(), s.ttl()
	for _, o := range offers {
		o = resolve.Freshen(o, now, ttl)
		out.Points = append(out.Points, PricePoint{ObservedAt: o.ObservedAt, ListPrice: o.ListPrice, PixPrice: o.PixPrice, Stock: o.Stock})
	}
	return out, nil
}

// --- the scheduler's check ---

// CheckWatch runs one check for the scheduler: a page is re-read through
// the verifier, a query takes recommend_products' pick. Both record what
// they observe. Only confirmed values are reported.
func (s *Service) CheckWatch(ctx context.Context, w monitor.Watch) (monitor.Result, error) {
	switch w.Kind {
	case monitor.KindPage:
		out, err := s.VerifyOffer(ctx, VerifyInput{URL: w.Target})
		if err != nil {
			return monitor.Result{}, err
		}
		o := out.Offer
		r := monitor.Result{OfferID: o.ID, ObservedAt: o.ObservedAt}
		if p, _, ok := bestConfirmedPrice(o); ok {
			r.Price = &p
		}
		if confirmed(o.Stock.Status) && o.Stock.Value != nil {
			v := *o.Stock.Value == commerce.StockInStock || *o.Stock.Value == commerce.StockLimited
			r.Available = &v
		}
		return r, nil
	case monitor.KindQuery:
		out, err := s.RecommendProducts(ctx, RecommendInput{Query: w.Target, Alternatives: 1})
		if err != nil {
			return monitor.Result{}, err
		}
		if out.Pick == nil {
			if len(out.Sources) == 0 || allFailed(out.Sources) {
				return monitor.Result{}, errors.New("no provider answered")
			}
			return monitor.Result{ObservedAt: s.now()}, nil // nothing confirmed: no alert, state kept
		}
		p := out.Pick.Price
		avail := true
		return monitor.Result{OfferID: out.Pick.Offer.ID, Price: &p, Available: &avail, ObservedAt: out.Pick.Offer.ObservedAt}, nil
	}
	return monitor.Result{}, fmt.Errorf("unknown watch kind %q", w.Kind)
}
