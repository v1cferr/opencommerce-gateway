package basket

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Limits keep the exact search small.
const (
	MaxNeeds   = 14
	MaxMarkets = 3
	MaxWant    = 100_000       // of one need, such as 100 kg
	maxPrice   = 1_000_000_000 // in cents
	maxWays    = 10_000_000    // of packs that are tried for one market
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
	// PriceKind is what the price depends on, such as "pix".
	PriceKind string `json:"price_kind,omitempty"`
	// Substitute says why something else is offered; empty for what was asked.
	Substitute string `json:"substitute,omitempty"`
}

// Valid says whether the option can be in a plan.
func (o Option) Valid() bool {
	return o.Market != "" && o.Size.N > 0 && o.Want.N > 0 && o.Want.N <= MaxWant && o.Size.Unit == o.Want.Unit &&
		o.Price.Currency == commerce.BRL && o.Price.AmountMinor > 0 && o.Price.AmountMinor <= maxPrice
}

// Terms are what a market adds to the price of the items. Nil is not known,
// which is not zero: a market without fees says so. A minimum or a limit that
// is nil does not exist.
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
	ProblemService  = "the service fee is not known"
	ProblemMinimum  = "the items cost less than the minimum order"
)

// Result is the best plan, and what each market alone would cost. Best is nil
// when no plan has a known total.
type Result struct {
	Best    *Plan  `json:"best,omitempty"`
	Markets []Plan `json:"markets"`
	// Limited: there were too many ways to combine packs, so there may be a
	// better one that reaches free delivery, a minimum order or a coupon.
	Limited bool `json:"limited,omitempty"`
}

// Optimize finds the plan that fills the most needs, then with the fewest
// substitutes, then for the least money. In a tie, fewer markets win. Each need
// is filled in one market, with packs of which none can be left out: nothing is
// bought only to spend more. Among all such plans the answer is exact, unless
// it says that it is Limited.
func Optimize(ctx context.Context, r Request) (Result, error) {
	r.MaxMarkets = cmp.Or(r.MaxMarkets, 1)
	if r.Needs < 1 || r.Needs > MaxNeeds || r.MaxMarkets < 1 || r.MaxMarkets > MaxMarkets {
		return Result{}, fmt.Errorf("basket: 1 to %d needs, and 1 to %d markets", MaxNeeds, MaxMarkets)
	}
	if err := r.check(); err != nil {
		return Result{}, err
	}
	res := Result{Markets: []Plan{}}
	offered := map[string][]Option{}
	for _, o := range r.Options {
		offered[o.Market] = append(offered[o.Market], o)
	}
	var alone []ranked
	var known []*market
	for _, name := range slices.Sorted(maps.Keys(offered)) {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		m := newMarket(name, r.Terms[name], offered[name], r)
		alone = append(alone, r.plan([]part{{m, m.has}}))
		if t := m.terms; t.DeliveryFee != nil && t.ServiceFee != nil {
			m.price()
			known = append(known, m)
		}
		res.Limited = res.Limited || m.limited
	}
	slices.SortStableFunc(alone, ranked.compare)
	for _, p := range alone {
		res.Markets = append(res.Markets, p.Plan)
	}
	if parts := divide(known, r); parts != nil {
		p := r.plan(parts)
		res.Best = &p.Plan
	}
	return res, nil
}

func (r Request) check() error {
	for _, o := range r.Options {
		if o.Need < 0 || o.Need >= r.Needs || !o.Valid() {
			return fmt.Errorf("basket: the option %q of %q does not fill a need", o.ID, o.Market)
		}
	}
	for name, t := range r.Terms {
		ms := []*commerce.Money{t.DeliveryFee, t.FreeDeliveryFrom, t.MinimumOrder, t.ServiceFee}
		ok := true
		for _, c := range t.Coupons {
			ms = append(ms, c.Off, c.MinimumOrder)
			ok = ok && c.Percent >= 0 && c.Percent <= 100
		}
		for _, m := range ms {
			ok = ok && (m == nil || m.Currency == commerce.BRL && m.AmountMinor >= 0 && m.AmountMinor <= maxPrice)
		}
		if !ok {
			return fmt.Errorf("basket: the terms of %q make no sense", name)
		}
	}
	return nil
}

// needs is a set of them, one bit each.
type needs uint32

// value is what some needs cost in one or more markets.
type value struct {
	ok          bool
	substitutes int
	paid, left  int64
}

func (a value) compare(b value) int {
	return cmp.Or(cmp.Compare(a.substitutes, b.substitutes), cmp.Compare(a.paid, b.paid), cmp.Compare(a.left, b.left))
}

// part is what is bought in one market.
type part struct {
	*market
	needs
}

// divide finds the best way to divide the needs over the markets: the best for
// each set of needs in the markets so far is the best of each part of the set
// in the last one, with the rest in those before it.
func divide(ms []*market, r Request) []part {
	type split struct {
		part
		rest *split
	}
	type cell struct {
		value
		*split
	}
	all := needs(1)<<r.Needs - 1
	best := make([][]cell, min(r.MaxMarkets, len(ms))+1) // by number of markets
	for k := range best {
		best[k] = make([]cell, all+1)
	}
	for _, m := range ms {
		for k := len(best) - 1; k > 0; k-- {
			for set := needs(1); set <= all; set++ {
				old, of := best[k][set].value, needs(0)
				if k == 1 {
					if v := m.values[set]; v.ok && (!old.ok || v.compare(old) < 0) {
						old, of = v, set
					}
				} else {
					for s := (set - 1) & set; s > 0; s = (s - 1) & set {
						v, rest := m.values[s], &best[k-1][set&^s].value
						if !v.ok || !rest.ok {
							continue
						}
						v.substitutes += rest.substitutes
						v.paid += rest.paid
						v.left += rest.left
						if !old.ok || v.compare(old) < 0 {
							old, of = v, s
						}
					}
				}
				if of != 0 {
					best[k][set] = cell{old, &split{part{m, of}, best[k-1][set&^of].split}}
				}
			}
		}
	}
	var top cell
	filled := 0
	for _, cells := range best[1:] {
		for set, c := range cells {
			n := bits.OnesCount32(uint32(set)) //nolint:gosec // at most MaxNeeds bits
			if c.ok && (n > filled || n == filled && cmp.Or(cmp.Compare(c.substitutes, top.substitutes), cmp.Compare(c.paid, top.paid)) < 0) {
				top, filled = c, n
			}
		}
	}
	var parts []part
	for s := top.split; s != nil; s = s.rest {
		parts = append(parts, s.part)
	}
	slices.Reverse(parts)
	return parts
}

// market is what one market sells for the list.
type market struct {
	name    string
	terms   Terms
	now     time.Time
	has     needs
	choices [][]choice // for each need, cheapest first
	values  []value    // for each set of needs
	ways    int
	limited bool
}

// choice is one way to fill a need.
type choice struct {
	cost, left int64 // left over, in millionths of what was bought
	line       Line
}

func newMarket(name string, t Terms, os []Option, r Request) *market {
	m := &market{name: name, terms: t, now: r.Now, choices: make([][]choice, r.Needs)}
	var limit int64
	for _, x := range m.marks() {
		limit = max(limit, x)
	}
	type key struct {
		need       int
		substitute string
		want       Amount
	}
	groups := map[key][]Option{}
	asked := map[int]bool{}
	for _, o := range os {
		k := key{o.Need, o.Substitute, o.Want}
		groups[k] = append(groups[k], o)
		asked[o.Need] = asked[o.Need] || o.Substitute == ""
	}
	for k, g := range groups {
		if asked[k.need] && k.substitute != "" {
			continue // what was asked for comes before any substitute
		}
		cs, ok := covers(g, limit)
		if !ok {
			m.limited = true
			cs, _ = covers(g, 0)
		}
		m.choices[k.need] = append(m.choices[k.need], cs...)
		m.has |= 1 << k.need
	}
	for n, cs := range m.choices {
		slices.SortFunc(cs, func(a, b choice) int {
			return cmp.Or(cmp.Compare(a.cost, b.cost), cmp.Compare(a.left, b.left), cmp.Compare(a.line.Substitute, b.line.Substitute), cmp.Compare(a.line.Picks[0].ID, b.line.Picks[0].ID))
		})
		m.choices[n] = slices.CompactFunc(cs, func(a, b choice) bool { return a.cost == b.cost })
	}
	return m
}

// marks are the prices of the items from which the market asks for less.
func (m *market) marks() []int64 {
	var out []int64
	add := func(x *commerce.Money) {
		if x != nil {
			out = append(out, x.AmountMinor)
		}
	}
	if m.terms.DeliveryFee != nil {
		add(m.terms.FreeDeliveryFrom)
	}
	add(m.terms.MinimumOrder)
	for _, c := range m.terms.Coupons {
		if !c.expired(m.now) {
			add(c.MinimumOrder)
		}
	}
	return out
}

// paid is what an order with items of this price costs.
func (m *market) paid(items int64) (int64, bool) {
	o := Order{Items: commerce.Money{AmountMinor: items, Currency: commerce.BRL}}
	if len(m.terms.apply(&o, m.now)) > 0 {
		return 0, false
	}
	return items - o.Discount.AmountMinor + o.Delivery.AmountMinor + o.Service.AmountMinor, true
}

// price finds the value of each set of needs.
func (m *market) price() {
	m.values = make([]value, 1<<len(m.choices))
	for i := range m.values {
		if s := needs(i); s != 0 && s&^m.has == 0 { //nolint:gosec // at most MaxNeeds bits
			m.values[i], _ = m.best(s)
		}
	}
}

// best is the cheapest order for some needs, and which choice it takes for
// each. What is paid grows with the price of the items, but for the marks, so
// only the cheapest items, and the cheapest that reach each mark, can win.
func (m *market) best(set needs) (value, []int) {
	var v value
	var items int64
	picked := make([]int, len(m.choices))
	for n, cs := range m.choices {
		if set&(1<<n) != 0 {
			items += cs[0].cost
			v.left += cs[0].left
			v.substitutes += min(len(cs[0].line.Substitute), 1)
		}
	}
	v.paid, v.ok = m.paid(items)
	var marks []int64
	for _, x := range m.marks() {
		// Items that reach x cost x or more.
		if p, ok := m.paid(x); x > items && ok && (!v.ok || p < v.paid) {
			marks = append(marks, x-items)
		}
	}
	if len(marks) == 0 {
		return v, picked
	}
	// more is each amount that other choices add to the cheapest.
	type more struct {
		cost, left     int64
		choice, before int
	}
	limit := slices.Max(marks)
	layers := [][]more{{{}}}
	var of []int
	for n, cs := range m.choices {
		if set&(1<<n) == 0 || len(cs) == 1 {
			continue
		}
		last := layers[len(layers)-1]
		if m.ways += len(last) * len(cs); m.ways > maxWays {
			m.limited = true
			return v, picked
		}
		var next []more
		over := more{cost: -1} // the cheapest from the limit on
		for i, c := range cs {
			for j, b := range last {
				x := more{b.cost + c.cost - cs[0].cost, b.left + c.left - cs[0].left, i, j}
				switch {
				case x.cost < limit:
					next = append(next, x)
				case over.cost < 0 || x.cost < over.cost || x.cost == over.cost && x.left < over.left:
					over = x
				}
			}
		}
		if over.cost >= 0 {
			next = append(next, over)
		}
		slices.SortStableFunc(next, func(a, b more) int { return cmp.Or(cmp.Compare(a.cost, b.cost), cmp.Compare(a.left, b.left)) })
		layers = append(layers, slices.CompactFunc(next, func(a, b more) bool { return a.cost == b.cost }))
		of = append(of, n)
	}
	last, at, base := layers[len(layers)-1], -1, v.left
	for _, x := range marks {
		i, _ := slices.BinarySearchFunc(last, x, func(a more, x int64) int { return cmp.Compare(a.cost, x) })
		if i == len(last) {
			continue
		}
		p, ok := m.paid(items + last[i].cost)
		if w := (value{ok, v.substitutes, p, base + last[i].left}); ok && (!v.ok || w.compare(v) < 0) {
			v, at = w, i
		}
	}
	for k := len(of) - 1; k >= 0 && at >= 0; k-- {
		x := layers[k+1][at]
		picked[of[k]], at = x.choice, x.before
	}
	return v, picked
}

// covers are the ways to have at least what is needed, with packs of which
// none can be left out: the cheapest for each cost below the limit, and the
// cheapest of all others. It is false when there are too many.
func covers(os []Option, limit int64) ([]choice, bool) {
	// Larger packs come first, so a way is complete with its smallest pack.
	os = slices.SortedFunc(slices.Values(os), func(a, b Option) int {
		return cmp.Or(cmp.Compare(b.Size.N, a.Size.N), cmp.Compare(a.Price.AmountMinor, b.Price.AmountMinor), cmp.Compare(a.ID, b.ID))
	})
	unit := int64(0) // sizes are counted in their greatest common divisor
	for _, o := range os {
		for a := o.Size.N; a != 0; {
			unit, a = a, unit%a
		}
	}
	type packs struct {
		cost, size int64
		option     int
		before     *packs
	}
	want, tried := (os[0].Want.N+unit-1)/unit, 0
	add := func(to []*packs, p packs) []*packs {
		i, same := slices.BinarySearchFunc(to, min(p.cost, limit), func(a *packs, cost int64) int { return cmp.Compare(min(a.cost, limit), cost) })
		switch {
		case !same:
			tried++
			return slices.Insert(to, i, &p)
		case p.cost < to[i].cost || p.cost == to[i].cost && p.size < to[i].size:
			to[i] = &p
		}
		return to
	}
	partial := make([][]*packs, want) // by size
	partial[0] = []*packs{{option: -1}}
	var done []*packs
	for i, o := range os {
		for size := range want {
			for _, b := range partial[size] {
				p := packs{b.cost + o.Price.AmountMinor, size + o.Size.N/unit, i, b}
				if p.size < want {
					partial[p.size] = add(partial[p.size], p)
				} else {
					done = add(done, p)
				}
			}
			if limit > 0 && tried > maxWays/40 {
				return nil, false
			}
		}
	}
	var out []choice
	for _, p := range done {
		counts := make([]int64, len(os))
		for x := p; x.before != nil; x = x.before {
			counts[x.option]++
		}
		need := os[0].Want
		l := Line{Need: os[0].Need, Cost: commerce.Money{AmountMinor: p.cost, Currency: commerce.BRL}, LeftOver: Amount{p.size*unit - need.N, need.Unit}, Substitute: os[0].Substitute}
		for i, c := range counts {
			if c > 0 {
				l.Picks = append(l.Picks, Pick{os[i], c})
			}
		}
		out = append(out, choice{p.cost, l.LeftOver.N * 1_000_000 / (l.LeftOver.N + need.N), l})
	}
	return out, true
}

// ranked is a plan with what decides between two.
type ranked struct {
	Plan
	value
}

func (a ranked) compare(b ranked) int {
	bad := func(p ranked) int { return min(len(p.Problems), 1) }
	c := cmp.Or(cmp.Compare(bad(a), bad(b)), cmp.Compare(len(a.Missing), len(b.Missing)))
	if c == 0 && bad(a) > 0 {
		return cmp.Compare(a.substitutes, b.substitutes) // there is no total to compare
	}
	return cmp.Or(c, a.value.compare(b.value))
}

// plan writes down what is bought in each market.
func (r Request) plan(parts []part) ranked {
	var p ranked
	total := commerce.Money{Currency: commerce.BRL}
	var filled needs
	for _, x := range parts {
		o := Order{Market: x.name, Items: commerce.Money{Currency: commerce.BRL}, Discount: commerce.Money{Currency: commerce.BRL}}
		v, picked := x.best(x.needs)
		p.left += v.left
		p.substitutes += v.substitutes
		filled |= x.needs
		for n, i := range picked {
			if x.needs&(1<<n) != 0 {
				l := x.choices[n][i].line
				o.Lines = append(o.Lines, l)
				o.Items.AmountMinor += l.Cost.AmountMinor
			}
		}
		p.Problems = append(p.Problems, x.terms.apply(&o, r.Now)...)
		for _, m := range []*commerce.Money{&o.Items, o.Delivery, o.Service} {
			if m != nil {
				total.AmountMinor += m.AmountMinor
			}
		}
		total.AmountMinor -= o.Discount.AmountMinor
		p.Orders = append(p.Orders, o)
	}
	for n := range r.Needs {
		if filled&(1<<n) == 0 {
			p.Missing = append(p.Missing, n)
		}
	}
	p.Substitutes, p.paid = p.substitutes > 0, total.AmountMinor
	if len(p.Problems) == 0 {
		p.Total = &total
	}
	return p
}

func (c Coupon) expired(now time.Time) bool { return !c.ValidUntil.IsZero() && now.After(c.ValidUntil) }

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
	if o.Service = t.ServiceFee; o.Service == nil {
		problems = append(problems, ProblemService)
	}
	for _, c := range t.Coupons {
		if !reached(c.MinimumOrder) || c.expired(now) {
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
