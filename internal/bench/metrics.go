package bench

import (
	"math"
	"net/url"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Result is one run of one case.
type Result struct {
	Case string `json:"case"`
	// Strategy is one of Strategies, and System what answered when it is not
	// this program.
	Strategy  string    `json:"strategy"`
	System    string    `json:"system,omitempty"`
	Mode      string    `json:"mode"`
	Extractor string    `json:"extractor"`
	Revision  string    `json:"revision"`
	StartedAt time.Time `json:"started_at"`
	Requests  int       `json:"requests"`
	// Inputs tells the requests and the kept pages of a pilot from others.
	Inputs string `json:"inputs,omitempty"`
	// CaseVersion is the version of the right answers.
	CaseVersion int              `json:"case_version"`
	Split       string           `json:"split"`
	Verdicts    []Verdict        `json:"verdicts,omitempty"`
	Criteria    []CriterionState `json:"criteria,omitempty"`
	Answers     []Answer         `json:"answers"`
	Given       []Given          `json:"given,omitempty"`
	Effort      Effort           `json:"effort"`
	// Inference is what the model of strategy D took.
	Inference *inference.Used `json:"inference,omitempty"`
	// Metrics cover the whole run, ByQuery each way of asking.
	Metrics Metrics            `json:"metrics"`
	ByQuery map[string]Metrics `json:"by_query"`
}

// Share is a count out of a total. It is not a percentage, so that one out of
// one does not look like a finding.
type Share struct {
	Right int `json:"right"`
	Of    int `json:"of"`
}

func (s *Share) add(ok bool) {
	s.Of++
	if ok {
		s.Right++
	}
}

// Mean is an average with the number of values behind it.
type Mean struct {
	Value float64 `json:"value"`
	N     int     `json:"n"`
}

func (m *Mean) add(v float64) { m.Value += (v - m.Value) / float64(m.N+1); m.N++ }

// Metrics are the automatic measurements of a run. Those that need to know the
// truth count only pages that somebody or the fixture judged. None of them is
// a human opinion: see Review.
type Metrics struct {
	Scenarios Share `json:"scenarios"`

	// Success: queries that recommended the right item with its price, stock
	// and, when asked for, delivery right; or rightly recommended nothing.
	// Those whose first offer nobody judged are not counted.
	Success Share `json:"success"`
	// FalsePositives recommended what they should not. FalseNegatives
	// recommended nothing when there was something.
	FalsePositives int `json:"false_positives"`
	FalseNegatives int `json:"false_negatives"`
	// ExactMatch: first offers that are of the product asked for.
	ExactMatch Share `json:"exact_match"`
	// SuppliersFound: stores that had something to recommend, and were named.
	SuppliersFound Share `json:"suppliers_found"`

	// Over queries that have something to recommend.
	PrecisionAt1 Mean `json:"precision_at_1"`
	PrecisionAt5 Mean `json:"precision_at_5"` // of what was shown, up to 5
	RecallAt5    Mean `json:"recall_at_5"`
	NDCGAt5      Mean `json:"ndcg_at_5"`
	// Abstained: queries with nothing to recommend that recommended nothing.
	Abstained Share `json:"abstained"`

	// Over pages: is it the product asked for?
	EntityPrecision Share   `json:"entity_precision"`
	EntityRecall    Share   `json:"entity_recall"`
	EntityF1        float64 `json:"entity_f1"`

	Price       Share `json:"price_accuracy"`
	Stock       Share `json:"stock_accuracy"`
	Shipping    Share `json:"shipping_accuracy"`
	Total       Share `json:"delivered_total_accuracy"`
	Instalments Share `json:"instalments_accuracy"`

	AlertsRight     int `json:"alerts_right"`
	AlertsFalse     int `json:"alerts_false_positive"`
	AlertsMissed    int `json:"alerts_false_negative"`
	AlertsDuplicate int `json:"alerts_duplicate"`

	SourcesAnswered Share   `json:"sources_answered"`
	LatencyP50      float64 `json:"latency_p50_ms"`
	LatencyP95      float64 `json:"latency_p95_ms"`
	// FirstUseful is the time until a query had something to recommend; nil
	// when none had.
	FirstUseful *float64 `json:"time_to_first_useful_ms"`

	PaidRequests int     `json:"paid_requests"` // answers of a paid model, also when kept from before
	HeapMiB      float64 `json:"heap_mib"`
	CPUSeconds   float64 `json:"cpu_seconds"`
}

func newResult(c Case, mode string) Result {
	r := Result{Case: c.ID, CaseVersion: c.Version, Split: c.Split, Strategy: "A", Mode: mode, Extractor: jsonld.Version, Revision: "unknown", StartedAt: time.Now().UTC(), Answers: []Answer{}}
	if b, ok := debug.ReadBuildInfo(); ok {
		dirty := ""
		for _, s := range b.Settings {
			switch {
			case s.Key == "vcs.revision":
				r.Revision = s.Value
			case s.Key == "vcs.modified" && s.Value == "true":
				dirty = "+changes"
			}
		}
		r.Revision += dirty
	}
	return r
}

// shown lists what a query recommended, best first.
func shown(o service.RecommendOutput) []service.Choice {
	if o.Pick == nil {
		return nil
	}
	return append([]service.Choice{*o.Pick}, o.Alternatives...)
}

func (r *Result) finish() {
	r.Metrics = measure(r.Answers)
	m := &r.Metrics
	for _, v := range r.Verdicts {
		m.Scenarios.add(v.Pass)
		countAlerts(m, v.WantAlerts, v.GotAlerts)
	}
	r.ByQuery = map[string]Metrics{}
	for _, a := range r.Answers {
		if _, done := r.ByQuery[a.Query]; !done {
			r.ByQuery[a.Query] = measure(slices.DeleteFunc(slices.Clone(r.Answers), func(b Answer) bool { return b.Query != a.Query }))
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	m.HeapMiB = float64(mem.HeapInuse) / (1 << 20)
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
		m.CPUSeconds = time.Duration(u.Utime.Nano() + u.Stime.Nano()).Seconds()
	}
}

func measure(answers []Answer) (m Metrics) {
	var times []float64
	elapsed := 0.0
	for _, a := range answers {
		times = append(times, a.Millis)
		elapsed += a.Millis
		if a.Basket != nil {
			if a.Verdict != nil {
				m.basket(*a.Verdict)
			}
			m.SourcesAnswered.Right += okSources(a.Basket.Sources)
			m.SourcesAnswered.Of += len(a.Basket.Sources)
			if a.Basket.Best != nil && m.FirstUseful == nil {
				at := elapsed
				m.FirstUseful = &at
			}
			continue
		}
		if a.Output.Pick != nil && m.FirstUseful == nil {
			at := elapsed
			m.FirstUseful = &at
		}
		m.SourcesAnswered.Right += okSources(a.Output.Sources)
		m.SourcesAnswered.Of += len(a.Output.Sources)
		if len(a.Truth) > 0 {
			m.judge(a)
		}
	}
	if p, c := m.EntityPrecision, m.EntityRecall; p.Right > 0 {
		m.EntityF1 = 2 * float64(p.Right) / float64(p.Of+c.Of)
	}
	m.LatencyP50, m.LatencyP95 = percentile(times, 0.5), percentile(times, 0.95)
	return m
}

func countAlerts(m *Metrics, want, got []monitor.AlertKind) {
	left := slices.Clone(want)
	for _, k := range got {
		if i := slices.Index(left, k); i >= 0 {
			left = slices.Delete(left, i, i+1)
			m.AlertsRight++
		} else if slices.Contains(want, k) {
			m.AlertsDuplicate++
		} else {
			m.AlertsFalse++
		}
	}
	m.AlertsMissed += len(left)
}

// judge compares one answer with the truth about its pages.
func (m *Metrics) judge(a Answer) {
	truth := map[string]Truth{}
	delivered := a.Output.PriceBasis == service.BasisDelivered
	good := 0
	budget := minor(a.MaxPrice)
	gone := func(t Truth) bool { return t.Hidden || t.InStock != nil && !*t.InStock }
	recommendable := func(t Truth) bool {
		if !t.Match || gone(t) || delivered && t.Shipping == nil {
			return false
		}
		if budget == nil || t.Price == nil {
			return true
		}
		cost := *t.Price
		if delivered {
			cost += *t.Shipping
		}
		return cost <= *budget
	}
	for _, t := range a.Truth {
		truth[t.URL] = t
		if recommendable(t) {
			good++
		}
	}
	// Pages nobody judged count neither way.
	var hits []bool
	named := map[string]bool{}
	for _, c := range shown(a.Output) {
		named[c.Offer.URL] = true
		if t, ok := truth[c.Offer.URL]; ok {
			hits = append(hits, recommendable(t))
			m.attributes(c, t, delivered)
		}
	}
	for _, c := range a.Output.ToCheck {
		if c.Code != service.CheckProduct && c.Code != service.CheckConstraint {
			named[c.Offer.URL] = true
		}
	}
	for _, t := range a.Truth {
		if t.Match && gone(t) {
			continue // rightly left out for another reason
		}
		if t.Match {
			m.EntityRecall.add(named[t.URL])
		}
		if named[t.URL] {
			m.EntityPrecision.add(t.Match)
		}
	}
	suppliers := map[string]bool{} // and whether one of its offers was named
	for _, t := range a.Truth {
		if recommendable(t) {
			h := host(t.URL)
			suppliers[h] = suppliers[h] || named[t.URL]
		}
	}
	for _, found := range suppliers {
		m.SuppliersFound.add(found)
	}
	if a.unsure.first {
		return
	}
	m.task(a, truth, good, recommendable)
	if good == 0 {
		if a.Output.Pick == nil {
			m.Abstained.add(true)
		} else if _, judged := truth[a.Output.Pick.Offer.URL]; judged {
			m.Abstained.add(false)
		}
		return
	}
	top := hits[:min(len(hits), 5)]
	right, dcg, ideal := 0, 0.0, 0.0
	for i, ok := range top {
		if ok {
			right++
			dcg += 1 / math.Log2(float64(i+2))
		}
	}
	for i := range min(good, 5) {
		ideal += 1 / math.Log2(float64(i+2))
	}
	first := 0.0
	if len(top) > 0 && top[0] {
		first = 1
	}
	m.PrecisionAt1.add(first)
	if a.unsure.five {
		return
	}
	m.PrecisionAt5.add(float64(right) / float64(max(len(top), 1)))
	m.RecallAt5.add(float64(right) / float64(min(good, 5)))
	m.NDCGAt5.add(dcg / ideal)
}

// task judges the query as a whole.
func (m *Metrics) task(a Answer, truth map[string]Truth, good int, recommendable func(Truth) bool) {
	p := a.Output.Pick
	if p == nil {
		m.Success.add(good == 0)
		if good > 0 {
			m.FalseNegatives++
		}
		return
	}
	t, ok := truth[p.Offer.URL]
	if !ok {
		return
	}
	m.ExactMatch.add(t.Match)
	if !recommendable(t) {
		m.FalsePositives++
		m.Success.add(false)
		return
	}
	var one Metrics
	one.attributes(*p, t, a.Output.PriceBasis == service.BasisDelivered)
	right := func(s Share) bool { return s.Right == s.Of }
	// What it left out, the person still has to find.
	told := t.InStock == nil || p.Offer.Stock.Value != nil
	m.Success.add(told && right(one.Price) && right(one.Stock) && right(one.Shipping) && right(one.Total))
}

func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// Shareable is r as it may be kept and shown: of a held-out case, only the
// totals. Its details would be used, even without meaning to, to fit to it.
func (r Result) Shareable() Result {
	if r.Split == HeldOut {
		r.Answers, r.Verdicts, r.Criteria, r.Given, r.ByQuery = []Answer{}, nil, nil, nil, nil
	}
	return r
}

func (m *Metrics) attributes(c service.Choice, t Truth, delivered bool) {
	if t.Price != nil {
		m.Price.add(c.Price.AmountMinor == *t.Price)
	}
	if t.InStock != nil && c.Offer.Stock.Value != nil {
		m.Stock.add((*c.Offer.Stock.Value == commerce.StockInStock) == *t.InStock)
	}
	if t.InstalmentsTotal != nil {
		p := c.Offer.Installments.Value
		m.Instalments.add(p != nil && p.Total.AmountMinor == *t.InstalmentsTotal)
	}
	if !delivered || t.Shipping == nil {
		return
	}
	m.Shipping.add(c.Shipping != nil && c.Shipping.Cost.Value != nil && c.Shipping.Cost.Value.AmountMinor == *t.Shipping)
	if t.Price != nil {
		m.Total.add(c.Total != nil && c.Total.AmountMinor == *t.Price+*t.Shipping)
	}
}

// percentile is the nearest-rank percentile.
func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Sorted(slices.Values(v))
	return v[max(int(math.Ceil(p*float64(len(v))))-1, 0)]
}
