package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// searcher answers every search, and may take its time.
type searcher func(context.Context, provider.SearchQuery) federation.Result

func (f searcher) Search(ctx context.Context, q provider.SearchQuery) (federation.Result, error) {
	return f(ctx, q), nil
}

// things is a list of n of them, each found under its own name.
func things(n int) (in BasketInput) {
	for i := range n {
		name := "item" + string(rune('a'+i))
		in.Needs = append(in.Needs, BasketNeed{Name: name, BasketWant: BasketWant{Query: name, Amount: "1 kg"}})
	}
	return in
}

// sells answers q with a pack of what it asks for.
func sells(q provider.SearchQuery) federation.Result {
	o := jar("a.example", q.Text+" 1kg", 500, commerce.StatusVerified)
	o.ID = q.Text
	o.VariantID, o.URL = "lomadee:"+o.ID, "https://a.example/p/"+o.ID
	return federation.Result{Offers: []commerce.Offer{o}, Sources: []federation.SourceReport{{ProviderID: "a", Outcome: federation.OutcomeOK, Offers: 1}}}
}

// slow takes a while for each search, and stops when nobody waits.
func slow(each time.Duration) searcher {
	return func(ctx context.Context, q provider.SearchQuery) federation.Result {
		select {
		case <-time.After(each):
			return sells(q)
		case <-ctx.Done():
			return federation.Result{Partial: true, Sources: []federation.SourceReport{{ProviderID: "a", Outcome: federation.OutcomeTimeout}}}
		}
	}
}

// What was found in time is planned, and the answer says what was not
// searched for: that it is missing does not mean that nobody sells it.
func TestALongListEndsInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{Searcher: slow(6 * time.Second), Terms: deliveredFree("a.example"), BasketTime: 20 * time.Second}
		start := time.Now()
		out, err := s.PlanBasket(t.Context(), things(5))
		if took := time.Since(start); err != nil || took > s.BasketTime {
			t.Fatalf("%v after %s", err, took)
		}
		if out.Best == nil || *out.Best.Total != brl(1000) || !slices.Equal(out.Best.Missing, []int{2, 3, 4}) {
			t.Errorf("%+v", out.Best)
		}
		if !slices.Equal(out.Incomplete, []string{"itemc", "itemd", "iteme"}) || !out.Partial || !slices.Contains(out.Caveats, CaveatIncomplete) {
			t.Errorf("%q, %v, %q", out.Incomplete, out.Partial, out.Caveats)
		}
	})
}

func TestAListWithoutALimitIsSearchedWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{Searcher: slow(time.Minute), Terms: deliveredFree("a.example")}
		out, err := s.PlanBasket(t.Context(), things(5))
		if err != nil || out.Best == nil || len(out.Best.Missing) > 0 || out.Incomplete == nil || len(out.Incomplete) > 0 || out.Partial {
			t.Errorf("%+v, %q, %v", out.Best, out.Incomplete, err)
		}
	})
}

// A source that did not answer makes its need incomplete, and only that one.
func TestASourceThatRefusesIsSaid(t *testing.T) {
	s := &Service{Searcher: searcher(func(_ context.Context, q provider.SearchQuery) federation.Result {
		r := sells(q)
		if q.Text == "itemb" {
			r.Partial = true
			r.Sources = append(r.Sources, federation.SourceReport{ProviderID: "b", Outcome: federation.OutcomeRateLimited})
		}
		return r
	})}
	out, err := s.PlanBasket(t.Context(), things(3))
	if err != nil || !slices.Equal(out.Incomplete, []string{"itemb"}) || !out.Partial || !slices.Contains(out.Caveats, CaveatIncomplete) {
		t.Errorf("%q, %q, %v", out.Incomplete, out.Caveats, err)
	}
}

type waitingTerms struct{}

func (waitingTerms) Terms(ctx context.Context, _ string, _ commerce.CEP) (basket.Terms, error) {
	<-ctx.Done()
	return basket.Terms{}, ctx.Err()
}

// A plan that takes too long is the list's fault, not that of a source. Who
// gave up waiting gets no plan at all.
func TestAPlanThatTakesTooLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{Searcher: slow(time.Second), Terms: waitingTerms{}, BasketTime: 20 * time.Second}
		_, err := s.PlanBasket(t.Context(), things(1))
		if code, msg := Describe(err); !errors.Is(err, ErrListTooLong) || code != 422 || !strings.Contains(msg, "fewer") {
			t.Errorf("%v: %d %s", err, code, msg)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2500*time.Millisecond)
		defer cancel()
		s.Terms = nil
		if _, err := s.PlanBasket(ctx, things(5)); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrListTooLong) {
			t.Errorf("%v", err)
		}
	})
}

// A list is checked as a whole before any store is asked about a part of it.
func TestTheSizeOfAListIsLimited(t *testing.T) {
	long := strings.Repeat("á", 501)
	for name, change := range map[string]func(*BasketNeed){
		"name":        func(n *BasketNeed) { n.Name = long },
		"query":       func(n *BasketNeed) { n.Query = long },
		"no query":    func(n *BasketNeed) { n.Query = " " },
		"packaging":   func(n *BasketNeed) { n.Packaging = "lata " + long },
		"many words":  func(n *BasketNeed) { n.Not = make([]string, maxNot+1) },
		"a long word": func(n *BasketNeed) { n.Not = []string{long} },
		"amount":      func(n *BasketNeed) { n.Amount = strings.Repeat("0", 501) + "1 kg" },
		"measure":     func(n *BasketNeed) { n.Recipe = &Recipe{Count: 1, Measure: long, Each: "1 g", Source: "a table"} },
		"each": func(n *BasketNeed) {
			n.Recipe = &Recipe{Count: 1, Measure: "colher", Each: strings.Repeat("0", 501) + "1 g", Source: "x"}
		},
		"source":      func(n *BasketNeed) { n.Recipe = &Recipe{Count: 1, Measure: "colher", Each: "1 g", Source: long} },
		"substitutes": func(n *BasketNeed) { n.Substitutes = make([]Substitute, maxSubstitutes+1) },
		"why":         func(n *BasketNeed) { n.Substitutes = []Substitute{{Why: long, BasketWant: n.BasketWant}} },
		"another name": func(n *BasketNeed) {
			n.Substitutes = []Substitute{{Why: "x", BasketWant: BasketWant{Query: long, Amount: "1 kg"}}}
		},
	} {
		asked := 0
		s := &Service{Searcher: searcher(func(_ context.Context, q provider.SearchQuery) federation.Result { asked++; return sells(q) })}
		in := things(2)
		change(&in.Needs[1])
		if _, err := s.PlanBasket(t.Context(), in); !errors.Is(err, ErrInvalidInput) || asked > 0 {
			t.Errorf("%s: %v, after %d searches", name, err, asked)
		} else if len(err.Error()) > 400 {
			t.Errorf("%s: the error repeats the input: %d bytes", name, len(err.Error()))
		}
	}
}

func TestAListHasAtMostFourteenThings(t *testing.T) {
	s := &Service{Searcher: searcher(func(_ context.Context, q provider.SearchQuery) federation.Result { return sells(q) })}
	if _, err := s.PlanBasket(t.Context(), things(basket.MaxNeeds)); err != nil {
		t.Error(err)
	}
	if _, err := s.PlanBasket(t.Context(), things(basket.MaxNeeds+1)); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("one more: %v", err)
	}
}

// A long name leaves no room to search for the packaging too. It is still
// looked for in the titles.
func TestALongQueryWithAPackaging(t *testing.T) {
	var asked []string
	s := &Service{Searcher: searcher(func(_ context.Context, q provider.SearchQuery) federation.Result {
		asked = append(asked, q.Text)
		return sells(q)
	})}
	in := things(1)
	in.Needs[0].Query, in.Needs[0].Packaging = strings.Repeat("a", MaxQueryRunes), "lata"
	if _, err := s.PlanBasket(t.Context(), in); err != nil || len(asked) != 1 {
		t.Errorf("%d searches, %v", len(asked), err)
	}
}

// Asking again helps when time ran out, and not when a source refused.
func TestWhenToAskAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{Searcher: slow(6 * time.Second), BasketTime: 20 * time.Second}
		if out, err := s.PlanBasket(t.Context(), things(5)); err != nil || !slices.Contains(out.Caveats, CaveatTime) {
			t.Errorf("out of time: %q, %v", out.Caveats, err)
		}
		s.Searcher = searcher(func(context.Context, provider.SearchQuery) federation.Result {
			return federation.Result{Partial: true, Sources: []federation.SourceReport{{ProviderID: "a", Outcome: federation.OutcomeRateLimited}}}
		})
		if out, err := s.PlanBasket(t.Context(), things(5)); err != nil || slices.Contains(out.Caveats, CaveatTime) || !slices.Contains(out.Caveats, CaveatIncomplete) {
			t.Errorf("refused: %q, %v", out.Caveats, err)
		}
	})
}

// However many shops sell a thing, the answer has the few best plans.
func TestTheMarketsInAnAnswerAreLimited(t *testing.T) {
	var jars []commerce.Offer
	for i := range maxBasketMarkets + 5 {
		jars = append(jars, jar(fmt.Sprintf("m%02d.example", i), "itema 1kg", int64(1000-i), commerce.StatusVerified))
	}
	s, _ := svc(jars...)
	var all []string
	for _, j := range jars {
		all = append(all, j.Merchant.Domain)
	}
	s.Terms = deliveredFree(all...)
	out, err := s.PlanBasket(t.Context(), things(1))
	if err != nil || len(out.Markets) != maxBasketMarkets || !slices.Contains(out.Caveats, CaveatMarkets) {
		t.Fatalf("%d markets, %q, %v", len(out.Markets), out.Caveats, err)
	}
	if out.Markets[0].Orders[0].Market != all[len(all)-1] || len(out.Offers) != maxBasketMarkets {
		t.Errorf("%+v, %d offers", out.Markets[0], len(out.Offers))
	}
	// Without fees there is no total, and still the dearest are left out.
	s.Terms = nil
	out, err = s.PlanBasket(t.Context(), things(1))
	if err != nil || len(out.Markets) != maxBasketMarkets {
		t.Fatalf("%d markets, %v", len(out.Markets), err)
	}
	for i, p := range out.Markets {
		if want := all[len(all)-1-i]; p.Orders[0].Market != want || p.Total != nil {
			t.Errorf("%d: %s, want %s", i, p.Orders[0].Market, want)
		}
	}
}

// A list is many searches at the same stores: each of them has to be short.
func TestTheSearchesOfAListAreBrief(t *testing.T) {
	var brief []bool
	s := &Service{Searcher: searcher(func(_ context.Context, q provider.SearchQuery) federation.Result {
		brief = append(brief, q.Brief)
		return sells(q)
	}), Terms: deliveredFree("a.example")}
	if _, err := s.PlanBasket(context.Background(), things(2)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchProducts(context.Background(), SearchInput{Query: "itema"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(brief, []bool{true, true, false}) {
		t.Errorf("brief = %v", brief)
	}
}

// A store reads a few pages of each thing, so it is told which to read first.
func TestTheSearchesOfAListSayWhatServes(t *testing.T) {
	var got provider.SearchQuery
	s := &Service{Searcher: searcher(func(_ context.Context, q provider.SearchQuery) federation.Result {
		got = q
		return sells(q)
	})}
	need := BasketNeed{Name: "coffee", BasketWant: BasketWant{Query: "café", Amount: "500 g", Not: []string{"solúvel"}}}
	if _, err := s.PlanBasket(context.Background(), BasketInput{Needs: []BasketNeed{need}}); err != nil || got.Prefer == nil {
		t.Fatalf("no preference, %v", err)
	}
	order := []string{"cafe soluvel serra 500g", "cafe serra 50g", "cafe serra 250g", "cafe serra 500g"}
	for i := range order[1:] {
		if a, b := got.Prefer(order[i]), got.Prefer(order[i+1]); a >= b {
			t.Errorf("%q has %d, and %q %d", order[i], a, order[i+1], b)
		}
	}
	for _, same := range []string{"7881796 cafe serra 500g", "cafe serra 500g 16864", "cafe serra 500 g tipo 1"} {
		if a, b := got.Prefer(same), got.Prefer("cafe serra 500g"); a != b {
			t.Errorf("%q has %d, not %d", same, a, b)
		}
	}
	if _, err := s.SearchProducts(context.Background(), SearchInput{Query: "café"}); err != nil || got.Prefer != nil {
		t.Errorf("a search alone prefers nothing, %v", err)
	}
}
