package jsonld

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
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
	redirects map[string]string
	requested []string
}

func (f *fakeFetcher) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	f.requested = append(f.requested, raw)
	if to, ok := f.redirects[raw]; ok {
		u, _ := url.Parse(to)
		if onRedirect != nil {
			if err := onRedirect(ctx, u); err != nil {
				return egress.Response{}, err
			}
		}
		return f.Get(ctx, to, onRedirect)
	}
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
		{"robots erroring (503)", page{503, ""}, provider.ErrUnavailable},
		{"robots throttled (429)", page{429, ""}, provider.ErrUnavailable},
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

// down answers robots.txt, and then the connection breaks.
type down struct{ *fakeFetcher }

func (d down) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	if raw == productURL {
		return egress.Response{}, &url.Error{Op: "Get", URL: raw, Err: errors.New("connection reset by peer")}
	}
	return d.fakeFetcher.Get(ctx, raw, onRedirect)
}

// A store that cannot be reached is a problem of the store, not of the gateway.
func TestUnreachablePage(t *testing.T) {
	v := New(down{&fakeFetcher{pages: map[string]page{"https://loja.example/robots.txt": {200, ""}}}})
	if _, err := v.LookupOffer(context.Background(), provider.OfferRef{URL: productURL}); !errors.Is(err, provider.ErrUnavailable) {
		t.Errorf("err = %v, want %v", err, provider.ErrUnavailable)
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
		{"aggregate with one price", `{"@type":"AggregateOffer","lowPrice":"99.00","highPrice":"99.00","priceCurrency":"BRL"}`, commerce.StatusVerified},
		{"aggregate range is not one price", `{"@type":"AggregateOffer","lowPrice":"99.90","highPrice":"499.90","priceCurrency":"BRL"}`, commerce.StatusConflicting},
		{"aggregate range next to a price", `{"@type":"AggregateOffer","price":"99.90","lowPrice":"99.90","highPrice":"499.90","priceCurrency":"BRL"}`, commerce.StatusConflicting},
		{"aggregate price that is one end of a range", `{"@type":"AggregateOffer","price":"99.90","lowPrice":"99.90","priceCurrency":"BRL"}`, commerce.StatusUnknown},
		{"aggregate with an unreadable end", `{"@type":"AggregateOffer","lowPrice":"899.90","highPrice":"1,299.90","priceCurrency":"BRL"}`, commerce.StatusUnknown},
		{"one readable and one unreadable price", `[{"@type":"Offer","price":"10.00","priceCurrency":"BRL"},{"@type":"Offer","price":"12,00","priceCurrency":"BRL"}]`, commerce.StatusUnknown},
		{"aggregate \"from\" price alone", `{"@type":"AggregateOffer","lowPrice":"99.00","priceCurrency":"BRL"}`, commerce.StatusUnknown},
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

// Themes and SEO plugins often describe the same product twice.
func TestBlocksOfOneProductAreCombined(t *testing.T) {
	const pageURL = "https://loja.example/p/fone/135891/"
	block := func(sku, extra, price string) string {
		return `<script type="application/ld+json">{"@type":"Product","sku":"` + sku + `"` + extra + `,
			"offers":{"@type":"Offer","price":"` + price + `","priceCurrency":"BRL"}}</script>`
	}
	other := block("99999", "", "5.00")
	o, err := lookupAt(t, pageURL, "", other+block("135891", "", "199.90")+block("135891", "", "249.90"))
	if err != nil || o.ListPrice.Status != commerce.StatusConflicting || len(o.ListPrice.Candidates) != 2 {
		t.Errorf("blocks that disagree: %+v %v", o.ListPrice, err)
	}
	o, err = lookupAt(t, pageURL, "", other+block("135891", "", "199.90")+block("135891", `,"gtin":"7891234567895"`, "199.90"))
	if err != nil || o.ListPrice.Status != commerce.StatusVerified || o.VariantID != "gtin:7891234567895" {
		t.Errorf("blocks that agree: %s %+v %v", o.VariantID, o.ListPrice, err)
	}
	// Only one block names the page; the other still counts.
	o, err = lookupAt(t, pageURL, "", other+block("135891", `,"url":"`+pageURL+`"`, "199.90")+block("135891", "", "249.90"))
	if err != nil || o.ListPrice.Status != commerce.StatusConflicting {
		t.Errorf("one block with the page url: %+v %v", o.ListPrice, err)
	}
	// However each block writes the page's address, they are the same product.
	for _, u := range []string{"https://loja.example/p/fone/135891", "https://www.loja.example/p/fone/135891/", "http://loja.example/p/fone/135891/", "/p/fone/135891/"} {
		o, err = lookupAt(t, pageURL, "", other+block("135891", `,"url":"`+pageURL+`"`, "199.90")+block("135891", `,"url":"`+u+`"`, "249.90"))
		if err != nil || o.ListPrice.Status != commerce.StatusConflicting {
			t.Errorf("block with url %s: %+v %v", u, o.ListPrice, err)
		}
	}
	// No block names this page: none is preferred.
	o, err = lookupAt(t, pageURL, "", other+block("135891", `,"url":"?cor=preto"`, "199.90")+block("135891", `,"url":"?cor=azul"`, "249.90"))
	if err != nil || o.ListPrice.Status != commerce.StatusConflicting {
		t.Errorf("two variants under one SKU: %+v %v", o.ListPrice, err)
	}
	// One that names another page is another variant.
	o, err = lookupAt(t, pageURL, "", other+block("135891", `,"url":"`+pageURL+`"`, "199.90")+block("135891", `,"url":"?cor=azul"`, "249.90"))
	if err != nil || o.ListPrice.Status != commerce.StatusVerified {
		t.Errorf("block of another page: %+v %v", o.ListPrice, err)
	}
	// An offer's own url with a parameter is still this page.
	variant := `<script type="application/ld+json">{"@type":"Product","sku":"135891",
		"offers":{"@type":"Offer","price":"90.00","priceCurrency":"BRL","url":"%s"}}</script>`
	for u, want := range map[string]commerce.Status{
		"?variant=1":                     commerce.StatusConflicting,
		"https://loja.example/p/outro/7": commerce.StatusVerified,
	} {
		o, err = lookupAt(t, pageURL, "", other+block("135891", `,"url":"`+pageURL+`"`, "100.00")+strings.Replace(variant, "%s", u, 1))
		if err != nil || o.ListPrice.Status != want {
			t.Errorf("offer url %s: %+v %v, want %s", u, o.ListPrice, err, want)
		}
	}
	// One GTIN is one product, whatever SKU each block gives it.
	const gtin = `,"gtin":"7891234567895"`
	o, err = lookupAt(t, pageURL, "", other+block("135891", gtin+`,"url":"`+pageURL+`"`, "100.00")+block("fone-preto", gtin, "90.00"))
	if err != nil || o.ListPrice.Status != commerce.StatusConflicting {
		t.Errorf("two SKUs for one GTIN: %+v %v", o.ListPrice, err)
	}
	// Blocks joined by a third one: SKU only, both, GTIN only.
	o, err = lookupAt(t, pageURL, "", other+block("135891", `,"url":"`+pageURL+`"`, "100.00")+block("", gtin, "90.00")+block("135891", gtin, "100.00"))
	if err != nil || o.ListPrice.Status != commerce.StatusConflicting {
		t.Errorf("blocks joined by a third: %+v %v", o.ListPrice, err)
	}
	// A visit from an ad is a visit to the same page.
	o, err = lookupAt(t, pageURL+"?utm_source=x", "", other+block("135891", gtin, "100.00")+block("fone-preto", gtin+`,"url":"`+pageURL+`"`, "90.00"))
	if err != nil || o.ListPrice.Status != commerce.StatusConflicting {
		t.Errorf("tracking parameter: %+v %v", o.ListPrice, err)
	}
	// Parameters that cannot be parsed still tell variants apart.
	if o, err := lookupAt(t, "https://loja.example/p/fone?cor=azul;tam=42", "", block("azul-42", "", "100.00")+block("preto-42", `,"url":"?cor=preto;tam=42"`, "90.00")); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("another variant was picked: %+v %v", o.ListPrice, err)
	}
	// A placeholder GTIN does not hide a valid one, and two valid ones that
	// differ are two items.
	const zero, valid, otherGTIN = `,"gtin":"0000000000000"`, `,"gtin":"7891234567895"`, `,"gtin":"7891234567888"`
	o, err = lookupAt(t, pageURL, "", other+block("135891", zero, "199.90")+block("135891", valid, "199.90"))
	if err != nil || o.VariantID != "gtin:7891234567895" {
		t.Errorf("placeholder gtin first: %s %v", o.VariantID, err)
	}
	if _, err = lookupAt(t, pageURL, "", other+block("135891", valid, "199.90")+block("135891", otherGTIN, "199.90")); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("two items under one SKU: %v", err)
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

func (f *redirectFetcher) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	resp, err := f.fakeFetcher.Get(ctx, raw, onRedirect)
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

// A deploy that breaks robots.txt for a moment must not block the shop for
// as long as a real rule would.
func TestRobotsServerErrorIsForgottenSoon(t *testing.T) {
	const robots = "https://loja.example/robots.txt"
	f := &fakeFetcher{pages: map[string]page{robots: {503, ""}, productURL: {200, fixture(t)}}}
	now := fetchedAt
	v := New(f)
	v.now = func() time.Time { return now }
	ref := provider.OfferRef{URL: productURL}
	for range 2 { // the second answer comes from the cache
		if _, err := v.LookupOffer(context.Background(), ref); !errors.Is(err, provider.ErrUnavailable) || errors.Is(err, ErrDisallowed) {
			t.Fatalf("err = %v", err)
		}
	}
	if len(f.requested) != 1 {
		t.Fatalf("requests = %v", f.requested)
	}
	f.pages[robots] = page{200, ""}
	now = now.Add(robotsRetry + time.Second)
	if _, err := v.LookupOffer(context.Background(), ref); err != nil {
		t.Fatalf("still blocked after the server recovered: %v", err)
	}
}

func TestRedirectTargetNeedsRobotsPermission(t *testing.T) {
	for _, target := range []string{"https://loja.example/interno/1", "https://outra.example/p/1"} {
		f := &fakeFetcher{
			pages: map[string]page{
				"https://loja.example/robots.txt":  {200, "User-agent: *\nDisallow: /interno/\n"},
				"https://outra.example/robots.txt": {200, "User-agent: *\nDisallow: /\n"},
				target:                             {200, fixture(t)},
			},
			redirects: map[string]string{productURL: target},
		}
		if _, err := lookup(t, f, productURL); !errors.Is(err, ErrDisallowed) {
			t.Errorf("%s: err = %v, want ErrDisallowed", target, err)
		}
		if slices.Contains(f.requested, target) {
			t.Errorf("read %s, which robots.txt forbids", target)
		}
	}
}

func TestMicrodataInsidePageItems(t *testing.T) {
	product := func(attrs, price string) string {
		return `<div itemscope itemtype="https://schema.org/Product"` + attrs + `><span itemprop="name">X</span>
			<div itemprop="offers" itemscope itemtype="https://schema.org/Offer">
			<meta itemprop="price" content="` + price + `"><meta itemprop="priceCurrency" content="BRL"></div></div>`
	}
	want, _ := commerce.Parse("199.90", commerce.BRL)
	for _, wrapper := range []string{"WebPage", "ItemPage"} {
		for _, attrs := range []string{"", ` itemprop="mainEntity"`} {
			o := lookupPage(t, `<body itemscope itemtype="https://schema.org/`+wrapper+`">`+product(` itemprop="relatedItem"`, "9.90")+
				product(attrs, "199.90")+
				`<div itemscope itemtype="https://schema.org/ItemList">`+product("", "5.00")+`</div></body>`)
			if o.ListPrice.Status != commerce.StatusVerified || *o.ListPrice.Value != want {
				t.Errorf("%s%s: price = %+v", wrapper, attrs, o.ListPrice)
			}
		}
	}
}

func TestMicrodataPriceRange(t *testing.T) {
	page := func(price, low, high string) string {
		return `<div itemscope itemtype="https://schema.org/Product"><div itemprop="offers" itemscope itemtype="https://schema.org/AggregateOffer">
			<meta itemprop="price" content="` + price + `"><meta itemprop="lowPrice" content="` + low + `"><meta itemprop="highPrice" content="` + high + `"><meta itemprop="priceCurrency" content="BRL"></div></div>`
	}
	for _, tc := range []struct {
		price, low, high string
		want             commerce.Status
	}{
		{"", "99.90", "499.90", commerce.StatusConflicting},
		{"99.90", "99.90", "499.90", commerce.StatusConflicting},
		{"", "99.90", "99.90", commerce.StatusVerified},
		{"", "99.90", "", commerce.StatusUnknown},
		{"", "899.90", "1,299.90", commerce.StatusUnknown},
	} {
		if o := lookupPage(t, page(tc.price, tc.low, tc.high)); o.ListPrice.Status != tc.want {
			t.Errorf("%s, %s to %s: status %s, want %s", tc.price, tc.low, tc.high, o.ListPrice.Status, tc.want)
		}
	}
}

func TestValuesOfDifferentSellersAreNotMixed(t *testing.T) {
	const a, b = `"seller":{"name":"Vendedor A"}`, `"seller":{"name":"Vendedor B"}`
	const inStock, price = `"availability":"InStock"`, `"price":"100.00","priceCurrency":"BRL"`
	for _, tc := range []struct {
		name, first, second string
		merchant            string
		price, stock        commerce.Status
	}{
		{"one has the stock, the other the price", a + "," + inStock, b + "," + price, "loja.example", commerce.StatusUnknown, commerce.StatusUnknown},
		{"one is not named", a + "," + inStock, price, "loja.example", commerce.StatusUnknown, commerce.StatusUnknown},
		{"both state the same", a + "," + inStock + "," + price, b + "," + inStock + "," + price, "loja.example", commerce.StatusVerified, commerce.StatusVerified},
		{"one seller, written twice", a + "," + inStock, `"seller":" vendedor  A",` + price, "vendedor  A", commerce.StatusVerified, commerce.StatusVerified},
	} {
		o := lookupPage(t, `<script type="application/ld+json">{"@type":"Product","name":"Fone","offers":[{`+tc.first+`},{`+tc.second+`}]}</script>`)
		if o.Merchant.Name != tc.merchant || o.ListPrice.Status != tc.price || o.Stock.Status != tc.stock {
			t.Errorf("%s: merchant %q price %s stock %s", tc.name, o.Merchant.Name, o.ListPrice.Status, o.Stock.Status)
		}
	}
}

const org = "https://schema.org/"

func TestMicrodataMainEntityWins(t *testing.T) {
	item := func(attrs, price string) string {
		return `<div itemscope itemtype="` + org + `Product"` + attrs + `><div itemprop="offers" itemscope itemtype="` + org + `Offer">
			<meta itemprop="price" content="` + price + `"><meta itemprop="priceCurrency" content="BRL"></div></div>`
	}
	for name, body := range map[string]string{
		"unmarked carousel first": item("", "9.90") + item(` itemprop="mainEntity"`, "199.90"),
		"linked page first": `<div itemprop="significantLink" itemscope itemtype="` + org + `WebPage">` + item("", "9.90") + `</div>` +
			item("", "199.90"),
	} {
		o := lookupPage(t, `<body itemscope itemtype="`+org+`WebPage">`+body+`</body>`)
		if o.ListPrice.Value == nil || o.ListPrice.Value.AmountMinor != 19990 {
			t.Errorf("%s: price %+v", name, o.ListPrice)
		}
	}
}

func TestMicrodataRepeatedProperties(t *testing.T) {
	page := func(kind, props string) string {
		return `<div itemscope itemtype="` + org + `Product"><div itemprop="offers" itemscope itemtype="` + org + kind + `">
			<meta itemprop="priceCurrency" content="BRL">` + props + `</div></div>`
	}
	meta := func(name, v string) string { return `<meta itemprop="` + name + `" content="` + v + `">` }
	for _, tc := range []struct {
		name, body   string
		price, stock commerce.Status
	}{
		{"two prices", page("Offer", meta("price", "199.90")+meta("price", "149.90")), commerce.StatusConflicting, commerce.StatusUnknown},
		{"one price twice", page("Offer", meta("price", "199.90")+meta("price", "199.90")+meta("availability", "InStock")), commerce.StatusVerified, commerce.StatusVerified},
		{"two availabilities", page("Offer", meta("price", "199.90")+meta("availability", "OutOfStock")+meta("availability", "InStock")), commerce.StatusVerified, commerce.StatusUnknown},
		{"repeated end of a range", page("AggregateOffer", meta("lowPrice", "99.90")+meta("highPrice", "499.90")+meta("highPrice", "99.90")), commerce.StatusConflicting, commerce.StatusUnknown},
		{"two currencies", page("Offer", meta("price", "199.90")+meta("priceCurrency", "USD")), commerce.StatusUnknown, commerce.StatusUnknown},
	} {
		if o := lookupPage(t, tc.body); o.ListPrice.Status != tc.price || o.Stock.Status != tc.stock {
			t.Errorf("%s: price %s, stock %s", tc.name, o.ListPrice.Status, o.Stock.Status)
		}
	}
}

// The work a page causes must not grow with repeats times size.
func TestHostileMicrodataIsCheap(t *testing.T) {
	offer := `<div itemscope itemtype="` + org + `Product"><div itemprop="offers" itemscope itemtype="` + org + `Offer">`
	filler := func(n int) string { return strings.Repeat("x ", 5000*n) }
	for name, body := range map[string]func(n int) string{
		"repeated names": func(n int) string {
			return offer + `<b itemprop="` + strings.Repeat("price ", 200*n) + `">` + filler(n) + `</b></div></div>`
		},
		"many values": func(n int) string {
			return offer + strings.Repeat(`<b itemprop="price">1`, 4*n) + filler(n) + `</div></div>`
		},
	} {
		t.Run(name, func(t *testing.T) {
			growsWithSize(t, func(n int) {
				if o := lookupPage(t, body(n)); o.ListPrice.Status == commerce.StatusVerified {
					t.Errorf("price %+v", o.ListPrice)
				}
			})
		})
	}
	// Too long to read is not the same as not stated, nor as its beginning.
	o := lookupPage(t, offer+`<meta itemprop="priceCurrency" content="BRL"><b itemprop="price">`+strings.Repeat(" ", maxText-3)+`1999.90</b></div></div>`)
	if o.ListPrice.Status != commerce.StatusUnknown {
		t.Errorf("cut price: %+v", o.ListPrice)
	}
}

func TestWhatCannotBeReadIsNotGuessed(t *testing.T) {
	offers := func(availability string) string {
		return `<script type="application/ld+json">{"@type":"Product","name":"Fone","offers":[
			{"@type":"Offer","price":"100.00","priceCurrency":"BRL","availability":"https://schema.org/InStock"},
			{"@type":"Offer","price":"100.00","priceCurrency":"BRL","availability":"` + availability + `"}]}</script>`
	}
	if o := lookupPage(t, offers("Esgotado")); o.Stock.Status != commerce.StatusUnknown {
		t.Errorf("one availability not understood: %+v", o.Stock)
	}
	if o := lookupPage(t, offers("InStock")); o.Stock.Status != commerce.StatusVerified {
		t.Errorf("both in stock: %+v", o.Stock)
	}
	price := func(markup string) commerce.Field[commerce.Money] {
		return lookupPage(t, `<div itemscope itemtype="https://schema.org/Product"><b itemprop="name">Fone</b>
			<div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><meta itemprop="priceCurrency" content="BRL">
			<span itemprop="price">`+markup+`</span></div></div>`).ListPrice
	}
	if p := price("1999<sup>90</sup>"); p.Status != commerce.StatusUnknown {
		t.Errorf("cents in their own element: %+v", p)
	}
	if p := price("1999<sup>.90</sup>"); p.Status != commerce.StatusVerified || p.Value.AmountMinor != 199990 {
		t.Errorf("price in two elements: %+v", p)
	}
}

// The page is untrusted: thousands of blocks must not cost quadratic time.
func TestManyBlocksOfOneProductAreCheap(t *testing.T) {
	const pageURL = "https://loja.example/p/fone/135891/"
	growsWithSize(t, func(n int) {
		body := strings.Repeat(`<script type="application/ld+json">{"@type":"Product","sku":"135891","gtin":"7891234567895"}</script>`, 150*n)
		if _, err := lookupAt(t, pageURL, "", body); err != nil {
			t.Fatal(err)
		}
	})
}

// A page can say until when its price holds. After that it is an old price,
// even on a page read right now.
func TestPriceWithAnEnd(t *testing.T) {
	read := time.Date(2026, 12, 31, 22, 0, 0, 0, time.FixedZone("", -3*3600))
	for until, want := range map[string]commerce.Status{
		"2026-12-31":               commerce.StatusVerified, // the whole day, in Brazil
		"2026-12-30":               commerce.StatusStale,
		"2027-01-04T17:00:00.000Z": commerce.StatusVerified,
		"2026-12-31T23:00:00Z":     commerce.StatusStale,
		"2026-12-31T21:59:59":      commerce.StatusStale, // no zone: Brazil's
		"30/12/2026":               commerce.StatusStale,
		"2020-01-01 23:59:59":      commerce.StatusStale,
		"2020-01-01T23:59:59-0300": commerce.StatusStale,
		"2020-01-01T23:59":         commerce.StatusStale,
		"amanhã":                   commerce.StatusVerified,
		"":                         commerce.StatusVerified,
	} {
		p := ldProduct{name: "Fone", offers: []ldOffer{{price: "250.00", currency: "BRL", until: until}}}
		u, _ := url.Parse(productURL)
		if o := toOffer(p, egress.Response{URL: u, FetchedAt: read}, commerce.MethodJSONLD); o.ListPrice.Status != want || amount(o.ListPrice) != 25000 {
			t.Errorf("%q: %+v, want %s", until, o.ListPrice, want)
		}
	}
}

func TestMicrodataPriceWithAnEnd(t *testing.T) {
	o := lookupPage(t, `<div itemscope itemtype="https://schema.org/Product"><span itemprop="name">Fone</span><div itemprop="offers" itemscope itemtype="https://schema.org/Offer">
		<meta itemprop="price" content="250.00"><meta itemprop="priceCurrency" content="BRL"><meta itemprop="priceValidUntil" content="2020-01-01"></div></div>`)
	if o.ListPrice.Status != commerce.StatusStale {
		t.Errorf("list price = %+v", o.ListPrice)
	}
}

// Who makes the item, and the store's own code for it, tell products apart
// where titles do not.
func TestBrandAndSKU(t *testing.T) {
	const offers = `"offers":{"@type":"Offer","price":"1.00","priceCurrency":"BRL"}`
	for name, body := range map[string]string{
		"JSON-LD": `<script type="application/ld+json">{"@type":"Product","name":"X","brand":{"@type":"Brand","name":"Zentro"},"sku":"4711",` + offers + `}</script>`,
		"two blocks": `<script type="application/ld+json">[{"@type":"Product","name":"X","sku":"4711","url":"/p/fone-exemplo",` + offers + `},
			{"@type":"Product","brand":"Zentro","sku":"4711",` + offers + `}]</script>`,
		"microdata": `<div itemscope itemtype="https://schema.org/Product"><span itemprop="name">X</span><span itemprop="brand">Zentro</span>
			<div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><meta itemprop="price" content="1.00"><meta itemprop="priceCurrency" content="BRL"></div></div>`,
	} {
		o := lookupPage(t, body)
		if o.Brand == nil || *o.Brand.Value != "Zentro" {
			t.Errorf("%s: brand %+v", name, o.Brand)
		}
		if name != "microdata" && (o.SKU == nil || *o.SKU.Value != "4711") {
			t.Errorf("%s: sku %+v", name, o.SKU)
		}
	}
	if o := lookupPage(t, `<script type="application/ld+json">{"@type":"Product","name":"X",`+offers+`}</script>`); o.Brand != nil || o.SKU != nil {
		t.Errorf("made up: brand %+v, sku %+v", o.Brand, o.SKU)
	}
}
