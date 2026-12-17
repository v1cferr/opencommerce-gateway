package resolve

import (
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

func TestCheck(t *testing.T) {
	limit := brl(35000)
	c := Constraints{MaxPrice: &limit, InStock: true, GTIN: "7891234567895"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	conflict := func(a, b int64) commerce.Field[commerce.Money] {
		return commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
			{Value: brl(a), Evidence: []string{"e1"}}, {Value: brl(b), Evidence: []string{"e1"}},
		}}
	}
	inStock := commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	cases := []struct {
		name string
		edit func(*commerce.Offer)
		want Verdict
	}{
		{"all verified", func(o *commerce.Offer) {}, Match},
		{"price over max", func(o *commerce.Offer) { o.ListPrice = price(commerce.StatusVerified, 36000) }, Reject},
		{"price inferred", func(o *commerce.Offer) { o.ListPrice = price(commerce.StatusInferred, 100) }, Unverified},
		{"price stale but cheap", func(o *commerce.Offer) { o.ListPrice = price(commerce.StatusStale, 100) }, Unverified},
		{"price unknown", func(o *commerce.Offer) { o.ListPrice = commerce.Unknown[commerce.Money]() }, Unverified},
		{"conflict both under", func(o *commerce.Offer) { o.ListPrice = conflict(30000, 34000) }, Match},
		{"conflict straddles max", func(o *commerce.Offer) { o.ListPrice = conflict(30000, 40000) }, Unverified},
		{"conflict both over", func(o *commerce.Offer) { o.ListPrice = conflict(36000, 40000) }, Reject},
		{"out of stock", func(o *commerce.Offer) {
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
		}, Reject},
		{"preorder is not in stock", func(o *commerce.Offer) {
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockPreorder, "e1")
		}, Reject},
		{"stock stale", func(o *commerce.Offer) { o.Stock = commerce.Known(commerce.StatusStale, commerce.StockInStock, "e1") }, Unverified},
		{"no gtin stated", func(o *commerce.Offer) { o.VariantID = "lomadee:opt-1" }, Unverified},
		{"other item", func(o *commerce.Offer) { o.VariantID = "gtin:7891234567888" }, Reject},
		{"gtin-14 form matches", func(o *commerce.Offer) { o.VariantID = "gtin:07891234567895" }, Match},
		{"reject outranks unverified", func(o *commerce.Offer) {
			o.ListPrice = commerce.Unknown[commerce.Money]()
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
		}, Reject},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := offer("lomadee", "gtin:7891234567895", now)
			o.ListPrice = price(commerce.StatusCorroborated, 34990)
			o.Evidence = append(o.Evidence, commerce.Evidence{ID: "e2", ProviderID: "jsonld-verifier", SourceURL: "https://loja.example/p/fone", RetrievedAt: now, Method: commerce.MethodJSONLD})
			o.ListPrice.Evidence = []string{"e1", "e2"}
			o.Stock = inStock
			tc.edit(&o)
			a := Check(o, c)
			if a.Verdict != tc.want {
				t.Fatalf("verdict %s, want %s (%v)", a.Verdict, tc.want, a.Reasons)
			}
			if tc.want != Match && len(a.Reasons) == 0 {
				t.Error("a non-match must say why")
			}
		})
	}
	if Check(offer("lomadee", "x", now), Constraints{}).Verdict != Match {
		t.Error("no constraints must match")
	}
}

func TestConstraintsValidate(t *testing.T) {
	if (Constraints{GTIN: "7891234567890"}).Validate() == nil {
		t.Error("bad check digit accepted")
	}
	usd := commerce.Money{AmountMinor: 1, Currency: "USD"}
	if (Constraints{MaxPrice: &usd}).Validate() == nil {
		t.Error("unsupported currency accepted")
	}
}

// Property: Check returns Match only if every constrained field is
// verified or corroborated (or a conflict whose candidates all satisfy).
func TestNoUnverifiedClaimIsTreatedAsVerified(t *testing.T) {
	statuses := []commerce.Status{commerce.StatusVerified, commerce.StatusCorroborated, commerce.StatusInferred, commerce.StatusStale, commerce.StatusUnknown}
	limit := brl(35000)
	for _, ps := range statuses {
		for _, ss := range statuses {
			o := offer("lomadee", "gtin:7891234567895", now)
			if ps != commerce.StatusUnknown {
				o.ListPrice = price(ps, 100)
			}
			if ss != commerce.StatusUnknown {
				o.Stock = commerce.Known(ss, commerce.StockInStock, "e1")
			}
			got := Check(o, Constraints{MaxPrice: &limit, InStock: true}).Verdict
			trusted := func(s commerce.Status) bool {
				return s == commerce.StatusVerified || s == commerce.StatusCorroborated
			}
			if got == Match && (!trusted(ps) || !trusted(ss)) {
				t.Errorf("price %s, stock %s: matched on unverified data", ps, ss)
			}
			if got != Match && trusted(ps) && trusted(ss) {
				t.Errorf("price %s, stock %s: verified data not matched (%s)", ps, ss, got)
			}
		}
	}
}
