//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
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

	w, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindQuery, Target: target, TargetPrice: brlMoney(180000), BaseInterval: time.Hour, NextRunAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindQuery, Target: target, BaseInterval: time.Hour, NextRunAt: t0})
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
		if _, err := s.CreateWatch(ctx, monitor.Watch{Kind: monitor.KindPage, Target: fmt.Sprintf("itest:https://loja.example/p/%d", i), BaseInterval: time.Hour, NextRunAt: t0}); err != nil {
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
