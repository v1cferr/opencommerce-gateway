package jsonld

import (
	"fmt"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// The pages here are invented, and have the shape that stores on VTEX had on
// 2027-01-01.

const vtexURL = "https://loja.example/disjuntor-exemplo/p"

// ioSeller is a seller of a variant. Its price for most cards, what it costs
// at best, and how many parts without interest.
type ioSeller struct {
	name, price, spot, pix string
	quantity, parts        int
}

type ioItem struct {
	id, ean, ref string
	sellers      []ioSeller
}

// ioPage writes a page as VTEX IO does: the structured data with the best
// price of the cheapest seller of each variant (here, the first), the store's
// own code as part number and the number of the variant as GTIN. And the data
// that the page is drawn from, where each thing points to others.
func ioPage(items ...ioItem) string {
	const p = "Product:disjuntor-exemplo"
	var ld, refs, state []string
	for i, it := range items {
		s := it.sellers[0]
		stock := "InStock"
		if s.quantity == 0 {
			stock = "OutOfStock"
		}
		ld = append(ld, fmt.Sprintf(`{"@type":"Offer","price":%s,"priceCurrency":"BRL","availability":"http://schema.org/%s","sku":"%08s","itemCondition":"http://schema.org/NewCondition","priceValidUntil":"2099-12-30T00:00:00Z","seller":{"@type":"Organization","name":%q}}`, s.spot, stock, it.id, s.name))
		id := fmt.Sprintf("%s.items.%d", p, i)
		refs = append(refs, fmt.Sprintf(`{"type":"id","generated":true,"id":%q,"typename":"SKU"}`, id))
		var sellers []string
		for j, s := range it.sellers {
			sid := fmt.Sprintf("%s.sellers.%d", id, j)
			sellers = append(sellers, fmt.Sprintf(`{"type":"id","generated":true,"id":%q,"typename":"Seller"}`, sid))
			var plans []string
			plan := func(system string, n int, each string) {
				k := fmt.Sprintf("$%s.commertialOffer.Installments.%d", sid, len(plans))
				plans = append(plans, fmt.Sprintf(`{"type":"id","generated":true,"id":%q,"typename":"Installment"}`, k))
				state = append(state, fmt.Sprintf(`%q:{"Value":%s,"InterestRate":0,"TotalValuePlusInterestRate":%s,"NumberOfInstallments":%d,"PaymentSystemName":%q,"__typename":"Installment"}`, k, each, s.price, n, system))
			}
			if s.parts > 0 {
				m, _ := commerce.Parse(s.price, commerce.BRL)
				for _, system := range []string{"Visa", "Mastercard"} {
					plan(system, 1, s.price)
					c := m.AmountMinor / int64(s.parts)
					plan(system, s.parts, fmt.Sprintf("%d.%02d", c/100, c%100))
				}
				plan("Cartão da Loja", s.parts*2, "1.00")
			}
			if s.pix != "" {
				plan("Pix", 1, s.pix)
			}
			state = append(state,
				fmt.Sprintf(`%q:{"sellerId":"%d","sellerName":%q,"sellerDefault":%v,"commertialOffer":{"type":"id","generated":true,"id":%q,"typename":"Offer"},"__typename":"Seller"}`, sid, j+1, s.name, j == 0, "$"+sid+".commertialOffer"),
				fmt.Sprintf(`%q:{"Price":%s,"ListPrice":999.9,"spotPrice":%s,"Tax":0,"AvailableQuantity":%d,"Installments":[%s],"__typename":"Offer"}`, "$"+sid+".commertialOffer", s.price, s.spot, s.quantity, strings.Join(plans, ",")))
		}
		state = append(state,
			fmt.Sprintf(`%q:{"itemId":%q,"ean":%q,"referenceId":[{"type":"id","generated":true,"id":%q,"typename":"Reference"}],"sellers":[%s],"__typename":"SKU"}`, id, it.id, it.ean, id+".referenceId.0", strings.Join(sellers, ",")),
			fmt.Sprintf(`%q:{"Key":"RefId","Value":%q,"__typename":"Reference"}`, id+".referenceId.0", it.ref))
	}
	state = append(state, fmt.Sprintf(`%q:{"productId":"77","productReference":"REF77","linkText":"disjuntor-exemplo","items":[%s],"__typename":"Product"}`, p, strings.Join(refs, ",")))
	return fmt.Sprintf(`<html><body><script type="application/ld+json">{"@type":"Product","name":"Disjuntor Exemplo","mpn":%q,"sku":"%08s","gtin":"%08s","offers":{"@type":"AggregateOffer","lowPrice":%s,"highPrice":%s,"priceCurrency":"BRL","offers":[%s],"offerCount":%d}}</script>
<template data-type="json" data-varname="__STATE__">
    <script>{%s}</script>
  </template></body></html>`, items[0].ref, items[0].id, items[0].id, items[0].sellers[0].spot, items[0].sellers[0].price, strings.Join(ld, ","), len(items), strings.Join(state, ","))
}

func vtexOffer(t *testing.T, address, body string) commerce.Offer {
	t.Helper()
	o, err := lookup(t, &fakeFetcher{pages: map[string]page{address: {200, body}}}, address)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func one(s ioSeller) ioItem {
	return ioItem{id: "60663", ean: "7891234567895", ref: "60663", sellers: []ioSeller{s}}
}

// The structured data of VTEX has the best price, which is often only for Pix.
// The data of the page says what a card pays, and what the codes are.
func TestVTEXSaysWhatEachPriceIs(t *testing.T) {
	o := vtexOffer(t, vtexURL, ioPage(one(ioSeller{name: "Loja", price: "30.99", spot: "27.89", pix: "27.89", quantity: 10, parts: 3})))
	if o.ListPrice.Status != commerce.StatusVerified || amount(o.ListPrice) != 3099 || o.PixPrice.Status != commerce.StatusVerified || amount(o.PixPrice) != 2789 {
		t.Errorf("list %+v, Pix %+v", o.ListPrice, o.PixPrice)
	}
	// The card of the store is not the plan that others get.
	if p := o.Installments.Value; p == nil || p.Count != 3 || p.Installment.AmountMinor != 1033 || p.Total.AmountMinor != 3099 || !p.InterestFree {
		t.Errorf("plan %+v", o.Installments)
	}
	if o.VariantID != "gtin:7891234567895" || o.MPN != nil || o.SKU == nil || *o.SKU.Value != "60663" {
		t.Errorf("variant %s, part number %+v, sku %+v", o.VariantID, o.MPN, o.SKU)
	}
	if o.Merchant.Name != "Loja" || *o.Stock.Value != commerce.StockInStock || *o.Condition.Value != commerce.ConditionNew {
		t.Errorf("%+v", o)
	}
	if len(o.Evidence) != 2 || o.Evidence[1].Method != commerce.MethodDeterministic || o.ListPrice.Evidence[0] != o.Evidence[1].ID {
		t.Errorf("evidence %+v of %+v", o.Evidence, o.ListPrice)
	}
}

// What is not stated stays unknown, and no discount is taken for that of Pix.
func TestVTEXWithoutPix(t *testing.T) {
	o := vtexOffer(t, vtexURL, ioPage(one(ioSeller{name: "Loja", price: "30.99", spot: "27.89", quantity: 10})))
	if amount(o.ListPrice) != 3099 || o.PixPrice.Status != commerce.StatusUnknown || o.Installments.Status != commerce.StatusUnknown {
		t.Errorf("list %+v, Pix %+v, plan %+v", o.ListPrice, o.PixPrice, o.Installments)
	}
	o = vtexOffer(t, vtexURL, ioPage(one(ioSeller{name: "Loja", price: "30.99", spot: "30.99"})))
	if amount(o.ListPrice) != 3099 || *o.Stock.Value != commerce.StockOutOfStock {
		t.Errorf("sold out: list %+v, stock %+v", o.ListPrice, o.Stock)
	}
}

// The offer is that of the seller whom the structured data names.
func TestVTEXKeepsTheSeller(t *testing.T) {
	it := one(ioSeller{name: "Parceiro", price: "100.00", spot: "90.00", pix: "90.00", quantity: 1})
	it.sellers = append(it.sellers, ioSeller{name: "Loja", price: "120.00", spot: "95.00", pix: "95.00", quantity: 5})
	o := vtexOffer(t, vtexURL, ioPage(it))
	if o.Merchant.Name != "Parceiro" || amount(o.ListPrice) != 10000 || amount(o.PixPrice) != 9000 {
		t.Errorf("%s: list %+v, Pix %+v", o.Merchant.Name, o.ListPrice, o.PixPrice)
	}
}

func TestVTEXVariants(t *testing.T) {
	a := ioItem{"101", "7891234567895", "A-127", []ioSeller{{name: "Loja", price: "200.00", spot: "190.00", pix: "190.00", quantity: 3, parts: 2}}}
	b := ioItem{"102", "4006381333931", "A-220", []ioSeller{{name: "Loja", price: "150.00", spot: "140.00", pix: "140.00"}}}
	// Without one of them in the address, what differs is not known.
	o := vtexOffer(t, vtexURL, ioPage(a, b))
	if o.ListPrice.Status != commerce.StatusConflicting || len(o.ListPrice.Candidates) != 2 || o.ListPrice.Candidates[0].Value.AmountMinor != 20000 ||
		o.PixPrice.Status != commerce.StatusUnknown || o.Installments.Status != commerce.StatusUnknown || o.Stock.Status != commerce.StatusUnknown ||
		strings.HasPrefix(o.VariantID, "gtin:") || o.MPN != nil || o.SKU != nil {
		t.Errorf("both: %+v", o)
	}
	// The address of one of them says which.
	o = vtexOffer(t, vtexURL+"?skuId=102", ioPage(a, b))
	if amount(o.ListPrice) != 15000 || amount(o.PixPrice) != 14000 || o.VariantID != "gtin:4006381333931" || *o.SKU.Value != "102" || *o.Stock.Value != commerce.StockOutOfStock {
		t.Errorf("102: %+v", o)
	}
	// One that the page does not have is not another one.
	if o = vtexOffer(t, vtexURL+"?skuId=103", ioPage(a, b)); o.ListPrice.Status == commerce.StatusVerified || strings.HasPrefix(o.VariantID, "gtin:") {
		t.Errorf("103: %+v", o)
	}
	// Two voltages at one price are one price.
	b.sellers = a.sellers
	if o = vtexOffer(t, vtexURL, ioPage(a, b)); amount(o.ListPrice) != 20000 || amount(o.PixPrice) != 19000 || o.Installments.Value == nil || strings.HasPrefix(o.VariantID, "gtin:") {
		t.Errorf("same price: %+v", o)
	}
}

// When the data of the page is not about the same offer, only the structured
// data counts, as in any store.
func TestVTEXThatDoesNotFit(t *testing.T) {
	good := ioPage(one(ioSeller{name: "Loja", price: "30.99", spot: "27.89", pix: "27.89", quantity: 10}))
	for name, body := range map[string]string{
		"another product":     strings.ReplaceAll(good, "Product:disjuntor-exemplo", "Product:outro"),
		"another price":       strings.Replace(good, `"spotPrice":27.89`, `"spotPrice":26.00`, 1),
		"another seller":      strings.Replace(good, `"sellerName":"Loja"`, `"sellerName":"Outra"`, 1),
		"a tax on top":        strings.Replace(good, `"Tax":0`, `"Tax":5`, 1),
		"less than the best":  strings.Replace(good, `"Price":30.99`, `"Price":20.00`, 1),
		"nothing where it is": strings.Replace(good, `"id":"$Product:disjuntor-exemplo.items.0.sellers.0.commertialOffer"`, `"id":"x"`, 1),
		"itself inside":       strings.Replace(good, `"items":[{"type":"id","generated":true,"id":"Product:disjuntor-exemplo.items.0"`, `"items":[{"type":"id","generated":true,"id":"Product:disjuntor-exemplo"`, 1),
		"broken":              strings.Replace(good, `<script>{"$Product`, `<script>{{"$Product`, 1),
	} {
		if body == good {
			t.Fatalf("%s: the page is the same", name)
		}
		o := vtexOffer(t, vtexURL, body)
		if amount(o.ListPrice) != 2789 || o.PixPrice.Status != commerce.StatusUnknown || len(o.Evidence) != 1 {
			t.Errorf("%s: list %+v, Pix %+v, %d pieces of evidence", name, o.ListPrice, o.PixPrice, len(o.Evidence))
		}
	}
}

func fastPage(price, offers, body string) string {
	return `<html><body>` + body + `<script type="application/ld+json">{"@type":"Product","name":"Disjuntor Exemplo","sku":"60663","gtin":"7891234567895","offers":{"@type":"Offer","price":` + price + `,"priceCurrency":"BRL","availability":"https://schema.org/InStock"}}</script>
<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"data":{"product":{"sku":"60663","offers":{"lowPrice":` + price + `,"offers":[` + offers + `]}}}}},"page":"/[slug]/p"}</script></body></html>`
}

// The other kind of store on VTEX has the best price in its structured data
// too, and the page may say what a card pays.
func TestFastStoreSaysWhatACardPays(t *testing.T) {
	const pix = `<b>R$ 50,58</b> no Pix`
	offer := func(price, selling string) string {
		return `{"price":` + price + `,"sellingPrice":` + selling + `,"listPrice":74.9,"priceCurrency":"BRL","seller":{"identifier":"1"}}`
	}
	for name, c := range map[string]struct {
		offers, body string
		list, pix    int64
	}{
		"less at best":             {offer("50.58", "52.69"), "", 5269, 0},
		"and it says with what":    {offer("50.58", "52.69"), pix, 5269, 5058},
		"the same":                 {offer("50.58", "50.58"), "", 5058, 0},
		"not said":                 {`{"price":50.58,"listPrice":74.9}`, "", 5058, 0},
		"not said, and it is Pix":  {`{"price":50.58,"listPrice":74.9}`, pix, 0, 5058},
		"less than the best":       {offer("50.58", "40.00"), "", 5058, 0},
		"another price":            {offer("51.00", "52.69"), "", 5058, 0},
		"two sellers that differ":  {offer("50.58", "52.69") + "," + offer("50.58", "60.00"), "", 5058, 0},
		"something that is no one": {`null`, "", 5058, 0},
	} {
		o := vtexOffer(t, vtexURL, fastPage("50.58", c.offers, c.body))
		if amount(o.ListPrice) != c.list || amount(o.PixPrice) != c.pix {
			t.Errorf("%s: list %+v, Pix %+v", name, o.ListPrice, o.PixPrice)
		}
	}
}

// A price that the page hides until it knows the region is for nobody yet, also
// when the data of the page has it.
func TestVTEXHidesAPriceUntilItKnowsTheRegion(t *testing.T) {
	const ask = `<p>Informe seu CEP para ver os preços</p>`
	io := ioPage(one(ioSeller{name: "Loja", price: "30.99", spot: "27.89", pix: "27.89", quantity: 10, parts: 3}))
	for name, body := range map[string]string{
		"IO":        strings.Replace(io, "<body>", "<body>"+ask, 1),
		"FastStore": fastPage("50.58", `{"price":50.58,"sellingPrice":52.69}`, ask),
	} {
		o := vtexOffer(t, vtexURL, body)
		if o.ListPrice.Status != commerce.StatusUnknown || o.PixPrice.Status != commerce.StatusUnknown || o.Installments.Status != commerce.StatusUnknown {
			t.Errorf("%s: list %+v, Pix %+v, plan %+v", name, o.ListPrice, o.PixPrice, o.Installments)
		}
	}
}

// Some stores escape the text in their structured data as if it were HTML.
func TestTitleWithoutEntities(t *testing.T) {
	body := strings.Replace(shopPage("100.00", "", ""), "Mouse Exemplo M3", "Monitor 24&quot; &amp; Cabo", 1)
	if o := read(t, body); *o.Title.Value != `Monitor 24" & Cabo` {
		t.Errorf("%q", *o.Title.Value)
	}
}
