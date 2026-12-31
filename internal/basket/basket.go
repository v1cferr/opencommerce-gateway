package basket

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Limits keep the exact search small.
const (
	MaxNeeds   = 14
	MaxMarkets = 3
	maxTries   = 5_000_000
	maxWant    = 100_000 // of one need, such as 100 kg
)

// Option is a pack that a market sells and that fills a need.
type Option struct {
	Need   int    `json:"need"` // index in the list
	Market string `json:"market"`
	ID     string `json:"id"` // of the offer
	// Want is how much of it is needed. A substitute may need another amount.
	Want  Amount         `json:"want"`
	Size  Amount         `json:"size"`
	Price commerce.Money `json:"price"`
	// Substitute says why something else is offered; empty for what was asked.
	Substitute string `json:"substitute,omitempty"`
}

// Terms are what a market adds to the price of the items. Nil is not known,
// which is not zero; a minimum or a limit that is nil does not exist.
type Terms struct {
	DeliveryFee      *commerce.Money `json:"delivery_fee,omitempty"`
	FreeDeliveryFrom *commerce.Money `json:"free_delivery_from,omitempty"`
	MinimumOrder     *commerce.Money `json:"minimum_order,omitempty"`
	ServiceFee       *commerce.Money `json:"service_fee,omitempty"`
	Coupons          []Coupon        `json:"coupons,omitempty"`
}

// Coupon takes an amount or a percentage off the items. One can be used in an
// order.
type Coupon struct {
	Code         string          `json:"code"`
	Off          *commerce.Money `json:"off,omitempty"`
	Percent      int             `json:"percent,omitempty"`
	MinimumOrder *commerce.Money `json:"minimum_order,omitempty"`
	ValidUntil   time.Time       `json:"valid_until,omitzero"`
}

// Request is a list to buy. Minimum orders and coupons look at the price of
// the items, before discounts and delivery.
type Request struct {
	Needs      int
	Options    []Option
	Terms      map[string]Terms
	MaxMarkets int // to split the list over; 0 is 1
	Now        time.Time
}

// Pick is a number of packs of one option.
type Pick struct {
	Option
	Count int64 `json:"count"`
}

// Line fills one need.
type Line struct {
	Need       int            `json:"need"`
	Picks      []Pick         `json:"picks"`
	Cost       commerce.Money `json:"cost"`
	LeftOver   Amount         `json:"left_over"`
	Substitute string         `json:"substitute,omitempty"`
}

// Order is what to get from one market.
type Order struct {
	Market   string          `json:"market"`
	Lines    []Line          `json:"lines"`
	Items    commerce.Money  `json:"items"`
	Delivery *commerce.Money `json:"delivery,omitempty"`
	Service  *commerce.Money `json:"service,omitempty"`
	Coupon   string          `json:"coupon,omitempty"`
	Discount commerce.Money  `json:"discount"`
}

// Plan is one way to buy the list.
type Plan struct {
	Orders []Order `json:"orders"`
	// Total is all that is paid. Nil when something is not known, or when the
	// order would not be accepted: see Problems.
	Total    *commerce.Money `json:"total,omitempty"`
	Problems []string        `json:"problems,omitempty"`
	Missing  []int           `json:"missing,omitempty"` // needs that it does not fill
	// Substitutes: it has something that was not asked for.
	Substitutes bool `json:"substitutes,omitempty"`
}

// Problems of a plan.
const (
	ProblemDelivery = "the delivery fee is not known"
	ProblemMinimum  = "the items cost less than the minimum order"
)

// Result is the best plan, and what each market alone would cost. Best is nil
// when no plan has a known total.
type Result struct {
	Best    *Plan  `json:"best,omitempty"`
	Markets []Plan `json:"markets"`
}

// Optimize finds the plan that fills the most needs, then with the fewest
// substitutes, then for the least money. In a tie, fewer markets and less left
// over win. It tries every way to give each need to one market, so the answer
// is exact.
func Optimize(r Request) (Result, error) {
	r.MaxMarkets = cmp.Or(r.MaxMarkets, 1)
	if r.Needs < 1 || r.Needs > MaxNeeds || r.MaxMarkets < 1 || r.MaxMarkets > MaxMarkets {
		return Result{}, fmt.Errorf("basket: 1 to %d needs, and 1 to %d markets", MaxNeeds, MaxMarkets)
	}
	lines, err := r.lines()
	if err != nil {
		return Result{}, err
	}
	names := slices.Sorted(maps.Keys(lines))
	res := Result{Markets: []Plan{}}
	var top *ranked
	try := func(markets []string, given []int) *ranked {
		p, err2 := r.plan(markets, given, lines)
		if err2 != nil {
			err = err2
			return nil
		}
		if p.Total != nil && (top == nil || p.compare(*top) < 0) {
			top = &p
		}
		return &p
	}
	var alone []ranked
	for _, m := range names {
		given := make([]int, r.Needs)
		for n := range given {
			if _, ok := lines[m][n]; !ok {
				given[n] = -1
			}
		}
		if p := try([]string{m}, given); p != nil {
			alone = append(alone, *p)
		}
	}
	if err != nil {
		return Result{}, err
	}
	slices.SortStableFunc(alone, ranked.compare)
	for _, p := range alone {
		res.Markets = append(res.Markets, p.Plan)
	}
	known := slices.DeleteFunc(names, func(m string) bool { return r.Terms[m].DeliveryFee == nil })
	tries := 0
	for k := 2; k <= min(r.MaxMarkets, len(known)); k++ {
		for _, ms := range subsets(known, k) {
			choices := make([][]int, r.Needs)
			ways := 1
			for n := range choices {
				for i, m := range ms {
					if _, ok := lines[m][n]; ok {
						choices[n] = append(choices[n], i)
					}
				}
				if choices[n] == nil {
					choices[n] = []int{-1}
				}
				ways *= len(choices[n])
			}
			if tries += ways; tries > maxTries {
				return Result{}, errors.New("basket: too many markets for a list this long")
			}
			given, at := make([]int, r.Needs), make([]int, r.Needs)
			for {
				for n := range given {
					given[n] = choices[n][at[n]]
				}
				try(ms, given)
				n := 0
				for ; n < r.Needs; n++ {
					if at[n]++; at[n] < len(choices[n]) {
						break
					}
					at[n] = 0
				}
				if n == r.Needs {
					break
				}
			}
		}
	}
	if err != nil {
		return Result{}, err
	}
	if top != nil {
		res.Best = &top.Plan
	}
	return res, nil
}

// lines is the cheapest way to fill each need in each market.
func (r Request) lines() (map[string]map[int]Line, error) {
	type key struct {
		market     string
		need       int
		substitute string
	}
	groups := map[key][]Option{}
	for _, o := range r.Options {
		if o.Need < 0 || o.Need >= r.Needs || o.Market == "" || o.Size.N < 1 || o.Want.N < 1 || o.Want.N > maxWant || o.Size.Unit != o.Want.Unit || o.Price.AmountMinor < 1 {
			return nil, fmt.Errorf("basket: the option %q of %q does not fill a need", o.ID, o.Market)
		}
		k := key{o.Market, o.Need, o.Substitute}
		groups[k] = append(groups[k], o)
	}
	out := map[string]map[int]Line{}
	for _, k := range slices.SortedFunc(maps.Keys(groups), func(a, b key) int {
		// What was asked for comes before any substitute.
		return cmp.Or(cmp.Compare(a.market, b.market), cmp.Compare(a.need, b.need), cmp.Compare(min(len(a.substitute), 1), min(len(b.substitute), 1)), cmp.Compare(a.substitute, b.substitute))
	}) {
		if out[k.market] == nil {
			out[k.market] = map[int]Line{}
		}
		l, err := cover(groups[k])
		if err != nil {
			return nil, err
		}
		old, ok := out[k.market][k.need]
		if ok && (old.Substitute == "" || old.Cost.AmountMinor <= l.Cost.AmountMinor) {
			continue
		}
		out[k.market][k.need] = l
	}
	return out, nil
}

// cover is the cheapest number of packs that has at least what is needed, and
// among those the one with the least left over.
func cover(os []Option) (Line, error) {
	slices.SortStableFunc(os, func(a, b Option) int { return cmp.Compare(a.ID, b.ID) })
	want := os[0].Want.N
	type state struct {
		cost, size int64
		option     int
	}
	best := make([]state, want+1) // for each amount still needed
	for n := int64(1); n <= want; n++ {
		best[n].option = -1
		for i, o := range os {
			rest := best[max(n-o.Size.N, 0)]
			s := state{rest.cost + o.Price.AmountMinor, rest.size + o.Size.N, i}
			if s.cost < rest.cost {
				return Line{}, errors.New("basket: the cost is too large")
			}
			if b := best[n]; b.option < 0 || s.cost < b.cost || s.cost == b.cost && s.size < b.size {
				best[n] = s
			}
		}
	}
	counts := make([]int64, len(os))
	for n := want; n > 0; n = max(n-os[best[n].option].Size.N, 0) {
		counts[best[n].option]++
	}
	l := Line{
		Need: os[0].Need, Cost: commerce.Money{AmountMinor: best[want].cost, Currency: os[0].Price.Currency},
		LeftOver: Amount{best[want].size - want, os[0].Want.Unit}, Substitute: os[0].Substitute,
	}
	for i, c := range counts {
		if c > 0 {
			l.Picks = append(l.Picks, Pick{os[i], c})
		}
	}
	return l, nil
}

// ranked is a plan with what decides between two.
type ranked struct {
	Plan
	missing, substitutes, markets int
	leftOver                      float64
}

func (a ranked) compare(b ranked) int {
	bad := func(p ranked) int { return min(len(p.Problems), 1) }
	c := cmp.Or(cmp.Compare(bad(a), bad(b)), cmp.Compare(a.missing, b.missing), cmp.Compare(a.substitutes, b.substitutes))
	if c == 0 && a.Total != nil && b.Total != nil {
		c = cmp.Compare(a.Total.AmountMinor, b.Total.AmountMinor)
	}
	return cmp.Or(c, cmp.Compare(a.markets, b.markets), cmp.Compare(a.leftOver, b.leftOver))
}

// plan is the list with need n bought in markets[given[n]], or nowhere when
// that is -1.
func (r Request) plan(markets []string, given []int, lines map[string]map[int]Line) (ranked, error) {
	var p ranked
	total := commerce.Money{Currency: commerce.BRL}
	add := func(m commerce.Money) (err error) {
		total, err = total.Add(m)
		return err
	}
	for n, g := range given {
		if g < 0 {
			p.Missing = append(p.Missing, n)
		}
	}
	p.missing = len(p.Missing)
	for i, m := range markets {
		o := Order{Market: m, Items: commerce.Money{Currency: commerce.BRL}, Discount: commerce.Money{Currency: commerce.BRL}}
		for n, g := range given {
			if g != i {
				continue
			}
			l := lines[m][n]
			o.Lines = append(o.Lines, l)
			var err error
			if o.Items, err = o.Items.Add(l.Cost); err != nil {
				return p, fmt.Errorf("basket: %w", err)
			}
			if l.Substitute != "" {
				p.substitutes++
			}
			p.leftOver += float64(l.LeftOver.N) / float64(l.LeftOver.N+l.Picks[0].Want.N)
		}
		if len(o.Lines) == 0 {
			continue
		}
		p.Problems = append(p.Problems, r.Terms[m].apply(&o, r.Now)...)
		for _, x := range []*commerce.Money{&o.Items, o.Delivery, o.Service} {
			if x != nil {
				if err := add(*x); err != nil {
					return p, fmt.Errorf("basket: %w", err)
				}
			}
		}
		total.AmountMinor -= o.Discount.AmountMinor
		p.Orders = append(p.Orders, o)
	}
	p.markets, p.Substitutes = len(p.Orders), p.substitutes > 0
	if len(p.Problems) == 0 && len(p.Orders) > 0 {
		p.Total = &total
	}
	return p, nil
}

// apply adds to o what t says, and returns what is wrong with it.
func (t Terms) apply(o *Order, now time.Time) (problems []string) {
	reached := func(least *commerce.Money) bool { return least == nil || o.Items.AmountMinor >= least.AmountMinor }
	if !reached(t.MinimumOrder) {
		problems = append(problems, ProblemMinimum)
	}
	switch {
	case t.DeliveryFee == nil:
		problems = append(problems, ProblemDelivery)
	case t.FreeDeliveryFrom != nil && reached(t.FreeDeliveryFrom):
		o.Delivery = &commerce.Money{Currency: t.DeliveryFee.Currency}
	default:
		o.Delivery = t.DeliveryFee
	}
	o.Service = t.ServiceFee
	for _, c := range t.Coupons {
		if !reached(c.MinimumOrder) || !c.ValidUntil.IsZero() && now.After(c.ValidUntil) {
			continue
		}
		off := o.Items.AmountMinor / 100 * int64(c.Percent)
		off += o.Items.AmountMinor % 100 * int64(c.Percent) / 100
		if c.Off != nil {
			off = c.Off.AmountMinor
		}
		if off = min(off, o.Items.AmountMinor); off > o.Discount.AmountMinor {
			o.Coupon, o.Discount.AmountMinor = c.Code, off
		}
	}
	return problems
}

// subsets are the ways to take k of names.
func subsets(names []string, k int) [][]string {
	if k == 0 {
		return [][]string{nil}
	}
	var out [][]string
	for i := range names {
		for _, rest := range subsets(names[i+1:], k-1) {
			out = append(out, append([]string{names[i]}, rest...))
		}
	}
	return out
}
