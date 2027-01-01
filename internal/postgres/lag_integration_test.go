//go:build integration

package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
)

// Measures how late checks run, by the clock on the wall. It is skipped unless
// OCG_MEASURE_LAG says for how long, such as 60s, and it judges nothing: the
// numbers depend on the machine. docs/DEVELOPMENT.md has the ones of one run.
func TestMeasureLag(t *testing.T) {
	raw := os.Getenv("OCG_MEASURE_LAG")
	if raw == "" {
		t.Skip("set OCG_MEASURE_LAG=60s to measure")
	}
	length, err := time.ParseDuration(raw)
	if err != nil {
		t.Fatal(err)
	}
	const (
		watches  = 100 // the default cap
		tick     = time.Second
		interval = 10 * time.Second
		shop     = 50 * time.Millisecond // to answer
	)
	s := monitorStore(t)
	prefix := fmt.Sprintf("itest:%d:", time.Now().UnixNano())
	due := time.Now().UTC()
	for i := range watches {
		w := monitor.Watch{Kind: monitor.KindQuery, Target: fmt.Sprint(prefix, i), BaseInterval: interval, NextRunAt: due}
		if _, err := s.CreateWatch(context.Background(), w, 0); err != nil {
			t.Fatal(err)
		}
	}

	var first, later []time.Duration // the lag of the first check of each watch, and of the others
	check := func(ctx context.Context, w monitor.Watch) (monitor.Result, error) {
		if lag := time.Since(w.NextRunAt); w.LastRunAt == nil {
			first = append(first, lag)
		} else {
			later = append(later, lag)
		}
		select {
		case <-ctx.Done():
			return monitor.Result{}, ctx.Err()
		case <-time.After(shop):
		}
		price := int64(100000)
		if w.Last.Price != nil {
			price = w.Last.Price.AmountMinor
		}
		if (len(first)+len(later))%3 == 0 { // a change, after which checks come sooner
			price++
		}
		in := true
		return monitor.Result{OfferID: w.Target, Price: brlMoney(price), Available: &in, ObservedAt: time.Now().UTC()}, nil
	}
	var logs bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), length)
	defer cancel()
	sched := &monitor.Scheduler{Store: s, Check: check, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
	sched.Run(ctx, tick)

	ticks, worst := 0, time.Duration(0)
	for line := range bytes.Lines(logs.Bytes()) {
		var l struct {
			Msg    string        `json:"msg"`
			MaxLag time.Duration `json:"max_lag"`
		}
		if err := json.Unmarshal(line, &l); err != nil {
			t.Fatal(err)
		}
		if l.Msg == "monitor tick" {
			ticks, worst = ticks+1, max(worst, l.MaxLag)
		}
	}
	if len(first) != watches || len(later) == 0 {
		t.Fatalf("%d of %d watches were checked, and %d again: measure for longer", len(first), watches, len(later))
	}
	show := func(name string, ds []time.Duration) {
		slices.Sort(ds)
		at := func(percent int) time.Duration { return ds[(len(ds)-1)*percent/100].Round(time.Millisecond) }
		t.Logf("%s: %d checks, lag p50 %s, p95 %s, max %s", name, len(ds), at(50), at(95), at(100))
	}
	t.Logf("%d watches for %s: tick %s, interval %s to %s, %d checks a tick, each shop takes %s", watches, length, tick, interval, monitor.MaxIntervalFactor*interval, monitor.DefaultBatch, shop)
	show("all due at once", first)
	show("afterwards", later)
	t.Logf("max_lag in the log of %d ticks: %s", ticks, worst.Round(time.Millisecond))
}
