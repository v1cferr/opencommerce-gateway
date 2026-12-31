package service

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func brl(minor int64) commerce.Money { m, _ := commerce.New(minor, commerce.BRL); return m }

func offer(provider, variant, domain string, priceMinor int64, status commerce.Status) commerce.Offer {
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion, ID: provider + ":" + domain + ":" + variant, VariantID: variant,
		Merchant: commerce.Merchant{ID: domain, Name: "Loja\u202e\x07 " + domain, Domain: domain},
		URL:      "https://" + domain + "/p/1", ObservedAt: now,
		ListPrice:    commerce.Known(status, brl(priceMinor), "e1"),
		PixPrice:     commerce.Unknown[commerce.Money](),
		Installments: commerce.Unknown[commerce.InstallmentPlan](),
		Stock:        commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1"),
		Evidence:     []commerce.Evidence{{ID: "e1", ProviderID: provider, SourceURL: "https://" + domain + "/p/1", RetrievedAt: now, Method: commerce.MethodOfficialAPI}},
	}
}

type fakeSearch struct {
	res federation.Result
	got provider.SearchQuery
}

func (f *fakeSearch) Search(_ context.Context, q provider.SearchQuery) (federation.Result, error) {
	f.got = q
	return f.res, nil
}

func svc(offers ...commerce.Offer) (*Service, *fakeSearch) {
	f := &fakeSearch{res: federation.Result{Offers: offers}}
	return &Service{Searcher: f, Now: func() time.Time { return now }}, f
}

func TestSearchProducts(t *testing.T) {
	s, f := svc(
		offer("lomadee", "gtin:7891234567895", "a.example", 34990, commerce.StatusVerified),
		offer("jsonld-verifier", "gtin:7891234567895", "a.example", 34990, commerce.StatusVerified),
		offer("lomadee", "gtin:7891234567895", "b.example", 39990, commerce.StatusVerified),
	)
	out, err := s.SearchProducts(context.Background(), SearchInput{Query: " fone ", CEP: "01001-000", MaxPrice: "350.00"})
	if err != nil {
		t.Fatal(err)
	}
	if f.got.Text != "fone" || f.got.CEP != "01001000" {
		t.Errorf("query = %+v", f.got)
	}
	if len(out.Offers) != 1 || out.Rejected != 1 || out.Offers[0].ListPrice.Status != commerce.StatusCorroborated {
		t.Fatalf("out = %+v", out)
	}
	if out.Notice == "" || out.Assessments[out.Offers[0].ID].Verdict != resolve.Match {
		t.Error("notice or assessment missing")
	}
	if name := out.Offers[0].Merchant.Name; strings.ContainsAny(name, "\u202e\x07") {
		t.Errorf("control characters not stripped: %q", name)
	}
}

func TestSearchInputLimits(t *testing.T) {
	s, _ := svc()
	for _, in := range []SearchInput{
		{}, {Query: strings.Repeat("a", 201)}, {Query: "x", Limit: 101}, {Query: "x", Limit: -1},
		{Query: "x", CEP: "123"}, {Query: "x", MaxPrice: "1e3"}, {Query: "x", MaxPrice: "-1.00"}, {Query: "x", GTIN: "123"},
	} {
		if _, err := s.SearchProducts(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: err = %v", in, err)
		}
	}
}

func TestCompareOffers(t *testing.T) {
	stale := offer("lomadee", "gtin:7891234567895", "c.example", 10000, commerce.StatusStale)
	s, _ := svc(
		offer("lomadee", "gtin:7891234567895", "b.example", 39990, commerce.StatusVerified),
		stale,
		offer("lomadee", "gtin:07891234567895", "a.example", 34990, commerce.StatusVerified),
		offer("lomadee", "lomadee:opt-1", "d.example", 100, commerce.StatusVerified), // no GTIN
	)
	out, err := s.CompareOffers(context.Background(), CompareInput{Query: "fone", GTIN: "7891234567895"})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, o := range out.Offers {
		order = append(order, o.Merchant.Domain)
	}
	if strings.Join(order, ",") != "a.example,b.example,c.example" {
		t.Fatalf("order = %v (trusted prices ascending, stale last, no-GTIN excluded)", order)
	}
	if out.Cheapest != out.Offers[0].ID || out.GTIN != "07891234567895" {
		t.Errorf("cheapest %q gtin %q", out.Cheapest, out.GTIN)
	}

	// A sold-out offer keeps its place by price but is not the cheapest one
	// to buy; neither is one whose stock is not confirmed.
	soldOut := offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified)
	soldOut.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
	unsure := offer("lomadee", "gtin:7891234567895", "b.example", 200, commerce.StatusVerified)
	unsure.Stock = commerce.Unknown[commerce.StockState]()
	buyable := offer("lomadee", "gtin:7891234567895", "c.example", 300, commerce.StatusVerified)
	for want, offers := range map[string][]commerce.Offer{
		buyable.ID: {soldOut, unsure, buyable},
		"":         {soldOut, unsure},
	} {
		s, _ := svc(offers...)
		out, err := s.CompareOffers(context.Background(), CompareInput{Query: "fone", GTIN: "7891234567895"})
		if err != nil || out.Cheapest != want || out.Offers[0].ID != soldOut.ID {
			t.Errorf("cheapest = %q, want %q; err = %v", out.Cheapest, want, err)
		}
	}

	onlyStale, _ := svc(stale)
	out, _ = onlyStale.CompareOffers(context.Background(), CompareInput{Query: "fone", GTIN: "7891234567895"})
	if out.Cheapest != "" {
		t.Error("a stale price must never be named cheapest")
	}
	if _, err := onlyStale.CompareOffers(context.Background(), CompareInput{Query: "fone"}); !errors.Is(err, ErrInvalidInput) {
		t.Error("gtin is required")
	}
}

type fakeVerifier struct{ err error }

func (fakeVerifier) Info() provider.Info { return provider.Info{ID: "jsonld-verifier"} }
func (f fakeVerifier) LookupOffer(_ context.Context, ref provider.OfferRef) (commerce.Offer, error) {
	o := offer("jsonld-verifier", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified)
	o.ObservedAt = now.Add(-72 * time.Hour)
	return o, f.err
}

func TestVerifyOffer(t *testing.T) {
	s, _ := svc()
	if _, err := s.VerifyOffer(context.Background(), VerifyInput{URL: "https://a.example/p/1"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("without a verifier: %v", err)
	}
	s.Verifier = fakeVerifier{}
	out, err := s.VerifyOffer(context.Background(), VerifyInput{URL: "https://a.example/p/1"})
	if err != nil || out.Offer.ListPrice.Status != commerce.StatusStale {
		t.Fatalf("old observation must come back stale: %+v %v", out.Offer.ListPrice, err)
	}
	for _, u := range []string{"http://a.example/p", "https://user:pw@a.example/", "file:///etc/passwd", "https://a.example/" + strings.Repeat("a", 2048)} {
		if _, err := s.VerifyOffer(context.Background(), VerifyInput{URL: u}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%.40s: %v", u, err)
		}
	}
	s.Verifier = fakeVerifier{err: provider.ErrNotFound}
	if _, err := s.VerifyOffer(context.Background(), VerifyInput{URL: "https://a.example/p/1"}); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("provider error not propagated: %v", err)
	}
}

type fakeQuoter struct{ got provider.ShippingRequest }

func (*fakeQuoter) Info() provider.Info { return provider.Info{ID: "melhorenvio"} }
func (f *fakeQuoter) QuoteShipping(_ context.Context, r provider.ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	f.got = r
	return []commerce.ShippingQuote{{DestinationCEP: r.Destination, Service: "Correios\x00 PAC", Cost: commerce.Known(commerce.StatusInferred, brl(3510), "ev"), DeliveryDays: commerce.Unknown[commerce.DayRange]()}},
		[]commerce.Evidence{{ID: "ev", ProviderID: "melhorenvio", SourceURL: "https://sandbox.melhorenvio.com.br/api", RetrievedAt: now, Method: commerce.MethodOfficialAPI}}, nil
}

func TestQuoteShipping(t *testing.T) {
	s, _ := svc()
	in := QuoteInput{OriginCEP: "01001000", DestinationCEP: "20040-002", WidthCM: 15, HeightCM: 10, LengthCM: 20, WeightGrams: 400, DeclaredValue: "349.90"}
	if _, err := s.QuoteShipping(context.Background(), in); !errors.Is(err, ErrDisabled) {
		t.Fatalf("without a quoter: %v", err)
	}
	q := &fakeQuoter{}
	s.Quoter = q
	out, err := s.QuoteShipping(context.Background(), in)
	if err != nil || len(out.Quotes) != 1 || out.Quotes[0].Service != "Correios PAC" || q.got.Destination != "20040002" {
		t.Fatalf("out = %+v err = %v got = %+v", out, err, q.got)
	}
	bad := in
	bad.WeightGrams = 0
	if _, err := s.QuoteShipping(context.Background(), bad); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("zero weight: %v", err)
	}
	bad = in
	bad.DeclaredValue = "349,90"
	if _, err := s.QuoteShipping(context.Background(), bad); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("comma decimal: %v", err)
	}
}

// Real failures seen in a live test get their own messages instead of a
// generic "provider unavailable".
func TestDescribeNetworkFailures(t *testing.T) {
	wrap := func(err error) error {
		return fmt.Errorf("%w: robots.txt unreachable: %w", provider.ErrUnavailable, err)
	}
	cert := &tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: &x509.Certificate{}, Host: "loja.example"}}
	if code, msg := Describe(wrap(cert)); code != http.StatusBadGateway || !strings.Contains(msg, "certificate") {
		t.Errorf("certificate: %d %q", code, msg)
	}
	dns := &net.DNSError{Err: "no such host", Name: "gone.example", IsNotFound: true}
	if code, msg := Describe(wrap(dns)); code != http.StatusBadGateway || !strings.Contains(msg, "does not resolve") {
		t.Errorf("dns: %d %q", code, msg)
	}
	if _, msg := Describe(wrap(errors.New("connection reset"))); msg != "provider unavailable" {
		t.Errorf("other: %q", msg)
	}
}
