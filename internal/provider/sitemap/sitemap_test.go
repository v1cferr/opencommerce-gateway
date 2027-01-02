package sitemap

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

var clock = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// shop is a synthetic store: the real robots.txt, sitemap and page code runs
// against it, and only the network is replaced.
type shop struct {
	mu     sync.Mutex
	files  map[string]string
	status map[string]int
	moved  map[string]string
	asked  []string
}

func (s *shop) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, raw)
	u, err := url.Parse(raw)
	if err != nil {
		return egress.Response{}, err
	}
	r := egress.Response{URL: u, StatusCode: 200, FetchedAt: clock}
	if c := s.status[raw]; c != 0 {
		r.StatusCode = c
		return r, nil
	}
	if to := s.moved[raw]; to != "" {
		if r.URL, err = url.Parse(to); err != nil {
			return egress.Response{}, err
		}
		return r, nil
	}
	body, ok := s.files[raw]
	if !ok {
		r.StatusCode = 404
	}
	r.Body = []byte(body)
	return r, nil
}

func (s *shop) times(raw string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asked {
		if a == raw {
			n++
		}
	}
	return n
}

func productPage(name, price string) string {
	return `<script type="application/ld+json">{"@type":"Product","name":"` + name + `","offers":{"price":"` + price + `","priceCurrency":"BRL","availability":"InStock"}}</script>`
}

func urlset(urls ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">`)
	for _, u := range urls {
		b.WriteString(`<url><loc>` + u + `</loc><image:image><image:loc>https://www.loja.example/img/viper-m3.jpg</image:loc></image:image></url>`)
	}
	return b.String() + `</urlset>`
}

func gz(s string) string {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.String()
}

const base = "https://www.loja.example"

func newShop() *shop {
	return &shop{status: map[string]int{}, files: map[string]string{
		base + "/robots.txt":  "User-agent: *\nDisallow: /carrinho\nSitemap: " + base + "/sitemap.xml\n",
		base + "/sitemap.xml": `<sitemapindex><sitemap><loc>` + base + `/blog.xml</loc></sitemap><sitemap><loc><![CDATA[` + base + `/produtos.xml.gz]]></loc></sitemap></sitemapindex>`,
		base + "/blog.xml":    urlset(base + "/blog/como-escolher-um-mouse"),
		base + "/produtos.xml.gz": gz(urlset(
			base+"/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100",
			base+"/produto/2/mouse-gamer-exemplo-viper-m3-pro-sem-fio",
			base+"/produto/3/mouse-gamer-exemplo-viper-m2",
			"https://outra.example/produto/4/mouse-exemplo-viper-m3",
		)),
		base + "/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100": productPage("Mouse Gamer Exemplo Viper M3 Preto", "389.99"),
		base + "/produto/2/mouse-gamer-exemplo-viper-m3-pro-sem-fio":         productPage("Mouse Gamer Exemplo Viper M3 Pro", "900.00"),
	}}
}

func open(t *testing.T, s *shop, dir string) *Store {
	t.Helper()
	st, err := New(Config{
		Host: "www.loja.example", Dir: dir, Pages: jsonld.New(s), Files: s,
		Fits: func(q, title string) Fit {
			if strings.Contains(title, "viper m3") && !strings.Contains(title, " pro ") {
				return Fits
			}
			return Other
		},
		Terms: func(q string) []string { return strings.Fields(strings.ToLower(q)) },
		Now:   func() time.Time { return clock }, Gap: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func search(st *Store, q string) (urls []string, err error) {
	offers, err := st.Search(context.Background(), provider.SearchQuery{Text: q})
	for _, o := range offers {
		urls = append(urls, o.URL)
	}
	return urls, err
}

func TestFindsAProductThroughTheSitemap(t *testing.T) {
	s, dir := newShop(), filepath.Join(t.TempDir(), "lists")
	st := open(t, s, dir)
	if _, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrUnavailable) {
		t.Fatalf("before the first read: %v", err)
	}
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := search(st, "Exemplo Viper M3")
	want := base + "/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100"
	if err != nil || !slices.Equal(got, []string{want}) {
		t.Fatalf("offers = %v, %v", got, err)
	}
	if n := s.times(base + "/produto/2/mouse-gamer-exemplo-viper-m3-pro-sem-fio"); n != 0 {
		t.Errorf("read the page of another product %d times", n)
	}
	// Another search soon after does not read the page again.
	if _, err := search(st, "Exemplo Viper M3"); err != nil || s.times(want) != 1 {
		t.Errorf("page read %d times, %v", s.times(want), err)
	}
	if got, err := search(st, "geladeira"); err != nil || len(got) != 0 {
		t.Errorf("geladeira = %v, %v", got, err)
	}
	// The list outlives the process: a restart answers without reading it.
	before := s.times(base + "/sitemap.xml")
	again := open(t, s, dir)
	if got, err := search(again, "exemplo viper m3"); err != nil || len(got) != 1 || s.times(base+"/sitemap.xml") != before {
		t.Errorf("after a restart: %v, %v", got, err)
	}
	if err := again.Refresh(context.Background()); err != nil || s.times(base+"/sitemap.xml") != before {
		t.Errorf("a fresh list was read again (%v)", err)
	}
	for _, f := range []string{"", indexName("www.loja.example")} {
		if i, err := os.Stat(filepath.Join(dir, f)); err != nil || i.Mode().Perm()&0o077 != 0 {
			t.Errorf("%q is readable by others: %v %v", f, i.Mode(), err)
		}
	}
}

func TestRespectsTheStore(t *testing.T) {
	for name, robots := range map[string]string{
		"no robots allowed": "User-agent: *\nDisallow: /\nSitemap: " + base + "/sitemap.xml\n",
		"AI agents opt out": "User-agent: *\nAllow: /\nUser-agent: Claude-User\nDisallow: /\nSitemap: " + base + "/sitemap.xml\n",
	} {
		s, dir := newShop(), t.TempDir()
		if err := open(t, s, dir).Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		// The store closes its doors after a first read.
		s.files[base+"/robots.txt"] = robots
		st := open(t, s, dir)
		st.cfg.Now = func() time.Time { return clock.Add(refreshEvery + time.Hour) }
		if err := st.Refresh(context.Background()); !errors.Is(err, jsonld.ErrDisallowed) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, indexName("www.loja.example"))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the list was kept: %v", name, err)
		}
	}
	// A refusal in the middle stops the reading and keeps the old list.
	s := newShop()
	s.status[base+"/produtos.xml.gz"] = 429
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); !errors.Is(err, provider.ErrRateLimited) {
		t.Errorf("429: %v", err)
	}
	if n := s.times(base + "/blog.xml"); n != 0 {
		t.Errorf("went on after a 429")
	}
}

func TestReportsPagesThatFail(t *testing.T) {
	s := newShop()
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.status[base+"/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100"] = 503
	if _, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
	// A product that left the store is an answer, not a failure.
	s.status[base+"/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100"] = 404
	st = open(t, s, st.cfg.Dir)
	if got, err := search(st, "exemplo viper m3"); err != nil || len(got) != 0 {
		t.Errorf("gone: %v, %v", got, err)
	}
}

// Page after page is not asked of a store that fails.
func TestGivesUpOnAStoreThatFails(t *testing.T) {
	s := newShop()
	var urls []string
	for i := range 2 * maxTries {
		u := fmt.Sprintf("%s/produto/%d/exemplo-viper-m3", base, 500+i)
		urls = append(urls, u)
		s.status[u] = 500
	}
	s.files[base+"/produtos.xml.gz"] = gz(urlset(urls...))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := len(s.asked)
	if _, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrUnavailable) || len(s.asked)-before > maxPages+1 { // and its robots.txt
		t.Errorf("%d requests, %v", len(s.asked)-before, err)
	}
}

func TestBoundsPagesPerSearch(t *testing.T) {
	s := newShop()
	var urls []string
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		u := base + "/produto/" + n + "/exemplo-viper-m3-" + n
		urls = append(urls, u)
		s.files[u] = productPage("Exemplo Viper M3 "+n, "100.00")
	}
	numbered := base + "/produto/99/exemplo-viper-m3-edicao-muito-especial-cd02-77"
	s.files[numbered] = productPage("Exemplo Viper M3 CD02-77", "100.00")
	s.files[base+"/produtos.xml.gz"] = gz(urlset(append(urls, numbered)...))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	offers, err := st.Search(context.Background(), provider.SearchQuery{Text: "exemplo viper m3", MPN: "CD02-77"})
	// Only one page has the part number, and it was read.
	if err != nil || len(offers) != maxPages {
		t.Fatalf("%d offers, %v", len(offers), err)
	}
	if _, err := search(st, "exemplo viper m3"); err != provider.Unread(len(urls)+1-morePages) { //nolint:errorlint // alone, and not wrapped
		t.Errorf("without it: %v", err)
	}
	// No address has this one: it may be in any page that fits the words.
	_, err = st.Search(context.Background(), provider.SearchQuery{Text: "exemplo viper m3", MPN: "CD02-55"})
	if err != provider.Unread(len(urls)+1-morePages) { //nolint:errorlint // alone, and not wrapped
		t.Errorf("with a part number that no address has: %v", err)
	}
	if offers[0].URL != numbered {
		t.Errorf("the page with the part number comes first, got %s", offers[0].URL)
	}
}

// Lists keep products that the store no longer sells.
// Seen in a large store: its list has its own search pages. Their addresses
// fit a search better than any product does, and they lead to an address that
// its robots.txt closes.
func TestSearchPagesAreNotProducts(t *testing.T) {
	s := newShop()
	product := base + "/produto/7/exemplo-viper-m3-sem-fio-preto"
	s.files[product] = productPage("Exemplo Viper M3", "100.00")
	s.files[base+"/produtos.xml.gz"] = gz(urlset(base+"/busca/exemplo-viper-m3", base+"/Search/exemplo-viper-m3", base+"/loja/pesquisa/exemplo-viper-m3", product))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := search(st, "exemplo viper m3")
	if err != nil || !slices.Equal(got, []string{product}) {
		t.Errorf("%v, %v", got, err)
	}
	for _, u := range s.asked {
		if strings.Contains(strings.ToLower(u), "/busca/") || strings.Contains(u, "/Search/") || strings.Contains(u, "/pesquisa/") {
			t.Errorf("asked for %s", u)
		}
	}
}

func TestAddressesOfSearchPages(t *testing.T) {
	for path, want := range map[string]bool{
		"/busca/mouse": true, "/buscas/mouse": true, "/loja/pesquisa?q=mouse": true, "/search-results/mouse": true, "/resultado-busca/mouse": true, "/catalogsearch/result": true,
		"/livros/pesquisa/metodologia-123/p": false, "/search/produto/123/mouse": false, "/produto/1/busca-polo": false, "/pesquisador-senior/p": false,
	} {
		if got := isSearch(base + path); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
}

func TestDeadPagesDoNotUseUpTheSearch(t *testing.T) {
	s := newShop()
	var urls []string
	for i := range 2 * maxTries {
		u := fmt.Sprintf("%s/produto/%d/exemplo-viper-m3", base, 100+i)
		urls = append(urls, u)
		s.files[u] = productPage("Exemplo Viper M3", "100.00")
		if i < maxPages {
			s.status[u] = 404
		}
	}
	s.files[base+"/produtos.xml.gz"] = gz(urlset(urls...))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.Unread(maxTries*2-maxPages-morePages)) || len(got) != morePages {
		t.Errorf("%d offers, %v", len(got), err)
	}
	// A store where everything is gone is not asked for every page it lists.
	for _, u := range urls {
		s.status[u] = 404
	}
	st = open(t, s, st.cfg.Dir)
	before := len(s.asked)
	if got, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.Unread(2*maxTries-moreTries)) || len(got) != 0 {
		t.Errorf("all gone: %v, %v", got, err)
	}
	if n := len(s.asked) - before; n > moreTries+1 { // and its robots.txt
		t.Errorf("%d requests", n)
	}
}

// Seen with a list of six things: searches waited for each other until little
// time was left, and the page that was asked for then did not come. The store
// was as fast as always, and three of these kept it out of the next question.
func TestDoesNotAskForAPageAtTheLastMoment(t *testing.T) {
	s := newShop()
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st.cfg.Gap, st.next = time.Second, time.Now().Add(17*time.Second) // a tenth of the time is kept for the answer
	before := len(s.asked)
	_, err := st.Search(ctx, provider.SearchQuery{Text: "exemplo viper m3"})
	if !errors.Is(err, provider.ErrRateLimited) || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	if n := len(s.asked) - before; n != 0 {
		t.Errorf("%d requests", n)
	}
}

func TestStaleListIsNotUsed(t *testing.T) {
	st := open(t, newShop(), t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.cfg.Now = func() time.Time { return clock.Add(maxAge + time.Hour) }
	if _, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}

func TestRefusesABombAndABadHost(t *testing.T) {
	s := newShop()
	s.files[base+"/produtos.xml.gz"] = gz(strings.Repeat(" ", maxFileBytes+1))
	s.status[base+"/blog.xml"] = 404
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err == nil {
		t.Error("read a file that unpacks to more than the limit")
	}
	if _, err := New(Config{Host: "../etc", Dir: t.TempDir()}); err == nil {
		t.Error("accepted a host that is a path")
	}
}

// Seen in a large store: one of 35 files has a byte that is not UTF-8.
func TestOneBrokenFileDoesNotLoseTheOthers(t *testing.T) {
	for name, blog := range map[string]string{
		"bad byte":  urlset(base+"/busca/caf\xe9", base+"/blog/outro"),
		"truncated": urlset(base + "/blog/outro")[:200],
		"not XML":   "\x00\x01",
		"not gzip":  "\x1f\x8b broken",
	} {
		s := newShop()
		s.files[base+"/blog.xml"] = blog
		st := open(t, s, t.TempDir())
		if err := st.Refresh(context.Background()); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, err := search(st, "exemplo viper m3"); err != nil || len(got) != 1 {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// In a title "p/" is short for "para" and marks an accessory. In an address it
// is only where the store keeps its products.
func TestWordsOfAnAddress(t *testing.T) {
	for raw, want := range map[string]string{
		base + "/p/12/mouse-viper-m3":  "12 mouse viper m3",
		base + "/mouse-viper-m3/p":     "mouse viper m3",
		base + "/cabo-p-mouse-viper/9": "cabo p mouse viper 9",
	} {
		if got := words(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

// What follows a bad byte in the same file is read too. Both were seen in
// large stores.
func TestBadByteLosesNothing(t *testing.T) {
	for _, bad := range []string{"\xe9", "\x1d"} {
		_, pages, err := parse([]byte(urlset(base+"/caf"+bad, base+"/p/1/mouse-viper-m3")))
		if err != nil || len(pages) != 2 || pages[1] != base+"/p/1/mouse-viper-m3" {
			t.Errorf("%q: %q, %v", bad, pages, err)
		}
	}
}

const viper = base + "/produto/1/mouse-gamer-exemplo-viper-m3-preto-ab01-04640100"

// A store may keep robots out of its blog, or fail to serve one file. The
// product pages are still offered.
func TestOneRefusedFileIsNotARefusal(t *testing.T) {
	for name, change := range map[string]func(*shop){
		"robots.txt": func(s *shop) {
			s.files[base+"/robots.txt"] = "User-agent: *\nDisallow: /blog\nSitemap: " + base + "/sitemap.xml\n"
		},
		"403": func(s *shop) { s.status[base+"/blog.xml"] = 403 },
		"500": func(s *shop) { s.status[base+"/blog.xml"] = 500 },
	} {
		s := newShop()
		change(s)
		st := open(t, s, t.TempDir())
		if err := st.Refresh(context.Background()); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, err := search(st, "exemplo viper m3"); err != nil || !slices.Equal(got, []string{viper}) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	// A list with a hole does not replace a whole one that is still good.
	s := newShop()
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.status[base+"/produtos.xml.gz"] = 500
	st.cfg.Now = func() time.Time { return clock.Add(refreshEvery + time.Hour) }
	if err := st.Refresh(context.Background()); !errors.Is(err, provider.ErrUnavailable) {
		t.Errorf("a failed file: %v", err)
	}
	if got, err := search(st, "exemplo viper m3"); err != nil || len(got) != 1 {
		t.Errorf("the good list was lost: %v, %v", got, err)
	}
}

func TestAddressesOnTheirOwnLinesAndRepeated(t *testing.T) {
	s := newShop()
	cheaper := base + "/produto/5/mouse-gamer-exemplo-viper-m3-preto-de-outro-vendedor-da-loja"
	s.files[cheaper] = productPage("Mouse Exemplo Viper M3", "300.00")
	bare := strings.Replace(viper, "https://www.", "http://", 1)
	s.files[base+"/produtos.xml.gz"] = gz(urlset("\n   "+viper+"\n  ", viper, viper, viper, bare, cheaper))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := search(st, "exemplo viper m3"); err != nil || !slices.Equal(got, []string{viper, cheaper}) {
		t.Errorf("%v, %v", got, err)
	}
}

// The full comparison is slow, and a list has up to millions of addresses.
func TestOnlyAddressesWithTheTermsAreCompared(t *testing.T) {
	st := open(t, newShop(), t.TempDir())
	compared, fits, asked := 0, st.cfg.Fits, 0
	st.cfg.Fits = func(q, title string) Fit { compared++; return fits(q, title) }
	st.cfg.Terms = func(string) []string { asked++; return []string{"m3", "viper"} }
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := search(st, "exemplo viper m3 até 4500 reais"); err != nil || len(got) != 1 {
		t.Errorf("%v, %v", got, err)
	}
	if compared == 0 || compared >= st.pages() || asked != 1 {
		t.Errorf("compared %d of %d, terms asked %d times", compared, st.pages(), asked)
	}
}

// One absurd address does not take the search of a whole store away.
func TestVeryLongAddressIsLeftOut(t *testing.T) {
	s := newShop()
	s.files[base+"/produtos.xml.gz"] = gz(urlset(base+"/produto/9/"+strings.Repeat("a", 1<<20+1), viper))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := search(st, "exemplo viper m3"); err != nil || !slices.Equal(got, []string{viper}) {
		t.Errorf("%v, %v", got, err)
	}
}

// A store that answers 403 to all of its list refuses, whatever its
// robots.txt says.
func TestAllFilesRefusedIsARefusal(t *testing.T) {
	for name, refuse := range map[string][]string{
		"the list":          {"/sitemap.xml"},
		"each of its files": {"/produtos.xml.gz", "/blog.xml"},
	} {
		s, dir := newShop(), t.TempDir()
		st := open(t, s, dir)
		if err := st.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		for i, f := range refuse {
			s.status[base+f] = 401 + 2*(i%2)
		}
		st.cfg.Now = func() time.Time { return clock.Add(refreshEvery + time.Hour) }
		err := st.Refresh(context.Background())
		if !errors.Is(err, jsonld.ErrDisallowed) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(st.index()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the list was kept: %v", name, err)
		}
		if d := st.pauseAfter(err); d != refreshEvery {
			t.Errorf("%s: asks again in %v", name, d)
		}
	}
	// So does one whose robots.txt lists many files and refuses them all.
	s := newShop()
	robots := "User-agent: *\nAllow: /\n"
	for i := range 2 * maxFailed {
		f := fmt.Sprintf("%s/lista-%d.xml", base, i)
		robots, s.status[f] = robots+"Sitemap: "+f+"\n", 403
	}
	s.files[base+"/robots.txt"] = robots
	if err := open(t, s, t.TempDir()).Refresh(context.Background()); !errors.Is(err, jsonld.ErrDisallowed) {
		t.Errorf("many files: %v", err)
	}
	if n := len(s.asked); n > maxFailed+2 {
		t.Errorf("asked %d times", n)
	}
	// One that opens the index and refuses its files is not asked every hour.
	s = newShop()
	s.status[base+"/produtos.xml.gz"], s.status[base+"/blog.xml"] = 403, 401
	st := open(t, s, t.TempDir())
	if d := st.pauseAfter(fmt.Errorf("%w: %w", errHole, errRefused)); d != refreshEvery {
		t.Errorf("asks again in %v", d)
	}
	// Whichever comes last, a store that is only broken is asked again soon.
	for _, codes := range [][2]int{{500, 403}, {403, 500}} {
		s = newShop()
		s.status[base+"/produtos.xml.gz"], s.status[base+"/blog.xml"] = codes[0], codes[1]
		st = open(t, s, t.TempDir())
		if d := st.pauseAfter(st.Refresh(context.Background())); d != retryAfter {
			t.Errorf("%v: asks again in %v", codes, d)
		}
	}
	// With another failure among them it is not known.
	s = newShop()
	s.status[base+"/produtos.xml.gz"], s.status[base+"/blog.xml"] = 500, 403
	if err := open(t, s, t.TempDir()).Refresh(context.Background()); err == nil || errors.Is(err, jsonld.ErrDisallowed) {
		t.Errorf("one refused, one broken: %v", err)
	}
}

// slow answers product pages only when the request ends.
type slow struct {
	*shop
	hang string
}

func (s slow) Get(ctx context.Context, raw string, c egress.RedirectCheck) (egress.Response, error) {
	if strings.Contains(raw, s.hang) {
		<-ctx.Done()
		return egress.Response{}, ctx.Err()
	}
	return s.shop.Get(ctx, raw, c)
}

// What was read before the time ran out, or before a page failed, is given,
// and it is said that something is missing.
func TestGivesWhatItHas(t *testing.T) {
	s := newShop()
	other := base + "/produto/5/mouse-gamer-exemplo-viper-m3-preto-de-outro-vendedor-da-loja"
	s.files[other] = productPage("Mouse Exemplo Viper M3", "300.00")
	s.files[base+"/produtos.xml.gz"] = gz(urlset(viper, other))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.status[other] = 503
	if got, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrPartial) || !slices.Equal(got, []string{viper}) {
		t.Errorf("a page failed: %v, %v", got, err)
	}
	delete(s.status, other)

	st = open(t, s, st.cfg.Dir)
	st.cfg.Pages = jsonld.New(slow{s, "/produto/5/"})
	st.room = 0 // the whole search has less than a page may take
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	offers, err := st.Search(ctx, provider.SearchQuery{Text: "exemplo viper m3"})
	if !errors.Is(err, provider.ErrPartial) || len(offers) != 1 || ctx.Err() != nil {
		t.Errorf("a page hung: %d offers, %v, over time: %v", len(offers), err, ctx.Err())
	}

	// Another search that waits for its turn says so in time, and does not
	// blame the store.
	st.turn <- struct{}{}
	ctx, cancel = context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := st.Search(ctx, provider.SearchQuery{Text: "exemplo viper m3", CEP: "13560000"}); !errors.Is(err, provider.ErrRateLimited) || ctx.Err() != nil {
		t.Errorf("no turn: %v", err)
	}
}

func TestStopsWhenTheStoreSaysSo(t *testing.T) {
	s := newShop()
	var urls []string
	for _, n := range []string{"a", "b", "c", "d"} {
		u := base + "/produto/" + n + "/exemplo-viper-m3-" + n
		urls, s.status[u] = append(urls, u), 429
	}
	s.files[base+"/produtos.xml.gz"] = gz(urlset(urls...))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrRateLimited) {
			t.Errorf("err = %v", err)
		}
	}
	asked := 0
	for _, u := range urls {
		asked += s.times(u)
	}
	if asked != 1 {
		t.Errorf("asked %d pages after a 429", asked)
	}
}

// The pause covers the whole store, not only the page that was refused.
func TestPausesTheWholeStore(t *testing.T) {
	s := newShop()
	s.status[viper] = 429
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	ask := func(cep commerce.CEP) error {
		_, err := st.Search(context.Background(), provider.SearchQuery{Text: "exemplo viper m3", CEP: cep})
		return err
	}
	for _, cep := range []commerce.CEP{"", "13560000"} {
		if err := ask(cep); !errors.Is(err, provider.ErrRateLimited) {
			t.Errorf("err = %v", err)
		}
	}
	if n := s.times(viper); n != 1 {
		t.Errorf("asked %d times during the pause", n)
	}
	delete(s.status, viper)
	st.cfg.Now = func() time.Time { return clock.Add(pauseTime) }
	if err := ask(""); err != nil {
		t.Errorf("after the pause: %v", err)
	}
}

// A measurement waits until the store may be asked again, and a replay, whose
// clock stands still, does not wait at all.
func TestPatientStoreWaitsForThePauseToEnd(t *testing.T) {
	s := newShop()
	s.status[viper] = 429
	st := open(t, s, t.TempDir())
	st.cfg.Patient = true
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := search(st, "exemplo viper m3"); !errors.Is(err, provider.ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
	delete(s.status, viper)
	if _, err := st.Search(context.Background(), provider.SearchQuery{Text: "exemplo viper m3", CEP: "13560000"}); err != nil {
		t.Errorf("a replay paused: %v", err)
	}
	until := time.Now().Add(150 * time.Millisecond)
	st.paused = until
	if _, err := st.Search(context.Background(), provider.SearchQuery{Text: "exemplo viper m3", CEP: "01001000"}); err != nil || time.Now().Before(until) {
		t.Errorf("asked during the pause, or not after it: %v", err)
	}
}

// A store that serves the index and refuses most files did not lose its
// products: the list of yesterday stays, and the store is left alone.
func TestManyRefusedFilesDoNotEmptyTheList(t *testing.T) {
	s := newShop()
	var files strings.Builder
	files.WriteString(`<sitemapindex>`)
	for i := range 40 {
		f := fmt.Sprintf("%s/produtos-%d.xml", base, i)
		files.WriteString(`<sitemap><loc>` + f + `</loc></sitemap>`)
		s.files[f] = urlset(fmt.Sprintf("%s/produto/%d/outro", base, 100+i))
	}
	s.files[base+"/sitemap.xml"] = files.String() + `</sitemapindex>`
	s.files[base+"/produtos-0.xml"] = urlset(viper)
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := range 39 {
		s.status[fmt.Sprintf("%s/produtos-%d.xml", base, i)] = 403
	}
	before := len(s.asked)
	st.cfg.Now = func() time.Time { return clock.Add(refreshEvery + time.Hour) }
	err := st.Refresh(context.Background())
	if err == nil {
		t.Error("a list with holes took the place of a whole one")
	}
	if n := len(s.asked) - before; n > maxFailed+3 {
		t.Errorf("asked %d times for files that are refused", n)
	}
	if got, err := search(st, "exemplo viper m3"); err != nil || len(got) != 1 {
		t.Errorf("%v, %v", got, err)
	}
	if d := st.pauseAfter(err); d != refreshEvery {
		t.Errorf("asks again in %v", d)
	}
}

// One small file that always fails does not freeze the list, nor makes the
// store serve all of it every hour.
func TestOneFileThatAlwaysFails(t *testing.T) {
	s := newShop()
	var urls []string
	for i := range 30 {
		urls = append(urls, fmt.Sprintf("%s/produto/%d/outro", base, 100+i))
	}
	s.files[base+"/produtos.xml.gz"] = gz(urlset(append(urls, viper)...))
	st := open(t, s, t.TempDir())
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.status[base+"/blog.xml"] = 500
	st.cfg.Now = func() time.Time { return clock.Add(refreshEvery + time.Hour) }
	err := st.Refresh(context.Background())
	if age, _ := st.age(); err != nil || age > time.Hour {
		t.Errorf("list is %v old, %v", age, err)
	}
	if d := st.pauseAfter(err); d < refreshEvery-time.Minute {
		t.Errorf("asks again in %v", d)
	}
}

// Searches wait for each other at a store, but only a few of them. One more
// gets its answer at once, without this store.
func TestFewSearchesWaitForAStore(t *testing.T) {
	st := open(t, newShop(), t.TempDir())
	if err := st.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	ask := func(i int) error {
		_, err := st.Search(t.Context(), provider.SearchQuery{Text: "exemplo viper m3", CEP: commerce.CEP(fmt.Sprintf("0100100%d", i))})
		return err
	}
	st.turn <- struct{}{} // the store is busy
	done := make(chan error)
	for i := range maxWaiting {
		go func() { done <- ask(i) }()
	}
	for len(st.waiting) < maxWaiting {
		time.Sleep(time.Millisecond)
	}
	if err := ask(9); !errors.Is(err, provider.ErrRateLimited) {
		t.Errorf("one more: %v", err)
	}
	<-st.turn
	for range maxWaiting {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if err := ask(9); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}
