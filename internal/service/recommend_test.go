package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
)

// market is a synthetic search result shaped like a refurbished-laptop
// search: one item at two merchants, a cheaper Pix price elsewhere, and
// cheap offers whose stock or price is not confirmed.
func market() []commerce.Offer {
	x1 := offer("lomadee", "gtin:7891234567895", "a.example", 219900, commerce.StatusVerified)
	x2 := offer("lomadee", "gtin:7891234567895", "b.example", 209900, commerce.StatusVerified)
	noStock := offer("lomadee", "gtin:7891234567888", "c.example", 189900, commerce.StatusVerified)
	noStock.Stock = commerce.Unknown[commerce.StockState]()
	noGTIN := offer("lomadee", "lomadee:opt-7", "d.example", 239900, commerce.StatusVerified)
	inferred := offer("lomadee", "gtin:7896543210982", "e.example", 150000, commerce.StatusInferred)
	pix := offer("lomadee", "gtin:7890000000013", "f.example", 229900, commerce.StatusVerified)
	pix.PixPrice = commerce.Known(commerce.StatusVerified, brl(199900), "e1")
	return []commerce.Offer{x1, x2, noStock, noGTIN, inferred, pix}
}

func ids(cs []Choice) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Offer.Merchant.Domain)
	}
	return out
}

func TestRecommendPicksLowestConfirmedPrice(t *testing.T) {
	s, _ := svc(market()...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if err != nil {
		t.Fatal(err)
	}
	// The Pix price (R$1999) beats every confirmed list price.
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "f.example" || out.Pick.PriceKind != "pix" || out.Pick.Price != brl(199900) {
		t.Fatalf("pick = %+v", out.Pick)
	}
	// Same item at two merchants is one choice, represented by the cheaper.
	if got := ids(out.Alternatives); !slices.Equal(got, []string{"b.example", "d.example"}) {
		t.Fatalf("alternatives = %v", got)
	}
	x := out.Alternatives[0]
	if x.Product != "gtin:07891234567895" || x.OtherMerchants != 1 || *x.NextPrice != brl(219900) {
		t.Errorf("grouped choice = %+v", x)
	}
	// Cheaper but unconfirmed offers are only to check, cheapest first.
	var check []string
	for _, c := range out.ToCheck {
		check = append(check, c.Offer.Merchant.Domain)
	}
	if !slices.Equal(check, []string{"e.example", "c.example"}) {
		t.Errorf("to_check = %v", check)
	}
	if out.Method != RecommendMethod || !slices.Contains(out.Caveats, CaveatPriceOnly) || out.Notice == "" {
		t.Errorf("method/caveats = %s %v", out.Method, out.Caveats)
	}
}

func TestRecommendIsDeterministic(t *testing.T) {
	offers := market()
	s, _ := svc(offers...)
	first, _ := s.RecommendProducts(context.Background(), RecommendInput{Query: "t480"})
	slices.Reverse(offers)
	s, _ = svc(offers...)
	second, _ := s.RecommendProducts(context.Background(), RecommendInput{Query: "t480"})
	if first.Pick.Offer.ID != second.Pick.Offer.ID || !slices.Equal(ids(first.Alternatives), ids(second.Alternatives)) {
		t.Errorf("order of provider results changed the answer: %v vs %v", ids(first.Alternatives), ids(second.Alternatives))
	}
}

func TestRecommendBudgetAndLimits(t *testing.T) {
	s, _ := svc(market()...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "t480", MaxPrice: "2100.00", Alternatives: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Over budget: the R$2199 and R$2399 offers; the Pix offer's list
	// price (R$2299) is over budget too, so it is ruled out.
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "b.example" || len(out.Alternatives) != 0 || out.Rejected == 0 {
		t.Fatalf("pick %+v alternatives %v rejected %d", out.Pick, ids(out.Alternatives), out.Rejected)
	}
	if len(out.ToCheck) > 1 {
		t.Errorf("to_check not limited: %d", len(out.ToCheck))
	}
	for _, n := range []int{-1, MaxAlternatives + 1} {
		if _, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "t480", Alternatives: n}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("alternatives %d: %v", n, err)
		}
	}
}

func TestRecommendWithNothingConfirmed(t *testing.T) {
	s, _ := svc()
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "t480"})
	if err != nil || out.Pick != nil || !slices.Contains(out.Caveats, CaveatNoSources) {
		t.Fatalf("no sources: %+v %v", out, err)
	}
	only := offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusInferred)
	s, f := svc(only)
	f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK}}
	out, _ = s.RecommendProducts(context.Background(), RecommendInput{Query: "t480"})
	if out.Pick != nil || !slices.Contains(out.Caveats, CaveatNoConfirmed) || len(out.ToCheck) != 1 {
		t.Fatalf("nothing confirmed: %+v", out)
	}
}

func TestRecommendCleansTitles(t *testing.T) {
	o := offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified)
	title := commerce.Known(commerce.StatusVerified, "ThinkPad\u202e T480\x07", "e1")
	o.Title = &title
	s, _ := svc(o)
	out, _ := s.RecommendProducts(context.Background(), RecommendInput{Query: "t480"})
	if got := *out.Pick.Offer.Title.Value; got != "ThinkPad T480" {
		t.Errorf("title = %q", got)
	}
}
