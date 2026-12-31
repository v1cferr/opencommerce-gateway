package resolve

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func brl(minor int64) commerce.Money {
	m, err := commerce.New(minor, commerce.BRL)
	if err != nil {
		panic(err)
	}
	return m
}

// offer builds a valid single-provider offer; edit fields after.
func offer(provider, variant string, observed time.Time) commerce.Offer {
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion,
		ID:            provider + ":" + variant,
		VariantID:     variant,
		Merchant:      commerce.Merchant{ID: "loja.example", Name: "Loja Exemplo", Domain: "loja.example"},
		URL:           "https://www.loja.example/p/fone?utm_source=" + provider,
		ObservedAt:    observed,
		ListPrice:     commerce.Unknown[commerce.Money](),
		PixPrice:      commerce.Unknown[commerce.Money](),
		Installments:  commerce.Unknown[commerce.InstallmentPlan](),
		Stock:         commerce.Unknown[commerce.StockState](),
		Evidence: []commerce.Evidence{{
			ID: "e1", ProviderID: provider, SourceURL: "https://loja.example/p/fone",
			RetrievedAt: observed, Method: commerce.MethodOfficialAPI,
		}},
	}
}

func price(status commerce.Status, minor int64) commerce.Field[commerce.Money] {
	return commerce.Known(status, brl(minor), "e1")
}

// valid checks the domain rules and the published v1 schema.
func valid(t *testing.T, o commerce.Offer) {
	t.Helper()
	if err := o.Validate(); err != nil {
		t.Fatalf("invalid offer: %v", err)
	}
	schema, err := api.CompileV1(api.Offer)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(o)
	var doc any
	_ = json.Unmarshal(raw, &doc)
	if err := schema.Validate(doc); err != nil {
		t.Fatalf("schema: %v\n%s", err, raw)
	}
}

func one(t *testing.T, offers ...commerce.Offer) commerce.Offer {
	t.Helper()
	got := Merge(offers)
	if len(got) != 1 {
		t.Fatalf("got %d offers, want 1 merged", len(got))
	}
	valid(t, got[0])
	return got[0]
}

// --- variants ---

func TestVariantsMergeOnlyOnCertainIdentity(t *testing.T) {
	ean13 := offer("lomadee", "gtin:7891234567895", now)
	gtin14 := offer("jsonld-verifier", "gtin:07891234567895", now)
	if m := one(t, ean13, gtin14); m.VariantID != "gtin:07891234567895" {
		t.Errorf("EAN-13 and GTIN-14 of one item must merge: %s", m.VariantID)
	}

	black := offer("lomadee", "gtin:7891234567895", now)
	white := offer("lomadee", "gtin:7891234567888", now) // valid, different item
	if got := Merge([]commerce.Offer{black, white}); len(got) != 2 {
		t.Errorf("two colors merged into one: %d offers", len(got))
	}

	other := offer("lomadee", "gtin:7891234567895", now)
	other.Merchant = commerce.Merchant{ID: "outra.example", Name: "Outra", Domain: "outra.example"}
	if got := Merge([]commerce.Offer{black, other}); len(got) != 2 {
		t.Error("two merchants selling one item are two offers")
	}

	// Without GTIN, the same page with different provider variant IDs stays
	// apart: a missed merge is safer than a fabricated corroboration.
	a := offer("lomadee", "lomadee:opt-1", now)
	b := offer("jsonld-verifier", "url:https://loja.example/p/fone", now)
	if got := Merge([]commerce.Offer{a, b}); len(got) != 2 {
		t.Error("offers without a shared identity were merged")
	}
	// Invalid check digit is not an identity.
	bad1 := offer("lomadee", "gtin:7891234567890", now)
	bad2 := offer("jsonld-verifier", "gtin:7891234567890", now)
	bad2.URL = "https://loja.example/p/outro"
	if got := Merge([]commerce.Offer{bad1, bad2}); len(got) != 2 {
		t.Error("an invalid GTIN was trusted as identity")
	}
}

// --- conflicting sources and corroboration ---

func TestAgreementCorroboratesAndDisagreementConflicts(t *testing.T) {
	a := offer("lomadee", "gtin:7891234567895", now)
	b := offer("jsonld-verifier", "gtin:7891234567895", now)
	a.ListPrice, b.ListPrice = price(commerce.StatusVerified, 34990), price(commerce.StatusVerified, 34990)
	a.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	b.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
	m := one(t, a, b)
	if m.ListPrice.Status != commerce.StatusCorroborated || len(m.ListPrice.Evidence) != 2 {
		t.Errorf("price = %+v", m.ListPrice)
	}
	if m.Stock.Status != commerce.StatusConflicting || len(m.Stock.Candidates) != 2 {
		t.Errorf("stock = %+v", m.Stock)
	}
	if m.Stock.Value != nil {
		t.Error("a conflict must not pick a value")
	}
}

func TestSameProviderTwiceIsNotCorroboration(t *testing.T) {
	a := offer("lomadee", "gtin:7891234567895", now)
	b := offer("lomadee", "gtin:7891234567895", now)
	a.ListPrice, b.ListPrice = price(commerce.StatusVerified, 100), price(commerce.StatusVerified, 100)
	if m := one(t, a, b); m.ListPrice.Status != commerce.StatusVerified {
		t.Errorf("one provider repeated became %s", m.ListPrice.Status)
	}
}

func TestInferredNeverBecomesVerified(t *testing.T) {
	a := offer("lomadee", "gtin:7891234567895", now)
	b := offer("jsonld-verifier", "gtin:7891234567895", now)
	a.ListPrice, b.ListPrice = price(commerce.StatusInferred, 100), price(commerce.StatusInferred, 100)
	if m := one(t, a, b); m.ListPrice.Status != commerce.StatusInferred {
		t.Errorf("two estimates became %s", m.ListPrice.Status)
	}
}

func TestExistingConflictIsKept(t *testing.T) {
	a := offer("jsonld-verifier", "gtin:7891234567895", now)
	a.ListPrice = commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
		{Value: brl(100), Evidence: []string{"e1"}}, {Value: brl(120), Evidence: []string{"e1"}},
	}}
	b := offer("lomadee", "gtin:7891234567895", now)
	b.ListPrice = price(commerce.StatusVerified, 100)
	m := one(t, a, b)
	if m.ListPrice.Status != commerce.StatusConflicting || len(m.ListPrice.Candidates) != 2 {
		t.Fatalf("price = %+v", m.ListPrice)
	}
	if len(m.ListPrice.Candidates[0].Evidence) != 2 {
		t.Errorf("both sources for R$1.00 must be cited: %+v", m.ListPrice.Candidates[0])
	}
}

// --- Pix and installments ---

func TestPixAndInstallments(t *testing.T) {
	plan := func(total int64) commerce.InstallmentPlan {
		return commerce.InstallmentPlan{Count: 10, Installment: brl(total / 10), Total: brl(total), InterestFree: true}
	}
	a := offer("lomadee", "gtin:7891234567895", now)
	b := offer("jsonld-verifier", "gtin:7891234567895", now)
	a.PixPrice = price(commerce.StatusVerified, 31491)
	b.PixPrice = price(commerce.StatusVerified, 31491)
	a.Installments = commerce.Known(commerce.StatusVerified, plan(34990), "e1")
	b.Installments = commerce.Known(commerce.StatusVerified, plan(36990), "e1")
	m := one(t, a, b)
	if m.PixPrice.Status != commerce.StatusCorroborated {
		t.Errorf("pix = %+v", m.PixPrice)
	}
	if m.Installments.Status != commerce.StatusConflicting {
		t.Errorf("installments = %+v", m.Installments)
	}

	// Only one source states Pix: verified, not corroborated.
	c := offer("lomadee", "gtin:7891234567895", now)
	d := offer("jsonld-verifier", "gtin:7891234567895", now)
	c.PixPrice = price(commerce.StatusVerified, 31491)
	if m := one(t, c, d); m.PixPrice.Status != commerce.StatusVerified || m.Installments.Status != commerce.StatusUnknown {
		t.Errorf("pix %+v installments %+v", m.PixPrice, m.Installments)
	}
}

// --- stale offers ---

func TestFreshenAndStaleVersusFresh(t *testing.T) {
	old := offer("lomadee", "gtin:7891234567895", now.Add(-48*time.Hour))
	old.ListPrice = price(commerce.StatusVerified, 39990)
	old.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	old = Freshen(old, now, DefaultTTL)
	valid(t, old)
	if old.ListPrice.Status != commerce.StatusStale || old.Stock.Status != commerce.StatusStale || old.ListPrice.Value == nil {
		t.Fatalf("old offer not marked stale with its value kept: %+v %+v", old.ListPrice, old.Stock)
	}

	recent := offer("lomadee", "gtin:7891234567895", now.Add(-8*time.Hour))
	recent.ListPrice = price(commerce.StatusVerified, 39990)
	recent.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	recent = Freshen(recent, now, DefaultTTL)
	if recent.ListPrice.Status != commerce.StatusVerified || recent.Stock.Status != commerce.StatusStale {
		t.Errorf("8h: price %s (want verified), stock %s (want stale)", recent.ListPrice.Status, recent.Stock.Status)
	}

	// A fresh price and last week's different price are not a conflict.
	fresh := offer("jsonld-verifier", "gtin:7891234567895", now)
	fresh.ListPrice = price(commerce.StatusVerified, 34990)
	m := one(t, old, fresh)
	if m.ListPrice.Status != commerce.StatusVerified || *m.ListPrice.Value != brl(34990) {
		t.Errorf("fresh value should win over stale: %+v", m.ListPrice)
	}
	if !m.ObservedAt.Equal(now) {
		t.Errorf("observed_at = %s, want the newest", m.ObservedAt)
	}
}

// --- unknown shipping ---

func TestShipping(t *testing.T) {
	a := offer("lomadee", "gtin:7891234567895", now.Add(-30*time.Hour))
	a.Shipping = []commerce.ShippingQuote{{
		DestinationCEP: "20040002", Service: "Correios PAC",
		Cost:         commerce.Known(commerce.StatusInferred, brl(3510), "e1"),
		DeliveryDays: commerce.Unknown[commerce.DayRange](),
	}}
	b := offer("jsonld-verifier", "gtin:7891234567895", now)
	m := one(t, a, b)
	if len(m.Shipping) != 1 || m.Shipping[0].DeliveryDays.Status != commerce.StatusUnknown {
		t.Fatalf("shipping = %+v", m.Shipping)
	}
	if m.Shipping[0].Cost.Evidence[0] != "m0-e1" {
		t.Errorf("shipping evidence not re-keyed: %+v", m.Shipping[0].Cost)
	}
	f := Freshen(a, now, DefaultTTL)
	if f.Shipping[0].Cost.Status != commerce.StatusStale || a.Shipping[0].Cost.Status != commerce.StatusInferred {
		t.Error("Freshen must mark old quotes stale without mutating its input")
	}
	none := offer("lomadee", "gtin:7891234567895", now)
	if Freshen(none, now, DefaultTTL).Shipping != nil {
		t.Error("an offer without quotes must keep shipping unknown (absent)")
	}
}

func TestSingleOffersPassThroughAndOrderIsStable(t *testing.T) {
	a := offer("lomadee", "gtin:7891234567895", now)
	b := offer("lomadee", "gtin:7891234567888", now)
	c := offer("jsonld-verifier", "gtin:7891234567895", now)
	got := Merge([]commerce.Offer{a, b, c})
	if len(got) != 2 || got[0].VariantID != "gtin:07891234567895" || got[1].ID != b.ID {
		t.Fatalf("got %+v", got)
	}
}

func TestCanonicalURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://WWW.Loja.example/p/fone/?utm=x#top": "loja.example/p/fone",
		"https://loja.example/p/fone":                "loja.example/p/fone",
		"nope":                                       "nope",
	} {
		if got := CanonicalURL(in); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestMergeKeepsOneTitle(t *testing.T) {
	a := offer("lomadee", "gtin:7891234567895", now)
	b := offer("jsonld-verifier", "gtin:7891234567895", now)
	stale := commerce.Known(commerce.StatusStale, "Fone antigo", "e1")
	fresh := commerce.Known(commerce.StatusVerified, "Fone Exemplo", "e1")
	a.Title, b.Title = &stale, &fresh
	m := one(t, a, b)
	if m.Title == nil || *m.Title.Value != "Fone Exemplo" || m.Title.Evidence[0] != "m1-e1" {
		t.Errorf("title = %+v, want the verified one with re-keyed evidence", m.Title)
	}
	if err := m.Validate(); err != nil {
		t.Error(err)
	}
}

// --- marketplaces ---

func soldBy(name string, o commerce.Offer, minor int64) commerce.Offer {
	o.Merchant.Name = name
	o.ListPrice = price(commerce.StatusVerified, minor)
	return o
}

func TestMarketplaceSellersStayApart(t *testing.T) {
	const item = "gtin:7891234567895"
	a := soldBy("Vendedor A", offer("lomadee", item, now), 10000)
	b := soldBy("Vendedor B", offer("lomadee", item, now), 12000)
	page := soldBy("loja.example", offer("jsonld-verifier", item, now), 10000) // names no seller

	got := Merge([]commerce.Offer{a, b, page})
	if len(got) != 3 {
		t.Fatalf("got %d offers, want both sellers and the unattributed page: %+v", len(got), got)
	}
	for _, o := range got {
		if o.ListPrice.Status != commerce.StatusVerified {
			t.Errorf("%s: sellers' prices were mixed: %+v", o.Merchant.Name, o.ListPrice)
		}
	}

	// With one named seller there is nothing to confuse it with.
	m := one(t, page, a)
	if m.ListPrice.Status != commerce.StatusCorroborated || m.Merchant.Name != "Vendedor A" {
		t.Errorf("merchant %q price %+v", m.Merchant.Name, m.ListPrice)
	}
	// The same seller written differently is one seller, with a stable ID.
	again := one(t, page, soldBy(" vendedor  a ", offer("lomadee", item, now), 10000))
	if again.ID != m.ID {
		t.Errorf("ID changed from %s to %s", m.ID, again.ID)
	}
}

// --- age of merged and conflicting values ---

// A new and a used unit of one product are two offers, and two sources that
// disagree about one page are a conflict.
func TestNewAndUsedStayApart(t *testing.T) {
	at := func(provider, page string, c commerce.Condition, minor int64) commerce.Offer {
		o := offer(provider, "gtin:7891234567895", now)
		o.URL, o.ListPrice = "https://"+o.Merchant.Domain+"/"+page, price(commerce.StatusVerified, minor)
		if c != "" {
			f := commerce.Known(commerce.StatusVerified, c, o.Evidence[0].ID)
			o.Condition = &f
		}
		return o
	}
	got := Merge([]commerce.Offer{at("a", "new", commerce.ConditionNew, 38900), at("b", "used", commerce.ConditionUsed, 18000), at("c", "new", "", 38900)})
	if len(got) != 2 || got[0].ListPrice.Status != commerce.StatusCorroborated || *got[0].Condition.Value != commerce.ConditionNew || got[1].ListPrice.Value.AmountMinor != 18000 {
		t.Errorf("%+v", got)
	}
	got = Merge([]commerce.Offer{at("a", "one", commerce.ConditionNew, 38900), at("b", "one", commerce.ConditionUsed, 38900)})
	if len(got) != 1 || got[0].Condition.Status != commerce.StatusConflicting {
		t.Errorf("%+v", got)
	}
	got = Merge([]commerce.Offer{at("a", "one", commerce.ConditionNew, 38900), at("b", "two", "", 38900)})
	if len(got) != 1 {
		t.Errorf("one condition is enough: %+v", got)
	}
	// Next to a new and a used page, one that says nothing or both is
	// neither, and two of them are not each other's.
	got = Merge([]commerce.Offer{
		at("a", "new", commerce.ConditionNew, 38900), at("b", "used", commerce.ConditionUsed, 18000),
		at("c", "silent", "", 25000), at("d", "other", "", 26000), at("e", "silent", "", 25000),
		at("f", "both", commerce.ConditionUsed, 21000), at("g", "both", commerce.ConditionNew, 21000),
	})
	if len(got) != 5 || got[2].ListPrice.Status != commerce.StatusCorroborated || got[4].Condition.Status != commerce.StatusConflicting {
		t.Errorf("%d offers: %+v", len(got), got)
	}
}

func TestOldConflictIsNotCurrent(t *testing.T) {
	old := offer("lomadee", "gtin:7891234567895", now.Add(-10*24*time.Hour))
	old.ListPrice = commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
		{Value: brl(100), Evidence: []string{"e1"}}, {Value: brl(120), Evidence: []string{"e1"}},
	}}
	recent := Freshen(old, now.Add(-10*24*time.Hour), DefaultTTL)
	if recent.ListPrice.Status != commerce.StatusConflicting {
		t.Fatalf("a current conflict must be kept: %+v", recent.ListPrice)
	}
	old = Freshen(old, now, DefaultTTL)
	valid(t, old)
	limit := brl(35000)
	if v := Check(old, Constraints{MaxPrice: &limit}).Verdict; v != Unverified {
		t.Errorf("verdict on a 10 day old conflict = %s, want unverified", v)
	}
	low := brl(50)
	if v := Check(old, Constraints{MaxPrice: &low}).Verdict; v != Unverified {
		t.Errorf("verdict on a 10 day old conflict = %s, want unverified", v)
	}
	fresh := offer("jsonld-verifier", "gtin:7891234567895", now)
	fresh.ListPrice = price(commerce.StatusVerified, 34990)
	if m := one(t, old, fresh); m.ListPrice.Status != commerce.StatusVerified {
		t.Errorf("an old conflict spoiled a fresh price: %+v", m.ListPrice)
	}
}

func TestMergedOfferIsAsOldAsItsOldestCurrentValue(t *testing.T) {
	fiveHours := now.Add(-5 * time.Hour)
	a := offer("lomadee", "gtin:7891234567895", now)
	a.ListPrice = price(commerce.StatusVerified, 34990)
	b := offer("jsonld-verifier", "gtin:7891234567895", fiveHours)
	b.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	m := one(t, a, b)
	if !m.ObservedAt.Equal(fiveHours) {
		t.Fatalf("observed_at = %s, want the stock's %s", m.ObservedAt, fiveHours)
	}
	if later := Freshen(m, now.Add(5*time.Hour), DefaultTTL); later.Stock.Status != commerce.StatusStale {
		t.Errorf("stock seen 10h ago is still %s", later.Stock.Status)
	}

	// A member that contributes nothing current does not age the offer.
	b.Stock.Status = commerce.StatusStale
	if m := one(t, a, b); !m.ObservedAt.Equal(now) {
		t.Errorf("observed_at = %s, want %s", m.ObservedAt, now)
	}
	// Neither does an outdated price that lost to a current one.
	b.Stock = commerce.Unknown[commerce.StockState]()
	b.ListPrice = price(commerce.StatusInferred, 39990)
	if m := one(t, a, b); !m.ObservedAt.Equal(now) {
		t.Errorf("observed_at = %s, want %s", m.ObservedAt, now)
	}
}

func TestOutdatedDisagreementIsNotAConflict(t *testing.T) {
	for _, status := range []commerce.Status{commerce.StatusStale, commerce.StatusInferred} {
		a := offer("lomadee", "gtin:7891234567895", now.Add(-10*24*time.Hour))
		b := offer("jsonld-verifier", "gtin:7891234567895", now.Add(-2*24*time.Hour))
		a.ListPrice, b.ListPrice = price(status, 10000), price(status, 12000)
		a.Stock = commerce.Known(status, commerce.StockInStock, "e1")
		b.Stock = commerce.Known(status, commerce.StockLimited, "e1")
		m := one(t, a, b)
		valid(t, m)
		if m.ListPrice.Status != commerce.StatusUnknown || m.Stock.Status != commerce.StatusUnknown {
			t.Errorf("%s: price %s, stock %s; want unknown", status, m.ListPrice.Status, m.Stock.Status)
		}
		for _, limit := range []int64{5000, 20000} {
			l := brl(limit)
			if v := Check(m, Constraints{MaxPrice: &l, InStock: true}).Verdict; v != Unverified {
				t.Errorf("%s, limit %d: verdict %s, want unverified", status, limit, v)
			}
		}
	}
}
