// Package storefront asks the MCP endpoint that a platform gives to each of its
// stores for the agents of shoppers, and has what the adapters of platforms
// share. It knows no platform, and opens no session: one call is one request.
package storefront

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// Poster sends a request to the store.
type Poster interface {
	Post(ctx context.Context, rawURL string, body []byte) (egress.Response, error)
}

// Robots says if the store lets programs use an address.
type Robots interface {
	Allowed(ctx context.Context, u *url.URL) error
}

// Endpoint is that of one store.
type Endpoint struct {
	Platform string // starts the IDs of its offers
	Host     string
	Path     string
	TermsURL string
	Post     Poster
	Robots   Robots
}

// Domain names the store.
func (e Endpoint) Domain() string { return strings.TrimPrefix(e.Host, "www.") }

// Info describes the store as a provider.
func (e Endpoint) Info() provider.Info {
	return provider.Info{
		ID: "store-" + strings.ReplaceAll(e.Domain(), ".", "-"), Name: e.Domain(), Kind: provider.KindMCP,
		// The platforms invite agents to search, and do not say if the answers may
		// be kept. Until they do, they are not (ADR 0033).
		TermsURL: e.TermsURL, Rule: provider.DataRule{NoStore: true},
	}
}

// Result is what a tool answered, in one of the two places that MCP has for it.
type Result struct {
	Structured json.RawMessage
	Text       []byte
	At         time.Time
}

type call struct {
	Version string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  params `json:"params"`
}

type params struct {
	Name      string `json:"name"`
	Arguments any    `json:"arguments"`
}

// Call asks the store once, if its robots.txt lets programs use the address.
// The tool is a constant of the adapter: others of the same endpoint change a
// cart.
func (e Endpoint) Call(ctx context.Context, tool string, arguments any) (Result, error) {
	to := &url.URL{Scheme: "https", Host: e.Host, Path: e.Path}
	if err := e.Robots.Allowed(ctx, to); err != nil {
		return Result{}, err
	}
	body, err := json.Marshal(call{"2.0", 1, "tools/call", params{tool, arguments}})
	if err != nil {
		return Result{}, err
	}
	resp, err := e.Post.Post(ctx, to.String(), body)
	switch {
	case err != nil:
		return Result{}, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	case resp.StatusCode == http.StatusTooManyRequests:
		return Result{}, provider.ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return Result{}, fmt.Errorf("%w: HTTP %d", provider.ErrUnavailable, resp.StatusCode)
	}
	var a struct {
		Result *struct {
			IsError    bool            `json:"isError"`
			Structured json.RawMessage `json:"structuredContent"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(message(resp.Body), &a); err != nil || a.Result == nil || a.Result.IsError {
		return Result{}, NoAnswer()
	}
	r := Result{Structured: a.Result.Structured, At: resp.FetchedAt.UTC()}
	if len(a.Result.Content) > 0 {
		r.Text = []byte(a.Result.Content[0].Text)
	}
	return r, nil
}

// NoAnswer is the error for an answer that does not have what was asked.
func NoAnswer() error {
	return fmt.Errorf("%w: the store did not answer", provider.ErrUnavailable)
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

// Outcome is the answer to a search: bad is the first product that could not be
// read, if any.
func Outcome(offers []commerce.Offer, bad error) ([]commerce.Offer, error) {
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

// Page is the address of a product, which has to be in the store. It may be
// without the host.
func (e Endpoint) Page(raw string) (*url.URL, error) {
	base := &url.URL{Scheme: "https", Host: e.Host, Path: "/"}
	page, err := base.Parse(raw)
	if raw == "" || err != nil || page.Scheme != "https" || page.User != nil || strings.TrimPrefix(strings.ToLower(page.Host), "www.") != e.Domain() {
		return nil, errors.New(e.Platform + ": a product has no page in the store")
	}
	return page, nil
}

// Offer starts the offer of one thing that the store sells, with its evidence
// and nothing known but its title. The last of ids is its own.
func (e Endpoint) Offer(page *url.URL, title string, at time.Time, ids ...string) (o commerce.Offer, evidence string) {
	evidence = "ev-" + ids[len(ids)-1]
	known := commerce.Known(commerce.StatusVerified, title, evidence)
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion,
		ID:            e.Platform + ":" + e.Domain() + ":" + strings.Join(ids, ":"),
		VariantID:     e.Platform + ":" + e.Domain() + ":" + strings.Join(ids, ":"),
		Merchant:      commerce.Merchant{ID: e.Domain(), Name: e.Domain(), Domain: e.Domain()},
		URL:           page.String(),
		Title:         &known,
		ObservedAt:    at,
		ListPrice:     commerce.Unknown[commerce.Money](),
		PixPrice:      commerce.Unknown[commerce.Money](),
		Installments:  commerce.Unknown[commerce.InstallmentPlan](),
		Stock:         commerce.Unknown[commerce.StockState](),
		Evidence:      []commerce.Evidence{e.Evidence(evidence, page, at)},
	}, evidence
}

// Evidence is an answer of the store about the product on page.
func (e Endpoint) Evidence(id string, page *url.URL, at time.Time) commerce.Evidence {
	return commerce.Evidence{ID: id, ProviderID: e.Info().ID, SourceURL: page.String(), RetrievedAt: at, Method: commerce.MethodOfficialAPI}
}

// Title says which variant it is, as a person has to choose it on the page.
func Title(name string, of ...string) string {
	if len(of) == 0 {
		return name
	}
	return name + " (" + strings.Join(of, ", ") + ")"
}

// Charged is the price now. A store without a sale may say that its price on
// sale is 0.00. One that is above the normal price contradicts it: not ok.
func Charged(price, sale commerce.Money) (commerce.Money, bool) {
	switch {
	case price.AmountMinor <= 0 || sale.AmountMinor < 0 || sale.AmountMinor > price.AmountMinor:
		return commerce.Money{}, false
	case sale.AmountMinor == 0:
		return price, true
	}
	return sale, true
}
