// Package sitemap finds products in stores that publish a sitemap, without a
// search API and without asking the store's own search. A sitemap is the list
// of pages a store offers to robots. The store's product addresses are kept on
// disk, a search picks the few whose words fit the query, and each of those
// pages is read by the same verifier as any other: the list says where a
// product may be, never its price or stock.
package sitemap

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Limits on what is asked of one store and kept from it.
const (
	refreshEvery = 24 * time.Hour
	retryAfter   = time.Hour
	// maxAge is how long a list that could not be refreshed is still used.
	maxAge       = 7 * 24 * time.Hour
	maxFiles     = 150
	maxURLs      = 2_000_000
	maxFileBytes = 64 << 20
	maxPages     = 4
	// pageTTL lets searches that follow each other share a page read.
	pageTTL    = 10 * time.Minute
	defaultGap = time.Second
)

// Fit is how well an address fits a query.
type Fit int

const (
	Other Fit = iota // another product
	Maybe            // it leaves out something the query asks for
	Fits
)

// Pages reads a store's rules and product pages. jsonld.Verifier does.
type Pages interface {
	provider.OfferLookup
	Allowed(ctx context.Context, u *url.URL) error
	Sitemaps(ctx context.Context, origin *url.URL) ([]string, error)
}

// Config describes one store.
type Config struct {
	Host  string // as in its addresses, "www.loja.com.br"
	Dir   string // where the lists are kept
	Pages Pages
	// Files fetches sitemaps, which are larger than pages.
	Files jsonld.Fetcher
	// Fits compares a query with the words of an address.
	Fits   func(query, title string) Fit
	Now    func() time.Time
	Gap    time.Duration // between two requests; 0 is one second
	Logger *slog.Logger
}

// Store is one store as a search provider.
type Store struct {
	cfg Config

	mu    sync.Mutex // one search or refresh at a time asks the store
	next  time.Time  // when the store may be asked again
	cache map[string]cached
}

type cached struct {
	offer commerce.Offer
	err   error
	until time.Time
}

var _ provider.Searcher = (*Store)(nil)

var hostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// New returns the store's provider and creates cfg.Dir.
func New(cfg Config) (*Store, error) {
	if !hostRe.MatchString(cfg.Host) {
		return nil, fmt.Errorf("sitemap: %q is not a host name", cfg.Host)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Gap == 0 {
		cfg.Gap = defaultGap
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	return &Store{cfg: cfg, cache: map[string]cached{}}, nil
}

// ProviderID is the provider ID of a store.
func ProviderID(host string) string {
	id := "store-" + strings.ReplaceAll(strings.TrimPrefix(host, "www."), ".", "-")
	return id[:min(len(id), 63)]
}

// Info describes the provider.
func (s *Store) Info() provider.Info {
	return provider.Info{
		ID: ProviderID(s.cfg.Host), Name: "Sitemap of " + s.cfg.Host, Kind: provider.KindExtraction,
		TermsURL: "https://" + s.cfg.Host + "/robots.txt",
	}
}

// wait keeps the gap between two requests to the store. s.mu is held.
func (s *Store) wait(ctx context.Context) error {
	if d := time.Until(s.next); s.cfg.Gap > 0 && d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	s.next = time.Now().Add(s.cfg.Gap)
	return ctx.Err()
}

// --- the list ---

func indexName(host string) string { return host + ".urls" }

func (s *Store) index() string { return filepath.Join(s.cfg.Dir, indexName(s.cfg.Host)) }

// age is how old the list is.
func (s *Store) age() (time.Duration, error) {
	i, err := os.Stat(s.index())
	if err != nil {
		return 0, err
	}
	return s.cfg.Now().Sub(i.ModTime()), nil
}

// Run keeps the list fresh until ctx ends.
func (s *Store) Run(ctx context.Context) {
	for {
		pause := retryAfter
		err := s.Refresh(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.cfg.Logger.WarnContext(ctx, "store list not refreshed", "store", s.cfg.Host, "error", err)
		} else if age, err := s.age(); err == nil {
			pause = max(refreshEvery-age, time.Minute)
		}
		t := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Refresh reads the store's sitemaps when the list is a day old. The old list
// stays in use if that fails, unless the store no longer allows robots.
func (s *Store) Refresh(ctx context.Context) error {
	if age, err := s.age(); err == nil && age < refreshEvery {
		return nil
	}
	start := time.Now()
	tmp, err := os.CreateTemp(s.cfg.Dir, ".list-*") // mode 0600
	if err != nil {
		return fmt.Errorf("sitemap: %w", err)
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	w := bufio.NewWriter(tmp)
	files, urls, err := s.crawl(ctx, w)
	if errors.Is(err, jsonld.ErrDisallowed) {
		if rerr := os.Remove(s.index()); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
	}
	if err != nil {
		return err
	}
	if err := errors.Join(w.Flush(), tmp.Close()); err != nil {
		return fmt.Errorf("sitemap: %w", err)
	}
	now := s.cfg.Now()
	if err := errors.Join(os.Chtimes(tmp.Name(), now, now), os.Rename(tmp.Name(), s.index())); err != nil {
		return fmt.Errorf("sitemap: %w", err)
	}
	s.cfg.Logger.InfoContext(ctx, "store list refreshed", "store", s.cfg.Host, "files", files, "pages", urls, "took", time.Since(start).Round(time.Second))
	return nil
}

// crawl writes the store's page addresses, one a line.
func (s *Store) crawl(ctx context.Context, w io.Writer) (files, urls int, err error) {
	origin := &url.URL{Scheme: "https", Host: s.cfg.Host, Path: "/"}
	if err := s.cfg.Pages.Allowed(ctx, origin); err != nil {
		return 0, 0, err
	}
	queue, err := s.cfg.Pages.Sitemaps(ctx, origin)
	if err != nil {
		return 0, 0, err
	}
	if len(queue) == 0 {
		queue = []string{origin.String() + "sitemap.xml"}
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		if files == maxFiles || urls >= maxURLs {
			s.cfg.Logger.WarnContext(ctx, "store has more pages than are read", "store", s.cfg.Host, "files_left", len(queue))
			break
		}
		next, ok := s.own(queue[0])
		queue = queue[1:]
		if !ok || seen[next] {
			continue
		}
		seen[next] = true
		body, err := s.file(ctx, next)
		if errors.Is(err, provider.ErrNotFound) {
			continue // an index may list files that are gone
		}
		if err != nil {
			return files, urls, err
		}
		files++
		more, pages, err := parse(body)
		if err != nil {
			// What came before the error counts: one broken file of many is
			// common, and the pages themselves are read later anyway.
			s.cfg.Logger.WarnContext(ctx, "store file is broken", "store", s.cfg.Host, "file", next, "error", err)
		}
		// Product files first, in case there are more than are read.
		slices.SortStableFunc(more, func(a, b string) int { return cmp.Compare(productFile(a), productFile(b)) })
		queue = append(more, queue...)
		for _, p := range pages {
			if p, ok := s.own(p); ok && urls < maxURLs {
				if _, err := io.WriteString(w, p+"\n"); err != nil {
					return files, urls, fmt.Errorf("sitemap: %w", err)
				}
				urls++
			}
		}
	}
	if urls == 0 {
		return files, 0, fmt.Errorf("%w: no pages in the sitemap of %s", provider.ErrUnavailable, s.cfg.Host)
	}
	return files, urls, nil
}

func productFile(u string) int {
	if strings.Contains(strings.ToLower(u), "prod") {
		return 0
	}
	return 1
}

// own returns the https address of a page of this store.
func (s *Store) own(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Scheme != "https" && u.Scheme != "http" || strings.ContainsAny(raw, "\r\n") {
		return "", false
	}
	bare := func(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }
	if bare(u.Host) != bare(s.cfg.Host) {
		return "", false
	}
	u.Scheme, u.Fragment = "https", ""
	return u.String(), true
}

func (s *Store) file(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	if err := s.cfg.Pages.Allowed(ctx, u); err != nil {
		return nil, err
	}
	s.mu.Lock()
	err = s.wait(ctx)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	resp, err := s.cfg.Files.Get(ctx, raw, s.cfg.Pages.Allowed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return nil, provider.ErrNotFound
	case http.StatusTooManyRequests:
		return nil, provider.ErrRateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, jsonld.ErrDisallowed
	default:
		return nil, fmt.Errorf("%w: HTTP %d", provider.ErrUnavailable, resp.StatusCode)
	}
	if !bytes.HasPrefix(resp.Body, []byte{0x1f, 0x8b}) {
		return resp.Body, nil
	}
	z, err := gzip.NewReader(bytes.NewReader(resp.Body))
	if err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(z, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	if len(body) > maxFileBytes {
		return nil, fmt.Errorf("sitemap: a file unpacks to more than %d bytes", maxFileBytes)
	}
	return body, nil
}

// parse returns the files an index lists and the pages a sitemap lists. The
// addresses of images and videos have the same element name in another parent.
// With an error it also returns what it read before it.
func parse(body []byte) (files, pages []string, err error) {
	body = bytes.Map(func(r rune) rune {
		if r == utf8.RuneError || r < ' ' && r != '\t' && r != '\n' && r != '\r' {
			return '?' // one bad character must not lose the rest of the file
		}
		return r
	}, body)
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // addresses are ASCII
	var path []string
	var text strings.Builder
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return files, pages, nil
		}
		if err != nil {
			return files, pages, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			path = append(path, t.Name.Local)
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if n := len(path); n >= 2 && path[n-1] == "loc" {
				switch path[n-2] {
				case "sitemap":
					files = append(files, text.String())
				case "url":
					pages = append(pages, text.String())
				}
			}
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
		}
	}
}

// --- search ---

type candidate struct {
	url    string
	number bool // it has the part number asked for
	fit    Fit
}

// Search reads the pages whose addresses fit q best. A page that fails is left
// out, and it is an error only when no page could be read.
func (s *Store) Search(ctx context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	age, err := s.age()
	if err != nil || age > maxAge {
		return nil, fmt.Errorf("%w: the list of %s is not ready", provider.ErrUnavailable, s.cfg.Host)
	}
	found, err := s.candidates(ctx, q)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []commerce.Offer
	var failed error
	for _, c := range found {
		o, err := s.page(ctx, c.url, q.CEP)
		switch {
		case err == nil:
			out = append(out, o)
		case ctx.Err() != nil:
			return out, ctxErr(out, ctx)
		case errors.Is(err, provider.ErrNotFound):
		default:
			s.cfg.Logger.WarnContext(ctx, "store page not read", "store", s.cfg.Host, "error", err)
			failed = err
		}
	}
	if len(out) == 0 && failed != nil {
		return nil, failed
	}
	return out, nil
}

// ctxErr reports the end of ctx only when there is nothing to show for it.
func ctxErr(out []commerce.Offer, ctx context.Context) error {
	if len(out) > 0 {
		return nil
	}
	return ctx.Err()
}

// page reads one page, or repeats what it said a moment ago. s.mu is held.
func (s *Store) page(ctx context.Context, raw string, cep commerce.CEP) (commerce.Offer, error) {
	now, key := s.cfg.Now(), raw+" "+string(cep)
	if c, ok := s.cache[key]; ok && now.Before(c.until) {
		return c.offer, c.err
	}
	for k, c := range s.cache {
		if !now.Before(c.until) {
			delete(s.cache, k)
		}
	}
	if err := s.wait(ctx); err != nil {
		return commerce.Offer{}, err
	}
	o, err := s.cfg.Pages.LookupOffer(ctx, provider.OfferRef{URL: raw, CEP: cep})
	if ctx.Err() == nil {
		s.cache[key] = cached{o, err, now.Add(pageTTL)}
	}
	return o, err
}

// candidates scans the list for the addresses that fit q best.
func (s *Store) candidates(ctx context.Context, q provider.SearchQuery) ([]candidate, error) {
	f, err := os.Open(s.index())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	defer func() { _ = f.Close() }()
	must := keywords(q.Text)
	var best []candidate
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for n := 0; lines.Scan(); n++ {
		if n%10_000 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		line := lines.Text()
		if !hasAll(line, must) {
			continue
		}
		title := words(line)
		c := candidate{url: line, number: q.MPN != "" && resolve.StatesPartNumber(title, q.MPN), fit: s.cfg.Fits(q.Text, title)}
		if c.fit != Other {
			best = append(best, c)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	slices.SortStableFunc(best, func(a, b candidate) int {
		if a.number != b.number {
			if a.number {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.fit, a.fit), cmp.Compare(len(a.url), len(b.url)), strings.Compare(a.url, b.url))
	})
	return best[:min(len(best), maxPages)], nil
}

// keywords are the longest words of the query, a cheap filter before the full
// comparison: a list has up to millions of addresses.
func keywords(q string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r < 0x80 }) {
		ascii := !strings.ContainsFunc(w, func(r rune) bool { return r >= 0x80 })
		if len(w) >= 4 && ascii && !optional[w] {
			out = append(out, strings.TrimSuffix(w, "s"))
		}
	}
	return out
}

// optional words may be missing from an address that fits, or be spelled in
// another way there.
var optional = map[string]bool{
	"wired": true, "wireless": true, "cabeado": true, "cabeada": true, "capinha": true, "case": true, "cases": true,
	"polegadas": true, "polegada": true, "litros": true, "litro": true, "metros": true, "metro": true, "plus": true,
	"quero": true, "queria": true, "preciso": true, "procuro": true, "comprar": true, "abaixo": true, "menos": true,
	"acima": true, "entre": true, "novo": true, "nova": true, "melhor": true, "melhores": true, "barato": true,
	"barata": true, "baratos": true, "baratas": true, "oferta": true, "best": true, "cheap": true, "price": true,
	"with": true, "para": true, "reais": true, "pads": true, "tape": true, "tapes": true,
}

func hasAll(line string, must []string) bool {
	line = strings.ToLower(line)
	joined := ""
	for _, w := range must {
		if strings.Contains(line, w) {
			continue
		}
		if joined == "" { // "death-adder" has "deathadder"
			joined = strings.ReplaceAll(line, "-", "")
		}
		if !strings.Contains(joined, w) {
			return false
		}
	}
	return true
}

// words turns the path of an address into text: "/p/12/mouse-m3" into
// "12 mouse m3". A part of one letter names a kind of page, not the product.
func words(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	var out []string
	for part := range strings.SplitSeq(u.Path, "/") {
		if len(part) > 1 || part != "" && part[0] >= '0' && part[0] <= '9' {
			out = append(out, strings.FieldsFunc(part, func(r rune) bool { return strings.ContainsRune("-_+.", r) })...)
		}
	}
	return strings.Join(out, " ")
}
