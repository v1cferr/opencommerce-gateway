//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor/monitortest"
)

func monitorStore(t *testing.T) *MonitorStore {
	t.Helper()
	offers := testStore(t) // opens, migrates
	s := NewMonitorStore(offers.pool)
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM commerce.watches WHERE target LIKE 'itest:%'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM commerce.watches WHERE target LIKE 'itest:%'`)
	})
	return s
}

func brlMoney(minor int64) *commerce.Money { m, _ := commerce.New(minor, commerce.BRL); return &m }

func TestMonitorStoreAcceptance(t *testing.T) {
	s := monitorStore(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	target := fmt.Sprintf("itest:%d", time.Now().UnixNano())

	w, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindQuery, Target: target, TargetPrice: brlMoney(180000), BaseInterval: time.Hour, NextRunAt: t0}, 0)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindQuery, Target: target, BaseInterval: time.Hour, NextRunAt: t0}, 0)
	if err != nil || again.ID != w.ID || again.TargetPrice == nil {
		t.Fatalf("watching twice made another watch: %+v %v", again, err)
	}

	price, at := int64(199900), t0
	check := func(context.Context, monitor.Watch) (monitor.Result, error) {
		avail := true
		return monitor.Result{OfferID: "o-" + target, Price: brlMoney(price), Available: &avail, ObservedAt: at}, nil
	}
	clock := t0
	sched := &monitor.Scheduler{Store: s, Check: check, Now: func() time.Time { return clock }}

	// A worker claims the watch and dies: nobody else runs it until the
	// lease expires; then a new process (new scheduler) recovers it.
	if got, err := s.Claim(ctx, clock, time.Minute, 10); err != nil || len(got) != 1 {
		t.Fatalf("claim: %v %v", got, err)
	}
	if st, err := sched.Tick(ctx); err != nil || st.Checked != 0 {
		t.Fatalf("leased watch ran twice: %+v %v", st, err)
	}
	clock = t0.Add(time.Minute + time.Second)
	if st, err := sched.Tick(ctx); err != nil || st.Checked != 1 {
		t.Fatalf("recovery: %+v %v", st, err)
	}

	// Simulated price change below target: exactly one alert of each
	// kind, however often the same observation is checked again.
	price, at = 179900, clock
	for i := range 4 {
		clock = clock.Add(time.Duration(monitor.MaxIntervalFactor*(i+1)) * time.Hour)
		if _, err := sched.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	alerts, err := s.ListAlerts(ctx, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var mine []monitor.Alert
	for _, a := range alerts {
		if a.WatchID == w.ID {
			mine = append(mine, a)
		}
	}
	if len(mine) != 2 || mine[0].Price.AmountMinor != 179900 || mine[0].PreviousPrice.AmountMinor != 199900 {
		t.Fatalf("alerts = %+v", mine)
	}
	ws, _ := s.ListWatches(ctx)
	var got monitor.Watch
	for _, x := range ws {
		if x.ID == w.ID {
			got = x
		}
	}
	if got.Last.Price == nil || got.Last.Price.AmountMinor != 179900 || got.LastSuccessAt == nil || got.Failures != 0 {
		t.Errorf("stored state = %+v", got)
	}

	if err := s.DeactivateWatch(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeactivateWatch(ctx, w.ID); !errors.Is(err, monitor.ErrNotFound) {
		t.Errorf("second deactivate: %v", err)
	}
}

// Two workers claiming at once never get the same watch.
func TestConcurrentClaims(t *testing.T) {
	s := monitorStore(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Add(-time.Hour)
	for i := range 40 {
		if _, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindPage, Target: fmt.Sprintf("itest:https://loja.example/p/%d", i), BaseInterval: time.Hour, NextRunAt: t0}, 0); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seen := map[int64]int{}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				got, err := s.Claim(ctx, time.Now().UTC(), time.Minute, 3)
				if err != nil {
					t.Error(err)
					return
				}
				if len(got) == 0 {
					return
				}
				mu.Lock()
				for _, w := range got {
					seen[w.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) < 40 {
		t.Errorf("claimed %d watches, want 40", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("watch %d claimed %d times", id, n)
		}
	}
}

func TestMonitorStoreLeaseAndTarget(t *testing.T) {
	s := monitorStore(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	target := fmt.Sprintf("itest:%d", time.Now().UnixNano())
	in := monitor.Watch{Kind: monitor.KindQuery, Target: target, TargetPrice: brlMoney(180000), BaseInterval: time.Hour, NextRunAt: t0}
	w, err := s.CreateWatch(ctx, in, 0)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(at time.Time) monitor.Watch {
		t.Helper()
		got, err := s.Claim(ctx, at, time.Minute, 1)
		if err != nil || len(got) != 1 || got[0].ID != w.ID || got[0].LeaseUntil == nil {
			t.Fatalf("claim: %+v %v", got, err)
		}
		return got[0]
	}
	alert := []monitor.Alert{{WatchID: w.ID, Kind: monitor.AlertPriceDrop, OfferID: "o", ObservedAt: t0, DedupKey: target}}

	// A worker whose lease expired and was taken over stores nothing.
	first := claim(t0)
	second := claim(t0.Add(2 * time.Minute))
	if err := s.Complete(ctx, first, alert); !errors.Is(err, monitor.ErrLeaseLost) {
		t.Fatalf("expired lease: %v", err)
	}
	// The error is cut between characters, and everything round-trips.
	second.LastError = strings.Repeat("a", 499) + "ção\x00"
	second.LastConfirmedAt, second.Last = &t0, monitor.State{OfferID: "o", Item: "gtin:07891234567895", Price: brlMoney(170000), TargetMet: true}
	if err := s.Complete(ctx, second, nil); err != nil {
		t.Fatal(err)
	}
	third := claim(t0.Add(4 * time.Minute))
	if third.LastError != strings.Repeat("a", 499) || !third.LastConfirmedAt.Equal(t0) || third.Last.Item != "gtin:07891234567895" || !third.Last.TargetMet {
		t.Errorf("stored = %+v", third)
	}

	// Watching again without a target, or with the same one, changes nothing.
	for _, p := range []*commerce.Money{nil, brlMoney(180000)} {
		in.TargetPrice = p
		if got, err := s.CreateWatch(ctx, in, 0); err != nil || got.ID != w.ID || got.TargetPrice.AmountMinor != 180000 || got.LeaseUntil == nil {
			t.Fatalf("%+v %v", got, err)
		}
	}
	// A new target is judged from scratch: the check in progress is dropped.
	in.TargetPrice, in.NextRunAt = brlMoney(175000), t0.Add(5*time.Minute)
	got, err := s.CreateWatch(ctx, in, 0)
	if err != nil || got.ID != w.ID || got.TargetPrice.AmountMinor != 175000 || got.Last.TargetMet || !got.NextRunAt.Equal(in.NextRunAt) {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.Complete(ctx, third, alert); !errors.Is(err, monitor.ErrLeaseLost) {
		t.Fatalf("check of the old target: %v", err)
	}
	as, err := s.ListAlerts(ctx, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range as {
		if a.WatchID == w.ID {
			t.Errorf("alert from a lost lease: %+v", a)
		}
	}
}

func TestWatchLimitHoldsUnderConcurrency(t *testing.T) {
	s := monitorStore(t)
	ctx := context.Background()
	before, err := s.ListWatches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	limit, prefix := len(before)+2, fmt.Sprintf("itest-limit:%d:", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.watches WHERE starts_with(target, $1)`, prefix)
	})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			w := monitor.Watch{Kind: monitor.KindQuery, Target: fmt.Sprint(prefix, i), BaseInterval: time.Hour, NextRunAt: time.Now()}
			if _, err := s.CreateWatch(ctx, w, limit); err != nil && !errors.Is(err, monitor.ErrLimit) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	after, err := s.ListWatches(ctx)
	if err != nil || len(after) != limit {
		t.Fatalf("%d active watches, limit %d: %v", len(after), limit, err)
	}
	// Watching one of them again is not a new watch.
	last := after[len(after)-1]
	if got, err := s.CreateWatch(ctx, last, limit); err != nil || got.ID != last.ID {
		t.Errorf("existing watch at the limit: %+v %v", got, err)
	}
}

func TestClaimTakesTheLongestUncheckedFirst(t *testing.T) {
	s := monitorStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	prefix := fmt.Sprintf("itest-order:%d:", now.UnixNano())
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.watches WHERE starts_with(target, $1)`, prefix)
	})
	// next_run_at says the opposite of last_run_at. Both are older than any
	// other test's.
	for i, lastRun := range []any{now.AddDate(-20, 0, 0), now.AddDate(-30, 0, 0), nil} {
		w, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindQuery, Target: fmt.Sprint(prefix, i), BaseInterval: time.Hour, NextRunAt: now.AddDate(-10, 0, i)}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(ctx, `UPDATE commerce.watches SET last_run_at = $2 WHERE id = $1`, w.ID, lastRun); err != nil {
			t.Fatal(err)
		}
	}
	at := now.AddDate(-9, 0, 0)
	for _, n := range []int{1, 3} { // which are taken, and in which order they come
		var order []string
		for len(order) < 3 {
			got, err := s.Claim(ctx, at, time.Minute, n)
			if err != nil || len(got) == 0 {
				t.Fatalf("claimed %v, then %v %v", order, got, err)
			}
			for _, w := range got {
				order = append(order, strings.TrimPrefix(w.Target, prefix))
			}
		}
		if strings.Join(order, " ") != "2 1 0" {
			t.Errorf("claimed %v by %d, want 2 1 0", order, n)
		}
		at = at.Add(time.Hour) // the leases expired
	}
}

// Watches of one product for other places, models or conditions are other
// watches, and their context survives a restart.
func TestDeliveredWatchesArePersisted(t *testing.T) {
	s := monitorStore(t)
	ctx := context.Background()
	target := fmt.Sprintf("itest:%d", time.Now().UnixNano())
	t0 := time.Now().UTC().Truncate(time.Microsecond)
	base := monitor.Watch{Kind: monitor.KindQuery, Target: target, PriceBasis: "item", TargetPrice: brlMoney(29999), BaseInterval: time.Hour, NextRunAt: t0}
	delivered, elsewhere, model, isNew := base, base, base, base
	delivered.PriceBasis, delivered.CEP = "delivered", "13560000"
	elsewhere.PriceBasis, elsewhere.CEP = "delivered", "01001000"
	model.MPN, isNew.NewOnly = "AB01-04640100", true
	ids := map[int64]bool{}
	for range 2 {
		for _, w := range []monitor.Watch{base, delivered, elsewhere, model, isNew} {
			got, err := s.CreateWatch(ctx, w, 0)
			if err != nil {
				t.Fatal(err)
			}
			if !monitor.SameTarget(got, w) {
				t.Errorf("stored %+v, want %+v", got, w)
			}
			ids[got.ID] = true
		}
	}
	if len(ids) != 5 {
		t.Fatalf("%d watches, want 5", len(ids))
	}
	bad := base
	bad.PriceBasis = "delivered" // without a CEP
	if _, err := s.CreateWatch(ctx, bad, 0); err == nil {
		t.Error("stored a delivered watch without a CEP")
	}

	// The alert for an unconfirmed total is raised once, also by the next
	// process, and again after the item was dearer.
	w, _ := s.CreateWatch(ctx, delivered, 0)
	price, clock := int64(27900), t0
	check := func(_ context.Context, w monitor.Watch) (monitor.Result, error) {
		if w.ID != 0 && w.CEP == "13560000" {
			return monitor.Result{ObservedAt: clock, Undelivered: &monitor.Lead{OfferID: "o", Price: *brlMoney(price), ObservedAt: clock}}, nil
		}
		return monitor.Result{ObservedAt: clock}, nil
	}
	count := func() (n int) {
		as, err := s.ListAlerts(ctx, 0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range as {
			if a.WatchID == w.ID {
				n++
				if a.Kind != monitor.AlertItemBelowTarget || a.PriceBasis != "delivered" {
					t.Errorf("alert = %+v", a)
				}
			}
		}
		return n
	}
	for i, step := range []struct {
		price int64
		want  int
	}{{27900, 1}, {27900, 1}, {31000, 1}, {27900, 2}} {
		price, clock = step.price, t0.Add(time.Duration(i*24)*time.Hour)
		restarted := &monitor.Scheduler{Store: s, Check: check, Now: func() time.Time { return clock }}
		if _, err := restarted.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		if got := count(); got != step.want {
			t.Fatalf("step %d: %d alerts, want %d", i, got, step.want)
		}
	}
	// Which offer it was about is remembered, for when its shop is down.
	got, err := s.CreateWatch(ctx, delivered, 0)
	if err != nil || got.Last.ItemOffer != "o" || !got.Last.ItemTargetMet || got.Last.ItemSeenAt == nil || !got.Last.ItemSeenAt.Equal(clock) {
		t.Errorf("last = %+v, %v", got.Last, err)
	}
}

// The shop of the first item is gone for 30 days, and each day another
// process makes the check. The time of last sight is what it has to go by.
func TestSecondItemIsToldAcrossRestarts(t *testing.T) {
	s, ctx := monitorStore(t), context.Background()
	t0 := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC) // nothing else is due then
	w, err := s.CreateWatch(ctx, monitor.Watch{
		Kind: monitor.KindQuery, Target: fmt.Sprintf("itest:%d", time.Now().UnixNano()), PriceBasis: "delivered", CEP: "01001000",
		TargetPrice: brlMoney(29999), BaseInterval: time.Hour, NextRunAt: t0,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for day := range 31 {
		clock := t0.AddDate(0, 0, day)
		check := func(_ context.Context, w monitor.Watch) (monitor.Result, error) {
			if day == 0 {
				return monitor.Result{ObservedAt: clock, Undelivered: &monitor.Lead{OfferID: "first", Price: *brlMoney(25000), ObservedAt: clock}}, nil
			}
			return monitor.Result{
				ObservedAt: clock, Undelivered: &monitor.Lead{OfferID: "second", Price: *brlMoney(26000), ObservedAt: clock},
				LeadUnseen: w.Last.ItemOffer == "first", LeadFound: w.Last.ItemOffer == "second",
			}, nil
		}
		process := &monitor.Scheduler{Store: s, Check: check, Now: func() time.Time { return clock }}
		if st, err := process.Tick(ctx); err != nil || st.Checked != 1 {
			t.Fatalf("day %d: %+v %v", day, st, err)
		}
	}
	as, err := s.ListAlerts(ctx, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range as {
		if a.WatchID == w.ID {
			got = append(got, a.OfferID)
		}
	}
	if !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("alerts about %v, want one for each", got)
	}
}

// migrateTo brings the schema to a version, up or down.
func migrateTo(t *testing.T, s *MonitorStore, version int64) {
	t.Helper()
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDBFromPool(s.pool)
	defer func() { _ = db.Close() }()
	p, err := goose.NewProvider(goose.DialectPostgres, db, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.DownTo(context.Background(), version); err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpTo(context.Background(), version); err != nil {
		t.Fatal(err)
	}
}

// A watch that told an item before its time was stored is kept, and starts to
// wait for that shop at its next check.
func TestWatchFromBeforeTheTimeOfLastSight(t *testing.T) {
	s, ctx := monitorStore(t), context.Background()
	t.Cleanup(func() { _, _ = Migrate(ctx, s.pool, slog.New(slog.DiscardHandler)) })
	w, err := s.CreateWatch(ctx, monitor.Watch{
		Kind: monitor.KindQuery, Target: fmt.Sprintf("itest:%d", time.Now().UnixNano()), PriceBasis: "delivered", CEP: "01001000",
		TargetPrice: brlMoney(29999), BaseInterval: time.Hour, NextRunAt: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	migrateTo(t, s, 5)
	if _, err := s.pool.Exec(ctx, `UPDATE commerce.watches SET last_item_target_met = true, last_item_offer_id = 'first' WHERE id = $1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, s.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Claim(ctx, w.NextRunAt, time.Minute, 1)
	if err != nil || len(got) != 1 || got[0].ID != w.ID || !got[0].Last.ItemTargetMet || got[0].Last.ItemSeenAt != nil {
		t.Fatalf("after the migration: %+v %v", got, err)
	}
	second := monitor.Result{Undelivered: &monitor.Lead{OfferID: "second", Price: *brlMoney(26000)}, LeadUnseen: true}
	as, next := monitor.Evaluate(got[0], second, w.NextRunAt)
	if len(as) != 0 || next.ItemSeenAt == nil || next.ItemOffer != "first" {
		t.Fatalf("first check: %+v %+v", as, next)
	}
	got[0].Last = next
	if as, _ = monitor.Evaluate(got[0], second, w.NextRunAt.Add(48*time.Hour)); len(as) != 1 || as[0].OfferID != "second" {
		t.Errorf("48 hours later: %+v", as)
	}
}

// 00004 was changed after it was published. A database that ran either form
// of it ends with the same columns.
func TestItemOfferColumnOnEitherDatabase(t *testing.T) {
	s, ctx := monitorStore(t), context.Background()
	for name, before := range map[string]string{
		"without the column": `ALTER TABLE commerce.watches DROP COLUMN last_item_offer_id`,
		"with it":            `SELECT 1`,
	} {
		migrateTo(t, s, 5)
		for _, q := range []string{before, `DELETE FROM goose_db_version WHERE version_id = 5`} {
			if _, err := s.pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Migrate(ctx, s.pool, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := s.pool.Exec(ctx, `SELECT last_item_offer_id FROM commerce.watches LIMIT 1`); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The soak of the memory store, shorter, against the real one.
func TestSoak(t *testing.T) {
	s := monitorStore(t)
	clean := func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM commerce.watches WHERE target LIKE '%' || $1 || '%'`, monitortest.Domain)
	}
	clean()
	t.Cleanup(clean)
	monitortest.Soak(t, s, 30, 14)
}
