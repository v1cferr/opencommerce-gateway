package commerce

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func ev(id, provider string) Evidence {
	return Evidence{ID: id, ProviderID: provider, SourceURL: "https://loja.example/p/1", RetrievedAt: t0, Method: MethodJSONLD}
}

func validOffer() Offer {
	return Offer{
		SchemaVersion: SchemaVersion,
		ID:            "offer-1",
		VariantID:     "variant-1",
		Merchant:      Merchant{ID: "m-1", Name: "Loja Exemplo", Domain: "loja.example"},
		URL:           "https://loja.example/p/1",
		ObservedAt:    t0,
		ListPrice:     Known(StatusVerified, brl(99990), "e1"),
		PixPrice:      Known(StatusCorroborated, brl(94990), "e1", "e2"),
		Installments:  Known(StatusVerified, InstallmentPlan{Count: 10, Installment: brl(9999), Total: brl(99990), InterestFree: true}, "e1"),
		Stock:         Unknown[StockState](),
		Shipping: []ShippingQuote{{
			DestinationCEP: "01001000",
			Service:        "standard",
			Cost:           Known(StatusVerified, brl(0), "e1"),
			DeliveryDays:   Field[DayRange]{Status: StatusConflicting, Candidates: []Candidate[DayRange]{{Value: DayRange{2, 4}, Evidence: []string{"e1"}}, {Value: DayRange{5, 7}, Evidence: []string{"e2"}}}},
		}},
		Evidence: []Evidence{ev("e1", "merchant-site"), ev("e2", "price-aggregator")},
	}
}

func TestValidOffer(t *testing.T) {
	if err := validOffer().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOfferInvariants(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Offer)
		want   string
	}{
		{"unknown with value", func(o *Offer) { v := StockInStock; o.Stock.Value = &v }, "unknown must not carry a value"},
		{"verified without evidence", func(o *Offer) { o.ListPrice.Evidence = nil }, "verified needs evidence"},
		{"verified without value", func(o *Offer) { o.ListPrice.Value = nil }, "verified needs a value"},
		{"dangling evidence", func(o *Offer) { o.ListPrice.Evidence = []string{"nope"} }, `evidence "nope" is not attached`},
		{"corroborated by one provider", func(o *Offer) { o.Evidence[1].ProviderID = "merchant-site" }, "at least two providers"},
		{"conflicting with one candidate", func(o *Offer) { o.Shipping[0].DeliveryDays.Candidates = o.Shipping[0].DeliveryDays.Candidates[:1] }, "at least two candidates"},
		{"installments do not add up", func(o *Offer) { o.Installments.Value.Total = brl(90000) }, "does not add up"},
		{"foreign currency", func(o *Offer) { o.ListPrice.Value.Currency = "USD" }, "unsupported currency"},
		{"bad CEP", func(o *Offer) { o.Shipping[0].DestinationCEP = "0100100" }, "8 digits"},
		{"bad status", func(o *Offer) { o.Stock.Status = "probably" }, "not supported"},
		{"empty title", func(o *Offer) { t := Known(StatusVerified, " ", "e1"); o.Title = &t }, "title"},
		{"title without evidence", func(o *Offer) { t := Known(StatusVerified, "Fone"); o.Title = &t }, "verified needs evidence"},
		{"bad stock value", func(o *Offer) { o.Stock = Known(StatusVerified, StockState("plenty"), "e1") }, `stock state "plenty"`},
		{"inverted day range", func(o *Offer) { o.Shipping[0].DeliveryDays.Candidates[0].Value = DayRange{5, 2} }, "not a valid range"},
		{"evidence without URL", func(o *Offer) { o.Evidence[0].SourceURL = "javascript:alert(1)" }, "not an absolute http(s) URL"},
		{"duplicate evidence", func(o *Offer) { o.Evidence[1].ID = "e1" }, "duplicated"},
		{"wrong schema version", func(o *Offer) { o.SchemaVersion = "v0" }, "schema_version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := validOffer()
			tt.mutate(&o)
			err := o.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestProductValidate(t *testing.T) {
	p := Product{
		SchemaVersion: SchemaVersion, ID: "p-1", Title: "Fone Bluetooth Exemplo",
		Brand:    Known(StatusVerified, "Exemplo", "e1"),
		Variants: []Variant{{ID: "v-1", GTIN: Known(StatusVerified, "7891234567895", "e1"), MPN: Unknown[string]()}},
		Evidence: []Evidence{ev("e1", "merchant-site")},
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Variants[0].GTIN = Known(StatusVerified, "7891234567890", "e1")
	if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "not a valid GTIN") {
		t.Fatalf("bad check digit accepted: %v", err)
	}
	p.Variants = nil
	if err := p.Validate(); err == nil {
		t.Fatal("product without variants accepted")
	}
}

func TestGTINAndCEP(t *testing.T) {
	for _, g := range []string{"7891234567895", "96385074", "036000291452", "10614141000415"} {
		if !ValidGTIN(g) {
			t.Errorf("%s should be valid", g)
		}
	}
	invalid := []string{
		"7891234567890", "1234567", "789123456789a", "",
		// Placeholders and in-store codes have a correct check digit but
		// identify nothing outside one shop.
		"00000000", "000000000000", "0000000000000", "00000000000000",
		"2000000000008", "2991234567897", "200000000004", "0212345678909", "0412345678903",
		"20000004", "00000020000004", "12000000000005",
	}
	for _, g := range invalid {
		if ValidGTIN(g) {
			t.Errorf("%s should be invalid", g)
		}
	}
	if c, err := ParseCEP("01001-000"); err != nil || c != "01001000" {
		t.Errorf("ParseCEP = %q, %v", c, err)
	}
	for _, s := range []string{"01001-0000", "0100100", "abcde-fgh", "01-001-000"} {
		if _, err := ParseCEP(s); err == nil {
			t.Errorf("ParseCEP(%q) accepted", s)
		}
	}
}
