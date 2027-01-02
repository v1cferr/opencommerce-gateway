package bench

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Truth is what is known about one page, by construction, or because somebody
// looked at it.
type Truth struct {
	URL string `json:"url"`
	// Match: it is the product asked for, in the condition asked for.
	Match bool `json:"match"`
	// Hidden offers match and are rightly not recommended: sold out, or
	// without a price that can be trusted.
	Hidden bool `json:"hidden,omitempty"`
	// What a buyer pays, in centavos; nil when it is not known.
	Price            *int64 `json:"price_minor,omitempty"`
	Shipping         *int64 `json:"shipping_minor,omitempty"`
	InstalmentsTotal *int64 `json:"instalments_total_minor,omitempty"`
	InStock          *bool  `json:"in_stock,omitempty"`
	// By says who judged it: "fixture", "assistant" or "human".
	By string `json:"by"`
}

func minor(s string) *int64 {
	m, err := commerce.Parse(s, commerce.BRL)
	if err != nil {
		return nil
	}
	return &m.AmountMinor
}

// truth is what the gateway should make of o.
func (o Offer) truth() Truth {
	in := !o.SoldOut
	t := Truth{URL: o.URL(), Match: o.Match && !o.Used, Hidden: o.SoldOut || o.Unconfirmed || o.Duplicate, InStock: &in, By: "fixture"}
	if !o.Unconfirmed {
		t.Price = minor(o.Price)
	}
	if o.Shipping != nil && o.ShippingRegion == "" {
		t.Shipping = minor(*o.Shipping)
	}
	if o.InstalmentsTotal != "" {
		t.InstalmentsTotal = minor(o.InstalmentsTotal)
	}
	return t
}

// Answer is what the gateway said to one query.
type Answer struct {
	Scenario string `json:"scenario,omitempty"`
	Step     int    `json:"step,omitempty"`
	Query    string `json:"query"`
	// MaxPrice is the budget that the query had, if any.
	MaxPrice string                  `json:"max_price,omitempty"`
	Output   service.RecommendOutput `json:"output"`
	Error    string                  `json:"error,omitempty"`
	Millis   float64                 `json:"millis"`
	Truth    []Truth                 `json:"truth,omitempty"`
	// Basket is the answer to a list, and Verdict what is right about it.
	Basket  *service.BasketOutput `json:"basket,omitempty"`
	Verdict *BasketVerdict        `json:"basket_verdict,omitempty"`
	// Also are offers that were read and not shown, for a person to judge:
	// what was wrongly left out is among them.
	Also []commerce.Offer `json:"also,omitempty"`
	// CostMicroUSD is what a model took for this answer.
	CostMicroUSD int64 `json:"cost_micro_usd,omitempty"`

	unsure unsure
}

// unsure is what cannot be measured, because a person did not judge enough:
// the recommendation, or the first five offers.
type unsure struct{ first, five bool }

// Given is a page that somebody pointed to, as the gateway read it.
type Given struct {
	URL   string          `json:"url"`
	Offer *commerce.Offer `json:"offer,omitempty"`
	Error string          `json:"error,omitempty"`
}

// Verdict is whether one step of a scenario went as it should.
type Verdict struct {
	Scenario   string              `json:"scenario"`
	Step       int                 `json:"step"`
	WantPick   string              `json:"want_pick"`
	GotPick    string              `json:"got_pick"`
	WantAlerts []monitor.AlertKind `json:"want_alerts"`
	GotAlerts  []monitor.AlertKind `json:"got_alerts"`
	// NotShown are sold-out pages that a way to ask did not show.
	NotShown []string `json:"not_shown,omitempty"`
	Pass     bool     `json:"pass"`
}

// ScenarioStart is the first day of every scenario: runs are repeatable.
var ScenarioStart = time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)

// Day is the time between two steps. It is longer than any pause of a watch
// that a scenario can cause.
const Day = 24 * time.Hour

// Deterministic runs the scenarios of c in invented stores, in memory. With m
// it is strategy D, and only as repeatable as the answers that m keeps.
func Deterministic(ctx context.Context, c Case, m *inference.Meaning, logger *slog.Logger) (Result, error) {
	res := newResult(c, "deterministic")
	for _, s := range c.Scenarios {
		if err := res.scenario(ctx, c, s, m, logger); err != nil {
			return res, fmt.Errorf("bench: %s: %w", s.Name, err)
		}
		if err := complete(m); err != nil {
			return res, fmt.Errorf("bench: %s: %w", s.Name, err)
		}
	}
	res.Criteria = c.criteria(res.Verdicts)
	res.finish()
	res.matched(m)
	return res, nil
}

func (r *Result) scenario(ctx context.Context, c Case, s Scenario, m *inference.Meaning, logger *slog.Logger) error {
	dir, err := os.MkdirTemp("", "commercebench-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	clock := ScenarioStart
	now := func() time.Time { return clock }
	market := NewMarket(s, now)
	svc, stores, err := app.NewService(Config(s.Hosts(), dir), logger, options(app.Options{
		Fetcher: func(egress.Config) jsonld.Fetcher { return market }, Now: now, Gap: -1,
	}, m))
	if err != nil {
		return err
	}
	for _, st := range stores {
		if err := st.Refresh(ctx); err != nil {
			return err
		}
	}
	if c.Basket != nil {
		r.basket(ctx, svc, *c.Basket, s, market, &clock, m)
		r.Requests += market.Requests()
		return nil
	}
	mem := monitor.NewMemoryStore()
	svc.Monitor = mem
	if _, err := svc.WatchProduct(ctx, c.Watch); err != nil {
		return err
	}
	sched := &monitor.Scheduler{Store: mem, Check: svc.CheckWatch, Now: now, Logger: logger}
	seen := 0
	for i, st := range s.Steps {
		clock = ScenarioStart.Add(time.Duration(i) * Day)
		market.Set(st)
		// As a gateway does each day. A store that is down keeps its list.
		for _, l := range stores {
			if err := l.Refresh(ctx); err != nil {
				return err
			}
		}
		var truth []Truth
		for _, o := range st.Offers {
			t := o.truth()
			t.Hidden = t.Hidden || slices.Contains(st.Down, o.host())
			truth = append(truth, t)
		}
		v := Verdict{Scenario: s.Name, Step: i + 1, WantAlerts: st.Alerts}
		if st.Pick != "" {
			v.WantPick = "https://" + st.Pick
		}
		for qi, q := range c.Queries {
			a := ask(ctx, svc, q, m)
			a.Scenario, a.Step, a.Truth = s.Name, i+1, truth
			if a.Error != "" {
				return fmt.Errorf("%s: %s", q.Name, a.Error)
			}
			if qi == 0 && a.Output.Pick != nil {
				v.GotPick = a.Output.Pick.Offer.URL
			}
			for _, page := range st.SoldOut {
				if !slices.ContainsFunc(a.Output.SoldOut, func(x service.SoldOut) bool { return x.URL == "https://"+page }) {
					v.NotShown = append(v.NotShown, q.Name+": "+page)
				}
			}
			r.Answers = append(r.Answers, a)
		}
		if _, err := sched.Tick(ctx); err != nil {
			return err
		}
		all := mem.Alerts()
		for _, a := range all[seen:] {
			v.GotAlerts = append(v.GotAlerts, a.Kind)
		}
		seen = len(all)
		v.Pass = v.GotPick == v.WantPick && slices.Equal(v.GotAlerts, v.WantAlerts) && len(v.NotShown) == 0
		r.Verdicts = append(r.Verdicts, v)
	}
	r.Requests += market.Requests()
	return nil
}

func hide(c *service.Choice) {
	withoutCEP(&c.Offer)
	if c.Shipping != nil {
		q := *c.Shipping
		q.DestinationCEP = commerce.CEP(q.DestinationCEP.Masked())
		c.Shipping = &q
	}
}

func ask(ctx context.Context, svc *service.Service, q Query, m *inference.Meaning) Answer {
	took := stopwatch(m)
	out, err := svc.RecommendProducts(ctx, q.RecommendInput)
	millis := took()
	if out.Pick != nil {
		hide(out.Pick)
	}
	for i := range out.Alternatives {
		hide(&out.Alternatives[i])
	}
	for i := range out.ToCheck {
		withoutCEP(&out.ToCheck[i].Offer)
	}
	a := Answer{Query: q.Name, MaxPrice: q.MaxPrice, Output: out, Millis: millis}
	if err != nil {
		a.Error = err.Error()
	}
	return a
}

// pacer keeps a gap between two requests to one store, whoever makes them.
type pacer struct {
	gap  time.Duration
	mu   sync.Mutex
	next map[string]time.Time
}

type paced struct {
	*pacer
	to jsonld.Fetcher
}

func (p paced) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return egress.Response{}, fmt.Errorf("bench: %w", err)
	}
	if err := p.wait(ctx, u); err != nil {
		return egress.Response{}, err
	}
	return p.to.Get(ctx, raw, func(ctx context.Context, target *url.URL) error {
		if onRedirect != nil {
			if err := onRedirect(ctx, target); err != nil {
				return err
			}
		}
		return p.wait(ctx, target)
	})
}

func (p *pacer) wait(ctx context.Context, u *url.URL) error {
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	p.mu.Lock()
	at := time.Now()
	if n := p.next[host]; n.After(at) {
		at = n
	}
	p.next[host] = at.Add(p.gap)
	p.mu.Unlock()
	t := time.NewTimer(time.Until(at))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// withoutCEP masks where the person lives in what a run keeps.
func withoutCEP(o *commerce.Offer) {
	o.Shipping = slices.Clone(o.Shipping)
	for i, q := range o.Shipping {
		o.Shipping[i].DestinationCEP = commerce.CEP(q.DestinationCEP.Masked())
	}
}

// World is where Pages gets real pages from.
type World struct {
	Mode    string // "live" or "replay"
	Stores  []string
	Dir     string // of the run; the stores' lists are in "lists"
	Fetcher func(egress.Config) jsonld.Fetcher
	Now     func() time.Time
	// Gap is the time between two requests to one store.
	Gap time.Duration
	// Refresh bounds the reading of the stores' lists; 0 uses those there are.
	Refresh time.Duration
	// Truth is what is known about the pages, if anything.
	Truth []Truth
	// Meaning makes it a run of strategy D.
	Meaning *inference.Meaning
}

// paced is w.Fetcher that keeps the gap.
func (w World) paced() func(egress.Config) jsonld.Fetcher {
	if w.Gap <= 0 {
		return w.Fetcher
	}
	p := &pacer{gap: w.Gap, next: map[string]time.Time{}}
	return func(c egress.Config) jsonld.Fetcher {
		// A redirect waits for its turn, and for that of robots.txt there,
		// inside the first request.
		c.Timeout = cmp.Or(c.Timeout, 10*time.Second) + 6*w.Gap
		return paced{p, w.Fetcher(c)}
	}
}

// open makes a gateway that searches the stores of w, after reading their
// lists again if it has to.
func (w World) open(ctx context.Context, logger *slog.Logger) (*service.Service, error) {
	svc, stores, err := app.NewService(Config(slices.Clone(w.Stores), filepath.Join(w.Dir, "lists")), logger, options(app.Options{
		Fetcher: w.paced(), Now: w.Now, Gap: w.Gap, SearchTimeout: 30 * time.Minute, Patient: true,
	}, w.Meaning))
	if err != nil || w.Refresh <= 0 {
		return svc, err
	}
	rctx, cancel := context.WithTimeout(ctx, w.Refresh)
	defer cancel()
	done := make(chan struct{})
	for _, st := range stores {
		go func() {
			defer func() { done <- struct{}{} }()
			if err := st.Refresh(rctx); err != nil {
				logger.Warn("store list not refreshed", "store", st.Info().ID, "error", err)
			}
		}()
	}
	for range stores {
		<-done
	}
	return svc, nil
}

// Pages asks the queries of c in the pages of real stores. Finding a page and
// reading one that was pointed to are reported apart.
func Pages(ctx context.Context, c Case, w World, logger *slog.Logger) (Result, error) {
	res := newResult(c, w.Mode)
	if c.Basket != nil {
		return res, errors.New("bench: baskets run only in invented markets: no real one tells us its delivery fee yet")
	}
	svc, err := w.open(ctx, logger)
	if err != nil {
		return res, err
	}
	for _, q := range c.Queries {
		a := ask(ctx, svc, q, w.Meaning)
		a.Truth = w.Truth
		res.Answers = append(res.Answers, a)
	}
	for _, u := range c.Given {
		g := Given{URL: u}
		out, err := svc.VerifyOffer(ctx, service.VerifyInput{URL: u, CEP: c.Queries[0].CEP})
		if err != nil {
			g.Error = err.Error()
		} else {
			withoutCEP(&out.Offer)
			g.Offer = &out.Offer
		}
		res.Given = append(res.Given, g)
	}
	res.finish()
	res.matched(w.Meaning)
	return res, complete(w.Meaning)
}

func okSources(rs []federation.SourceReport) (ok int) {
	for _, r := range rs {
		if r.Outcome == federation.OutcomeOK {
			ok++
		}
	}
	return ok
}
