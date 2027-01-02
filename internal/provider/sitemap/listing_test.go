package sitemap

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

const category = base + "/hardware/ssd"

// openShelf is a store with a category and n products that fit, of which the
// category shows some: with a price, when priced.
func openShelf(t *testing.T, n int, shelf string) (*shop, *Store) {
	t.Helper()
	s := newShop()
	urls := []string{base + "/hardware", category, base + "/hardware/mouse"}
	for i := range n {
		u := fmt.Sprintf("%s/produto/%02d/ssd-exemplo-1tb", base, i)
		urls = append(urls, u)
		s.files[u] = productPage(fmt.Sprintf("SSD Exemplo 1TB %02d", i), fmt.Sprintf("%d.00", 900-i))
	}
	s.files[category] = shelf
	s.files[base+"/produtos.xml.gz"] = gz(urlset(urls...))
	st := open(t, s, t.TempDir())
	st.cfg.Terms = nil
	st.cfg.Fits = func(_, title string) Fit {
		if strings.Contains(strings.ToLower(title), "ssd exemplo") {
			return Fits
		}
		return Other
	}
	st.cfg.Lists = func(_, path, _ string) int {
		if strings.HasSuffix(path, "hardware ssd") {
			return 2
		}
		return 0
	}
	if err := st.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, st
}

func shelfOf(price bool, ids ...int) string {
	var b strings.Builder
	b.WriteString(`<script type="application/ld+json">[`)
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		p := ""
		if price {
			p = fmt.Sprintf(`"price":%d,"priceCurrency":"BRL",`, 900-id)
		}
		fmt.Fprintf(&b, `{"@type":"Product","name":"SSD Exemplo 1TB","offers":{%s"url":"%s/produto/%02d/ssd-exemplo-1tb?from=shelf"}}`, p, base, id)
	}
	return b.String() + "]</script>"
}

func ids(urls []string) (out []string) {
	for _, u := range urls {
		out = append(out, filepath.Base(filepath.Dir(u)))
	}
	return out
}

// One page of the store says what many of its products cost: the cheapest of
// them are read, and their own pages say the price.
func TestReadsTheCheapestThatACategoryShows(t *testing.T) {
	s, st := openShelf(t, 30, shelfOf(true, 3, 21, 5, 29, 17, 8))
	got, err := search(st, "ssd exemplo 1tb")
	if !slices.Equal(ids(got), []string{"29", "21", "17", "08"}) {
		t.Errorf("read %v", ids(got))
	}
	if err != provider.Unread(26) { //nolint:errorlint // alone, and not wrapped
		t.Errorf("unread: %v", err)
	}
	for _, u := range got {
		if strings.Contains(u, "?") {
			t.Errorf("%s is not the address in the list of the store", u)
		}
	}
	if _, err := search(st, "ssd exemplo 1tb"); err != provider.Unread(26) || s.times(category) != 1 { //nolint:errorlint // as above
		t.Errorf("the category was read %d times, %v", s.times(category), err)
	}
}

// What is on the shelf without a price is still for sale. As nothing says
// which is cheap, more pages are read.
func TestReadsMoreWhenNothingSaysWhatIsCheap(t *testing.T) {
	_, st := openShelf(t, 30, shelfOf(false, 21, 3))
	got, err := search(st, "ssd exemplo 1tb")
	if len(got) != morePages || !slices.Equal(ids(got)[:3], []string{"21", "03", "00"}) {
		t.Errorf("read %v", ids(got))
	}
	if err != provider.Unread(30-morePages) { //nolint:errorlint // alone, and not wrapped
		t.Errorf("unread: %v", err)
	}
}

// A product that the store's list does not have yet is found too.
func TestFindsWhatOnlyTheCategoryHas(t *testing.T) {
	s, st := openShelf(t, 5, shelfOf(true, 77, 1))
	s.files[base+"/produto/77/ssd-exemplo-1tb?from=shelf"] = productPage("SSD Exemplo 1TB 77", "10.00")
	got, err := search(st, "ssd exemplo 1tb")
	if len(got) != 6 || got[0] != base+"/produto/77/ssd-exemplo-1tb?from=shelf" {
		t.Errorf("read %v", got)
	}
	if err != nil {
		t.Errorf("all that fit were read: %v", err)
	}
}

func TestCategoryIsReadOnlyWhenItHelps(t *testing.T) {
	s, st := openShelf(t, maxPages, shelfOf(true, 3))
	if got, err := search(st, "ssd exemplo 1tb"); err != nil || len(got) != maxPages || s.times(category) != 0 {
		t.Errorf("few products: %d offers, category read %d times, %v", len(got), s.times(category), err)
	}
	// With the part number in an address, there is nothing to look for.
	s, st = openShelf(t, 30, shelfOf(true, 3))
	if _, err := st.Search(context.Background(), provider.SearchQuery{Text: "ssd exemplo", MPN: "07ssd"}); err != nil {
		t.Error(err)
	}
	if n := s.times(category); n != 0 {
		t.Errorf("category read %d times though the part number is known", n)
	}
}

// One of many searches, as for a shopping list, leaves time for the others.
func TestBriefSearchReadsFewPages(t *testing.T) {
	_, st := openShelf(t, 30, shelfOf(false, 3))
	got, _ := st.Search(context.Background(), provider.SearchQuery{Text: "ssd exemplo 1tb", Brief: true})
	if len(got) != maxPages {
		t.Errorf("%d pages", len(got))
	}
}

// Of many that fit, the few that are read are those that serve best, with and
// without a category. None is left out for it.
func TestReadsWhatIsPreferredFirst(t *testing.T) {
	prefer := func(title string) int {
		if strings.Contains(title, " 2") { // "produto 20 ssd exemplo 1tb"
			return 1
		}
		return 0
	}
	for name, shelf := range map[string]string{"category": shelfOf(false, 3, 4, 5, 21), "no category": ""} {
		_, st := openShelf(t, 30, shelf)
		offers, err := st.Search(context.Background(), provider.SearchQuery{Text: "ssd exemplo 1tb", Brief: true, Prefer: prefer})
		if len(offers) != maxPages || !errors.Is(err, provider.Unread(30-maxPages)) {
			t.Errorf("%s: %d offers, %v", name, len(offers), err)
		}
		for _, o := range offers {
			if !strings.Contains(o.URL, "/produto/2") {
				t.Errorf("%s: read %s", name, o.URL)
			}
		}
	}
}

// A category that cannot be read costs the search nothing but the better order.
func TestSearchGoesOnWithoutTheCategory(t *testing.T) {
	s, st := openShelf(t, 30, "")
	s.status[category] = 503
	got, err := search(st, "ssd exemplo 1tb")
	if len(got) != morePages || err != provider.Unread(30-morePages) { //nolint:errorlint // alone, and not wrapped
		t.Errorf("%d offers, %v", len(got), err)
	}
	s, st = openShelf(t, 30, "")
	s.status[category] = 429
	if got, err := search(st, "ssd exemplo 1tb"); len(got) != 0 || !errors.Is(err, provider.ErrRateLimited) {
		t.Errorf("after a 429: %d offers, %v", len(got), err)
	}
	if n := s.times(base + "/produto/00/ssd-exemplo-1tb"); n != 0 {
		t.Error("went on after a 429")
	}
}

func TestKeepsThePaceOfTheStore(t *testing.T) {
	s := newShop()
	s.files[base+"/robots.txt"] = "User-agent: *\nCrawl-delay: 7\n"
	st := open(t, s, t.TempDir())
	u, _ := url.Parse(base + "/")
	if err := st.cfg.Pages.Allowed(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if g := st.gap(); g > 0 {
		t.Errorf("a store that is not real waits %v", g)
	}
	st.cfg.Gap = time.Second
	if g := st.gap(); g != 7*time.Second {
		t.Errorf("gap = %v", g)
	}
	st.cfg.Gap = 10 * time.Second
	if g := st.gap(); g != 10*time.Second {
		t.Errorf("gap = %v", g)
	}
}

// A check of a store reads a few products from all over its list.
func TestSampleIsSpreadOverTheList(t *testing.T) {
	s, st := openShelf(t, 30, "")
	s.status[base+"/produto/00/ssd-exemplo-1tb"] = 404
	got, read, err := st.Sample(context.Background(), 3, 10)
	if err != nil || len(got) != 3 || read != 4 {
		t.Fatalf("%d offers of %d pages, %v", len(got), read, err)
	}
	if got[0].URL == got[1].URL || !strings.HasSuffix(got[2].URL, "/produto/09/ssd-exemplo-1tb") {
		t.Errorf("%s, %s, %s", got[0].URL, got[1].URL, got[2].URL)
	}
	for _, u := range []string{category, base + "/hardware"} {
		if s.times(u) != 0 {
			t.Errorf("%s is no product", u)
		}
	}
	s.status[base+"/produto/03/ssd-exemplo-1tb"] = 403
	st = open(t, s, st.cfg.Dir)
	if got, read, err := st.Sample(context.Background(), 3, 10); !errors.Is(err, jsonld.ErrDisallowed) || read != 2 {
		t.Errorf("went on after a refusal: %d offers of %d pages, %v", len(got), read, err)
	}
}
