// Package app builds the gateway's use cases from its configuration. The
// gateway, its end-to-end tests and the benchmark all start here, so what is
// tested and measured is what runs.
package app

import (
	"cmp"
	"log/slog"
	"math"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/lomadee"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/melhorenvio"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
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

// newSearchRouter registers every provider whose credentials are
// configured. With none, searches succeed with no sources: the gateway
// never falls back to an unconfigured or paid source on its own.
func newSearchRouter(cfg config.Config, logger *slog.Logger, o Options) (*federation.Router, []*sitemap.Store, error) {
	reg := provider.NewRegistry()
	var opts []federation.Option
	if key := cfg.LomadeeAPIKey.Reveal(); key != "" {
		if err := reg.Register(lomadee.New(key)); err != nil {
			return nil, nil, err
		}
		// Documented limit: 10 requests per minute. Burst 1 plus 9 per
		// minute can never exceed 10 in any 60-second window.
		pol := federation.DefaultPolicy
		pol.RatePerSecond, pol.Burst = float64(lomadee.RatePerMinute-1)/60, 1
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
		if o.Gap < 0 || o.Patient {
			pol.RatePerSecond, pol.Burst = 1e6, 1e6
		}
		if o.Patient {
			pol.FailureThreshold = math.MaxInt
		}
		opts = append(opts, federation.WithPolicy(st.Info().ID, pol))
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

// discovery returns a provider for each store whose sitemap may be read.
func discovery(cfg config.Config, logger *slog.Logger, o Options) ([]*sitemap.Store, error) {
	var out []*sitemap.Store
	pages := jsonld.New(o.fetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains}))
	files := o.fetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains, MaxBodyBytes: 32 << 20, Timeout: time.Minute})
	for _, h := range cfg.DiscoveryStores {
		st, err := sitemap.New(sitemap.Config{Host: h, Dir: cfg.DiscoveryDir, Pages: pages, Files: files, Fits: service.AddressFit, Terms: service.AddressTerms, Logger: logger, Now: o.Now, Gap: o.Gap, Patient: o.Patient})
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// NewService wires every capability whose configuration is present.
func NewService(cfg config.Config, logger *slog.Logger, o Options) (*service.Service, []*sitemap.Store, error) {
	router, stores, err := newSearchRouter(cfg, logger, o)
	if err != nil {
		return nil, nil, err
	}
	svc := &service.Service{Searcher: router, Now: o.Now, Meaning: o.Meaning, BasketTime: basketTime}
	if o.Patient {
		svc.BasketTime = 0
	}
	if len(cfg.EgressAllowedDomains) > 0 {
		svc.Verifier = jsonld.New(o.fetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains}))
	}
	if tok := cfg.MelhorEnvioToken.Reveal(); tok != "" {
		base := melhorenvio.SandboxURL
		if !cfg.MelhorEnvioSandbox {
			base = melhorenvio.ProductionURL
		}
		svc.Quoter = melhorenvio.New(base, tok, cfg.MelhorEnvioUserAgent)
	}
	logger.Info("capabilities", "verify_offer", svc.Verifier != nil, "egress_domains", cfg.EgressAllowedDomains,
		"quote_shipping", svc.Quoter != nil, "melhorenvio_sandbox", cfg.MelhorEnvioSandbox)
	return svc, stores, nil
}
