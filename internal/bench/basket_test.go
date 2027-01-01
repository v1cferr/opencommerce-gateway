package bench

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

const groceries = "OCB-BR-GROCERY-001"

// noPlanStep is where that case says why there is no plan.
const noPlanStep = `        no_plan:
          mercado-sul.example: &unknown [the delivery fee is not known, the service fee is not known]
          mercado-norte.example: *unknown
`

func TestLoadRefusesBasketsThatCannotFail(t *testing.T) {
	good, err := os.ReadFile(filepath.Join(casesDir, groceries+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string][2]string{
		"an offer that fills nothing on the list":   {"fills: ovos}", "fills: ovo}"},
		"a plan that leaves a need out":             {"            mercado-sul.example/p/ovos-brancos-12-unidades: 1\n", ""},
		"a plan with a page that fills nothing":     {"            mercado-sul.example/p/ovos-brancos-12-unidades: 1\n", "            mercado-sul.example/p/ovos: 1\n"},
		"a missing item that is not on the list":    {"missing: [ovos]", "missing: [pão]"},
		"terms of a market that sells nothing":      {"mercado-leste.example: {delivery_fee", "mercado-oeste.example: {delivery_fee"},
		"a missing item twice":                      {"total: \"50.00\"\n          buy:\n            mercado-sul.example/p/leite-condensado-moca-lata-395g: 1\n", "total: \"50.00\"\n          missing: [ovos, ovos]\n          buy:\n"},
		"a plan with a sold out page":               {"title: Leite Condensado Moça Lata 395g,", "sold_out: true, title: Leite Condensado Moça Lata 395g,"},
		"a plan in a store that is down":            {"        terms: &terms\n", "        down: [mercado-sul.example]\n        terms: &terms\n"},
		"neither a plan nor why there is none":      {noPlanStep, ""},
		"no plan for a market that sells nothing":   {"mercado-sul.example: &unknown", "mercado-oeste.example: &unknown"},
		"no plan for a market that is down":         {"        no_plan:", "        down: [mercado-norte.example]\n        no_plan:"},
		"a plan, and why there is none":             {"        plan: &south\n", "        no_plan: {mercado-sul.example: [the delivery fee is not known]}\n        plan: &south\n"},
		"a pick":                                    {"        terms: &terms\n", "        pick: mercado-sul.example/p/x\n        terms: &terms\n"},
		"a unit that is unknown":                    {"amount: 395 g", "amount: 395 oz"},
		"a coupon without value":                    {`off: "20.00", `, ""},
		"a spoon that weighs what nobody said":      {"each: 16 g, source: *ibge", "each: 16 g"},
		"a spoon that weighs nothing":               {"each: 16 g, source", "source"},
		"neither an amount nor a recipe":            {"      recipe: {count: 4, measure: colher de sopa, each: 16 g, source: *ibge}\n", ""},
		"something left of what is not on the list": {"ovos: 8 un,", "pão: 8 un,"},
		"a plan to approve without substitutes":     {"            substitutes: true\n", ""},
		"a plan to approve that fills no more":      {"          missing: [creme de leite]\n          buy:\n", "          buy:\n            mercado-sul.example/p/creme-de-leite-caixinha-200g: 2\n"},
		"queries as well":                           {"basket:\n", "queries: [{name: q, query: ovos}]\nbasket:\n"},
	} {
		p := filepath.Join(t.TempDir(), groceries+".yaml")
		bad := strings.Replace(string(good), edit[0], edit[1], 1)
		if bad == string(good) {
			t.Fatalf("%s: nothing was changed", name)
		}
		if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	other, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), filepath.Base(reference))
	if err := os.WriteFile(p, []byte(strings.Replace(string(other), "        pick: ", "        plan: {total: \"1.00\", buy: {a.example/p: 1}}\n        pick: ", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Error("a plan was accepted without a basket")
	}
}

// A wrong plan is told apart from a missing one, and from a right one.
func TestBasketVerdicts(t *testing.T) {
	c, err := Load(filepath.Join(casesDir, groceries+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c.Scenarios = c.Scenarios[:1]
	step := &c.Scenarios[0].Steps[0]
	run := func() Metrics {
		t.Helper()
		r, err := Deterministic(context.Background(), c, nil, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		return r.Metrics
	}
	if m := run(); m.Success != (Share{1, 1}) || m.ExactMatch != (Share{6, 6}) || m.Total != (Share{1, 1}) || m.FalsePositives+m.FalseNegatives != 0 {
		t.Errorf("right: %+v", m)
	}
	right := *step.Plan
	wrong := right
	wrong.Total = "55.21"
	step.Plan = &wrong
	if m := run(); m.Success != (Share{0, 1}) || m.Total != (Share{0, 1}) || m.FalsePositives != 1 || m.Scenarios != (Share{0, 1}) {
		t.Errorf("wrong total: %+v", m)
	}
	step.Plan = nil
	if m := run(); m.Abstained != (Share{0, 1}) || m.FalsePositives != 1 {
		t.Errorf("a plan where there is none to make: %+v", m)
	}
	// No plan is right only for the right reason, and not when nothing works.
	step.Terms = nil
	fee := []string{basket.ProblemDelivery, basket.ProblemService}
	step.NoPlan = map[string][]string{"mercado-sul.example": fee, "mercado-norte.example": fee, "mercado-leste.example": fee}
	if m := run(); m.Success != (Share{1, 1}) || m.Abstained != (Share{1, 1}) {
		t.Errorf("no plan, as expected: %+v", m)
	}
	step.Down = []string{"mercado-sul.example", "mercado-norte.example", "mercado-leste.example"}
	if m := run(); m.Success != (Share{0, 1}) || m.Abstained != (Share{0, 1}) {
		t.Errorf("no plan because no store answered: %+v", m)
	}
	step.Down, step.NoPlan = nil, nil
	step.Plan = &right
	if m := run(); m.Success != (Share{0, 1}) || m.FalseNegatives != 1 || m.FirstUseful != nil {
		t.Errorf("no plan where there is one: %+v", m)
	}
}

// Nothing of a real market is known, so it is refused instead of guessed.
func TestBasketsRunOnlyInInventedMarkets(t *testing.T) {
	c, err := Load(filepath.Join(casesDir, groceries+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pages(context.Background(), c, World{Mode: "replay", Dir: t.TempDir()}, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("a basket was replayed")
	}
	if _, err := ReadAnswers(strings.NewReader("case: "+groceries+"\nstrategy: G\nsystem: somebody\nhuman_minutes: 5\n"), c, nil); err == nil {
		t.Error("a basket was recorded")
	}
}

// Answers of a model that were kept count the time that they took.
func TestTheTimeOfAModelIsPartOfABasket(t *testing.T) {
	c, err := Load(filepath.Join(casesDir, groceries+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c.Scenarios = c.Scenarios[:1]
	dir := t.TempDir()
	number := regexp.MustCompile(`"n":(\d+)`)
	slow := inference.Func(func(_ context.Context, r inference.Request) (inference.Response, error) {
		time.Sleep(10 * time.Millisecond)
		var as []string
		for _, n := range number.FindAllStringSubmatch(r.Input, -1) {
			as = append(as, `{"n":`+n[1]+`,"answer":"same"}`)
		}
		return inference.Response{Output: []byte(`{"answers":[` + strings.Join(as, ",") + `]}`)}, nil
	})
	for _, next := range []inference.Completer{slow, nil} {
		m := &inference.Meaning{Model: "claude-opus-5-6", Effort: "medium", Completer: &inference.Replay{Dir: dir, Next: next}}
		r, err := Deterministic(context.Background(), c, m, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		if n := r.Inference.Calls; n < 6 || r.Metrics.LatencyP50 < float64(n)*10 {
			t.Errorf("%d calls of 10 ms took %f ms", n, r.Metrics.LatencyP50)
		}
	}
}

func TestBasketReport(t *testing.T) {
	c, err := Load(filepath.Join(casesDir, groceries+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c.Scenarios = c.Scenarios[:1]
	c.Scenarios[0].Steps[0].Plan = nil
	r, err := Deterministic(context.Background(), c, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := Report(&b, c, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"not confirmed by the person", "395 g", "plan   1 x mercado-sul.example/p/acucar-refinado-1kg", "wanted no plan"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "alerts") {
		t.Errorf("a basket has no alerts:\n%s", b.String())
	}
	b.Reset()
	if err := Markdown(&b, c, []Result{r}, Human{}); err != nil || !strings.Contains(b.String(), "not confirmed by the person") {
		t.Errorf("%v\n%s", err, b.String())
	}
}

// Plans are compared by their words, so the words have all that matters.
func TestPlansThatDifferReadDifferently(t *testing.T) {
	buy := map[string]int64{"b.example/p": 1, "a.example/p": 2}
	seen := map[string]bool{}
	fee := []string{"the delivery fee is not known"}
	for _, why := range []map[string][]string{nil, {"a.example": fee}, {"b.example": fee}, {"a.example": {"the service fee is not known"}}} {
		seen[Step{NoPlan: why}.planText()] = true
	}
	if len(seen) != 4 {
		t.Errorf("%v", seen)
	}
	for _, p := range []*Plan{
		{Total: "10.00", Buy: buy},
		{Total: "10.01", Buy: buy},
		{Total: "10.00", Buy: buy, Missing: []string{"ovos"}},
		{Total: "10.00", Buy: buy, Substitutes: true},
		{Total: "10.00", Buy: buy, Left: map[string]string{"ovos": "8 un"}},
		{Total: "10.00", Buy: buy, Left: map[string]string{"ovos": "9 un"}},
		{Total: "10.00", Buy: buy, IfApproved: &Plan{Total: "10.00", Buy: buy, Substitutes: true}},
		{Total: "10.00", Buy: map[string]int64{"b.example/p": 2, "a.example/p": 2}},
		{Total: "10.00", Buy: map[string]int64{"a.example/p": 2}},
	} {
		if s := (Step{Plan: p}).planText(); seen[s] {
			t.Errorf("two plans read %q", s)
		} else {
			seen[s] = true
		}
	}
	if !seen["2 x a.example/p, 1 x b.example/p: BRL 10.00"] {
		t.Errorf("%v", seen)
	}
}
