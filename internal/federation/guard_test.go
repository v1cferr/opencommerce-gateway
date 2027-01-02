package federation

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// pages is a reader of pages whose answer each test sets.
type pages struct {
	err   error
	asked int
}

func (*pages) Info() provider.Info { return provider.Info{ID: "pages"} }
func (p *pages) LookupOffer(context.Context, provider.OfferRef) (commerce.Offer, error) {
	p.asked++
	return offer("o1", "pages"), p.err
}

func host(raw string) string {
	u, _ := url.Parse(raw)
	return u.Hostname()
}

func ref(h string) provider.OfferRef { return provider.OfferRef{URL: "https://" + h + "/p/1"} }

func TestLookupRefusesAtTheLimitOfAStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pages{}
		l := NewLookup(p, Policy{Timeout: time.Second, RatePerSecond: 0.001, Burst: 2, FailureThreshold: 3, Cooldown: time.Minute}, host)
		for range 2 {
			if _, err := l.LookupOffer(t.Context(), ref("a.example")); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		_, err := l.LookupOffer(t.Context(), ref("a.example"))
		if !errors.Is(err, provider.ErrRateLimited) || !errors.Is(err, ErrNotAsked) || p.asked != 2 || time.Since(start) != 0 {
			t.Fatalf("err = %v after %d requests and %s", err, p.asked, time.Since(start))
		}
		// One store's limit is not another's.
		if _, err := l.LookupOffer(t.Context(), ref("b.example")); err != nil {
			t.Errorf("another store: %v", err)
		}
		if l.Info().ID != "pages" {
			t.Errorf("info = %+v", l.Info())
		}
	})
}

func TestLookupPausesAStoreThatFails(t *testing.T) {
	now := t0
	p := &pages{err: provider.ErrUnavailable}
	l := NewLookup(p, Policy{Timeout: time.Second, RatePerSecond: 1000, Burst: 1000, FailureThreshold: 2, Cooldown: time.Minute}, host)
	l.now = func() time.Time { return now }
	for range 2 {
		if _, err := l.LookupOffer(t.Context(), ref("a.example")); errors.Is(err, ErrNotAsked) {
			t.Fatal(err)
		}
	}
	if _, err := l.LookupOffer(t.Context(), ref("a.example")); !errors.Is(err, provider.ErrUnavailable) || !errors.Is(err, ErrNotAsked) || p.asked != 2 {
		t.Fatalf("err = %v after %d requests", err, p.asked)
	}
	p.err = nil
	if _, err := l.LookupOffer(t.Context(), ref("b.example")); err != nil {
		t.Errorf("another store: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := l.LookupOffer(t.Context(), ref("a.example")); err != nil {
		t.Errorf("after the pause: %v", err)
	}
}

// What is wrong with a page or a request says nothing about the store.
func TestAnswersDoNotPauseAStore(t *testing.T) {
	refused := errors.New("refused")
	for name, err := range map[string]error{
		"not found": provider.ErrNotFound, "their rate limit": provider.ErrRateLimited, "cancelled": context.Canceled,
		"an answer": refused, "an answer on the way": errors.Join(provider.ErrUnavailable, refused),
	} {
		p := &pages{err: err}
		l := NewLookup(p, Policy{Timeout: time.Second, RatePerSecond: 1000, Burst: 1000, FailureThreshold: 1, Cooldown: time.Minute, Answers: []error{refused}}, host)
		for range 3 {
			if _, got := l.LookupOffer(t.Context(), ref("a.example")); !errors.Is(got, err) || errors.Is(got, ErrNotAsked) {
				t.Errorf("%s: %v", name, got)
			}
		}
	}
}

// What belongs to no store is for the reader to refuse, and takes no memory.
func TestLookupOfNoStore(t *testing.T) {
	p := &pages{err: provider.ErrUnavailable}
	l := NewLookup(p, Policy{Timeout: time.Second, FailureThreshold: 1, Cooldown: time.Minute}, func(string) string { return "" })
	for range 3 {
		if _, err := l.LookupOffer(t.Context(), ref("a.example")); errors.Is(err, ErrNotAsked) {
			t.Fatal(err)
		}
	}
	if p.asked != 3 || len(l.guards) != 0 {
		t.Errorf("asked %d times, %d guards", p.asked, len(l.guards))
	}
}

type carriers struct {
	err   error
	asked int
}

func (*carriers) Info() provider.Info { return provider.Info{ID: "carriers"} }
func (c *carriers) QuoteShipping(context.Context, provider.ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	c.asked++
	return []commerce.ShippingQuote{{Service: "PAC"}}, []commerce.Evidence{{ID: "ev"}}, c.err
}

func TestQuoterKeepsThePolicy(t *testing.T) {
	c := &carriers{}
	q := NewQuoter(c, Policy{Timeout: time.Second, RatePerSecond: 0.001, Burst: 1, FailureThreshold: 1, Cooldown: time.Minute})
	quotes, ev, err := q.QuoteShipping(t.Context(), provider.ShippingRequest{})
	if err != nil || len(quotes) != 1 || len(ev) != 1 || q.Info().ID != "carriers" {
		t.Fatalf("%v %v %v", quotes, ev, err)
	}
	if _, _, err := q.QuoteShipping(t.Context(), provider.ShippingRequest{}); !errors.Is(err, provider.ErrRateLimited) || c.asked != 1 {
		t.Errorf("over the limit: %v after %d requests", err, c.asked)
	}
	c = &carriers{err: errors.New("unexpected HTTP 418")}
	q = NewQuoter(c, Policy{Timeout: time.Second, RatePerSecond: 1000, Burst: 1000, FailureThreshold: 1, Cooldown: time.Minute})
	_, _, _ = q.QuoteShipping(t.Context(), provider.ShippingRequest{})
	if _, _, err := q.QuoteShipping(t.Context(), provider.ShippingRequest{}); !errors.Is(err, provider.ErrUnavailable) || c.asked != 1 {
		t.Errorf("after a failure: %v after %d requests", err, c.asked)
	}
}
