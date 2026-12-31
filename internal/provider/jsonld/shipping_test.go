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
		"does not ship":           {one(`,"shippingDetails":{"doesNotShip":true,"shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"free above an amount":    {one(`,"shippingDetails":{"eligibleTransactionVolume":{"price":299},"shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"up to an amount":         {one(`,"shippingDetails":{"shippingRate":{"value":0,"maxValue":40,"currency":"BRL"},` + br + `}`), -1},
		"picked up in the shop":   {one(`,"shippingDetails":{"shippingLabel":"Retirar na loja","shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"label with a condition":  {one(`,"shippingDetails":{"shippingLabel":"Frete grátis acima de R$ 299","shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"label with a region":     {one(`,"shippingDetails":{"shippingLabel":"Frete grátis Sul e Sudeste","shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"rate with a condition":   {one(`,"shippingDetails":{"shippingRate":{"name":"Grátis em compras acima de R$ 299","value":0,"currency":"BRL"},` + br + `}`), -1},
		"named region":            {one(rate(`0`, `"shippingDestination":{"addressCountry":"BR","name":"Grande São Paulo"}`)), -1},
		"does not ship, as text":  {one(`,"shippingDetails":{"doesNotShip":"https://schema.org/True","shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"click and collect":       {one(`,"shippingDetails":{"shippingLabel":"Click & Collect","shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"collected in the shop":   {one(`,"shippingDetails":{"shippingLabel":"Buscar na loja","shippingRate":{"value":0,"currency":"BRL"},` + br + `}`), -1},
		"to all of Brazil":        {one(rate(`0`, `"shippingLabel":"Frete Grátis para todo o Brasil","doesNotShip":"False","shippingDestination":{"addressCountry":"BR","name":"Brasil"}`)), 0},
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

// Collecting the item in the shop costs nothing, and it is not a delivery.
func TestPickupIsNotTheCheapestDelivery(t *testing.T) {
	const br = `"shippingDestination":{"addressCountry":"BR"}`
	o := func() commerce.Offer {
		f := &fakeFetcher{pages: map[string]page{productURL: {200, `<script type="application/ld+json">{"@type":"Product","name":"Mouse","offers":{"price":"280.00","priceCurrency":"BRL","availability":"InStock","shippingDetails":[
			{"shippingLabel":"Clique e Retire","shippingRate":{"value":0,"currency":"BRL"},` + br + `},{"shippingLabel":"Sedex","shippingRate":{"value":"39.90","currency":"BRL"},` + br + `}]}}</script>`}}}
		o, err := New(f).LookupOffer(context.Background(), provider.OfferRef{URL: productURL, CEP: "13560000"})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}()
	if len(o.Shipping) != 1 || amount(o.Shipping[0].Cost) != 3990 {
		t.Errorf("shipping = %+v", o.Shipping)
	}
}
