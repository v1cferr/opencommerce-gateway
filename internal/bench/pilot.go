package bench

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/google/jsonschema-go/jsonschema"

	commercebench "github.com/v1cferr/opencommerce-gateway/benchmarks/commercebench-br"
	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/reviewui"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Pilot is a set of requests that are answered from pages of real stores. What
// is right is not written down: a person judges the offers, without knowing
// who proposed them.
type Pilot struct {
	SchemaVersion string `json:"schema_version"`
	Version       int    `json:"version"`
	Split         string `json:"split"`
	Needs         []Need `json:"needs"`
}

// Need is one request, in the words of a person and as the gateway is asked.
type Need struct {
	ID      string                  `json:"id"`
	Topics  []string                `json:"topics"`
	Request string                  `json:"request"`
	Rules   []string                `json:"rules"`
	Ask     *service.RecommendInput `json:"ask,omitempty"`
	Basket  *service.BasketInput    `json:"basket,omitempty"`
}

var pilotFormat = sync.OnceValues(func() (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(commercebench.PilotV1, &s); err != nil {
		return nil, fmt.Errorf("bench: the schema of the pilot: %w", err)
	}
	return s.Resolve(&jsonschema.ResolveOptions{Loader: func(*url.URL) (*jsonschema.Schema, error) {
		var s jsonschema.Schema // the only other one that it may refer to
		return &s, json.Unmarshal(commercebench.CaseV1, &s)
	}})
})

// LoadPilot reads a set of requests.
func LoadPilot(path string) (Pilot, error) {
	var p Pilot
	if err := decode(path, pilotFormat, &p); err != nil {
		return p, fmt.Errorf("bench: %s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, n := range p.Needs {
		if seen[n.ID] {
			return p, fmt.Errorf("bench: %s: two requests are called %s", path, n.ID)
		}
		seen[n.ID] = true
	}
	return p, nil
}

// Name is what its results are of.
func (p Pilot) Name() string { return "pilot-" + p.Split }

// SetCEP replaces the public CEP of the requests with another.
func (p *Pilot) SetCEP(cep string) {
	p.Needs = slices.Clone(p.Needs)
	for i, n := range p.Needs {
		if n.Ask != nil && n.Ask.CEP != "" {
			a := *n.Ask
			a.CEP = cep
			p.Needs[i].Ask = &a
		}
		if n.Basket != nil && n.Basket.CEP != "" {
			b := *n.Basket
			b.CEP = cep
			p.Needs[i].Basket = &b
		}
	}
}

// RunPilot asks every request of p in the stores of w.
func RunPilot(ctx context.Context, p Pilot, w World, logger *slog.Logger) (Result, error) {
	res := newResult(Case{ID: p.Name(), Version: p.Version, Split: p.Split}, w.Mode)
	svc, err := w.open(ctx, logger)
	if err != nil {
		return res, err
	}
	for _, n := range p.Needs {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if n.Basket != nil {
			took := stopwatch(w.Meaning)
			out, err := svc.PlanBasket(ctx, *n.Basket)
			a := Answer{Query: n.ID, Basket: &out, Millis: took()}
			if err != nil {
				a.Error = err.Error()
			}
			hideBasket(out)
			res.Answers = append(res.Answers, a)
			continue
		}
		in := *n.Ask
		in.Alternatives = 4 // five in all, for what is measured at five
		a := ask(ctx, svc, Query{n.ID, in}, w.Meaning)
		// The same pages again, which the stores are not asked for.
		if all, err := svc.SearchProducts(ctx, service.SearchInput{Query: in.Query, CEP: in.CEP, Limit: service.MaxResults}); err == nil {
			for _, o := range all.Offers {
				withoutCEP(&o)
				a.Also = append(a.Also, o)
			}
		}
		res.Answers = append(res.Answers, a)
	}
	res.finish()
	res.matched(w.Meaning)
	return res, complete(w.Meaning)
}

// How many offers of one request a person is asked about.
const (
	maxToCheck = 3
	maxJudged  = 8
)

// proposal is an offer and the thing on a list that it would be.
type proposal struct {
	need  string
	offer commerce.Offer
}

// plan is the one that a person would look at, or nil.
func planShown(o service.BasketOutput) *basket.Plan {
	if o.Best != nil || len(o.Markets) == 0 {
		return o.Best
	}
	return &o.Markets[0]
}

func (a Answer) proposals() (shownTo, left []proposal) {
	if a.Basket == nil {
		for _, c := range shown(a.Output) {
			shownTo = append(shownTo, proposal{offer: c.Offer})
		}
		for i, c := range a.Output.ToCheck {
			if i < maxToCheck {
				shownTo = append(shownTo, proposal{offer: c.Offer})
			}
		}
		for _, o := range a.Also {
			left = append(left, proposal{offer: o})
		}
		return shownTo, left
	}
	for _, p := range []*basket.Plan{planShown(*a.Basket), a.Basket.IfApproved} {
		if p == nil {
			continue
		}
		for _, o := range p.Orders {
			for _, l := range o.Lines {
				for _, x := range l.Picks {
					shownTo = append(shownTo, proposal{a.Basket.Needs[l.Need], a.Basket.Offers[x.ID]})
				}
			}
		}
	}
	of := map[string]int{}
	for _, c := range a.Basket.ToCheck {
		if of[c.Need]++; of[c.Need] <= maxToCheck {
			shownTo = append(shownTo, proposal{c.Need, c.Offer})
		}
	}
	return shownTo, nil
}

// itemID names an offer of a request. It tells nothing about who proposed it,
// and is the same whenever the sheet is made again.
func itemID(query, need, page string) string {
	h := sha256.Sum256([]byte(query + "\n" + need + "\n" + page))
	return "i" + hex.EncodeToString(h[:6])
}

// PilotSheet collects what the results propose, each offer once for each
// request, in an order that says nothing. Offers of old, the sheet that was
// made before, stay in it, so that what was answered about them stays true.
func PilotSheet(p Pilot, old reviewui.Sheet, results ...Result) reviewui.Sheet {
	s := reviewui.Sheet{ID: fmt.Sprintf("%s-v%d", p.Name(), p.Version)}
	for _, n := range p.Needs {
		items := map[string]reviewui.Item{}
		if s.ID == old.ID {
			for _, q := range old.Queries {
				if q.ID == n.ID {
					for _, it := range q.Items {
						items[it.ID] = it
					}
				}
			}
		}
		var left []reviewui.Item
		for _, r := range results {
			for _, a := range r.Answers {
				if a.Query != n.ID {
					continue
				}
				to, rest := a.proposals()
				for _, x := range to {
					it := reviewItem(n.ID, x)
					items[it.ID] = it
				}
				for _, x := range rest {
					left = append(left, reviewItem(n.ID, x))
				}
			}
		}
		byID := func(a, b reviewui.Item) int { return strings.Compare(a.ID, b.ID) }
		slices.SortFunc(left, byID)
		for _, it := range left {
			if len(items) < maxJudged {
				items[it.ID] = it
			}
		}
		q := reviewui.Query{ID: n.ID, Request: strings.TrimSpace(n.Request), Rules: n.Rules, Items: []reviewui.Item{}}
		for _, it := range items {
			q.Items = append(q.Items, it)
		}
		slices.SortFunc(q.Items, func(a, b reviewui.Item) int {
			return cmp.Or(strings.Compare(a.Need, b.Need), byID(a, b))
		})
		s.Queries = append(s.Queries, q)
	}
	return s
}

// plain keeps what stores write from turning the text around it.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// reviewItem is an offer as the person sees it, in Portuguese like the
// requests.
func reviewItem(query string, x proposal) reviewui.Item {
	o := x.offer
	it := reviewui.Item{ID: itemID(query, x.need, o.URL), Need: x.need, Title: "(a página não diz o nome)", URL: o.URL, Seller: plain(o.Merchant.Name)}
	if o.Title != nil && o.Title.Value != nil {
		it.Title = plain(*o.Title.Value)
	}
	add := func(label, value string) { it.Facts = append(it.Facts, reviewui.Fact{Label: label, Value: value}) }
	money := func(m commerce.Money) string {
		s := m.String()
		if n, ok := strings.CutPrefix(s, "BRL "); ok {
			return "R$ " + strings.Replace(n, ".", ",", 1)
		}
		return s
	}
	price := func(label string, f commerce.Field[commerce.Money]) {
		if f.Value != nil {
			add(label, money(*f.Value))
		}
	}
	price("Preço no Pix", o.PixPrice)
	price("Preço", o.ListPrice)
	if p := o.Installments.Value; p != nil {
		add("Parcelado", fmt.Sprintf("%d x %s = %s", p.Count, money(p.Installment), money(p.Total)))
	}
	stock := "a página não diz"
	if v := o.Stock.Value; v != nil {
		stock = cmp.Or(map[commerce.StockState]string{
			commerce.StockInStock: "disponível", commerce.StockLimited: "poucas unidades", commerce.StockOutOfStock: "esgotado", commerce.StockPreorder: "pré-venda",
		}[*v], stock)
	}
	add("Estoque", stock)
	for _, q := range o.Shipping {
		price("Frete", q.Cost)
	}
	if o.Condition != nil && o.Condition.Value != nil {
		add("Condição", cmp.Or(map[commerce.Condition]string{
			commerce.ConditionNew: "novo", commerce.ConditionUsed: "usado", commerce.ConditionRefurbished: "recondicionado",
		}[*o.Condition.Value], "a página não diz"))
	}
	if o.WarrantyMonths != nil && o.WarrantyMonths.Value != nil {
		add("Garantia", strconv.Itoa(*o.WarrantyMonths.Value)+" meses")
	}
	add("Página lida em", o.ObservedAt.Local().Format("02/01/2006 15:04"))
	return it
}

// PilotScore is what a person's answers make of one result.
type PilotScore struct {
	Result Result
	// Answered: requests for one product with something recommended. The
	// others are those where the gateway abstained.
	Answered Share
	// Judged: of the first offers, those that a person judged.
	Judged Share
	// BasketItems: offers in the plans that are the thing on the list.
	BasketItems Share
	// BasketFilled: things on the lists that the plans have an offer for.
	BasketFilled Share
	right        map[string]bool // by request, when it is known
}

// affordable: as far as its page says, it can be bought for a known price that
// is within the budget.
func affordable(o commerce.Offer, budget *int64, delivered bool) bool {
	sure := func(s commerce.Status) bool {
		return s == commerce.StatusVerified || s == commerce.StatusCorroborated
	}
	if v := o.Stock.Value; v == nil || !sure(o.Stock.Status) || *v != commerce.StockInStock && *v != commerce.StockLimited {
		return false
	}
	var cost *int64
	for _, f := range []commerce.Field[commerce.Money]{o.ListPrice, o.PixPrice} {
		if f.Value != nil && sure(f.Status) && (cost == nil || f.Value.AmountMinor < *cost) {
			cost = &f.Value.AmountMinor
		}
	}
	if cost == nil {
		return false
	}
	total := *cost
	if delivered {
		i := slices.IndexFunc(o.Shipping, func(q commerce.ShippingQuote) bool { return q.Cost.Value != nil && sure(q.Cost.Status) })
		if i < 0 {
			return false
		}
		total += o.Shipping[i].Cost.Value.AmountMinor
	}
	return budget == nil || total <= *budget
}

// Judge measures r by what a person said about the offers.
func (p Pilot) Judge(r Result, a reviewui.Answers) PilotScore {
	out := PilotScore{right: map[string]bool{}}
	r.Answers = slices.Clone(r.Answers)
	for i, x := range r.Answers {
		said := func(need, page string) (match, known bool) {
			v := a.Items[itemID(x.Query, need, page)].Matches
			return v == reviewui.Yes, v == reviewui.Yes || v == reviewui.No
		}
		if x.Basket != nil {
			filled := map[int]bool{}
			if plan := planShown(*x.Basket); plan != nil {
				for _, o := range plan.Orders {
					for _, l := range o.Lines {
						filled[l.Need] = true
						for _, k := range l.Picks {
							if match, known := said(x.Basket.Needs[l.Need], x.Basket.Offers[k.ID].URL); known {
								out.BasketItems.add(match)
							}
						}
					}
				}
			}
			for n := range x.Basket.Needs {
				out.BasketFilled.add(filled[n])
			}
			continue
		}
		out.Answered.add(x.Output.Pick != nil)
		to, left := x.proposals()
		offered, seen := map[string]bool{}, map[string]bool{}
		for _, c := range shown(x.Output) {
			offered[c.Offer.URL] = true
		}
		for _, c := range append(to, left...) {
			if match, known := said("", c.offer.URL); known && !seen[c.offer.URL] {
				seen[c.offer.URL] = true
				hidden := match && !offered[c.offer.URL] && !affordable(c.offer, minor(x.MaxPrice), x.Output.PriceBasis == service.BasisDelivered)
				x.Truth = append(x.Truth, Truth{URL: c.offer.URL, Match: match, Hidden: hidden, By: "human"})
			}
		}
		if x.Output.Pick != nil {
			_, known := said("", x.Output.Pick.Offer.URL)
			out.Judged.add(known)
		}
		// Nobody was asked what the delivery costs, only if it is the product.
		x.Output.PriceBasis = service.BasisItem
		if len(x.Truth) > 0 {
			if one := measure([]Answer{x}); one.Success.Of > 0 {
				out.right[x.Query] = one.Success.Right == 1
			}
		}
		r.Answers[i] = x
	}
	old := r.Metrics
	r.Metrics = measure(r.Answers)
	r.Metrics.PaidRequests, r.Metrics.HeapMiB, r.Metrics.CPUSeconds = old.PaidRequests, old.HeapMiB, old.CPUSeconds
	out.Result = r
	return out
}

// PilotReport compares results of the same requests and pages, by what a
// person said. It has no titles or addresses, and no request by itself.
func PilotReport(w io.Writer, p Pilot, scores []PilotScore, a reviewui.Answers, s reviewui.Sheet) error {
	var b strings.Builder
	f := func(format string, v ...any) { fmt.Fprintf(&b, format+"\n", v...) }
	done, of := a.Progress(s)
	f("# Pilot, %s set, version %d\n", p.Split, p.Version)
	f("%d requests. A person answered %d of %d questions, without knowing who proposed each offer.\n", len(p.Needs), done, of)
	f("In brackets, the 95%% confidence interval: what so few examples allow to say.\n")
	head := []string{"Measure"}
	for _, x := range scores {
		head = append(head, "Strategy "+x.Result.Strategy)
	}
	rows := [][]string{head}
	add := func(name string, v func(PilotScore) string) {
		row := []string{name}
		for _, x := range scores {
			row = append(row, v(x))
		}
		rows = append(rows, row)
	}
	mean := func(m Mean) string {
		if m.N == 0 {
			return "not measured"
		}
		return fmt.Sprintf("%.2f over %d", m.Value, m.N)
	}
	add("precision at 1", func(x PilotScore) string { return mean(x.Result.Metrics.PrecisionAt1) })
	add("precision at 5", func(x PilotScore) string { return mean(x.Result.Metrics.PrecisionAt5) })
	add("recall at 5, of the offers judged", func(x PilotScore) string { return mean(x.Result.Metrics.RecallAt5) })
	add("exact item recommended first", func(x PilotScore) string { return x.Result.Metrics.ExactMatch.text() })
	add("first offers that were judged", func(x PilotScore) string { return x.Judged.text() })
	add("wrong first offers", func(x PilotScore) string { return x.Result.Metrics.mistakes(x.Result.Metrics.FalsePositives) })
	add("missed recommendations", func(x PilotScore) string { return x.Result.Metrics.mistakes(x.Result.Metrics.FalseNegatives) })
	add("coverage: something recommended", func(x PilotScore) string { return x.Answered.text() })
	add("abstention: nothing recommended", func(x PilotScore) string {
		return Share{x.Answered.Of - x.Answered.Right, x.Answered.Of}.text()
	})
	add("rightly recommended nothing", func(x PilotScore) string { return x.Result.Metrics.Abstained.text() })
	add("list: offers that are the thing", func(x PilotScore) string { return x.BasketItems.text() })
	add("list: things with an offer", func(x PilotScore) string { return x.BasketFilled.text() })
	add("stores that answered in full", func(x PilotScore) string { return x.Result.Metrics.SourcesAnswered.text() })
	add("time per request, p50", func(x PilotScore) string { return fmt.Sprintf("%.1f ms", x.Result.Metrics.LatencyP50) })
	add("time per request, p95", func(x PilotScore) string { return fmt.Sprintf("%.1f ms", x.Result.Metrics.LatencyP95) })
	add("questions to a model", func(x PilotScore) string { return fmt.Sprint(x.Result.Metrics.PaidRequests) })
	add("tokens in and out", func(x PilotScore) string {
		if u := x.Result.Inference; u != nil {
			return fmt.Sprintf("%d and %d", u.Tokens.Input+u.Tokens.CacheWrite+u.Tokens.CacheRead, u.Tokens.Output)
		}
		return "0 and 0"
	})
	add("cost", func(x PilotScore) string { return usd(x.Result.Effort.CostMicroUSD) })
	add("cost per request", func(x PilotScore) string {
		return usd(x.Result.Effort.CostMicroUSD / int64(max(1, len(x.Result.Answers))))
	})
	add("cost per successful task", func(x PilotScore) string { return costPerSuccess(x.Result) })
	b.WriteString(table(rows))
	if len(scores) == 2 {
		first, second, both := 0, 0, 0
		for q, x := range scores[0].right {
			y, ok := scores[1].right[q]
			switch {
			case !ok:
			case x == y:
				both++
			case x:
				first++
			default:
				second++
			}
		}
		f("\nOf the requests for one product that were measured for both, %d went right only with %s, %d only with %s, and %d the same with both.",
			first, scores[0].Result.Strategy, second, scores[1].Result.Strategy, both)
	}
	_, err := io.WriteString(w, printable(b.String()))
	return err
}
