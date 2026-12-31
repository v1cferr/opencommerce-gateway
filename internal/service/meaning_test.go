package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

type meaning func(wanted string, titles []string) ([]resolve.Sameness, error)

func (m meaning) Compare(_ context.Context, wanted string, titles []string) ([]resolve.Sameness, error) {
	return m(wanted, titles)
}

func jar(domain, title string, minor int64, status commerce.Status) commerce.Offer {
	return titled(offer("lomadee", "lomadee:"+domain, domain, minor, status), title)
}

func TestMeaningDecidesWhichOffersAreTheProduct(t *testing.T) {
	s, _ := svc(
		jar("words.example", "Chocolate em pó Aurora 200 g", 900, commerce.StatusVerified),
		jar("other-words.example", "Achocolatado Aurora pote 200 g", 800, commerce.StatusVerified),
		jar("cookie.example", "Biscoito com chocolate em pó Aurora 200 g", 300, commerce.StatusVerified),
		jar("unclear.example", "Aurora 200 g", 200, commerce.StatusVerified),
		jar("inferred.example", "Pó de chocolate Aurora 200 g", 100, commerce.StatusInferred),
		soldOut(jar("gone.example", "Esgotado Aurora", 50, commerce.StatusVerified)),
	)
	calls := 0
	s.Meaning = meaning(func(wanted string, titles []string) ([]resolve.Sameness, error) {
		calls++
		if wanted != "chocolate em pó aurora 200 g" || slices.Contains(titles, "Esgotado Aurora") {
			t.Errorf("asked about %q: %q", wanted, titles)
		}
		out := make([]resolve.Sameness, len(titles))
		for i, title := range titles {
			switch {
			case strings.HasPrefix(title, "Biscoito"):
				out[i] = resolve.Different
			case title == "Aurora 200 g":
				out[i] = resolve.Unclear
			default:
				out[i] = resolve.Same
			}
		}
		return out, nil
	})
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "chocolate em pó aurora 200 g"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "other-words.example" || !slices.Contains(out.Pick.Uncertain, uncertainMeaning) {
		t.Fatalf("pick %+v", out.Pick)
	}
	if len(out.Alternatives) != 1 || slices.Contains(out.Alternatives[0].Uncertain, uncertainMeaning) {
		t.Errorf("alternatives %+v", out.Alternatives)
	}
	// Meaning never confirms a price.
	codes := map[string]string{}
	for _, c := range out.ToCheck {
		codes[c.Offer.Merchant.Domain] = c.Code
	}
	if codes["inferred.example"] != CheckPrice || codes["unclear.example"] != CheckProduct || out.OtherProducts != 2 {
		t.Errorf("to check %v, %d others", codes, out.OtherProducts)
	}
	if calls != 1 || out.Method != RecommendMethod+MeaningMethod || !slices.Contains(out.Caveats, CaveatMeaning) || slices.Contains(out.Caveats, CaveatRelevance) {
		t.Errorf("%d calls, %s, %q", calls, out.Method, out.Caveats)
	}
}

// Without an answer the words decide, as they do without a model, and the
// answer says so.
func TestMeaningThatFailsLeavesTheWords(t *testing.T) {
	for name, m := range map[string]meaning{
		"error":     func(string, []string) ([]resolve.Sameness, error) { return nil, errors.New("no budget") },
		"too short": func(string, []string) ([]resolve.Sameness, error) { return []resolve.Sameness{resolve.Same}, nil },
	} {
		s, _ := svc(jar("a.example", "Chocolate em pó Aurora", 900, commerce.StatusVerified), jar("b.example", "Biscoito Aurora", 300, commerce.StatusVerified))
		s.Meaning = m
		out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "chocolate em pó aurora"})
		if err != nil || out.Pick == nil || out.Pick.Offer.Merchant.Domain != "a.example" || out.Method != RecommendMethod || !slices.Contains(out.Caveats, CaveatNoMeaning) {
			t.Errorf("%s: %+v, %v", name, out, err)
		}
	}
}

// An identifier that was asked for is stronger than any opinion.
func TestMeaningDoesNotOverruleIdentifiers(t *testing.T) {
	x := jar("x.example", "Chocolate", 900, commerce.StatusVerified)
	x.VariantID = "gtin:7891234567895"
	s, _ := svc(x)
	s.Meaning = meaning(func(string, []string) ([]resolve.Sameness, error) {
		t.Error("asked although the GTIN identifies the item")
		return nil, errors.New("asked")
	})
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "chocolate", GTIN: "7891234567895"})
	if err != nil || out.Pick == nil {
		t.Errorf("%+v, %v", out, err)
	}
}

// Without a model, nothing is said about one.
func TestNoModelNoOpinion(t *testing.T) {
	x := jar("x.example", "Mouse Aurora V3 AB01-0464", 900, commerce.StatusVerified)
	mpn := commerce.Known(commerce.StatusVerified, "AB01-0464", "e1")
	x.MPN = &mpn
	s, _ := svc(x)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "mouse aurora v3 com fio", MPN: "AB01-0464"})
	if err != nil || out.Pick == nil || slices.Contains(out.Pick.Uncertain, uncertainMeaning) || out.Method != RecommendMethod {
		t.Errorf("%+v, %v", out, err)
	}
}
