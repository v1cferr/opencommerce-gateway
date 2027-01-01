package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// shop is a merchant page whose price the test changes.
type shop struct {
	// url and variant, when set, are what the page now leads to.
	url, variant string

	price int64
	at    time.Time
	stock commerce.StockState
}

func (*shop) Info() provider.Info { return provider.Info{ID: "jsonld-verifier"} }
func (s *shop) LookupOffer(_ context.Context, ref provider.OfferRef) (commerce.Offer, error) {
	o := offer("jsonld-verifier", "gtin:7891234567895", "loja.example", s.price, commerce.StatusVerified)
	u := ref.URL
	if s.url != "" {
		u = s.url
	}
	o.ID, o.URL, o.ObservedAt = "jsonld:"+u, u, s.at
	if s.variant != "" {
		o.VariantID = s.variant
	}
	o.Evidence[0].RetrievedAt = s.at
	o.Stock = commerce.Known(commerce.StatusVerified, s.stock, "e1")
	return o, nil
}

func monitored() (*Service, *monitor.MemoryStore, *shop) {
	s, _ := svc()
	sh := &shop{price: 199900, at: now, stock: commerce.StockInStock}
	st := monitor.NewMemoryStore()
	s.Verifier, s.Monitor, s.WatchInterval = sh, st, time.Hour
	return s, st, sh
}

// Acceptance, end to end in the service: a page watch sees a price drop
// below target and raises one alert per kind, once.
func TestPageWatchAlertsOnce(t *testing.T) {
	s, st, sh := monitored()
	clock := now
	s.Now = func() time.Time { return clock }
	w, err := s.WatchProduct(context.Background(), WatchInput{URL: "https://loja.example/p/t480", TargetPrice: "1800.00"})
	if err != nil {
		t.Fatal(err)
	}
	sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: func() time.Time { return clock }}
	tick := func() {
		t.Helper()
		if _, err := sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	sh.price, sh.at = 179900, now.Add(time.Hour)
	for i := 1; i <= 6; i++ {
		clock = now.Add(time.Duration(i*monitor.MaxIntervalFactor) * time.Hour)
		tick()
	}
	out, err := s.ListAlerts(context.Background(), ListAlertsInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Alerts) != 2 || out.Alerts[0].WatchID != w.Watch.ID || out.Next != out.Alerts[1].ID {
		t.Fatalf("alerts = %+v", out.Alerts)
	}
	// Paging continues after the last id.
	if more, _ := s.ListAlerts(context.Background(), ListAlertsInput{After: out.Next}); len(more.Alerts) != 0 {
		t.Errorf("paging repeated alerts: %+v", more.Alerts)
	}
	// Back in stock after being out.
	// The page states the change when it is read (fresh observations).
	clock = clock.Add(monitor.MaxIntervalFactor * time.Hour)
	sh.stock, sh.at = commerce.StockOutOfStock, clock
	tick()
	clock = clock.Add(monitor.MaxIntervalFactor * time.Hour)
	sh.stock, sh.at = commerce.StockInStock, clock
	tick()
	if out, _ = s.ListAlerts(context.Background(), ListAlertsInput{}); len(out.Alerts) != 3 || out.Alerts[2].Kind != monitor.AlertBackInStock {
		t.Fatalf("back in stock: %+v", out.Alerts)
	}
}

func TestQueryWatchFollowsTheBestConfirmedPrice(t *testing.T) {
	s, _ := svc(titled(offer("lomadee", "gtin:7891234567895", "a.example", 189900, commerce.StatusVerified), "ThinkPad T480"))
	f := s.Searcher.(*fakeSearch)
	f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK}}
	s.Monitor = monitor.NewMemoryStore()
	w, err := s.WatchProduct(context.Background(), WatchInput{Query: "ThinkPad T480"})
	if err != nil || w.Watch.Target != "thinkpad t480" || w.Watch.Kind != monitor.KindQuery {
		t.Fatalf("watch = %+v %v", w, err)
	}
	r, err := s.CheckWatch(context.Background(), w.Watch)
	if err != nil || r.Price == nil || r.Price.AmountMinor != 189900 || r.Available == nil || !*r.Available {
		t.Fatalf("check = %+v %v", r, err)
	}
	// No provider answering is a failure (backoff), not "no change".
	f.res = federation.Result{}
	if _, err := s.CheckWatch(context.Background(), w.Watch); !errors.Is(err, provider.ErrUnavailable) {
		t.Errorf("a check with no sources: %v", err)
	}
	// Neither is our own rate limit: the watch only waits.
	// Nor is the pause that other watches' failures caused.
	for _, o := range []federation.Outcome{federation.OutcomeRateLimited, federation.OutcomeCircuitOpen} {
		f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: o}}
		if _, err := s.CheckWatch(context.Background(), w.Watch); !errors.Is(err, monitor.ErrBusy) {
			t.Errorf("%s: %v", o, err)
		}
	}
}

func TestWatchInputAndLimits(t *testing.T) {
	s, _ := svc()
	if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "x"}); !errors.Is(err, ErrDisabled) {
		t.Errorf("without a database: %v", err)
	}
	s.Monitor, s.MaxWatches = monitor.NewMemoryStore(), 2
	for _, in := range []WatchInput{
		{},
		{URL: "https://a.example/p", Query: "x"},
		{Query: "x", TargetPrice: "-1"},
		{Query: "x", TargetPrice: "abc"},
		{Query: "a\nb"},
	} {
		if _, err := s.WatchProduct(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if _, err := s.WatchProduct(context.Background(), WatchInput{URL: "https://a.example/p"}); !errors.Is(err, ErrDisabled) {
		t.Errorf("page watch without the verifier: %v", err)
	}
	a, _ := s.WatchProduct(context.Background(), WatchInput{Query: "fone"})
	again, _ := s.WatchProduct(context.Background(), WatchInput{Query: "FONE"})
	if a.Watch.ID != again.Watch.ID {
		t.Errorf("watching twice made two watches")
	}
	if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "notebook"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "monitor"}); !errors.Is(err, ErrTooManyWatches) {
		t.Errorf("cap: %v", err)
	}
	// At the cap, an existing watch still takes a new target price.
	target, err := s.WatchProduct(context.Background(), WatchInput{Query: "fone", TargetPrice: "99.90"})
	if err != nil || target.Watch.ID != a.Watch.ID || target.Watch.TargetPrice == nil || target.Watch.TargetPrice.AmountMinor != 9990 {
		t.Errorf("new target at cap: %+v %v", target, err)
	}
	// At the cap, an existing watch is still returned.
	if got, err := s.WatchProduct(context.Background(), WatchInput{Query: "fone"}); err != nil || got.Watch.ID != a.Watch.ID {
		t.Errorf("existing at cap: %v", err)
	}
	if _, err := s.Unwatch(context.Background(), UnwatchInput{ID: a.Watch.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Unwatch(context.Background(), UnwatchInput{ID: a.Watch.ID}); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("second unwatch: %v", err)
	}
	for _, in := range []ListAlertsInput{{Limit: -1}, {Limit: MaxAlertsPerPage + 1}, {After: -1}} {
		if _, err := s.ListAlerts(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestWatchesReportStaleness(t *testing.T) {
	s, st, _ := monitored()
	w, _ := s.WatchProduct(context.Background(), WatchInput{URL: "https://loja.example/p/1"})
	ago := func(h int) *time.Time { at := now.Add(-time.Duration(h) * time.Hour); return &at }
	for _, tc := range []struct {
		name      string
		confirmed *time.Time
		created   int
		stale     bool
	}{
		{"confirmed 5h ago", ago(5), 10, true},
		{"confirmed 1h ago", ago(1), 10, false},
		// Its checks succeed, but none said a price or a stock.
		{"never confirmed", nil, 10, true},
		{"new", nil, 1, false},
	} {
		claimed, err := st.Claim(context.Background(), now, time.Minute, 1)
		if err != nil || len(claimed) != 1 || claimed[0].ID != w.Watch.ID {
			t.Fatalf("claim: %+v %v", claimed, err)
		}
		x := claimed[0]
		x.LastSuccessAt, x.LastConfirmedAt, x.CreatedAt = ago(0), tc.confirmed, *ago(tc.created)
		if err := st.Complete(context.Background(), x, nil); err != nil {
			t.Fatal(err)
		}
		out, err := s.ListWatches(context.Background(), ListWatchesInput{})
		if err != nil || len(out.Watches) != 1 || out.Watches[0].Stale != tc.stale {
			t.Errorf("%s: %+v %v, want stale %v", tc.name, out, err, tc.stale)
		}
	}
}

type historyStore struct {
	*memStore
	offers []PastOffer
}

func (h historyStore) OfferHistory(_ context.Context, id string, limit int) ([]PastOffer, error) {
	if len(h.offers) == 0 || h.offers[0].Offer.ID != id {
		return nil, provider.ErrNotFound
	}
	return h.offers[:min(limit, len(h.offers))], nil
}

func TestPriceHistoryLabelsOldPointsStale(t *testing.T) {
	s, _ := svc()
	if _, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: "x"}); !errors.Is(err, ErrDisabled) {
		t.Errorf("without a store: %v", err)
	}
	recent := offer("lomadee", "gtin:7891234567895", "a.example", 179900, commerce.StatusVerified)
	old := recent
	old.ObservedAt = now.Add(-30 * 24 * time.Hour)
	old.Evidence = []commerce.Evidence{{ID: "e1", ProviderID: "lomadee", SourceURL: recent.URL, RetrievedAt: old.ObservedAt, Method: commerce.MethodOfficialAPI}}
	old.ListPrice = commerce.Known(commerce.StatusVerified, brl(199900), "e1")
	s.Store = historyStore{memStore: &memStore{}, offers: []PastOffer{{recent, now.Add(-time.Hour)}, {old, old.ObservedAt}}}
	out, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: recent.ID})
	if err != nil || len(out.Points) != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	if !out.Points[0].Since.Equal(now.Add(-time.Hour)) || !out.Points[0].ObservedAt.Equal(recent.ObservedAt) {
		t.Errorf("since %s, observed at %s", out.Points[0].Since, out.Points[0].ObservedAt)
	}
	if out.Points[0].ListPrice.Status != commerce.StatusVerified || out.Points[1].ListPrice.Status != commerce.StatusStale {
		t.Errorf("statuses = %s, %s", out.Points[0].ListPrice.Status, out.Points[1].ListPrice.Status)
	}
	if _, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: recent.ID, Limit: MaxHistory + 1}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("limit: %v", err)
	}
}

// deliveryStore keeps every delivery it is given, newest first.
type deliveryStore struct {
	historyStore
	kept *[]PastDelivery
}

func (d deliveryStore) RecordDeliveries(_ context.Context, ds []Delivery) error {
	for _, x := range ds {
		*d.kept = slices.Insert(*d.kept, 0, PastDelivery{Delivery: x, Since: x.ObservedAt})
	}
	return nil
}

func (d deliveryStore) DeliveryHistory(_ context.Context, id string, limit int) ([]PastDelivery, error) {
	out := slices.DeleteFunc(slices.Clone(*d.kept), func(x PastDelivery) bool { return x.OfferID != id })
	return out[:min(limit, len(out))], nil
}

// The history of a delivery is that of one destination. What the shop does not
// state is unknown, and no CEP is in it.
func TestPriceHistoryHasTheDeliveryOfEachDestination(t *testing.T) {
	const here, there = "13560000", "01001000"
	s, f := svc()
	kept := []PastDelivery{}
	item := mouse("a.example", "Mouse Exemplo Viper M3", 27000)
	s.Store = deliveryStore{historyStore{&memStore{}, []PastOffer{{item, now}}}, &kept}
	clock := now.Add(-72 * time.Hour)
	s.Now = func() time.Time { return clock }
	for _, step := range []struct {
		cep   string
		offer commerce.Offer
	}{
		{here, ship(ship(item, here, 2500, commerce.StatusVerified), here, 1500, commerce.StatusVerified)}, // the cheapest counts
		{there, ship(item, there, 0, commerce.StatusVerified)},
		{"", item}, // for nobody: says nothing of any delivery
		{here, ship(item, here, 900, commerce.StatusInferred)},
		{here, ship(item, there, 700, commerce.StatusVerified)}, // the answer for another place
		{there, ship(item, there, 1200, commerce.StatusStale)},
	} {
		clock = clock.Add(12 * time.Hour)
		step.offer.ObservedAt, step.offer.Evidence[0].RetrievedAt = clock, clock
		f.res.Offers = []commerce.Offer{step.offer}
		if _, err := s.SearchProducts(context.Background(), SearchInput{Query: "exemplo viper m3", CEP: step.cep}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: item.ID})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range out.Deliveries {
		for _, p := range d.Points {
			line := d.Destination + " " + string(p.Status)
			if p.Cost != nil {
				line += " " + p.Cost.String()
			}
			got = append(got, line)
		}
	}
	want := []string{"13560-*** unknown", "13560-*** unknown", "13560-*** stale " + brl(1500).String(), "01001-*** stale " + brl(0).String()}
	if !slices.Equal(got, want) {
		t.Errorf("deliveries = %q, want %q", got, want)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, cep := range []string{here, there, "13560-000", "01001-000"} {
		if strings.Contains(string(b), cep) {
			t.Errorf("the history has the CEP %s: %s", cep, b)
		}
	}
	contract, err := api.CompileOpenAPIV1("PriceHistoryOutput")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if err := contract.Validate(doc); err != nil {
		t.Errorf("against the contract: %v", err)
	}
	// A cost next to "unknown" would be read as one.
	point := doc.(map[string]any)["deliveries"].([]any)[0].(map[string]any)["points"].([]any)[0].(map[string]any)
	point["cost"] = map[string]any{"amount_minor": 0, "currency": "BRL"}
	if contract.Validate(doc) == nil {
		t.Error("the contract accepts a cost that is unknown")
	}
}

func TestPageWatchNoticesAnotherProduct(t *testing.T) {
	const page, other = "https://loja.example/p/t480", "https://loja.example/p/t14"
	const same, different = "gtin:7891234567895", "gtin:7891234567888"
	for _, tc := range []struct {
		name, url, variant, known string
		changed                   bool
	}{
		{"same page", page, same, "", false},
		{"same page, tracking and www", "https://www.loja.example/p/t480/?utm_source=x", same, "gtin:07891234567895", false},
		{"redirected, nothing known", other, same, "", true},
		{"redirected to another product", other, different, "gtin:07891234567895", true},
		{"redirected, product not stated", other, "url:" + other, "gtin:07891234567895", true},
		{"new address of the same product", other, same, "gtin:07891234567895", false},
		{"page reused for another product", page, different, "gtin:07891234567895", true},
	} {
		s, _, sh := monitored()
		sh.url, sh.variant = tc.url, tc.variant
		r, err := s.CheckWatch(context.Background(), monitor.Watch{Kind: monitor.KindPage, Target: page, Last: monitor.State{Item: tc.known}})
		if errors.Is(err, ErrItemChanged) != tc.changed || err != nil && !tc.changed {
			t.Errorf("%s: %v", tc.name, err)
		}
		if err == nil && r.Item != "gtin:07891234567895" {
			t.Errorf("%s: item %q", tc.name, r.Item)
		}
	}
	if code, msg := Describe(ErrItemChanged); code != 422 || msg != ErrItemChanged.Error() {
		t.Errorf("described as %d %q", code, msg)
	}
}

func TestSamePage(t *testing.T) {
	const page = "https://loja.example/produto?id=1&utm_source=a"
	for raw, want := range map[string]bool{
		"https://www.loja.example/produto/?id=1&utm_source=b&ref=x": true,
		"https://loja.example/produto":                              true,
		"https://loja.example/produto?id=2&utm_source=a":            false,
		"https://loja.example/outro?id=1":                           false,
		"https://loja.example/":                                     false,
		"https://loja.example/Produto/fone-bluetooth?id=1":          true,
		"https://loja.example/produtos":                             false,
		"https://loja.example/produto/outro-fone":                   false,
	} {
		if got := samePage(page, raw); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
	if !samePage("https://loja.example/p/1?srsltid=a", "https://loja.example/p/1?srsltid=b") {
		t.Error("a tracking parameter counts as another page")
	}
	if samePage("https://loja.example/", "https://loja.example/p/1") {
		t.Error("the home page leads to a product")
	}
}

// limited refuses what it is asked, as the gateway or the store may.
type limited struct {
	*shop
	err error
}

func (l *limited) LookupOffer(ctx context.Context, ref provider.OfferRef) (commerce.Offer, error) {
	if l.err != nil {
		return commerce.Offer{}, l.err
	}
	return l.shop.LookupOffer(ctx, ref)
}

// A page that the gateway did not ask for says nothing about the product: the
// watch waits a little and keeps what it knows. A limit that the store set is
// another thing. Asking again within a minute would not respect it, so the
// watch slows down as for any failure.
func TestAPageWatchWaitsForThePolicy(t *testing.T) {
	s, st, sh := monitored()
	clock := now
	s.Now = func() time.Time { return clock }
	l := &limited{shop: sh}
	s.Verifier = l
	if _, err := s.WatchProduct(context.Background(), WatchInput{URL: "https://loja.example/p/t480"}); err != nil {
		t.Fatal(err)
	}
	sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
	tick := func() (monitor.Stats, monitor.Watch) {
		t.Helper()
		stats, err := sched.Tick(context.Background())
		ws, err2 := st.ListWatches(context.Background())
		if err := errors.Join(err, err2); err != nil || len(ws) != 1 {
			t.Fatalf("%v %v", ws, err)
		}
		return stats, ws[0]
	}
	_, before := tick()
	for _, why := range []error{provider.ErrRateLimited, provider.ErrUnavailable} {
		l.err = fmt.Errorf("%w: %w", federation.ErrNotAsked, why)
		clock = clock.Add(24 * time.Hour)
		stats, w := tick()
		if stats.Deferred != 1 || stats.Failed != 0 || w.Failures != 0 || w.LastError != "" || !w.NextRunAt.Equal(clock.Add(monitor.BusyDelay)) {
			t.Errorf("%v: %+v, %+v", why, stats, w)
		}
		if w.Last.Price == nil || *w.Last.Price != *before.Last.Price || w.Last.Available == nil || !*w.Last.Available {
			t.Errorf("%v: the watch forgot what it knew: %+v", why, w.Last)
		}
	}
	l.err = provider.ErrRateLimited
	clock = clock.Add(time.Hour)
	if stats, w := tick(); stats.Failed != 1 || w.Failures != 1 || w.NextRunAt.Sub(clock) < time.Hour || w.Last.Price == nil {
		t.Errorf("a limit of the store: %+v, %+v", stats, w)
	}
	l.err = nil
	clock = clock.Add(24 * time.Hour)
	if stats, w := tick(); stats.Checked != 1 || w.Failures != 0 || len(st.Alerts()) != 0 {
		t.Errorf("afterwards: %+v, %+v, %+v", stats, w, st.Alerts())
	}
}
