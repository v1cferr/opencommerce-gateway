package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/stores"
)

const storesUsage = `usage:
  gateway stores                             the stores that the gateway knows, if each may be used, and which are on
  gateway stores check [-pages N] [-dir D] STORE...
                                             read a few real pages of each, by its id or its host
  gateway stores check -query TEXT [-by PLATFORM] STORE...
                                             search stores whose platform answers agents. The catalog says which
                                             platform, and -by does for a store that is not in it
  gateway stores policy HOST_OR_URL...       if an automated request may go there, and why. It reads robots.txt, and
                                             nothing else. Exit code 0 is allowed, 3 is stop, 4 is ask a person

Ask for the policy and read the terms of use of a store before you check it:
check asks the store. The lists of pages are kept in -dir, or in OCG_DISCOVERY_DIR`

// checked is what one look at a store found.
type checked struct {
	Store string `json:"store"`
	Host  string `json:"host"`
	At    string `json:"at"`
	// Problem is why the look ended early.
	Problem string `json:"problem,omitempty"`
	// Query is what was searched for, when no pages were read.
	Query  string `json:"query,omitempty"`
	Listed int    `json:"listed"` // pages in its sitemap
	Read   int    `json:"read"`   // pages asked for
	// Pace is the time between two requests that it asks for, in seconds.
	Pace  float64         `json:"pace_s,omitempty"`
	Shows stores.Coverage `json:"shows"`
	Took  string          `json:"took"`
}

func runStores(ctx context.Context, args []string, getenv func(string) string, out, stderr io.Writer, o app.Options) error {
	if len(args) == 0 {
		return listStores(out, getenv)
	}
	if args[0] == "policy" {
		return storesPolicy(ctx, args[1:], out, o)
	}
	f := flag.NewFlagSet("check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	pages := f.Int("pages", 10, "")
	dir := f.String("dir", getenv("OCG_DISCOVERY_DIR"), "")
	query := f.String("query", "", "")
	by := f.String("by", "", "")
	if args[0] != "check" || f.Parse(args[1:]) != nil || f.NArg() == 0 || *pages < 1 || *pages > 50 {
		return errors.New(storesUsage)
	}
	if *by != "" && *query == "" {
		return errors.New("-by needs a -query to search for")
	}
	if *dir == "" && *query == "" {
		return errors.New("say where the lists of pages are kept, with -dir or OCG_DISCOVERY_DIR")
	}
	all, err := stores.Catalog()
	if err != nil {
		return err
	}
	var todo []stores.Store
	for _, a := range f.Args() {
		i := slices.IndexFunc(all, func(s stores.Store) bool { return s.ID == a || s.Host == a || s.Domain() == a })
		switch {
		case i >= 0:
			todo = append(todo, all[i])
		case strings.Contains(a, "."):
			todo = append(todo, stores.Store{ID: a, Host: a})
		default:
			return fmt.Errorf("%q is not in the catalog: give its host", a)
		}
	}
	for _, s := range todo {
		if v, why, err := stores.Known(&url.URL{Host: s.Host}, time.Now()); err != nil || v == stores.Stop {
			return errors.Join(fmt.Errorf("%s: %s", s.ID, why), err)
		}
	}
	for i := range todo {
		if *query == "" {
			break
		}
		if todo[i].Search = cmp.Or(stores.Search(*by), todo[i].Search); todo[i].Search == "" {
			return fmt.Errorf("%s: say with -by which platform it is on", todo[i].ID)
		}
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	var wg sync.WaitGroup
	var mu sync.Mutex
	enc := json.NewEncoder(out)
	var failed error
	for _, s := range todo {
		wg.Go(func() {
			var r checked
			if *query != "" {
				r = checkSearch(ctx, s, *query, o)
			} else {
				r = checkStore(ctx, s, *dir, *pages, logger, o)
			}
			mu.Lock()
			defer mu.Unlock()
			failed = errors.Join(failed, enc.Encode(r))
		})
	}
	wg.Wait()
	return failed
}

// checkSearch looks at what one search of the store states.
func checkSearch(ctx context.Context, s stores.Store, query string, o app.Options) checked {
	start := time.Now()
	r := checked{Store: s.ID, Host: s.Host, At: start.UTC().Format(time.DateOnly), Query: query}
	st, err := app.Storefront(s.Search, s.Host, []string{s.Domain()}, o)
	if err == nil {
		var offers []commerce.Offer
		offers, err = st.Search(ctx, provider.SearchQuery{Text: query})
		r.Shows = stores.Cover(offers)
	}
	if err != nil {
		r.Problem = err.Error()
	}
	r.Took = time.Since(start).Round(time.Millisecond).String()
	return r
}

func checkStore(ctx context.Context, s stores.Store, dir string, pages int, logger *slog.Logger, o app.Options) checked {
	start := time.Now()
	r := checked{Store: s.ID, Host: s.Host, At: start.UTC().Format(time.DateOnly)}
	end := func(err error) checked {
		if err != nil {
			r.Problem = err.Error()
		}
		r.Took = time.Since(start).Round(time.Second).String()
		return r
	}
	st, err := app.Store(s.Host, []string{s.Domain()}, dir, logger, o)
	if err != nil {
		return end(err)
	}
	if err := st.Refresh(ctx); err != nil {
		return end(err)
	}
	r.Listed, r.Pace = st.Listed(), st.Asks().Seconds()
	offers, read, err := st.Sample(ctx, pages, pages*2)
	r.Read, r.Shows = read, stores.Cover(offers)
	return end(err)
}

// listStores shows apart what a store can do, what is advised, and what this
// gateway is set to read.
func listStores(out io.Writer, getenv func(string) string) error {
	all, err := stores.Catalog()
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for _, list := range []string{"OCG_STORES", "OCG_DISCOVERY_STORES"} {
		for _, n := range strings.Split(strings.ToLower(getenv(list)), ",") {
			named[strings.TrimSpace(n)] = true
		}
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tON\tSTATUS\tADVICE\tTERMS\tCHECKED\tSELLS\tNOTE")
	for _, s := range all {
		on := "-"
		if named[s.ID] || named[s.Host] {
			on = "on"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, on, s.Status, cmp.Or(string(s.Advice), "-"), s.Terms, s.Checked,
			strings.Join(s.Sells, ","), strings.TrimSpace(s.Why+" "+s.Note))
	}
	return w.Flush()
}
