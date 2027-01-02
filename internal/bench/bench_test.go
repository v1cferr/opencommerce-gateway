package bench

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

const reference = "../../benchmarks/commercebench-br/cases/OCB-BR-HW-001.yaml"

// Every case that can be run: no scenario fails that did not fail before, and
// a known failure that passes is taken out of the list.
func TestReadyCases(t *testing.T) {
	cases, err := LoadAll(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	known, err := LoadKnownFailures(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if !c.Ready() {
			continue
		}
		r, err := Deterministic(context.Background(), c, nil, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		fresh, gone := known.Check(r)
		if len(fresh) > 0 {
			t.Errorf("%s: new failures: %q", c.ID, fresh)
		}
		if len(gone) > 0 {
			t.Errorf("%s: these pass now, take them out of the known failures: %q", c.ID, gone)
		}
		if n := len(known[c.ID]); n > 0 && c.Split == Development {
			t.Logf("%s: %d known failures in a development case", c.ID, n)
		}
	}
}

func TestKnownFailures(t *testing.T) {
	k := KnownFailures{"A": {"old", "fixed", "not run"}}
	fresh, gone := k.Check(Result{Case: "A", Verdicts: []Verdict{{Scenario: "old"}, {Scenario: "old", Step: 2, Pass: true}, {Scenario: "fixed", Pass: true}, {Scenario: "new"}, {Scenario: "new", Step: 2}}})
	if !slices.Equal(fresh, []string{"new"}) || !slices.Equal(gone, []string{"fixed"}) {
		t.Errorf("fresh %q, gone %q", fresh, gone)
	}
}

// The reference case: every scenario, through the gateway's own discovery,
// extraction, ranking and watches.
func TestReferenceCase(t *testing.T) {
	c, err := Load(reference)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Deterministic(context.Background(), c, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Verdicts {
		if !v.Pass {
			t.Errorf("%s, step %d: pick %q (want %q), alerts %v (want %v), not shown as sold out %q", v.Scenario, v.Step, v.GotPick, v.WantPick, v.GotAlerts, v.WantAlerts, v.NotShown)
		}
	}
	perfect := func(query string, shares map[string]Share) {
		for name, s := range shares {
			if s.Of == 0 || s.Right != s.Of {
				t.Errorf("%s, %s: %d of %d", query, name, s.Right, s.Of)
			}
		}
	}
	exact, item, loose := r.ByQuery[c.Queries[0].Name], r.ByQuery[c.Queries[1].Name], r.ByQuery[c.Queries[2].Name]
	perfect("exact", map[string]Share{"price": exact.Price, "stock": exact.Stock, "shipping": exact.Shipping, "total": exact.Total, "instalments": exact.Instalments, "entity precision": exact.EntityPrecision, "entity recall": exact.EntityRecall, "abstained": exact.Abstained})
	perfect("item", map[string]Share{"price": item.Price, "entity precision": item.EntityPrecision, "entity recall": item.EntityRecall, "abstained": item.Abstained})
	if exact.PrecisionAt1.Value != 1 || item.PrecisionAt1.Value != 1 {
		t.Errorf("precision at 1: %+v, %+v", exact.PrecisionAt1, item.PrecisionAt1)
	}
	// Words alone cannot tell a used one, or a page whose part number is of
	// another model, and miss titles that leave out "mouse". These are known
	// limits: fewer errors are welcome, more are not.
	if loose.EntityPrecision.Of-loose.EntityPrecision.Right > 2 || loose.EntityRecall.Of-loose.EntityRecall.Right > 2 {
		t.Errorf("words only: %+v", loose)
	}
	if m := r.Metrics; m.AlertsFalse+m.AlertsMissed+m.AlertsDuplicate != 0 || m.AlertsRight == 0 {
		t.Errorf("alerts: %+v", m)
	}
}

func TestMetrics(t *testing.T) {
	money := func(v int64) commerce.Money { m, _ := commerce.New(v, commerce.BRL); return m }
	choice := func(u string, price int64) service.Choice {
		return service.Choice{Offer: commerce.Offer{URL: u, Stock: commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e")}, Price: money(price)}
	}
	p := func(v int64) *int64 { return &v }
	yes := true
	first := choice("https://a/wrong", 100)
	r := Result{
		Verdicts: []Verdict{{Pass: true, WantAlerts: []monitor.AlertKind{"a", "b"}, GotAlerts: []monitor.AlertKind{"a", "a", "c"}}},
		Answers: []Answer{
			{Millis: 10, Truth: []Truth{{URL: "x"}}}, // nothing to find, nothing shown
			{Millis: 30, Output: service.RecommendOutput{Pick: &first, Alternatives: []service.Choice{choice("https://b/right", 200), choice("https://d/unjudged", 1)}},
				Truth: []Truth{{URL: "https://a/wrong", Price: p(100)}, {URL: "https://b/right", Match: true, Price: p(250), InStock: &yes}, {URL: "https://c/missed", Match: true}}},
		},
	}
	r.finish()
	m := r.Metrics
	want := Metrics{
		Scenarios: Share{1, 1}, AlertsRight: 1, AlertsDuplicate: 1, AlertsFalse: 1, AlertsMissed: 1,
		PrecisionAt1: Mean{0, 1}, PrecisionAt5: Mean{0.5, 1}, RecallAt5: Mean{0.5, 1}, NDCGAt5: Mean{(1 / math.Log2(3)) / (1 + 1/math.Log2(3)), 1},
		Success: Share{1, 2}, FalsePositives: 1, ExactMatch: Share{0, 1}, SuppliersFound: Share{1, 2},
		Abstained: Share{1, 1}, EntityPrecision: Share{1, 2}, EntityRecall: Share{1, 2}, EntityF1: 0.5,
		Price: Share{1, 2}, Stock: Share{1, 1}, LatencyP50: 10, LatencyP95: 30,
		FirstUseful: m.FirstUseful, HeapMiB: m.HeapMiB, CPUSeconds: m.CPUSeconds,
	}
	if m != want || m.FirstUseful == nil || *m.FirstUseful != 40 {
		t.Errorf("got  %+v\nwant %+v", m, want)
	}
}

// Stores get one request at a time, whoever in the run makes it, and the
// results do not repeat the CEP.
func TestPaceAndPrivacyOfARun(t *testing.T) {
	c, err := Load(reference)
	if err != nil {
		t.Fatal(err)
	}
	s := c.Scenarios[0]
	m := &timed{Market: NewMarket(s, time.Now)}
	c.Given = []string{s.Steps[0].Offers[0].URL()}
	c.Queries = c.Queries[:1]
	const gap = 60 * time.Millisecond
	r, err := Pages(context.Background(), c, World{Mode: "live", Dir: t.TempDir(), Stores: s.Hosts(), Gap: gap, Refresh: time.Minute,
		Fetcher: func(egress.Config) jsonld.Fetcher { return m }}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.at) < 4 || r.Given[0].Offer == nil || r.Answers[0].Output.Pick == nil {
		t.Fatalf("%d requests, given = %+v", len(m.at), r.Given)
	}
	for i := 1; i < len(m.at); i++ {
		if d := m.at[i].Sub(m.at[i-1]); d < gap/2 {
			t.Errorf("request %d came %v after the one before", i, d)
		}
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "13560000") || strings.Contains(string(b), "13560-000") || !strings.Contains(string(b), "13560-***") {
		t.Error("the result has the whole CEP, or none")
	}
}

type timed struct {
	*Market
	at []time.Time
}

func (m *timed) Get(ctx context.Context, raw string, c egress.RedirectCheck) (egress.Response, error) {
	m.at = append(m.at, time.Now())
	return m.Market.Get(ctx, raw, c)
}

// A redirect is a request too, and waiting for its turn is not the store's
// time.
func TestPaceOfARedirect(t *testing.T) {
	const gap = 50 * time.Millisecond
	var at []time.Time
	var timeout time.Duration
	w := World{Gap: gap, Fetcher: func(c egress.Config) jsonld.Fetcher {
		timeout = c.Timeout
		return fetch(func(ctx context.Context, raw string, check egress.RedirectCheck) (egress.Response, error) {
			at = append(at, time.Now())
			u, _ := url.Parse(strings.Replace(raw, "www.", "", 1))
			if err := check(ctx, u); err != nil {
				return egress.Response{}, err
			}
			at = append(at, time.Now())
			return egress.Response{URL: u, StatusCode: 200}, nil
		})
	}}
	if _, err := w.paced()(egress.Config{}).Get(context.Background(), "https://www.loja.example/p", nil); err != nil {
		t.Fatal(err)
	}
	if len(at) != 2 || at[1].Sub(at[0]) < gap/2 {
		t.Errorf("requests at %v", at)
	}
	if timeout < 10*time.Second+2*gap {
		t.Errorf("timeout = %v", timeout)
	}
}

type fetch func(context.Context, string, egress.RedirectCheck) (egress.Response, error)

func (f fetch) Get(ctx context.Context, raw string, c egress.RedirectCheck) (egress.Response, error) {
	return f(ctx, raw, c)
}
