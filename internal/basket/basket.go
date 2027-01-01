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
	maxCovers  = 250_000       // ways to fill one need
	maxWork    = 1 << 30       // for one market, in words of 64 prices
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

// known says whether the total of an order can be known.
func (t Terms) known() bool { return t.DeliveryFee != nil && t.ServiceFee != nil }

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
	var all, known []*market
	for _, name := range slices.Sorted(maps.Keys(offered)) {
		m := newMarket(ctx, name, r.Terms[name], offered[name], r)
		all = append(all, m)
		if m.terms.known() {
			known = append(known, m)
		}
	}
	var alone []ranked
	for _, m := range all {
		// The whole list is priced in every market, and parts of it only when
		// it can be split.
		m.price(m.has, maxWork/4)
		alone = append(alone, r.plan([]part{{m, m.has}}))
	}
	if r.MaxMarkets > 1 && len(known) > 1 {
		for _, m := range known {
			for set := needs(1); int(set) < len(m.values); set++ {
				if set&^m.has == 0 && set != m.has {
					m.price(set, maxWork/len(m.values))
				}
			}
		}
	}
	for _, m := range all {
		res.Limited = res.Limited || m.limited
	}
	slices.SortStableFunc(alone, ranked.compare)
	for _, p := range alone {
		res.Markets = append(res.Markets, p.Plan)
	}
	if parts := divide(ctx, known, r); parts != nil {
		p := r.plan(parts)
		res.Best = &p.Plan
	}
	if err := ctx.Err(); err != nil { // the work was left unfinished
		return Result{}, err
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
func divide(ctx context.Context, ms []*market, r Request) []part {
	type split struct {
		part
		rest *split
	}
	type cell struct {
		value
		*split
	}
	all := needs(1)<<r.Needs - 1
	best := make([][]cell, MaxMarkets+1)[:min(r.MaxMarkets, len(ms))+1] // by number of markets
	for k := range best {
		best[k] = make([]cell, all+1)
	}
	for _, m := range ms {
		for k := len(best) - 1; k > 0 && ctx.Err() == nil; k-- {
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
	ctx     context.Context //nolint:containedctx // lives as long as one call
	name    string
	terms   Terms
	now     time.Time
	has     needs
	choices [][]choice      // for each need, cheapest first
	values  []value         // for each set of needs, when the fees are known
	whole   value           // for all that it has, when they are not
	picked  map[needs][]int // choices of the sets where they are not the cheapest
	limited bool
}

// choice is one way to fill a need.
type choice struct {
	cost, left int64 // left over, in millionths of what was bought
	line       Line
}

func newMarket(ctx context.Context, name string, t Terms, os []Option, r Request) *market {
	m := &market{ctx: ctx, name: name, terms: t, now: r.Now, choices: make([][]choice, r.Needs), picked: map[needs][]int{}}
	if t.known() {
		m.values = make([]value, 1<<r.Needs)
	}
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
		cs := []choice{cheapest(ctx, g)}
		if limit > 0 {
			if all, ok := covers(ctx, g, limit); ok {
				cs = all
			} else {
				m.limited = true
				for _, o := range g { // one kind of pack may reach a mark
					cs = append(cs, cheapest(ctx, []Option{o}))
				}
			}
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

// price finds the cheapest order for some needs. What is paid grows with the
// price of the items, but for the marks, so only the cheapest items, and the
// cheapest that reach each mark, can win. When finding those would take more
// than the work that is allowed, it takes some that reach the mark.
func (m *market) price(set needs, work int) {
	if m.ctx.Err() != nil {
		return
	}
	var v value
	var items, room int64
	var open []int // needs with more than one choice
	size := 0
	for n, cs := range m.choices {
		if set&(1<<n) == 0 {
			continue
		}
		items += cs[0].cost
		v.left += cs[0].left
		v.substitutes += min(len(cs[0].line.Substitute), 1)
		if more := cs[len(cs)-1].cost - cs[0].cost; more > 0 {
			room += more
			size += len(cs)
			open = append(open, n)
		}
	}
	v.paid, v.ok = m.paid(items)
	var marks []int64
	for _, x := range m.marks() {
		// Items that reach x cost x or more.
		if p, ok := m.paid(x); x > items && x <= items+room && ok && (!v.ok || p < v.paid) {
			marks = append(marks, x-items)
		}
	}
	base := v.left
	try := func(more int64, picked []int) {
		w := value{substitutes: v.substitutes, left: base}
		if w.paid, w.ok = m.paid(items + more); !w.ok {
			return
		}
		for n, i := range picked {
			if i > 0 {
				w.left += m.choices[n][i].left - m.choices[n][0].left
			}
		}
		if !v.ok || w.compare(v) < 0 {
			v, m.picked[set] = w, picked
		}
	}
	if len(marks) > 0 {
		limit := slices.Max(marks)
		if int(limit/64+1)*size <= work {
			sums := m.sums(open, limit)
			for _, x := range marks {
				try(m.exactly(open, sums, x))
			}
		} else {
			m.limited = true
			for _, x := range marks {
				try(m.about(open, x))
			}
		}
	}
	if m.values == nil {
		m.whole = v
	} else {
		m.values[set] = v
	}
}

// sums are the amounts below a limit that the choices for some needs can add
// to the cheapest ones, one bit each, and the least from the limit on.
type sums struct {
	bits  []uint64
	limit int64
	over  int64 // -1 is none
	// The choice that leads to over, and the sum before it.
	choice int
	before int64
}

func (s sums) has(x int64) bool { return x >= 0 && s.bits[x/64]&(1<<(x%64)) != 0 }

// from is the least sum of x or more, or -1. x is at most the limit.
func (s sums) from(x int64) int64 {
	for i := x / 64; i < int64(len(s.bits)); i++ {
		w := s.bits[i]
		if i == x/64 {
			w &= ^uint64(0) << (x % 64)
		}
		if w != 0 {
			return i*64 + int64(bits.TrailingZeros64(w))
		}
	}
	return s.over
}

// more is what choice i adds to the cheapest one of need n.
func (m *market) more(n, i int) int64 { return m.choices[n][i].cost - m.choices[n][0].cost }

// sums finds them for the first need, the first two, and so on.
func (m *market) sums(open []int, limit int64) []sums {
	first := sums{bits: make([]uint64, limit/64+1), limit: limit, over: -1}
	first.bits[0] = 1
	all := []sums{first}
	for _, n := range open {
		last := all[len(all)-1]
		next := sums{bits: slices.Clone(last.bits), limit: limit, over: last.over, before: last.over}
		for i := 1; i < len(m.choices[n]); i++ {
			more := m.more(n, i)
			if more < limit {
				skip, by := int(more/64), more%64
				for w := len(next.bits) - 1; w >= skip; w-- {
					x := last.bits[w-skip] << by
					if by > 0 && w > skip {
						x |= last.bits[w-skip-1] >> (64 - by)
					}
					next.bits[w] |= x
				}
				next.bits[len(next.bits)-1] &= 1<<(limit%64) - 1
			}
			before := last.from(max(limit-more, 0))
			if x := before + more; before >= 0 && (next.over < 0 || x < next.over) {
				next.over, next.choice, next.before = x, i, before
			}
		}
		all = append(all, next)
	}
	return all
}

// exactly picks the choices with the least sum of x or more.
func (m *market) exactly(open []int, all []sums, x int64) (int64, []int) {
	sum := all[len(open)].from(x)
	picked, at := make([]int, len(m.choices)), sum
	for k := len(open) - 1; k >= 0; k-- {
		n := open[k]
		if at >= all[k].limit {
			picked[n], at = all[k+1].choice, all[k+1].before
			continue
		}
		for i := range m.choices[n] {
			if more := m.more(n, i); all[k].has(at - more) {
				picked[n], at = i, at-more
				break
			}
		}
	}
	return sum, picked
}

// about picks choices with a sum of x or more, not always the least.
func (m *market) about(open []int, x int64) (sum int64, picked []int) {
	picked = make([]int, len(m.choices))
	for _, n := range open {
		cs := m.choices[n]
		i, _ := slices.BinarySearchFunc(cs, x-sum+cs[0].cost, func(c choice, cost int64) int { return cmp.Compare(c.cost, cost) })
		picked[n] = min(i, len(cs)-1)
		if sum += m.more(n, picked[n]); sum >= x {
			break
		}
	}
	return sum, picked
}

// cheapest is the cheapest way to have at least what is needed, and among
// those the one with the least left over.
func cheapest(ctx context.Context, os []Option) choice {
	os = slices.SortedFunc(slices.Values(os), func(a, b Option) int { return cmp.Compare(a.ID, b.ID) })
	want := os[0].Want.N
	type state struct {
		cost, size int64
		option     int
	}
	best := make([]state, want+1) // for each amount still needed
	for n := int64(1); n <= want; n++ {
		if n%1024 == 0 && ctx.Err() != nil {
			counts := make([]int64, len(os))
			counts[0] = 1
			return newChoice(os, counts) // nobody will see it
		}
		best[n].option = -1
		for i, o := range os {
			rest := best[max(n-o.Size.N, 0)]
			s := state{rest.cost + o.Price.AmountMinor, rest.size + o.Size.N, i}
			if b := best[n]; b.option < 0 || s.cost < b.cost || s.cost == b.cost && s.size < b.size {
				best[n] = s
			}
		}
	}
	counts := make([]int64, len(os))
	for n := want; n > 0; n = max(n-os[best[n].option].Size.N, 0) {
		counts[best[n].option]++
	}
	return newChoice(os, counts)
}

func newChoice(os []Option, counts []int64) choice {
	need := os[0].Want
	l := Line{Need: os[0].Need, Cost: commerce.Money{Currency: commerce.BRL}, LeftOver: Amount{-need.N, need.Unit}, Substitute: os[0].Substitute}
	for i, c := range counts {
		if c > 0 {
			l.Picks = append(l.Picks, Pick{os[i], c})
			l.Cost.AmountMinor += c * os[i].Price.AmountMinor
			l.LeftOver.N += c * os[i].Size.N
		}
	}
	return choice{l.Cost.AmountMinor, l.LeftOver.N * 1_000_000 / (l.LeftOver.N + need.N), l}
}

// covers are the ways to have at least what is needed, with packs of which
// none can be left out: the cheapest for each cost below the limit, and the
// cheapest of all others. It is false when there are too many.
func covers(ctx context.Context, os []Option, limit int64) ([]choice, bool) {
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
		if ctx.Err() != nil {
			return nil, false
		}
		for size := range want {
			for _, b := range partial[size] {
				p := packs{b.cost + o.Price.AmountMinor, size + o.Size.N/unit, i, b}
				if p.size < want {
					partial[p.size] = add(partial[p.size], p)
				} else {
					done = add(done, p)
				}
			}
			if tried > maxCovers {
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
		out = append(out, newChoice(os, counts))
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
		// There is no total to compare. An order under the minimum would not be
		// accepted, so it comes last. The items alone say less than a total,
		// and a fee that only one of them states must not count against it.
		under := func(p ranked) (n int) {
			if slices.Contains(p.Problems, ProblemMinimum) {
				n = 1
			}
			return n
		}
		items := func(p ranked) (sum int64) {
			for _, o := range p.Orders {
				sum += o.Items.AmountMinor
			}
			return sum
		}
		return cmp.Or(cmp.Compare(under(a), under(b)), cmp.Compare(a.substitutes, b.substitutes), cmp.Compare(items(a), items(b)))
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
		v, picked := x.whole, x.picked[x.needs]
		if x.values != nil {
			v = x.values[x.needs]
		}
		if picked == nil {
			picked = make([]int, r.Needs)
		}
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
