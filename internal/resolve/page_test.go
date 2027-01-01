package resolve

import (
	"slices"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// at is an offer of a source for one address of the store.
func at(source, variant, path string, minor int64) commerce.Offer {
	o := offer(source, variant, now)
	o.ID, o.URL, o.ListPrice = source+":"+variant+":"+path, "https://www.loja.example"+path, price(commerce.StatusVerified, minor)
	return o
}

func sku(o commerce.Offer, code string) commerce.Offer {
	f := commerce.Known(commerce.StatusVerified, code, "e1")
	o.SKU = &f
	return o
}

// An affiliate network that points to a page of a store, and that page, are
// one offer with two sources.
func TestOnePageIsOneOffer(t *testing.T) {
	for name, tc := range map[string][2]commerce.Offer{
		"no GTIN":                {at("lomadee", "lomadee:loja.example:1", "/p/fone?utm_source=x&gclid=1", 34990), at("page", "url:https://loja.example/p/fone", "/p/fone/", 34990)},
		"only the page has one":  {at("lomadee", "lomadee:loja.example:1", "/p/fone", 34990), at("page", "gtin:7891234567895", "/p/fone", 34990)},
		"only the network does":  {at("lomadee", "gtin:7891234567895", "/p/fone", 34990), at("page", "url:https://loja.example/p/fone", "/p/fone", 34990)},
		"a product in the query": {at("lomadee", "lomadee:loja.example:1", "/p?id=7&utm_campaign=x", 34990), at("page", "url:https://loja.example/p?id=7", "/p?id=7", 34990)},
		"one store code":         {sku(at("lomadee", "lomadee:loja.example:1", "/p/fone", 34990), "4711"), sku(at("page", "url:https://loja.example/p/fone", "/p/fone", 34990), "4711")},
	} {
		a, b := one(t, tc[0], tc[1]), one(t, tc[1], tc[0])
		if a.ID != b.ID {
			t.Errorf("%s: the order changes the ID: %s, %s", name, a.ID, b.ID)
		}
		if a.ListPrice.Status != commerce.StatusCorroborated || len(a.Evidence) != 2 {
			t.Errorf("%s: price %+v, evidence %+v", name, a.ListPrice, a.Evidence)
		}
		gtin := slices.ContainsFunc(tc[:], func(o commerce.Offer) bool { _, ok := variantGTIN(o); return ok })
		if _, ok := variantGTIN(a); ok != gtin {
			t.Errorf("%s: variant %s", name, a.VariantID)
		}
	}
}

func TestWhatIsNotOneOffer(t *testing.T) {
	network := func(id, path string) commerce.Offer { return at("lomadee", "lomadee:loja.example:"+id, path, 34990) }
	page := func(path string) commerce.Offer { return at("page", "url:https://loja.example"+path, path, 34990) }
	titled := func(o commerce.Offer) commerce.Offer {
		f := commerce.Known(commerce.StatusVerified, "Fone Exemplo Preto", "e1")
		o.Title = &f
		return o
	}
	for name, offers := range map[string][]commerce.Offer{
		"variants in the address":    {network("1", "/p/fone?cor=azul"), page("/p/fone?cor=preto")},
		"the address leaves it open": {network("1", "/p/fone?cor=azul"), page("/p/fone")},
		"two options, no code":       {network("1", "/p/fone"), network("2", "/p/fone"), page("/p/fone")},
		"two codes of the store":     {sku(network("1", "/p/fone"), "1"), sku(page("/p/fone"), "2")},
		"two GTINs":                  {at("lomadee", "gtin:7891234567895", "/p/fone", 1), at("page", "gtin:7891234567888", "/p/fone", 1)},
		"two sellers":                {soldBy("Vendedor A", network("1", "/p/fone"), 1), soldBy("Vendedor B", page("/p/fone"), 1)},
		"one source, two options":    {network("1", "/p/fone"), network("2", "/p/fone")},
		"one title, two pages":       {titled(network("1", "/p/fone")), titled(page("/p/fone-2"))},
		"one code, two pages":        {sku(network("1", "/p/fone"), "4711"), sku(page("/p/fone-2"), "4711")},
	} {
		if got := Merge(offers); len(got) != len(offers) {
			t.Errorf("%s: %d offers became %d", name, len(offers), len(got))
		}
	}
}

// The network says nothing of a code, and two readers of the page state two:
// it is of none of them.
func TestThreeSourcesThatDoNotAgree(t *testing.T) {
	network := at("lomadee", "gtin:7891234567895", "/p/fone", 34990)
	x := sku(at("page", "url:https://loja.example/p/fone", "/p/fone", 34990), "1")
	y := sku(at("feed", "feed:2", "/p/fone", 34990), "2")
	if got := Merge([]commerce.Offer{x, network, y}); len(got) != 3 {
		t.Errorf("%d offers: %+v", len(got), got)
	}
}

// Of several options that the network lists for a page, the store's code says
// which one the page is about.
func TestTheStoreCodeChoosesTheOption(t *testing.T) {
	blue := sku(at("lomadee", "lomadee:loja.example:41", "/p/fone", 30000), "41")
	black := sku(at("lomadee", "lomadee:loja.example:42", "/p/fone", 34990), "42")
	page := sku(at("page", "url:https://loja.example/p/fone", "/p/fone", 34990), "42")
	got := Merge([]commerce.Offer{blue, page, black})
	if len(got) != 2 || got[0].ID != blue.ID || got[1].ListPrice.Status != commerce.StatusCorroborated {
		t.Errorf("%+v", got)
	}
}
