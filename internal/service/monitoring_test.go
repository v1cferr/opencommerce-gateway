package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// shop is a merchant page whose price the test changes.
type shop struct {
	price int64
	at    time.Time
	stock commerce.StockState
}

func (*shop) Info() provider.Info { return provider.Info{ID: "jsonld-verifier"} }
func (s *shop) LookupOffer(_ context.Context, ref provider.OfferRef) (commerce.Offer, error) {
	o := offer("jsonld-verifier", "gtin:7891234567895", "loja.example", s.price, commerce.StatusVerified)
	o.ID, o.URL, o.ObservedAt = "jsonld:"+ref.URL, ref.URL, s.at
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
	s, _ := svc(offer("lomadee", "gtin:7891234567895", "a.example", 189900, commerce.StatusVerified))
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
	if _, err := s.CheckWatch(context.Background(), w.Watch); err == nil {
		t.Error("a check with no sources succeeded")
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
	last := now.Add(-5 * time.Hour)
	w.Watch.LastSuccessAt, w.Watch.CreatedAt = &last, now.Add(-10*time.Hour)
	if err := st.Complete(context.Background(), w.Watch, nil); err != nil {
		t.Fatal(err)
	}
	out, err := s.ListWatches(context.Background(), ListWatchesInput{})
	if err != nil || len(out.Watches) != 1 || !out.Watches[0].Stale {
		t.Fatalf("5h since success on a 1h watch should be stale: %+v %v", out, err)
	}
}

type historyStore struct {
	*memStore
	offers []commerce.Offer
}

func (h historyStore) OfferHistory(_ context.Context, id string, limit int) ([]commerce.Offer, error) {
	if len(h.offers) == 0 || h.offers[0].ID != id {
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
	s.Store = historyStore{memStore: &memStore{}, offers: []commerce.Offer{recent, old}}
	out, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: recent.ID})
	if err != nil || len(out.Points) != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	if out.Points[0].ListPrice.Status != commerce.StatusVerified || out.Points[1].ListPrice.Status != commerce.StatusStale {
		t.Errorf("statuses = %s, %s", out.Points[0].ListPrice.Status, out.Points[1].ListPrice.Status)
	}
	if _, err := s.PriceHistory(context.Background(), PriceHistoryInput{ID: recent.ID, Limit: MaxHistory + 1}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("limit: %v", err)
	}
}
