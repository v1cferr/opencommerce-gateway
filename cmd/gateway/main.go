// Command gateway runs the OpenCommerce Gateway.
//
//	gateway              HTTP server: REST under /v1 and MCP at /mcp
//	gateway mcp          MCP over stdio, for local agents (no database, no port)
//	gateway healthcheck  probe used by the container healthcheck
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/lomadee"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/melhorenvio"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		// The runtime image has no shell or curl; Compose probes with this.
		if err := healthcheck(os.Getenv("OCG_HEALTHCHECK_URL")); err != nil {
			fmt.Fprintln(os.Stderr, "healthcheck:", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		// stdout carries the protocol; logs go to stderr.
		if err := runMCPStdio(ctx, os.Getenv, os.Stderr, &mcp.StdioTransport{}); err != nil {
			fmt.Fprintln(os.Stderr, "gateway mcp:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(ctx, os.Getenv, os.Stdout, nil); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}

// run starts the gateway and blocks until ctx is cancelled, then drains
// in-flight requests. ready, when non-nil, receives the bound address once
// the listener is open; tests use it to learn the port.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer, ready chan<- string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	logger.Info("starting", "version", version, "addr", cfg.HTTPAddr,
		"inference_mode", cfg.InferenceMode, "payments_enabled", cfg.PaymentsEnabled)

	pool, err := postgres.Open(ctx, cfg.DatabaseURL.Reveal(), cfg.DatabasePassword.Reveal())
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.MigrateOnStart {
		n, err := postgres.Migrate(ctx, pool, logger)
		if err != nil {
			return err
		}
		logger.Info("migrations complete", "applied", n)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	svc, stores, err := newService(cfg, logger)
	if err != nil {
		return err
	}
	offers := postgres.NewOfferStore(pool)
	svc.Store = offers
	svc.OnStoreError = func(err error) { logger.Warn("offer observations not recorded", "error", err) }
	svc.Monitor, svc.WatchInterval, svc.MaxWatches = postgres.NewMonitorStore(pool), cfg.WatchInterval, cfg.MaxWatches
	stopBackground := startBackground(ctx, svc, stores, offers, cfg, logger)
	defer stopBackground()
	opts := []httpapi.Option{httpapi.WithAllowedHosts(cfg.AllowedHosts), httpapi.WithMCP(mcpserver.HTTPHandler(mcpserver.New(svc, version), logger))}
	if tok := cfg.APIToken.Reveal(); tok != "" {
		opts = append(opts, httpapi.WithAPIToken(tok))
	} else if cfg.AllowNonLoopback {
		logger.Warn("API and MCP have no token while listening beyond loopback; safe only if the port is published on 127.0.0.1 (as in compose.yaml). Set OCG_API_TOKEN_FILE otherwise.")
	}
	srv := httpapi.NewServer(cfg.HTTPAddr, httpapi.NewRouter(logger, pool, svc, opts...), logger)

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr().String()
	}

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down", "timeout", cfg.ShutdownTimeout)
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	logger.Info("stopped")
	return nil
}

// healthcheck probes the readiness endpoint of a gateway in the same
// container. rawURL defaults to the local readiness endpoint and must point
// at a loopback address, so the probe cannot be turned into an SSRF primitive.
func healthcheck(rawURL string) error {
	if rawURL == "" {
		rawURL = "http://127.0.0.1:8080/readyz"
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return fmt.Errorf("%q is not an http URL", rawURL)
	}
	if ip, err := netip.ParseAddr(u.Hostname()); u.Hostname() != "localhost" && (err != nil || !ip.IsLoopback()) {
		return fmt.Errorf("%q is not a loopback URL", rawURL)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil) //nolint:gosec // G704: host validated as loopback above
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // G704: host validated as loopback above
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %d", u, resp.StatusCode)
	}
	return nil
}

// newSearchRouter registers every provider whose credentials are
// configured. With none, searches succeed with no sources: the gateway
// never falls back to an unconfigured or paid source on its own.
func newSearchRouter(cfg config.Config, logger *slog.Logger) (*federation.Router, []*sitemap.Store, error) {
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
	stores, err := discovery(cfg, logger)
	if err != nil {
		return nil, nil, err
	}
	for _, st := range stores {
		if err := reg.Register(st); err != nil {
			return nil, nil, err
		}
		// A search reads a few pages of the store, one by one.
		pol := federation.DefaultPolicy
		pol.Timeout = discoveryTimeout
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

// newFetcher returns the client for pages and files of other sites. Tests
// replace it: it is the only way out of the gateway to stores.
var newFetcher = func(c egress.Config) jsonld.Fetcher { return egress.New(c) }

// discovery returns a provider for each store whose sitemap may be read.
func discovery(cfg config.Config, logger *slog.Logger) ([]*sitemap.Store, error) {
	var out []*sitemap.Store
	pages := jsonld.New(newFetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains}))
	files := newFetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains, MaxBodyBytes: 32 << 20, Timeout: time.Minute})
	for _, h := range cfg.DiscoveryStores {
		st, err := sitemap.New(sitemap.Config{Host: h, Dir: cfg.DiscoveryDir, Pages: pages, Files: files, Fits: service.AddressFit, Logger: logger})
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// newService wires every capability whose configuration is present.
func newService(cfg config.Config, logger *slog.Logger) (*service.Service, []*sitemap.Store, error) {
	router, stores, err := newSearchRouter(cfg, logger)
	if err != nil {
		return nil, nil, err
	}
	svc := &service.Service{Searcher: router}
	if len(cfg.EgressAllowedDomains) > 0 {
		svc.Verifier = jsonld.New(newFetcher(egress.Config{AllowedDomains: cfg.EgressAllowedDomains}))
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

// runMCPStdio serves MCP on t until the client disconnects or ctx ends.
// It needs no database and opens no port. Store lists are shared with a
// gateway that uses the same OCG_DISCOVERY_DIR.
func runMCPStdio(ctx context.Context, getenv func(string) string, stderr io.Writer, t mcp.Transport) error {
	cfg, err := config.LoadTools(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	svc, stores, err := newService(cfg, logger)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	for _, st := range stores {
		wg.Go(func() { st.Run(ctx) })
	}
	logger.Info("mcp stdio server starting", "version", version)
	return mcpserver.New(svc, version).Run(ctx, t)
}

// monitorTick is how often the scheduler looks for due watches.
const monitorTick = time.Minute

// purger is the part of the offer store that retention needs.
type purger interface {
	PurgeObservations(ctx context.Context, cutoff time.Time) (int64, error)
}

// startBackground runs the watch scheduler and the daily observation
// purge until ctx ends or the returned function is called, which also waits
// for them: the gateway may stop for a reason other than ctx. Jobs live in the database: stopping mid-check
// loses nothing, because the lease expires and the next start resumes.
func startBackground(ctx context.Context, svc *service.Service, stores []*sitemap.Store, offers purger, cfg config.Config, logger *slog.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	sched := &monitor.Scheduler{
		Store: svc.Monitor, Check: svc.CheckWatch, Logger: logger.With("component", "monitor"),
		HostGap:  monitor.DefaultHostGap,
		Describe: func(err error) string { _, msg := service.Describe(err); return msg },
	}
	wg.Go(func() { sched.Run(ctx, monitorTick) })
	for _, st := range stores {
		wg.Go(func() { st.Run(ctx) })
	}
	wg.Go(func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			n, err := offers.PurgeObservations(ctx, time.Now().Add(-cfg.ObservationRetention))
			switch {
			case err != nil && ctx.Err() == nil:
				logger.Warn("observation purge failed", "error", err)
			case n > 0:
				logger.Info("observations purged", "deleted", n, "retention", cfg.ObservationRetention)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}
