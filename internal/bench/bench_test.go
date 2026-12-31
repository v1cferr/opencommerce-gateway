package bench

import (
	"context"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

const reference = "../../benchmarks/commercebench-br/cases/OCB-BR-HW-001.json"

// The reference case: every scenario, through the gateway's own discovery,
// extraction, ranking and watches.
func TestReferenceCase(t *testing.T) {
	c, err := Load(reference)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Deterministic(context.Background(), c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Verdicts {
		if !v.Pass {
			t.Errorf("%s, step %d: pick %q (want %q), alerts %v (want %v)", v.Scenario, v.Step, v.GotPick, v.WantPick, v.GotAlerts, v.WantAlerts)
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

func TestLoadRefusesCasesThatCannotFail(t *testing.T) {
	good, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string][2]string{
		"a misspelled field":           {`"alerts": ["below_target"]`, `"alert": ["below_target"]`},
		"a pick that is not on sale":   {`"pick": "www.loja-norte.example/p/1/`, `"pick": "www.loja-norte.example/p/9/`},
		"a price that is not a number": {`"price": "279.00"`, `"price": "279,00"`},
	} {
		p := filepath.Join(t.TempDir(), "case.json")
		if err := os.WriteFile(p, []byte(strings.Replace(string(good), edit[0], edit[1], 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestMetrics(t *testing.T) {
	money := func(v int64) commerce.Money { m, _ := commerce.New(v, commerce.BRL); return m }
	choice := func(u string, price int64) service.Choice {
		return service.Choice{Offer: commerce.Offer{URL: u, Stock: commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e")}, Price: money(price)}
	}
	p := func(v int64) *int64 { return &v }
	yes := true
	first := choice("wrong", 100)
	r := Result{
		Verdicts: []Verdict{{Pass: true, WantAlerts: []monitor.AlertKind{"a", "b"}, GotAlerts: []monitor.AlertKind{"a", "a", "c"}}},
		Answers: []Answer{
			{Millis: 10, Truth: []Truth{{URL: "x"}}}, // nothing to find, nothing shown
			{Millis: 30, Output: service.RecommendOutput{Pick: &first, Alternatives: []service.Choice{choice("right", 200), choice("unjudged", 1)}},
				Truth: []Truth{{URL: "wrong", Price: p(100)}, {URL: "right", Match: true, Price: p(250), InStock: &yes}, {URL: "missed", Match: true}}},
		},
	}
	r.finish()
	m := r.Metrics
	want := Metrics{
		Scenarios: Share{1, 1}, AlertsRight: 1, AlertsDuplicate: 1, AlertsFalse: 1, AlertsMissed: 1,
		PrecisionAt1: Mean{0, 1}, PrecisionAt5: Mean{0.5, 1}, RecallAt5: Mean{0.5, 1}, NDCGAt5: Mean{(1 / math.Log2(3)) / (1 + 1/math.Log2(3)), 1},
		Abstained: Share{1, 1}, EntityPrecision: Share{1, 2}, EntityRecall: Share{1, 2}, EntityF1: 0.5,
		Price: Share{1, 2}, Stock: Share{1, 1}, LatencyP50: 10, LatencyP95: 30,
		FirstUseful: m.FirstUseful, HeapMiB: m.HeapMiB, CPUSeconds: m.CPUSeconds,
	}
	if m != want || m.FirstUseful == nil || *m.FirstUseful != 40 {
		t.Errorf("got  %+v\nwant %+v", m, want)
	}
}
