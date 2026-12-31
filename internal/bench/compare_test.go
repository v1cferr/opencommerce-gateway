package bench

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

func brl(v int64) *commerce.Money { m, _ := commerce.New(v, commerce.BRL); return &m }

func pick(url string, item, total int64) service.RecommendOutput {
	c := service.Choice{Offer: commerce.Offer{URL: url}, Price: *brl(item)}
	if total > 0 {
		c.Total = brl(total)
	}
	return service.RecommendOutput{Pick: &c}
}

func TestInterval(t *testing.T) {
	// Wilson's 95% interval, as published for 8 of 10.
	lo, hi := Share{8, 10}.Interval()
	if math.Abs(lo-0.490) > 0.001 || math.Abs(hi-0.943) > 0.001 {
		t.Errorf("%.3f to %.3f", lo, hi)
	}
	if lo, hi := (Share{}).Interval(); lo != 0 || hi != 1 {
		t.Errorf("nothing measured says something: %v to %v", lo, hi)
	}
}

func TestCompare(t *testing.T) {
	minutes := func(v float64) *float64 { return &v }
	old := Result{Case: "A", CaseVersion: 1, Strategy: "G", Verdicts: []Verdict{{Scenario: "kept", Step: 1, Pass: true}, {Scenario: "lost", Step: 1, Pass: true}, {Scenario: "won", Step: 1}},
		Answers: []Answer{{Query: "q", Output: pick("https://a/1", 30000, 32000)}}, Effort: Effort{HumanMinutes: minutes(25)}}
	fresh := Result{Case: "A", CaseVersion: 1, Strategy: "A", Verdicts: []Verdict{{Scenario: "kept", Step: 1, Pass: true}, {Scenario: "lost", Step: 1}, {Scenario: "won", Step: 1, Pass: true}},
		Answers: []Answer{{Query: "q", Output: pick("https://b/1", 28000, 31000)}}, Effort: Effort{HumanMinutes: minutes(4)}}
	d, err := Compare(old, fresh)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(d.Lost, ",") != "lost, day 1" || strings.Join(d.Won, ",") != "won, day 1" {
		t.Errorf("lost %q, won %q", d.Lost, d.Won)
	}
	if d.MoneySaved == nil || d.MoneySaved.AmountMinor != 1000 || d.Basis != "delivered" || d.MinutesSaved == nil || *d.MinutesSaved != 21 {
		t.Errorf("%+v", d)
	}
	// A price without the delivery is not compared with one that has it.
	fresh.Answers[0].Output = pick("https://b/1", 28000, 0)
	if d, _ := Compare(old, fresh); d.Basis != "item" || d.MoneySaved.AmountMinor != 2000 {
		t.Errorf("%+v", d)
	}
	// An offer known to be of something else saves nothing.
	fresh.Answers[0].Truth = []Truth{{URL: "https://b/1"}}
	if d, _ := Compare(old, fresh); d.MoneySaved != nil {
		t.Errorf("money saved with the wrong item: %v", d.MoneySaved)
	}
	fresh.CaseVersion = 2
	if _, err := Compare(old, fresh); err == nil {
		t.Error("results with different right answers were compared")
	}
}

// A held-out case tells how it went, and nothing that helps to fit to it.
func TestHeldOutShowsOnlyTotals(t *testing.T) {
	r := Result{Case: "A", Split: HeldOut, Verdicts: []Verdict{{Scenario: "secret", Pass: true}}, Criteria: []CriterionState{{ID: "secret"}},
		Answers: []Answer{{Query: "secret", Output: pick("https://a/secret", 1, 0)}}, Given: []Given{{URL: "https://a/secret"}}}
	r.finish()
	r = r.Shareable()
	var b bytes.Buffer
	if err := Report(&b, Case{ID: "A", Title: "t", Queries: []Query{{Name: "secret"}}}, r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "secret") || len(r.Answers)+len(r.Verdicts)+len(r.Criteria)+len(r.Given)+len(r.ByQuery) != 0 {
		t.Errorf("%s\n%+v", b.String(), r)
	}
	if r.Metrics.Scenarios != (Share{1, 1}) {
		t.Errorf("the totals are gone: %+v", r.Metrics.Scenarios)
	}
}

// With no known truth there are no mistakes to count, which is not the same
// as making none.
func TestNothingJudgedIsNotPerfect(t *testing.T) {
	r := Result{Case: "A", Mode: "replay", Answers: []Answer{{Query: "q", Output: pick("https://a/1", 1, 0)}}}
	r.finish()
	var b bytes.Buffer
	if err := (Diff{Old: r, New: r}).Print(&b); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(b.String(), "\n") {
		if (strings.Contains(line, "recommendations") || strings.Contains(line, "successful task")) && strings.Count(line, "not measured") != 2 {
			t.Error(line)
		}
	}
}

// The right item with a wrong price is not a task done.
func TestATaskNeedsTheRightPrice(t *testing.T) {
	for price, want := range map[int64]int{100: 1, 101: 0} {
		r := Result{Answers: []Answer{{Query: "q", Output: pick("https://a/1", 100, 0), Truth: []Truth{{URL: "https://a/1", Match: true, Price: &price}}}}}
		r.finish()
		if r.Metrics.Success != (Share{want, 1}) || r.Metrics.ExactMatch != (Share{1, 1}) {
			t.Errorf("%d: %+v", price, r.Metrics)
		}
	}
}
