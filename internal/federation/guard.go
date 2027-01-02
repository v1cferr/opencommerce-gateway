package federation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// ErrNotAsked means that the gateway refused a call by its own Policy, and the
// provider got no request. It comes with provider.ErrRateLimited or
// provider.ErrUnavailable.
var ErrNotAsked = errors.New("federation: the provider was not asked")

var (
	errLimit  = fmt.Errorf("%w: too many requests: %w", ErrNotAsked, provider.ErrRateLimited)
	errPaused = fmt.Errorf("%w: it failed several times and has a pause: %w", ErrNotAsked, provider.ErrUnavailable)
)

// guard holds one third party to a Policy, whatever is asked of it.
type guard struct {
	timeout time.Duration
	limiter *rate.Limiter
	breaker *breaker
	answers []error
}

func newGuard(p Policy, now func() time.Time) *guard {
	return &guard{
		timeout: p.Timeout, answers: p.Answers,
		limiter: rate.NewLimiter(rate.Limit(p.RatePerSecond), p.Burst),
		breaker: newBreaker(p.FailureThreshold, p.Cooldown, now),
	}
}

// ask makes one call if the policy lets it, and learns from how it ends. It
// never queues behind a limit, and stops waiting for a call that ignores its
// context.
func ask[T any](ctx context.Context, g *guard, call func(context.Context) (T, error)) (T, error) {
	var none T
	ok, trial := g.breaker.allow()
	if !ok {
		return none, errPaused
	}
	if trial {
		defer g.breaker.release()
	}
	if !g.limiter.Allow() {
		return none, errLimit
	}

	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	type out struct {
		v   T
		err error
	}
	done := make(chan out, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- out{err: fmt.Errorf("provider panicked: %v", p)}
			}
		}()
		v, err := call(ctx)
		done <- out{v, err}
	}()

	var res out
	select {
	case res = <-done:
	case <-ctx.Done():
		res = out{err: ctx.Err()}
	}
	if res.err == nil || parent.Err() == nil { // a shorter time than its own says nothing of it
		g.learn(res.err)
	}
	return res.v, res.err
}

// learn tells the breaker what the end of a call says about the provider.
func (g *guard) learn(err error) {
	is := func(target error) bool { return errors.Is(err, target) }
	var unread provider.Unread
	switch {
	case slices.ContainsFunc(g.answers, is): // nothing
	case err == nil, is(provider.ErrPartial), is(provider.ErrNotFound), errors.As(err, &unread):
		// Not found is an answer, and so is a part of one.
		g.breaker.success()
	case is(context.DeadlineExceeded):
		g.breaker.failure()
	case is(provider.ErrRateLimited), is(context.Canceled): // nothing
	default:
		g.breaker.failure()
	}
}

// Lookup holds the reading of pages to a Policy, for each store apart: one that
// fails or is asked too much does not stop the others.
type Lookup struct {
	provider.OfferLookup
	policy Policy
	store  func(rawURL string) string
	now    func() time.Time

	mu     sync.Mutex
	guards map[string]*guard
}

// NewLookup guards p. store names the store that an address belongs to. Without
// a name there is no guard: that is for addresses that p refuses by itself. The
// names have to be few, since each keeps its guard.
func NewLookup(p provider.OfferLookup, policy Policy, store func(rawURL string) string) *Lookup {
	return &Lookup{OfferLookup: p, policy: policy, store: store, now: time.Now, guards: map[string]*guard{}}
}

// LookupOffer reads a page, or refuses with ErrNotAsked.
func (l *Lookup) LookupOffer(ctx context.Context, ref provider.OfferRef) (commerce.Offer, error) {
	name := l.store(ref.URL)
	if name == "" {
		return l.OfferLookup.LookupOffer(ctx, ref)
	}
	l.mu.Lock()
	g, ok := l.guards[name]
	if !ok {
		g = newGuard(l.policy, l.now)
		l.guards[name] = g
	}
	l.mu.Unlock()
	return ask(ctx, g, func(ctx context.Context) (commerce.Offer, error) { return l.OfferLookup.LookupOffer(ctx, ref) })
}

// Quoter holds the quotes of carriers to a Policy.
type Quoter struct {
	provider.ShippingQuoter
	guard *guard
}

// NewQuoter guards p.
func NewQuoter(p provider.ShippingQuoter, policy Policy) *Quoter {
	return &Quoter{ShippingQuoter: p, guard: newGuard(policy, time.Now)}
}

// QuoteShipping asks for quotes, or refuses with ErrNotAsked.
func (q *Quoter) QuoteShipping(ctx context.Context, req provider.ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	type answer struct {
		quotes   []commerce.ShippingQuote
		evidence []commerce.Evidence
	}
	a, err := ask(ctx, q.guard, func(ctx context.Context) (a answer, err error) {
		a.quotes, a.evidence, err = q.ShippingQuoter.QuoteShipping(ctx, req)
		return a, err
	})
	return a.quotes, a.evidence, err
}
