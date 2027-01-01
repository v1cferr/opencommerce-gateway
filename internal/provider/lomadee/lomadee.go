// Package lomadee searches products through the official Lomadee Affiliate
// API (https://docs.lomadee.com.br). It needs an affiliate API key with
// product-read scope; the gateway never scrapes Lomadee or its retailers.
package lomadee

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// ID is the provider ID.
const ID = "lomadee"

// BaseURL is the production host named by the docs for new integrations.
const BaseURL = "https://api.lomadee.com.br"

// RatePerMinute is the documented limit of GET /affiliate/products.
const RatePerMinute = 10

// FreshFor is how long a product's updatedAt counts as current. Older
// data is reported as stale, not verified.
const FreshFor = 24 * time.Hour

const maxBody = 4 << 20

// Client implements provider.Searcher.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
	now     func() time.Time
}

// Option customizes a Client.
type Option func(*Client)

// WithBaseURL points the client at another host (tests, sandbox).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimSuffix(u, "/") } }

// WithClock replaces time.Now (tests).
func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

// New returns a Client. apiKey is sent only in the x-api-key header.
func New(apiKey string, opts ...Option) *Client {
	c := &Client{baseURL: BaseURL, apiKey: apiKey, now: time.Now, http: &http.Client{
		Timeout: 10 * time.Second,
		// net/http would repeat x-api-key to whatever host a redirect
		// names. The API does not redirect, so a 3xx is an error.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Info describes the provider.
func (c *Client) Info() provider.Info {
	return provider.Info{
		ID: ID, Name: "Lomadee Affiliate API", Kind: provider.KindOfficialAPI,
		TermsURL: "https://docs.lomadee.com.br/api-reference/introduction",
	}
}

// --- wire types of GET /affiliate/products, as it answered on 2027-01-01 ---

type productsResponse struct {
	Data []json.RawMessage `json:"data"` // each a product
}

// id is a string for some stores, and a number for others.
type id string

func (i *id) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err == nil {
		*i = id(n)
		return nil
	}
	return json.Unmarshal(b, (*string)(i))
}

type product struct {
	ID        id        `json:"id"`
	Available *bool     `json:"available"`
	UpdatedAt time.Time `json:"updatedAt"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Options   []option  `json:"options"`
}

type option struct {
	ID        id        `json:"id"`
	EAN       string    `json:"ean"`
	Name      string    `json:"name"`
	Available *bool     `json:"available"`
	Seller    string    `json:"seller"`
	Pricing   []pricing `json:"pricing"`
}

type pricing struct {
	ListPrice json.Number `json:"listPrice"` // "from" price; not mapped
	Price     json.Number `json:"price"`
}

// amount is the price. The documentation says integers in cents, and the API
// sends reais, with decimals when there are any. So a fraction in either
// number shows the unit, and without one the price is not known: it could be
// wrong by 100 times.
func (p pricing) amount() (commerce.Money, bool) {
	if !strings.Contains(string(p.Price)+string(p.ListPrice), ".") {
		return commerce.Money{}, false
	}
	m, err := commerce.Parse(string(p.Price), commerce.BRL)
	return m, err == nil && m.AmountMinor > 0
}

// Search runs GET /affiliate/products?search=...
func (c *Client) Search(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	v := url.Values{"search": {q.Text}, "limit": {strconv.Itoa(limit)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/affiliate/products?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	if err := statusErr(resp.StatusCode); err != nil {
		return nil, err
	}
	var pr productsResponse
	if err := json.Unmarshal(body, &pr); err != nil {
		return nil, fmt.Errorf("lomadee: unexpected response: %w", err)
	}
	retrievedAt := c.now().UTC()
	var (
		offers []commerce.Offer
		unread error
	)
	for _, raw := range pr.Data {
		var p product
		if err := json.Unmarshal(raw, &p); err != nil {
			unread = fmt.Errorf("lomadee: unexpected product: %w", err)
			continue
		}
		offers = append(offers, c.toOffers(p, req.URL.Redacted(), retrievedAt)...)
	}
	switch {
	case len(offers) == 0 && unread != nil:
		return nil, unread
	case len(offers) == 0:
		return nil, provider.ErrNotFound
	case unread != nil:
		return offers, fmt.Errorf("%w: %w", provider.ErrPartial, unread)
	}
	return offers, nil
}

func statusErr(code int) error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusTooManyRequests:
		return provider.ErrRateLimited
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		// The body is not echoed: it could reflect request data.
		return fmt.Errorf("%w: API key rejected or missing scope (HTTP %d)", provider.ErrUnavailable, code)
	case code >= 500:
		return fmt.Errorf("%w: HTTP %d", provider.ErrUnavailable, code)
	}
	return fmt.Errorf("lomadee: unexpected HTTP %d", code)
}

// toOffers maps one product to one offer per option (variant + seller).
// Values come from Lomadee's copy of the retailer's catalog, last updated
// at updatedAt: they are verified only while fresh, stale afterwards.
func (c *Client) toOffers(p product, apiURL string, retrievedAt time.Time) []commerce.Offer {
	page, err := url.Parse(p.URL)
	if err != nil || page.Scheme != "https" || page.Host == "" || p.UpdatedAt.IsZero() {
		return nil // no citable source or no observation time: drop
	}
	status := commerce.StatusVerified
	if retrievedAt.Sub(p.UpdatedAt) > FreshFor {
		status = commerce.StatusStale
	}
	domain := strings.TrimPrefix(strings.ToLower(page.Hostname()), "www.")

	var out []commerce.Offer
	for _, opt := range p.Options {
		evID := "ev-lomadee-" + string(p.ID)
		o := commerce.Offer{
			SchemaVersion: commerce.SchemaVersion,
			ID:            "lomadee:" + string(p.ID) + ":" + string(opt.ID),
			VariantID:     "lomadee:" + string(opt.ID),
			Merchant:      commerce.Merchant{ID: domain, Name: firstNonEmpty(opt.Seller, domain), Domain: domain},
			URL:           page.String(),
			ObservedAt:    p.UpdatedAt.UTC(),
			ListPrice:     commerce.Unknown[commerce.Money](),
			PixPrice:      commerce.Unknown[commerce.Money](),
			Installments:  commerce.Unknown[commerce.InstallmentPlan](),
			Stock:         commerce.Unknown[commerce.StockState](),
			Evidence: []commerce.Evidence{{
				ID: evID, ProviderID: ID, SourceURL: page.String(),
				RetrievedAt: retrievedAt, Method: commerce.MethodOfficialAPI,
			}},
		}
		if commerce.ValidGTIN(opt.EAN) {
			o.VariantID = "gtin:" + opt.EAN
		}
		if name := strings.TrimSpace(firstNonEmpty(p.Name, opt.Name)); name != "" {
			t := commerce.Known(status, name, evID)
			o.Title = &t
		}
		o.ListPrice = priceField(opt.Pricing, status, evID)
		if stock, ok := availability(p.Available, opt.Available); ok {
			o.Stock = commerce.Known(status, stock, evID)
		}
		out = append(out, o)
	}
	return out
}

// availability needs both flags to confirm stock, and one explicit false to
// confirm its absence. Anything else is unknown.
func availability(product, option *bool) (commerce.StockState, bool) {
	switch {
	case product != nil && !*product, option != nil && !*option:
		return commerce.StockOutOfStock, true
	case product != nil && option != nil:
		return commerce.StockInStock, true
	}
	return "", false
}

func priceField(ps []pricing, status commerce.Status, evID string) commerce.Field[commerce.Money] {
	var distinct []commerce.Money
	for _, p := range ps {
		m, ok := p.amount()
		if !ok {
			continue
		}
		dup := false
		for _, d := range distinct {
			dup = dup || d == m
		}
		if !dup {
			distinct = append(distinct, m)
		}
	}
	switch len(distinct) {
	case 0:
		return commerce.Unknown[commerce.Money]()
	case 1:
		return commerce.Known(status, distinct[0], evID)
	}
	f := commerce.Field[commerce.Money]{Status: commerce.StatusConflicting}
	for _, m := range distinct {
		f.Candidates = append(f.Candidates, commerce.Candidate[commerce.Money]{Value: m, Evidence: []string{evID}})
	}
	return f
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}
