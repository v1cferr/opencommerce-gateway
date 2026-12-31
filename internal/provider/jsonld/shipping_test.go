package jsonld

import (
	"context"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

func TestDeliveryAsThePageStatesIt(t *testing.T) {
	const br = `"shippingDestination":{"@type":"DefinedRegion","addressCountry":"BR"}`
	const days = `,"deliveryTime":{"handlingTime":{"minValue":0,"maxValue":1,"unitCode":"DAY"},"transitTime":{"minValue":2,"maxValue":5,"unitCode":"DAY"}}`
	one := func(details string) string {
		return `{"price":"270.00","priceCurrency":"BRL","availability":"InStock"` + details + `}`
	}
	rate := func(v, dest string) string {
		return `,"shippingDetails":{"@type":"OfferShippingDetails","shippingRate":{"value":` + v + `,"currency":"BRL"},` + dest + days + `}`
	}
	for name, c := range map[string]struct {
		offers string
		want   int64 // -1: not stated
	}{
		"paid":                    {one(rate(`"15.90"`, br)), 1590},
		"free":                    {one(rate(`0`, br)), 0},
		"not stated":              {one(``), -1},
		"one state only":          {one(rate(`0`, `"shippingDestination":{"addressCountry":"BR","addressRegion":"SP"}`)), -1},
		"some postal codes":       {one(rate(`0`, `"shippingDestination":{"addressCountry":"BR","postalCodeRange":{"postalCodeBegin":"01000"}}`)), -1},
		"another country":         {one(rate(`0`, `"shippingDestination":{"addressCountry":"PT"}`)), -1},
		"no destination":          {one(`,"shippingDetails":{"shippingRate":{"value":0,"currency":"BRL"}}`), -1},
		"negative":                {one(rate(`"-5"`, br)), -1},
		"another currency":        {one(`,"shippingDetails":{"shippingRate":{"value":5,"currency":"USD"},` + br + `}`), -1},
		"no rate":                 {one(`,"shippingDetails":{` + br + `}`), -1},
		"sellers that differ":     {`[` + one(rate(`0`, br)) + `,` + one(rate(`"15.90"`, br)) + `]`, -1},
		"a seller that is silent": {`[` + one(rate(`0`, br)) + `,` + one(``) + `]`, -1},
	} {
		body := `<script type="application/ld+json">{"@type":"Product","name":"Mouse","offers":` + c.offers + `}</script><p>Frete grátis nas compras acima de R$ 299</p>`
		f := &fakeFetcher{pages: map[string]page{productURL: {200, body}}}
		o, err := New(f).LookupOffer(context.Background(), provider.OfferRef{URL: productURL, CEP: "13560000"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.want < 0 {
			if len(o.Shipping) != 0 {
				t.Errorf("%s: %+v", name, o.Shipping)
			}
			continue
		}
		if len(o.Shipping) != 1 || amount(o.Shipping[0].Cost) != c.want || o.Shipping[0].Cost.Status != commerce.StatusVerified || *o.Shipping[0].DeliveryDays.Value != (commerce.DayRange{Min: 2, Max: 6}) {
			t.Errorf("%s: %+v", name, o.Shipping)
		}
		// Nobody asked for a CEP: there is no delivery to state.
		if o, _ := lookup(t, f, productURL); len(o.Shipping) != 0 {
			t.Errorf("%s: shipping without a CEP: %+v", name, o.Shipping)
		}
	}
}
