// Package federation fans a search out to every capable provider
// concurrently and returns whatever arrives in time, with an explicit
// outcome per provider. A slow, failing or rate-limited provider degrades
// the answer; it never blocks or breaks it.
package federation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"sort"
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
}

// DefaultPolicy is conservative: providers are third parties.
var DefaultPolicy = Policy{Timeout: 4 * time.Second, RatePerSecond: 1, Burst: 2, FailureThreshold: 3, Cooldown: 30 * time.Second}

type guarded struct {
	p provider.Searcher
	*guard
}

// Router searches all registered search providers concurrently.
type Router struct {
	logger  *slog.Logger
	region  provider.Region
	sources []*guarded
}

// Option customizes a Router.
type Option func(*options)

type options struct {
	policies map[string]Policy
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
	o := options{policies: map[string]Policy{}, now: time.Now}
	for _, opt := range opts {
		opt(&o)
	}
	r := &Router{logger: logger, region: region}
	for _, s := range reg.Searchers() {
		pol, ok := o.policies[s.Info().ID]
		if !ok {
			pol = DefaultPolicy
		}
		r.sources = append(r.sources, &guarded{s, newGuard(pol, o.now)})
	}
	return r
}

// Search queries every provider in parallel. It returns an error only when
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

	type answer struct {
		report SourceReport
		offers []commerce.Offer
	}
	sources := r.sources
	if q.Kept {
		sources = slices.DeleteFunc(slices.Clone(sources), func(g *guarded) bool { return g.p.Info().Rule.NoStore })
	}
	answers := make([]answer, len(sources))
	var wg sync.WaitGroup
	for i, g := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			offers, rep := r.call(ctx, g, q)
			answers[i] = answer{rep, offers}
		}()
	}
	wg.Wait()

	var res Result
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
