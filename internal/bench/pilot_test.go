package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/reviewui"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

const pilotSets = "../../benchmarks/commercebench-br/pilot/"

// The public sets can be read, cover every kind of request, and say nothing
// of each other's.
func TestPilotSets(t *testing.T) {
	topics, asked := map[string]bool{}, map[string]bool{}
	for split, prefix := range map[string]string{Development: "PD-", Validation: "PV-"} {
		p, err := LoadPilot(pilotSets + split + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		if p.Split != split || len(p.Needs) != 10 {
			t.Errorf("%s has %d requests of %s", split, len(p.Needs), p.Split)
		}
		for _, n := range p.Needs {
			if !strings.HasPrefix(n.ID, prefix) || asked[n.Request] {
				t.Errorf("%s: another set's, or twice", n.ID)
			}
			asked[n.Request] = true
			for _, x := range n.Topics {
				topics[x] = true
			}
		}
	}
	if len(topics) != 11 {
		t.Errorf("topics: %v", topics)
	}
}

func TestPilotFormatIsStrict(t *testing.T) {
	const head = "schema_version: commercebench-pilot/v1\nversion: 1\nsplit: development\nneeds:\n"
	const good = "  - {id: PD-01, topics: [exact], request: r, rules: [x], ask: {query: q}}\n"
	for name, c := range map[string]struct {
		text string
		ok   bool
	}{
		"good":           {good, true},
		"twice":          {good + good, false},
		"no rules":       {"  - {id: PD-01, topics: [exact], request: r, ask: {query: q}}\n", false},
		"neither":        {"  - {id: PD-01, topics: [exact], request: r, rules: [x]}\n", false},
		"misspelled":     {"  - {id: PD-01, topics: [exact], request: r, rules: [x], ask: {query: q, max_prise: '1'}}\n", false},
		"a case's money": {"  - {id: PD-01, topics: [exact], request: r, rules: [x], ask: {query: q, max_price: cheap}}\n", false},
	} {
		path := filepath.Join(t.TempDir(), "p.yaml")
		if err := os.WriteFile(path, []byte(head+c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadPilot(path); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func pilotOf() (Pilot, Scenario) {
	p := Pilot{Version: 1, Split: Development, Needs: []Need{
		{ID: "PD-01", Request: "quero um mouse", Rules: []string{"o certo"}, Ask: &service.RecommendInput{Query: "mouse exemplo viper", CEP: "13560-000"}},
		{ID: "PD-02", Request: "uma lista", Basket: &service.BasketInput{CEP: "13560-000", Needs: []service.BasketNeed{
			{Name: "café", BasketWant: service.BasketWant{Query: "café aurora", Amount: "500 g"}},
			{Name: "chá", BasketWant: service.BasketWant{Query: "chá mate", Amount: "500 g"}},
		}}},
	}}
	freight := "10.00"
	s := Scenario{Steps: []Step{{Offers: []Offer{
		{Page: "um.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper Turbo\u202e", Price: "100.00", Shipping: &freight},
		{Page: "dois.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper", Price: "150.00"},
		{Page: "dois.example/p/mouse-exemplo-viper-preto", Title: "Suporte Mouse Exemplo Viper", Price: "20.00"},
		{Page: "um.example/p/cafe-aurora-500g", Title: "Café Aurora 500g", Price: "20.00", Shipping: &freight},
	}}}}
	return p, s
}

func pilotRun(t *testing.T, p Pilot, s Scenario, m *inference.Meaning) Result {
	t.Helper()
	r, err := RunPilot(context.Background(), p, World{Mode: "replay", Dir: t.TempDir(), Stores: s.Hosts(), Gap: -1, Refresh: time.Minute, Meaning: m,
		Fetcher: func(egress.Config) jsonld.Fetcher { return NewMarket(s, time.Now) }}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A set asks many things in a row. None of them may go without an answer
// because of that, or because a store refused some pages before.
func TestPilotWaitsInsteadOfGivingUp(t *testing.T) {
	p, s := pilotOf()
	n := p.Needs[0]
	p.Needs = nil
	for i := range 6 {
		n.ID = fmt.Sprintf("PD-%02d", i+1)
		p.Needs = append(p.Needs, n)
	}
	refused := Offer{Page: "tres.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper", Price: "1.00"}
	s.Steps[0].Offers = append(s.Steps[0].Offers, refused)
	r, err := RunPilot(context.Background(), p, World{Mode: "live", Dir: t.TempDir(), Stores: s.Hosts(), Gap: time.Microsecond, Refresh: time.Minute,
		Fetcher: func(egress.Config) jsonld.Fetcher {
			m := NewMarket(s, time.Now)
			return fetch(func(ctx context.Context, raw string, c egress.RedirectCheck) (egress.Response, error) {
				if raw == refused.URL() {
					return egress.Response{}, errors.New("the store is broken")
				}
				return m.Get(ctx, raw, c)
			})
		}}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Metrics.SourcesAnswered; got != (Share{12, 18}) {
		t.Errorf("sources that answered: %+v", got)
	}
	for _, a := range r.Answers {
		for _, src := range a.Output.Sources {
			if src.Outcome == federation.OutcomeRateLimited || src.Outcome == federation.OutcomeCircuitOpen {
				t.Errorf("%s: %s was not asked: %s", a.Query, src.ProviderID, src.Outcome)
			}
		}
	}
}

// A person judges the offers of both strategies without a sign of who made
// them, and only then are they told apart.
func TestPilotIsJudgedBlind(t *testing.T) {
	p, s := pilotOf()
	a := pilotRun(t, p, s, nil)
	e := &inference.Estimate{}
	if pilotRun(t, p, s, &inference.Meaning{Completer: e, Model: "claude-opus-5-6", Effort: "medium"}); e.Calls != 2 || e.MostMicroUSD <= 0 {
		t.Errorf("estimate: %+v", e)
	}
	d := pilotRun(t, p, s, &inference.Meaning{Model: "claude-opus-5-6", Completer: inference.Func(func(_ context.Context, r inference.Request) (inference.Response, error) {
		var in struct {
			Titles []struct {
				N     int    `json:"n"`
				Title string `json:"title"`
			} `json:"titles"`
		}
		if err := json.Unmarshal([]byte(r.Input), &in); err != nil {
			return inference.Response{}, err
		}
		var said []map[string]any
		for _, x := range in.Titles {
			answer := "same"
			if strings.Contains(x.Title, "Turbo") || strings.Contains(x.Title, "Suporte") {
				answer = "different"
			}
			said = append(said, map[string]any{"n": x.N, "answer": answer})
		}
		b, err := json.Marshal(map[string]any{"answers": said})
		return inference.Response{Output: b, CostMicroUSD: 1000}, err
	})})
	if d.Answers[0].CostMicroUSD != 1000 || d.Answers[1].CostMicroUSD != 1000 || a.Answers[0].CostMicroUSD != 0 {
		t.Errorf("costs: %d, %d, %d", d.Answers[0].CostMicroUSD, d.Answers[1].CostMicroUSD, a.Answers[0].CostMicroUSD)
	}
	sheet := PilotSheet(p, reviewui.Sheet{}, a, d)
	if len(sheet.Queries) != 2 || len(sheet.Queries[0].Items) != 3 || len(sheet.Queries[1].Items) != 1 {
		t.Fatalf("%+v", sheet)
	}
	text, _ := json.Marshal(sheet)
	for _, hint := range []string{"strategy", "rank", "\u202e", "13560", `"A"`, `"D"`} {
		if strings.Contains(string(text), hint) {
			t.Errorf("the sheet has %q: %s", hint, text)
		}
	}
	// The order and the ids do not depend on which result came first.
	if other, _ := json.Marshal(PilotSheet(p, reviewui.Sheet{}, d, a)); string(other) != string(text) {
		t.Errorf("another sheet:\n%s\n%s", text, other)
	}
	// What was on a sheet stays on it.
	if again := PilotSheet(Pilot{Version: 1, Split: Development, Needs: p.Needs}, sheet, Result{}); len(again.Queries[0].Items) != 3 {
		t.Errorf("items were lost: %+v", again)
	}

	// The results are kept, and do not say where the person lives.
	kept, _ := json.Marshal(a)
	if strings.Contains(string(kept), "13560000") || strings.Contains(string(kept), "13560-000") || strings.Count(string(kept), "13560-***") < 3 {
		t.Errorf("the result has the whole CEP, or none: %s", kept)
	}

	answers := reviewui.Answers{Items: map[string]reviewui.ItemAnswer{}}
	before := p.Judge(sheet, answers, a)[0]
	if m := before.Result.Metrics; m.Success.Of != 0 || before.Judged.Right != 0 || before.Judged.Of != 1 {
		t.Errorf("measured without a person: %+v", before)
	}
	for _, q := range sheet.Queries {
		for _, it := range q.Items {
			v := reviewui.No
			if it.Title == "Mouse Exemplo Viper" || it.Need == "café" {
				v = reviewui.Yes
			}
			answers.Items[it.ID] = reviewui.ItemAnswer{Matches: v}
		}
	}
	d.Answers[0].Output.PriceBasis = service.BasisDelivered // nobody judges that cost
	both := p.Judge(sheet, answers, a, d)
	sa, sd := both[0], both[1]
	if m := sa.Result.Metrics; m.FalsePositives != 1 || m.PrecisionAt1.Value != 0 || m.PrecisionAt5.Value != 0.5 || m.RecallAt5.Value != 1 {
		t.Errorf("A: %+v", m)
	}
	if m := sd.Result.Metrics; m.FalsePositives != 0 || m.PrecisionAt1.Value != 1 || m.Success != (Share{1, 1}) {
		t.Errorf("D: %+v", m)
	}
	if sa.BasketItems != (Share{1, 1}) || sa.BasketFilled != (Share{1, 2}) || sa.Answered != (Share{1, 1}) {
		t.Errorf("list: %+v", sa)
	}
	var out strings.Builder
	if err := PilotReport(&out, p, []PilotScore{sa, sd}, answers, sheet); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"0 went right only with A, 1 only with D", "precision at 1", "US$ 0.0020", "US$ 0.0010", "answered 4 of 6"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), ".example") || strings.Contains(out.String(), "Viper") {
		t.Errorf("the report names offers:\n%s", out.String())
	}
}

// The person says what an offer is. Whether it could be bought, and for how
// much, is in its page: sold out or too dear is rightly not recommended.
func TestRightOffersThatCannotBeRecommended(t *testing.T) {
	p, s := pilotOf()
	ask := *p.Needs[0].Ask
	ask.MaxPrice = "120.00"
	p.Needs = []Need{{ID: "PD-01", Ask: &ask}}
	for name, c := range map[string]struct {
		offers  []Offer
		success bool
	}{
		"too dear":          {[]Offer{{Page: "um.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper", Price: "150.00"}}, true},
		"sold out":          {[]Offer{{Page: "um.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper", Price: "100.00", SoldOut: true}}, true},
		"no price to trust": {[]Offer{{Page: "um.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper", Price: "100.00", OtherPrice: "110.00"}}, true},
		"missed":            {[]Offer{{Page: "um.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper Turbo Reposição", Price: "100.00"}}, false},
	} {
		s.Steps = []Step{{Offers: c.offers}}
		r := pilotRun(t, p, s, nil)
		a := reviewui.Answers{Items: map[string]reviewui.ItemAnswer{itemID("PD-01", "", c.offers[0].URL()): {Matches: reviewui.Yes}}}
		if r.Answers[0].Output.Pick != nil {
			t.Fatalf("%s: recommended", name)
		}
		m := p.Judge(PilotSheet(p, reviewui.Sheet{}, r), a, r)[0].Result.Metrics
		if got := m.Success; got.Of != 1 || got.Right == 1 != c.success || m.FalseNegatives == 0 != c.success {
			t.Errorf("%s: %+v, %d missed", name, got, m.FalseNegatives)
		}
		if m.Price.Of != 0 || m.Stock.Of != 0 {
			t.Errorf("%s: a page was compared with itself", name)
		}
	}
}

// said makes results by hand: the offers that each one recommends, of a pool
// that both read.
func said(strategy string, pool []string, picks ...string) Result {
	offer := func(name string) commerce.Offer {
		stock, price := commerce.StockInStock, commerce.Money{AmountMinor: 10000, Currency: commerce.BRL}
		return commerce.Offer{URL: "https://um.example/p/" + name, Title: &commerce.Field[string]{Value: &name},
			Stock:     commerce.Field[commerce.StockState]{Value: &stock, Status: commerce.StatusVerified},
			ListPrice: commerce.Field[commerce.Money]{Value: &price, Status: commerce.StatusVerified}}
	}
	a := Answer{Query: "PD-01", CostMicroUSD: 500}
	for i, n := range picks {
		c := service.Choice{Offer: offer(n)}
		if i == 0 {
			a.Output.Pick = &c
		} else {
			a.Output.Alternatives = append(a.Output.Alternatives, c)
		}
	}
	for _, n := range pool {
		a.Also = append(a.Also, offer(n))
	}
	return Result{Case: "pilot-development", CaseVersion: 1, Strategy: strategy, Inputs: "x", Answers: []Answer{a}, Effort: Effort{CostMicroUSD: 9000}}
}

func onePilot() Pilot {
	return Pilot{Version: 1, Split: Development, Needs: []Need{{ID: "PD-01", Request: "quero um mouse", Ask: &service.RecommendInput{Query: "mouse"}}}}
}

func answered(better string, vs map[string]string) reviewui.Answers {
	a := reviewui.Answers{Items: map[string]reviewui.ItemAnswer{}, Queries: map[string]reviewui.QueryAnswer{"PD-01": {MissingBetter: better}}}
	for n, v := range vs {
		a.Items[itemID("PD-01", "", "https://um.example/p/"+n)] = reviewui.ItemAnswer{Matches: v}
	}
	return a
}

// What the person did not say counts neither for a strategy nor against it,
// and both are measured on the same requests.
func TestUnjudgedOffersFavourNobody(t *testing.T) {
	pool := []string{"a", "b", "c"}
	const yes, no, unsure = reviewui.Yes, reviewui.No, reviewui.Unsure
	for name, c := range map[string]struct {
		a, d    []string
		answers map[string]string
		better  string
		tasks   [2]Share // of A and D
		at5     int      // requests measured at five
	}{
		"both picks judged":              {[]string{"a"}, []string{"b"}, map[string]string{"a": yes, "b": no}, "", [2]Share{{1, 1}, {0, 1}}, 1},
		"one pick is new":                {[]string{"a"}, []string{"b"}, map[string]string{"a": yes}, "", [2]Share{}, 0},
		"one pick is unsure":             {[]string{"a"}, []string{"b"}, map[string]string{"a": yes, "b": unsure, "c": no}, "", [2]Share{}, 0},
		"an alternative is unsure":       {[]string{"a", "c"}, []string{"b"}, map[string]string{"a": yes, "b": no, "c": unsure}, "", [2]Share{{1, 1}, {0, 1}}, 0},
		"abstained, and all are wrong":   {nil, []string{"b"}, map[string]string{"a": no, "b": no, "c": no}, "", [2]Share{{1, 1}, {0, 1}}, 0},
		"abstained, and not all judged":  {nil, []string{"b"}, map[string]string{"a": no, "b": no}, "", [2]Share{}, 0},
		"abstained, and there is better": {nil, []string{"b"}, map[string]string{"a": no, "b": no, "c": no}, yes, [2]Share{}, 0},
		"abstained, and one was right":   {nil, []string{"b"}, map[string]string{"a": yes, "b": no, "c": no}, "", [2]Share{{0, 1}, {0, 1}}, 1},
	} {
		p, a, d := onePilot(), said("A", pool, c.a...), said("D", pool, c.d...)
		sheet := PilotSheet(p, reviewui.Sheet{}, a, d)
		got := p.Judge(sheet, answered(c.better, c.answers), a, d)
		for i, x := range got {
			m := x.Result.Metrics
			if m.Success != c.tasks[i] || m.PrecisionAt5.N != c.at5 || m.RecallAt5.N != c.at5 || m.PrecisionAt1.N > m.Success.Of {
				t.Errorf("%s, %s: tasks %+v, at one over %d, at five over %d", name, x.Result.Strategy, m.Success, m.PrecisionAt1.N, m.PrecisionAt5.N)
			}
		}
	}
}

// A request that failed is not one that rightly recommends nothing.
func TestAFailureIsNotAnAbstention(t *testing.T) {
	p, a, d := onePilot(), said("A", nil), said("D", []string{"a", "b"}, "a")
	a.Answers[0].Error = "broken"
	sheet := PilotSheet(p, reviewui.Sheet{}, a, d)
	got := p.Judge(sheet, answered("", map[string]string{"a": reviewui.No}), a, d)
	if x := got[1]; x.Result.Metrics.Success != (Share{0, 1}) {
		t.Errorf("D is not measured because A failed: %+v", x.Result.Metrics.Success)
	}
	if x := got[0]; x.Failed != (Share{1, 1}) || x.Answered.Of != 0 || x.Result.Metrics.Abstained.Of != 0 || x.Result.Metrics.Success.Of != 0 {
		t.Errorf("A: %+v", x)
	}
}

// What was recommended and is the product is right, whatever this program
// would say about its page now.
func TestWhatWasRecommendedIsNotHidden(t *testing.T) {
	p, a := onePilot(), said("A", []string{"a"}, "a")
	a.Answers[0].Output.Pick.Offer.Stock.Value = nil
	a.Answers[0].Also[0].Stock.Value = nil
	got := p.Judge(PilotSheet(p, reviewui.Sheet{}, a), answered("", map[string]string{"a": reviewui.Yes}), a)
	if m := got[0].Result.Metrics; m.Success != (Share{1, 1}) || m.FalsePositives != 0 {
		t.Errorf("%+v", m)
	}
}

// The person also says which requests are unclear, and where they know better.
func TestReportHasWhatIsSaidAboutRequests(t *testing.T) {
	p, a, d := onePilot(), said("A", []string{"a"}), said("D", []string{"a"}, "a")
	sheet, says := PilotSheet(p, reviewui.Sheet{}, a, d), answered(reviewui.Yes, nil)
	q := says.Queries["PD-01"]
	q.Clear = reviewui.No
	says.Queries["PD-01"] = q
	got := p.Judge(sheet, says, a, d)
	if got[0].Unclear != (Share{1, 1}) || got[1].Unclear != (Share{0, 1}) {
		t.Errorf("%+v, %+v", got[0].Unclear, got[1].Unclear)
	}
	var out strings.Builder
	if err := PilotReport(&out, p, got, says, sheet); err != nil || !strings.Contains(out.String(), "In 1 of the 1 requests the person knows a better option") {
		t.Errorf("%v\n%s", err, out.String())
	}
}

// The offers left to judge are those of the same question, part number and all.
func TestPoolIsOfTheSameQuestion(t *testing.T) {
	p, s := pilotOf()
	ask := *p.Needs[0].Ask
	ask.MPN = "AB01-04640100"
	p.Needs = []Need{{ID: "PD-01", Ask: &ask}}
	// A store reads few pages. Only the part number puts the last one among them.
	s.Steps[0].Offers = []Offer{{Page: "um.example/p/mouse-exemplo-viper-de-mesa-ab01-04640100", Title: "Mouse Exemplo Viper", Price: "100.00", MPN: ask.MPN}}
	for i := range 6 {
		s.Steps[0].Offers = append(s.Steps[0].Offers, Offer{Page: fmt.Sprintf("um.example/p/mouse-exemplo-viper-%c", 'a'+i), Title: "Mouse Exemplo Viper", Price: "100.00"})
	}
	a := pilotRun(t, p, s, nil).Answers[0]
	if a.Output.Pick == nil || !slices.ContainsFunc(a.Also, func(o commerce.Offer) bool { return o.URL == a.Output.Pick.Offer.URL }) {
		t.Errorf("recommended: %t, and it is not among the %d to judge", a.Output.Pick != nil, len(a.Also))
	}
}

// The cost of a task done is that of the requests whose result is known.
func TestCostOfATaskDone(t *testing.T) {
	p, d := onePilot(), said("D", []string{"a"}, "a")
	sheet, yes := PilotSheet(p, reviewui.Sheet{}, d), answered("", map[string]string{"a": reviewui.Yes})
	var out strings.Builder
	if err := PilotReport(&out, p, p.Judge(sheet, yes, d), yes, sheet); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "US$ 0.0005") || strings.Count(out.String(), "US$ 0.0090") != 2 {
		t.Errorf("%s", out.String())
	}
}

// Offers that a later result brings come with as many that nobody proposed.
func TestLateProposalsDoNotStandOut(t *testing.T) {
	var pool []string
	for i := range 20 {
		pool = append(pool, fmt.Sprintf("x%02d", i))
	}
	p, a := onePilot(), said("A", pool, "x00")
	first := PilotSheet(p, reviewui.Sheet{}, a)
	has := map[string]bool{}
	for _, it := range first.Queries[0].Items {
		has[it.Title] = true
	}
	var late []string
	for _, n := range pool {
		if !has[n] && len(late) < 2 {
			late = append(late, n)
		}
	}
	d := said("D", pool, late...)
	second := PilotSheet(p, first, a, d)
	if n := len(second.Queries[0].Items); len(first.Queries[0].Items) != maxJudged || n != maxJudged+4 {
		t.Errorf("%d items, then %d", len(first.Queries[0].Items), n)
	}
	if third := PilotSheet(p, second, a, d); len(third.Queries[0].Items) != maxJudged+4 {
		t.Errorf("the sheet grows by itself: %d", len(third.Queries[0].Items))
	}
	if n := Unlisted(first, a, d); n != 2 {
		t.Errorf("%d proposals are not on the first sheet", n)
	}
	if n := Unlisted(second, a, d); n != 0 {
		t.Errorf("%d proposals are not on the second sheet", n)
	}
	// Other pages are another sheet: the same address may show another thing.
	a.Inputs = "y"
	if other := PilotSheet(p, second, a); other.ID == second.ID || len(other.Queries[0].Items) != maxJudged {
		t.Errorf("%s has %d items", other.ID, len(other.Queries[0].Items))
	}
}

func TestTextOfAStoreDoesNotTurnThePageAround(t *testing.T) {
	title := "Mouse \u202eoditrevni\u202c\x1b[31m"
	it := reviewItem("PD-01", proposal{offer: commerce.Offer{URL: "https://um.example/p/1", Title: &commerce.Field[string]{Value: &title}, Merchant: commerce.Merchant{Name: "Loja\u200b"}}})
	if it.Title != "Mouse oditrevni[31m" || it.Seller != "Loja" {
		t.Errorf("%q, %q", it.Title, it.Seller)
	}
}

func TestPilotUsesTheCEPOfThePerson(t *testing.T) {
	p, _ := pilotOf()
	q := p
	q.SetCEP("01001000")
	if q.Needs[0].Ask.CEP != "01001000" || q.Needs[1].Basket.CEP != "01001000" || p.Needs[0].Ask.CEP != "13560-000" || p.Needs[1].Basket.CEP != "13560-000" {
		t.Errorf("%+v, %+v", q.Needs[0].Ask, p.Needs[0].Ask)
	}
}
