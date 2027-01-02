// Package federation fans a search out to every capable provider
// concurrently and returns whatever arrives in time, with an explicit
// outcome per provider. A slow, failing or rate-limited provider degrades
// the answer; it never blocks or breaks it.
package federation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// Outcome is what happened with one provider during one search.
type Outcome string

const (
	OutcomeOK          Outcome = "ok"
	OutcomePartial     Outcome = "partial" // offers, but not all
	OutcomeTimeout     Outcome = "timeout"
	OutcomeError       Outcome = "error"
	OutcomeRateLimited Outcome = "rate_limited"
	OutcomeCircuitOpen Outcome = "circuit_open"
)

// SourceReport describes one provider's contribution.
type SourceReport struct {
	ProviderID string        `json:"provider_id"`
	Outcome    Outcome       `json:"outcome"`
	Offers     int           `json:"offers"`
	Rejected   int           `json:"rejected"` // offers dropped for failing validation
	Duration   time.Duration `json:"duration_ns"`
	// Unread counts the pages that fit the search too, and were not read.
	Unread int    `json:"unread,omitempty"`
	Error  string `json:"error,omitempty"`
	// Coverage is what the source can find, when it knows.
	Coverage *provider.Coverage `json:"coverage,omitempty"`
}

// Result is a possibly partial answer. Partial is true when any provider
// did not answer OK.
type Result struct {
	Offers  []commerce.Offer `json:"offers"`
	Sources []SourceReport   `json:"sources"`
	Partial bool             `json:"partial"`
	// NotAsked are the sources that were left out, each with its reason.
	NotAsked []NotAsked `json:"not_asked,omitempty"`
}

// Policy bounds how the gateway treats each provider.
type Policy struct {
	Timeout          time.Duration // per provider call
	RatePerSecond    float64       // sustained requests per second
	Burst            int
	FailureThreshold int           // consecutive failures that open the circuit
	Cooldown         time.Duration // how long the circuit stays open
	// Answers are errors about what was asked, such as a page that robots may
	// not read. They do not count as failures of the provider.
	Answers []error
	// Asks: each search is a request to the source, also when it has nothing. Of
	// the others, such as a list on disk, there is nothing to win by choosing.
	Asks bool
}

// DefaultPolicy is conservative: providers are third parties.
var DefaultPolicy = Policy{Timeout: 4 * time.Second, RatePerSecond: 1, Burst: 2, FailureThreshold: 3, Cooldown: 30 * time.Second}

type guarded struct {
	p provider.Searcher
	*guard
	asks bool           // see Policy.Asks
	list provider.Scout // or nil
	past past
}

// Router searches all registered search providers concurrently.
type Router struct {
	logger  *slog.Logger
	region  provider.Region
	sources []*guarded

	everyone bool
	now      func() time.Time
	plans    map[provider.Strategy]plan
	scout    time.Duration // see scoutTime
}

// Option customizes a Router.
type Option func(*options)

type options struct {
	policies map[string]Policy
	lists    map[string]provider.Scout
	everyone bool
	now      func() time.Time
}

// WithPolicy overrides the policy of one provider, e.g. a documented rate
// limit such as 10 requests per minute.
func WithPolicy(providerID string, p Policy) Option {
	return func(o *options) { o.policies[providerID] = p }
}

// withClock replaces time.Now for the circuit breaker (tests).
func withClock(now func() time.Time) Option { return func(o *options) { o.now = now } }

// NewRouter wires every Searcher in reg with its policy.
func NewRouter(reg *provider.Registry, region provider.Region, logger *slog.Logger, opts ...Option) *Router {
	o := options{policies: map[string]Policy{}, lists: map[string]provider.Scout{}, now: time.Now}
	for _, opt := range opts {
		opt(&o)
	}
	r := &Router{logger: logger, region: region, everyone: o.everyone, now: o.now, plans: plans, scout: scoutTime}
	for _, s := range reg.Searchers() {
		pol, ok := o.policies[s.Info().ID]
		if !ok {
			pol = DefaultPolicy
		}
		r.sources = append(r.sources, &guarded{p: s, guard: newGuard(pol, o.now), asks: pol.Asks, list: o.lists[s.Info().ID], past: past{now: o.now}})
	}
	return r
}

// answer is what one source gave.
type answer struct {
	report SourceReport
	offers []commerce.Offer
}

// Search queries in parallel the providers that may have what q asks for, and
// then the others if those brought too little. It returns an error only when
// the query itself is invalid; provider failures become SourceReports.
func (r *Router) Search(ctx context.Context, q provider.SearchQuery) (Result, error) {
	if q.Text == "" {
		return Result{}, errors.New("federation: empty query")
	}
	if q.CEP != "" {
		if err := q.CEP.Validate(); err != nil {
			return Result{}, err
		}
	}
	if q.Region == (provider.Region{}) {
		q.Region = r.region
	}

	start := time.Now()
	var res Result
	sources := r.sources
	if q.Kept {
		sources = slices.DeleteFunc(slices.Clone(sources), func(g *guarded) bool {
			i := g.p.Info()
			if i.Rule.NoStore {
				res.NotAsked = append(res.NotAsked, NotAsked{ProviderID: i.ID, Reason: ReasonNotKept})
			}
			return i.Rule.NoStore
		})
	}
	first, later := r.choose(ctx, sources, q)
	p, ok := r.plans[cmp.Or(q.Strategy, provider.Balanced)]
	if !ok {
		return Result{}, fmt.Errorf("federation: no such strategy: %q", q.Strategy)
	}
	soon, cancel := ctx, context.CancelFunc(func() {})
	if p.hurry {
		soon, cancel = context.WithDeadline(ctx, start.Add(p.total))
	}
	defer cancel()
	answers := r.askAll(soon, first, q)
	if len(later) > 0 {
		var more []answer
		more, later = r.askAgain(ctx, p, start, serving(answers, q), later, q)
		answers = append(answers, more...)
	}
	for _, l := range later {
		res.NotAsked = append(res.NotAsked, l.why)
	}
	slices.SortFunc(res.NotAsked, func(a, b NotAsked) int { return strings.Compare(a.ProviderID, b.ProviderID) })

	for _, a := range answers {
		res.Offers = append(res.Offers, a.offers...)
		res.Sources = append(res.Sources, a.report)
		if a.report.Outcome != OutcomeOK {
			res.Partial = true
		}
	}
	sort.SliceStable(res.Sources, func(i, j int) bool { return res.Sources[i].ProviderID < res.Sources[j].ProviderID })
	return res, nil
}

// askAll asks each of these at the same time.
func (r *Router) askAll(ctx context.Context, sources []*guarded, q provider.SearchQuery) []answer {
	answers := make([]answer, len(sources))
	var wg sync.WaitGroup
	for i, g := range sources {
		wg.Go(func() {
			offers, rep := r.call(ctx, g, q)
			answers[i] = answer{rep, offers}
		})
	}
	wg.Wait()
	for i, a := range answers {
		sources[i].past.learn(a, q)
	}
	return answers
}

// withoutURL drops the request URL that net/http puts in its errors: it
// carries the search text, which is never logged. Only network errors keep
// their text; others, such as a malformed redirect, can quote the response,
// which may echo the query.
func withoutURL(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	var ne net.Error
	if errors.As(ue.Err, &ne) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return fmt.Errorf("%s failed (%T)", ue.Op, ue.Err)
}

func (r *Router) call(ctx context.Context, g *guarded, q provider.SearchQuery) (offers []commerce.Offer, rep SourceReport) {
	id := g.p.Info().ID
	rep.ProviderID = id
	if c, ok := g.p.(provider.Coverer); ok {
		x := c.Coverage()
		rep.Coverage = &x
	}
	start := time.Now()
	defer func() { rep.Duration = time.Since(start) }()

	found, err := ask(ctx, g.guard, func(ctx context.Context) ([]commerce.Offer, error) { return g.p.Search(ctx, q) })
	var unread provider.Unread
	if errors.As(err, &unread) {
		rep.Unread = int(unread)
		if err == error(unread) { //nolint:errorlint // alone it is no failure
			err = nil
		}
	}
	outcome := OutcomeOK
	switch {
	case errors.Is(err, errPaused):
		rep.Outcome = OutcomeCircuitOpen
		return nil, rep
	case errors.Is(err, errLimit):
		rep.Outcome = OutcomeRateLimited
		return nil, rep
	case errors.Is(err, provider.ErrPartial):
		outcome, rep.Error = OutcomePartial, "part of the answer is missing"
		r.logger.WarnContext(ctx, "provider answered in part", "provider", id, "error", withoutURL(err))
	case err == nil, errors.Is(err, provider.ErrNotFound):
		// Not found is an answer: zero offers, provider healthy.
	case errors.Is(err, context.DeadlineExceeded):
		rep.Outcome, rep.Error = OutcomeTimeout, "no answer within "+g.timeout.String()
		if ctx.Err() != nil {
			rep.Error = "no answer in the time that was left"
		}
		return nil, rep
	case errors.Is(err, provider.ErrRateLimited):
		rep.Outcome, rep.Error = OutcomeRateLimited, "the provider refused the request rate"
		return nil, rep
	default:
		// The cause goes to the log only: it can name internal hosts.
		rep.Outcome, rep.Error = OutcomeError, "the provider could not answer"
		r.logger.WarnContext(ctx, "provider search failed", "provider", id, "error", withoutURL(err))
		return nil, rep
	}

	// Never forward data that breaks the contract: no source URL, no
	// timestamp, invented values and the like are dropped and counted.
	for _, o := range found {
		if err := o.Validate(); err != nil {
			rep.Rejected++
			r.logger.WarnContext(ctx, "provider returned an invalid offer", "provider", id, "offer", o.ID, "error", err)
			continue
		}
		offers = append(offers, o)
	}
	rep.Outcome, rep.Offers = outcome, len(offers)
	return offers, rep
}
