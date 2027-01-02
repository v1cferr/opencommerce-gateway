package lomadee

import (
	"context"
	"errors"
	"fmt"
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

func TestSearchMapsTheAnswer(t *testing.T) {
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
	if !errors.Is(err, provider.ErrPartial) {
		t.Errorf("a product was left out, and the answer does not say so: %v", err)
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
	if white.SKU == nil || *white.SKU.Value != "42" {
		t.Errorf("sku = %+v", white.SKU)
	}
	if white.VariantID != "lomadee:loja.example:42" || *white.Stock.Value != commerce.StockOutOfStock || white.Merchant.Name != "loja.example" {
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

func TestKeyIsNotSentToRedirectTargets(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = r.Header.Get("x-api-key") != "" }))
	defer other.Close()
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) })
	if _, err := c.Search(context.Background(), provider.SearchQuery{Text: "x"}); err == nil {
		t.Error("a redirect must be an error")
	}
	if leaked {
		t.Error("the API key reached the redirect target")
	}
}

func TestMissingAvailabilityIsUnknown(t *testing.T) {
	const tmpl = `{"data":[{"id":"p","name":"Fone","url":"https://loja.example/p","updatedAt":"2026-12-17T11:00:00Z"%s,
		"options":[{"id":"o","pricing":[{"price":100}]%s}]}]}`
	const yes, no, null = `,"available":true`, `,"available":false`, `,"available":null`
	cases := []struct {
		product, option string
		want            commerce.StockState // empty means unknown
	}{
		{yes, yes, commerce.StockInStock},
		{yes, no, commerce.StockOutOfStock},
		{no, "", commerce.StockOutOfStock},
		{yes, "", ""},
		{"", yes, ""},
		{null, null, ""},
	}
	for _, tc := range cases {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, tmpl, tc.product, tc.option) })
		offers, err := c.Search(context.Background(), provider.SearchQuery{Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		got := offers[0].Stock
		if tc.want == "" && got.Status != commerce.StatusUnknown || tc.want != "" && (got.Value == nil || *got.Value != tc.want) {
			t.Errorf("product %q option %q: stock = %+v, want %q", tc.product, tc.option, got, tc.want)
		}
	}
}

// The documentation says that prices are integers in cents. The live API sent
// reais with decimals on 2027-01-01, such as 1499.9, and whole numbers mostly
// for products with no real price. One without a fraction can be read both
// ways, 100 times apart, so it is no price.
func TestPriceUnit(t *testing.T) {
	for pricing, want := range map[string]int64{
		`{"price":1499.9,"listPrice":1499.9}`:                             149990,
		`{"price":422.91,"listPrice":469}`:                                42291,
		`{"price":299,"listPrice":349.9}`:                                 29900,
		`{"price":27,"listPrice":60}`:                                     0,
		`{"price":5098,"listPrice":5098}`:                                 0,
		`{"price":5098}`:                                                  0,
		`{"price":0,"listPrice":5.5}`:                                     0,
		`{"price":-10.5,"listPrice":5.5}`:                                 0,
		`{"price":10.555,"listPrice":11.5}`:                               0,
		`{"price":1.5e3,"listPrice":11.5}`:                                0,
		`{"price":null,"listPrice":11.5}`:                                 0,
		`{"price":34990.0,"listPrice":39990.0}`:                           0,
		`{"price":34990,"listPrice":0.0}`:                                 0,
		`{"price":34990,"listPrice":399.9}`:                               0,
		`{"price":1499.90,"listPrice":1000}`:                              149990,
		`{"price":150,"listPrice":150},{"price":179.9,"listPrice":199.9}`: 0,
		`{"price":0,"listPrice":0},{"price":179.9,"listPrice":199.9}`:     17990,
		`{"listPrice":11.5}`:                                              0,
		`{"price":99999999999999999999999.5}`:                             0,
	} {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"data":[{"id":"p","name":"Fone","url":"https://loja.example/p","updatedAt":"2026-12-17T11:00:00Z","options":[{"id":7,"pricing":[%s]}]}]}`, pricing)
		})
		offers, err := c.Search(context.Background(), provider.SearchQuery{Text: "x"})
		if err != nil || len(offers) != 1 {
			t.Errorf("%s: %d offers, %v", pricing, len(offers), err)
			continue
		}
		got := offers[0].ListPrice
		if want == 0 && got.Status != commerce.StatusUnknown || want != 0 && (got.Value == nil || got.Value.AmountMinor != want) {
			t.Errorf("%s: %+v, want %d", pricing, got, want)
		}
		if offers[0].ID != "lomadee:loja.example:p:7" {
			t.Errorf("ID = %q", offers[0].ID)
		}
	}
}

// One product that cannot be read does not hide the others, and is not hidden.
func TestAProductThatCannotBeRead(t *testing.T) {
	const good = `{"id":"p","name":"Fone","url":"https://loja.example/p","updatedAt":"2026-12-17T11:00:00Z","options":[{"id":"o","pricing":[{"price":99.9}]}]}`
	for data, want := range map[string]int{
		good + `,{"id":{}}`:              1,
		`{"id":"q","options":7},` + good: 1,
		good + `,` + strings.Replace(good, `"url":"https://loja.example/p",`, "", 1):         1,
		good + `,` + strings.Replace(good, `"id":"p"`, `"id":null`, 1):                       1,
		strings.Replace(good, `[{"id":"o"`, `[{"id":"a","ean":{}},{"id":null},{"id":"o"`, 1): 1,
		`{"id":true}`: 0,
	} {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, `{"data":[%s]}`, data) })
		offers, err := c.Search(context.Background(), provider.SearchQuery{Text: "x"})
		if len(offers) != want || err == nil || errors.Is(err, provider.ErrNotFound) || errors.Is(err, provider.ErrPartial) != (want > 0) {
			t.Errorf("%s: %d offers, %v", data, len(offers), err)
		}
	}
}

// Stores number their products by themselves, so the same number in two of
// them is not the same product. An EAN may come as a number too.
func TestIDsAreOfAStore(t *testing.T) {
	const one = `{"id":1,"name":"Fone","url":"https://%s.example/p","updatedAt":"2026-12-17T11:00:00Z","options":[{"id":7,"ean":%s}]}`
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":[`+one+`,`+one+`,`+one+`]}`, "a", "null", "b", "null", "c", "7891234567895")
	})
	offers, err := c.Search(context.Background(), provider.SearchQuery{Text: "x"})
	if err != nil || len(offers) != 3 {
		t.Fatalf("%d offers, %v", len(offers), err)
	}
	if offers[0].ID == offers[1].ID || offers[0].VariantID == offers[1].VariantID || offers[2].VariantID != "gtin:7891234567895" {
		t.Errorf("%q %q, %q %q, %q", offers[0].ID, offers[0].VariantID, offers[1].ID, offers[1].VariantID, offers[2].VariantID)
	}
}
