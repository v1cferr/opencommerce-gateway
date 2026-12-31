package basket

import (
	"fmt"
	"math/rand/v2"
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
		m[x] = Terms{DeliveryFee: ref(0)}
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
	res, err := Optimize(r)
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
		{"delivery makes the cheaper item dearer", Terms{DeliveryFee: ref(600)}, "b 1xy = BRL 15.00"},
		{"so does a service fee", Terms{DeliveryFee: ref(0), ServiceFee: ref(501)}, "b 1xy = BRL 15.00"},
		{"free delivery from an amount", Terms{DeliveryFee: ref(900), FreeDeliveryFrom: ref(1000)}, "a 1xx = BRL 10.00"},
		{"free delivery not reached", Terms{DeliveryFee: ref(900), FreeDeliveryFrom: ref(1001)}, "b 1xy = BRL 15.00"},
		{"below the minimum order", Terms{DeliveryFee: ref(0), MinimumOrder: ref(1001)}, "b 1xy = BRL 15.00"},
		{"at the minimum order", Terms{DeliveryFee: ref(0), MinimumOrder: ref(1000)}, "a 1xx = BRL 10.00"},
		{"delivery not known is not free", Terms{}, "b 1xy = BRL 15.00"},
		{"coupon", Terms{DeliveryFee: ref(600), Coupons: []Coupon{{Code: "C", Off: ref(200)}}}, "a 1xx = BRL 14.00"},
		{"coupon that needs a larger order", Terms{DeliveryFee: ref(600), Coupons: []Coupon{{Code: "C", Off: ref(200), MinimumOrder: ref(1001)}}}, "b 1xy = BRL 15.00"},
		{"expired coupon", Terms{DeliveryFee: ref(600), Coupons: []Coupon{{Code: "C", Off: ref(200), ValidUntil: now.Add(-time.Second)}}}, "b 1xy = BRL 15.00"},
		{"percentage, and only the better coupon", Terms{DeliveryFee: ref(600), Coupons: []Coupon{{Code: "C", Percent: 15}, {Code: "D", Off: ref(110)}}}, "a 1xx = BRL 14.50"},
		{"a coupon is not worth more than the items", Terms{DeliveryFee: ref(600), Coupons: []Coupon{{Code: "C", Off: ref(5000)}}}, "a 1xx = BRL 6.00"},
	} {
		if got := best(t, Request{Options: opts, Terms: map[string]Terms{"a": tc.a, "b": {DeliveryFee: ref(0)}}}); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestSeveralMarkets(t *testing.T) {
	opts := []Option{opt(0, "a", "a0", 1000, 1000), opt(1, "a", "a1", 1000, 1000), opt(0, "b", "b0", 1000, 1400), opt(1, "b", "b1", 1000, 300)}
	fees := func(a, b int64) map[string]Terms {
		return map[string]Terms{"a": {DeliveryFee: ref(a)}, "b": {DeliveryFee: ref(b)}}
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
	res, err := Optimize(Request{Needs: 1, Options: []Option{sub, opt(0, "b", "y", 1000, 800)}, Terms: free("a", "b"), Now: now})
	if err != nil || text(res.Best) != "b 1xy = BRL 8.00" {
		t.Error("a substitute was preferred for its price:", text(res.Best), err)
	}
	res, err = Optimize(Request{Needs: 1, Options: []Option{sub}, Terms: free("a"), Now: now})
	if err != nil || res.Best == nil || !res.Best.Substitutes || res.Best.Orders[0].Lines[0].Substitute != "another kind" {
		t.Errorf("%+v, %v", res.Best, err)
	}
}

// Every market is compared, with what is not known about it.
func TestComparison(t *testing.T) {
	res, err := Optimize(Request{Needs: 2, Now: now,
		Options: []Option{opt(0, "a", "a0", 1000, 1000), opt(1, "a", "a1", 1000, 1000), opt(0, "b", "b0", 1000, 900), opt(1, "b", "b1", 1000, 900), opt(0, "c", "c0", 1000, 100), opt(0, "d", "d0", 1000, 5), opt(1, "d", "d1", 1000, 5)},
		Terms:   map[string]Terms{"a": {DeliveryFee: ref(500)}, "c": {DeliveryFee: ref(0)}, "d": {DeliveryFee: ref(0), MinimumOrder: ref(2000)}}})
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
		"b 1xb0 1xb1 " + ProblemDelivery,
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
		"huge":          {Needs: 1, Options: []Option{{Market: "a", ID: "x", Want: Amount{maxWant + 1, Gram}, Size: Amount{1, Gram}, Price: brl(1)}}},
	} {
		if _, err := Optimize(r); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The answer is as cheap as the cheapest of all ways to buy.
func TestAgainstBruteForce(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for round := range 300 {
		markets := []string{"a", "b", "c"}
		r := Request{Needs: 3, MaxMarkets: 2, Terms: map[string]Terms{}, Now: now}
		for _, m := range markets {
			x := Terms{DeliveryFee: ref(rng.Int64N(500))}
			if rng.IntN(2) == 0 {
				x.FreeDeliveryFrom = ref(rng.Int64N(2000))
			}
			if rng.IntN(2) == 0 {
				x.MinimumOrder = ref(rng.Int64N(1500))
			}
			if rng.IntN(2) == 0 {
				x.Coupons = []Coupon{{Code: "C", Percent: 1 + rng.IntN(30), MinimumOrder: ref(rng.Int64N(2000))}}
			}
			r.Terms[m] = x
			for n := range 3 {
				for k := range rng.IntN(3) {
					r.Options = append(r.Options, opt(n, m, fmt.Sprint(m, n, k), 250*(1+rng.Int64N(5)), 1+rng.Int64N(900)))
				}
			}
		}
		res, err := Optimize(r)
		if err != nil {
			t.Fatal(err)
		}
		missing, cost, ok := brute(r, markets)
		if ok != (res.Best != nil) || ok && (len(res.Best.Missing) != missing || res.Best.Total.AmountMinor != cost) {
			t.Fatalf("round %d: %s; brute force: %v, %d missing, %d\n%+v", round, text(res.Best), ok, missing, cost, r)
		}
	}
}

// brute tries each way to give every need one market, or none.
func brute(r Request, markets []string) (missing int, cost int64, ok bool) {
	missing = r.Needs + 1
	pack := func(n int, m string) int64 { // at most 4 packs of each of 2 kinds
		var os []Option
		for _, o := range r.Options {
			if o.Need == n && o.Market == m {
				os = append(os, o)
			}
		}
		least := int64(-1)
		for i := range int64(5) {
			for j := range int64(5) {
				size, price := int64(0), int64(0)
				for k, c := range []int64{i, j} {
					if k < len(os) {
						size, price = size+c*os[k].Size.N, price+c*os[k].Price.AmountMinor
					}
				}
				if size >= 1000 && (least < 0 || price < least) {
					least = price
				}
			}
		}
		return least
	}
	var try func(n int, items map[string]int64, none int)
	try = func(n int, items map[string]int64, none int) {
		if n == r.Needs {
			if len(items) == 0 || len(items) > r.MaxMarkets {
				return
			}
			var sum int64
			for m, s := range items {
				x := r.Terms[m]
				if x.MinimumOrder != nil && s < x.MinimumOrder.AmountMinor {
					return
				}
				sum += s
				if x.FreeDeliveryFrom == nil || s < x.FreeDeliveryFrom.AmountMinor {
					sum += x.DeliveryFee.AmountMinor
				}
				if len(x.Coupons) > 0 && s >= x.Coupons[0].MinimumOrder.AmountMinor {
					sum -= s * int64(x.Coupons[0].Percent) / 100
				}
			}
			if none < missing || none == missing && sum < cost {
				missing, cost, ok = none, sum, true
			}
			return
		}
		try(n+1, items, none+1)
		for _, m := range markets {
			if c := pack(n, m); c >= 0 {
				next := map[string]int64{m: c}
				for k, v := range items {
					next[k] += v
				}
				try(n+1, next, none)
			}
		}
	}
	try(0, map[string]int64{}, 0)
	return missing, cost, ok
}
