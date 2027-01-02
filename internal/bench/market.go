package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/egress"
)

// Offer is one product page of an invented store, and the truth about it.
type Offer struct {
	Page  string `json:"page"` // host and path
	Title string `json:"title"`
	MPN   string `json:"mpn,omitempty"`
	GTIN  string `json:"gtin,omitempty"`
	Price string `json:"price"`
	// OtherPrice makes the page contradict itself.
	OtherPrice string `json:"other_price,omitempty"`
	ValidUntil string `json:"valid_until,omitempty"`
	// Shipping is the delivery cost the page states, for all of Brazil or for
	// one state. Without it the page states none.
	Shipping       *string `json:"shipping,omitempty"`
	ShippingRegion string  `json:"shipping_region,omitempty"`
	SoldOut        bool    `json:"sold_out,omitempty"`
	Unlisted       bool    `json:"unlisted,omitempty"` // it has a page, and the store does not list it that day
	Used           bool    `json:"used,omitempty"`
	Text           string  `json:"text,omitempty"` // for visitors
	// InstalmentsTotal is what the stated instalments add up to.
	InstalmentsTotal string `json:"instalments_total,omitempty"`

	// Match: it is the product asked for. Unconfirmed: it is, but its price
	// must not be trusted. Duplicate: another page has the same offer.
	Match       bool `json:"match,omitempty"`
	Unconfirmed bool `json:"unconfirmed,omitempty"`
	Duplicate   bool `json:"duplicate,omitempty"`
	// Fills is the need of a basket that it fills.
	Fills string `json:"fills,omitempty"`
}

// URL is the address of the page.
func (o Offer) URL() string { return "https://" + o.Page }

func (o Offer) host() string { h, _, _ := strings.Cut(o.Page, "/"); return h }

// Market is a set of invented stores that answers like the web. It replaces
// only the network: the gateway reads robots.txt, sitemaps and pages of it.
type Market struct {
	mu       sync.Mutex
	now      func() time.Time
	listed   []Offer // what the sitemaps say
	offers   []Offer // what is there now
	down     []string
	requests int
}

// NewMarket returns the stores of a scenario, as they are in its first step.
func NewMarket(s Scenario, now func() time.Time) *Market {
	m := &Market{now: now}
	for _, st := range s.Steps {
		m.listed = append(m.listed, st.Offers...)
	}
	m.Set(s.Steps[0])
	return m
}

// Set makes the stores what they are in st.
func (m *Market) Set(st Step) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.offers, m.down = st.Offers, st.Down
}

// Requests is how many requests the stores got.
func (m *Market) Requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests
}

// Get implements jsonld.Fetcher.
func (m *Market) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return egress.Response{}, fmt.Errorf("bench: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests++
	r := egress.Response{URL: u, StatusCode: http.StatusNotFound, FetchedAt: m.now()}
	switch {
	case u.Path == "/robots.txt":
		r.StatusCode, r.Body = http.StatusOK, []byte("User-agent: *\nDisallow: /carrinho\nSitemap: https://"+u.Host+"/sitemap.xml\n")
	case u.Path == "/sitemap.xml":
		var b strings.Builder
		b.WriteString("<urlset>")
		for _, o := range m.listed {
			gone := slices.ContainsFunc(m.offers, func(x Offer) bool { return x.Page == o.Page && x.Unlisted })
			if o.host() == u.Host && !gone {
				b.WriteString("<url><loc>" + html.EscapeString(o.URL()) + "</loc></url>")
			}
		}
		r.StatusCode, r.Body = http.StatusOK, []byte(b.String()+"</urlset>")
	case slices.Contains(m.down, u.Host):
		r.StatusCode = http.StatusServiceUnavailable
	default:
		if i := slices.IndexFunc(m.offers, func(o Offer) bool { return o.URL() == raw }); i >= 0 {
			r.StatusCode, r.Body = http.StatusOK, m.offers[i].html()
		}
	}
	return r, nil
}

func (o Offer) html() []byte {
	offer := func(price string) map[string]any {
		x := map[string]any{"@type": "Offer", "price": price, "priceCurrency": "BRL", "availability": "https://schema.org/InStock"}
		if o.SoldOut {
			x["availability"] = "https://schema.org/OutOfStock"
		}
		if o.Used {
			x["itemCondition"] = "https://schema.org/UsedCondition"
		}
		if o.ValidUntil != "" {
			x["priceValidUntil"] = o.ValidUntil
		}
		if o.Shipping != nil {
			to := map[string]any{"@type": "DefinedRegion", "addressCountry": "BR"}
			if o.ShippingRegion != "" {
				to["addressRegion"] = o.ShippingRegion
			}
			x["shippingDetails"] = map[string]any{
				"@type": "OfferShippingDetails", "shippingDestination": to,
				"shippingRate": map[string]any{"@type": "MonetaryAmount", "value": *o.Shipping, "currency": "BRL"},
			}
		}
		return x
	}
	p := map[string]any{"@context": "https://schema.org", "@type": "Product", "name": o.Title, "description": o.Text}
	if o.MPN != "" {
		p["mpn"] = o.MPN
	}
	if o.GTIN != "" {
		p["gtin13"] = o.GTIN
	}
	p["offers"] = offer(o.Price)
	if o.OtherPrice != "" {
		p["offers"] = []any{offer(o.Price), offer(o.OtherPrice)}
	}
	ld, _ := json.Marshal(p) // escapes "<", so a title cannot close the script
	return []byte("<!doctype html><title>" + html.EscapeString(o.Title) + `</title><script type="application/ld+json">` + string(ld) +
		"</script><h1>" + html.EscapeString(o.Title) + "</h1><p>" + html.EscapeString(o.Text) + "</p>")
}
