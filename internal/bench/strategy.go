package bench

import (
	"fmt"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// Strategy is a way to meet the need of a case. All are measured in the same
// way; how each gets its answers differs.
type Strategy struct {
	ID   string
	Name string
	// Runs says whether this program runs it. Answers of the others are
	// recorded by a person: see ReadAnswers.
	Runs bool
	Note string
}

// Strategies are the ones to compare. A strategy that is not available is
// listed with the reason, so that nobody reads its absence as a result.
var Strategies = []Strategy{
	{"A", "Go, deterministic", true, "available"},
	{"B", "Go and Playwright", false, "not built: no store that we may read has needed a browser yet (ADR 0019)"},
	{"C", "Go, Browser Use and the Anthropic API", false, "not built: needs a locked container and a budget (ADR 0019)"},
	{"D", "Go and inference to resolve meaning", true, "from kept answers; new ones cost money and need -spend-up-to-usd (ADR 0020)"},
	{"E", "local models", false, "outside the MVP"},
	{"F", "assistants of others", false, "ask them by hand, close in time, and record what they said"},
	{"G", "a person searching", false, "search by hand with a clock, and record what was found"},
}

// Recorded says whether a person records the answers of the strategy.
func Recorded(id string) bool {
	i := slices.IndexFunc(Strategies, func(s Strategy) bool { return s.ID == id })
	return i >= 0 && !Strategies[i].Runs
}

// matched makes r a result of strategy D when a model matched its offers.
func (r *Result) matched(m *inference.Meaning) {
	if m == nil {
		return
	}
	u := m.Used()
	r.Strategy, r.Inference, r.Effort.CostMicroUSD = "D", &u, u.CostMicroUSD
	r.Metrics.PaidRequests = u.Calls
}

// options passes m on, and nothing when there is none.
func options(o app.Options, m *inference.Meaning) app.Options {
	if m != nil {
		o.Meaning = m
	}
	return o
}

// stopwatch returns what tells the milliseconds since now. An answer of m that
// was kept or remembered counts the time it took when it was new.
func stopwatch(m *inference.Meaning) func() float64 {
	start, before := time.Now(), 0.0
	if m != nil {
		before = m.Skipped()
	}
	return func() float64 {
		ms := float64(time.Since(start).Microseconds()) / 1000
		if m != nil {
			ms += m.Skipped() - before
		}
		return ms
	}
}

// spent is what the answers of m have cost so far.
func spent(m *inference.Meaning) int64 {
	if m == nil {
		return 0
	}
	return m.Used().CostMicroUSD
}

// complete is an error when m did not answer something. The gateway goes on
// with the words then, which would be measured as if it were the model.
func complete(m *inference.Meaning) error {
	if m == nil || m.Err() == nil {
		return nil
	}
	return fmt.Errorf("strategy D is not measured: %w", m.Err())
}

// Effort is what an answer cost besides requests. Nil is not measured, which
// is not zero.
type Effort struct {
	HumanMinutes  *float64 `json:"human_minutes,omitempty"`
	Interventions *int     `json:"interventions,omitempty"` // times a person had to step in
	CostMicroUSD  int64    `json:"cost_micro_usd"`
	// CostUnknown: nobody said what it cost, which is not the same as nothing.
	CostUnknown bool `json:"cost_unknown,omitempty"`
}
