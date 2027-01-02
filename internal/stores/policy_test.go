package stores

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/policy/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type policyCase struct{ URL, Says, Case string }

func policyCases(t *testing.T) (out []policyCase) {
	t.Helper()
	if err := json.Unmarshal(read(t, "cases.json"), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The hook of the agents reads the same files with other code. Both answer the
// same table: see hook_test.go.
func TestWhatIsKnownOfAHost(t *testing.T) {
	all, err := parse(read(t, "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseRefusals(read(t, "refusals.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range policyCases(t) {
		u, err := url.Parse(c.URL)
		if err != nil {
			t.Fatal(err)
		}
		v, why := known(all, r, u, time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC))
		if string(v) != c.Says || (v == "") != (why == "") {
			t.Errorf("%s: %s is %q (%s), want %q", c.Case, c.URL, v, why, c.Says)
		}
	}
}

func TestARefusalEndsOnItsDay(t *testing.T) {
	r, err := parseRefusals([]byte(`{"platforms":[],"refusals":[{"hosts":["loja"],"day":"2027-01-01","again":"2027-02-01","why":"429.","written":"docs/STORES.md"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	u := &url.URL{Host: "www.loja.com.br"}
	for day, want := range map[string]Verdict{"2027-01-31": Stop, "2027-02-01": AskPerson} {
		now, _ := time.Parse(time.DateOnly, day)
		if v, why := known(nil, r, u, now); v != want || !strings.Contains(why, "2027-01-01") || !strings.Contains(why, "docs/STORES.md") {
			t.Errorf("%s: %q, %q", day, v, why)
		}
	}
}

func TestWhatAListOfRefusalsMayNotSay(t *testing.T) {
	const good = `{"platforms":["imagens.example"],"refusals":[{"hosts":["loja"],"day":"2027-01-01","again":"2027-02-01","why":"429.","written":"docs/STORES.md"}]}`
	if _, err := parseRefusals([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"no host":                {`["loja"]`, `[]`},
		"an address":             {`"loja"`, `"https://loja.example"`},
		"every path of the web":  {`"loja"`, `"*"`},
		"a path with no slash":   {`"day"`, `"paths":["api"],"day"`},
		"no day":                 {`"2027-01-01"`, `""`},
		"a day that is no day":   {`"2027-02-01"`, `"soon"`},
		"no reason":              {`"429."`, `""`},
		"written nowhere":        {`"docs/STORES.md"`, `""`},
		"a field nobody knows":   {`"why"`, `"porque"`},
		"a platform with a path": {`"imagens.example"`, `"imagens.example/x"`},
	} {
		bad := strings.Replace(good, change[0], change[1], 1)
		if bad == good {
			t.Fatalf("%s: nothing changed", name)
		}
		if _, err := parseRefusals([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The hosts that were asked though they should not have been, and those that
// refused, on the day after.
func TestTheRealListsStopWhatTheyShould(t *testing.T) {
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, raw := range []string{
		"www.polishop.com.br", "www.arno.com.br", "www.tauste.com.br", "mercadinhossaoluiz.com.br", "shopinfo.com.br",
		"www.savegnago.com.br", "covabra.vteximg.com.br", "www.samsclub.com.br", "www.efacil.com.br", "www.decathlon.com.br",
		"www.gigantec.com.br", "www.studiopc.com.br", "www.sondadelivery.com.br", "www.webcontinental.com.br",
		"www.fujioka.com.br", "www.lojasmm.com", "br-store.acer.com", "www.rihappy.com.br", "www.zaffari.com.br",
		"www.megamamute.com.br", "storeleads.app",
		"www.brastemp.com.br/api/catalog_system/pub/products/search", "www.midea.com.br/api/io/_v/api/intelligent-search/product_search/",
	} {
		u, err := url.Parse("https://" + raw)
		if err != nil {
			t.Fatal(err)
		}
		if v, why, err := Known(u, now); err != nil || v != Stop {
			t.Errorf("%s: %q, %q, %v", raw, v, why, err)
		}
	}
	for _, raw := range []string{"www.kabum.com.br/produto/1", "www.brastemp.com.br/produto/p"} {
		u, _ := url.Parse("https://" + raw)
		if v, _, err := Known(u, now); err != nil || v != Allowed {
			t.Errorf("%s: %q, %v", raw, v, err)
		}
	}
	r, err := parseRefusals(refusalsFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range r.Refusals {
		if _, err := os.Stat("../../" + x.Written); err != nil {
			t.Errorf("%v: %v", x.Hosts, err)
		}
	}
}
