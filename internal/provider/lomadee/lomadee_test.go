package lomadee

import (
	"context"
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

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New("test-key", WithBaseURL(srv.URL), WithClock(func() time.Time { return now }))
}

func TestSearchMapsDocumentedResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/products.json")
	if err != nil {
		t.Fatal(err)
	}
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/affiliate/products" || r.Header.Get("x-api-key") != "test-key" ||
			r.URL.Query().Get("search") != "fone bluetooth" || r.URL.Query().Get("limit") != "20" {
			t.Errorf("unexpected request %s %v", r.URL, r.Header)
		}
		_, _ = w.Write(body)
	})
	offers, err := c.Search(context.Background(), provider.SearchQuery{Text: "fone bluetooth"})
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) != 3 {
		t.Fatalf("got %d offers, want 3 (the product without URL is dropped)", len(offers))
	}
	if offers[0].Title == nil || *offers[0].Title.Value != "Fone de ouvido Bluetooth Exemplo" {
		t.Errorf("title = %+v", offers[0].Title)
	}
	for _, o := range offers {
		if err := o.Validate(); err != nil {
			t.Errorf("%s invalid: %v", o.ID, err)
		}
		if o.Evidence[0].SourceURL == "" || !o.Evidence[0].RetrievedAt.Equal(now) {
			t.Errorf("%s lacks provenance", o.ID)
		}
	}

	black := offers[0]
	price, _ := commerce.New(34990, commerce.BRL)
	if black.ListPrice.Status != commerce.StatusVerified || *black.ListPrice.Value != price {
		t.Errorf("price = %+v", black.ListPrice)
	}
	if black.VariantID != "gtin:7891234567895" || black.Merchant.Domain != "loja.example" || black.Merchant.Name != "Loja Exemplo" {
		t.Errorf("identity = %q %+v", black.VariantID, black.Merchant)
	}
	if *black.Stock.Value != commerce.StockInStock || black.PixPrice.Status != commerce.StatusUnknown {
		t.Errorf("stock %+v pix %+v", black.Stock, black.PixPrice)
	}

	white := offers[1]
	if white.VariantID != "lomadee:opt-2" || *white.Stock.Value != commerce.StockOutOfStock || white.Merchant.Name != "loja.example" {
		t.Errorf("white = %q %+v %+v", white.VariantID, white.Stock, white.Merchant)
	}

	old := offers[2]
	if old.ListPrice.Status != commerce.StatusConflicting || len(old.ListPrice.Candidates) != 2 {
		t.Errorf("two different prices must conflict: %+v", old.ListPrice)
	}
	if old.Stock.Status != commerce.StatusStale {
		t.Errorf("data updated 46 days ago must be stale: %+v", old.Stock)
	}
}

func TestSearchErrors(t *testing.T) {
	cases := map[int]error{429: provider.ErrRateLimited, 401: provider.ErrUnavailable, 403: provider.ErrUnavailable, 503: provider.ErrUnavailable}
	for code, want := range cases {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"success":false,"message":"secret-echo"}`))
		})
		_, err := c.Search(context.Background(), provider.SearchQuery{Text: "x"})
		if !errors.Is(err, want) {
			t.Errorf("HTTP %d: err = %v, want %v", code, err, want)
		}
		if err != nil && (contains(err.Error(), "secret-echo") || contains(err.Error(), "test-key")) {
			t.Errorf("HTTP %d: error leaks body or key: %v", code, err)
		}
	}
	empty := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"data":[]}`)) })
	if _, err := empty.Search(context.Background(), provider.SearchQuery{Text: "x"}); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("empty data: %v", err)
	}
	garbage := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) })
	if _, err := garbage.Search(context.Background(), provider.SearchQuery{Text: "x"}); err == nil {
		t.Error("garbage accepted")
	}
}

func TestLimitIsClamped(t *testing.T) {
	for in, want := range map[int]string{0: "20", 50: "50", 500: "20"} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("limit"); got != want {
				t.Errorf("limit %d sent as %s, want %s", in, got, want)
			}
			_, _ = w.Write([]byte(`{"data":[]}`))
		})
		_, _ = c.Search(context.Background(), provider.SearchQuery{Text: "x", Limit: in})
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
