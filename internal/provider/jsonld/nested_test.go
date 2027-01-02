package jsonld

import (
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Stores on VTEX put the offers of the sellers inside an AggregateOffer, whose
// range may span prices that are not for sale. What the offers state is the
// price, the stock and the condition.
func TestOffersInsideAnAggregate(t *testing.T) {
	one := `{"@type":"Offer","price":379.9,"priceCurrency":"BRL","availability":"http://schema.org/InStock","itemCondition":"http://schema.org/NewCondition","priceValidUntil":"2099-12-30T00:00:00Z","seller":{"@type":"Organization","name":"Loja"}}`
	two := `{"@type":"Offer","price":390,"priceCurrency":"BRL","availability":"http://schema.org/OutOfStock","seller":{"@type":"Organization","name":"Outra"}}`
	agg := func(low, high, count, offers string) string {
		return `<script type="application/ld+json">{"@type":"Product","name":"SSD Exemplo","offers":{"@type":"AggregateOffer","lowPrice":` + low + `,"highPrice":` + high + `,"offerCount":` + count + `,"priceCurrency":"BRL","offers":` + offers + `}}</script>`
	}
	known, conflict, unknown := commerce.StatusVerified, commerce.StatusConflicting, commerce.StatusUnknown
	for name, c := range map[string]struct {
		body         string
		price, stock commerce.Status
		seller       string
	}{
		"one offer, and a range that goes beyond it": {agg("379.9", "399.9", "1", "["+one+"]"), known, known, "Loja"},
		"one offer that is not in a list":            {agg("379.9", "379.9", "1", one), known, known, "Loja"},
		"the count as text":                          {agg("379.9", "399.9", `"1"`, "["+one+"]"), known, known, "Loja"},
		"two sellers state two things":               {agg("379.9", "390", "2", "["+one+","+two+"]"), conflict, unknown, "loja.example"},
		"offers that are not there":                  {agg("379.9", "399.9", "3", "["+one+"]"), conflict, unknown, ""},
		"an offer above the lowest price":            {agg("300", "399.9", "1", "["+one+"]"), conflict, unknown, ""},
		"something that is no offer":                 {agg("379.9", "399.9", "1", `["x"]`), conflict, unknown, ""},
		"none":                                       {agg("379.9", "399.9", "0", `[]`), conflict, unknown, ""},
	} {
		o := lookupPage(t, c.body)
		if o.ListPrice.Status != c.price || o.Stock.Status != c.stock || c.seller != "" && o.Merchant.Name != c.seller {
			t.Errorf("%s: price %s, stock %s, sold by %s", name, o.ListPrice.Status, o.Stock.Status, o.Merchant.Name)
		}
		if c.price == known && (o.ListPrice.Value.AmountMinor != 37990 || o.Condition == nil || *o.Condition.Value != commerce.ConditionNew) {
			t.Errorf("%s: %+v, %+v", name, o.ListPrice, o.Condition)
		}
	}
	// The price of a sold-out product is 0 in them, which is no price.
	o := lookupPage(t, agg("0", "0", "1", `[{"@type":"Offer","price":0,"priceCurrency":"BRL","availability":"http://schema.org/OutOfStock","seller":{"name":"Loja"}}]`))
	if o.ListPrice.Status != unknown || o.Stock.Status != known || *o.Stock.Value != commerce.StockOutOfStock {
		t.Errorf("sold out: %+v, %+v", o.ListPrice, o.Stock)
	}
}
