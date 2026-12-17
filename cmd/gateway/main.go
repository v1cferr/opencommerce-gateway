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
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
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

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	srv := httpapi.NewServer(cfg.HTTPAddr, httpapi.NewRouter(logger, pool), logger)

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
// container. url defaults to the local readiness endpoint.
func healthcheck(url string) error {
	if url == "" {
		url = "http://127.0.0.1:8080/readyz"
	}
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %d", url, resp.StatusCode)
	}
	return nil
}
