// Command gateway runs the OpenCommerce Gateway HTTP server.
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
	"syscall"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/lomadee"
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
	router, err := newSearchRouter(cfg, logger)
	if err != nil {
		return err
	}
	srv := httpapi.NewServer(cfg.HTTPAddr, httpapi.NewRouter(logger, pool, router), logger)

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
func newSearchRouter(cfg config.Config, logger *slog.Logger) (*federation.Router, error) {
	reg := provider.NewRegistry()
	var opts []federation.Option
	if key := cfg.LomadeeAPIKey.Reveal(); key != "" {
		if err := reg.Register(lomadee.New(key)); err != nil {
			return nil, err
		}
		// Documented limit: 10 requests per minute. Burst 1 plus 9 per
		// minute can never exceed 10 in any 60-second window.
		pol := federation.DefaultPolicy
		pol.RatePerSecond, pol.Burst = float64(lomadee.RatePerMinute-1)/60, 1
		opts = append(opts, federation.WithPolicy(lomadee.ID, pol))
	}
	var ids []string
	for _, p := range reg.Searchers() {
		ids = append(ids, p.Info().ID)
	}
	logger.Info("search providers", "enabled", ids)
	return federation.NewRouter(reg, provider.Region{Country: cfg.Country, Locale: cfg.Locale}, logger, opts...), nil
}
