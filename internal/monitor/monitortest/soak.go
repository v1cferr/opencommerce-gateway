// Package monitortest checks a monitor.Store and the scheduler against a
// simulated market, for the tests of each store.
package monitortest

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
)

// Domain is part of every target that Soak watches.
const Domain = "soak.example"

// start is long ago, so that in a shared database nothing else is due.
var start = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// Each state of the market lasts at least minHold. That is longer than the
// longest time between two checks, with all the trouble below, so no state
// goes by unseen and the alerts follow from the market alone.
const minHold = 48 * time.Hour

var errSave = errors.New("the database went away")

// state is what a shop sells from a moment on.
type state struct {
	at      time.Time
	price   int64
	inStock bool
}

// product is one watched thing. What happens to it is decided before the
// first check.
type product struct {
	id     int64 // of its watch
	target int64 // price, or 0
	// live: what a check observes is of that moment, as when a page is read.
	// Otherwise the source says since when it is so, and may also answer with
	// an older copy.
	live   bool
	states []state

	trouble int  // checks in a row that did not show the current state
	shown   int  // state in the answer that is being saved, or -1
	saved   int  // last state that was saved
	behind  bool // an older copy was saved after it
}

// Soak runs a scheduler for simulated days over a market where prices and
// stock change, sources fail, processes die and saving fails. Then it compares
// the alerts with the changes that the market made: one for each, and no other.
func Soak(t *testing.T, st monitor.Store, watches, days int) {
	t.Helper()
	ctx := context.Background()
	m := &market{
		Store: st, t: t, clock: start, products: map[string]*product{}, troubles: map[string]int{},
		rng: rand.New(rand.NewPCG(1, 2)), //nolint:gosec // a fixed seed: the soak is reproducible
	}
	end := start.AddDate(0, 0, days)
	for i := range watches {
		p := &product{live: i%2 == 0, shown: -1, saved: -1}
		w := monitor.Watch{Kind: monitor.KindQuery, Target: fmt.Sprintf("produto %d %s", i, Domain), BaseInterval: time.Hour, CurrentInterval: time.Hour, NextRunAt: start}
		if p.live {
			w.Kind, w.Target = monitor.KindPage, fmt.Sprintf("https://loja%d.%s/p", i, Domain)
		}
		if i%5 != 0 {
			p.target, w.TargetPrice = 180000, brl(180000)
		}
		p.states = m.script(end)
		got, err := st.CreateWatch(ctx, w, 0)
		if err != nil {
			t.Fatal(err)
		}
		p.id, m.products[w.Target] = got.ID, p
	}
	m.run(end)

	alerts, after := map[int64][]monitor.Alert{}, int64(0)
	for {
		page, err := st.ListAlerts(ctx, after, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, a := range page {
			alerts[a.WatchID], after = append(alerts[a.WatchID], a), a.ID
		}
	}
	total, failed := 0, 0
	for target, p := range m.products {
		if p.saved != len(p.states)-1 {
			t.Fatalf("%s: state %d of %d was the last one seen", target, p.saved+1, len(p.states))
		}
		want, got := p.news(), []string{}
		for _, a := range alerts[p.id] {
			got = append(got, p.describe(a))
		}
		if total += len(want); slices.Equal(got, want) {
			continue
		}
		if failed++; failed <= 3 {
			t.Errorf("%s (target %d):\n got  %q\n want %q", target, p.target, got, want)
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d watches have the wrong alerts", failed, watches)
	}
	for _, kind := range []string{"failed", "nothing confirmed", "older copy", "busy", "died", "restarted", "not saved", "saved without an answer"} {
		if m.troubles[kind] == 0 {
			t.Errorf("the soak never had this trouble: %s", kind)
		}
	}
	t.Logf("%d watches, %d days: %d checks, %d alerts, troubles %v", watches, days, m.checks, total, m.troubles)
}

// news is what the market alone says should be told. It knows nothing of how
// the monitor works, and must stay so: it is what the monitor is judged by.
func (p *product) news() []string {
	out := []string{}
	var bought int64 // the last price that it could be bought at
	for i, s := range p.states {
		if !s.inStock {
			continue
		}
		tell := func(kind monitor.AlertKind) {
			out = append(out, fmt.Sprintf("%s in state %d: %d, was %d", kind, i, s.price, bought))
		}
		if i > 0 && s.price < bought {
			tell(monitor.AlertPriceDrop)
		}
		if s.price <= p.target && (i == 0 || p.states[i-1].price > p.target) {
			tell(monitor.AlertBelowTarget)
		}
		if i > 0 && !p.states[i-1].inStock {
			tell(monitor.AlertBackInStock)
		}
		bought = s.price
	}
	return out
}

// describe writes an alert as news does.
func (p *product) describe(a monitor.Alert) string {
	var was int64
	if a.PreviousPrice != nil {
		was = a.PreviousPrice.AmountMinor
	}
	return fmt.Sprintf("%s in state %d: %d, was %d", a.Kind, p.at(a.ObservedAt), a.Price.AmountMinor, was)
}

// at returns the index of the state at a moment.
func (p *product) at(now time.Time) int {
	i := len(p.states) - 1
	for i > 0 && p.states[i].at.After(now) {
		i--
	}
	return i
}

// market is what the scheduler sees: the shops, and a database that fails.
type market struct {
	monitor.Store
	t        *testing.T
	rng      *rand.Rand
	clock    time.Time
	products map[string]*product
	kill     context.CancelFunc
	checks   int
	troubles map[string]int
}

// script decides what happens to a product until end.
func (m *market) script(end time.Time) []state {
	price := func() int64 { return 150000 + 500*m.rng.Int64N(120) } // 1500.00 to 2095.00
	s := state{at: start, price: price(), inStock: true}
	var out []state
	for s.at.Before(end.Add(-minHold)) {
		out = append(out, s)
		s.at = s.at.Add(minHold + time.Duration(m.rng.IntN(48))*time.Hour)
		switch {
		case !s.inStock:
			s.inStock = true
			if m.rng.IntN(3) > 0 {
				s.price = price()
			}
		case m.rng.IntN(4) == 0:
			s.inStock = false
		default:
			for old := s.price; s.price == old; {
				s.price = price()
			}
		}
	}
	return out
}

func (m *market) process() *monitor.Scheduler {
	return &monitor.Scheduler{Store: m, Check: m.check, Now: func() time.Time { return m.clock }, HostGap: monitor.DefaultHostGap, Batch: 50}
}

func (m *market) had(trouble string) { m.troubles[trouble]++ }

// run ticks every hour until nothing is due.
func (m *market) run(end time.Time) {
	m.t.Helper()
	sched := m.process()
	for ; m.clock.Before(end); m.clock = m.clock.Add(time.Hour) {
		if m.rng.IntN(20) == 0 {
			m.had("restarted")
			sched = m.process()
		}
		for {
			ctx, cancel := context.WithCancel(context.Background())
			m.kill = cancel
			stats, err := sched.Tick(ctx)
			died := ctx.Err() != nil
			cancel()
			if died { // in the middle of a check, whose lease stays
				sched = m.process()
				continue
			}
			if err != nil && !errors.Is(err, errSave) {
				m.t.Fatal(err)
			}
			if err == nil && stats.Checked+stats.Deferred == 0 {
				break
			}
		}
	}
}

// check answers as the shop of w.
func (m *market) check(ctx context.Context, w monitor.Watch) (monitor.Result, error) {
	m.checks++
	p := m.products[w.Target]
	if p == nil {
		m.t.Fatalf("a check of %q, which the soak does not watch", w.Target)
	}
	now := p.at(m.clock)
	p.shown = -1
	if p.trouble++; p.trouble <= 2 {
		switch m.rng.IntN(15) {
		case 0:
			m.had("failed")
			return monitor.Result{}, errors.New("timeout")
		case 1:
			m.had("nothing confirmed")
			return monitor.Result{OfferID: w.Target, ObservedAt: m.clock}, nil
		case 2:
			m.had("died")
			m.kill()
			return monitor.Result{}, ctx.Err()
		case 3:
			if !p.live && m.rng.IntN(10) == 0 { // it stops every query for a while
				m.had("busy")
				return monitor.Result{}, monitor.ErrBusy
			}
		case 4, 5:
			if p.canLag(now, m.clock) {
				m.had("older copy")
				p.shown = now - 1
				return m.answer(p, w, now-1), nil
			}
		}
	}
	p.trouble, p.shown = 0, now
	return m.answer(p, w, now), nil
}

// canLag reports whether the source may answer with the state before now. It
// does so only after showing the current one, with time to show it again, and
// when the older one is no news itself: dearer, or sold out.
func (p *product) canLag(now int, clock time.Time) bool {
	if p.live || now == 0 || p.saved != now || !p.states[now].inStock || now+1 < len(p.states) && p.states[now+1].at.Sub(clock) < minHold/2 {
		return false
	}
	old := p.states[now-1]
	return !old.inStock || old.price > p.states[now].price
}

func (m *market) answer(p *product, w monitor.Watch, i int) monitor.Result {
	s := p.states[i]
	r := monitor.Result{OfferID: w.Target, Price: brl(s.price), Available: &s.inStock, ObservedAt: s.at}
	if p.live {
		r.ObservedAt = m.clock
	}
	return r
}

// Complete saves, unless it fails before, or after without saying that it was
// saved. It also checks that the soak is fair: every state has to be seen, in
// order.
func (m *market) Complete(ctx context.Context, w monitor.Watch, alerts []monitor.Alert) error {
	trouble := m.rng.IntN(60)
	if trouble == 0 {
		m.had("not saved")
		return errSave
	}
	if err := m.Store.Complete(ctx, w, alerts); err != nil {
		return err
	}
	switch p := m.products[w.Target]; {
	case p.shown < 0:
	case p.shown < p.saved:
		p.behind = true
	default:
		if p.shown > p.saved+1 || p.behind && p.shown != p.saved {
			m.t.Fatalf("%s: state %d came before the one before it was seen", w.Target, p.shown)
		}
		p.saved, p.behind = p.shown, false
	}
	if trouble == 1 {
		m.had("saved without an answer")
		return errSave
	}
	return nil
}

func brl(minor int64) *commerce.Money {
	return &commerce.Money{AmountMinor: minor, Currency: commerce.BRL}
}
