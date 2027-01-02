package sitemap

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

func soldOutPage(name, price string) string {
	return strings.Replace(productPage(name, price), "InStock", "OutOfStock", 1)
}

const (
	black = base + "/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100"
	pro   = base + "/produto/2/mouse-gamer-exemplo-viper-m3-pro-sem-fio"
)

// nextDay is the store a day later, with another list.
func nextDay(t *testing.T, s *shop, st *Store, days int, urls ...string) {
	t.Helper()
	at := clock.AddDate(0, 0, days)
	st.cfg.Now = func() time.Time { return at }
	s.files[base+"/produtos.xml.gz"] = gz(urlset(urls...))
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Some stores take what is sold out off their list. The page is still there.
func TestFindsWhatTheStoreTookOffItsList(t *testing.T) {
	s := newShop()
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.files[black] = soldOutPage("Mouse Gamer Exemplo Viper M3 Preto", "389.99")
	nextDay(t, s, st, 2, pro)

	got, err := st.Search(context.Background(), provider.SearchQuery{Text: "viper m3"})
	if err != nil || len(got) != 1 || got[0].URL != black {
		t.Fatalf("got %v, %v", got, err)
	}
	if v := got[0].Stock.Value; v == nil || *v != commerce.StockOutOfStock {
		t.Errorf("stock: %+v", got[0].Stock)
	}
	if c := st.Coverage(); c.Listed != 2 || c.Past == 0 || c.ListedAt == nil || !c.ListedAt.Equal(clock.AddDate(0, 0, 2)) {
		t.Errorf("coverage: %+v", c)
	}

	// Back on the list, it is no longer of the past.
	before := st.Coverage().Past
	nextDay(t, s, st, 4, pro, black)
	if c := st.Coverage(); c.Past != before-1 {
		t.Errorf("past listings: %d, and %d before", c.Past, before)
	}
}

func TestPastListingsAreForgotten(t *testing.T) {
	s := newShop()
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	nextDay(t, s, st, 2, pro)
	nextDay(t, s, st, 100, pro)
	if st.Coverage().Past == 0 {
		t.Error("forgotten too soon")
	}
	nextDay(t, s, st, 2+keepPast, pro)
	if n := st.Coverage().Past; n != 0 {
		t.Errorf("%d are still kept", n)
	}

	// A store that closes its doors to robots takes all of it with it.
	nextDay(t, s, st, 300, pro, black)
	nextDay(t, s, st, 302, pro)
	s.files[base+"/robots.txt"] = "User-agent: *\nDisallow: /\n"
	st = open(t, s, st.cfg.Dir)
	st.cfg.Now = func() time.Time { return clock.AddDate(0, 0, 304) }
	if err := st.Refresh(context.Background()); err == nil {
		t.Fatal("the store refuses robots")
	}
	left, _ := os.ReadDir(st.cfg.Dir)
	if len(left) != 0 {
		t.Errorf("left on disk: %v", left)
	}
}

// What is on the list now is read first, and past listings are not counted
// among the pages that were left unread.
func TestPastListingsComeAfterTheList(t *testing.T) {
	s := newShop()
	var now []string
	for i := range maxPages {
		u := fmt.Sprintf("%s/produto/9%d/mouse-exemplo-viper-m3-cor-%d", base, i, i)
		now = append(now, u)
		s.files[u] = productPage("Mouse Exemplo Viper M3", "300.00")
	}
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	nextDay(t, s, st, 2, now...)
	got, err := search(st, "viper m3")
	if err != nil || len(got) != maxPages || slices.Contains(got, black) {
		t.Errorf("got %v, %v", got, err)
	}
}

// A listing that somebody read before is found again, wherever it came from,
// if it is of this store.
func TestReadsListingsThatAreKnown(t *testing.T) {
	s := newShop()
	hidden := base + "/produto/77/abc"
	s.files[hidden] = soldOutPage("Mouse Gamer Exemplo Viper M3 Branco", "350.00")
	s.files[base+"/produtos.xml.gz"] = gz(urlset(pro))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	known := []provider.Listing{
		{URL: "https://outra.example/produto/5", Title: "mouse viper m3"},
		{URL: base + "/produto/6/outro", Title: "teclado"},
		{URL: hidden, Title: "mouse gamer exemplo viper m3 branco"},
	}
	got, err := st.Search(context.Background(), provider.SearchQuery{Text: "viper m3", Known: known})
	if err != nil || len(got) != 1 || got[0].URL != hidden {
		t.Fatalf("got %v, %v", got, err)
	}
	if s.times("https://outra.example/produto/5") != 0 || s.times(base+"/produto/6/outro") != 0 {
		t.Errorf("asked for %v", s.asked)
	}
}

// The store's own search has what its list lacks, such as what partners sell.
func TestAsksTheSearchPageWhenTheListHasLittle(t *testing.T) {
	s := newShop()
	partner := base + "/produto/88/mouse-exemplo-viper-m3-rosa"
	s.files[partner] = productPage("Mouse Exemplo Viper M3 Rosa", "310.00")
	s.files[base+"/busca/viper%20m3"] = fmt.Sprintf(`<script type="application/ld+json">[
		{"@type":"Product","name":"mouse exemplo viper m3 rosa","url":"%s","offers":{"price":310,"priceCurrency":"BRL"}},
		{"@type":"Product","name":"teclado","url":"%s/produto/89/teclado","offers":{"price":10,"priceCurrency":"BRL"}}]</script>`, partner, base)
	st := open(t, s, t.TempDir())
	st.cfg.SearchPage = base + "/busca/{words}"
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := search(st, "viper m3")
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{black, partner}) {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := st.Search(context.Background(), provider.SearchQuery{Text: "viper m3", Brief: true}); err != nil {
		t.Error(err)
	}
	if n := s.times(base + "/busca/viper%20m3"); n != 1 {
		t.Errorf("the search page was read %d times", n)
	}

	// Without it there is still the list.
	delete(s.files, base+"/busca/viper%20m3")
	st = open(t, s, st.cfg.Dir)
	st.cfg.SearchPage = base + "/busca/{words}"
	if got, err := search(st, "viper m3"); err != nil || !slices.Equal(got, []string{black}) {
		t.Errorf("got %v, %v", got, err)
	}
}
