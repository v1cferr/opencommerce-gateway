// Package nuvemshop searches one store of the platform Nuvemshop through the MCP
// endpoint that every store has for agents of shoppers, without a key:
// https://nuvemshop.dev/en-US/ai-agents/storefront-mcp.
package nuvemshop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// PerMinute is how many calls a store takes, from all of its clients together.
const PerMinute = 200

// most is the largest answer. It costs the same call as a small one.
const most = 20

// Poster sends a request to the store.
type Poster interface {
	Post(ctx context.Context, rawURL string, body []byte) (egress.Response, error)
}

// Robots says if the store lets programs use an address.
type Robots interface {
	Allowed(ctx context.Context, u *url.URL) error
}

// Store implements provider.Searcher.
type Store struct {
	host, domain string
	post         Poster
	robots       Robots
}

// New returns the store at host.
func New(host string, post Poster, robots Robots) *Store {
	return &Store{host: host, domain: strings.TrimPrefix(host, "www."), post: post, robots: robots}
}

// Info describes the provider.
func (s *Store) Info() provider.Info {
	return provider.Info{
		ID: "store-" + strings.ReplaceAll(s.domain, ".", "-"), Name: s.domain, Kind: provider.KindMCP,
		TermsURL: "https://nuvemshop.dev/en-US/ai-agents/storefront-mcp",
	}
}

type call struct {
	Version string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  params `json:"params"`
}

type params struct {
	Name      string    `json:"name"`
	Arguments arguments `json:"arguments"`
}

type arguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// answer has what is used of it. Its "instructions" tell a model how to talk to
// people, and its "near_matches" do not fit what was asked.
type answer struct {
	Result *struct {
		IsError bool `json:"isError"`
		Content struct {
			Products []json.RawMessage `json:"products"`
		} `json:"structuredContent"`
	} `json:"result"`
}

type product struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"product_url"`
	Published *bool     `json:"published"`
	Variants  []variant `json:"variants"`
}

type variant struct {
	ID         string            `json:"id"`
	Properties map[string]string `json:"properties"`
	Price      *money            `json:"price"`
	Sale       *money            `json:"promotional_price"`
	Stock      string            `json:"stock_availability"`
}

type money struct {
	Amount   json.RawMessage `json:"amount"` // a text, or a number
	Currency string          `json:"currency"`
}

// Search asks the store once. The name of the tool is fixed: others of the same
// endpoint change a cart.
func (s *Store) Search(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	to := &url.URL{Scheme: "https", Host: s.host, Path: "/api/mcp"}
	if err := s.robots.Allowed(ctx, to); err != nil {
		return nil, err
	}
	body, err := json.Marshal(call{"2.0", 1, "tools/call", params{"search_products", arguments{q.Text, most}}})
	if err != nil {
		return nil, err
	}
	resp, err := s.post.Post(ctx, to.String(), body)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, provider.ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: HTTP %d", provider.ErrUnavailable, resp.StatusCode)
	}
	var a answer
	if err := json.Unmarshal(message(resp.Body), &a); err != nil || a.Result == nil || a.Result.IsError || a.Result.Content.Products == nil {
		return nil, fmt.Errorf("%w: the store did not answer the search", provider.ErrUnavailable)
	}
	var offers []commerce.Offer
	var bad error
	for _, raw := range a.Result.Content.Products {
		of, err := s.offers(raw, resp)
		offers = append(offers, of...)
		bad = cmp.Or(bad, err)
	}
	switch {
	case bad != nil && len(offers) == 0:
		return nil, bad
	case bad != nil:
		return offers, fmt.Errorf("%w: %w", provider.ErrPartial, bad)
	case len(offers) == 0:
		return nil, provider.ErrNotFound
	}
	return offers, nil
}

// message is the JSON of an answer that may come as an event, in lines of data.
func message(body []byte) []byte {
	if b := bytes.TrimSpace(body); bytes.HasPrefix(b, []byte("{")) {
		return b
	}
	var out []byte
	for l := range bytes.Lines(body) {
		if d, ok := bytes.CutPrefix(l, []byte("data:")); ok {
			out = append(out, d...)
		}
	}
	return out
}

func (s *Store) offers(raw json.RawMessage, resp egress.Response) ([]commerce.Offer, error) {
	var p product
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("nuvemshop: unexpected product: %w", err)
	}
	if p.Published != nil && !*p.Published {
		return nil, nil
	}
	page, err := url.Parse(p.URL)
	if err != nil || page.Scheme != "https" || page.User != nil || strings.TrimPrefix(strings.ToLower(page.Host), "www.") != s.domain {
		return nil, errors.New("nuvemshop: a product has no page in the store")
	}
	name := strings.TrimSpace(p.Name)
	if p.ID == "" || name == "" || len(p.Variants) == 0 {
		return nil, errors.New("nuvemshop: a product has no id, name or variant")
	}
	id, at := s.Info().ID, resp.FetchedAt.UTC()
	var out []commerce.Offer
	for _, v := range p.Variants {
		if v.ID == "" {
			return out, errors.New("nuvemshop: a variant has no id")
		}
		ev := "ev-" + v.ID
		known := commerce.Known(commerce.StatusVerified, title(name, v.Properties), ev)
		o := commerce.Offer{
			SchemaVersion: commerce.SchemaVersion,
			ID:            "nuvemshop:" + s.domain + ":" + p.ID + ":" + v.ID,
			VariantID:     "nuvemshop:" + s.domain + ":" + v.ID,
			Merchant:      commerce.Merchant{ID: s.domain, Name: s.domain, Domain: s.domain},
			URL:           page.String(),
			Title:         &known,
			ObservedAt:    at,
			ListPrice:     commerce.Unknown[commerce.Money](),
			PixPrice:      commerce.Unknown[commerce.Money](),
			Installments:  commerce.Unknown[commerce.InstallmentPlan](),
			Stock:         commerce.Unknown[commerce.StockState](),
			Evidence:      []commerce.Evidence{{ID: ev, ProviderID: id, SourceURL: page.String(), RetrievedAt: at, Method: commerce.MethodOfficialAPI}},
		}
		if m, ok := v.charged(); ok {
			o.ListPrice = commerce.Known(commerce.StatusVerified, m, ev)
		}
		switch v.Stock {
		case "in_stock":
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, ev)
		case "out_of_stock":
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, ev)
		}
		out = append(out, o)
	}
	return out, nil
}

// title says which variant it is, as a person has to choose it on the page.
func title(name string, properties map[string]string) string {
	var of []string
	for k, v := range properties {
		if k, v = strings.TrimSpace(k), strings.TrimSpace(v); v != "" {
			of = append(of, strings.TrimPrefix(k+": "+v, ": "))
		}
	}
	if len(of) == 0 {
		return name
	}
	slices.Sort(of)
	return name + " (" + strings.Join(of, ", ") + ")"
}

// charged is the price now. A store without a sale may say that its price on
// sale is 0.00. One that is above the normal price contradicts it: not ok.
func (v variant) charged() (commerce.Money, bool) {
	price, ok := v.Price.read()
	if !ok || price.AmountMinor <= 0 {
		return commerce.Money{}, false
	}
	if v.Sale == nil {
		return price, true
	}
	sale, ok := v.Sale.read()
	switch {
	case !ok || sale.AmountMinor < 0 || sale.AmountMinor > price.AmountMinor:
		return commerce.Money{}, false
	case sale.AmountMinor == 0:
		return price, true
	}
	return sale, true
}

func (m *money) read() (commerce.Money, bool) {
	if m == nil || m.Currency != string(commerce.BRL) {
		return commerce.Money{}, false
	}
	v, err := commerce.Parse(strings.Trim(string(m.Amount), `"`), commerce.BRL)
	return v, err == nil
}
