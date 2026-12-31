package jsonld

import (
	"bytes"
	"encoding/json"
	"slices"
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

// microdata returns the page's own Product scopes: the ones marked as its
// main entity or, when none is, the ones that are not a property of another
// item. It looks at the top level and directly inside an item that describes
// the page itself, as when <body> is a WebPage. A Product nested inside any
// other item (a "related products" carousel, say) is ignored.
func microdata(n *html.Node) []ldProduct {
	var main, plain []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			names := propNames(n)
			if isType(n, "Product") {
				switch {
				case slices.ContainsFunc(names, func(s string) bool { return strings.EqualFold(s, "mainEntity") }):
					main = append(main, n)
				case len(names) == 0:
					plain = append(plain, n)
				}
				return
			}
			// Any other item owns its contents, a page that is only linked
			// from this one included.
			page := isType(n, "WebPage") || isType(n, "ItemPage")
			if _, scope := attr(n, "itemscope"); scope && (!page || len(names) > 0) {
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	if len(main) == 0 {
		main = plain
	}
	out := make([]ldProduct, 0, len(main))
	for _, n := range main {
		out = append(out, microProduct(n))
	}
	return out
}

type prop struct {
	name  string
	node  *html.Node
	scope bool
}

// propNames are the distinct names in n's itemprop.
func propNames(n *html.Node) []string {
	raw, _ := attr(n, "itemprop")
	var out []string
	seen := map[string]bool{}
	for _, name := range strings.Fields(raw) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// maxProps bounds the work one item can cause. No real one comes close; an
// item over it is not read at all, because part of it could mislead.
const maxProps = 1000

// props lists the itemprops that belong to scope itself, without
// descending into nested items.
func props(scope *html.Node) []prop {
	var out []prop
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil && len(out) <= maxProps; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			_, nested := attr(c, "itemscope")
			for _, name := range propNames(c) {
				out = append(out, prop{name, c, nested})
			}
			if !nested {
				walk(c)
			}
		}
	}
	walk(scope)
	if len(out) > maxProps {
		return nil
	}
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
	return text(n)
}

const (
	// maxText bounds the text read for one value.
	maxText = 4 << 10
	// unreadable stands for a longer text. Cutting it could turn 1999.90
	// into 199, and leaving it out would hide that something was stated.
	unreadable = "?"
)

func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			// 1999<sup>90</sup> is not 199990.
			if s := b.String(); s != "" && n.Data != "" && isDigit(s[len(s)-1]) && isDigit(n.Data[0]) {
				b.WriteByte(' ')
			}
			b.WriteString(n.Data[:min(len(n.Data), maxText+1)])
		}
		for c := n.FirstChild; c != nil && b.Len() <= maxText; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	if b.Len() > maxText {
		return unreadable
	}
	return strings.Join(strings.Fields(b.String()), " ")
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
		case "mpn":
			if !pr.scope && p.mpn == "" {
				p.mpn = value(pr.node)
			}
		case "itemCondition":
			if !pr.scope && p.condition == "" {
				p.condition = value(pr.node)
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

// microOffer reads one offer. A property may be repeated, and repeats that
// differ are all kept: several prices, or a price and the ends of a range,
// become one offer each, so toOffer sees the disagreement.
func microOffer(scope *html.Node) []ldOffer {
	got := map[string][]string{}
	for _, pr := range props(scope) {
		var v string
		switch pr.name {
		case "price", "lowPrice", "highPrice", "priceCurrency", "availability", "itemCondition", "priceValidUntil":
			v = value(pr.node)
		case "seller":
			v = scopeName(pr)
		}
		if v != "" && !slices.Contains(got[pr.name], v) {
			got[pr.name] = append(got[pr.name], v)
		}
	}
	only := func(name string) string { // "" when the repeats disagree
		if len(got[name]) == 1 {
			return got[name][0]
		}
		return ""
	}
	base := ldOffer{currency: only("priceCurrency"), seller: only("seller"), condition: only("itemCondition"), until: only("priceValidUntil")}
	prices := got["price"]
	if isType(scope, "AggregateOffer") {
		low, high := got["lowPrice"], got["highPrice"]
		if (len(low) == 0) != (len(high) == 0) {
			prices = nil // half a range: see priceRange
		} else {
			prices = slices.Concat(prices, low, high)
		}
	}
	out := make([]ldOffer, 0, len(prices)+len(got["availability"]))
	for _, p := range prices {
		of := base
		of.price = json.Number(p)
		out = append(out, of)
	}
	for _, a := range got["availability"] {
		of := base
		of.availability = a
		out = append(out, of)
	}
	if len(out) == 0 {
		out = append(out, base)
	}
	return out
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
