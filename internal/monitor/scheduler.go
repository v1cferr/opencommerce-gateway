package monitor

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

// CheckFunc runs one check of a watch.
type CheckFunc func(ctx context.Context, w Watch) (Result, error)

// Scheduler claims due watches and runs their checks.
type Scheduler struct {
	Store  Store
	Check  CheckFunc
	Logger *slog.Logger
	Now    func() time.Time
	// Lease is how long a claimed watch stays reserved; a crashed
	// worker's watches are taken again after it.
	Lease time.Duration
	// Batch bounds the watches claimed per tick.
	Batch int
	// HostGap is the minimum time between two page checks on one host.
	HostGap time.Duration
	// CheckTimeout bounds one check.
	CheckTimeout time.Duration

	lastHit map[string]time.Time
}

// Defaults for a gateway process.
const (
	DefaultLease        = 5 * time.Minute
	DefaultBatch        = 20
	DefaultHostGap      = 30 * time.Second
	DefaultCheckTimeout = 30 * time.Second
)

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// Stats is what one tick did. Lag measures freshness: how late checks
// ran after they were due.
type Stats struct {
	Checked, Failed, Deferred, Alerts int
	MaxLag                            time.Duration
}

// Tick claims due watches and checks them one by one.
func (s *Scheduler) Tick(ctx context.Context) (Stats, error) {
	var st Stats
	lease, batch := s.Lease, s.Batch
	if lease <= 0 {
		lease = DefaultLease
	}
	if batch <= 0 {
		batch = DefaultBatch
	}
	if s.lastHit == nil {
		s.lastHit = map[string]time.Time{}
	}
	start := s.now()
	due, err := s.Store.Claim(ctx, start, lease, batch)
	if err != nil {
		return st, err
	}
	for _, w := range due {
		if err := ctx.Err(); err != nil {
			return st, err // leases expire; the watches are taken again
		}
		now := s.now()
		if lag := now.Sub(w.NextRunAt); lag > st.MaxLag {
			st.MaxLag = lag
		}
		if host := pageHost(w); host != "" && s.HostGap > 0 {
			if last, ok := s.lastHit[host]; ok && now.Sub(last) < s.HostGap {
				w.NextRunAt = last.Add(s.HostGap)
				if err := s.Store.Complete(ctx, w, nil); err != nil {
					return st, err
				}
				st.Deferred++
				continue
			}
			s.lastHit[host] = now
		}
		alerts, err := s.run(ctx, &w, now)
		if err != nil {
			return st, err
		}
		st.Checked++
		st.Alerts += alerts
		if w.Failures > 0 {
			st.Failed++
		}
	}
	return st, nil
}

func (s *Scheduler) run(ctx context.Context, w *Watch, now time.Time) (int, error) {
	timeout := s.CheckTimeout
	if timeout <= 0 {
		timeout = DefaultCheckTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	r, err := s.Check(cctx, *w)
	cancel()
	if err != nil {
		*w = Reschedule(*w, now, false, err)
		s.logger().WarnContext(ctx, "watch check failed", "watch", w.ID, "failures", w.Failures, "next_run_at", w.NextRunAt, "error", err)
		return 0, s.Store.Complete(ctx, *w, nil)
	}
	alerts, next := Evaluate(*w, r)
	changed := changedState(w.Last, next)
	w.Last = next
	*w = Reschedule(*w, now, changed, nil)
	if err := s.Store.Complete(ctx, *w, alerts); err != nil {
		return 0, err
	}
	s.logger().InfoContext(ctx, "watch checked", "watch", w.ID, "changed", changed, "alerts", len(alerts), "next_run_at", w.NextRunAt)
	return len(alerts), nil
}

// Run ticks every interval until ctx ends.
func (s *Scheduler) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		st, err := s.Tick(ctx)
		switch {
		case errors.Is(err, context.Canceled):
			return
		case err != nil:
			s.logger().ErrorContext(ctx, "monitor tick failed", "error", err)
		case st.Checked+st.Deferred > 0:
			s.logger().InfoContext(ctx, "monitor tick", "checked", st.Checked, "failed", st.Failed, "deferred", st.Deferred, "alerts", st.Alerts, "max_lag", st.MaxLag)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func pageHost(w Watch) string {
	if w.Kind != KindPage {
		return ""
	}
	u, err := url.Parse(w.Target)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
