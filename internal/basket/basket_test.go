package basket

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

func brl(minor int64) commerce.Money {
	return commerce.Money{AmountMinor: minor, Currency: commerce.BRL}
}

func ref(minor int64) *commerce.Money { m := brl(minor); return &m }

func opt(need int, market, id string, size, price int64) Option {
	return Option{Need: need, Market: market, ID: id, Want: Amount{1000, Gram}, Size: Amount{size, Gram}, Price: brl(price)}
}

var now = time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)

func free(markets ...string) map[string]Terms {
	m := map[string]Terms{}
	for _, x := range markets {
		m[x] = Terms{DeliveryFee: ref(0), ServiceFee: ref(0)}
	}
	return m
}

// text writes a plan in one line.
func text(p *Plan) string {
	if p == nil {
		return "none"
	}
	var out []string
	for _, o := range p.Orders {
		var ls []string
		for _, l := range o.Lines {
			for _, x := range l.Picks {
				ls = append(ls, fmt.Sprintf("%dx%s", x.Count, x.ID))
			}
		}
		slices.Sort(ls)
		out = append(out, o.Market+" "+strings.Join(ls, " "))
	}
	s := strings.Join(out, ", ")
	if p.Total != nil {
		s += " = " + p.Total.String()
	}
	if len(p.Missing) > 0 {
		s += fmt.Sprint(" without ", p.Missing)
	}
	return s
}

func best(t *testing.T, r Request) string {
	t.Helper()
	if r.Needs == 0 {
		r.Needs = 1
	}
	r.Now = now
	res, err := Optimize(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return text(res.Best)
}

func TestPacksCoverTheAmount(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []Option
		want string
	}{
		{"one large pack is cheaper than two small", []Option{opt(0, "a", "s", 500, 300), opt(0, "a", "l", 1000, 500)}, "a 1xl = BRL 5.00"},
		{"two small are cheaper", []Option{opt(0, "a", "s", 500, 200), opt(0, "a", "l", 1000, 500)}, "a 2xs = BRL 4.00"},
		{"a mix", []Option{opt(0, "a", "s", 300, 100), opt(0, "a", "l", 700, 200)}, "a 1xl 1xs = BRL 3.00"},
		{"more than needed for less", []Option{opt(0, "a", "one", 1000, 500), opt(0, "a", "five", 5000, 400)}, "a 1xfive = BRL 4.00"},
		{"same price, less left over", []Option{opt(0, "a", "big", 3000, 500), opt(0, "a", "fit", 1000, 500)}, "a 1xfit = BRL 5.00"},
	} {
		if got := best(t, Request{Options: tc.opts, Terms: free("a")}); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestTermsOfMarkets(t *testing.T) {
	opts := []Option{opt(0, "a", "x", 1000, 1000), opt(0, "b", "y", 1000, 1500)}
	for _, tc := range []struct {
		name string
		a    Terms
		want string
	}{
		{"delivery makes the cheaper item dearer", Terms{DeliveryFee: ref(600), ServiceFee: ref(0)}, "b 1xy = BRL 15.00"},
		{"so does a service fee", Terms{DeliveryFee: ref(0), ServiceFee: ref(501)}, "b 1xy = BRL 15.00"},
		{"a service fee that is not known", Terms{DeliveryFee: ref(0)}, "b 1xy = BRL 15.00"},
		{"free delivery from an amount", Terms{DeliveryFee: ref(900), ServiceFee: ref(0), FreeDeliveryFrom: ref(1000)}, "a 1xx = BRL 10.00"},
		{"free delivery not reached", Terms{DeliveryFee: ref(900), ServiceFee: ref(0), FreeDeliveryFrom: ref(1001)}, "b 1xy = BRL 15.00"},
		{"below the minimum order", Terms{DeliveryFee: ref(0), ServiceFee: ref(0), MinimumOrder: ref(1001)}, "b 1xy = BRL 15.00"},
		{"at the minimum order", Terms{DeliveryFee: ref(0), ServiceFee: ref(0), MinimumOrder: ref(1000)}, "a 1xx = BRL 10.00"},
		{"delivery not known is not free", Terms{}, "b 1xy = BRL 15.00"},
		{"coupon", Terms{DeliveryFee: ref(600), ServiceFee: ref(0), Coupons: []Coupon{{Code: "C", Off: ref(200)}}}, "a 1xx = BRL 14.00"},
		{"coupon that needs a larger order", Terms{DeliveryFee: ref(600), ServiceFee: ref(0), Coupons: []Coupon{{Code: "C", Off: ref(200), MinimumOrder: ref(1001)}}}, "b 1xy = BRL 15.00"},
		{"expired coupon", Terms{DeliveryFee: ref(600), ServiceFee: ref(0), Coupons: []Coupon{{Code: "C", Off: ref(200), ValidUntil: now.Add(-time.Second)}}}, "b 1xy = BRL 15.00"},
		{"percentage, and only the better coupon", Terms{DeliveryFee: ref(600), ServiceFee: ref(0), Coupons: []Coupon{{Code: "C", Percent: 15}, {Code: "D", Off: ref(110)}}}, "a 1xx = BRL 14.50"},
		{"a coupon is not worth more than the items", Terms{DeliveryFee: ref(600), ServiceFee: ref(0), Coupons: []Coupon{{Code: "C", Off: ref(5000)}}}, "a 1xx = BRL 6.00"},
	} {
		if got := best(t, Request{Options: opts, Terms: map[string]Terms{"a": tc.a, "b": {DeliveryFee: ref(0), ServiceFee: ref(0)}}}); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestSeveralMarkets(t *testing.T) {
	opts := []Option{opt(0, "a", "a0", 1000, 1000), opt(1, "a", "a1", 1000, 1000), opt(0, "b", "b0", 1000, 1400), opt(1, "b", "b1", 1000, 300)}
	fees := func(a, b int64) map[string]Terms {
		return map[string]Terms{"a": {DeliveryFee: ref(a), ServiceFee: ref(0)}, "b": {DeliveryFee: ref(b), ServiceFee: ref(0)}}
	}
	r := Request{Needs: 2, Options: opts, Terms: fees(0, 0)}
	if got := best(t, r); got != "b 1xb0 1xb1 = BRL 17.00" {
		t.Error("one market:", got)
	}
	r.MaxMarkets = 2
	if got := best(t, r); got != "a 1xa0, b 1xb1 = BRL 13.00" {
		t.Error("two markets:", got)
	}
	r.Terms = fees(400, 0) // the second delivery costs what it saves
	if got := best(t, r); got != "b 1xb0 1xb1 = BRL 17.00" {
		t.Error("two deliveries:", got)
	}
	r.Options = opts[:1]
	if got := best(t, r); got != "a 1xa0 = BRL 14.00 without [1]" {
		t.Error("something is nowhere:", got)
	}
	// A complete basket comes before a cheap one.
	r.Options, r.MaxMarkets = append(slices.Clone(opts[:2]), opts[3]), 1
	if got := best(t, r); got != "a 1xa0 1xa1 = BRL 24.00" {
		t.Error("complete first:", got)
	}
}

func TestSubstitutesAreTheLastResort(t *testing.T) {
	sub := opt(0, "a", "other", 1000, 100)
	sub.Substitute = "another kind"
	if got := best(t, Request{Options: []Option{sub, opt(0, "a", "x", 1000, 900), opt(0, "b", "y", 1000, 800)}, Terms: free("a", "b")}); got != "b 1xy = BRL 8.00" {
		t.Error(got)
	}
	res, err := Optimize(t.Context(), Request{Needs: 1, Options: []Option{sub, opt(0, "b", "y", 1000, 800)}, Terms: free("a", "b"), Now: now})
	if err != nil || text(res.Best) != "b 1xy = BRL 8.00" {
		t.Error("a substitute was preferred for its price:", text(res.Best), err)
	}
	res, err = Optimize(t.Context(), Request{Needs: 1, Options: []Option{sub}, Terms: free("a"), Now: now})
	if err != nil || res.Best == nil || !res.Best.Substitutes || res.Best.Orders[0].Lines[0].Substitute != "another kind" {
		t.Errorf("%+v, %v", res.Best, err)
	}
}

// Every market is compared, with what is not known about it.
func TestComparison(t *testing.T) {
	res, err := Optimize(t.Context(), Request{Needs: 2, Now: now,
		Options: []Option{opt(0, "a", "a0", 1000, 1000), opt(1, "a", "a1", 1000, 1000), opt(0, "b", "b0", 1000, 900), opt(1, "b", "b1", 1000, 900), opt(0, "c", "c0", 1000, 100), opt(0, "d", "d0", 1000, 5), opt(1, "d", "d1", 1000, 5)},
		Terms:   map[string]Terms{"a": {DeliveryFee: ref(500), ServiceFee: ref(0)}, "c": {DeliveryFee: ref(0), ServiceFee: ref(0)}, "d": {DeliveryFee: ref(0), ServiceFee: ref(0), MinimumOrder: ref(2000)}}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range res.Markets {
		got = append(got, text(&p)+" "+strings.Join(p.Problems, "; "))
	}
	want := []string{
		"a 1xa0 1xa1 = BRL 25.00 ",
		"c 1xc0 = BRL 1.00 without [1] ",
		"b 1xb0 1xb1 " + ProblemDelivery + "; " + ProblemService,
		"d 1xd0 1xd1 " + ProblemMinimum,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if o := res.Markets[2].Orders[0]; o.Items != brl(1800) || o.Delivery != nil {
		t.Errorf("%+v", o)
	}
}

func TestLimits(t *testing.T) {
	for name, r := range map[string]Request{
		"no needs":      {Terms: free("a")},
		"too many":      {Needs: MaxNeeds + 1},
		"markets":       {Needs: 1, MaxMarkets: MaxMarkets + 1},
		"unknown need":  {Needs: 1, Options: []Option{opt(1, "a", "x", 1, 1)}},
		"nothing in it": {Needs: 1, Options: []Option{opt(0, "a", "x", 0, 1)}},
		"free item":     {Needs: 1, Options: []Option{opt(0, "a", "x", 1, 0)}},
		"other unit":    {Needs: 1, Options: []Option{{Market: "a", ID: "x", Want: Amount{1, Piece}, Size: Amount{1, Gram}, Price: brl(1)}}},
		"dear":          {Needs: 1, Options: []Option{opt(0, "a", "x", 1, maxPrice+1)}},
		"other money":   {Needs: 1, Options: []Option{{Market: "a", ID: "x", Want: Amount{1, Gram}, Size: Amount{1, Gram}, Price: commerce.Money{AmountMinor: 1, Currency: "USD"}}}},
		"negative fee":  {Needs: 1, Terms: map[string]Terms{"a": {DeliveryFee: ref(-1)}}},
		"over 100%":     {Needs: 1, Terms: map[string]Terms{"a": {Coupons: []Coupon{{Percent: 101}}}}},
		"huge":          {Needs: 1, Options: []Option{{Market: "a", ID: "x", Want: Amount{MaxWant + 1, Gram}, Size: Amount{1, Gram}, Price: brl(1)}}},
	} {
		if _, err := Optimize(t.Context(), r); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The cheapest packs are not always in the cheapest order.
func TestPacksThatReachWhatAMarketAsksFor(t *testing.T) {
	opts := []Option{opt(0, "a", "less", 1000, 999), opt(0, "a", "more", 1000, 1000)}
	for _, tc := range []struct {
		name string
		a    Terms
		want string
	}{
		{"free delivery", Terms{DeliveryFee: ref(900), FreeDeliveryFrom: ref(1000)}, "a 1xmore = BRL 10.00"},
		{"free delivery is not worth it", Terms{DeliveryFee: ref(1), FreeDeliveryFrom: ref(1000)}, "a 1xless = BRL 10.00"},
		{"a minimum order", Terms{DeliveryFee: ref(0), MinimumOrder: ref(1000)}, "a 1xmore = BRL 10.00"},
		{"a coupon", Terms{DeliveryFee: ref(0), Coupons: []Coupon{{Code: "C", Off: ref(500), MinimumOrder: ref(1000)}}}, "a 1xmore = BRL 5.00"},
		{"an expired coupon", Terms{DeliveryFee: ref(0), Coupons: []Coupon{{Code: "C", Off: ref(500), MinimumOrder: ref(1000), ValidUntil: now.Add(-time.Second)}}}, "a 1xless = BRL 9.99"},
		// Nothing is bought only to spend more.
		{"a minimum order that the list does not reach", Terms{DeliveryFee: ref(0), MinimumOrder: ref(1001)}, "none"},
	} {
		tc.a.ServiceFee = ref(0)
		if got := best(t, Request{Options: opts, Terms: map[string]Terms{"a": tc.a}}); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// Two substitutes can have the same words and need other amounts.
func TestSubstitutesAreNotMixed(t *testing.T) {
	a, b := opt(0, "a", "half", 500, 100), opt(0, "a", "little", 100, 150)
	a.Substitute, b.Substitute, b.Want = "other", "other", Amount{100, Millilitre}
	b.Size.Unit = Millilitre
	if got := best(t, Request{Options: []Option{a, b}, Terms: free("a")}); got != "a 1xlittle = BRL 1.50" {
		t.Error(got)
	}
	a.Price = brl(70)
	if got := best(t, Request{Options: []Option{b, a}, Terms: free("a")}); got != "a 2xhalf = BRL 1.40" {
		t.Error(got)
	}
}

// The largest list is planned in a second or two, and stops when nobody waits.
func TestLargeLists(t *testing.T) {
	r := Request{Needs: MaxNeeds, MaxMarkets: MaxMarkets, Terms: map[string]Terms{}, Now: now}
	for m := range 4 {
		name := string(rune('a' + m))
		r.Terms[name] = Terms{DeliveryFee: ref(900), ServiceFee: ref(0), FreeDeliveryFrom: ref(9000), MinimumOrder: ref(3000)}
		for n := range MaxNeeds {
			for k := range 4 {
				r.Options = append(r.Options, opt(n, name, fmt.Sprint(name, n, k), 1000, int64(400+(m*7+n*13+k*31)%97)))
			}
		}
	}
	res, err := Optimize(t.Context(), r)
	if err != nil || res.Best == nil || len(res.Best.Missing) > 0 || res.Limited {
		t.Fatalf("%s, %v, %v", text(res.Best), res.Limited, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Optimize(ctx, r); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	// Also when it happens in the middle.
	ctx, cancel = context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	if _, err := Optimize(ctx, r); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

// A market with many packs for each need is planned exactly, and reaches its
// minimum order.
func TestManyPacksOfEachNeed(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for _, size := range [][2]int{{6, 20}, {10, 6}, {10, 20}, {14, 6}, {14, 20}} {
		r := Request{Needs: size[0], Now: now}
		var least int64
		for n := range size[0] {
			cheapest := int64(1 << 40)
			for k := range size[1] {
				p := 300 + rng.Int64N(1200)
				cheapest = min(cheapest, p)
				r.Options = append(r.Options, opt(n, "a", fmt.Sprint(n, "-", k), 1000, p))
			}
			least += cheapest
		}
		r.Terms = map[string]Terms{"a": {DeliveryFee: ref(900), ServiceFee: ref(0), MinimumOrder: ref(least + 500), FreeDeliveryFrom: ref(least + 5000)}}
		res, err := Optimize(t.Context(), r)
		// With this many prices some of them add up to the minimum order.
		if err != nil || res.Limited || res.Best == nil || res.Best.Total == nil || len(res.Best.Missing) > 0 || res.Best.Total.AmountMinor > least+500+900+5 {
			t.Errorf("%v: %s, limited %v, %v", size, text(res.Best), res.Limited, err)
		}
	}
}

// What cannot be reached does not change what a market costs.
func TestAMarkOutOfReach(t *testing.T) {
	r := Request{Options: []Option{opt(0, "a", "x", 1000, 1000), opt(0, "a", "y", 1000, 1010), opt(0, "b", "z", 1000, 1099)}, Terms: free("a", "b")}
	r.Terms["a"] = Terms{DeliveryFee: ref(100), ServiceFee: ref(0), FreeDeliveryFrom: ref(1050)}
	if got := best(t, r); got != "b 1xz = BRL 10.99" {
		t.Error(got)
	}
}

// Without the time to find the least, there is still enough.
func TestAboutReachesTheMark(t *testing.T) {
	r := Request{Needs: 3, Now: now, Terms: map[string]Terms{"a": {MinimumOrder: ref(9000)}}}
	for n := range 3 {
		for _, p := range []int64{1000, 1300, 2000} {
			r.Options = append(r.Options, opt(n, "a", fmt.Sprint(n, p), 1000, p))
		}
	}
	m := newMarket(t.Context(), "a", r.Terms["a"], r.Options, r)
	for x, want := range map[int64]int64{1: 300, 300: 300, 301: 1000, 1001: 1300, 1301: 2000, 3000: 3000} {
		sum, picked := m.about([]int{0, 1, 2}, x)
		var got int64
		for n, i := range picked {
			got += m.more(n, i)
		}
		if sum != want || got != sum {
			t.Errorf("%d: %d with %v, want %d", x, sum, picked, want)
		}
	}
}

// Too many ways to fill one need: a minimum order that one kind of pack
// reaches is still reached.
func TestAMinimumOrderIsReachedWithOneKindOfPack(t *testing.T) {
	r := Request{Needs: 1, Now: now, Terms: map[string]Terms{"a": {DeliveryFee: ref(0), ServiceFee: ref(0), MinimumOrder: ref(42000)}}}
	for i, o := range [][2]int64{{201, 400}, {213, 417}, {227, 433}, {239, 451}, {251, 540}} {
		x := opt(0, "a", fmt.Sprint(i), o[0], o[1])
		x.Want.N = 20000
		r.Options = append(r.Options, x)
	}
	res, err := Optimize(t.Context(), r)
	if err != nil || !res.Limited || res.Best == nil || res.Best.Total.AmountMinor < 42000 {
		t.Errorf("%s, limited %v, %v", text(res.Best), res.Limited, err)
	}
}

// A large amount can be given up in the middle too.
func TestCheapestStopsWhenNobodyWaits(t *testing.T) {
	r := Request{Needs: 1, Now: now, Terms: free("a")}
	for k := range 100 {
		o := opt(0, "a", fmt.Sprint(k), int64(301+k), int64(400+k*k%97))
		o.Want.N = MaxWant
		r.Options = append(r.Options, o)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Optimize(ctx, r); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// When there are too many ways to try, it is said, and there is still a plan
// that the markets would accept.
func TestTooManyWays(t *testing.T) {
	for name, tc := range map[string]struct {
		packs, step int
		size        int64
	}{"of one need": {60, 1, 20}, "of all needs": {60, 7, 1000}} {
		r := Request{Needs: MaxNeeds, MaxMarkets: 2, Terms: map[string]Terms{}, Now: now}
		for _, m := range []string{"a", "b"} {
			r.Terms[m] = Terms{DeliveryFee: ref(5000), ServiceFee: ref(0), MinimumOrder: ref(30000), FreeDeliveryFrom: ref(60000)}
			for n := range MaxNeeds {
				for k := range tc.packs {
					r.Options = append(r.Options, opt(n, m, fmt.Sprint(m, n, "-", k), tc.size+int64(k), int64(100+(k*k*tc.step+n*n*13)%5000)))
				}
			}
		}
		res, err := Optimize(t.Context(), r)
		if err != nil || !res.Limited || res.Best == nil || res.Best.Total == nil || len(res.Best.Missing) > 0 || len(res.Best.Problems) > 0 {
			t.Fatalf("%s: %s, limited %v, %v", name, text(res.Best), res.Limited, err)
		}
		for _, p := range res.Markets {
			if p.Total != nil && p.Total.AmountMinor < res.Best.Total.AmountMinor {
				t.Errorf("%s: %s is better than %s", name, text(&p), text(res.Best))
			}
		}
	}
}

// The answer is as cheap as the cheapest of all ways to buy.
func TestAgainstBruteForce(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for round := range 1500 {
		markets := []string{"a", "b", "c"}
		r := Request{Needs: 3, MaxMarkets: 1 + rng.IntN(3), Terms: map[string]Terms{}, Now: now}
		for _, m := range markets {
			x := Terms{DeliveryFee: ref(rng.Int64N(900)), ServiceFee: ref(rng.Int64N(50))}
			if rng.IntN(2) == 0 {
				x.FreeDeliveryFrom = ref(rng.Int64N(3000))
			}
			if rng.IntN(2) == 0 {
				x.MinimumOrder = ref(rng.Int64N(2500))
			}
			for range rng.IntN(3) {
				c := Coupon{Code: "C", MinimumOrder: ref(rng.Int64N(3000))}
				if rng.IntN(2) == 0 {
					c.Percent = 1 + rng.IntN(30)
				} else {
					c.Off = ref(rng.Int64N(800))
				}
				x.Coupons = append(x.Coupons, c)
			}
			r.Terms[m] = x
			for n := range 3 {
				for k := range rng.IntN(4) {
					o := opt(n, m, fmt.Sprint(m, n, k), 250*(1+rng.Int64N(5)), 1+rng.Int64N(900))
					if rng.IntN(4) == 0 {
						o.Substitute = "other"
					}
					r.Options = append(r.Options, o)
				}
			}
		}
		res, err := Optimize(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		want := brute(r, markets)
		got := []int64{int64(r.Needs), 0, 0}
		if p := res.Best; p != nil {
			got = []int64{int64(len(p.Missing)), 0, p.Total.AmountMinor}
			for _, o := range p.Orders {
				for _, l := range o.Lines {
					if l.Substitute != "" {
						got[1]++
					}
					var size int64
					for _, x := range l.Picks {
						size += x.Count * x.Size.N
					}
					if size != 1000+l.LeftOver.N || size < 1000 {
						t.Fatalf("round %d: %+v", round, l)
					}
				}
			}
		}
		if res.Limited || !slices.Equal(got, want) {
			t.Fatalf("round %d: %s %v; brute force %v\n%+v", round, text(res.Best), got, want, r)
		}
	}
}

// brute tries each way to give every need one market, or none, and in that
// market each number of packs of which none can be left out. It returns how
// many needs are missing, how many have a substitute, and the cost.
func brute(r Request, markets []string) []int64 {
	type way struct{ substitute, cost int64 }
	ways := map[string][][]way{}
	for _, m := range markets {
		ways[m] = make([][]way, r.Needs)
		for n := range r.Needs {
			for _, substitute := range []string{"", "other"} {
				var os []Option
				for _, o := range r.Options {
					if o.Need == n && o.Market == m && o.Substitute == substitute {
						os = append(os, o)
					}
				}
				if len(os) == 0 || substitute != "" && len(ways[m][n]) > 0 {
					continue
				}
				var count func(i int, size, cost, smallest int64)
				count = func(i int, size, cost, smallest int64) {
					if i == len(os) {
						if size >= 1000 && size-smallest < 1000 {
							ways[m][n] = append(ways[m][n], way{int64(min(len(substitute), 1)), cost})
						}
						return
					}
					for c := range int64(5) {
						least := smallest
						if c > 0 {
							least = min(least, os[i].Size.N)
						}
						count(i+1, size+c*os[i].Size.N, cost+c*os[i].Price.AmountMinor, least)
					}
				}
				count(0, 0, 0, 1<<40)
			}
		}
	}
	best := []int64{int64(r.Needs), 0, 0}
	items := map[string]int64{}
	used := map[string]int{}
	var try func(n int, none, substitutes int64)
	try = func(n int, none, substitutes int64) {
		if n < r.Needs {
			try(n+1, none+1, substitutes)
			for _, m := range markets {
				for _, w := range ways[m][n] {
					items[m] += w.cost
					used[m]++
					try(n+1, none, substitutes+w.substitute)
					items[m] -= w.cost
					used[m]--
				}
			}
			return
		}
		var sum int64
		count := 0
		for _, m := range markets {
			if used[m] == 0 {
				continue
			}
			count++
			s, x := items[m], r.Terms[m]
			if x.MinimumOrder != nil && s < x.MinimumOrder.AmountMinor {
				return
			}
			sum += s + x.ServiceFee.AmountMinor
			if x.FreeDeliveryFrom == nil || s < x.FreeDeliveryFrom.AmountMinor {
				sum += x.DeliveryFee.AmountMinor
			}
			off := int64(0)
			for _, c := range x.Coupons {
				if s < c.MinimumOrder.AmountMinor {
					continue
				}
				if c.Off != nil {
					off = max(off, min(s, c.Off.AmountMinor))
				}
				off = max(off, s*int64(c.Percent)/100)
			}
			sum -= off
		}
		if got := []int64{none, substitutes, sum}; count > 0 && count <= max(r.MaxMarkets, 1) && slices.Compare(got, best) < 0 {
			best = got
		}
	}
	try(0, 0, 0)
	return best
}

// Most shops do not tell their fees, and a search may find hundreds of them.
func TestManyMarketsWithoutFeesTakeLittleMemory(t *testing.T) {
	var os []Option
	for m := range 400 {
		os = append(os, Option{
			Need: m % MaxNeeds, Market: fmt.Sprint("m", m), ID: fmt.Sprint(m), Want: Amount{1000, Gram}, Size: Amount{1000, Gram},
			Price: commerce.Money{AmountMinor: 500, Currency: commerce.BRL},
		})
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res, err := Optimize(t.Context(), Request{Needs: MaxNeeds, Options: os, MaxMarkets: MaxMarkets})
	runtime.ReadMemStats(&after)
	if err != nil || len(res.Markets) != 400 || res.Markets[0].Orders[0].Items.AmountMinor != 500 {
		t.Fatalf("%d markets, %v", len(res.Markets), err)
	}
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 50 {
		t.Errorf("%d MB", mb)
	}
}
