package jsonld

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

var fetchedAt = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

type page struct {
	status int
	body   string
}

// fakeFetcher serves fixed pages and records which URLs were requested.
type fakeFetcher struct {
	pages     map[string]page
	requested []string
}

func (f *fakeFetcher) Get(_ context.Context, raw string) (egress.Response, error) {
	f.requested = append(f.requested, raw)
	p, ok := f.pages[raw]
	if !ok {
		p = page{status: 404}
	}
	u, _ := url.Parse(raw)
	return egress.Response{URL: u, StatusCode: p.status, Body: []byte(p.body), FetchedAt: fetchedAt}, nil
}

const productURL = "https://loja.example/p/fone-exemplo"

func fixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/product-page.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func lookup(t *testing.T, f *fakeFetcher, u string) (commerce.Offer, error) {
	t.Helper()
	return New(f).LookupOffer(context.Background(), provider.OfferRef{URL: u})
}

func TestVerifiesProductPage(t *testing.T) {
	f := &fakeFetcher{pages: map[string]page{
		"https://loja.example/robots.txt": {200, "User-agent: *\nDisallow: /checkout\n"},
		productURL:                        {200, fixture(t)},
	}}
	o, err := lookup(t, f, productURL)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := commerce.Parse("349.90", commerce.BRL)
	if o.ListPrice.Status != commerce.StatusVerified || *o.ListPrice.Value != want {
		t.Errorf("price = %+v", o.ListPrice)
	}
	if o.Title == nil || *o.Title.Value != "Fone de ouvido Bluetooth Exemplo" {
		t.Errorf("title = %+v", o.Title)
	}
	if o.Stock.Status != commerce.StatusVerified || *o.Stock.Value != commerce.StockInStock {
		t.Errorf("stock = %+v", o.Stock)
	}
	if o.PixPrice.Status != commerce.StatusUnknown || o.Installments.Status != commerce.StatusUnknown {
		t.Error("fields the page does not state must stay unknown")
	}
	if o.VariantID != "gtin:7891234567895" || o.Merchant.Name != "Loja Exemplo" {
		t.Errorf("variant %q merchant %q", o.VariantID, o.Merchant.Name)
	}
	ev := o.Evidence[0]
	if ev.SourceURL != productURL || !ev.RetrievedAt.Equal(fetchedAt) || ev.Method != commerce.MethodJSONLD {
		t.Errorf("evidence = %+v", ev)
	}
}

func TestRobotsTxt(t *testing.T) {
	cases := []struct {
		name   string
		robots page
		want   error
	}{
		{"disallowed for everyone", page{200, "User-agent: *\nDisallow: /p/\n"}, ErrDisallowed},
		{"disallowed for our bot", page{200, "User-agent: OpenCommerceGatewayBot\nDisallow: /\n\nUser-agent: *\nAllow: /\n"}, ErrDisallowed},
		{"robots refused (403)", page{403, ""}, ErrDisallowed},
		{"robots erroring (503)", page{503, ""}, ErrDisallowed},
		{"no robots (404) allows", page{404, ""}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFetcher{pages: map[string]page{
				"https://loja.example/robots.txt": tc.robots,
				productURL:                        {200, fixture(t)},
			}}
			_, err := lookup(t, f, productURL)
			if (tc.want == nil) != (err == nil) || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want != nil && len(f.requested) != 1 {
				t.Fatalf("fetched the page despite robots.txt: %v", f.requested)
			}
		})
	}
}

func TestRobotsIsCachedPerHost(t *testing.T) {
	f := &fakeFetcher{pages: map[string]page{
		"https://loja.example/robots.txt": {200, ""},
		productURL:                        {200, fixture(t)},
	}}
	v := New(f)
	for range 3 {
		if _, err := v.LookupOffer(context.Background(), provider.OfferRef{URL: productURL}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.requested) != 4 {
		t.Fatalf("requests = %v, want robots.txt once and the page 3 times", f.requested)
	}
}

func TestPageStatuses(t *testing.T) {
	for status, want := range map[int]error{
		404: provider.ErrNotFound, 429: provider.ErrRateLimited, 403: ErrDisallowed, 502: provider.ErrUnavailable,
	} {
		f := &fakeFetcher{pages: map[string]page{
			"https://loja.example/robots.txt": {200, ""},
			productURL:                        {status, ""},
		}}
		if _, err := lookup(t, f, productURL); !errors.Is(err, want) {
			t.Errorf("HTTP %d: err = %v, want %v", status, err, want)
		}
	}
}

func TestPagesWithoutUsableData(t *testing.T) {
	cases := map[string]string{
		"no json-ld":   `<html><body>sem dados</body></html>`,
		"no product":   `<script type="application/ld+json">{"@type":"Organization","name":"x"}</script>`,
		"only invalid": `<script type="application/ld+json">{nope</script>`,
	}
	for name, body := range cases {
		f := &fakeFetcher{pages: map[string]page{"https://loja.example/robots.txt": {200, ""}, productURL: {200, body}}}
		if _, err := lookup(t, f, productURL); !errors.Is(err, provider.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestPriceEdgeCases(t *testing.T) {
	page2 := func(offers string) string {
		return `<script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"X","offers":` + offers + `}</script>`
	}
	cases := []struct {
		name   string
		offers string
		status commerce.Status
	}{
		{"numeric price", `{"@type":"Offer","price":19.9,"priceCurrency":"BRL"}`, commerce.StatusVerified},
		{"two prices conflict", `[{"@type":"Offer","price":"10.00","priceCurrency":"BRL"},{"@type":"Offer","price":"12.00","priceCurrency":"BRL"}]`, commerce.StatusConflicting},
		{"same price twice", `[{"@type":"Offer","price":"10.00","priceCurrency":"BRL"},{"@type":"Offer","price":"10.00","priceCurrency":"BRL"}]`, commerce.StatusVerified},
		{"aggregate low price", `{"@type":"AggregateOffer","lowPrice":"99.00","priceCurrency":"BRL"}`, commerce.StatusVerified},
		{"other currency", `{"@type":"Offer","price":"10.00","priceCurrency":"USD"}`, commerce.StatusUnknown},
		{"comma decimal is not guessed", `{"@type":"Offer","price":"10,00","priceCurrency":"BRL"}`, commerce.StatusUnknown},
		{"too many decimals", `{"@type":"Offer","price":"10.001","priceCurrency":"BRL"}`, commerce.StatusUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFetcher{pages: map[string]page{"https://loja.example/robots.txt": {200, ""}, productURL: {200, page2(tc.offers)}}}
			o, err := lookup(t, f, productURL)
			if err != nil {
				t.Fatal(err)
			}
			if o.ListPrice.Status != tc.status {
				t.Fatalf("status = %s, want %s (%+v)", o.ListPrice.Status, tc.status, o.ListPrice)
			}
		})
	}
}

func TestInvalidRef(t *testing.T) {
	if _, err := lookup(t, &fakeFetcher{}, "not a url"); err == nil {
		t.Fatal("accepted a URL without host")
	}
}

func FuzzExtract(f *testing.F) {
	f.Add([]byte(`<script type="application/ld+json">{"@type":"Product","offers":{"price":"1.00"}}</script>`))
	f.Add([]byte(`<script type="application/ld+json">[{"@graph":[{"@type":["Product"]}]}]</script>`))
	f.Add([]byte(`<div itemscope itemtype="https://schema.org/Product"><div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><span itemprop="price" content="1.00"></span></div></div>`))
	f.Add([]byte(`<meta property="product:price:amount" content="1.00">`))
	f.Fuzz(func(t *testing.T, b []byte) {
		ps, method := extract(b)
		for _, p := range ps {
			u, _ := url.Parse(productURL)
			_ = toOffer(p, egress.Response{URL: u, FetchedAt: fetchedAt}, method)
		}
	})
}

func lookupPage(t *testing.T, body string) commerce.Offer {
	t.Helper()
	f := &fakeFetcher{pages: map[string]page{"https://loja.example/robots.txt": {200, ""}, productURL: {200, body}}}
	o, err := lookup(t, f, productURL)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMicrodata(t *testing.T) {
	o := lookupPage(t, readFixture(t, "microdata-page.html"))
	want, _ := commerce.Parse("199.90", commerce.BRL)
	if o.ListPrice.Status != commerce.StatusVerified || *o.ListPrice.Value != want {
		t.Errorf("price = %+v (the related product's R$9.90 must not leak in)", o.ListPrice)
	}
	if *o.Stock.Value != commerce.StockOutOfStock || o.VariantID != "gtin:7891234567895" || o.Merchant.Name != "Loja Exemplo" {
		t.Errorf("stock %+v variant %s merchant %+v", o.Stock, o.VariantID, o.Merchant)
	}
	if o.Evidence[0].Method != commerce.MethodDeterministic {
		t.Errorf("method = %s", o.Evidence[0].Method)
	}
}

func TestOpenGraph(t *testing.T) {
	o := lookupPage(t, readFixture(t, "opengraph-page.html"))
	want, _ := commerce.Parse("89.90", commerce.BRL)
	if *o.ListPrice.Value != want || *o.Stock.Value != commerce.StockInStock || o.Evidence[0].Method != commerce.MethodDeterministic {
		t.Errorf("price %+v stock %+v method %s", o.ListPrice, o.Stock, o.Evidence[0].Method)
	}
	noPrice := `<meta property="og:type" content="product"><meta property="og:title" content="x">`
	f := &fakeFetcher{pages: map[string]page{"https://loja.example/robots.txt": {200, ""}, productURL: {200, noPrice}}}
	if _, err := lookup(t, f, productURL); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("og page without price: %v", err)
	}
	comma := `<meta property="product:price:amount" content="89,90"><meta property="product:price:currency" content="BRL">`
	if o := lookupPage(t, comma); o.ListPrice.Status != commerce.StatusUnknown {
		t.Errorf("comma decimal guessed: %+v", o.ListPrice)
	}
}

func TestJSONLDWinsAndFormatsAreNotMixed(t *testing.T) {
	both := readFixture(t, "product-page.html") + `<meta property="product:price:amount" content="1.00"><meta property="product:price:currency" content="BRL">`
	o := lookupPage(t, both)
	want, _ := commerce.Parse("349.90", commerce.BRL)
	if *o.ListPrice.Value != want || o.Evidence[0].Method != commerce.MethodJSONLD {
		t.Errorf("price %+v method %s", o.ListPrice, o.Evidence[0].Method)
	}
}

func TestOGAvailability(t *testing.T) {
	for in, want := range map[string]commerce.StockState{"in stock": commerce.StockInStock, "OOS": commerce.StockOutOfStock, "preorder": commerce.StockPreorder} {
		got, ok := availability(ogAvailability(in))
		if !ok || got != want {
			t.Errorf("%q -> %s", in, got)
		}
	}
	if _, ok := availability(ogAvailability("talvez")); ok {
		t.Error("unknown value mapped")
	}
}

func lookupAt(t *testing.T, pageURL, robots, body string) (commerce.Offer, error) {
	t.Helper()
	u, _ := url.Parse(pageURL)
	f := &fakeFetcher{pages: map[string]page{u.Scheme + "://" + u.Host + "/robots.txt": {200, robots}, pageURL: {200, body}}}
	return New(f).LookupOffer(context.Background(), provider.OfferRef{URL: pageURL})
}

func TestVariantChosenByURL(t *testing.T) {
	body := readFixture(t, "variants-page.html")
	// The page for the 512 GB variant: sold out, price 0 is a placeholder.
	o, err := lookupAt(t, "https://loja.example/p/notebook-t48/135891c/", "", body)
	if err != nil {
		t.Fatal(err)
	}
	if o.ListPrice.Status != commerce.StatusUnknown || *o.Stock.Value != commerce.StockOutOfStock {
		t.Errorf("512 GB variant: price %+v stock %+v (the group's R$1899.90 must not be used)", o.ListPrice, o.Stock)
	}
	// The page for the 256 GB variant.
	o, err = lookupAt(t, "https://loja.example/p/notebook-t48/45199/", "", body)
	want, _ := commerce.Parse("1799.90", commerce.BRL)
	if err != nil || *o.ListPrice.Value != want {
		t.Errorf("256 GB variant: %+v %v", o.ListPrice, err)
	}
	// A URL that names no variant: several items, nothing guessed.
	if _, err := lookupAt(t, "https://loja.example/p/notebook-t48/", "", body); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("ambiguous page: %v", err)
	}
}

func TestSKUInPath(t *testing.T) {
	for _, tc := range []struct {
		sku, path string
		want      bool
	}{
		{"135891", "/en-de/p/x/135891c/", true},
		{"135891", "/p/135891", true},
		{"135891", "/p/1358910/", false},
		{"135891", "/p/9135891/", false},
		{"147", "/p/147/", false}, // too short to trust
		{"45199", "/a/45199-b/45199/", true},
	} {
		if got := skuInPath(tc.sku, tc.path); got != tc.want {
			t.Errorf("skuInPath(%q, %q) = %v", tc.sku, tc.path, got)
		}
	}
}

func TestAIAgentOptOutIsHonored(t *testing.T) {
	body := readFixture(t, "product-page.html")
	optOut := "User-agent: ClaudeBot\nUser-agent: Claude-User\nUser-agent: ChatGPT-User\nDisallow: /\n\nUser-agent: *\nAllow: /\n"
	if _, err := lookupAt(t, productURL, optOut, body); !errors.Is(err, ErrDisallowed) {
		t.Errorf("site opting out AI agents: %v", err)
	}
	// Opting out a training crawler only is not an opt-out of agents.
	trainingOnly := "User-agent: GPTBot\nDisallow: /\n\nUser-agent: *\nAllow: /\n"
	if _, err := lookupAt(t, productURL, trainingOnly, body); err != nil {
		t.Errorf("training-crawler opt-out blocked an agent fetch: %v", err)
	}
	// An agent group that allows the path is fine.
	allowed := "User-agent: Claude-User\nDisallow: /checkout\n"
	if _, err := lookupAt(t, productURL, allowed, body); err != nil {
		t.Errorf("allowed path: %v", err)
	}
}

// redirectFetcher answers the page with a response whose final URL is a
// bot check, as a real marketplace did.
type redirectFetcher struct{ fakeFetcher }

func (f *redirectFetcher) Get(ctx context.Context, raw string) (egress.Response, error) {
	resp, err := f.fakeFetcher.Get(ctx, raw)
	if raw == productURL {
		resp.URL, _ = url.Parse("https://loja.example/gz/account-verification?go=x")
		resp.StatusCode, resp.Body = 200, []byte("<html>confirme que você é humano</html>")
	}
	return resp, err
}

func TestRedirectToBotCheck(t *testing.T) {
	f := &redirectFetcher{fakeFetcher{pages: map[string]page{"https://loja.example/robots.txt": {200, ""}}}}
	if _, err := New(f).LookupOffer(context.Background(), provider.OfferRef{URL: productURL}); !errors.Is(err, ErrRedirectedAway) {
		t.Fatalf("bot check: %v", err)
	}
	// Same page, no product data, no redirect: a distinct error.
	if _, err := lookupAt(t, productURL, "", "<html>nada</html>"); !errors.Is(err, ErrNoProductData) || !errors.Is(err, provider.ErrNotFound) {
		t.Fatalf("no data: %v", err)
	}
}

// An offer that names the page itself outranks a SKU found in the path:
// a real marketplace page carried both, with opposite stock states.
func TestOfferURLOutranksSKU(t *testing.T) {
	body := readFixture(t, "variants-page.html")
	o, err := lookupAt(t, "https://loja.example/p/notebook-t48/main/", "", body)
	want, _ := commerce.Parse("1899.90", commerce.BRL)
	if err != nil || *o.ListPrice.Value != want || *o.Stock.Value != commerce.StockInStock {
		t.Fatalf("page-URL offer: %+v %+v %v", o.ListPrice, o.Stock, err)
	}
	// Both signals in one URL: "/main/" names the offer and "135891" a
	// variant. The stronger signal decides.
	body = strings.ReplaceAll(body, "notebook-t48/main/", "notebook-t48/135891c/")
	o, err = lookupAt(t, "https://loja.example/p/notebook-t48/135891c/", "", body)
	if err != nil || *o.Stock.Value != commerce.StockInStock {
		t.Fatalf("offer URL must outrank the SKU: %+v %v", o.Stock, err)
	}
}
