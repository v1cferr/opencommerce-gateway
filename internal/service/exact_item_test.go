package service

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

func TestTitleThatDoesNotSayHowItConnects(t *testing.T) {
	for _, c := range []struct {
		query, title string
		want         relevance
	}{
		{"Exemplo Viper M3 Wired", "Mouse Gamer Exemplo Viper M3, 30.000DPI, Preto", relevanceSilent},
		{"Exemplo Viper M3 com fio", "Mouse Exemplo Viper M3 com Fio", relevanceMatch},
		{"Exemplo Viper M3 Wired", "Mouse Exemplo Viper M3 cabeado", relevanceMatch},
		{"Exemplo Viper M3 Wired", "Mouse sem Fio Exemplo Viper M3 HyperFast", relevanceOther},
		{"Exemplo Viper M3 Wired", "Mouse Exemplo Viper M2", relevanceOther},
		{"Exemplo Viper M3", "Grip Tape Exemplo Viper M3", relevanceOther},
		{"Exemplo Viper M3", "Exemplo Viper M3 Mouse Skates", relevanceOther},
		{"Exemplo Viper M3", "Mousepad Exemplo Viper M3", relevanceOther},
		{"mousepad exemplo", "Mousepad Exemplo Grande", relevanceMatch},
	} {
		title := commerce.Known(commerce.StatusVerified, c.title, "e1")
		if got := titleRelevance(c.query, &title); got != c.want {
			t.Errorf("titleRelevance(%q, %q) = %d, want %d", c.query, c.title, got, c.want)
		}
	}
}

func mouse(domain, title string, minor int64) commerce.Offer {
	return titled(offer("p", "url:https://"+domain+"/p", domain, minor, commerce.StatusVerified), title)
}

// A title that does not say whether the mouse is wired is not enough to
// recommend it; the manufacturer's part number is.
func TestPartNumberSettlesTheItem(t *testing.T) {
	s, _ := svc(
		mouse("a.example", "Mouse Exemplo Viper M3 Preto - AB01-04640100", 38999),
		mouse("b.example", "Mouse Exemplo Viper M3 Ultraleve", 19900),
	)
	in := RecommendInput{Query: "Exemplo Viper M3 Wired"}
	out, err := s.RecommendProducts(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Pick != nil || len(out.ToCheck) != 2 || !strings.Contains(out.ToCheck[0].Reason, "wired or wireless") {
		t.Fatalf("pick = %+v, to_check = %+v", out.Pick, out.ToCheck)
	}
	in.MPN = "AB01-04640100"
	if out, err = s.RecommendProducts(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "a.example" || len(out.ToCheck) != 1 {
		t.Fatalf("pick = %+v, to_check = %+v", out.Pick, out.ToCheck)
	}
	if !slices.Contains(out.Pick.Uncertain, uncertainCondition) || !slices.Contains(out.Pick.Uncertain, uncertainWarranty) {
		t.Errorf("uncertain = %q", out.Pick.Uncertain)
	}
}

// The number alone does not turn a kit or an accessory into the product.
func TestPartNumberDoesNotAdmitAccessories(t *testing.T) {
	s, _ := svc(mouse("a.example", "Skate para Mouse Exemplo Viper M3 AB01-04640100", 2900))
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "Exemplo Viper M3", MPN: "AB01-04640100"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Pick != nil || out.OtherProducts != 1 {
		t.Fatalf("pick = %+v, other = %d", out.Pick, out.OtherProducts)
	}
}

func TestNewOnlyLeavesUsedOffersOut(t *testing.T) {
	used := mouse("a.example", "Mouse Exemplo Viper M3", 18000)
	c := commerce.Known(commerce.StatusVerified, commerce.ConditionUsed, "e1")
	used.Condition = &c
	s, _ := svc(used, mouse("b.example", "Mouse Exemplo Viper M3 Usado", 17000), mouse("c.example", "Mouse Exemplo Viper M3", 38900))
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "Exemplo Viper M3", NewOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "c.example" || len(out.Alternatives)+len(out.ToCheck) != 0 {
		t.Fatalf("%+v", out)
	}
}

// Shops write "usado" in the title and leave the condition out.
func TestNewOnlyReadsTheTitle(t *testing.T) {
	stated := func(o commerce.Offer, c commerce.Condition) commerce.Offer {
		f := commerce.Known(commerce.StatusVerified, c, "e1")
		o.Condition = &f
		return o
	}
	s, _ := svc(
		mouse("a.example", "Mouse Exemplo Viper M3", 38999),
		mouse("b.example", "Mouse Exemplo Viper M3 - Usado", 19900),
		mouse("c.example", "Mouse Exemplo Viper M3 Recondicionado", 21900),
		stated(mouse("d.example", "Mouse Exemplo Viper M3 seminovo", 22900), commerce.ConditionNew),
	)
	for newOnly, want := range map[bool]int{true: 1, false: 4} {
		out, err := s.SearchProducts(context.Background(), SearchInput{Query: "Exemplo Viper M3", NewOnly: newOnly})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Offers) != want || out.Rejected != 4-want {
			t.Errorf("new only %v: %d offers, %d rejected", newOnly, len(out.Offers), out.Rejected)
		}
	}
	if out, err := s.SearchProducts(context.Background(), SearchInput{Query: "Exemplo Viper M3", MaxPrice: "1000.00"}); err != nil || len(out.Offers) != 4 {
		t.Errorf("nobody asked for a new one: %d offers, %v", len(out.Offers), err)
	}
	for title, used := range map[string]bool{
		"Mouse Exemplo Viper M3 nunca usado": false, "Mouse Exemplo Viper M3 lacrado, não é recondicionado": false, "Mouse Exemplo Viper M3 Novo": false, "Mouse Exemplo Viper M3 Gift Box": false,
		"Mouse Exemplo Viper M3 Semi-novo": true, "Mouse Exemplo Viper M3 semi novo": true, "Mouse Exemplo Viper M3 Used": true, "Mouse Exemplo Viper M3 (Open Box)": true,
	} {
		s, _ := svc(mouse("a.example", title, 38999))
		if out, err := s.SearchProducts(context.Background(), SearchInput{Query: "Exemplo Viper M3", NewOnly: true}); err != nil || out.Rejected == 1 != used {
			t.Errorf("%q: %d rejected, %v", title, out.Rejected, err)
		}
		// The recommendation reads the title in the same way.
		if out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "Exemplo Viper M3 novo"}); err != nil || (out.Pick == nil) != used {
			t.Errorf("%q: pick %v, %v", title, out.Pick, err)
		}
	}
	// A shop window is a product too.
	s, _ = svc(mouse("a.example", "Vitrine Refrigerada Exemplo", 380000))
	if out, err := s.SearchProducts(context.Background(), SearchInput{Query: "vitrine refrigerada", NewOnly: true}); err != nil || len(out.Offers) != 1 {
		t.Errorf("%+v, %v", out, err)
	}
}
