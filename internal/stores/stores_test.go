package stores

import (
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

func TestTheCatalogIsRight(t *testing.T) {
	all, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("it is empty")
	}
}

const good = `{"id":"loja","name":"Loja","host":"www.loja.example","sells":["hardware"],"status":"live","terms":"silent","terms_url":"https://www.loja.example/termos","checked":"2027-01-01","shows":{"offers":5,"price":5}}`

func TestWhatACatalogMayNotSay(t *testing.T) {
	if all, err := parse([]byte("[" + good + "]")); err != nil || all[0].Domain() != "loja.example" {
		t.Fatalf("%+v, %v", all, err)
	}
	for name, change := range map[string][2]string{
		"live though its terms forbid it": {`"silent"`, `"forbidden"`},
		"live and never read":             {`,"shows":{"offers":5,"price":5}`, ``},
		"live without a price":            {`"price":5`, `"price":0`},
		"terms read at no address":        {`"terms_url":"https://www.loja.example/termos",`, ``},
		"not live, and no reason":         {`"live"`, `"blocked"`},
		"no day":                          {`2027-01-01`, `yesterday`},
		"a field nobody knows":            {`"name"`, `"nome"`},
		"a search nobody made":            {`"terms":`, `"search":"magic","terms":`},
		"a host with a path":              {`www.loja.example","sells`, `www.loja.example/x","sells`},
	} {
		bad := strings.Replace(good, change[0], change[1], 1)
		if bad == good {
			t.Fatalf("%s: nothing changed", name)
		}
		if _, err := parse([]byte("[" + bad + "]")); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	twice := strings.Replace(good, `"id":"loja"`, `"id":"loja-2"`, 1)
	if _, err := parse([]byte("[" + good + "," + twice + "]")); err == nil {
		t.Error("two stores with one host: accepted")
	}
	if _, err := parse([]byte("[" + good + "," + good + "]")); err == nil {
		t.Error("the same id twice: accepted")
	}
}

func TestOnlyLiveStoresAreTurnedOn(t *testing.T) {
	all, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		got, err := Find([]string{s.ID})
		if (err == nil) != (s.Status == Live) || (len(got) == 1) != (s.Status == Live) {
			t.Errorf("%s is %s: %v, %v", s.ID, s.Status, got, err)
		}
	}
	if _, err := Find([]string{"no-such-store"}); err == nil {
		t.Error("an unknown store was found")
	}
}

func TestCoverCountsOnlyWhatWasVerified(t *testing.T) {
	m := commerce.Money{AmountMinor: 100, Currency: commerce.BRL}
	mpn := commerce.Known(commerce.StatusVerified, "AB-1", "e")
	got := Cover([]commerce.Offer{
		{VariantID: "gtin:7891000000000", PixPrice: commerce.Known(commerce.StatusVerified, m, "e"), MPN: &mpn},
		{VariantID: "url:x", ListPrice: commerce.Known(commerce.StatusStale, m, "e"), Stock: commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e")},
	})
	if got != (Coverage{Offers: 2, Price: 1, Pix: 1, GTIN: 1, MPN: 1, Stock: 1}) {
		t.Errorf("%+v", got)
	}
}
