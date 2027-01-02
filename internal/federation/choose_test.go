package federation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// list is what a store's own list of products says.
type list struct {
	sight provider.Sight
	err   error
}

func (l *list) Scout(context.Context, provider.SearchQuery) (provider.Sight, error) {
	return l.sight, l.err
}

var (
	nothing = provider.Sight{At: t0}
	some    = provider.Sight{Fits: 3, Near: 5, At: t0}
	unsized = provider.Sight{Near: 1, At: t0}
)

// sold is an offer of the store of a provider. Those that serve have "ok" in
// their id.
func sold(id, providerID string) commerce.Offer {
	o := offer(id, providerID)
	o.Merchant.Domain = providerID + ".example"
	return o
}

func serves(o commerce.Offer) bool { return strings.HasPrefix(o.ID, "ok") }

// named says if the title of an offer has the words, here in its id.
func named(o commerce.Offer) bool { return !strings.HasPrefix(o.ID, "no") }

// about is a fast question, which two merchants are enough for.
func about(words ...string) provider.SearchQuery {
	return provider.SearchQuery{Strategy: provider.Fast, Text: strings.Join(words, " "), Aim: &provider.Aim{Question: strings.Join(words, " "), Has: named, Serves: serves}}
}

var asked = about("q")

// costly is fast for stores that only a request can ask.
func costly(ids ...string) []Option {
	var o []Option
	for _, id := range ids {
		o = append(o, WithPolicy(id, Policy{Timeout: 50 * time.Millisecond, RatePerSecond: 1000, Burst: 1000, FailureThreshold: 2, Cooldown: time.Minute, Asks: true}))
	}
	return o
}

// town has some stores, each with one offer. Those whose names start with "no"
// give one that does not serve.
func town(names ...string) (fs []*fake) {
	for _, n := range names {
		id := "ok-" + n
		if strings.HasPrefix(n, "no") {
			id = n
		}
		fs = append(fs, &fake{id: n, fn: returns(sold(id, n))})
	}
	return fs
}

func calls(fs []*fake) (ids []string) {
	for _, f := range fs {
		if f.calls.Load() > 0 {
			ids = append(ids, f.id)
		}
	}
	return ids
}

func search(t *testing.T, r *Router, q provider.SearchQuery) Result {
	t.Helper()
	res, err := r.Search(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAStoreWhoseListHasNothingIsNotAsked(t *testing.T) {
	fs := town("aa", "bb", "cc", "dd", "ee")
	// "cc" has no list, that of "dd" cannot be used, and that of "ee" has the
	// product without the size that was asked for.
	opts := append(costly("aa", "bb", "cc", "dd", "ee"), WithList("aa", &list{sight: some}), WithList("bb", &list{sight: nothing}),
		WithList("dd", &list{err: provider.ErrUnavailable}), WithList("ee", &list{sight: unsized}))
	res := search(t, router(t, opts, fs...), asked)
	if got := calls(fs); !slices.Equal(got, []string{"aa", "cc", "dd", "ee"}) {
		t.Errorf("asked %v", got)
	}
	if len(res.NotAsked) != 1 || res.NotAsked[0].ProviderID != "bb" || res.NotAsked[0].Reason != ReasonNothingListed || res.NotAsked[0].AsOf == nil || !res.NotAsked[0].AsOf.Equal(t0) {
		t.Errorf("not asked: %+v", res.NotAsked)
	}
	if len(res.Sources) != 4 || res.Partial {
		t.Errorf("%+v", res)
	}
}

func TestTheOthersAreAskedWhenTheFirstBringTooLittle(t *testing.T) {
	for name, x := range map[string]struct {
		stores []string
		brief  bool
		all    bool
	}{
		"two merchants are enough":               {stores: []string{"aa", "bb", "no-cc", "zz"}},
		"one is too few":                         {stores: []string{"aa", "no-bb", "no-cc", "zz"}, all: true},
		"one is enough for one of many searches": {stores: []string{"aa", "no-bb", "no-cc", "zz"}, brief: true},
		"what does not serve does not count":     {stores: []string{"no-aa", "no-bb", "no-cc", "zz"}, brief: true, all: true},
	} {
		t.Run(name, func(t *testing.T) {
			fs := town(x.stores...)
			q := asked
			q.Brief = x.brief
			res := search(t, router(t, append(costly(x.stores...), WithList("zz", &list{sight: nothing})), fs...), q)
			if got := fs[3].calls.Load() == 1; got != x.all || len(res.NotAsked) == 1 == x.all || len(res.Sources) == 4 != x.all {
				t.Errorf("zz asked: %v, %+v", got, res)
			}
		})
	}
}

// Two merchants end no search by themselves. Until there are as many as the
// strategy wants, those that may have it are asked. Those that seem to have
// nothing are asked when there is little else, or when everything is wanted.
func TestHowFarEachStrategyGoes(t *testing.T) {
	// The first five are always asked, and one of the three that share a limit.
	names := []string{"aa", "bb", "cc", "dd", "ee", "no-s1", "no-s2", "no-s3", "no-y", "no-z"}
	for name, x := range map[string]struct {
		strategy provider.Strategy
		serve    int // merchants in the first round
		asked    int
	}{
		"fast, one":                {provider.Fast, 1, 10},
		"fast, two":                {provider.Fast, 2, 6},
		"balanced, one":            {provider.Balanced, 1, 10},
		"balanced, two":            {provider.Balanced, 2, 8},
		"balanced, four":           {provider.Balanced, 4, 8},
		"balanced, five":           {provider.Balanced, 5, 6},
		"nothing said, two":        {"", 2, 8},
		"comprehensive, all":       {provider.Comprehensive, 5, 10},
		"comprehensive, not a one": {provider.Comprehensive, 0, 10},
	} {
		t.Run(name, func(t *testing.T) {
			fs, reg := town(names...), provider.NewRegistry()
			for i, f := range fs {
				if i >= x.serve && i < 5 {
					f.fn = returns(sold("no-"+f.id, f.id))
				}
				var p provider.Provider = f
				if i >= 5 && i < 8 {
					p = sharing{f, 1}
				}
				if err := reg.Register(p); err != nil {
					t.Fatal(err)
				}
			}
			q := asked
			q.Strategy = x.strategy
			res := search(t, NewRouter(reg, br, discard, append(costly(names...), WithList("no-y", &list{sight: nothing}), WithList("no-z", &list{sight: nothing}))...), q)
			if len(res.Sources) != x.asked || len(res.NotAsked) != len(names)-x.asked {
				t.Errorf("asked %d: %+v", len(res.Sources), res.NotAsked)
			}
		})
	}
}

// Who wants everything also wants who just said no.
func TestComprehensiveAsksAgain(t *testing.T) {
	names := []string{"aa", "bb", "cc", "dd"}
	fs := town(names...)
	fs[3].fn = returns()
	r := router(t, costly(names...), fs...)
	q := asked
	for i, x := range []struct {
		strategy provider.Strategy
		calls    int32
	}{{provider.Fast, 1}, {provider.Balanced, 1}, {provider.Comprehensive, 2}} {
		q.Strategy = x.strategy
		search(t, r, q)
		if got := fs[3].calls.Load(); int32(got) != x.calls {
			t.Errorf("%d: asked %d times, want %d", i, got, x.calls)
		}
	}
}

// A fast search is over soon, with what came until then, and it is not the fault
// of a store that needs longer.
func TestAFastSearchIsOverSoon(t *testing.T) {
	for _, x := range []struct {
		strategy provider.Strategy
		took     time.Duration
		outcome  Outcome
	}{{provider.Fast, 6 * time.Second, OutcomeTimeout}, {provider.Balanced, 15 * time.Second, OutcomeOK}} {
		t.Run(string(x.strategy), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fs := town("aa", "bb", "zz")
				fs[2].fn = func(ctx context.Context, _ provider.SearchQuery) ([]commerce.Offer, error) {
					select {
					case <-time.After(15 * time.Second):
						return nil, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				r := router(t, []Option{WithPolicy("zz", Policy{Timeout: time.Minute, RatePerSecond: 1, Burst: 9, FailureThreshold: 1, Cooldown: time.Hour, Asks: true})}, fs...)
				q := asked
				q.Strategy = x.strategy
				for range 2 {
					start := time.Now()
					res := search(t, r, q)
					if d := time.Since(start); d != x.took || report(t, res, "zz").Outcome != x.outcome || len(res.Offers) != 2 {
						t.Errorf("took %s: %+v", d, res.Sources)
					}
				}
			})
		})
	}
}

// A list that left out what its store sells is not believed again, until there
// is a new one.
func TestAListThatWasWrongIsNotBelieved(t *testing.T) {
	names := []string{"aa", "no-bb", "no-cc", "zz"}
	fs := town(names...)
	l := &list{sight: nothing}
	r := router(t, append(append(fast(names[:3]...), costly("zz")...), WithList("zz", l)), fs...)
	if res := search(t, r, asked); len(res.Sources) != 4 {
		t.Fatalf("%+v", res.Sources)
	}
	fs[1].fn = returns(sold("ok-b", "no-bb")) // enough without zz
	if res := search(t, r, asked); len(res.Sources) != 4 || len(res.NotAsked) != 0 {
		t.Errorf("believed again: %+v", res.NotAsked)
	}
	l.sight.At = t0.Add(24 * time.Hour)
	if res := search(t, r, asked); len(res.Sources) != 3 || len(res.NotAsked) != 1 {
		t.Errorf("a new list: %+v", res.NotAsked)
	}
}

// Nothing changes for a gateway with few stores, for who wants all of them, and
// for a search that does not say what serves it.
func TestWhenEveryStoreIsAsked(t *testing.T) {
	for name, x := range map[string]struct {
		n    int
		q    provider.SearchQuery
		opts []Option
	}{
		"few stores": {n: Few, q: asked},
		"everyone":   {n: 5, q: asked, opts: []Option{Everyone()}},
		"no measure": {n: 5, q: provider.SearchQuery{Text: "q"}},
	} {
		t.Run(name, func(t *testing.T) {
			names := []string{"aa", "bb", "cc", "dd", "ee"}[:x.n]
			fs := town(names...)
			opts := append(costly(names...), x.opts...)
			for _, n := range names {
				opts = append(opts, WithList(n, &list{sight: nothing}))
			}
			res := search(t, router(t, opts, fs...), x.q)
			if len(res.Sources) != x.n || len(res.NotAsked) != 0 {
				t.Errorf("%+v", res)
			}
		})
	}
}

// What no list knows is asked to all at once, and not after a wait.
func TestAQuestionThatNoListKnowsGoesToEveryStore(t *testing.T) {
	names := []string{"aa", "bb", "cc", "dd"}
	fs := town(names...)
	opts := costly(names...)
	for _, n := range names {
		opts = append(opts, WithList(n, &list{sight: nothing}))
	}
	if res := search(t, router(t, opts, fs...), asked); len(res.Sources) != 4 || len(res.NotAsked) != 0 || len(res.Offers) != 4 {
		t.Errorf("%+v", res)
	}
}

// sharing is a store of a platform with one limit.
type sharing struct {
	*fake
	room int
}

func (s sharing) Shared(provider.SearchQuery) (string, int) { return "platform", s.room }

func TestStoresThatShareALimitAreAskedTheBestFirst(t *testing.T) {
	names := []string{"aa", "bb", "cc", "dd", "ee"}
	fs := town(names...)
	reg := provider.NewRegistry()
	opts := costly(names...)
	for i, f := range fs {
		var p provider.Provider = f
		if i > 0 { // "aa" shares nothing
			p = sharing{f, 2}
			opts = append(opts, WithList(f.id, &list{sight: provider.Sight{Fits: i, Near: 9, At: t0}}))
		}
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	res := search(t, NewRouter(reg, br, discard, opts...), asked)
	if got := calls(fs); !slices.Equal(got, []string{"aa", "dd", "ee"}) {
		t.Errorf("asked %v", got)
	}
	for _, n := range res.NotAsked {
		if n.Reason != ReasonSharedLimit {
			t.Errorf("%+v", n)
		}
	}
	if len(res.NotAsked) != 2 {
		t.Errorf("%+v", res.NotAsked)
	}
}

// The second round has what is left of the time of the question, and a store
// that is slow in it does not hold the answer.
func TestTheSecondRoundHasLittleTime(t *testing.T) {
	names := []string{"aa", "no-bb", "no-cc", "zz"}
	stuck := func(fs []*fake) {
		fs[3].fn = func(ctx context.Context, _ provider.SearchQuery) ([]commerce.Offer, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}
	build := func() ([]*fake, *Router) {
		fs := town(names...)
		stuck(fs)
		opts := append(costly(names...), WithList("zz", &list{sight: nothing}))
		opts = append(opts, WithPolicy("zz", Policy{Timeout: time.Minute, RatePerSecond: 1, Burst: 9, FailureThreshold: 2, Cooldown: time.Minute, Asks: true}))
		return fs, router(t, opts, fs...)
	}
	synctest.Test(t, func(t *testing.T) {
		_, r := build()
		start := time.Now()
		for range 3 { // the time was ours to give, so the store gets no pause
			if res := search(t, r, asked); report(t, res, "zz").Outcome != OutcomeTimeout {
				t.Errorf("%+v", res.Sources)
			}
		}
		if d := time.Since(start); d != 3*plans[provider.Fast].again {
			t.Errorf("took %s", d)
		}
	})
	fs, r := build()
	r.plans = map[provider.Strategy]plan{provider.Fast: {merchants: 2, total: time.Second, again: time.Second}} // it is over before the second round
	res := search(t, r, asked)
	if fs[3].calls.Load() != 0 || len(res.NotAsked) != 1 || res.NotAsked[0].Reason != ReasonNothingListed {
		t.Errorf("%+v", res)
	}
}

func TestASourceThatMayNotBeKeptIsNamed(t *testing.T) {
	open := &fake{id: "open", fn: returns(offer("o1", "open"))}
	closed := &fake{id: "closed", rule: provider.DataRule{NoStore: true}, fn: fails(errors.New("asked"))}
	res := search(t, router(t, fast("open", "closed"), open, closed), provider.SearchQuery{Text: "q", Kept: true})
	if closed.calls.Load() != 0 || len(res.NotAsked) != 1 || res.NotAsked[0] != (NotAsked{ProviderID: "closed", Reason: ReasonNotKept}) {
		t.Errorf("%+v", res.NotAsked)
	}
}

// What a store did not have is not asked again for a day. It says nothing of
// another question: a store that has no "redmi 13" may have a "redmi note 13",
// and a strict search may find nothing for one word too many.
func TestAStoreThatHadNothingIsNotAskedTheSame(t *testing.T) {
	names := []string{"aa", "bb", "cc", "no-zz", "on-disk"}
	fs := town(names...)
	fs[4].fn = fails(provider.ErrNotFound)
	clock := t0
	opts := append(append(costly(names[:4]...), fast("on-disk")...), withClock(func() time.Time { return clock }))
	r := router(t, opts, fs...)
	left := func(question string, limit int) []NotAsked {
		t.Helper()
		q := about("words")
		q.Aim.Question, q.Limit = question, limit
		return search(t, r, q).NotAsked
	}
	if got := left("monitor 27", 1); len(got) != 0 {
		t.Fatalf("the first time: %+v", got)
	}
	if got := left("monitor 27", 1); len(got) != 1 {
		t.Errorf("the same: %+v", got)
	}
	if got := left("monitor 27", 5); len(got) != 0 {
		t.Errorf("it gave something else, and may have more: %+v", got)
	}
	fs[3].fn = returns()
	if got := left("monitor 27", 6); len(got) != 0 {
		t.Errorf("a longer answer may have it: %+v", got)
	}
	// Now it gave nothing at all, and has no more.
	for _, limit := range []int{5, 1, 20} {
		// "on-disk" had nothing too, and looks it up for free.
		if got := left("monitor 27", limit); len(got) != 1 || got[0].ProviderID != "no-zz" || got[0].Reason != ReasonNothingBefore || got[0].AsOf == nil || !got[0].AsOf.Equal(t0) {
			t.Errorf("limit %d: %+v", limit, got)
		}
	}
	for _, other := range []string{"monitor", "monitor 27 144hz", ""} {
		if got := left(other, 5); len(got) != 0 {
			t.Errorf("%q is another question: %+v", other, got)
		}
	}
	if got := left("", 5); len(got) != 0 {
		t.Errorf("without a question nothing is remembered: %+v", got)
	}
	clock = clock.Add(forgetAfter)
	if got := left("monitor 27", 5); len(got) != 0 {
		t.Errorf("a day later: %+v", got)
	}
}

// An offer that serves was found, whatever else is said of its title.
func TestAStoreThatServedDidNotHaveNothing(t *testing.T) {
	names := []string{"aa", "bb", "cc", "zz"}
	r := router(t, costly(names...), town(names...)...)
	q := asked
	q.Aim = &provider.Aim{Question: "q", Serves: serves, Has: func(commerce.Offer) bool { return false }}
	for range 2 {
		if got := search(t, r, q).NotAsked; len(got) != 0 {
			t.Errorf("%+v", got)
		}
	}
}

// One slow list does not take the time of the stores.
func TestListsHaveLittleTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		names := []string{"aa", "bb", "cc", "dd"}
		r := router(t, append(costly(names...), WithList("dd", slowList{}), WithList("cc", &list{sight: nothing})), town(names...)...)
		start := time.Now()
		res := search(t, r, asked)
		if d := time.Since(start); d != scoutTime || len(res.Sources) != 3 || len(res.NotAsked) != 1 || res.NotAsked[0].ProviderID != "cc" {
			t.Errorf("after %s: %+v, %+v", d, res.Sources, res.NotAsked)
		}
	})
}

type slowList struct{}

func (slowList) Scout(ctx context.Context, _ provider.SearchQuery) (provider.Sight, error) {
	<-ctx.Done()
	return provider.Sight{}, ctx.Err()
}

// A store that has a pause is not called, so it takes no place of the limit.
func TestAPausedStoreTakesNoPlace(t *testing.T) {
	names := []string{"aa", "bb", "cc", "dd"} // the last two share a limit
	fs := town(names...)
	fs[2].fn = fails(provider.ErrUnavailable)
	reg := provider.NewRegistry()
	for i, f := range fs {
		var p provider.Provider = f
		if i >= 2 {
			p = sharing{f, 1}
		}
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	r := NewRouter(reg, br, discard, append(costly(names...), WithList("cc", &list{sight: provider.Sight{Fits: 9, Near: 9, At: t0}}), WithList("dd", &list{sight: some}))...)
	for range 2 { // as many failures as give it a pause
		search(t, r, asked)
	}
	res := search(t, r, asked)
	if report(t, res, "cc").Outcome != OutcomeCircuitOpen || report(t, res, "dd").Outcome != OutcomeOK || len(res.NotAsked) != 0 {
		t.Errorf("%+v, %+v", res.Sources, res.NotAsked)
	}
}

// When there is too little, a store that had nothing an hour ago is asked again,
// and not one that just said so.
func TestAStoreThatJustSaidNoIsNotAskedTwice(t *testing.T) {
	names := []string{"aa", "no-xx", "no-yy", "no-zz"}
	fs := town(names...)
	clock := t0
	r := router(t, append(costly(names...), withClock(func() time.Time { return clock })), fs...)
	for i, x := range []struct {
		wait   time.Duration
		out    int
		called int32
	}{{0, 0, 1}, {time.Minute, 3, 1}, {repeatAfter, 0, 2}} {
		clock = clock.Add(x.wait)
		if got := search(t, r, asked).NotAsked; len(got) != x.out || fs[3].calls.Load() != x.called {
			t.Errorf("%d: %+v, asked %d times", i, got, fs[3].calls.Load())
		}
	}
}

// Only a whole answer says that there is nothing.
func TestAFailureDoesNotSayThatThereIsNothing(t *testing.T) {
	names := []string{"aa", "bb", "cc", "zz"}
	fs := town(names...)
	r := router(t, costly(names...), fs...)
	for _, err := range []error{provider.ErrUnavailable, provider.ErrRateLimited, provider.ErrPartial} {
		fs[3].fn = fails(err)
		if search(t, r, asked); len(search(t, r, asked).NotAsked) != 0 {
			t.Errorf("after %v it is not asked", err)
		}
		fs[3].fn = returns(sold("ok-zz", "zz"))
		search(t, r, asked)
	}
}

// When the limit is for few, those go first that had something more often.
func TestThePastSaysWhoGoesFirst(t *testing.T) {
	names := []string{"no-aa", "bb", "cc", "dd"}
	fs := town(names...)
	reg := provider.NewRegistry()
	for _, f := range fs {
		if err := reg.Register(sharing{f, 4}); err != nil {
			t.Fatal(err)
		}
	}
	r := NewRouter(reg, br, discard, costly(names...)...)
	search(t, r, asked)
	for _, g := range r.sources {
		g.p = sharing{g.p.(sharing).fake, 3}
	}
	if got := search(t, r, about("other")).NotAsked; len(got) != 1 || got[0].ProviderID != "no-aa" || got[0].Reason != ReasonSharedLimit {
		t.Errorf("%+v", got)
	}
}
