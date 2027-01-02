package sitemap

import (
	"context"
	"errors"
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

// leave puts pages on the list, and takes them off a day later.
func leave(t *testing.T, s *shop, listed, gone []string) *Store {
	t.Helper()
	s.files[base+"/produtos.xml.gz"] = gz(urlset(slices.Concat(listed, gone)...))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	nextDay(t, s, st, 2, listed...)
	s.asked = nil
	return st
}

func (s *shop) products() (n int) {
	for _, a := range s.asked {
		if strings.Contains(a, "/produto/") {
			n++
		}
	}
	return n
}

// Pages that are gone for good cost a few requests, once.
func TestDeadPastListingsAreNotAskedAgain(t *testing.T) {
	for name, moved := range map[string]bool{"not there": false, "sent to the home page": true} {
		t.Run(name, func(t *testing.T) {
			s := newShop()
			s.moved = map[string]string{}
			var dead []string
			for i := range 6 {
				u := fmt.Sprintf("%s/produto/%d/viper-m3", base, 100+i)
				if dead = append(dead, u); moved {
					s.moved[u] = base + "/"
				}
			}
			alive := base + "/produto/900/mouse-gamer-exemplo-viper-m3-branco"
			s.files[alive] = soldOutPage("Mouse Gamer Exemplo Viper M3 Branco", "350.00")
			st := leave(t, s, []string{pro}, append(dead, alive))

			// Not all of them fit in one search, and it says so.
			got, err := search(st, "viper m3")
			var unread provider.Unread
			if len(got) != 0 || !errors.As(err, &unread) || unread != 3 || s.products() != maxTriesPast {
				t.Errorf("first: %v, %v, %d requests", got, err, s.products())
			}
			if got, err := search(st, "viper m3"); err != nil || !slices.Equal(got, []string{alive}) {
				t.Errorf("second: %v, %v", got, err)
			}
			n := s.products()
			st.cfg.Now = func() time.Time { return clock.AddDate(0, 0, 3) } // nothing is remembered as read
			if _, err := search(st, "viper m3"); err != nil || s.products() != n+1 {
				t.Errorf("third: %v, %d requests more", err, s.products()-n)
			}
			nextDay(t, s, st, 4, pro)
			if c := st.Coverage(); c.Past != 1 {
				t.Errorf("%d past listings are kept", c.Past)
			}
		})
	}
}

// A list to buy has many searches, and nothing sold out can fill it.
func TestBriefSearchesLeaveThePastAlone(t *testing.T) {
	s := newShop()
	s.files[black] = soldOutPage("Mouse Gamer Exemplo Viper M3 Preto", "389.99")
	st := leave(t, s, []string{pro}, []string{black})
	got, err := st.Search(context.Background(), provider.SearchQuery{Text: "viper m3", Brief: true})
	if err != nil || len(got) != 0 || s.products() != 0 {
		t.Errorf("%v, %v, %d requests", got, err, s.products())
	}
}

// The exact item is read first, whatever the search page of the store shows.
func TestThePartNumberComesBeforeTheSearchPage(t *testing.T) {
	const mpn = "AB01-04640100"
	for name, listed := range map[string][]string{"listed": {pro, black}, "known from before": {pro}} {
		t.Run(name, func(t *testing.T) {
			s := newShop()
			s.files[black] = soldOutPage("Mouse Gamer Exemplo Viper M3 Preto AB01-04640100", "389.99")
			var items []string
			for i := range 6 {
				u := fmt.Sprintf("%s/produto/9%d/mouse-exemplo-viper-m3", base, i)
				s.files[u] = productPage("Mouse Exemplo Viper M3", "150.00")
				items = append(items, fmt.Sprintf(`{"@type":"Product","name":"mouse exemplo viper m3","url":"%s","offers":{"price":150,"priceCurrency":"BRL"}}`, u))
			}
			s.files[base+"/busca/viper%20m3"] = `<script type="application/ld+json">[` + strings.Join(items, ",") + `]</script>`
			s.files[base+"/produtos.xml.gz"] = gz(urlset(listed...))
			st := open(t, s, t.TempDir())
			st.cfg.SearchPage = base + "/busca/{words}"
			if err := st.Refresh(context.Background()); err != nil {
				t.Fatal(err)
			}
			got, err := st.Search(context.Background(), provider.SearchQuery{Text: "viper m3", MPN: mpn, Known: []provider.Listing{{URL: black, Title: "mouse gamer exemplo viper m3 preto AB01-04640100"}}})
			if len(got) == 0 || got[0].URL != black {
				t.Errorf("got %v, %v", got, err)
			}
		})
	}
}

// One old listing of the part number does not mean that the list has no more.
func TestAKnownListingDoesNotHideWhatWasNotRead(t *testing.T) {
	s := newShop()
	var now []string
	for i := range 30 {
		u := fmt.Sprintf("%s/produto/9%d/mouse-exemplo-viper-m3-cor-%d", base, i, i)
		now = append(now, u)
		s.files[u] = productPage("Mouse Exemplo Viper M3", "300.00")
	}
	st := leave(t, s, now, []string{black})
	for name, known := range map[string][]provider.Listing{
		"left the list": nil,
		"still on it":   {{URL: now[29], Title: "mouse exemplo viper m3 AB01-04640100"}},
	} {
		_, err := st.Search(context.Background(), provider.SearchQuery{Text: "viper m3", MPN: "AB01-04640100", Known: known})
		var unread provider.Unread
		if !errors.As(err, &unread) || unread < 20 {
			t.Errorf("%s: %v", name, err)
		}
		if known != nil && s.times(now[29]) != 1 {
			t.Errorf("%s: the page with the part number was not read", name)
		}
	}
}

// Words that say nothing to an address would compare all that was ever listed.
func TestThePastIsNotComparedWithoutWords(t *testing.T) {
	s := newShop()
	s.files[black] = soldOutPage("Mouse Gamer Exemplo Viper M3 Preto", "389.99")
	st := leave(t, s, []string{pro}, []string{black})
	st.cfg.Terms = func(string) []string { return nil }
	if got, err := search(st, "viper m3"); err != nil || len(got) != 0 {
		t.Errorf("%v, %v", got, err)
	}
}
