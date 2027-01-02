package federation

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// Few sources are always all asked: there is nothing to win by leaving one out.
const Few = 3

// few merchants are too little to compare. Then also those are asked that seem to
// have nothing: what says so may be wrong.
const few = 2

// plan is how far a strategy goes.
type plan struct {
	// merchants with something that serves are enough to ask nobody else. Zero is
	// never enough. Between few and this, only those are asked that may have it.
	merchants int
	// The second round has what is left of total, and no more than again.
	total, again time.Duration
	// hurry also ends the first round at total. Otherwise each source has the time
	// of its own policy.
	hurry bool
}

// All are below the limit of the API for a request, which is 30 seconds.
var plans = map[provider.Strategy]plan{
	provider.Fast:          {merchants: 2, total: 6 * time.Second, again: 3 * time.Second, hurry: true},
	provider.Balanced:      {merchants: 5, total: 20 * time.Second, again: 5 * time.Second},
	provider.Comprehensive: {total: 27 * time.Second, again: 10 * time.Second},
}

const (
	// leastTime is what a second round needs to be worth it.
	leastTime = 2 * time.Second
	// scoutTime is for all lists together. Of one that takes longer nothing is
	// known, as if it were not there.
	scoutTime = time.Second
)

// repeatAfter is how long a source that had nothing stays out of the second
// round too: it just said so.
const repeatAfter = time.Hour

// Reason says why a source was not asked.
type Reason string

const (
	// ReasonNothingListed: no page in its own list of products has the words.
	ReasonNothingListed Reason = "nothing_listed"
	// ReasonNothingBefore: it was asked the same a short time ago, and had nothing.
	ReasonNothingBefore Reason = "nothing_before"
	// ReasonSharedLimit: its platform has one limit for all of its stores, and
	// others have more that fits.
	ReasonSharedLimit Reason = "shared_limit"
	// ReasonNotKept: the answer is to be kept, and its terms do not allow that.
	ReasonNotKept Reason = "not_kept"
)

// NotAsked is a source that could have been asked, and was not.
type NotAsked struct {
	ProviderID string `json:"provider_id"`
	Reason     Reason `json:"reason" jsonschema:"nothing_listed: no page in the shop's own list of products has these words; nothing_before: it was asked the same a short time ago and had nothing; shared_limit: its platform has one limit for all its shops, and others are more likely to have it; not_kept: its terms do not allow to keep the answer"`
	// AsOf is when what the reason says was seen.
	AsOf *time.Time `json:"as_of,omitempty" jsonschema:"when the list was read, or the shop was asked"`
}

// WithList says where to look up what a source sells before it is asked. Its
// Policy has to have Asks.
func WithList(providerID string, s provider.Scout) Option {
	return func(o *options) { o.lists[providerID] = s }
}

// Everyone asks every source each time.
func Everyone() Option { return func(o *options) { o.everyone = true } }

// left is a source that the first round leaves out, and why. The second leaves it
// out too when it is out for good.
type left struct {
	*guarded
	why  NotAsked
	good bool
}

// choose says which sources to ask first. It leaves out those of which something
// says that they have nothing. Not to know is no reason to leave one out.
func (r *Router) choose(ctx context.Context, sources []*guarded, q provider.SearchQuery) (first []*guarded, later []left) {
	if r.everyone || q.Aim == nil || len(sources) <= Few {
		return sources, nil
	}
	sights := make([]provider.Sight, len(sources)) // the zero value knows nothing
	var wg sync.WaitGroup
	look, cancel := context.WithTimeout(ctx, r.scout)
	defer cancel()
	for i, g := range sources {
		if g.asks && g.list != nil {
			wg.Go(func() {
				if s, err := g.list.Scout(look, q); err == nil && !g.past.wrong(s.At) {
					sights[i] = s
				}
			})
		}
	}
	wg.Wait()
	leave := func(g *guarded, why Reason, at time.Time) {
		n := NotAsked{ProviderID: g.p.Info().ID, Reason: why}
		if at = at.UTC(); !at.IsZero() {
			n.AsOf = &at
		}
		later = append(later, left{g, n, why == ReasonNothingBefore && r.now().Sub(at) < repeatAfter})
	}
	shared := map[string][]int{}
	room := map[string]int{}
	for i, g := range sources {
		if s := sights[i]; !s.At.IsZero() && s.Near == 0 {
			leave(g, ReasonNothingListed, s.At)
			continue
		}
		if at, had := g.past.nothing(q.Aim.Question, q.Limit); g.asks && had {
			leave(g, ReasonNothingBefore, at)
			continue
		}
		// One that has a pause is not called, and takes no place from another.
		if s, ok := g.p.(provider.Sharer); ok && !g.breaker.paused() {
			limit, n := s.Shared(q)
			shared[limit], room[limit] = append(shared[limit], i), n
			continue
		}
		first = append(first, g)
	}
	for limit, of := range shared {
		slices.SortStableFunc(of, func(a, b int) int {
			return cmp.Or(cmp.Compare(sights[b].Fits, sights[a].Fits), cmp.Compare(sights[b].Near, sights[a].Near),
				cmp.Compare(sources[b].past.rate(), sources[a].past.rate()), a-b)
		})
		for n, i := range of {
			if n < room[limit] {
				first = append(first, sources[i])
			} else {
				leave(sources[i], ReasonSharedLimit, time.Time{})
			}
		}
	}
	if len(first) == 0 {
		return sources, nil
	}
	return first, later
}

// worth reports whether one that was left out is worth asking, after the first
// round brought merchants with something that serves.
func (p plan) worth(l left, merchants int, brief bool) bool {
	switch {
	case p.merchants == 0:
		return true
	case l.good || merchants >= p.merchants || brief && merchants > 0:
		return false
	}
	return merchants < few || l.why.Reason == ReasonSharedLimit
}

// serving counts the merchants with something that serves.
func serving(answers []answer, q provider.SearchQuery) int {
	merchants := map[string]bool{}
	for _, a := range answers {
		for _, o := range a.offers {
			if q.Aim.Serves(o) {
				merchants[o.Merchant.Domain] = true
			}
		}
	}
	return len(merchants)
}

// askAgain asks those that were left out and are worth it, in the time that the question still
// has. Without enough of it they stay out. out are those that do.
func (r *Router) askAgain(parent context.Context, p plan, start time.Time, merchants int, later []left, q provider.SearchQuery) (answers []answer, out []left) {
	var in []left
	var sources []*guarded
	for _, l := range later {
		if p.worth(l, merchants, q.Brief) {
			in, sources = append(in, l), append(sources, l.guarded)
		} else {
			out = append(out, l)
		}
	}
	until := start.Add(p.total)
	if d, ok := parent.Deadline(); ok && d.Before(until) {
		until = d
	}
	room := min(time.Until(until), p.again)
	if len(in) == 0 || room < leastTime {
		return nil, later
	}
	ctx, cancel := context.WithTimeout(parent, room)
	defer cancel()
	answers = r.askAll(ctx, sources, q)
	for i, a := range answers {
		if l := in[i]; l.why.Reason == ReasonNothingListed && slices.ContainsFunc(a.offers, q.Aim.Has) {
			l.past.distrust(*l.why.AsOf)
		}
	}
	return answers, out
}
