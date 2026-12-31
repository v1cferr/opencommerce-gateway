package melhorenvio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// Synthetic CEPs of public landmarks, never a person's address.
func request() provider.ShippingRequest {
	value, _ := commerce.New(34990, commerce.BRL)
	return provider.ShippingRequest{
		Origin: "01001000", Destination: "20040002",
		Parcel: provider.Parcel{WidthCM: 15, HeightCM: 10, LengthCM: 20, WeightGrams: 400, DeclaredValue: value},
	}
}

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(srv.URL, "test-token", "ocg-test (ops@example.invalid)")
	c.now = func() time.Time { return now }
	return c
}

func TestQuoteMapsDocumentedResponse(t *testing.T) {
	fixture, err := os.ReadFile("testdata/calculate.json")
	if err != nil {
		t.Fatal(err)
	}
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != calculatePath ||
			r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("User-Agent") == "" ||
			r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected request %s %s %v", r.Method, r.URL, r.Header)
		}
		var body map[string]any
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil {
			t.Fatal(err)
		}
		p := body["products"].([]any)[0].(map[string]any)
		if p["weight"].(json.Number) != "0.400" || p["insurance_value"].(json.Number) != "349.90" || p["width"].(json.Number) != "15" {
			t.Errorf("product sent as %v", p)
		}
		if body["to"].(map[string]any)["postal_code"] != "20040002" {
			t.Errorf("destination sent as %v", body["to"])
		}
		_, _ = w.Write(fixture)
	})
	quotes, evidence, err := c.QuoteShipping(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != 2 {
		t.Fatalf("got %d quotes, want 2 (the errored service is skipped)", len(quotes))
	}
	pac := quotes[0]
	want, _ := commerce.Parse("35.10", commerce.BRL)
	if pac.Service != "Correios PAC" || pac.Cost.Status != commerce.StatusInferred || *pac.Cost.Value != want {
		t.Errorf("PAC = %+v", pac)
	}
	if *pac.DeliveryDays.Value != (commerce.DayRange{Min: 6, Max: 7}) {
		t.Errorf("custom range not preferred: %+v", pac.DeliveryDays)
	}
	sedex := quotes[1]
	want, _ = commerce.Parse("52.40", commerce.BRL)
	if *sedex.Cost.Value != want || *sedex.DeliveryDays.Value != (commerce.DayRange{Min: 1, Max: 2}) {
		t.Errorf("SEDEX fallback to price/delivery_range failed: %+v", sedex)
	}
	if len(evidence) != 1 || !evidence[0].RetrievedAt.Equal(now) || !strings.HasSuffix(evidence[0].SourceURL, calculatePath) {
		t.Errorf("evidence = %+v", evidence)
	}
	// The quotes must satisfy the contract when attached to an offer.
	for _, q := range quotes {
		if q.Cost.Evidence[0] != evidence[0].ID || q.DestinationCEP != "20040002" {
			t.Errorf("quote %+v not tied to evidence", q)
		}
	}
}

func TestQuoteErrors(t *testing.T) {
	cases := map[int]error{
		422: ErrRejected, 429: provider.ErrRateLimited, 401: provider.ErrUnavailable, 500: provider.ErrUnavailable,
	}
	for code, want := range cases {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"20040002 invalid","errors":{"to.postal_code":["20040002"]}}`))
		})
		_, _, err := c.QuoteShipping(context.Background(), request())
		if !errors.Is(err, want) {
			t.Errorf("HTTP %d: err = %v, want %v", code, err, want)
		}
		if err != nil && (strings.Contains(err.Error(), "20040002") || strings.Contains(err.Error(), "test-token")) {
			t.Errorf("HTTP %d: error leaks a CEP or the token: %v", code, err)
		}
	}
	allErrored := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":3,"name":"x","error":"indisponível"}]`))
	})
	if _, _, err := allErrored.QuoteShipping(context.Background(), request()); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("no quotable service: %v", err)
	}
}

func TestQuoteRefusesInvalidRequestWithoutCalling(t *testing.T) {
	c := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("API called with an invalid parcel") })
	r := request()
	r.Parcel.WeightGrams = 0
	if _, _, err := c.QuoteShipping(context.Background(), r); err == nil {
		t.Fatal("invalid parcel accepted")
	}
}

func TestDecimal(t *testing.T) {
	for _, tc := range []struct {
		v     int64
		scale int
		want  string
	}{{400, 3, "0.400"}, {12345, 3, "12.345"}, {34990, 2, "349.90"}, {5, 2, "0.05"}, {0, 2, "0.00"}} {
		if got := decimal(tc.v, tc.scale); got != tc.want {
			t.Errorf("decimal(%d,%d) = %s, want %s", tc.v, tc.scale, got, tc.want)
		}
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect) // 307 repeats the body
	})
	if _, _, err := c.QuoteShipping(context.Background(), request()); err == nil {
		t.Error("a redirect must be an error")
	}
	if reached {
		t.Error("the request, with its CEPs, was repeated to the redirect target")
	}
}
