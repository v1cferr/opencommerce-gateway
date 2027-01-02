package federation

import (
	"sync"
	"time"
)

// breaker is a consecutive-failure circuit breaker. After threshold
// failures in a row it opens for cooldown; then it lets one trial call
// through (half-open) and closes again on success.
type breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time

	failures  int
	openUntil time.Time
	trialOut  bool
}

func newBreaker(threshold int, cooldown time.Duration, now func() time.Time) *breaker {
	return &breaker{threshold: threshold, cooldown: cooldown, now: now}
}

// allow reports whether a call may proceed. In half-open state only one
// trial call is allowed at a time; the caller that got it must release it,
// whatever the outcome.
func (b *breaker) allow() (ok, trial bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failures < b.threshold {
		return true, false
	}
	if b.now().Before(b.openUntil) || b.trialOut {
		return false, false
	}
	b.trialOut = true
	return true, true
}

// paused reports whether a call would be refused, and takes no trial.
func (b *breaker) paused() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.failures >= b.threshold && (b.now().Before(b.openUntil) || b.trialOut)
}

// release ends a trial that proved nothing (refused locally, rate limited
// or cancelled), so the next call can try again.
func (b *breaker) release() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trialOut = false
}

func (b *breaker) success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures, b.trialOut = 0, false
}

func (b *breaker) failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	b.trialOut = false
	if b.failures >= b.threshold {
		b.openUntil = b.now().Add(b.cooldown)
	}
}
