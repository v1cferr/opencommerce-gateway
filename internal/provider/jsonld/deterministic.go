package jsonld

import (
	"bytes"
	"encoding/json"
	"strings"

	"golang.org/x/net/html"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// extract tries the formats merchants publish for machines, most
// structured first: JSON-LD, then schema.org microdata, then OpenGraph
// product meta tags. The first format that yields a Product wins; formats
// are not mixed, so every value on an offer comes from one statement.
func extract(page []byte) ([]ldProduct, commerce.Method) {
	if ps, _ := extractProducts(page); len(ps) > 0 {
		return ps, commerce.MethodJSONLD
	}
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, ""
	}
	if ps := microdata(doc); len(ps) > 0 {
		return ps, commerce.MethodDeterministic
	}
	if p, ok := openGraph(doc); ok {
		return []ldProduct{p}, commerce.MethodDeterministic
	}
	return nil, ""
}

// --- schema.org microdata ---

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return strings.TrimSpace(a.Val), true
		}
	}
	return "", false
}

func isType(n *html.Node, want string) bool {
	if _, scope := attr(n, "itemscope"); !scope {
		return false
	}
	t, _ := attr(n, "itemtype")
	for _, s := range strings.Fields(t) {
		if strings.HasSuffix(s, "schema.org/"+want) {
			return true
		}
	}
	return false
}

// microdata returns the page's own Product scopes: top-level ones, and those
// directly inside an item that describes the page itself, as when <body> is
// a WebPage. A Product nested inside any other item (a "related products"
// carousel, say) is not the page's product and is ignored.
func microdata(n *html.Node) []ldProduct {
	var out []ldProduct
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if isType(n, "Product") {
				if name, ok := attr(n, "itemprop"); !ok || strings.EqualFold(name, "mainEntity") {
					out = append(out, microProduct(n))
				}
				return
			}
			if _, scope := attr(n, "itemscope"); scope && !isType(n, "WebPage") && !isType(n, "ItemPage") {
				return // some other item: its contents belong to it
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

type prop struct {
	name  string
	node  *html.Node
	scope bool
}

// props lists the itemprops that belong to scope itself, without
// descending into nested items.
func props(scope *html.Node) []prop {
	var out []prop
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			_, nested := attr(c, "itemscope")
			if names, ok := attr(c, "itemprop"); ok {
				for _, name := range strings.Fields(names) {
					out = append(out, prop{name, c, nested})
				}
			}
			if !nested {
				walk(c)
			}
		}
	}
	walk(scope)
	return out
}

// value is a non-scope property's value, per the microdata spec.
func value(n *html.Node) string {
	if v, ok := attr(n, "content"); ok {
		return v
	}
	switch n.Data {
	case "a", "link", "area":
		v, _ := attr(n, "href")
		return v
	case "meta":
		return ""
	case "data", "meter":
		v, _ := attr(n, "value")
		return v
	case "time":
		if v, ok := attr(n, "datetime"); ok {
			return v
		}
	}
	return strings.Join(strings.Fields(text(n)), " ")
}

func text(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(text(c))
	}
	return b.String()
}

func microProduct(scope *html.Node) ldProduct {
	var p ldProduct
	for _, pr := range props(scope) {
		switch pr.name {
		case "name":
			if !pr.scope && p.name == "" {
				p.name = value(pr.node)
			}
		case "brand":
			if p.brand == "" {
				p.brand = scopeName(pr)
			}
		case "gtin13", "gtin14", "gtin12", "gtin8", "gtin":
			if !pr.scope && p.gtin == "" {
				p.gtin = value(pr.node)
			}
		case "offers":
			if pr.scope {
				p.offers = append(p.offers, microOffer(pr.node)...)
			}
		}
	}
	return p
}

func scopeName(pr prop) string {
	if !pr.scope {
		return value(pr.node)
	}
	for _, c := range props(pr.node) {
		if c.name == "name" && !c.scope {
			return value(c.node)
		}
	}
	return ""
}

func microOffer(scope *html.Node) []ldOffer {
	var o ldOffer
	var low, high string
	for _, pr := range props(scope) {
		switch pr.name {
		case "price":
			o.price = json.Number(value(pr.node))
		case "lowPrice":
			low = value(pr.node)
		case "highPrice":
			high = value(pr.node)
		case "priceCurrency":
			o.currency = value(pr.node)
		case "availability":
			o.availability = value(pr.node)
		case "seller":
			o.seller = scopeName(pr)
		}
	}
	if o.price == "" && isType(scope, "AggregateOffer") {
		return priceRange(o, json.Number(low), json.Number(high))
	}
	return []ldOffer{o}
}

// --- OpenGraph product meta tags ---

// openGraph reads <meta property="product:price:amount"> and friends.
// It yields a product only when a price amount is stated.
func openGraph(doc *html.Node) (ldProduct, bool) {
	meta := map[string]string{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "meta" {
			key, ok := attr(n, "property")
			if !ok {
				key, _ = attr(n, "name")
			}
			key = strings.ToLower(key)
			if v, ok := attr(n, "content"); ok && key != "" {
				if _, seen := meta[key]; !seen {
					meta[key] = v
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	amount := first(meta, "product:price:amount", "og:price:amount")
	if amount == "" {
		return ldProduct{}, false
	}
	return ldProduct{
		name: first(meta, "og:title"),
		offers: []ldOffer{{
			price:        json.Number(amount),
			currency:     first(meta, "product:price:currency", "og:price:currency"),
			availability: ogAvailability(first(meta, "product:availability", "og:availability")),
		}},
	}, true
}

func first(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

// ogAvailability maps OpenGraph's free-form values to schema.org names
// understood by availability(); anything else stays unknown.
func ogAvailability(s string) string {
	switch strings.ReplaceAll(strings.ToLower(s), " ", "") {
	case "instock", "available":
		return "InStock"
	case "outofstock", "oos", "unavailable":
		return "OutOfStock"
	case "preorder", "pending", "availablefororder":
		return "PreOrder"
	}
	return ""
}
