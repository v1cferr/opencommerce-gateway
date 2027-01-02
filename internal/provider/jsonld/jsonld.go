// Package jsonld verifies an offer by re-reading its product page and the
// structured data the merchant publishes there for search engines:
// schema.org JSON-LD first, then microdata, then OpenGraph product tags. It
// only reads domains on the egress allowlist whose robots.txt allows it.
package jsonld

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/temoto/robotstxt"
	"golang.org/x/net/html"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Version names how pages are read. Raise it when the same page may give
// another offer, so that recorded results can be told apart.
const Version = "jsonld/8"

// ID is the provider ID.
const ID = "jsonld-verifier"

// robotsAgent is the product token matched against robots.txt groups.
const robotsAgent = "OpenCommerceGatewayBot"

// Errors a lookup can end with, besides the provider sentinels.
var (
	// ErrDisallowed means robots.txt, or the site itself, does not allow access.
	ErrDisallowed = errors.New("jsonld: access not allowed by the site")
	// ErrNoProductData means the page has no JSON-LD, microdata or
	// OpenGraph product. It also matches provider.ErrNotFound.
	ErrNoProductData = fmt.Errorf("jsonld: no machine-readable product data on the page: %w", provider.ErrNotFound)
	// ErrRedirectedAway means the site sent us to another page without
	// product data, typically a bot check or a login wall. It is final.
	ErrRedirectedAway = errors.New("jsonld: redirected away from the product page")
	// ErrAmbiguous means the page describes several products or variants
	// and none of them is identified by the URL; nothing is guessed.
	ErrAmbiguous = errors.New("jsonld: the page describes several products and the URL does not single one out")
)

// aiUserAgents are agents that fetch pages on a person's behalf for an AI
// assistant. The gateway does the same job, so a site that opts these
// out in robots.txt has opted us out too, whatever our own token says.
var aiUserAgents = []string{"ChatGPT-User", "Claude-User", "Perplexity-User"}

// Fetcher is the egress client (an interface so tests can serve fixtures).
type Fetcher interface {
	Get(ctx context.Context, rawURL string, onRedirect egress.RedirectCheck) (egress.Response, error)
}

// Verifier implements provider.OfferLookup.
type Verifier struct {
	fetch    Fetcher
	robotTTL time.Duration
	now      func() time.Time

	mu     sync.Mutex
	robots map[string]robotsEntry
}

type robotsEntry struct {
	data        *robotstxt.RobotsData // nil means everything is disallowed
	unavailable bool                  // the server failed; the rules are not known
	expires     time.Time
}

// robotsRetry is how long a server error or a refused request rate on
// robots.txt is remembered. It is a temporary failure, not a rule, so it must
// not last as long as one.
const robotsRetry = 5 * time.Minute

// New returns a Verifier that fetches through f.
func New(f Fetcher) *Verifier {
	return &Verifier{fetch: f, robotTTL: 24 * time.Hour, now: time.Now, robots: map[string]robotsEntry{}}
}

// Info describes the provider.
func (v *Verifier) Info() provider.Info {
	return provider.Info{ID: ID, Name: "Merchant page JSON-LD verifier", Kind: provider.KindExtraction}
}

// LookupOffer reads ref.URL and returns what its JSON-LD states, as
// verified at fetch time. Fields the page does not state stay unknown.
func (v *Verifier) LookupOffer(ctx context.Context, ref provider.OfferRef) (commerce.Offer, error) {
	u, err := url.Parse(ref.URL)
	if err != nil || u.Host == "" {
		return commerce.Offer{}, fmt.Errorf("jsonld: invalid offer URL")
	}
	if err := v.Allowed(ctx, u); err != nil {
		return commerce.Offer{}, err
	}
	// A redirect target needs its own permission before it is read.
	resp, err := v.fetch.Get(ctx, u.String(), v.Allowed)
	if err != nil {
		return commerce.Offer{}, fmt.Errorf("%w: page unreachable: %w", provider.ErrUnavailable, err)
	}
	if err := statusErr(resp.StatusCode); err != nil {
		return commerce.Offer{}, err
	}
	resp.Body = inUTF8(resp.Body)
	products, method := extract(resp.Body)
	if len(products) == 0 {
		if resp.URL != nil && strings.TrimSuffix(resp.URL.Path, "/") != strings.TrimSuffix(u.Path, "/") {
			return commerce.Offer{}, ErrRedirectedAway
		}
		return commerce.Offer{}, ErrNoProductData
	}
	p, err := choose(products, resp.URL)
	if err != nil {
		return commerce.Offer{}, err
	}
	in, isVTEX := vtexOffers{}, false
	if method == commerce.MethodJSONLD {
		if in, isVTEX = fromVTEX(p, resp); isVTEX {
			p = in.product
		}
	}
	o := toOffer(p, resp, method)
	addShipping(&o, p, ref.CEP)
	price := o.ListPrice
	texts := visibleText(resp.Body)
	addVisible(&o, texts, namesSeller(p))
	if isVTEX {
		o.ListPrice = price
		in.complete(&o)
	} else if card, ok := fastStorePrice(price, resp.Body); ok {
		o.ListPrice = commerce.Known(commerce.StatusVerified, card, stateEvidenceID)
		addStateEvidence(&o)
	}
	hideRegional(&o, texts)
	return o, o.Validate()
}

func statusErr(code int) error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusNotFound || code == http.StatusGone:
		return provider.ErrNotFound
	case code == http.StatusTooManyRequests:
		return provider.ErrRateLimited
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		// A refusal is final: no retries with other identities.
		return ErrDisallowed
	case code >= 500:
		return provider.ErrUnavailable
	}
	return fmt.Errorf("jsonld: unexpected HTTP %d", code)
}

// Allowed applies robots.txt (RFC 9309) with one deliberate tightening:
// 401/403 on robots.txt means the site refuses automated clients, so it is
// treated as "disallow all" instead of RFC 9309's "allow all".
func (v *Verifier) Allowed(ctx context.Context, u *url.URL) error {
	host := strings.ToLower(u.Host)
	v.mu.Lock()
	e, ok := v.robots[host]
	v.mu.Unlock()
	if !ok || v.now().After(e.expires) {
		e = robotsEntry{expires: v.now().Add(v.robotTTL)}
		resp, err := v.fetch.Get(ctx, u.Scheme+"://"+u.Host+"/robots.txt", nil)
		switch {
		case err != nil:
			return fmt.Errorf("%w: robots.txt unreachable: %w", provider.ErrUnavailable, err)
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			// data stays nil: disallow everything
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			e.unavailable, e.expires = true, v.now().Add(robotsRetry)
		case resp.StatusCode >= 400:
			e.data = &robotstxt.RobotsData{} // no rules: allow
		default:
			data, err := robotstxt.FromBytes(resp.Body)
			if err != nil {
				return fmt.Errorf("%w: robots.txt unparseable", ErrDisallowed)
			}
			e.data = data
		}
		v.mu.Lock()
		v.robots[host] = e
		v.mu.Unlock()
	}
	if e.unavailable {
		return fmt.Errorf("%w: robots.txt of %s could not be read", provider.ErrUnavailable, host)
	}
	path := u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if e.data == nil || !e.data.FindGroup(robotsAgent).Test(path) {
		return fmt.Errorf("%w: %s%s", ErrDisallowed, host, path)
	}
	// FindGroup falls back to the "*" group; only a group written for an
	// AI agent by name expresses an opt-out of AI agents.
	fallback := e.data.FindGroup("OpenCommerceGatewayNoSuchAgent")
	for _, agent := range aiUserAgents {
		if g := e.data.FindGroup(agent); g != fallback && !g.Test(path) {
			return fmt.Errorf("%w: robots.txt opts out AI agents (%s)", ErrDisallowed, agent)
		}
	}
	return nil
}

// Sitemaps lists the sitemaps that robots.txt names for the site of u.
func (v *Verifier) Sitemaps(ctx context.Context, u *url.URL) ([]string, error) {
	if err := v.Allowed(ctx, u); err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.robots[strings.ToLower(u.Host)].data.Sitemaps), nil
}

// --- JSON-LD extraction ---

type ldProduct struct {
	name  string
	gtin  string
	brand string
	sku   string
	mpn   string
	url   string
	// condition is schema.org's itemCondition, of the product.
	condition string
	offers    []ldOffer
	// stated are the offers one by one, also where offers has only a range.
	stated []ldOffer
}

type ldOffer struct {
	price        json.Number
	currency     string
	availability string
	seller       string
	url          string
	sku          string
	condition    string
	shipping     []ldShipping
	until        string // the last moment of the price
}

func extractProducts(page []byte) ([]ldProduct, error) {
	var out []ldProduct
	blocks(page, func(doc any) { walk(doc, &out) })
	return out, nil
}

func walk(n any, out *[]ldProduct) {
	switch t := n.(type) {
	case []any:
		for _, x := range t {
			walk(x, out)
		}
	case map[string]any:
		switch {
		case hasType(t, "ProductGroup"):
			// Variants are the products a page sells; a group with
			// offers of its own and no variants is read as a product.
			if vs, ok := t["hasVariant"]; ok {
				walk(vs, out)
			} else {
				*out = append(*out, product(t))
			}
			return
		case hasType(t, "Product"):
			// Products nested in a product (isRelatedTo, isSimilarTo)
			// are other items: not descended into.
			*out = append(*out, product(t))
			return
		}
		// Containers that hold the page's own product. Lists such as
		// ItemList are not descended into: a listing page has no single
		// product.
		for _, k := range []string{"@graph", "mainEntity", "object"} {
			if v, ok := t[k]; ok {
				walk(v, out)
			}
		}
	}
}

func hasType(m map[string]any, want string) bool {
	switch t := m["@type"].(type) {
	case string:
		return t == want || t == "http://schema.org/"+want || t == "https://schema.org/"+want
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok && (s == want || strings.HasSuffix(s, "/"+want)) {
				return true
			}
		}
	}
	return false
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return t.String()
	case map[string]any:
		return str(t["name"])
	}
	return ""
}

func product(m map[string]any) ldProduct {
	p := ldProduct{name: str(m["name"]), brand: str(m["brand"]), sku: str(m["sku"]), mpn: str(m["mpn"]), url: str(m["url"]), condition: str(m["itemCondition"])}
	for _, k := range []string{"gtin13", "gtin14", "gtin12", "gtin8", "gtin"} {
		if g := str(m[k]); g != "" {
			p.gtin = g
			break
		}
	}
	var offers []any
	switch t := m["offers"].(type) {
	case []any:
		offers = t
	case map[string]any:
		offers = []any{t}
	}
	for _, x := range offers {
		om, ok := x.(map[string]any)
		if !ok {
			continue
		}
		of := offerOf(om)
		if hasType(om, "AggregateOffer") {
			inside, _ := om["offers"].([]any)
			for _, x := range inside {
				if one, ok := x.(map[string]any); ok {
					p.stated = append(p.stated, offerOf(one))
				}
			}
			if in := offersIn(om, of); in != nil {
				p.offers = append(p.offers, in...)
				continue
			}
			p.offers = append(p.offers, priceRange(of, m2num(om["lowPrice"]), m2num(om["highPrice"]))...)
			continue
		}
		p.offers, p.stated = append(p.offers, of), append(p.stated, of)
	}
	return p
}

func offerOf(om map[string]any) ldOffer {
	return ldOffer{
		price: m2num(om["price"]), currency: str(om["priceCurrency"]),
		availability: str(om["availability"]), seller: str(om["seller"]),
		url: str(om["url"]), sku: str(om["sku"]), condition: str(om["itemCondition"]),
		shipping: shippingDetails(om["shippingDetails"]), until: str(om["priceValidUntil"]),
	}
}

// offersIn returns the offers that an AggregateOffer has inside, when they are
// all of them: as many as it counts, and the cheapest at its lowest price. They
// say more than its range, which may span what is not for sale. Otherwise it
// is nil, and the range is all that is known.
func offersIn(aggregate map[string]any, of ldOffer) (in []ldOffer) {
	list, ok := aggregate["offers"].([]any)
	if !ok {
		list = []any{aggregate["offers"]}
	}
	if n := m2num(aggregate["offerCount"]); n != "" && string(n) != strconv.Itoa(len(list)) {
		return nil
	}
	var lowest commerce.Money
	for i, x := range list {
		om, ok := x.(map[string]any)
		if !ok {
			return nil
		}
		o := offerOf(om)
		o.currency = cmp.Or(o.currency, of.currency)
		m, err := commerce.Parse(string(o.price), commerce.BRL)
		if err != nil {
			return nil
		}
		if i == 0 || m.AmountMinor < lowest.AmountMinor {
			lowest = m
		}
		in = append(in, o)
	}
	if low := m2num(aggregate["lowPrice"]); low != "" {
		if m, err := commerce.Parse(string(low), commerce.BRL); err != nil || m != lowest {
			return nil
		}
	}
	return in
}

// priceRange turns an AggregateOffer into one offer per end of its range, so
// a real range is a conflict and an equal one a single price. Half a range
// says nothing about what this product costs: its price stays unknown. A
// price next to the range counts as one more statement.
func priceRange(of ldOffer, low, high json.Number) []ldOffer {
	switch {
	case low == "" && high == "":
		return []ldOffer{of}
	case low == "" || high == "":
		of.price = ""
		return []ldOffer{of}
	}
	lowest, highest := of, of
	lowest.price, highest.price = low, high
	if of.price == "" {
		return []ldOffer{lowest, highest}
	}
	return []ldOffer{of, lowest, highest}
}

func m2num(v any) json.Number {
	switch t := v.(type) {
	case json.Number:
		return t
	case string:
		return json.Number(strings.TrimSpace(t))
	}
	return ""
}

const evidenceID = "ev-page"

func toOffer(p ldProduct, resp egress.Response, method commerce.Method) commerce.Offer {
	host := strings.TrimPrefix(strings.ToLower(resp.URL.Hostname()), "www.")
	o := commerce.Offer{
		SchemaVersion: commerce.SchemaVersion,
		ID:            "jsonld:" + resp.URL.String(),
		VariantID:     "url:" + resp.URL.String(),
		Merchant:      commerce.Merchant{ID: host, Name: host, Domain: host},
		URL:           resp.URL.String(),
		ObservedAt:    resp.FetchedAt,
		ListPrice:     commerce.Unknown[commerce.Money](),
		PixPrice:      commerce.Unknown[commerce.Money](), // JSON-LD has no Pix concept
		Installments:  commerce.Unknown[commerce.InstallmentPlan](),
		Stock:         commerce.Unknown[commerce.StockState](),
		Evidence: []commerce.Evidence{{
			ID: evidenceID, ProviderID: ID, SourceURL: resp.URL.String(),
			RetrievedAt: resp.FetchedAt, Method: method,
		}},
	}
	if name := strings.TrimSpace(html.UnescapeString(p.name)); name != "" {
		t := commerce.Known(commerce.StatusVerified, name, evidenceID)
		o.Title = &t
	}
	if commerce.ValidGTIN(p.gtin) {
		o.VariantID = "gtin:" + p.gtin
	}
	stated := func(s string) *commerce.Field[string] {
		if s == "" {
			return nil
		}
		f := commerce.Known(commerce.StatusVerified, s, evidenceID)
		return &f
	}
	o.MPN, o.Brand, o.SKU = stated(p.mpn), stated(p.brand), stated(p.sku)
	o.Condition = itemCondition(p)

	// Prices: one distinct value is verified; several distinct values on
	// the same page are reported as a conflict, never silently picked.
	// A price that cannot be read may differ from the ones that can, so it
	// leaves the price unknown. The same goes for stock.
	// With several sellers (one that is not named counts) the offer belongs
	// to none of them, and it states only what all of them state: the price
	// of one next to the stock of another is an offer nobody makes.
	var prices []commerce.Money
	unreadable, unreadableStock := false, false
	var stock []commerce.StockState
	sellers, priced, stocked := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, of := range p.offers {
		seller := strings.ToLower(strings.Join(strings.Fields(of.seller), " "))
		if sellers[seller] = true; of.seller != "" {
			o.Merchant.Name = of.seller
		}
		if of.currency == string(commerce.BRL) {
			m, err := commerce.Parse(string(of.price), commerce.BRL)
			switch {
			case err != nil:
				unreadable = unreadable || of.price != ""
			// A zero price is a placeholder (sold out, "ask for a quote"),
			// never "free".
			case m.AmountMinor > 0 && !containsMoney(prices, m):
				prices = append(prices, m)
			}
			if err == nil {
				priced[seller] = true
			}
		}
		if s, ok := availability(of.availability); ok {
			stock = append(stock, s)
			stocked[seller] = true
		} else if of.availability != "" {
			unreadableStock = true
		}
	}
	switch {
	case unreadable || len(prices) == 0 || len(priced) < len(sellers):
	case len(prices) == 1:
		status := commerce.StatusVerified
		if slices.ContainsFunc(p.offers, func(x ldOffer) bool { return ended(x.until, resp.FetchedAt) }) {
			status = commerce.StatusStale
		}
		o.ListPrice = commerce.Known(status, prices[0], evidenceID)
	default:
		f := commerce.Field[commerce.Money]{Status: commerce.StatusConflicting}
		for _, m := range prices {
			f.Candidates = append(f.Candidates, commerce.Candidate[commerce.Money]{Value: m, Evidence: []string{evidenceID}})
		}
		o.ListPrice = f
	}
	if len(sellers) > 1 {
		o.Merchant.Name = host
	}
	if !unreadableStock && len(stock) > 0 && allSame(stock) && len(stocked) == len(sellers) {
		o.Stock = commerce.Known(commerce.StatusVerified, stock[0], evidenceID)
	}
	return o
}

// brasilia is the time of dates without a zone.
var brasilia = time.FixedZone("BRT", -3*60*60)

// ended reports whether a price that holds until a date is over. A date that
// cannot be read says nothing.
func ended(until string, now time.Time) bool {
	for _, layout := range []string{time.DateOnly, "02/01/2006"} {
		if d, err := time.ParseInLocation(layout, until, brasilia); err == nil {
			return !now.Before(d.AddDate(0, 0, 1))
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", time.DateTime, "2006-01-02T15:04Z07:00", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, until, brasilia); err == nil {
			return now.After(t)
		}
	}
	return false
}

func namesSeller(p ldProduct) bool {
	return slices.ContainsFunc(p.offers, func(o ldOffer) bool { return o.seller != "" })
}

// itemCondition is what the product and its offers state, or nil. Statements
// that disagree are a conflict. One that cannot be read may be anything, so
// next to it "new" is not known.
func itemCondition(p ldProduct) *commerce.Field[commerce.Condition] {
	var got []commerce.Condition
	unreadable := false
	add := func(s string) {
		var c commerce.Condition
		s = strings.ToLower(strings.TrimRight(s, "/"))
		switch strings.TrimSuffix(s[strings.LastIndex(s, "/")+1:], "condition") {
		case "":
			return
		case "new":
			c = commerce.ConditionNew
		case "used", "damaged":
			c = commerce.ConditionUsed
		case "refurbished":
			c = commerce.ConditionRefurbished
		default:
			unreadable = true
			return
		}
		if !slices.Contains(got, c) {
			got = append(got, c)
		}
	}
	add(p.condition)
	for _, o := range p.offers {
		add(o.condition)
	}
	switch {
	case len(got) == 0, len(got) == 1 && got[0] == commerce.ConditionNew && unreadable:
		return nil
	case len(got) == 1:
		f := commerce.Known(commerce.StatusVerified, got[0], evidenceID)
		return &f
	}
	f := commerce.Field[commerce.Condition]{Status: commerce.StatusConflicting}
	for _, c := range got {
		f.Candidates = append(f.Candidates, commerce.Candidate[commerce.Condition]{Value: c, Evidence: []string{evidenceID}})
	}
	return &f
}

func containsMoney(ms []commerce.Money, m commerce.Money) bool {
	for _, x := range ms {
		if x == m {
			return true
		}
	}
	return false
}

func allSame(s []commerce.StockState) bool {
	for _, x := range s[1:] {
		if x != s[0] {
			return false
		}
	}
	return true
}

func availability(s string) (commerce.StockState, bool) {
	switch s[strings.LastIndex(s, "/")+1:] {
	case "InStock", "InStoreOnly", "OnlineOnly":
		return commerce.StockInStock, true
	case "LimitedAvailability":
		return commerce.StockLimited, true
	case "OutOfStock", "SoldOut", "Discontinued":
		return commerce.StockOutOfStock, true
	case "PreOrder", "PreSale", "BackOrder":
		return commerce.StockPreorder, true
	}
	return "", false
}

// choose picks the product the URL refers to, by the strongest signal
// that singles one out:
//  1. the only product on the page;
//  2. a product, or one of its offers, whose url is the page itself;
//  3. a product whose SKU appears in the page path as a token.
//
// A weaker signal is consulted only when the stronger one finds nothing.
// Several distinct candidates at the deciding level are ambiguous:
// nothing is guessed.
func choose(ps []ldProduct, page *url.URL) (ldProduct, error) {
	if len(ps) == 1 {
		return ps[0], nil
	}
	if page == nil {
		return ldProduct{}, ErrAmbiguous
	}
	for _, match := range []func(ldProduct) bool{
		func(p ldProduct) bool { return p.pointsTo(page) },
		func(p ldProduct) bool { return skuInPath(p.sku, page.Path) },
	} {
		var found []ldProduct
		for _, p := range ps {
			if match(p) {
				found = append(found, p)
			}
		}
		if len(found) > 1 && (found[0].sku == "" || !allSameSKU(found)) {
			return ldProduct{}, ErrAmbiguous
		}
		if len(found) > 0 {
			return combine(found[0], ps, page, match)
		}
	}
	return ldProduct{}, ErrAmbiguous
}

// combine joins the blocks that describe the chosen product: those with its
// SKU or GTIN that match the page like it does or name no other page. Themes
// and SEO plugins often describe one product twice. Every offer counts, so
// blocks that disagree on the price become a conflict. Blocks with different
// GTINs are not one item.
func combine(chosen ldProduct, ps []ldProduct, page *url.URL, match func(ldProduct) bool) (ldProduct, error) {
	if chosen.sku == "" && !commerce.ValidGTIN(chosen.gtin) {
		return chosen, nil
	}
	p := chosen
	p.offers, p.gtin = nil, ""
	skus, gtin := map[string]bool{}, ""
	if chosen.sku != "" {
		skus[chosen.sku] = true
	}
	if commerce.ValidGTIN(chosen.gtin) {
		gtin = gtin14(chosen.gtin)
	}
	// One block may have only the SKU, another the SKU and the GTIN, and a
	// third only the GTIN: blocks join until none is left to add. There is
	// one GTIN at most, so this takes a few passes however long the page is.
	joined := make([]bool, len(ps))
	for added := true; added; {
		added = false
		for i, x := range ps {
			g := ""
			if commerce.ValidGTIN(x.gtin) {
				g = gtin14(x.gtin)
			}
			if joined[i] || !skus[x.sku] && (g == "" || g != gtin) || !match(x) && x.namesOtherPage(page) {
				continue
			}
			joined[i], added = true, true
			p.offers = append(p.offers, x.offers...)
			if p.name == "" {
				p.name = x.name
			}
			if p.mpn == "" {
				p.mpn = x.mpn
			}
			if p.brand == "" {
				p.brand = x.brand
			}
			if p.condition == "" {
				p.condition = x.condition
			}
			if x.sku != "" {
				skus[x.sku] = true
			}
			if g == "" {
				continue
			}
			if gtin != "" && g != gtin {
				return ldProduct{}, ErrAmbiguous
			}
			p.gtin, gtin = x.gtin, g
		}
	}
	return p, nil
}

func gtin14(g string) string { return strings.Repeat("0", 14-len(g)) + g }

// namesOtherPage reports whether p is about another page. The url of an offer
// often only adds a parameter to the page's own, so there only another path
// counts.
func (p ldProduct) namesOtherPage(page *url.URL) bool {
	return p.url != "" && !sameURL(p.url, page) || slices.ContainsFunc(p.offers, func(o ldOffer) bool {
		u, err := page.Parse(o.url)
		return o.url != "" && (err != nil || pagePath(u) != pagePath(page))
	})
}

func (p ldProduct) pointsTo(page *url.URL) bool {
	if sameURL(p.url, page) {
		return true
	}
	for _, o := range p.offers {
		if sameURL(o.url, page) {
			return true
		}
	}
	return false
}

func sameURL(raw string, page *url.URL) bool {
	u, err := page.Parse(raw) // resolves relative URLs against the page
	if raw == "" || err != nil {
		return false
	}
	return pagePath(u) == pagePath(page) && pageQuery(u) == pageQuery(page)
}

// pageQuery is u's query without the parameters that only track visits.
func pageQuery(u *url.URL) string {
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil { // it leaves out what it cannot parse, as in ?cor=azul;tam=42
		return u.RawQuery
	}
	maps.DeleteFunc(q, func(k string, _ []string) bool {
		return resolve.OnlyTracks(k)
	})
	return q.Encode()
}

func pagePath(u *url.URL) string {
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + strings.TrimSuffix(u.EscapedPath(), "/")
}

// skuInPath reports whether sku appears in path right after a
// non-alphanumeric character and before a non-digit, so "135891" matches
// "/p/135891c/" but not "/p/1358910/". SKUs shorter than 4 characters
// are ignored: they would match too much.
func skuInPath(sku, path string) bool {
	if len(sku) < 4 {
		return false
	}
	for from := 0; ; {
		i := strings.Index(path[from:], sku)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(sku)
		if (i == 0 || !isAlnum(path[i-1])) && (end == len(path) || !isDigit(path[end])) {
			return true
		}
		from = i + 1
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isAlnum(c byte) bool { return isDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func allSameSKU(ps []ldProduct) bool {
	for _, p := range ps[1:] {
		if p.sku != ps[0].sku {
			return false
		}
	}
	return true
}
