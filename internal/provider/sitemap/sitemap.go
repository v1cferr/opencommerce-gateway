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
	// A search reads pages until maxPages of them have an offer, and no more
	// than maxTries: lists keep products that the store no longer sells.
	maxPages = 4
	maxTries = 10
	// When more fit, nothing says which are cheap, and the search is not one
	// of many, it reads morePages.
	morePages = 8
	moreTries = 14
	// maxWaiting searches may want a page of the store at the same time.
	maxWaiting = 4
	// pageTTL lets searches that follow each other share a page read.
	pageTTL = 10 * time.Minute
	// shelfTTL is longer, as a category only says which pages to read first.
	shelfTTL = time.Hour
	// timeToRead is what a page may take. With less than that left it is not
	// asked for: it would be a request for nothing, and look like a slow store.
	timeToRead = 3 * time.Second
	defaultGap = time.Second
	// pauseTime follows an answer 429.
	pauseTime = 10 * time.Minute
	// maxAddress is the longest address that is kept, in bytes.
	maxAddress = 2 << 10
	// maxFailed files that the store fails to serve end a refresh.
	maxFailed = 5
)

// searchPage is the address of a store's own search, which some stores list.
var searchPage = regexp.MustCompile(`(?i)^https?://[^/]+/(?:[^?#]*/)?(?:buscas?|buscar|search|search-results?|pesquisa|resultados?-(?:de-)?busca|catalogsearch)(?:[/?#]|$)`)

// saysProduct is an address that says so, whatever the words before it are.
var saysProduct = regexp.MustCompile(`(?i)^https?://[^/]+/(?:[^?#]*/)?(?:p|dp|produtos?|products?)(?:[/?#]|$)`)

func isSearch(address string) bool {
	return searchPage.MatchString(address) && !saysProduct.MatchString(address)
}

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
	// Listing reads a page of many products, such as a category.
	Listing(ctx context.Context, u *url.URL) ([]jsonld.Listed, error)
	// Pace is the time between two requests that the store asks for, or 0.
	Pace(u *url.URL) time.Duration
}

// Config describes one store.
type Config struct {
	Host  string // as in its addresses, "www.loja.com.br"
	Dir   string // where the lists are kept
	Pages Pages
	// Files fetches sitemaps, which are larger than pages.
	Files jsonld.Fetcher
	// Fits compares a query with the words of an address.
	Fits func(query, title string) Fit
	// Terms are words, in lower case and without accents, that an address
	// has when Fits accepts it, if only with other characters between their
	// letters. They spare the comparison of all the other addresses.
	Terms func(query string) []string
	// Lists says how well an address fits as the category of what is asked
	// for, from the words of its path and those of its last part. 0 is not at
	// all. Without it no category is read.
	Lists func(query, path, last string) int
	// SearchPage is the address of the store's own search, with {words} where
	// they go. It is asked when the list has little: lists leave things out.
	SearchPage string
	// ForSaleOnly says that the store lists nothing that is sold out.
	ForSaleOnly bool
	Now         func() time.Time
	Gap         time.Duration // between two requests; 0 is one second
	// Patient searches wait for the end of a pause that the store asked for.
	Patient bool
	Logger  *slog.Logger
}

// Store is one store as a search provider.
type Store struct {
	cfg Config

	room    time.Duration // see timeToRead
	turn    chan struct{} // held by who asks the store for a page
	waiting chan struct{} // held by who asks, and by who waits for the turn

	mu     sync.Mutex
	next   time.Time // when the store may be asked again
	paused time.Time // the store said it is asked too much
	cache  map[string]cached
	gone   map[uint64]time.Time // past pages that are not there, and until when to believe it
	// counted is how long the lists of that time are.
	counted struct {
		at           time.Time
		listed, past int
	}
}

type cached struct {
	offer commerce.Offer
	shelf []jsonld.Listed
	err   error
	until time.Time
}

var (
	_ provider.Searcher = (*Store)(nil)
	_ provider.Coverer  = (*Store)(nil)
)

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
	return &Store{cfg: cfg, room: timeToRead, turn: make(chan struct{}, 1), waiting: make(chan struct{}, maxWaiting), cache: map[string]cached{}, gone: map[uint64]time.Time{}}, nil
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

// gap is the time between two requests: ours, or that of the store's
// robots.txt when it is longer.
func (s *Store) gap() time.Duration {
	if s.cfg.Gap <= 0 {
		return s.cfg.Gap
	}
	return max(s.cfg.Gap, s.cfg.Pages.Pace(s.origin()))
}

func (s *Store) origin() *url.URL { return &url.URL{Scheme: "https", Host: s.cfg.Host, Path: "/"} }

// wait keeps the gap between two requests to the store. Running out of time
// here is this gateway's doing, not the store's.
func (s *Store) wait(ctx context.Context) error {
	gap := s.gap()
	s.mu.Lock()
	if !s.cfg.Patient && s.cfg.Now().Before(s.paused) {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s asked for a pause", provider.ErrRateLimited, s.cfg.Host)
	}
	start := time.Now()
	if gap > 0 && s.next.After(start) {
		start = s.next
	}
	if s.cfg.Patient && s.paused.After(start) {
		start = s.paused // long ago in a replay, which so does not wait
	}
	if d, ok := ctx.Deadline(); ok && start.Add(s.room).After(d) {
		s.mu.Unlock()
		return fmt.Errorf("%w at %s", errNoTime, s.cfg.Host)
	}
	s.next = start.Add(gap)
	s.mu.Unlock()
	t := time.NewTimer(time.Until(start))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return ctx.Err()
	}
}

// pause stops asking the store for a while when it refuses the pace.
func (s *Store) pause(err error) {
	if errors.Is(err, provider.ErrRateLimited) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if now := s.cfg.Now(); !now.Before(s.paused) {
			s.paused = now.Add(pauseTime)
		}
	}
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
		err := s.Refresh(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.cfg.Logger.WarnContext(ctx, "store list not refreshed", "store", s.cfg.Host, "error", err)
		}
		t := time.NewTimer(s.pauseAfter(err))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// pauseAfter is how long to leave the store alone after a refresh. When it
// failed to serve some of its files, asking for all of them every hour would
// be a burden for the store, and there is a list in use.
func (s *Store) pauseAfter(err error) time.Duration {
	age, ageErr := s.age()
	switch {
	case errors.Is(err, jsonld.ErrDisallowed), errors.Is(err, errRefused), errors.Is(err, errHole) && ageErr == nil && age < maxAge:
		return refreshEvery
	case err != nil || ageErr != nil:
		return retryAfter
	}
	return max(refreshEvery-age, time.Minute)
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
	files, urls, missing, err := s.crawl(ctx, w)
	if errors.Is(err, jsonld.ErrDisallowed) {
		err = errors.Join(err, s.forget())
	}
	if err != nil {
		return err
	}
	// A whole list from yesterday is better than a new one with a big hole.
	if missing != nil && urls < s.pages()*9/10 {
		if age, err := s.age(); err == nil && age < maxAge {
			return fmt.Errorf("%w: %w", errHole, missing)
		}
	}
	if err := errors.Join(w.Flush(), tmp.Close()); err != nil {
		return fmt.Errorf("sitemap: %w", err)
	}
	// Without the past listings a search still works.
	if err := s.keep(tmp.Name()); err != nil {
		s.cfg.Logger.WarnContext(ctx, "past listings not kept", "store", s.cfg.Host, "error", err)
	}
	now := s.cfg.Now()
	if err := errors.Join(os.Chtimes(tmp.Name(), now, now), os.Rename(tmp.Name(), s.index())); err != nil {
		return fmt.Errorf("sitemap: %w", err)
	}
	s.cfg.Logger.InfoContext(ctx, "store list refreshed", "store", s.cfg.Host, "files", files, "pages", urls, "took", time.Since(start).Round(time.Second))
	return nil
}

// errHole says that the store did not serve some of its files.
var errHole = errors.New("sitemap: files are missing")

// errNoTime is this gateway's doing: others wait for the store too.
var errNoTime = fmt.Errorf("%w: no turn in time", provider.ErrRateLimited)

// errRefused is a file that the store refuses though its robots.txt allows it.
var errRefused = fmt.Errorf("%w: refused", provider.ErrUnavailable)

// pages counts the pages in the list in use.
func (s *Store) pages() int {
	b, err := os.ReadFile(s.index())
	if err != nil {
		return 0
	}
	return bytes.Count(b, []byte("\n"))
}

// crawl writes the store's page addresses, one a line. It ends with
// ErrDisallowed only when the store refuses robots, not when it keeps them out
// of some files: by its robots.txt, or by answering 401 or 403 to all of its
// list. missing is the last failure to serve a file.
func (s *Store) crawl(ctx context.Context, w io.Writer) (files, urls int, missing, err error) {
	origin := s.origin()
	if err := s.cfg.Pages.Allowed(ctx, origin); err != nil {
		return 0, 0, nil, err
	}
	queue, err := s.cfg.Pages.Sitemaps(ctx, origin)
	if err != nil {
		return 0, 0, nil, err
	}
	if len(queue) == 0 {
		queue = []string{origin.String() + "sitemap.xml"}
	}
	seen, refused, failed, read, broken := map[string]bool{}, false, 0, false, false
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
		files++
		body, err := s.file(ctx, next)
		switch {
		case err == nil:
			read = true
		case ctx.Err() != nil, errors.Is(err, provider.ErrRateLimited):
			return files, urls, nil, err
		case errors.Is(err, provider.ErrNotFound):
			continue // an index may list files that are gone
		default:
			s.cfg.Logger.WarnContext(ctx, "store file not read", "store", s.cfg.Host, "file", next, "error", err)
			if errors.Is(err, jsonld.ErrDisallowed) {
				refused = true // by robots.txt, which is no failure
			} else if errors.Is(err, provider.ErrUnavailable) {
				if refusal := errors.Is(err, errRefused); !refusal || !broken {
					missing, broken = err, !refusal // what is broken counts more
				}
				if failed++; failed == maxFailed && !read && !broken {
					return files, 0, nil, fmt.Errorf("%w: %w", jsonld.ErrDisallowed, err)
				} else if failed == maxFailed {
					return files, urls, nil, fmt.Errorf("%w: %w", errHole, err)
				}
			}
			continue
		}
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
					return files, urls, nil, fmt.Errorf("sitemap: %w", err)
				}
				urls++
			}
		}
	}
	switch {
	case urls > 0:
		return files, urls, missing, nil
	case missing != nil && !broken:
		return files, 0, nil, fmt.Errorf("%w: %w", jsonld.ErrDisallowed, missing)
	case missing != nil:
		return files, 0, nil, missing
	case refused:
		return files, 0, nil, jsonld.ErrDisallowed
	}
	return files, 0, nil, fmt.Errorf("%w: no pages in the sitemap of %s", provider.ErrUnavailable, s.cfg.Host)
}

func productFile(u string) int {
	if strings.Contains(strings.ToLower(u), "prod") {
		return 0
	}
	return 1
}

// own returns the https address of a page of this store.
func (s *Store) own(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw)) // refuses line breaks inside
	if err != nil || len(raw) > maxAddress || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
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
	if err := s.wait(ctx); err != nil {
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
		s.pause(provider.ErrRateLimited)
		return nil, provider.ErrRateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("%w: HTTP %d", errRefused, resp.StatusCode)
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
	counts bool // it fits everything that addresses can tell
	shelf  int  // its place in the category that was read, from 1; 0 is none
	price  int64
	serves int // see provider.SearchQuery.Prefer
	past   int // how it is known, when it is not on the list of the store
}

// Search reads the pages whose addresses fit q best. When some of them could
// not be read, the others come with ErrPartial. Unread says how many more fit.
func (s *Store) Search(parent context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	age, err := s.age()
	if err != nil || age > maxAge {
		return nil, fmt.Errorf("%w: the list of %s is not ready", provider.ErrUnavailable, s.cfg.Host)
	}
	// Nobody listens after the deadline: answer with what there is before it.
	ctx := parent
	if d, ok := parent.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(parent, d.Add(-time.Until(d)/10))
		defer cancel()
	}
	found, category, err := s.candidates(ctx, q)
	if err != nil {
		return nil, err
	}
	pages, tries := maxPages, maxTries
	if n := countFits(found); n < maxPages && s.cfg.SearchPage != "" && !q.Brief {
		page := strings.ReplaceAll(s.cfg.SearchPage, "{words}", url.PathEscape(strings.ToLower(q.Text)))
		if found, err = s.fromShelf(ctx, q, page, found); err != nil {
			return nil, err
		}
	} else if n > maxPages {
		if found, err = s.fromShelf(ctx, q, category, found); err != nil {
			return nil, err
		}
		if !q.Brief && !pricesKnown(found) {
			pages, tries = morePages, moreTries
		}
	}
	fit := countFits(found)
	var out []commerce.Offer
	var failed error
	failures, past := 0, 0
	for _, c := range found {
		if len(out) == pages || failures == maxPages || tries == 0 && c.past == onList {
			break
		}
		if c.past != onList {
			if past == maxTriesPast {
				fit++ // there is room for it, and no time
				continue
			}
			past++
		} else {
			tries--
		}
		o, err := s.page(ctx, c.url, q.CEP)
		if c.past != onList && (errors.Is(err, provider.ErrNotFound) || errors.Is(err, jsonld.ErrRedirectedAway)) {
			s.bury(c.url)
			continue
		}
		if c.counts && (err == nil || errors.Is(err, provider.ErrNotFound)) {
			fit--
		}
		if err == nil {
			out = append(out, o)
			continue
		}
		if errors.Is(err, provider.ErrNotFound) {
			continue
		}
		if len(out) >= maxPages && errors.Is(err, errNoTime) {
			break // what is beyond the usual is read if there is time
		}
		s.cfg.Logger.WarnContext(ctx, "store page not read", "store", s.cfg.Host, "error", err)
		failed = err
		failures++
		if ctx.Err() != nil || errors.Is(err, provider.ErrRateLimited) {
			break
		}
	}
	switch {
	case parent.Err() != nil:
		return nil, parent.Err()
	case failed != nil && len(out) > 0:
		return out, fmt.Errorf("%w: %w: %w", provider.ErrPartial, failed, provider.Unread(fit))
	case failed == nil && fit > 0:
		return out, provider.Unread(fit)
	}
	return out, failed
}

func (s *Store) cached(key string) (cached, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Now()
	for k, c := range s.cache {
		if !now.Before(c.until) {
			delete(s.cache, k)
		}
	}
	c, ok := s.cache[key]
	return c, ok
}

// queue refuses a search when several wait already, so that one does not take
// long because of the others. A measurement waits for its place.
func (s *Store) queue(ctx context.Context) error {
	select {
	case s.waiting <- struct{}{}:
		return nil
	default:
	}
	if s.cfg.Patient {
		select {
		case s.waiting <- struct{}{}:
			return nil
		case <-ctx.Done():
		}
	}
	return fmt.Errorf("%w: other searches wait for %s", provider.ErrRateLimited, s.cfg.Host)
}

// page reads one page, or repeats what it said a moment ago.
func (s *Store) page(ctx context.Context, raw string, cep commerce.CEP) (commerce.Offer, error) {
	c := s.ask(ctx, raw+" "+string(cep), pageTTL, func() (c cached) {
		c.offer, c.err = s.cfg.Pages.LookupOffer(ctx, provider.OfferRef{URL: raw, CEP: cep})
		return c
	})
	return c.offer, c.err
}

// ask gets what read gives, or gave a moment ago. The store gets one request
// for a page at a time.
func (s *Store) ask(ctx context.Context, key string, ttl time.Duration, read func() cached) cached {
	if c, ok := s.cached(key); ok {
		return c
	}
	if err := s.queue(ctx); err != nil {
		return cached{err: err}
	}
	defer func() { <-s.waiting }()
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return cached{err: fmt.Errorf("%w at %s", errNoTime, s.cfg.Host)}
	}
	if c, ok := s.cached(key); ok { // read while this one waited
		return c
	}
	if err := s.wait(ctx); err != nil {
		return cached{err: err}
	}
	c := read()
	if ctx.Err() != nil && c.err != nil {
		return cached{err: ctx.Err()}
	}
	s.pause(c.err)
	s.mu.Lock()
	defer s.mu.Unlock()
	c.until = s.cfg.Now().Add(ttl)
	s.cache[key] = c
	return c
}

// fromShelf reads the store's category, which says what is for sale now and
// often what it costs, and puts first the products that fit and seem cheapest.
// Their own pages still decide. Without the category the order stays.
func (s *Store) fromShelf(ctx context.Context, q provider.SearchQuery, category string, found []candidate) ([]candidate, error) {
	u, err := url.Parse(category)
	if category == "" || err != nil {
		return found, nil
	}
	c := s.ask(ctx, "shelf "+category, shelfTTL, func() (c cached) {
		c.shelf, c.err = s.cfg.Pages.Listing(ctx, u)
		return c
	})
	if c.err != nil {
		if errors.Is(c.err, provider.ErrRateLimited) || ctx.Err() != nil {
			return nil, c.err
		}
		if !errors.Is(c.err, provider.ErrNotFound) {
			s.cfg.Logger.WarnContext(ctx, "store category not read", "store", s.cfg.Host, "error", c.err)
		}
		return found, nil
	}
	at := map[string]int{}
	for i, f := range found {
		at[samePage(f.url)] = i
	}
	for i, p := range c.shelf {
		name := p.Name
		if name == "" {
			name = words(p.URL)
		}
		fit := s.cfg.Fits(q.Text, name)
		if fit == Other {
			continue
		}
		j, known := at[samePage(p.URL)]
		if !known {
			j = len(found)
			at[samePage(p.URL)] = j
			found = append(found, candidate{url: p.URL, serves: serves(q, name)})
		}
		f := &found[j]
		f.number = f.number || q.MPN != "" && resolve.StatesPartNumber(name, q.MPN)
		f.fit, f.shelf = max(f.fit, fit), i+1
		f.counts, f.past = f.fit == Fits, onList
		if p.Price != nil {
			f.price = p.Price.AmountMinor
		}
	}
	rank := func(c candidate) int {
		switch {
		case c.price > 0:
			return 0
		case c.shelf > 0:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(found, func(a, b candidate) int {
		return cmp.Or(numberFirst(a, b), cmp.Compare(b.fit, a.fit), cmp.Compare(a.past, b.past), cmp.Compare(b.serves, a.serves), cmp.Compare(rank(a), rank(b)), cmp.Compare(a.price, b.price), cmp.Compare(a.shelf, b.shelf))
	})
	return found, nil
}

// samePage is an address without what does not change the page in any store
// seen so far.
func samePage(raw string) string {
	raw, _, _ = strings.Cut(raw, "?")
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "www."), "/")
}

// serves is how well a title serves beyond the words that were asked for.
func serves(q provider.SearchQuery, title string) int {
	if q.Prefer == nil {
		return 0
	}
	return q.Prefer(title)
}

func numberFirst(a, b candidate) int {
	switch {
	case a.number == b.number:
		return 0
	case a.number:
		return -1
	}
	return 1
}

func countFits(cs []candidate) (n int) {
	for _, c := range cs {
		if c.counts {
			n++
		}
	}
	return n
}

// pricesKnown reports whether the first that are read are known to be cheap.
func pricesKnown(cs []candidate) bool {
	for _, c := range cs[:min(len(cs), maxPages)] {
		if c.price == 0 {
			return false
		}
	}
	return true
}

// checkEvery is after how many addresses a scan asks if there is time left.
const checkEvery = 1_000

// candidates scans the list for the addresses that fit q, the best first, and
// for the category that fits it best. Those with the part number are all that
// counts, when any address has it, and then no category is given.
func (s *Store) candidates(ctx context.Context, q provider.SearchQuery) (best []candidate, category string, err error) {
	f, err := os.Open(s.index())
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	defer func() { _ = f.Close() }()
	var must []string
	if s.cfg.Terms != nil {
		must = s.cfg.Terms(q.Text)
	}
	judge := func(address, title string) (candidate, bool) {
		c := candidate{url: address, number: q.MPN != "" && resolve.StatesPartNumber(title, q.MPN), fit: s.cfg.Fits(q.Text, title)}
		if c.fit != Other {
			c.serves = serves(q, title)
		}
		return c, c.fit != Other
	}
	most := 0
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for n := 0; lines.Scan(); n++ {
		if n%checkEvery == 0 && ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		line := lines.Text()
		if n := s.lists(q.Text, line); n > most || n == most && n > 0 && len(line) < len(category) {
			category, most = line, n
		}
		if !hasAll(line, must) || isSearch(line) {
			continue
		}
		if c, ok := judge(line, words(line)); ok {
			best = append(best, c)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, "", fmt.Errorf("sitemap: %w", err)
	}
	// When no address has the part number, it may be in any page that fits.
	known := slices.ContainsFunc(best, func(c candidate) bool { return c.number })
	if !q.Brief { // nothing sold out fills a list to buy
		earlier, err := s.earlier(ctx, q, must, judge)
		if err != nil {
			return nil, "", err
		}
		at := map[string]int{}
		for i, c := range best {
			at[samePage(c.url)] = i
		}
		for _, c := range earlier {
			if i, ok := at[samePage(c.url)]; ok { // a title may say more than the address
				best[i].number = best[i].number || c.number
				continue
			}
			best = append(best, c)
		}
	}
	ownHost := func(a, b string) int { // the address the store was named by comes first
		is := func(u string) bool { return strings.HasPrefix(u, "https://"+s.cfg.Host+"/") }
		switch {
		case is(a) == is(b):
			return 0
		case is(a):
			return -1
		}
		return 1
	}
	slices.SortStableFunc(best, func(a, b candidate) int {
		return cmp.Or(numberFirst(a, b), cmp.Compare(b.fit, a.fit), cmp.Compare(a.past, b.past), cmp.Compare(b.serves, a.serves), ownHost(a.url, b.url), cmp.Compare(len(a.url), len(b.url)), strings.Compare(a.url, b.url))
	})
	// Stores list a page in several files, with and without "www.".
	seen := map[string]bool{}
	best = slices.DeleteFunc(best, func(c candidate) bool {
		page := strings.TrimPrefix(strings.TrimPrefix(c.url, "https://"), "www.")
		was := seen[page]
		seen[page] = true
		return was
	})
	for i := range best {
		c := &best[i]
		c.counts = c.fit == Fits && (c.number || !known) && c.past == onList
	}
	if known {
		category = ""
	}
	return best, category, nil
}

// maxCategoryWords is how many words the last part of a category's address
// has at most. A product's has more, and is not compared.
const maxCategoryWords = 4

func (s *Store) lists(query, address string) int {
	if s.cfg.Lists == nil {
		return 0
	}
	path := strings.TrimSuffix(address, "/")
	last := path[strings.LastIndexByte(path, '/')+1:]
	if len(last) < 2 || strings.ContainsAny(last, "?%") || strings.Count(last, "-")+strings.Count(last, "_") >= maxCategoryWords || isSearch(address) {
		return 0
	}
	return s.cfg.Lists(query, words(address), words("/"+last))
}

// hasAll is a cheap filter before the full comparison: a list has up to
// millions of addresses. One with escaped characters is always compared.
func hasAll(line string, must []string) bool {
	if strings.ContainsRune(line, '%') {
		return true
	}
	line = strings.ToLower(line)
	joined := ""
	for _, w := range must {
		if strings.Contains(line, w) {
			continue
		}
		if joined == "" { // "death-adder" has "deathadder"
			joined = strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x80 {
					return r
				}
				return -1
			}, line)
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
