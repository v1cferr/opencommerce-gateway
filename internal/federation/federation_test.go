package federation

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

var t0 = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func offer(id, providerID string) commerce.Offer {
	price, _ := commerce.New(19990, commerce.BRL)
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion, ID: id, VariantID: "v-1",
		Merchant:     commerce.Merchant{ID: "m-1", Name: "Loja", Domain: "loja.example"},
		URL:          "https://loja.example/p/" + id,
		ObservedAt:   t0,
		ListPrice:    commerce.Known(commerce.StatusVerified, price, "e1"),
		PixPrice:     commerce.Unknown[commerce.Money](),
		Installments: commerce.Unknown[commerce.InstallmentPlan](),
		Stock:        commerce.Unknown[commerce.StockState](),
		Evidence:     []commerce.Evidence{{ID: "e1", ProviderID: providerID, SourceURL: "https://loja.example/p/" + id, RetrievedAt: t0, Method: commerce.MethodOfficialAPI}},
	}
}

// fake is a Searcher whose behavior each test sets.
type fake struct {
	rule  provider.DataRule
	id    string
	calls atomic.Int32
	fn    func(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error)
}

func (f *fake) Info() provider.Info {
	return provider.Info{ID: f.id, Name: f.id, Kind: provider.KindOfficialAPI, Rule: f.rule}
}

func (f *fake) Search(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	f.calls.Add(1)
	return f.fn(ctx, q)
}

func returns(offers ...commerce.Offer) func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
	return func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) { return offers, nil }
}

func fails(err error) func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
	return func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) { return nil, err }
}

var (
	br      = provider.Region{Country: "BR", Locale: "pt-BR"}
	discard = slog.New(slog.DiscardHandler)
)

func router(t *testing.T, opts []Option, fakes ...*fake) *Router {
	t.Helper()
	reg := provider.NewRegistry()
	for _, f := range fakes {
		if err := reg.Register(f); err != nil {
			t.Fatal(err)
		}
	}
	return NewRouter(reg, br, slog.New(slog.DiscardHandler), opts...)
}

func fast(ids ...string) []Option {
	var o []Option
	for _, id := range ids {
		o = append(o, WithPolicy(id, Policy{Timeout: 50 * time.Millisecond, RatePerSecond: 1000, Burst: 1000, FailureThreshold: 2, Cooldown: time.Minute}))
	}
	return o
}

func report(t *testing.T, r Result, id string) SourceReport {
	t.Helper()
	for _, s := range r.Sources {
		if s.ProviderID == id {
			return s
		}
	}
	t.Fatalf("no report for %s in %+v", id, r.Sources)
	return SourceReport{}
}

func TestDegradedProvidersYieldPartialResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		healthy := &fake{id: "healthy", fn: returns(offer("o1", "healthy"), offer("o2", "healthy"))}
		slow := &fake{id: "slow", fn: func(ctx context.Context, _ provider.SearchQuery) ([]commerce.Offer, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		ignoresCtx := &fake{id: "stuck", fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
			time.Sleep(time.Second)
			return nil, nil
		}}
		broken := &fake{id: "broken", fn: fails(provider.ErrUnavailable)}
		panics := &fake{id: "panics", fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) { panic("boom") }}
		limited := &fake{id: "limited", fn: fails(provider.ErrRateLimited)}
		empty := &fake{id: "empty", fn: fails(provider.ErrNotFound)}

		r := router(t, fast("healthy", "slow", "stuck", "broken", "panics", "limited", "empty"),
			healthy, slow, ignoresCtx, broken, panics, limited, empty)

		start := time.Now()
		res, err := r.Search(context.Background(), provider.SearchQuery{Text: "fone bluetooth"})
		if err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("a stuck provider held the search for %s", elapsed)
		}
		if len(res.Offers) != 2 || !res.Partial {
			t.Fatalf("offers=%d partial=%v", len(res.Offers), res.Partial)
		}
		want := map[string]Outcome{
			"healthy": OutcomeOK, "slow": OutcomeTimeout, "stuck": OutcomeTimeout, "broken": OutcomeError,
			"panics": OutcomeError, "limited": OutcomeRateLimited, "empty": OutcomeOK,
		}
		for id, outcome := range want {
			if got := report(t, res, id).Outcome; got != outcome {
				t.Errorf("%s: outcome %s, want %s", id, got, outcome)
			}
		}
		for i := 1; i < len(res.Sources); i++ {
			if res.Sources[i-1].ProviderID > res.Sources[i].ProviderID {
				t.Fatal("sources are not sorted by provider")
			}
		}
		// Every offer that reaches the caller carries its source URL and time.
		for _, o := range res.Offers {
			if len(o.Evidence) == 0 || o.Evidence[0].SourceURL == "" || o.Evidence[0].RetrievedAt.IsZero() {
				t.Fatalf("offer %s lacks provenance", o.ID)
			}
		}
		time.Sleep(time.Second) // for the stuck one to end
	})
}

func TestCircuitOpensAndRecovers(t *testing.T) {
	now := t0
	var healthy atomic.Bool
	flaky := &fake{id: "flaky", fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
		if healthy.Load() {
			return []commerce.Offer{offer("o1", "flaky")}, nil
		}
		return nil, provider.ErrUnavailable
	}}
	r := router(t, append(fast("flaky"), withClock(func() time.Time { return now })), flaky)
	q := provider.SearchQuery{Text: "geladeira"}

	for range 2 { // threshold is 2
		res, _ := r.Search(context.Background(), q)
		if report(t, res, "flaky").Outcome != OutcomeError {
			t.Fatal("expected an error before the circuit opens")
		}
	}
	res, _ := r.Search(context.Background(), q)
	if report(t, res, "flaky").Outcome != OutcomeCircuitOpen || flaky.calls.Load() != 2 {
		t.Fatalf("circuit should be open and skip the call (calls=%d)", flaky.calls.Load())
	}

	healthy.Store(true)
	now = now.Add(2 * time.Minute) // past the cooldown: one trial call
	res, _ = r.Search(context.Background(), q)
	if report(t, res, "flaky").Outcome != OutcomeOK {
		t.Fatalf("trial call should succeed and close the circuit: %+v", res.Sources)
	}
	res, _ = r.Search(context.Background(), q)
	if report(t, res, "flaky").Outcome != OutcomeOK {
		t.Fatal("circuit should stay closed after recovery")
	}
}

func TestLocalRateLimitDoesNotQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fake{id: "strict", fn: returns()}
		r := router(t, []Option{WithPolicy("strict", Policy{Timeout: time.Second, RatePerSecond: 10.0 / 60, Burst: 1, FailureThreshold: 3, Cooldown: time.Minute})}, p)
		q := provider.SearchQuery{Text: "tv"}
		if res, _ := r.Search(context.Background(), q); report(t, res, "strict").Outcome != OutcomeOK {
			t.Fatal("first call within the burst")
		}
		start := time.Now()
		res, _ := r.Search(context.Background(), q)
		if report(t, res, "strict").Outcome != OutcomeRateLimited || time.Since(start) != 0 {
			t.Fatalf("second call should be refused immediately: %+v", res.Sources)
		}
		if p.calls.Load() != 1 {
			t.Fatalf("provider called %d times, want 1", p.calls.Load())
		}
	})
}

func TestInvalidOffersAreDropped(t *testing.T) {
	bad := offer("bad", "solo")
	bad.Evidence = nil // no source URL or timestamp
	p := &fake{id: "solo", fn: returns(offer("good", "solo"), bad)}
	res, _ := router(t, fast("solo"), p).Search(context.Background(), provider.SearchQuery{Text: "x"})
	rep := report(t, res, "solo")
	if len(res.Offers) != 1 || rep.Offers != 1 || rep.Rejected != 1 {
		t.Fatalf("offers=%d report=%+v", len(res.Offers), rep)
	}
}

func TestRegionDefaultsAndValidation(t *testing.T) {
	var seen provider.SearchQuery
	p := &fake{id: "solo", fn: func(_ context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
		seen = q
		return nil, nil
	}}
	r := router(t, fast("solo"), p)
	if _, err := r.Search(context.Background(), provider.SearchQuery{Text: "x", CEP: "01001000"}); err != nil {
		t.Fatal(err)
	}
	if seen.Region != br || seen.CEP != "01001000" {
		t.Fatalf("query passed as %+v", seen)
	}
	if _, err := r.Search(context.Background(), provider.SearchQuery{Text: "x", CEP: "123"}); err == nil {
		t.Fatal("invalid CEP accepted")
	}
	if _, err := r.Search(context.Background(), provider.SearchQuery{}); err == nil {
		t.Fatal("empty query accepted")
	}
}

func TestCallerCancellation(t *testing.T) {
	p := &fake{id: "solo", fn: func(ctx context.Context, _ provider.SearchQuery) ([]commerce.Offer, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := router(t, fast("solo"), p).Search(ctx, provider.SearchQuery{Text: "x"})
	if err != nil || report(t, res, "solo").Outcome != OutcomeError || !res.Partial {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// A trial call that proves nothing must not keep the circuit open forever.
func TestInconclusiveTrialIsReleased(t *testing.T) {
	for name, trial := range map[string]error{"rate limited": provider.ErrRateLimited, "cancelled": context.Canceled} {
		t.Run(name, func(t *testing.T) {
			now, answer := t0, provider.ErrUnavailable
			p := &fake{id: "flaky", fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) { return nil, answer }}
			r := router(t, append(fast("flaky"), withClock(func() time.Time { return now })), p)
			search := func() Outcome {
				res, _ := r.Search(context.Background(), provider.SearchQuery{Text: "tv"})
				return report(t, res, "flaky").Outcome
			}
			search()
			search() // the circuit opens
			now, answer = now.Add(2*time.Minute), trial
			search()
			answer = nil
			if got := search(); got != OutcomeOK {
				t.Fatalf("outcome after an inconclusive trial = %s, want ok", got)
			}
		})
	}
	t.Run("refused by the local limiter", func(t *testing.T) {
		now := t0
		p := &fake{id: "flaky", fn: fails(provider.ErrUnavailable)}
		pol := Policy{Timeout: time.Second, RatePerSecond: 0.0001, Burst: 1, FailureThreshold: 1, Cooldown: time.Minute}
		r := router(t, []Option{WithPolicy("flaky", pol), withClock(func() time.Time { return now })}, p)
		want := []Outcome{OutcomeError, OutcomeRateLimited, OutcomeRateLimited}
		for i, w := range want {
			res, _ := r.Search(context.Background(), provider.SearchQuery{Text: "tv"})
			if got := report(t, res, "flaky").Outcome; got != w {
				t.Fatalf("call %d: outcome %s, want %s", i, got, w)
			}
			now = now.Add(2 * time.Minute)
		}
	})
}

// The search text is never logged, and clients never see internal details.
func TestProviderErrorsLeakNothing(t *testing.T) {
	cause := &url.Error{Op: "Get", URL: "https://api.example/products?search=teste+sigiloso", Err: &net.DNSError{Err: "no such host", Name: "api.example", Server: "10.1.2.3:53"}}
	var logs strings.Builder
	reg := provider.NewRegistry()
	if err := reg.Register(&fake{id: "down", fn: fails(errors.Join(provider.ErrUnavailable, cause))}); err != nil {
		t.Fatal(err)
	}
	r := NewRouter(reg, br, slog.New(slog.NewTextHandler(&logs, nil)), fast("down")...)
	res, _ := r.Search(context.Background(), provider.SearchQuery{Text: "teste sigiloso"})
	if msg := report(t, res, "down").Error; msg == "" || strings.Contains(msg, "10.1.2.3") || strings.Contains(msg, "sigiloso") {
		t.Errorf("client sees %q", msg)
	}
	if got := logs.String(); strings.Contains(got, "sigiloso") || !strings.Contains(got, "10.1.2.3") {
		t.Errorf("the log must keep the cause without the query: %s", got)
	}
	echo := &url.Error{Op: "Get", URL: "https://api.example/", Err: errors.New(`failed to parse Location header "http://[x?search=teste+sigiloso"`)}
	if got := withoutURL(echo).Error(); strings.Contains(got, "sigiloso") {
		t.Errorf("an echoed query would be logged: %s", got)
	}
}

// A provider may have read only some of its pages: what it has is given, and
// the answer says that it is not whole.
func TestPartOfAnAnswer(t *testing.T) {
	r := router(t, fast("half"), &fake{id: "half", fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
		return []commerce.Offer{offer("half:1", "half")}, errors.Join(provider.ErrPartial, provider.ErrRateLimited)
	}})
	for range 5 { // and it is not a failure that opens the circuit
		res, err := r.Search(context.Background(), provider.SearchQuery{Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		if rep := report(t, res, "half"); !res.Partial || len(res.Offers) != 1 || rep.Outcome != OutcomePartial || rep.Offers != 1 {
			t.Fatalf("result = %+v", res)
		}
	}
}

// Pages left unread are no failure, and are not hidden either.
func TestSaysHowManyPagesWereNotRead(t *testing.T) {
	for name, c := range map[string]struct {
		err     error
		outcome Outcome
	}{
		"alone":               {provider.Unread(7), OutcomeOK},
		"with a page missing": {errors.Join(provider.ErrPartial, provider.Unread(7)), OutcomePartial},
	} {
		r := router(t, fast("some"), &fake{id: "some", fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
			return []commerce.Offer{offer("some:1", "some")}, c.err
		}})
		for range 5 { // and never opens the circuit
			res, err := r.Search(context.Background(), provider.SearchQuery{Text: "x"})
			if rep := report(t, res, "some"); err != nil || rep.Outcome != c.outcome || rep.Unread != 7 || len(res.Offers) != 1 || res.Partial != (c.outcome != OutcomeOK) {
				t.Errorf("%s: %+v, %v", name, res, err)
			}
		}
	}
}

// A watch keeps what it finds, so it asks no source that forbids that.
func TestASourceThatMayNotBeKeptIsNotAskedForWatches(t *testing.T) {
	asked := 0
	secret := &fake{id: "no-copy", rule: provider.DataRule{NoStore: true}, fn: func(context.Context, provider.SearchQuery) ([]commerce.Offer, error) {
		asked++
		return nil, provider.ErrNotFound
	}}
	r := router(t, fast("no-copy", "open"), secret, &fake{id: "open", fn: returns(offer("o1", "open"))})
	res, err := r.Search(t.Context(), provider.SearchQuery{Text: "x", Kept: true})
	if err != nil || asked != 0 || len(res.Offers) != 1 || len(res.Sources) != 1 || res.Partial {
		t.Errorf("for a watch: asked %d, %+v, %v", asked, res, err)
	}
	if res, err = r.Search(t.Context(), provider.SearchQuery{Text: "x"}); err != nil || asked != 1 || len(res.Sources) != 2 {
		t.Errorf("for a person: asked %d, %+v, %v", asked, res, err)
	}
}
