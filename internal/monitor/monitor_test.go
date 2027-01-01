package monitor

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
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
	as, s := Evaluate(w, Result{OfferID: "o", Price: brl(175000), Available: yes(), ObservedAt: t0}, t0)
	if got := kinds(as); len(got) != 1 || got[0] != AlertBelowTarget {
		t.Fatalf("first under target: %v", got)
	}
	w.Last = s
	// Further drop: price_drop only (already below target).
	as, s = Evaluate(w, Result{OfferID: "o", Price: brl(170000), Available: yes(), ObservedAt: t0.Add(time.Hour)}, t0)
	if got := kinds(as); len(got) != 1 || got[0] != AlertPriceDrop {
		t.Fatalf("drop: %v", got)
	}
	w.Last = s
	// Unconfirmed: no alert and nothing erased.
	as, s = Evaluate(w, Result{OfferID: "o", ObservedAt: t0.Add(2 * time.Hour)}, t0)
	if len(as) != 0 || s.Price == nil || *s.Price != *brl(170000) {
		t.Fatalf("unconfirmed: %v %+v", kinds(as), s)
	}
	// Out of stock, then back: back_in_stock once.
	w.Last = s
	_, s = Evaluate(w, Result{OfferID: "o", Available: no(), ObservedAt: t0.Add(3 * time.Hour)}, t0)
	w.Last = s
	as, _ = Evaluate(w, Result{OfferID: "o", Available: yes(), ObservedAt: t0.Add(4 * time.Hour)}, t0)
	if got := kinds(as); len(got) != 1 || got[0] != AlertBackInStock {
		t.Fatalf("back in stock: %v", got)
	}
	// Available on the first observation is not "back".
	as, _ = Evaluate(Watch{ID: 2}, Result{OfferID: "o", Available: yes(), ObservedAt: t0}, t0)
	if len(as) != 0 {
		t.Fatalf("first availability alerted: %v", kinds(as))
	}
	// Price rising above target and dropping below again: below_target again.
	w = Watch{ID: 3, TargetPrice: brl(180000), Last: State{OfferID: "o", Price: brl(190000)}}
	as, _ = Evaluate(w, Result{OfferID: "o", Price: brl(179900), ObservedAt: t0}, t0)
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
	w, err := st.CreateWatch(context.Background(), Watch{Kind: kind, Target: target, TargetPrice: brl(180000), BaseInterval: time.Hour, CurrentInterval: time.Hour, NextRunAt: at}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// Acceptance: a simulated price change emits exactly one alert, however
// many times the same observation is checked.
func TestSimulatedPriceChangeEmitsOneAlert(t *testing.T) {
	st, src := NewMemoryStore(), &source{price: 199900, at: t0}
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
	if len(st.Alerts()) != 0 {
		t.Fatalf("baseline alerted: %+v", st.Alerts())
	}
	src.price, src.at = 179900, t0.Add(30*time.Minute)
	clock = t0.Add(time.Hour)
	tick()
	if got := kinds(st.Alerts()); len(got) != 2 {
		t.Fatalf("change: %v, want price_drop and below_target", got)
	}
	// The same observation checked again (the source did not refresh).
	for i := range 5 {
		clock = clock.Add(MaxIntervalFactor * time.Hour * time.Duration(i+1))
		tick()
	}
	if len(st.Alerts()) != 2 {
		t.Fatalf("repeated checks re-alerted: %v", kinds(st.Alerts()))
	}
}

// Acceptance: a restart recovers jobs. A worker that claimed a watch and
// died leaves a lease; once it expires another worker runs the watch.
func TestCrashedWorkerJobIsRecovered(t *testing.T) {
	st, src := NewMemoryStore(), &source{price: 179900, at: t0}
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
	st, src := NewMemoryStore(), &source{err: errors.New("provider unavailable")}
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
	st, src := NewMemoryStore(), &source{price: 199900, at: t0}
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
	st := NewMemoryStore()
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
	for _, a := range st.Alerts() {
		if seen[a.DedupKey] {
			t.Fatalf("duplicate alert %s", a.DedupKey)
		}
		seen[a.DedupKey] = true
	}
	if len(st.Alerts()) == 0 || calls < 200 {
		t.Errorf("soak did nothing: %d alerts, %d calls", len(st.Alerts()), calls)
	}
}

func TestPriceAlertsWaitForStock(t *testing.T) {
	w := Watch{ID: 1, TargetPrice: brl(180000), Last: State{OfferID: "o", Price: brl(200000), Available: yes()}}
	step := func(r Result) []AlertKind {
		t.Helper()
		r.OfferID, r.ObservedAt = "o", t0
		as, next := Evaluate(w, r, t0)
		w.Last = next
		return kinds(as)
	}
	if got := step(Result{Price: brl(170000), Available: no()}); len(got) != 0 {
		t.Fatalf("sold out: %v", got)
	}
	// Stock not stated: the last thing confirmed is that it is sold out.
	if got := step(Result{Price: brl(160000)}); len(got) != 0 {
		t.Fatalf("still sold out: %v", got)
	}
	if got := step(Result{Price: brl(160000), Available: yes()}); !slices.Equal(got, []AlertKind{AlertPriceDrop, AlertBelowTarget, AlertBackInStock}) {
		t.Fatalf("back under target: %v", got)
	}
	if got := step(Result{Price: brl(160000), Available: yes()}); len(got) != 0 {
		t.Fatalf("repeated: %v", got)
	}
}

func TestNewTargetIsJudgedAgain(t *testing.T) {
	st, src := NewMemoryStore(), &source{price: 170000, at: t0}
	clock := t0
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return clock }}
	ctx := context.Background()
	w := newWatch(t, st, KindPage, "https://loja.example/p/1", t0) // target 1800.00
	_, _ = s.Tick(ctx)
	if got := kinds(st.Alerts()); len(got) != 1 {
		t.Fatalf("first target: %v", got)
	}
	watch := func(target *commerce.Money) Watch {
		t.Helper()
		got, err := st.CreateWatch(ctx, Watch{Kind: w.Kind, Target: w.Target, TargetPrice: target, NextRunAt: clock}, 0)
		if err != nil || got.ID != w.ID {
			t.Fatalf("%+v %v", got, err)
		}
		return got
	}
	clock = t0.Add(time.Minute)
	if got := watch(nil); got.TargetPrice == nil || !got.NextRunAt.After(clock) {
		t.Fatalf("no target given: nothing changes: %+v", got)
	}
	if got := watch(brl(175000)); *got.TargetPrice != *brl(175000) || got.NextRunAt.After(clock) {
		t.Fatalf("new target: %+v", got)
	}
	_, _ = s.Tick(ctx)
	if got := kinds(st.Alerts()); len(got) != 2 || got[1] != AlertBelowTarget {
		t.Fatalf("price already under the new target: %v", got)
	}
}

func TestRateLimitIsNotAFailure(t *testing.T) {
	st, src := NewMemoryStore(), &source{err: fmt.Errorf("search: %w", ErrBusy)}
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return t0 }}
	newWatch(t, st, KindQuery, "a", t0)
	newWatch(t, st, KindQuery, "b", t0)
	stats, err := s.Tick(context.Background())
	if err != nil || stats.Deferred != 2 || stats.Checked != 0 || stats.Failed != 0 {
		t.Fatalf("%+v %v", stats, err)
	}
	if src.calls != 1 {
		t.Errorf("a busy source was asked %d times in one tick", src.calls)
	}
	ws, _ := st.ListWatches(context.Background())
	for _, w := range ws {
		if w.Failures != 0 || w.LastError != "" || !w.NextRunAt.Equal(t0.Add(BusyDelay)) {
			t.Errorf("watch %+v", w)
		}
	}
}

// A slow batch takes longer than a lease. Another worker must not find any
// of its watches free, and a check that did lose its lease stores nothing.
func TestLeaseCoversEachCheck(t *testing.T) {
	st := NewMemoryStore()
	clock := t0
	ctx := context.Background()
	for _, target := range []string{"a", "b", "c", "d"} {
		newWatch(t, st, KindQuery, target, t0)
	}
	seen := map[string]int{}
	slow := func(took time.Duration) CheckFunc {
		return func(_ context.Context, w Watch) (Result, error) {
			seen[w.Target]++
			clock = clock.Add(took)
			return Result{OfferID: w.Target, Price: brl(100), Available: yes(), ObservedAt: clock}, nil
		}
	}
	s := &Scheduler{Store: st, Check: slow(4 * time.Minute), Now: func() time.Time { return clock }}
	if stats, err := s.Tick(ctx); err != nil || stats.Checked != 4 || len(st.Alerts()) != 4 {
		t.Fatalf("%+v %v, %d alerts", stats, err, len(st.Alerts()))
	}
	for target, n := range seen {
		if n != 1 {
			t.Errorf("%s checked %d times", target, n)
		}
	}

	lost := newWatch(t, st, KindQuery, "lost", clock)
	s.Check = func(ctx context.Context, w Watch) (Result, error) {
		r, err := slow(DefaultLease+time.Second)(ctx, w)
		if got, _ := st.Claim(ctx, clock, DefaultLease, 1); len(got) != 1 || got[0].ID != lost.ID {
			t.Fatalf("the other worker got %+v", got)
		}
		return r, err
	}
	s.Batch = 1
	if stats, err := s.Tick(ctx); err != nil || stats.Alerts != 0 || len(st.Alerts()) != 4 {
		t.Errorf("lost lease: %+v %v, %d alerts", stats, err, len(st.Alerts()))
	}
}

// brokenStore cannot save one watch.
type brokenStore struct {
	*MemoryStore
	target string
}

func (b brokenStore) Complete(ctx context.Context, w Watch, as []Alert) error {
	if w.Target == b.target {
		return errors.New("cannot save")
	}
	return b.MemoryStore.Complete(ctx, w, as)
}

func TestOneBrokenWatchDoesNotStopTheRest(t *testing.T) {
	st, src := NewMemoryStore(), &source{price: 199900, at: t0}
	s := &Scheduler{Store: brokenStore{st, "a"}, Check: src.check, Now: func() time.Time { return t0 }}
	newWatch(t, st, KindQuery, "a", t0)
	newWatch(t, st, KindQuery, "b", t0)
	if _, err := s.Tick(context.Background()); err == nil || src.calls != 2 {
		t.Fatalf("calls = %d, err = %v; want both checked and the error reported", src.calls, err)
	}
}

func TestStoredErrorIsSafe(t *testing.T) {
	st, src := NewMemoryStore(), &source{err: errors.New("dial tcp 10.0.0.5:5432: refused")}
	s := &Scheduler{Store: st, Check: src.check, Now: func() time.Time { return t0 }}
	newWatch(t, st, KindQuery, "a", t0)
	_, _ = s.Tick(context.Background())
	if ws, _ := st.ListWatches(context.Background()); ws[0].LastError != "check failed" {
		t.Errorf("last_error = %q", ws[0].LastError)
	}
	s.Describe = func(error) string { return "provider unavailable" }
	s.Now = func() time.Time { return t0.Add(24 * time.Hour) }
	_, _ = s.Tick(context.Background())
	if ws, _ := st.ListWatches(context.Background()); ws[0].LastError != "provider unavailable" {
		t.Errorf("last_error = %q", ws[0].LastError)
	}
}

func TestOnlyConfirmedChecksCount(t *testing.T) {
	st := NewMemoryStore()
	clock := t0
	var r Result
	s := &Scheduler{Store: st, Check: func(context.Context, Watch) (Result, error) { return r, nil }, Now: func() time.Time { return clock }}
	newWatch(t, st, KindPage, "https://loja.example/p/1", t0)
	for i, tc := range []struct {
		r         Result
		confirmed bool
	}{
		{Result{}, false},
		{Result{Available: yes()}, false}, // in stock at no known price
		{Result{Available: no()}, true},
		{Result{Price: brl(100)}, true},
	} {
		r = tc.r
		clock = clock.Add(100 * time.Hour)
		_, _ = s.Tick(context.Background())
		ws, _ := st.ListWatches(context.Background())
		if got := ws[0].LastConfirmedAt != nil && ws[0].LastConfirmedAt.Equal(clock); got != tc.confirmed || !ws[0].LastSuccessAt.Equal(clock) {
			t.Errorf("case %d: %+v", i, ws[0])
		}
	}
}

// Prices are compared between moments when the offer could be bought.
func TestSoldOutPriceIsNoBaseline(t *testing.T) {
	for _, tc := range []struct {
		name          string
		soldOut, back int64
		want          []AlertKind
	}{
		{"cheaper only than the sold-out price", 12000, 11000, []AlertKind{AlertBackInStock}},
		{"dropped while sold out", 8000, 8000, []AlertKind{AlertPriceDrop, AlertBackInStock}},
	} {
		w := Watch{ID: 1, Last: State{OfferID: "o", Price: brl(10000), Available: yes()}}
		_, w.Last = Evaluate(w, Result{OfferID: "o", Price: brl(tc.soldOut), Available: no(), ObservedAt: t0}, t0)
		as, _ := Evaluate(w, Result{OfferID: "o", Price: brl(tc.back), Available: yes(), ObservedAt: t0}, t0)
		if !slices.Equal(kinds(as), tc.want) || as[0].PreviousPrice == nil || *as[0].PreviousPrice != *brl(10000) {
			t.Errorf("%s: %+v", tc.name, as)
		}
	}
}

// Many watches on one host cannot all run in time. Each still gets its turn,
// and they do not hold up another host.
func TestCrowdedHostStarvesNobody(t *testing.T) {
	st := NewMemoryStore()
	clock := t0
	runs := map[string]int{}
	s := &Scheduler{Store: st, HostGap: 30 * time.Second, Batch: 5, Now: func() time.Time { return clock },
		Check: func(_ context.Context, w Watch) (Result, error) { runs[w.Target]++; return Result{}, nil }}
	add := func(target string) {
		if _, err := st.CreateWatch(context.Background(), Watch{Kind: KindPage, Target: target, BaseInterval: 5 * time.Minute, CurrentInterval: 5 * time.Minute, NextRunAt: t0}, 0); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		add(fmt.Sprintf("https://crowded.example/p/%d", i))
	}
	add("https://quiet.example/p/1")
	for ; clock.Before(t0.Add(time.Hour)); clock = clock.Add(30 * time.Second) {
		if _, err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := runs["https://quiet.example/p/1"]; n < 10 {
		t.Errorf("the quiet host was checked %d times in 1h, want about 12", n)
	}
	for i := range 20 { // 120 visits to share
		if n := runs[fmt.Sprintf("https://crowded.example/p/%d", i)]; n < 5 || n > 7 {
			t.Errorf("crowded page %d was checked %d times, want about 6", i, n)
		}
	}
}

func TestWatchLimit(t *testing.T) {
	st := NewMemoryStore()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			_, _ = st.CreateWatch(context.Background(), Watch{Kind: KindQuery, Target: fmt.Sprint(i)}, 2)
		})
	}
	wg.Wait()
	if ws, _ := st.ListWatches(context.Background()); len(ws) != 2 {
		t.Errorf("%d watches, limit 2", len(ws))
	}
}

// Queries that a provider keeps refusing do not hold up pages.
func TestBusyQueriesDoNotStarvePages(t *testing.T) {
	st := NewMemoryStore()
	clock := t0
	var queries, pages int
	s := &Scheduler{Store: st, HostGap: 30 * time.Second, Now: func() time.Time { return clock },
		Check: func(_ context.Context, w Watch) (Result, error) {
			if w.Kind == KindQuery {
				queries++
				return Result{}, ErrBusy
			}
			pages++
			return Result{}, nil
		}}
	for i := range 25 {
		newWatch(t, st, KindQuery, fmt.Sprint(i), t0)
	}
	newWatch(t, st, KindPage, "https://loja.example/p/1", t0)
	for ; clock.Before(t0.Add(5 * time.Hour)); clock = clock.Add(30 * time.Second) {
		if _, err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if pages < 4 || queries > 5*60+1 {
		t.Errorf("in 5h: %d page checks, want about 5; %d refused queries, want at most one a minute", pages, queries)
	}
}

// Putting a watch off again and again does not hide how late it runs.
func TestLagCountsFromTheFirstDueTime(t *testing.T) {
	st, src := NewMemoryStore(), &source{price: 199900, at: t0}
	clock := t0
	s := &Scheduler{Store: st, HostGap: 30 * time.Second, Check: src.check, Now: func() time.Time { return clock }}
	for i := range 10 {
		newWatch(t, st, KindPage, fmt.Sprintf("https://loja.example/p/%d", i), t0)
	}
	var worst time.Duration
	for ; clock.Before(t0.Add(10 * time.Minute)); clock = clock.Add(30 * time.Second) {
		stats, err := s.Tick(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		worst = max(worst, stats.MaxLag)
	}
	if worst != 9*30*time.Second {
		t.Errorf("worst lag %s, want 4m30s", worst)
	}
}

// The alert about an item without its delivery comes again only after a check
// that says the last one is over.
func TestWhenTheItemAlertIsOver(t *testing.T) {
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	w := Watch{ID: 1, TargetPrice: brl(30000), Last: State{ItemTargetMet: true, ItemOffer: "a"}}
	for name, c := range map[string]struct {
		r    Result
		over bool
	}{
		"another offer has a total":                       {Result{OfferID: "b", Price: brl(35000), Available: yes(), ObservedAt: at}, true},
		"its shop did not answer":                         {Result{OfferID: "b", Price: brl(35000), Available: yes(), ObservedAt: at, LeadUnseen: true}, false},
		"a cheaper total hides it":                        {Result{OfferID: "b", Price: brl(27000), Available: yes(), ObservedAt: at, LeadHidden: true}, false},
		"its total is known, and the item costs the same": {Result{OfferID: "a", Price: brl(31000), Available: yes(), ObservedAt: at, LeadWithin: true}, false},
		"and a dearer one lacks its delivery":             {Result{OfferID: "a", Price: brl(31000), Available: yes(), ObservedAt: at, LeadWithin: true, Undelivered: &Lead{OfferID: "c", Price: *brl(36000), ObservedAt: at}}, false},
		"nothing was confirmed":                           {Result{ObservedAt: at}, false},
	} {
		if _, next := Evaluate(w, c.r, at); next.ItemTargetMet == c.over || (next.ItemOffer == "") != c.over {
			t.Errorf("%s: %+v", name, next)
		}
	}
}
