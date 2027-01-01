package resolve

import (
	"slices"
	"testing"
	"time"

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

// The page was read now, and the network's copy is some hours old: what the
// page says is what counts, and the other price is not hidden.
func TestTheNewerValueWinsAndTheOtherIsStated(t *testing.T) {
	seen := now.Add(-5 * time.Hour)
	network := at("lomadee", "lomadee:loja.example:1", "/p/fone", 29990)
	network.ObservedAt = seen
	network.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	network.PixPrice = price(commerce.StatusVerified, 28990)
	page := at("page", "url:https://loja.example/p/fone", "/p/fone", 34990)
	page.Stock = commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")

	for _, offers := range [][]commerce.Offer{{network, page}, {page, network}} {
		m := one(t, offers...)
		if m.ListPrice.Status != commerce.StatusVerified || *m.ListPrice.Value != brl(34990) || len(m.ListPrice.Evidence) != 1 {
			t.Errorf("price %+v", m.ListPrice)
		}
		if m.Overruled == nil || len(m.Overruled.ListPrice) != 1 || m.Overruled.ListPrice[0].Value != brl(29990) || !m.Overruled.ListPrice[0].ObservedAt.Equal(seen) {
			t.Fatalf("overruled %+v", m.Overruled)
		}
		// Both agree on the stock. Nobody confirms the Pix price of the copy
		// whose list price is outdated, so it is not a current one.
		if m.Stock.Status != commerce.StatusCorroborated || m.Overruled.Stock != nil || m.PixPrice.Status != commerce.StatusUnknown || len(m.Overruled.PixPrice) != 1 {
			t.Errorf("stock %+v, pix %+v, overruled %+v", m.Stock, m.PixPrice, m.Overruled)
		}
		for _, e := range m.Evidence {
			if e.ID == m.Overruled.ListPrice[0].Evidence[0] && e.ProviderID != "lomadee" {
				t.Errorf("the old price is said to be of %s", e.ProviderID)
			}
		}
	}
}

// What an older source states stands while nothing newer speaks against its
// prices.
func TestAnOlderPriceThatNobodyDisputes(t *testing.T) {
	network, page := at("lomadee", "lomadee:loja.example:1", "/p/fone", 34990), at("page", "url:https://loja.example/p/fone", "/p/fone", 34990)
	network.ObservedAt = now.Add(-5 * time.Hour)
	network.PixPrice = price(commerce.StatusVerified, 32990)
	m := one(t, network, page)
	if m.ListPrice.Status != commerce.StatusCorroborated || m.PixPrice.Status != commerce.StatusVerified || m.Overruled != nil || !m.ObservedAt.Equal(network.ObservedAt) {
		t.Errorf("%+v", m)
	}
}

// Nothing says who is right when both were seen at about the same time, and no
// value becomes current for being newer than a stale one.
func TestWhenNewerDoesNotDecide(t *testing.T) {
	a := at("lomadee", "lomadee:loja.example:1", "/p/fone", 29990)
	b := at("page", "url:https://loja.example/p/fone", "/p/fone", 34990)
	a.ObservedAt = now.Add(-10 * time.Minute)
	if m := one(t, a, b); m.ListPrice.Status != commerce.StatusConflicting || m.Overruled != nil {
		t.Errorf("price %+v, overruled %+v", m.ListPrice, m.Overruled)
	}
	// Sources that disagree on the condition are a conflict at any age.
	a.ObservedAt = now.Add(-5 * time.Hour)
	used, isNew := commerce.Known(commerce.StatusVerified, commerce.ConditionUsed, "e1"), commerce.Known(commerce.StatusVerified, commerce.ConditionNew, "e1")
	a.Condition, b.Condition = &used, &isNew
	if m := one(t, a, b); m.Condition.Status != commerce.StatusConflicting {
		t.Errorf("condition %+v", m.Condition)
	}
	// A verified price of some hours ago is better than a newer guess.
	b.ListPrice = price(commerce.StatusInferred, 34990)
	if m := one(t, a, b); *m.ListPrice.Value != brl(29990) || m.ListPrice.Status != commerce.StatusVerified {
		t.Errorf("price %+v", m.ListPrice)
	}
}
