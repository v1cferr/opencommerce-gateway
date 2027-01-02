package jsonld

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// Listed is a product on a page of many, such as a category. What the page
// says of it helps to choose which products to read, and is never an offer.
type Listed struct {
	URL   string
	Name  string          // "" when the page does not say
	Price *commerce.Money // nil when the page does not say, or not clearly
}

// maxListed bounds what one page may list.
const maxListed = 500

// Listing reads a page of a store that lists products: from its structured
// data, and without any, from its links. The page of a single product is
// ErrNoProductData.
func (v *Verifier) Listing(ctx context.Context, u *url.URL) ([]Listed, error) {
	if err := v.Allowed(ctx, u); err != nil {
		return nil, err
	}
	resp, err := v.fetch.Get(ctx, u.String(), v.Allowed)
	if err != nil {
		return nil, fmt.Errorf("%w: page unreachable: %w", provider.ErrUnavailable, err)
	}
	if err := statusErr(resp.StatusCode); err != nil {
		return nil, err
	}
	if resp.URL == nil {
		resp.URL = u
	}
	resp.Body = inUTF8(resp.Body)
	l := lister{page: resp.URL, at: map[string]int{}}
	blocks(resp.Body, l.walk)
	if len(l.out) == 0 {
		if doc, err := html.Parse(bytes.NewReader(resp.Body)); err == nil {
			l.links(doc)
		}
	}
	if len(l.out) < 2 {
		return nil, ErrNoProductData
	}
	return l.out, nil
}

// Pace is the time between two requests that the store asks of robots like
// this one, and 0 when it says nothing or its rules were not read yet.
func (v *Verifier) Pace(u *url.URL) time.Duration {
	v.mu.Lock()
	defer v.mu.Unlock()
	if e := v.robots[strings.ToLower(u.Host)]; e.data != nil {
		return e.data.FindGroup(robotsAgent).CrawlDelay
	}
	return 0
}

type lister struct {
	page *url.URL
	out  []Listed
	at   map[string]int // where a page is in out
}

// add keeps a product of this store, once.
func (l *lister) add(raw, name string, price *commerce.Money) {
	// Stores escape the text in their JSON as if it were HTML.
	u, err := l.page.Parse(html.UnescapeString(strings.TrimSpace(raw)))
	if raw == "" || err != nil || u.Scheme != "https" || u.User != nil || len(l.out) == maxListed ||
		strings.TrimPrefix(u.Hostname(), "www.") != strings.TrimPrefix(l.page.Hostname(), "www.") || pagePath(u) == pagePath(l.page) {
		return
	}
	u.Fragment = ""
	name = strings.Join(strings.Fields(html.UnescapeString(name)), " ")
	i, was := l.at[pagePath(u)]
	if !was {
		l.at[pagePath(u)] = len(l.out)
		l.out = append(l.out, Listed{u.String(), name, price})
		return
	}
	if l.out[i].Name == "" {
		l.out[i].Name = name
	}
	if l.out[i].Price == nil {
		l.out[i].Price = price
	}
}

// walk finds the products and lists in a block of structured data.
func (l *lister) walk(n any) {
	switch t := n.(type) {
	case []any:
		for _, x := range t {
			l.walk(x)
		}
	case map[string]any:
		switch {
		case hasType(t, "BreadcrumbList"):
			return
		case hasType(t, "Product"), hasType(t, "ProductGroup"):
			l.product(t)
			return
		case hasType(t, "ListItem"):
			if item, ok := t["item"].(map[string]any); ok {
				l.walk(item)
			} else {
				l.add(str(t["url"]), str(t["name"]), nil)
			}
			return
		}
		for _, k := range []string{"@graph", "mainEntity", "itemListElement"} {
			if x, ok := t[k]; ok {
				l.walk(x)
			}
		}
	}
}

func (l *lister) product(m map[string]any) {
	p := product(m)
	at := p.url
	var lowest *commerce.Money
	for _, o := range p.offers {
		if at == "" {
			at = o.url
		}
		if x, err := commerce.Parse(o.price.String(), commerce.BRL); err == nil && x.AmountMinor > 0 && o.currency == string(commerce.BRL) && (lowest == nil || x.AmountMinor < lowest.AmountMinor) {
			lowest = &x
		}
	}
	if at == "" {
		at = str(m["@id"])
	}
	l.add(at, p.name, lowest)
}

// links takes each address with a text of more than a word or two for a
// product. Who asks knows which of them fit.
func (l *lister) links(n *html.Node) {
	if n.Type == html.ElementNode {
		switch n.Data {
		case "script", "style", "noscript", "template":
			return
		case "a":
			if href, ok := attr(n, "href"); ok {
				if name := visible(n); len(strings.Fields(name)) >= 3 {
					l.add(href, name, nil)
				}
			}
			return
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		l.links(c)
	}
}

// visible is the text that a person sees in n.
func visible(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		for c := n.FirstChild; c != nil && b.Len() <= maxText; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// blocks calls each with every block of JSON-LD on a page.
func blocks(page []byte, each func(any)) {
	z := html.NewTokenizer(bytes.NewReader(page))
	inLD := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			inLD = false
			if string(name) == "script" && hasAttr {
				for {
					k, val, more := z.TagAttr()
					if string(k) == "type" && strings.EqualFold(strings.TrimSpace(string(val)), "application/ld+json") {
						inLD = true
					}
					if !more {
						break
					}
				}
			}
		case html.TextToken:
			if !inLD {
				continue
			}
			inLD = false
			dec := json.NewDecoder(bytes.NewReader(z.Text()))
			dec.UseNumber() // keep "1234.56" exact: never a float
			var doc any
			if err := dec.Decode(&doc); err != nil {
				continue // one broken block must not hide the others
			}
			each(doc)
		}
	}
}
