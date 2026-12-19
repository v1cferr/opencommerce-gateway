package monitor

import (
	"context"
	"errors"
	"math/rand/v2"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

var t0 = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func brl(minor int64) *commerce.Money { m, _ := commerce.New(minor, commerce.BRL); return &m }
func yes() *bool                      { b := true; return &b }
func no() *bool                       { b := false; return &b }

func kinds(as []Alert) []AlertKind {
	var out []AlertKind
	for _, a := range as {
		out = append(out, a.Kind)
	}
	return out
}

func TestEvaluate(t *testing.T) {
	w := Watch{ID: 1, TargetPrice: brl(180000)}
	// First confirmed observation already under target.
	as, s := Evaluate(w, Result{OfferID: "o", Price: brl(175000), Available: yes(), ObservedAt: t0})
	if got := kinds(as); len(got) != 1 || got[0] != AlertBelowTarget {
		t.Fatalf("first under target: %v", got)
	}
	w.Last = s
	// Further drop: price_drop only (already below target).
	as, s = Evaluate(w, Result{OfferID: "o", Price: brl(170000), Available: yes(), ObservedAt: t0.Add(time.Hour)})
	if got := kinds(as); len(got) != 1 || got[0] != AlertPriceDrop {
		t.Fatalf("drop: %v", got)
	}
	w.Last = s
	// Unconfirmed: no alert and nothing erased.
	as, s = Evaluate(w, Result{OfferID: "o", ObservedAt: t0.Add(2 * time.Hour)})
	if len(as) != 0 || s.Price == nil || *s.Price != *brl(170000) {
		t.Fatalf("unconfirmed: %v %+v", kinds(as), s)
	}
	// Out of stock, then back: back_in_stock once.
	w.Last = s
	_, s = Evaluate(w, Result{OfferID: "o", Available: no(), ObservedAt: t0.Add(3 * time.Hour)})
	w.Last = s
	as, _ = Evaluate(w, Result{OfferID: "o", Available: yes(), ObservedAt: t0.Add(4 * time.Hour)})
	if got := kinds(as); len(got) != 1 || got[0] != AlertBackInStock {
		t.Fatalf("back in stock: %v", got)
	}
	// Available on the first observation is not "back".
	as, _ = Evaluate(Watch{ID: 2}, Result{OfferID: "o", Available: yes(), ObservedAt: t0})
	if len(as) != 0 {
		t.Fatalf("first availability alerted: %v", kinds(as))
	}
	// Price rising above target and dropping below again: below_target again.
	w = Watch{ID: 3, TargetPrice: brl(180000), Last: State{OfferID: "o", Price: brl(190000)}}
	as, _ = Evaluate(w, Result{OfferID: "o", Price: brl(179900), ObservedAt: t0})
	if got := kinds(as); len(got) != 2 {
		t.Fatalf("cross below target: %v", got)
	}
}

func TestReschedule(t *testing.T) {
	w := Watch{BaseInterval: time.Hour, CurrentInterval: time.Hour}
	w = Reschedule(w, t0, false, nil)
	if w.CurrentInterval != 2*time.Hour || !w.NextRunAt.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("no change: %v %v", w.CurrentInterval, w.NextRunAt)
	}
	for range 10 {
		w = Reschedule(w, t0, false, nil)
	}
	if w.CurrentInterval != MaxIntervalFactor*time.Hour {
		t.Errorf("cap: %v", w.CurrentInterval)
	}
	w = Reschedule(w, t0, true, nil)
	if w.CurrentInterval != time.Hour {
		t.Errorf("change resets: %v", w.CurrentInterval)
	}
	w = Reschedule(w, t0, false, errors.New("boom"))
	w = Reschedule(w, t0, false, errors.New("boom"))
	if w.Failures != 2 || !w.NextRunAt.Equal(t0.Add(4*time.Hour)) || w.CurrentInterval != time.Hour {
		t.Errorf("backoff: failures %d next %v", w.Failures, w.NextRunAt)
	}
	for range 40 {
		w = Reschedule(w, t0, false, errors.New("boom"))
	}
	if w.NextRunAt.Sub(t0) != MaxBackoff {
		t.Errorf("backoff cap: %v", w.NextRunAt.Sub(t0))
	}
	w = Reschedule(w, t0, false, nil)
	if w.Failures != 0 || w.LastError != "" || w.LastSuccessAt == nil {
		t.Errorf("recovery: %+v", w)
	}
}

// memStore keeps the lease semantics of the Postgres store.
type memStore struct {
	mu      sync.Mutex
	watches map[int64]*Watch
	leases  map[int64]time.Time
	alerts  []Alert
	keys    map[string]bool
	nextID  int64
}

func newMem() *memStore {
	return &memStore{watches: map[int64]*Watch{}, leases: map[int64]time.Time{}, keys: map[string]bool{}}
}

func (m *memStore) CreateWatch(_ context.Context, w Watch) (Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.watches {
		if x.Active && x.Kind == w.Kind && x.Target == w.Target {
			return *x, nil
		}
	}
	m.nextID++
	w.ID, w.Active = m.nextID, true
	m.watches[w.ID] = &w
	return w, nil
}

func (m *memStore) ListWatches(context.Context) ([]Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Watch
	for _, w := range m.watches {
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memStore) CountActiveWatches(ctx context.Context) (int, error) {
	ws, _ := m.ListWatches(ctx)
	n := 0
	for _, w := range ws {
		if w.Active {
			n++
		}
	}
	return n, nil
}

func (m *memStore) DeactivateWatch(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.watches[id]
	if !ok || !w.Active {
		return ErrNotFound
	}
	w.Active = false
	return nil
}

func (m *memStore) Claim(_ context.Context, now time.Time, lease time.Duration, n int) ([]Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Watch
	ids := make([]int64, 0, len(m.watches))
	for id := range m.watches {
		ids = append(ids, id)
	}
	// Due order, ties by id, as the Postgres store.
	sort.Slice(ids, func(i, j int) bool {
		a, b := m.watches[ids[i]], m.watches[ids[j]]
		if !a.NextRunAt.Equal(b.NextRunAt) {
			return a.NextRunAt.Before(b.NextRunAt)
		}
		return a.ID < b.ID
	})
	for _, id := range ids {
		w := m.watches[id]
		if len(out) == n || !w.Active || w.NextRunAt.After(now) || m.leases[id].After(now) {
			continue
		}
		m.leases[id] = now.Add(lease)
		out = append(out, *w)
	}
	return out, nil
}

func (m *memStore) Complete(_ context.Context, w Watch, alerts []Alert) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored := m.watches[w.ID]
	w.Active = stored.Active
	*stored = w
	delete(m.leases, w.ID)
	for _, a := range alerts {
		if m.keys[a.DedupKey] {
			continue
		}
		m.keys[a.DedupKey] = true
		a.ID = int64(len(m.alerts) + 1)
		m.alerts = append(m.alerts, a)
	}
	return nil
}

func (m *memStore) ListAlerts(_ context.Context, after int64, limit int) ([]Alert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Alert
	for _, a := range m.alerts {
		if a.ID > after && len(out) < limit {
			out = append(out, a)
		}
	}
	return out, nil
}

// source is a simulated merchant whose price changes over time.
type source struct {
	price int64
	at    time.Time
	err   error
	calls int
}

func (s *source) check(_ context.Context, _ Watch) (Result, error) {
	s.calls++
	if s.err != nil {
		return Result{}, s.err
	}
	return Result{OfferID: "jsonld:https://loja.example/p/t480", Price: brl(s.price), Available: yes(), ObservedAt: s.at}, nil
}

func newWatch(t *testing.T, st Store, kind Kind, target string, at time.Time) Watch {
	t.Helper()
	w, err := st.CreateWatch(context.Background(), Watch{Kind: kind, Target: target, TargetPrice: brl(180000), BaseInterval: time.Hour, CurrentInterval: time.Hour, NextRunAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// Acceptance: a simulated price change emits exactly one alert, however
// many times the same observation is checked.
func TestSimulatedPriceChangeEmitsOneAlert(t *testing.T) {
	st, src := newMem(), &source{price: 199900, at: t0}
	clock := t0
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return clock }}
	newWatch(t, st, KindPage, "https://loja.example/p/t480", t0)

	tick := func() Stats {
		t.Helper()
		stats, err := s.Tick(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return stats
	}
	tick() // baseline: R$1999, above target, no alert
	if len(st.alerts) != 0 {
		t.Fatalf("baseline alerted: %+v", st.alerts)
	}
	src.price, src.at = 179900, t0.Add(30*time.Minute)
	clock = t0.Add(time.Hour)
	tick()
	if got := kinds(st.alerts); len(got) != 2 {
		t.Fatalf("change: %v, want price_drop and below_target", got)
	}
	// The same observation checked again (the source did not refresh).
	for i := range 5 {
		clock = clock.Add(MaxIntervalFactor * time.Hour * time.Duration(i+1))
		tick()
	}
	if len(st.alerts) != 2 {
		t.Fatalf("repeated checks re-alerted: %v", kinds(st.alerts))
	}
}

// Acceptance: a restart recovers jobs. A worker that claimed a watch and
// died leaves a lease; once it expires another worker runs the watch.
func TestCrashedWorkerJobIsRecovered(t *testing.T) {
	st, src := newMem(), &source{price: 179900, at: t0}
	newWatch(t, st, KindQuery, "thinkpad t480", t0)
	if _, err := st.Claim(context.Background(), t0, DefaultLease, 10); err != nil { // the dead worker
		t.Fatal(err)
	}
	clock := t0.Add(time.Minute)
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return clock }}
	if stats, _ := s.Tick(context.Background()); stats.Checked != 0 {
		t.Fatal("a leased watch was run twice")
	}
	clock = t0.Add(DefaultLease + time.Second)
	stats, _ := s.Tick(context.Background())
	if stats.Checked != 1 || src.calls != 1 || stats.MaxLag != DefaultLease+time.Second {
		t.Fatalf("recovery: %+v calls %d", stats, src.calls)
	}
}

func TestFailuresBackOffAndRecover(t *testing.T) {
	st, src := newMem(), &source{err: errors.New("provider unavailable")}
	clock := t0
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return clock }}
	w := newWatch(t, st, KindPage, "https://loja.example/p/1", t0)
	_, _ = s.Tick(context.Background())
	ws, _ := st.ListWatches(context.Background())
	if ws[0].Failures != 1 || !ws[0].NextRunAt.Equal(t0.Add(2*time.Hour)) || ws[0].LastError == "" {
		t.Fatalf("after failure: %+v", ws[0])
	}
	clock, src.err, src.price, src.at = t0.Add(2*time.Hour), nil, 199900, t0
	_, _ = s.Tick(context.Background())
	ws, _ = st.ListWatches(context.Background())
	if ws[0].ID != w.ID || ws[0].Failures != 0 || ws[0].Last.Price == nil {
		t.Fatalf("after recovery: %+v", ws[0])
	}
}

func TestHostGapDefersSecondPageOnSameHost(t *testing.T) {
	st, src := newMem(), &source{price: 199900, at: t0}
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return t0 }, HostGap: 30 * time.Second}
	newWatch(t, st, KindPage, "https://www.loja.example/p/1", t0)
	newWatch(t, st, KindPage, "https://loja.example/p/2", t0)
	newWatch(t, st, KindPage, "https://outra.example/p/3", t0)
	stats, _ := s.Tick(context.Background())
	if stats.Checked != 2 || stats.Deferred != 1 || src.calls != 2 {
		t.Fatalf("stats %+v calls %d", stats, src.calls)
	}
	ws, _ := st.ListWatches(context.Background())
	if !ws[1].NextRunAt.Equal(t0.Add(30*time.Second)) || ws[1].LastRunAt != nil {
		t.Errorf("deferred watch: %+v", ws[1])
	}
}

// Soak: many watches over simulated weeks with flaky sources. Every due
// watch keeps running, nothing is lost, alerts never repeat.
func TestSoak(t *testing.T) {
	st := newMem()
	clock := t0
	var calls int
	prices := map[string]int64{}
	rng := rand.New(rand.NewPCG(1, 2)) // fixed seed: the soak is reproducible
	check := func(_ context.Context, w Watch) (Result, error) {
		calls++
		if rng.IntN(7) == 0 { // one check in seven fails
			return Result{}, errors.New("flaky")
		}
		p := prices[w.Target]
		if p == 0 {
			p = 250000
		}
		if calls%5 == 0 && p > 150000 {
			p -= 1000 // occasional price change
		}
		prices[w.Target] = p
		return Result{OfferID: w.Target, Price: brl(p), Available: yes(), ObservedAt: clock}, nil
	}
	s := &Scheduler{Store: st, Check: check, Now: func() time.Time { return clock }, Batch: 50}
	for i := range 200 {
		newWatch(t, st, KindQuery, "produto "+string(rune('a'+i%26))+string(rune('a'+i/26)), t0)
	}
	for step := range 24 * 21 { // three weeks, hourly ticks
		clock = t0.Add(time.Duration(step) * time.Hour)
		for {
			stats, err := s.Tick(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if stats.Checked+stats.Deferred == 0 {
				break
			}
		}
	}
	ws, _ := st.ListWatches(context.Background())
	for _, w := range ws {
		if w.NextRunAt.Before(clock) || w.LastRunAt == nil {
			t.Fatalf("watch %d fell behind: next %v at %v", w.ID, w.NextRunAt, clock)
		}
		if w.Failures > 5 {
			t.Errorf("watch %d stuck failing: %d", w.ID, w.Failures)
		}
	}
	seen := map[string]bool{}
	for _, a := range st.alerts {
		if seen[a.DedupKey] {
			t.Fatalf("duplicate alert %s", a.DedupKey)
		}
		seen[a.DedupKey] = true
	}
	if len(st.alerts) == 0 || calls < 200 {
		t.Errorf("soak did nothing: %d alerts, %d calls", len(st.alerts), calls)
	}
}
