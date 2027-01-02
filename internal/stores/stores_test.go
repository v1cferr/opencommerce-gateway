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

const good = `{"id":"loja","name":"Loja","host":"www.loja.example","sells":["hardware"],"status":"live","terms":"silent","terms_url":"https://www.loja.example/termos","checked":"2027-01-01","advice":"activate","shows":{"offers":5,"price":5}}`

func TestWhatACatalogMayNotSay(t *testing.T) {
	if all, err := parse([]byte("[" + good + "]")); err != nil || all[0].Domain() != "loja.example" {
		t.Fatalf("%+v, %v", all, err)
	}
	for name, change := range map[string][2]string{
		"live though its terms forbid it":    {`"silent"`, `"forbidden"`},
		"live and never read":                {`,"shows":{"offers":5,"price":5}`, ``},
		"live without a price":               {`"price":5`, `"price":0`},
		"terms read at no address":           {`"terms_url":"https://www.loja.example/termos",`, ``},
		"not live, and no reason":            {`"live"`, `"blocked"`},
		"no day":                             {`2027-01-01`, `yesterday`},
		"an advice nobody knows":             {`"activate"`, `"maybe"`},
		"limits that it does not name":       {`"activate"`, `"limits"`},
		"to ask first, and not why":          {`"activate"`, `"ask"`},
		"advised though its terms forbid it": {`"live","terms":"silent"`, `"blocked","note":"no","terms":"forbidden"`},
		"a field nobody knows":               {`"name"`, `"nome"`},
		"a search nobody made":               {`"terms":`, `"search":"magic","terms":`},
		"a sitemap of a kind nobody knows":   {`"terms":`, `"lists":"some","terms":`},
		"a search page of another host":      {`"terms":`, `"search_page":"https://outra.example/busca/{words}","terms":`},
		"a search page without the words":    {`"terms":`, `"search_page":"https://www.loja.example/busca","terms":`},
		"a list beside no search":            {`"terms":`, `"list_too":true,"why":"it said so","terms":`},
		"a host with a path":                 {`www.loja.example","sells`, `www.loja.example/x","sells`},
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

// That a store can be read and that it may be used are two facts, and a name in
// the configuration is the third: who runs the gateway wants it.
func TestOnlyStoresThatWorkAndMayBeUsedAreTurnedOn(t *testing.T) {
	store := func(id, status, advice string) string {
		return strings.NewReplacer(`"id":"loja"`, `"id":"`+id+`"`, "www.loja.example\",\"sells", id+`.example","sells`,
			`"live"`, `"`+status+`","note":"why not"`, `"activate"`, `"`+advice+`","why":"a reason"`).Replace(good)
	}
	unreviewed := strings.NewReplacer(`"advice":"no","why":"a reason",`, "").Replace(store("h", "live", "no"))
	all, err := parse([]byte("[" + strings.Join([]string{
		store("a", "live", "activate"), store("b", "live", "limits"), store("c", "live", "ask"), store("d", "live", "no"),
		store("e", "candidate", "activate"), store("f", "blocked", "no"), unreviewed,
	}, ",") + "]"))
	if err != nil {
		t.Fatal(err)
	}
	for id, says := range map[string]string{"a": "", "b": "", "c": "a reason", "d": "a reason", "e": "why not", "f": "why not", "g": "catalog", "h": "reviewed"} {
		got, err := find(all, []string{id})
		if says == "" && (err != nil || len(got) != 1) || says != "" && (err == nil || len(got) != 0 || !strings.Contains(err.Error(), says)) {
			t.Errorf("%s: %v, %v", id, got, err)
		}
	}
	if _, err := find(all, []string{"c"}); err == nil || !strings.Contains(err.Error(), "OCG_DISCOVERY_STORES") {
		t.Errorf("who has the store's permission is not told what to do: %v", err)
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
