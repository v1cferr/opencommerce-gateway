// Package tray searches stores of the platform Tray through the MCP endpoint
// that each has on its own domain for agents, without a key:
// https://developers.tray.com.br/ia/mcp-storefront.
package tray

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/storefront"
)

// PerMinute is how many calls one address may make, to all stores of the
// platform together.
const PerMinute = 60

// burst and perSecond stay below it in any minute. The calls that only confirm
// a product leave reserve calls for searches.
const (
	burst     = 30
	perSecond = 0.4
	reserve   = 10
)

// usual and most are how many products a search asks for. It is one call, and
// the endpoint has no second page.
const (
	usual = 20
	most  = 50
)

// confirms is how many products of a search are asked about one by one. Of many
// searches for one answer, each confirms one.
const confirms = 3

// Platform is what all of its stores share: the limit.
type Platform struct {
	post   storefront.Poster
	robots storefront.Robots
	fits   func(query, title string) bool
	limit  *rate.Limiter
	now    func() time.Time

	mu    sync.Mutex
	until time.Time // no calls before it
}

// New returns the platform. fits says if a title is of what a query asks for.
func New(post storefront.Poster, robots storefront.Robots, fits func(query, title string) bool) *Platform {
	return &Platform{post: post, robots: robots, fits: fits, limit: rate.NewLimiter(perSecond, burst), now: time.Now}
}

// Loosen gives up the limit, for stores that are not real.
func (p *Platform) Loosen() { p.limit = rate.NewLimiter(rate.Inf, burst) }

// Store returns the one at host. It has to be the host that the store opens in:
// the endpoint does not answer at others.
func (p *Platform) Store(host string) *Store {
	return &Store{p, storefront.Endpoint{
		Platform: "tray", Host: host, Path: "/mcp-app/storefront", Post: p.post, Robots: p.robots,
		TermsURL: "https://developers.tray.com.br/ia/mcp-storefront",
	}}
}

// Shared implements provider.Sharer: how many searches the limit can finish now,
// with the products that each confirms.
func (s *Store) Shared(q provider.SearchQuery) (limit string, searches int) {
	return "tray", max(1, int(s.platform.limit.Tokens())/(1+confirmed(q)))
}

// confirmed is how many products a search asks about one by one.
func confirmed(q provider.SearchQuery) int {
	if q.Brief {
		return 1
	}
	return confirms
}

func (p *Platform) paused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now().Before(p.until)
}

// Store implements provider.Searcher.
type Store struct {
	platform *Platform
	storefront.Endpoint
}

// ask calls a tool and reads the JSON that its text has. Its "instructions" are
// for the model of somebody else, and are not read.
func (s *Store) ask(ctx context.Context, tool string, arguments, into any) (time.Time, error) {
	r, err := s.Call(ctx, tool, arguments)
	if errors.Is(err, provider.ErrRateLimited) {
		s.platform.mu.Lock()
		s.platform.until = s.platform.now().Add(time.Minute)
		s.platform.mu.Unlock()
	}
	if err != nil {
		return time.Time{}, err
	}
	if err := json.Unmarshal(r.Text, into); err != nil {
		return time.Time{}, storefront.NoAnswer()
	}
	return r.At, nil
}

type query struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type byID struct {
	ID int64 `json:"id"`
}

type product struct {
	ID          text      `json:"product_id"`
	Name        text      `json:"name"`
	URL         text      `json:"url"`
	Brand       text      `json:"brand"`
	Price       *price    `json:"price"`
	Sale        *price    `json:"promotional_price"`
	HasVariants bool      `json:"has_variants"`
	Variants    []variant `json:"variants"`
}

type price struct {
	Value    text   `json:"value"`
	Currency string `json:"currency"`
}

type variant struct {
	ID        text `json:"id"`
	Kind      text `json:"size_type"`
	Value     text `json:"size_value"`
	Price     text `json:"price"`
	Sale      text `json:"promotional_price"`
	EAN       text `json:"ean"`
	Available text `json:"available"`
	Stock     text `json:"stock"`
}

// detail is what only the answer about one product states.
type detail struct {
	Product struct {
		ID        text      `json:"id"`
		Price     text      `json:"price"`
		Sale      text      `json:"promotional_price"`
		EAN       text      `json:"ean"`
		Available text      `json:"available"`
		Payments  []payment `json:"payment_option_details"`
	} `json:"Product"`
}

type payment struct {
	Type  string `json:"type"`
	Count text   `json:"plots"`
	Each  text   `json:"value"`
	Tax   text   `json:"tax"`
}

// text is a value that may come as a text, a number or nothing.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var v any
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return err
	}
	switch v := v.(type) {
	case nil:
		*t = ""
	case string:
		*t = text(strings.TrimSpace(v))
	case json.Number:
		*t = text(v)
	default:
		return fmt.Errorf("tray: a %T for a text", v)
	}
	return nil
}

func (t text) brl() (commerce.Money, bool) {
	m, err := commerce.Parse(string(t), commerce.BRL)
	return m, err == nil
}

// charged is the price now, of two that are in BRL. Without a sale the second
// is empty or 0.
func charged(normal, sale text) (commerce.Money, bool) {
	n, ok := normal.brl()
	s, fine := sale.brl()
	if !ok || !fine && sale != "" {
		return commerce.Money{}, false
	}
	return storefront.Charged(n, s)
}

// Search asks the store once, and then about the few cheapest products that fit:
// only those answers say if it has them, and what they cost with Pix.
func (s *Store) Search(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	if s.platform.paused() || s.platform.limit.Wait(ctx) != nil {
		return nil, provider.ErrRateLimited
	}
	var a struct {
		Products []json.RawMessage `json:"products"`
	}
	at, err := s.ask(ctx, "product-search", query{q.Text, min(cmp.Or(q.Limit, usual), most)}, &a)
	if err != nil {
		return nil, err
	}
	if a.Products == nil {
		return nil, storefront.NoAnswer()
	}
	var offers []commerce.Offer
	var bad error
	open := map[int]int64{} // offers that may be asked about, and their product
	for _, raw := range a.Products {
		of, id, err := s.offers(raw, at)
		if id != 0 && len(of) == 1 && of[0].ListPrice.Value != nil && s.platform.fits(q.Text, *of[0].Title.Value) {
			open[len(offers)] = id
		}
		offers = append(offers, of...)
		bad = cmp.Or(bad, err)
	}
	s.confirm(ctx, offers, open, confirmed(q))
	return storefront.Outcome(offers, bad)
}

// offers are those of one product. id is its number when it has no variants.
func (s *Store) offers(raw json.RawMessage, at time.Time) (out []commerce.Offer, id int64, err error) {
	var p product
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, 0, fmt.Errorf("tray: unexpected product: %w", err)
	}
	page, err := s.Page(string(p.URL))
	if err != nil {
		return nil, 0, err
	}
	if p.ID == "" || p.Name == "" {
		return nil, 0, errors.New("tray: a product has no id or name")
	}
	offer := func(title string, ids ...string) (commerce.Offer, string) {
		o, ev := s.Offer(page, title, at, ids...)
		if p.Brand != "" {
			b := commerce.Known(commerce.StatusVerified, string(p.Brand), ev)
			o.Brand = &b
		}
		return o, ev
	}
	if !p.HasVariants || len(p.Variants) == 0 {
		o, ev := offer(string(p.Name), string(p.ID))
		if p.HasVariants {
			return []commerce.Offer{o}, 0, nil // none of them costs its price for sure
		}
		if m, ok := p.charged(); ok {
			o.ListPrice = commerce.Known(commerce.StatusVerified, m, ev)
		}
		id, _ = strconv.ParseInt(string(p.ID), 10, 64)
		return []commerce.Offer{o}, id, nil
	}
	seen := map[text]int{}
	for _, v := range p.Variants {
		seen[v.EAN]++
	}
	for _, v := range p.Variants {
		if v.ID == "" {
			return out, 0, errors.New("tray: a variant has no id")
		}
		var of []string
		if v.Value != "" {
			of = []string{strings.TrimPrefix(string(v.Kind+": "+v.Value), ": ")}
		}
		o, ev := offer(storefront.Title(string(p.Name), of...), string(p.ID), string(v.ID))
		if m, ok := charged(v.Price, v.Sale); ok {
			o.ListPrice = commerce.Known(commerce.StatusVerified, m, ev)
		}
		// Some stores give one GTIN to all variants: it is that of none.
		if seen[v.EAN] == 1 && commerce.ValidGTIN(string(v.EAN)) {
			o.VariantID = "gtin:" + string(v.EAN)
		}
		n, _ := strconv.Atoi(string(v.Stock))
		switch {
		case v.Available == "0":
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, ev)
		case v.Available == "1" && n > 0:
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, ev)
		}
		out = append(out, o)
	}
	return out, 0, nil
}

func (p product) charged() (commerce.Money, bool) {
	if p.Price == nil || p.Price.Currency != string(commerce.BRL) || p.Sale != nil && p.Sale.Currency != string(commerce.BRL) {
		return commerce.Money{}, false
	}
	if p.Sale == nil {
		return charged(p.Price.Value, "")
	}
	return charged(p.Price.Value, p.Sale.Value)
}

// confirm asks about the n cheapest of open, one by one. Without an answer the
// offers stay as they are, with their stock unknown.
func (s *Store) confirm(ctx context.Context, offers []commerce.Offer, open map[int]int64, n int) {
	var order []int
	for i := range open {
		order = append(order, i)
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(offers[a].ListPrice.Value.AmountMinor, offers[b].ListPrice.Value.AmountMinor), a-b)
	})
	for _, i := range order[:min(n, len(order))] {
		if s.platform.limit.Tokens() < reserve || !s.platform.limit.Allow() {
			return
		}
		var d detail
		at, err := s.ask(ctx, "products", byID{open[i]}, &d)
		if err != nil {
			return
		}
		if string(d.Product.ID) == strconv.FormatInt(open[i], 10) {
			s.add(&offers[i], d, at)
		}
	}
}

// add writes what the answer about one product states over what the search did.
func (s *Store) add(o *commerce.Offer, d detail, at time.Time) {
	p := d.Product
	e := o.Evidence[0]
	e.ID, e.RetrievedAt = e.ID+"-product", at
	switch p.Available {
	case "1":
		o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, e.ID)
	case "0":
		o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, e.ID)
	default:
		return
	}
	o.Evidence = append(o.Evidence, e)
	if commerce.ValidGTIN(string(p.EAN)) {
		o.VariantID = "gtin:" + string(p.EAN)
	}
	now, ok := charged(p.Price, p.Sale)
	if !ok {
		return
	}
	o.ListPrice = commerce.Known(commerce.StatusVerified, now, e.ID)
	if m, ok := pix(p.Payments, now); ok {
		o.PixPrice = commerce.Known(commerce.StatusVerified, m, e.ID)
	}
	if l, ok := plan(p.Payments, now); ok {
		o.Installments = commerce.Known(commerce.StatusVerified, l, e.ID)
	}
}

// pix is the one price that the store has for it.
func pix(all []payment, charged commerce.Money) (one commerce.Money, ok bool) {
	for _, p := range all {
		if p.Type != "pix" {
			continue
		}
		m, fine := p.Each.brl()
		if !fine || m.AmountMinor <= 0 || m.AmountMinor > charged.AmountMinor || ok && m != one {
			return commerce.Money{}, false
		}
		one, ok = m, true
	}
	return one, ok
}

// plan is the longest without interest. One that adds up to less than the
// price, or to much more, is for something else.
func plan(all []payment, charged commerce.Money) (longest commerce.InstallmentPlan, ok bool) {
	for _, p := range all {
		n, err := strconv.Atoi(string(p.Count))
		each, fine := p.Each.brl()
		tax, stated := p.Tax.brl()
		if p.Type != "credit_card" || err != nil || !fine || !stated || tax.AmountMinor != 0 || n < 2 || n > 48 || n <= longest.Count {
			continue
		}
		total, err := each.Mul(int64(n))
		if err != nil || total.AmountMinor+int64(n) <= charged.AmountMinor || total.AmountMinor/3 > charged.AmountMinor/2 {
			continue
		}
		longest, ok = commerce.InstallmentPlan{Count: n, Installment: each, Total: total, InterestFree: true}, true
	}
	return longest, ok
}
