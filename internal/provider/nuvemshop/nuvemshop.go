// Package nuvemshop searches one store of the platform Nuvemshop through the MCP
// endpoint that every store has for agents of shoppers, without a key:
// https://nuvemshop.dev/en-US/ai-agents/storefront-mcp.
package nuvemshop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/storefront"
)

// PerMinute is how many calls a store takes, from all of its clients together.
const PerMinute = 200

// most is the largest answer. It costs the same call as a small one.
const most = 20

// Store implements provider.Searcher.
type Store struct{ storefront.Endpoint }

// New returns the store at host.
func New(host string, post storefront.Poster, robots storefront.Robots) *Store {
	return &Store{storefront.Endpoint{
		Platform: "nuvemshop", Host: host, Path: "/api/mcp", Post: post, Robots: robots,
		TermsURL: "https://nuvemshop.dev/en-US/ai-agents/storefront-mcp",
	}}
}

type arguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// answer has what is used of it. Its "instructions" tell a model how to talk to
// people, and its "near_matches" do not fit what was asked.
type answer struct {
	Products []json.RawMessage `json:"products"`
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

// Search asks the store once.
func (s *Store) Search(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	r, err := s.Call(ctx, "search_products", arguments{q.Text, most})
	if err != nil {
		return nil, err
	}
	var a answer
	if err := json.Unmarshal(r.Structured, &a); err != nil || a.Products == nil {
		return nil, storefront.NoAnswer()
	}
	var offers []commerce.Offer
	var bad error
	for _, raw := range a.Products {
		of, err := s.offers(raw, r.At)
		offers = append(offers, of...)
		bad = cmp.Or(bad, err)
	}
	return storefront.Outcome(offers, bad)
}

func (s *Store) offers(raw json.RawMessage, at time.Time) ([]commerce.Offer, error) {
	var p product
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("nuvemshop: unexpected product: %w", err)
	}
	if p.Published != nil && !*p.Published {
		return nil, nil
	}
	page, err := s.Page(p.URL)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(p.Name)
	if p.ID == "" || name == "" || len(p.Variants) == 0 {
		return nil, errors.New("nuvemshop: a product has no id, name or variant")
	}
	var out []commerce.Offer
	for _, v := range p.Variants {
		if v.ID == "" {
			return out, errors.New("nuvemshop: a variant has no id")
		}
		o, ev := s.Offer(page, title(name, v.Properties), at, p.ID, v.ID)
		o.VariantID = "nuvemshop:" + s.Domain() + ":" + v.ID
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

func title(name string, properties map[string]string) string {
	var of []string
	for k, v := range properties {
		if k, v = strings.TrimSpace(k), strings.TrimSpace(v); v != "" {
			of = append(of, strings.TrimPrefix(k+": "+v, ": "))
		}
	}
	slices.Sort(of)
	return storefront.Title(name, of...)
}

// charged is not ok when a price cannot be read.
func (v variant) charged() (commerce.Money, bool) {
	price, ok := v.Price.read()
	if !ok {
		return commerce.Money{}, false
	}
	var sale commerce.Money
	if v.Sale != nil {
		if sale, ok = v.Sale.read(); !ok {
			return commerce.Money{}, false
		}
	}
	return storefront.Charged(price, sale)
}

func (m *money) read() (commerce.Money, bool) {
	if m == nil || m.Currency != string(commerce.BRL) {
		return commerce.Money{}, false
	}
	v, err := commerce.Parse(strings.Trim(string(m.Amount), `"`), commerce.BRL)
	return v, err == nil
}
