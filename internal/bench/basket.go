package bench

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Terms are what an invented market adds to the items.
type Terms struct {
	DeliveryFee      string   `json:"delivery_fee,omitempty"`
	FreeDeliveryFrom string   `json:"free_delivery_from,omitempty"`
	MinimumOrder     string   `json:"minimum_order,omitempty"`
	ServiceFee       string   `json:"service_fee,omitempty"`
	Coupons          []Coupon `json:"coupons,omitempty"`
}

// Coupon of an invented market.
type Coupon struct {
	Code         string `json:"code"`
	Off          string `json:"off,omitempty"`
	Percent      int    `json:"percent,omitempty"`
	MinimumOrder string `json:"minimum_order,omitempty"`
	ValidUntil   string `json:"valid_until,omitempty"` // the whole day
}

// Plan is the right way to buy a list.
type Plan struct {
	Total       string           `json:"total"`
	Buy         map[string]int64 `json:"buy"` // by page
	Missing     []string         `json:"missing,omitempty"`
	Substitutes bool             `json:"substitutes,omitempty"`
	// Left is what the recipe does not use of what is bought. It is judged only
	// when it is given.
	Left map[string]string `json:"left,omitempty"`
	// IfApproved is the one that has something to agree to first.
	IfApproved *Plan `json:"if_approved,omitempty"`
}

// BasketVerdict is what is right about one plan.
type BasketVerdict struct {
	Right bool `json:"right"`
	// Wanted: there was a plan to make. Planned: one was made.
	Wanted  bool `json:"wanted"`
	Planned bool `json:"planned"`
	// Items: the lines have what was asked for. Prices: at the price of the
	// page. Total: it is what the right plan costs.
	Items  Share `json:"items"`
	Prices Share `json:"prices"`
	Total  bool  `json:"total"`
}

func (m *Metrics) basket(v BasketVerdict) {
	m.Success.add(v.Right)
	switch {
	case v.Planned && !v.Right:
		m.FalsePositives++
	case v.Wanted && !v.Planned:
		m.FalseNegatives++
	}
	for _, s := range []struct {
		to   *Share
		from Share
	}{{&m.ExactMatch, v.Items}, {&m.Price, v.Prices}} {
		s.to.Right += s.from.Right
		s.to.Of += s.from.Of
	}
	if !v.Wanted {
		m.Abstained.add(v.Right) // for the right reasons
	} else if v.Planned {
		m.Total.add(v.Total)
	}
}

func reais(s string) *commerce.Money {
	m, err := commerce.Parse(s, commerce.BRL)
	if err != nil {
		return nil
	}
	return &m
}

func (t Terms) terms() basket.Terms {
	out := basket.Terms{DeliveryFee: reais(t.DeliveryFee), FreeDeliveryFrom: reais(t.FreeDeliveryFrom), MinimumOrder: reais(t.MinimumOrder), ServiceFee: reais(t.ServiceFee)}
	for _, c := range t.Coupons {
		x := basket.Coupon{Code: c.Code, Off: reais(c.Off), Percent: c.Percent, MinimumOrder: reais(c.MinimumOrder)}
		if day, err := time.Parse(time.DateOnly, c.ValidUntil); err == nil {
			x.ValidUntil = day.Add(24*time.Hour - time.Second)
		}
		out.Coupons = append(out.Coupons, x)
	}
	return out
}

// posted answers for the terms of the markets of a step.
type posted map[string]Terms

func (p posted) Terms(_ context.Context, market string, _ commerce.CEP) (basket.Terms, error) {
	t, ok := p[market]
	if !ok {
		return basket.Terms{}, fmt.Errorf("bench: %s states no terms", market)
	}
	return t.terms(), nil
}

// checkBasket finds what the schema cannot about the basket of s.
func (c Case) checkBasket(s Scenario) error {
	for _, st := range s.Steps {
		if c.Basket == nil {
			if st.Terms != nil || st.Plan != nil || st.NoPlan != nil || s.MaxMarkets != 0 || slices.ContainsFunc(st.Offers, func(o Offer) bool { return o.Fills != "" }) {
				return fmt.Errorf("it has terms or a plan, and the case has no basket")
			}
			continue
		}
		if st.Pick != "" || st.Alerts != nil {
			return fmt.Errorf("a basket has a plan, not a pick or alerts")
		}
		if (st.Plan == nil) == (st.NoPlan == nil) {
			return fmt.Errorf("a step of a basket has a plan, or says why there is none")
		}
		need := func(name string) bool {
			return slices.ContainsFunc(c.Basket.Needs, func(n service.BasketNeed) bool { return n.Name == name })
		}
		fills, sells := map[string]string{}, map[string]bool{}
		for _, o := range st.Offers {
			if o.Fills != "" && !need(o.Fills) {
				return fmt.Errorf("%s fills %q, which is not on the list", o.Page, o.Fills)
			}
			fills[o.Page] = o.Fills
			sells[o.Page] = !o.SoldOut && !o.Unconfirmed && !slices.Contains(st.Down, o.host())
		}
		for h := range st.NoPlan {
			if !slices.ContainsFunc(st.Offers, func(o Offer) bool { return o.host() == h && o.Fills != "" && sells[o.Page] }) {
				return fmt.Errorf("%s has nothing to compare", h)
			}
		}
		for h := range st.Terms {
			if !slices.ContainsFunc(st.Offers, func(o Offer) bool { return o.host() == h }) {
				return fmt.Errorf("there are terms of %s, which sells nothing", h)
			}
		}
		if st.Plan == nil {
			continue
		}
		for _, p := range []*Plan{st.Plan, st.Plan.IfApproved} {
			if p == nil {
				continue
			}
			if err := c.checkPlan(*p, fills, sells); err != nil {
				return err
			}
		}
		if p := st.Plan.IfApproved; p != nil && (!p.Substitutes || p.IfApproved != nil || len(p.Missing) >= len(st.Plan.Missing)) {
			return fmt.Errorf("a plan to approve has substitutes, and fills more than the one without them")
		}
	}
	return nil
}

// checkPlan finds what is wrong in an expected plan, given which need each page
// fills and whether it can be bought.
func (c Case) checkPlan(p Plan, fills map[string]string, sells map[string]bool) error {
	need := func(name string) *service.BasketNeed {
		i := slices.IndexFunc(c.Basket.Needs, func(n service.BasketNeed) bool { return n.Name == name })
		if i < 0 {
			return nil
		}
		return &c.Basket.Needs[i]
	}
	for i, m := range p.Missing {
		if need(m) == nil || slices.Contains(p.Missing[:i], m) {
			return fmt.Errorf("%q is missing, and is not on the list, or is there twice", m)
		}
	}
	got := slices.Clone(p.Missing)
	for page := range p.Buy {
		if fills[page] == "" {
			return fmt.Errorf("the plan has %s, which fills nothing", page)
		}
		if !sells[page] {
			return fmt.Errorf("the plan has %s, which cannot be bought on that day", page)
		}
		if !slices.Contains(got, fills[page]) {
			got = append(got, fills[page])
		}
	}
	if len(got) != len(c.Basket.Needs) {
		return fmt.Errorf("the plan says nothing about some needs")
	}
	for name := range p.Left {
		if n := need(name); n == nil || n.Recipe == nil || slices.Contains(p.Missing, name) {
			return fmt.Errorf("something is left of %q, which has no recipe or is not bought", name)
		}
	}
	return nil
}

// basket asks for the plan of each day of s.
func (r *Result) basket(ctx context.Context, svc *service.Service, in service.BasketInput, s Scenario, market *Market, clock *time.Time, m *inference.Meaning) {
	if s.MaxMarkets != 0 {
		in.MaxMarkets = s.MaxMarkets
	}
	for i, st := range s.Steps {
		*clock = ScenarioStart.Add(time.Duration(i) * Day)
		market.Set(st)
		svc.Terms = posted(st.Terms)
		took := stopwatch(m)
		out, err := svc.PlanBasket(ctx, in)
		a := Answer{Scenario: s.Name, Step: i + 1, Query: "list", Basket: &out, Millis: took()}
		if err != nil {
			a.Error = err.Error()
		}
		want, got := st.planText(), planned(out)
		if st.Plan != nil && st.Plan.Left != nil {
			got += leftText(left(out))
		}
		a.Verdict = judgeBasket(out, st, want == got)
		if a.Error != "" {
			got, a.Verdict.Right = "error: "+a.Error, false
		}
		r.Verdicts = append(r.Verdicts, Verdict{Scenario: s.Name, Step: i + 1, WantPick: want, GotPick: got, Pass: want == got})
		hideBasket(out)
		r.Answers = append(r.Answers, a)
	}
}

// hideBasket masks where the person lives in what a run keeps.
func hideBasket(out service.BasketOutput) {
	for id, o := range out.Offers {
		withoutCEP(&o)
		out.Offers[id] = o
	}
	for i := range out.ToCheck {
		withoutCEP(&out.ToCheck[i].Offer)
	}
}

func judgeBasket(out service.BasketOutput, st Step, right bool) *BasketVerdict {
	v := &BasketVerdict{Right: right, Wanted: st.Plan != nil, Planned: out.Best != nil}
	if out.Best == nil {
		return v
	}
	for _, o := range out.Best.Orders {
		for _, l := range o.Lines {
			for _, x := range l.Picks {
				i := slices.IndexFunc(st.Offers, func(o Offer) bool { return o.URL() == out.Offers[x.ID].URL })
				if i < 0 {
					continue
				}
				v.Items.add(st.Offers[i].Fills == out.Needs[l.Need])
				p := minor(st.Offers[i].Price)
				v.Prices.add(p != nil && *p == x.Price.AmountMinor)
			}
		}
	}
	v.Total = st.Plan != nil && reais(st.Plan.Total) != nil && out.Best.Total != nil && *out.Best.Total == *reais(st.Plan.Total)
	return v
}

const noPlan = "no plan"

// text and planned write a plan in the same words, to compare and to show.
func (st Step) planText() string {
	p := st.Plan
	if p == nil {
		return noPlanText(st.NoPlan)
	}
	text := planText(p.Buy, reais(p.Total), p.Missing, p.Substitutes)
	if a := p.IfApproved; a != nil {
		text += ifApproved + planText(a.Buy, reais(a.Total), a.Missing, a.Substitutes)
	}
	if p.Left != nil {
		text += leftText(p.Left)
	}
	return text
}

const ifApproved = "; if a person agrees: "

func leftText(left map[string]string) string {
	s := "; left over:"
	for _, need := range slices.Sorted(maps.Keys(left)) {
		s += " " + left[need] + " of " + need + ","
	}
	return strings.TrimSuffix(s, ",")
}

func left(out service.BasketOutput) map[string]string {
	m := map[string]string{}
	for _, a := range out.Amounts {
		if a.Left != nil {
			m[a.Need] = a.Left.String()
		}
	}
	return m
}

func noPlanText(why map[string][]string) string {
	s := noPlan
	for _, market := range slices.Sorted(maps.Keys(why)) {
		s += "; " + market + ": " + strings.Join(slices.Sorted(slices.Values(why[market])), ", ")
	}
	return s
}

func planned(out service.BasketOutput) string {
	if out.Best == nil {
		why := map[string][]string{}
		for _, p := range out.Markets {
			why[p.Orders[0].Market] = p.Problems
		}
		return noPlanText(why)
	}
	text := planOf(out, *out.Best)
	if out.IfApproved != nil {
		text += ifApproved + planOf(out, *out.IfApproved)
	}
	return text
}

func planOf(out service.BasketOutput, p basket.Plan) string {
	buy := map[string]int64{}
	var missing []string
	for _, o := range p.Orders {
		for _, l := range o.Lines {
			for _, x := range l.Picks {
				buy[strings.TrimPrefix(out.Offers[x.ID].URL, "https://")] += x.Count
			}
		}
	}
	for _, n := range p.Missing {
		missing = append(missing, out.Needs[n])
	}
	return planText(buy, p.Total, missing, p.Substitutes)
}

func planText(buy map[string]int64, total *commerce.Money, missing []string, substitutes bool) string {
	var ls []string
	for page, n := range buy {
		ls = append(ls, fmt.Sprintf("%d x %s", n, page))
	}
	slices.SortFunc(ls, func(a, b string) int {
		_, x, _ := strings.Cut(a, " x ")
		_, y, _ := strings.Cut(b, " x ")
		return strings.Compare(x, y)
	})
	s := strings.Join(ls, ", ") + ": " + total.String()
	if len(missing) > 0 {
		missing = slices.Sorted(slices.Values(missing))
		s += ", without " + strings.Join(missing, ", ")
	}
	if substitutes {
		s += ", with substitutes"
	}
	return s
}
