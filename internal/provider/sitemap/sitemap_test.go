package sitemap

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
		Now: func() time.Time { return clock }, Gap: -1,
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

func TestBoundsPagesPerSearch(t *testing.T) {
	s := newShop()
	var urls []string
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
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
	if err != nil || len(offers) != maxPages {
		t.Fatalf("%d offers, %v", len(offers), err)
	}
	if offers[0].URL != numbered {
		t.Errorf("the page with the part number comes first, got %s", offers[0].URL)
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
