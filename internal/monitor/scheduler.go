package monitor

import (
	"context"
	"errors"
	"fmt"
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
	// Describe turns a check's error into the message clients see. Without
	// it they see a generic one.
	Describe func(error) string
	Now      func() time.Time
	// Lease is how long a claimed watch stays reserved; a crashed
	// worker's watches are taken again after it.
	Lease time.Duration
	// Batch bounds the watches checked per tick.
	Batch int
	// HostGap is the minimum time between two page checks on one host.
	HostGap time.Duration
	// CheckTimeout bounds one check.
	CheckTimeout time.Duration

	// free is when each source may be asked again, due when each postponed
	// watch should have run.
	free map[string]time.Time
	due  map[int64]time.Time
}

// Defaults for a gateway process.
const (
	DefaultLease        = 5 * time.Minute
	DefaultBatch        = 20
	DefaultHostGap      = 30 * time.Second
	DefaultCheckTimeout = 30 * time.Second
	// BusyDelay is how soon a watch that met a rate limit is tried again.
	// It is below the tick interval, so that no tick finds nothing due.
	BusyDelay = 50 * time.Second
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

// Tick checks due watches one by one, up to Batch, not counting those put
// off because their source needs a pause. Each is claimed right
// before its check, so a slow batch cannot outlive a lease. What goes wrong
// with one watch does not stop the others.
func (s *Scheduler) Tick(ctx context.Context) (Stats, error) {
	var st Stats
	lease, batch := s.Lease, s.Batch
	if lease <= 0 {
		lease = DefaultLease
	}
	if batch <= 0 {
		batch = DefaultBatch
	}
	if s.free == nil {
		s.free, s.due = map[string]time.Time{}, map[int64]time.Time{}
	}
	var errs []error
	for busy := 0; st.Checked+busy+len(errs) < batch; {
		if err := ctx.Err(); err != nil {
			return st, err
		}
		now := s.now()
		due, err := s.Store.Claim(ctx, now, lease, 1)
		if err != nil {
			return st, errors.Join(append(errs, err)...)
		}
		if len(due) == 0 {
			break
		}
		if free := s.free[sourceOf(due[0])]; free.After(now) {
			err = s.postpone(ctx, due[0], free, &st)
		} else {
			deferred := st.Deferred
			err = s.step(ctx, due[0], now, &st)
			busy += st.Deferred - deferred
		}
		switch {
		case ctx.Err() != nil:
			return st, ctx.Err() // the lease expires; the watch is taken again
		case errors.Is(err, ErrLeaseLost):
			s.logger().InfoContext(ctx, "watch changed during its check; outcome dropped", "watch", due[0].ID)
		case err != nil:
			errs = append(errs, fmt.Errorf("watch %d: %w", due[0].ID, err))
		}
	}
	return st, errors.Join(errs...)
}

// sourceOf names what a check of w asks: a page's host, or the providers that
// all queries share.
func sourceOf(w Watch) string {
	if w.Kind == KindQuery {
		return "providers"
	}
	return "host " + pageHost(w)
}

// postpone puts w off without a failure. Its original due time is kept for
// MaxLag; forgetting it in a restart only understates that.
func (s *Scheduler) postpone(ctx context.Context, w Watch, until time.Time, st *Stats) error {
	if _, ok := s.due[w.ID]; !ok {
		s.due[w.ID] = w.NextRunAt
	}
	st.Deferred++
	w.NextRunAt = until
	return s.Store.Complete(ctx, w, nil)
}

// step runs one claimed watch, or defers it when its source is busy.
func (s *Scheduler) step(ctx context.Context, w Watch, now time.Time, st *Stats) error {
	if w.Kind == KindPage && s.HostGap > 0 {
		s.free[sourceOf(w)] = now.Add(s.HostGap)
	}
	timeout := s.CheckTimeout
	if timeout <= 0 {
		timeout = DefaultCheckTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	r, err := s.Check(cctx, w)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err() // shutting down is not a failure of the watch
	}
	if errors.Is(err, ErrBusy) {
		// The other watches of this source would be refused as well.
		s.free[sourceOf(w)] = now.Add(BusyDelay)
		return s.postpone(ctx, w, now.Add(BusyDelay), st)
	}
	due, ok := s.due[w.ID]
	if !ok {
		due = w.NextRunAt
	}
	delete(s.due, w.ID)
	st.MaxLag = max(st.MaxLag, now.Sub(due))
	st.Checked++
	if err != nil {
		st.Failed++
		w = Reschedule(w, now, false, err)
		// The stored error is shown to clients, so it holds only what
		// Describe says; the cause goes to the log.
		w.LastError = "check failed"
		if s.Describe != nil {
			w.LastError = s.Describe(err)
		}
		s.logger().WarnContext(ctx, "watch check failed", "watch", w.ID, "failures", w.Failures, "next_run_at", w.NextRunAt, "error", err)
		return s.Store.Complete(ctx, w, nil)
	}
	price, lead := kept(w, r, now)
	confirmed := r.confirmed() && !price && !lead
	alerts, next := Evaluate(w, r, now)
	changed := changedState(w.Last, next)
	w.Last = next
	if confirmed {
		w.LastConfirmedAt = &now
	}
	// Confirming nothing is no reason to look less often.
	w = Reschedule(w, now, changed || !confirmed, nil)
	if err := s.Store.Complete(ctx, w, alerts); err != nil {
		return err
	}
	st.Alerts += len(alerts)
	s.logger().InfoContext(ctx, "watch checked", "watch", w.ID, "changed", changed, "alerts", len(alerts), "next_run_at", w.NextRunAt)
	return nil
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
