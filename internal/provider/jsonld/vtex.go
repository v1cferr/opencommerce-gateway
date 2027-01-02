package jsonld

import (
	"bytes"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
)

// Stores on VTEX publish in their structured data the best price, which is
// often only for Pix, and put codes of their own where the GTIN and the part
// number go. The data that the same page is drawn from says what each price
// and code is. It counts only where both tell of the same offer: the same
// seller and the same best price. Otherwise the page is read as any other.

// stateEvidenceID marks what comes from the data that the page is drawn from.
const stateEvidenceID = "ev-state"

// vtexOffers is what the data of a page of VTEX IO says of its product.
type vtexOffers struct {
	product ldProduct // with what a card pays, and the codes that it has
	pix     *commerce.Money
	plan    *commerce.InstallmentPlan
}

// fromVTEX reads the data of a page of VTEX IO about p, its product. The
// address may name one of the variants. Without it, all of them count.
func fromVTEX(p ldProduct, resp egress.Response) (vtexOffers, bool) {
	link, ok := strings.CutSuffix(strings.Trim(resp.URL.Path, "/"), "/p")
	if !ok {
		return vtexOffers{}, false
	}
	var s vtexState
	if doc, ok := pageData(resp.Body, "template", "data-varname", "__STATE__").(map[string]any); ok {
		s = doc
	}
	items := s.list(s.object("Product:" + link)["items"])
	if id := vtexSKU(resp.URL); id != "" {
		items = slices.DeleteFunc(items, func(it map[string]any) bool { return str(it["itemId"]) != id })
	}
	if len(items) == 0 {
		return vtexOffers{}, false
	}
	out := vtexOffers{product: p}
	out.product.offers, out.product.gtin, out.product.mpn, out.product.sku = nil, "", "", ""
	if len(items) == 1 {
		out.product.gtin, out.product.sku = str(items[0]["ean"]), str(items[0]["itemId"])
	}
	for i, it := range items {
		of, terms, ok := s.offer(it, p.stated)
		if !ok {
			return vtexOffers{}, false
		}
		out.product.offers = append(out.product.offers, of)
		pix, plan := s.payments(terms)
		if i == 0 {
			out.pix, out.plan = pix, plan
		}
		// What only some variants have is not known of this one.
		if pix == nil || out.pix == nil || *pix != *out.pix {
			out.pix = nil
		}
		if plan == nil || out.plan == nil || *plan != *out.plan {
			out.plan = nil
		}
	}
	return out, true
}

// complete adds to o what its structured data does not say, and marks what
// comes from the data of the page.
func (in vtexOffers) complete(o *commerce.Offer) {
	if in.pix != nil {
		o.PixPrice = commerce.Known(commerce.StatusVerified, *in.pix, stateEvidenceID)
	}
	if in.plan != nil {
		o.Installments = commerce.Known(commerce.StatusVerified, *in.plan, stateEvidenceID)
	}
	if o.ListPrice.Value != nil {
		o.ListPrice.Evidence = []string{stateEvidenceID}
	}
	for i := range o.ListPrice.Candidates {
		o.ListPrice.Candidates[i].Evidence = []string{stateEvidenceID}
	}
	if o.SKU != nil {
		o.SKU.Evidence = []string{stateEvidenceID}
	}
	addStateEvidence(o)
}

func addStateEvidence(o *commerce.Offer) {
	e := o.Evidence[0]
	e.ID, e.Method = stateEvidenceID, commerce.MethodDeterministic
	o.Evidence = append(o.Evidence, e)
}

// vtexSKU is the variant that an address names, or "".
func vtexSKU(u *url.URL) string {
	for k, v := range u.Query() {
		if k = strings.ToLower(k); (k == "skuid" || k == "idsku") && v[0] != "" {
			return v[0]
		}
	}
	return ""
}

// vtexState has the objects of a page by name. They point to each other.
type vtexState map[string]any

func (s vtexState) object(key string) map[string]any {
	m, _ := s[key].(map[string]any)
	return m
}

// at is the object that v points to, or nil.
func (s vtexState) at(v any) map[string]any {
	ref, _ := v.(map[string]any)
	return s.object(str(ref["id"]))
}

func (s vtexState) list(v any) (out []map[string]any) {
	refs, _ := v.([]any)
	for _, ref := range refs {
		if m := s.at(ref); m != nil {
			out = append(out, m)
		}
	}
	return out
}

// offer is that of the seller of a variant that the structured data states,
// with the price for a card in place of the best one. A variant that has no
// price anywhere is sold out, and the structured data leaves it out.
func (s vtexState) offer(item map[string]any, stated []ldOffer) (ldOffer, map[string]any, bool) {
	sellers := s.list(item["sellers"])
	priced := false
	for _, seller := range sellers {
		terms := s.at(seller["commertialOffer"])
		best, ok := reais(terms["spotPrice"])
		if !ok {
			return ldOffer{}, nil, false
		}
		price, ok := reais(terms["Price"])
		if !ok || price.AmountMinor < best.AmountMinor {
			return ldOffer{}, nil, false
		}
		if price.AmountMinor == 0 {
			continue
		}
		priced = true
		if tax, ok := reais(terms["Tax"]); !ok || tax.AmountMinor != 0 {
			continue // which of the two the store shows is not known
		}
		for _, of := range stated {
			if m, ok := reais(of.price); ok && m == best && of.seller == str(seller["sellerName"]) && ofVariant(of, item) {
				of.price = m2num(terms["Price"])
				return of, terms, true
			}
		}
	}
	if priced || len(sellers) == 0 {
		return ldOffer{}, nil, false
	}
	return ldOffer{price: "0", currency: string(commerce.BRL), availability: "OutOfStock", seller: str(sellers[0]["sellerName"])}, nil, true
}

// ofVariant reports whether an offer may be that of item: VTEX writes there
// the number of the variant or its EAN, with zeros before it.
func ofVariant(of ldOffer, item map[string]any) bool {
	code := strings.TrimLeft(of.sku, "0")
	return code == "" || code == strings.TrimLeft(str(item["itemId"]), "0") || code == strings.TrimLeft(str(item["ean"]), "0")
}

// payments reads what Pix pays at once, and the longest plan without interest
// that more than half of the cards with a plan have: a card of the store may
// have a longer one.
func (s vtexState) payments(terms map[string]any) (*commerce.Money, *commerce.InstallmentPlan) {
	var pix []commerce.Money
	plans, longest := map[int]commerce.InstallmentPlan{}, map[string]int{}
	for _, in := range s.list(terms["Installments"]) {
		each, ok := reais(in["Value"])
		count, err := json.Number(str(in["NumberOfInstallments"])).Int64()
		system := strings.ToLower(str(in["PaymentSystemName"]))
		if !ok || err != nil || each.AmountMinor <= 0 {
			continue
		}
		if system == "pix" {
			if count == 1 && !containsMoney(pix, each) {
				pix = append(pix, each)
			}
			continue
		}
		rate, ok := reais(in["InterestRate"])
		if !ok || rate.AmountMinor != 0 || count < 2 || count > 48 {
			continue
		}
		total, err := each.Mul(count)
		if err != nil {
			continue
		}
		n := int(count)
		plans[n] = commerce.InstallmentPlan{Count: n, Installment: each, Total: total, InterestFree: true}
		longest[system] = max(longest[system], n)
	}
	var plan *commerce.InstallmentPlan
	for n, p := range plans {
		have := 0
		for _, l := range longest {
			if l >= n {
				have++
			}
		}
		if 2*have > len(longest) && (plan == nil || n > plan.Count) {
			plan = &p
		}
	}
	if len(pix) != 1 {
		return nil, plan
	}
	return &pix[0], plan
}

// fastStorePrice is what a card pays on a page of FastStore, the other kind of
// store on VTEX, when its data has one for the best price that is stated.
func fastStorePrice(stated commerce.Field[commerce.Money], page []byte) (commerce.Money, bool) {
	if stated.Status != commerce.StatusVerified || stated.Value == nil {
		return commerce.Money{}, false
	}
	v := pageData(page, "script", "id", "__NEXT_DATA__")
	for _, k := range []string{"props", "pageProps", "data", "product", "offers", "offers"} {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	list, _ := v.([]any)
	var card []commerce.Money
	for _, x := range list {
		of, _ := x.(map[string]any)
		best, ok := reais(of["price"])
		price, ok2 := reais(of["sellingPrice"])
		if !ok || !ok2 || best != *stated.Value || price.AmountMinor < best.AmountMinor {
			return commerce.Money{}, false
		}
		if !containsMoney(card, price) {
			card = append(card, price)
		}
	}
	if len(card) != 1 {
		return commerce.Money{}, false
	}
	return card[0], true
}

func reais(v any) (commerce.Money, bool) {
	m, err := commerce.Parse(string(m2num(v)), commerce.BRL)
	return m, err == nil && m.AmountMinor >= 0
}

// pageData is the JSON of the first script that is, or is inside, the element
// with this attribute. It is nil without one.
func pageData(page []byte, element, key, want string) any {
	z := html.NewTokenizer(bytes.NewReader(page))
	found := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return nil
		case html.StartTagToken:
			t := z.Token()
			if t.Data == element && slices.Contains(t.Attr, html.Attribute{Key: key, Val: want}) {
				found = true
			}
			if !found || t.Data != "script" || z.Next() != html.TextToken {
				continue
			}
			dec := json.NewDecoder(bytes.NewReader(z.Text()))
			dec.UseNumber()
			var doc any
			if dec.Decode(&doc) != nil {
				return nil
			}
			return doc
		}
	}
}
