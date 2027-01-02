package jsonld

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

const shelf = "https://www.loja.example/hardware/ssd"

func listing(t *testing.T, robots, body string) ([]Listed, error) {
	t.Helper()
	f := &fakeFetcher{pages: map[string]page{
		"https://www.loja.example/robots.txt": {200, robots},
		shelf:                                 {200, body},
	}}
	u, err := url.Parse(shelf)
	if err != nil {
		t.Fatal(err)
	}
	return New(f).Listing(context.Background(), u)
}

type want struct{ url, name, price string }

func check(t *testing.T, got []Listed, wants ...want) {
	t.Helper()
	if len(got) != len(wants) {
		t.Fatalf("%d products, want %d: %+v", len(got), len(wants), got)
	}
	for i, w := range wants {
		price := ""
		if got[i].Price != nil {
			price = got[i].Price.String()
		}
		if got[i].URL != w.url || got[i].Name != w.name || price != w.price {
			t.Errorf("%d: %q %q %q, want %+v", i, got[i].URL, got[i].Name, price, w)
		}
	}
}

// Three ways in which stores describe a page of many products.
func TestListingOfStructuredData(t *testing.T) {
	for name, body := range map[string]string{
		"a product in each block": `
<script type="application/ld+json">{"@type":"Product","name":"SSD Exemplo 1TB &quot;X&quot;","offers":{"url":"https://www.loja.example/p/1/ssd-a?entry_path=category&amp;c=1","price":"500.10","priceCurrency":"BRL"}}</script>
<script type="application/ld+json">{"@type":"Product","name":"SSD Exemplo 2TB","offers":{"url":"/p/2/ssd-b","price":900,"priceCurrency":"BRL"}}</script>`,
		"a list of products": `
<script type="application/ld+json">{"@type":"ItemList","itemListElement":[
 {"@type":"ListItem","item":{"@type":"Product","name":"SSD Exemplo 1TB &quot;X&quot;","@id":"https://www.loja.example/p/1/ssd-a?entry_path=category&amp;c=1","offers":{"@type":"AggregateOffer","lowPrice":500.10,"highPrice":550,"priceCurrency":"BRL"}}},
 {"@type":"ListItem","item":{"@type":"Product","name":"SSD Exemplo 2TB","url":"https://loja.example/p/2/ssd-b","offers":{"price":"900","priceCurrency":"BRL"}}}]}</script>`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := listing(t, "", body)
			if err != nil {
				t.Fatal(err)
			}
			second := "https://www.loja.example/p/2/ssd-b"
			if name == "a list of products" {
				second = "https://loja.example/p/2/ssd-b"
			}
			check(t, got,
				want{"https://www.loja.example/p/1/ssd-a?entry_path=category&c=1", `SSD Exemplo 1TB "X"`, "BRL 500.10"},
				want{second, "SSD Exemplo 2TB", "BRL 900.00"})
		})
	}
	got, err := listing(t, "", `<script type="application/ld+json">{"@type":"CollectionPage","mainEntity":{"@type":"ItemList","itemListElement":[
 {"@type":"ListItem","url":"https://www.loja.example/ssd-a.html"},{"@type":"ListItem","url":"https://www.loja.example/ssd-b.html"},
 {"@type":"ListItem","url":"https://outra.example/ssd-c.html"},{"@type":"ListItem","url":"javascript:alert(1)"}]}}</script>`)
	if err != nil {
		t.Fatal(err)
	}
	check(t, got, want{"https://www.loja.example/ssd-a.html", "", ""}, want{"https://www.loja.example/ssd-b.html", "", ""})
}

// Without structured data the links say what is on the shelf. The prices next
// to them are not read: they may be of an instalment.
func TestListingOfLinks(t *testing.T) {
	got, err := listing(t, "", `<nav><a href="/hardware">Hardware</a><a href="/conta">Minha conta</a></nav>
<div><a href="/p/1/ssd-a"><img alt="x"></a><h3><a href="/p/1/ssd-a" title="t"> SSD  Exemplo <b>1TB</b></a></h3><b>12x R$ 50,00</b></div>
<div><a href="https://www.loja.example/p/2/ssd-b#fotos">SSD Exemplo 2TB<script>x()</script></a></div>
<div><a href="https://outra.example/p/3">SSD Exemplo 3TB</a></div>`)
	if err != nil {
		t.Fatal(err)
	}
	check(t, got, want{"https://www.loja.example/p/1/ssd-a", "SSD Exemplo 1TB", ""}, want{"https://www.loja.example/p/2/ssd-b", "SSD Exemplo 2TB", ""})
}

func TestListingRefusals(t *testing.T) {
	if _, err := listing(t, "User-agent: *\nDisallow: /hardware\n", ""); !errors.Is(err, ErrDisallowed) {
		t.Errorf("closed by robots.txt: %v", err)
	}
	one := `<script type="application/ld+json">{"@type":"Product","name":"SSD Exemplo","offers":{"url":"/p/1","price":"5","priceCurrency":"BRL"}}</script>`
	if got, err := listing(t, "", one); !errors.Is(err, provider.ErrNotFound) {
		t.Errorf("the page of one product is no list: %v, %v", got, err)
	}
	dollars := `<script type="application/ld+json">[{"@type":"Product","name":"A","offers":{"url":"/p/1","price":"5","priceCurrency":"USD"}},{"@type":"Product","name":"B","offers":{"url":"/p/2","price":"-5","priceCurrency":"BRL"}}]</script>`
	got, err := listing(t, "", dollars)
	if err != nil {
		t.Fatal(err)
	}
	check(t, got, want{"https://www.loja.example/p/1", "A", ""}, want{"https://www.loja.example/p/2", "B", ""})
}

func TestPaceThatTheStoreAsksFor(t *testing.T) {
	for robots, secs := range map[string]float64{
		"User-agent: *\nCrawl-delay: 5\n":                                                     5,
		"User-agent: Pinterest\nCrawl-delay: 5\n":                                             0,
		"User-agent: *\nCrawl-delay: 5\n\nUser-agent: OpenCommerceGatewayBot\nAllow: /\n":     0,
		"User-agent: *\nCrawl-delay: 5\n\nUser-agent: OpenCommerceGatewayBot\nCrawl-delay: 9": 9,
	} {
		f := &fakeFetcher{pages: map[string]page{"https://www.loja.example/robots.txt": {200, robots}}}
		v := New(f)
		u, _ := url.Parse(shelf)
		if d := v.Pace(u); d != 0 {
			t.Errorf("before the rules are known: %v", d)
		}
		if err := v.Allowed(context.Background(), u); err != nil {
			t.Fatal(err)
		}
		if d := v.Pace(u); d.Seconds() != secs {
			t.Errorf("%q: %v", robots, d)
		}
	}
}
