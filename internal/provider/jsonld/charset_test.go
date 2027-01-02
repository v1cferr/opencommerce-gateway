package jsonld

import (
	"context"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// Stores on older platforms send pages in Latin-1, as browsers read it.
func TestAPageThatIsNotInUTF8(t *testing.T) {
	page1252 := func(meta string) string {
		return "<html><head>" + meta + "<script type=\"application/ld+json\">{\"@type\":\"Product\",\"name\":\"Mem\xf3ria \x96 8GB\",\"offers\":{\"@type\":\"Offer\",\"price\":\"740.00\",\"priceCurrency\":\"BRL\"}}</script></head>" +
			"<body>R$ 740,00 \xe0 vista no Pix</body></html>"
	}
	for name, c := range map[string]struct {
		page, title string
		pix         bool
	}{
		"it says which":          {page1252(`<meta http-equiv="Content-Type" content="text/html; charset=ISO-8859-1">`), "Memória – 8GB", true},
		"the newer way to say":   {page1252(`<meta charset="windows-1252">`), "Memória – 8GB", true},
		"it says nothing":        {page1252(""), "Mem\ufffdria \ufffd 8GB", false},
		"it is in UTF-8 already": {`<meta charset="iso-8859-1"><script type="application/ld+json">{"@type":"Product","name":"Memória","offers":{"@type":"Offer","price":"740.00","priceCurrency":"BRL"}}</script>`, "Memória", false},
	} {
		v := New(&fakeFetcher{pages: map[string]page{productURL: {200, c.page}}})
		o, err := v.LookupOffer(context.Background(), provider.OfferRef{URL: productURL})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if *o.Title.Value != c.title || (o.PixPrice.Value != nil) != c.pix {
			t.Errorf("%s: %q, pix %+v", name, *o.Title.Value, o.PixPrice)
		}
	}
}
