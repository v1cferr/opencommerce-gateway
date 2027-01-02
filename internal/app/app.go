// Package app builds the gateway's use cases from its configuration. The
// gateway, its end-to-end tests and the benchmark all start here, so what is
// tested and measured is what runs.
package app

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/lomadee"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/melhorenvio"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/nuvemshop"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/storefront"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/tray"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
	"github.com/v1cferr/opencommerce-gateway/internal/stores"
)

// Options replace what is outside the gateway. The zero value is the real
// world.
type Options struct {
	// Fetcher returns the client for other sites' pages and files. It is the
	// only way out of the gateway to stores.
	Fetcher func(egress.Config) jsonld.Fetcher
	Now     func() time.Time
	// Gap is the time between two requests to a store: 0 is the default, and
	// less than 0 is none, for stores that are not real.
	Gap time.Duration
	// SearchTimeout replaces the time one store has to answer a search.
	SearchTimeout time.Duration
	// Patient searches wait for their turn at a store, however many there are,
	// for the end of a pause that it asked for, and ask it again after a
	// failure. The Gap still holds. It is for a
	// measurement, where an answer without a store would be a wrong number.
	Patient bool
	// Everyone asks all stores every question, for a measurement of what
	// choosing them is worth. Patient does too.
	Everyone bool
	// Meaning lets a model say which offers are the product asked for. No
	// setting of the gateway turns it on: only the benchmark passes one.
	Meaning resolve.Meaning
}

func (o Options) fetcher(c egress.Config) jsonld.Fetcher {
	if o.Fetcher != nil {
		return o.Fetcher(c)
	}
	return egress.New(c)
}

// loosen gives up the limits of p for stores that are not real, and for a
// measurement, where a refusal would be a wrong number.
func (o Options) loosen(p federation.Policy) federation.Policy {
	if o.Gap < 0 || o.Patient {
		p.RatePerSecond, p.Burst = 1e6, 1e6
	}
	if o.Patient {
		p.Timeout, p.FailureThreshold = cmp.Or(o.SearchTimeout, p.Timeout), math.MaxInt
	}
	return p
}

// pagePolicy is for the pages that verify_offer and the watches read, for each
// domain of the allowlist. Five in a row are the few offers that an agent
// checks before it shows them. After that there is one every 5 seconds: no store
// told us a limit, so this is well under the page a second that a search may
// read, which it adds to. Watches need less, as they leave 30 seconds between
// two pages of a host. The time is below the API's own limit.
var pagePolicy = federation.Policy{
	Timeout: 25 * time.Second, RatePerSecond: 1.0 / 5, Burst: 5, FailureThreshold: 3, Cooldown: 30 * time.Second,
	Answers: []error{egress.ErrBlocked, jsonld.ErrDisallowed, jsonld.ErrRedirectedAway, jsonld.ErrAmbiguous},
}

// nuvemshopPolicy takes at most a quarter of the calls that the store has for
// all of its clients together. The burst is a shopping list.
var nuvemshopPolicy = federation.Policy{
	Timeout: 8 * time.Second, RatePerSecond: 0.5, Burst: nuvemshop.PerMinute/4 - 30, FailureThreshold: 3, Cooldown: 30 * time.Second,
	Answers: []error{jsonld.ErrDisallowed}, Asks: true,
}

// trayPolicy leaves the limit to the adapter, which has one for all stores of
// the platform. The time is for a search and the products that it confirms.
var trayPolicy = federation.Policy{
	Timeout: 10 * time.Second, RatePerSecond: 1, Burst: tray.PerMinute, FailureThreshold: 3, Cooldown: 30 * time.Second,
	Answers: []error{jsonld.ErrDisallowed}, Asks: true,
}

// quotePolicy stays under the limit of the carriers in any 60 seconds, a burst
// included. It is never loosened: nothing but the real API answers quotes.
var quotePolicy = federation.Policy{
	Timeout: 12 * time.Second, RatePerSecond: float64(melhorenvio.RatePerMinute-10) / 60, Burst: 10, FailureThreshold: 3, Cooldown: 30 * time.Second,
	Answers: []error{melhorenvio.ErrRejected},
}

// storeOf names the domain of the allowlist that an address belongs to.
func storeOf(domains []string) func(string) string {
	return func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return egress.DomainOf(u.Hostname(), domains)
	}
}

// newSearchRouter registers every provider whose credentials are
// configured. With none, searches succeed with no sources: the gateway
// never falls back to an unconfigured or paid source on its own.
func newSearchRouter(reg *provider.Registry, cfg config.Config, logger *slog.Logger, o Options) (*federation.Router, []*sitemap.Store, error) {
	var opts []federation.Option
	if key := cfg.LomadeeAPIKey.Reveal(); key != "" {
		if err := reg.Register(lomadee.New(key)); err != nil {
			return nil, nil, err
		}
		// Documented limit: 10 requests per minute. Burst 1 plus 9 per
		// minute can never exceed 10 in any 60-second window.
		pol := federation.DefaultPolicy
		pol.RatePerSecond, pol.Burst, pol.Asks = float64(lomadee.RatePerMinute-1)/60, 1, true
		opts = append(opts, federation.WithPolicy(lomadee.ID, pol))
	}
	stores, err := discovery(cfg, logger, o)
	if err != nil {
		return nil, nil, err
	}
	for _, st := range stores {
		if err := reg.Register(st); err != nil {
			return nil, nil, err
		}
		// A search looks through the list of the store, which is here, and
		// reads a few of its pages, one by one. The store's Gap paces those,
		// however many searches there are, so a shopping list may search for
		// one thing after the other.
		pol := federation.DefaultPolicy
		pol.Timeout = cmp.Or(o.SearchTimeout, discoveryTimeout)
		pol.RatePerSecond, pol.Burst = 20, 200
		opts = append(opts, federation.WithPolicy(st.Info().ID, o.loosen(pol)))
	}
	asked, err := storefronts(cfg, o)
	if err != nil {
		return nil, nil, err
	}
	for st, pol := range asked {
		if err := reg.Register(st); err != nil {
			return nil, nil, err
		}
		opts = append(opts, federation.WithPolicy(st.Info().ID, pol))
	}
	if o.Patient || o.Everyone {
		opts = append(opts, federation.Everyone())
	} else if lists, err := listsOfStorefronts(cfg, logger, o); err != nil {
		return nil, nil, err
	} else {
		for _, l := range lists {
			opts = append(opts, federation.WithList(l.Info().ID, l))
		}
		stores = append(stores, lists...)
	}
	var ids []string
	for _, p := range reg.Searchers() {
		ids = append(ids, p.Info().ID)
	}
	logger.Info("search providers", "enabled", ids)
	return federation.NewRouter(reg, provider.Region{Country: cfg.Country, Locale: cfg.Locale}, logger, opts...), stores, nil
}

// discoveryTimeout bounds one store's part of a search. It is below the
// API's own limit, so that a slow store leaves the others' answers intact.
const discoveryTimeout = 20 * time.Second

// basketTime is how long a list may take. It too is below the API's limit: an
// answer with a part of the list is better than none.
const basketTime = 25 * time.Second

// clients read pages and the larger lists of them, on these domains only.
func clients(domains []string, o Options) (pages *jsonld.Verifier, files jsonld.Fetcher) {
	return jsonld.New(o.fetcher(egress.Config{AllowedDomains: domains})),
		o.fetcher(egress.Config{AllowedDomains: domains, MaxBodyBytes: 32 << 20, Timeout: time.Minute})
}

// storefronts returns a provider, and how to treat it, for each store whose
// platform answers searches.
func storefronts(cfg config.Config, o Options) (map[provider.Searcher]federation.Policy, error) {
	out := map[provider.Searcher]federation.Policy{}
	if len(cfg.AgentStores) == 0 {
		return out, nil
	}
	pages, _ := clients(cfg.EgressAllowedDomains, o)
	post, ok := o.fetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains}).(storefront.Poster)
	if !ok {
		return nil, errors.New("app: this fetcher cannot ask the stores that answer searches")
	}
	trays := tray.New(post, pages, func(query, title string) bool { return service.AddressFit(query, title) == sitemap.Fits })
	if o.Gap < 0 {
		trays.Loosen()
	}
	for platform, hosts := range cfg.AgentStores {
		for _, h := range hosts {
			switch platform {
			case stores.Nuvemshop:
				out[nuvemshop.New(h, post, pages)] = nuvemshopPolicy
			case stores.Tray:
				out[trays.Store(h)] = trayPolicy
			default:
				return nil, fmt.Errorf("app: nobody knows how to search %q", platform)
			}
		}
	}
	return out, nil
}

// listsOfStorefronts are the sitemaps of those stores that answer searches whose
// review allows to read them too. They say if the store is worth a request, and
// no page of them is read for a search. With few stores all are asked, so there
// is no need to know.
func listsOfStorefronts(cfg config.Config, logger *slog.Logger, o Options) ([]*sitemap.Store, error) {
	all := len(cfg.DiscoveryStores)
	for _, of := range cfg.AgentStores {
		all += len(of)
	}
	if cfg.DiscoveryDir == "" || all <= federation.Few {
		return nil, nil
	}
	cfg.DiscoveryStores = cfg.AgentLists
	return discovery(cfg, logger, o)
}

// Storefront is one store whose platform answers searches, to look at it alone.
func Storefront(platform stores.Search, host string, domains []string, o Options) (provider.Searcher, error) {
	all, err := storefronts(config.Config{AgentStores: map[stores.Search][]string{platform: {host}}, EgressAllowedDomains: domains}, o)
	for st := range all {
		return st, err
	}
	return nil, err
}

// Store is one store as searches see it, to look at it alone.
func Store(host string, domains []string, dir string, logger *slog.Logger, o Options) (*sitemap.Store, error) {
	all, err := discovery(config.Config{DiscoveryStores: []string{host}, EgressAllowedDomains: domains, DiscoveryDir: dir}, logger, o)
	if err != nil {
		return nil, err
	}
	return all[0], nil
}

// discovery returns a provider for each store whose sitemap may be read.
func discovery(cfg config.Config, logger *slog.Logger, o Options) ([]*sitemap.Store, error) {
	var out []*sitemap.Store
	pages, files := clients(cfg.EgressAllowedDomains, o)
	catalog, err := stores.Catalog()
	if err != nil {
		return nil, err
	}
	for _, h := range cfg.DiscoveryStores {
		var about stores.Store // empty for a store that is not in the catalog
		if i := slices.IndexFunc(catalog, func(s stores.Store) bool { return s.Host == h }); i >= 0 {
			about = catalog[i]
		}
		st, err := sitemap.New(sitemap.Config{Host: h, SearchPage: about.SearchPage, ForSaleOnly: about.Lists == stores.ForSale, Dir: cfg.DiscoveryDir, Pages: pages, Files: files, Fits: service.AddressFit, Terms: service.AddressTerms, Lists: service.CategoryFit, Logger: logger, Now: o.Now, Gap: o.Gap, Patient: o.Patient})
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// NewService wires every capability whose configuration is present.
func NewService(cfg config.Config, logger *slog.Logger, o Options) (*service.Service, []*sitemap.Store, error) {
	reg := provider.NewRegistry()
	router, stores, err := newSearchRouter(reg, cfg, logger, o)
	if err != nil {
		return nil, nil, err
	}
	svc := &service.Service{Searcher: router, Now: o.Now, Meaning: o.Meaning, BasketTime: basketTime}
	if o.Patient {
		svc.BasketTime = 0
	}
	readers := reg.With(provider.CapSearch)
	if len(cfg.EgressAllowedDomains) > 0 {
		pages := jsonld.New(o.fetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains}))
		readers = append(readers, pages)
		svc.Verifier = federation.NewLookup(pages, o.loosen(pagePolicy), storeOf(cfg.EgressAllowedDomains))
	}
	if tok := cfg.MelhorEnvioToken.Reveal(); tok != "" {
		base := melhorenvio.SandboxURL
		if !cfg.MelhorEnvioSandbox {
			base = melhorenvio.ProductionURL
		}
		svc.Quoter = federation.NewQuoter(melhorenvio.New(base, tok, cfg.MelhorEnvioUserAgent), quotePolicy)
	}
	svc.Rules = provider.Rules(readers...)
	logger.Info("capabilities", "verify_offer", svc.Verifier != nil, "egress_domains", cfg.EgressAllowedDomains,
		"quote_shipping", svc.Quoter != nil, "melhorenvio_sandbox", cfg.MelhorEnvioSandbox)
	return svc, stores, nil
}
