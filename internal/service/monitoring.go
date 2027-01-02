package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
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

// ErrItemChanged means a watched page no longer shows the product it was
// watched for.
var ErrItemChanged = errors.New("the page now leads to another address or product; if that is what you want to follow, stop this watch and create one for the current address")

// PastOffer is an offer as it was from Since until its ObservedAt, the last
// time the same values were seen.
type PastOffer struct {
	Offer commerce.Offer
	Since time.Time
}

// HistoryStore is implemented by stores that keep every observation.
type HistoryStore interface {
	OfferHistory(ctx context.Context, id string, limit int) ([]PastOffer, error)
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
	TargetPrice string `json:"target_price,omitempty" jsonschema:"optional price in BRL (decimal string) that raises an alert when the price is at or below it: for less than 300 give 299.99"`
	PriceBasis  string `json:"price_basis,omitempty" jsonschema:"item (default) compares the price of the item; delivered adds the delivery cost to cep, as the shop states it"`
	CEP         string `json:"cep,omitempty" jsonschema:"Brazilian postal code (8 digits), required with price_basis delivered; kept in the gateway's database and shown back only in part"`
	MPN         string `json:"mpn,omitempty" jsonschema:"with query: manufacturer part number that offers must state"`
	NewOnly     bool   `json:"new_only,omitempty" jsonschema:"with query: leave out offers stated as used or refurbished"`
}

// WatchOutput is the watch, new or existing: watching twice is one watch,
// and a new target price replaces the old one.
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
	basis, cep, err := parseBasis(in.PriceBasis, in.CEP)
	if err != nil {
		return WatchOutput{}, err
	}
	if cep != "" && basis != BasisDelivered {
		return WatchOutput{}, invalid("cep is only used with price_basis delivered")
	}
	w := monitor.Watch{
		PriceBasis: basis, CEP: cep, MPN: resolve.PartNumber(strings.TrimSpace(in.MPN)), NewOnly: in.NewOnly,
		BaseInterval: s.watchInterval(), CurrentInterval: s.watchInterval(), NextRunAt: s.now(),
	}
	if (resolve.Constraints{MPN: w.MPN}).Validate() != nil {
		return WatchOutput{}, invalid("mpn needs 5 to 40 letters and digits with at least one digit")
	}
	rawURL, query := strings.TrimSpace(in.URL), strings.TrimSpace(in.Query)
	switch {
	case (rawURL == "") == (query == ""):
		return WatchOutput{}, invalid("give exactly one of url or query")
	case rawURL != "":
		if w.MPN != "" || w.NewOnly {
			return WatchOutput{}, invalid("mpn and new_only go with query: a url already names the item")
		}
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
	got, err := st.CreateWatch(ctx, w, s.maxWatches())
	if errors.Is(err, monitor.ErrLimit) {
		return WatchOutput{}, fmt.Errorf("%w: limit is %d", ErrTooManyWatches, s.maxWatches())
	}
	if err != nil {
		return WatchOutput{}, err
	}
	got.Destination = got.CEP.Masked()
	return WatchOutput{Watch: got}, nil
}

// --- list_watches ---

// ListWatchesInput has no parameters.
type ListWatchesInput struct{}

// WatchStatus is a watch with a freshness verdict: stale means nothing about
// the offer was confirmed for more than twice the watch's current interval,
// even if its checks succeed.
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
		since := w.CreatedAt // never confirmed
		if w.LastConfirmedAt != nil {
			since = *w.LastConfirmedAt
		}
		stale := now.Sub(since) > 2*interval
		w.Target, w.Destination = clean(w.Target), w.CEP.Masked()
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
	Limit int    `json:"limit,omitempty" jsonschema:"1 to 200 observations, and as many deliveries (default 50)"`
}

// PricePoint is what was seen from Since to ObservedAt, re-assessed for
// freshness now.
type PricePoint struct {
	Since      time.Time                           `json:"since"`
	ObservedAt time.Time                           `json:"observed_at"`
	ListPrice  commerce.Field[commerce.Money]      `json:"list_price"`
	PixPrice   commerce.Field[commerce.Money]      `json:"pix_price"`
	Stock      commerce.Field[commerce.StockState] `json:"stock"`
}

// DeliveryPoint is the delivery cost that the shop stated from Since to
// ObservedAt. Status is unknown, without a cost, when it stopped stating one.
type DeliveryPoint struct {
	Since      time.Time       `json:"since"`
	ObservedAt time.Time       `json:"observed_at"`
	Status     commerce.Status `json:"status"`
	Cost       *commerce.Money `json:"cost,omitempty"`
}

// DeliveryTo is the delivery to one place over time, newest first.
type DeliveryTo struct {
	// Destination is the first five digits of the CEP that was asked for.
	Destination string          `json:"destination"`
	Points      []DeliveryPoint `json:"points"`
}

// PriceHistoryOutput lists observations, newest first. Rows are written
// only when prices, stock or URL change, so each point is a change.
type PriceHistoryOutput struct {
	OfferID string       `json:"offer_id"`
	Points  []PricePoint `json:"points"`
	// Deliveries has the places for which the shop stated a cost. For any
	// other the cost is unknown.
	Deliveries []DeliveryTo `json:"deliveries"`
}

// PriceHistory returns how an offer's price, stock and delivery changed.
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
	out := PriceHistoryOutput{OfferID: id, Points: make([]PricePoint, 0, len(offers)), Deliveries: []DeliveryTo{}}
	now, ttl := s.now(), s.ttl()
	for i, past := range offers {
		own := s.ttlOf(past.Offer)
		if i == 0 {
			ttl = own // a delivery does not say its source: the newest offer does
		}
		o := resolve.Freshen(past.Offer, now, own)
		out.Points = append(out.Points, PricePoint{Since: past.Since, ObservedAt: o.ObservedAt, ListPrice: o.ListPrice, PixPrice: o.PixPrice, Stock: o.Stock})
	}
	if ds, ok := s.Store.(DeliveryStore); ok {
		past, err := ds.DeliveryHistory(ctx, id, limit)
		if err != nil {
			return PriceHistoryOutput{}, err
		}
		out.Deliveries = byDestination(past, now, ttl.Shipping)
	}
	return out, nil
}

// byDestination groups deliveries by place, in the order given. Costs of two
// places are never in one list, where one would read as a change of the other.
func byDestination(past []PastDelivery, now time.Time, ttl time.Duration) []DeliveryTo {
	out := []DeliveryTo{}
	for _, d := range past {
		i := slices.IndexFunc(out, func(x DeliveryTo) bool { return x.Destination == d.Destination })
		if i < 0 {
			i, out = len(out), append(out, DeliveryTo{Destination: d.Destination})
		}
		p := DeliveryPoint{Since: d.Since, ObservedAt: d.ObservedAt, Status: commerce.StatusUnknown, Cost: d.Cost}
		switch {
		case d.Cost == nil:
		case now.Sub(d.ObservedAt) > ttl:
			p.Status = commerce.StatusStale
		default:
			p.Status = commerce.StatusVerified
		}
		out[i].Points = append(out[i].Points, p)
	}
	return out
}

// --- the scheduler's check ---

// CheckWatch runs one check for the scheduler: a page is re-read through
// the verifier, a query takes recommend_products' pick. Both record what
// they observe. Only confirmed values are reported.
func (s *Service) CheckWatch(ctx context.Context, w monitor.Watch) (monitor.Result, error) {
	switch w.Kind {
	case monitor.KindPage:
		return s.checkPage(ctx, w)
	case monitor.KindQuery:
		return s.checkQuery(ctx, w)
	}
	return monitor.Result{}, fmt.Errorf("unknown watch kind %q", w.Kind)
}

// sourcesError says why no provider answered a query watch.
func sourcesError(rs []federation.SourceReport) error {
	// Watches share the providers' limits with each other and with the
	// person's own searches, and one watch's failures pause a provider for
	// all of them.
	if slices.ContainsFunc(rs, func(r federation.SourceReport) bool {
		return r.Outcome == federation.OutcomeRateLimited || r.Outcome == federation.OutcomeCircuitOpen
	}) {
		return monitor.ErrBusy
	}
	return fmt.Errorf("%w: no provider answered", provider.ErrUnavailable)
}

// samePage reports whether a page still shows what it did at its watched
// address: the same path and no query parameter with another value, as in
// ?id=1 and ?id=2. A name may be added to the path if no parameter is lost,
// since ?id=1 may be what identified the product. Case does not count, nor do
// parameters that only track visits.
func samePage(watched, now string) bool {
	a, b := strings.ToLower(resolve.CanonicalURL(watched)), strings.ToLower(resolve.CanonicalURL(now))
	x, errA := url.Parse(watched)
	y, errB := url.Parse(now)
	if errA != nil || errB != nil {
		return false
	}
	named := strings.Trim(x.Path, "/") != "" && strings.HasPrefix(b, a+"/")
	if a != b && !named {
		return false
	}
	other := y.Query()
	for k, v := range x.Query() {
		if resolve.OnlyTracks(k) {
			continue
		}
		if w, ok := other[k]; ok && !slices.Equal(v, w) || !ok && named {
			return false
		}
	}
	return true
}
