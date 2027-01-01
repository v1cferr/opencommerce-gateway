package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
	"github.com/v1cferr/opencommerce-gateway/internal/remote"
)

const remoteUsage = `usage:
  gateway remote                                         serve
  gateway remote add NAME -token-file FILE [-tools a,b]  let a client in; FILE must not exist
  gateway remote remove NAME                             take its access away, at once
  gateway remote list                                    who has access, and to what`

// runRemote serves clients that are not on this machine, or changes who they
// are. ready is as in run.
func runRemote(ctx context.Context, args []string, getenv func(string) string, out io.Writer, ready chan<- string) error {
	path := getenv("OCG_REMOTE_CLIENTS_FILE")
	if path == "" {
		return errors.New("OCG_REMOTE_CLIENTS_FILE: required, the file that says who has access")
	}
	if len(args) == 0 {
		return serveRemote(ctx, path, getenv, out, ready)
	}
	switch {
	case args[0] == "add" && len(args) > 1:
		f := flag.NewFlagSet("add", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		token := f.String("token-file", "", "")
		tools := f.String("tools", "", "")
		if err := f.Parse(args[2:]); err != nil || *token == "" || f.NArg() > 0 {
			return errors.New(remoteUsage)
		}
		var only []string
		f.Visit(func(x *flag.Flag) { // an empty -tools gives nothing, and is refused: it is not all of them
			if x.Name == "tools" {
				only = strings.Split(*tools, ",")
			}
		})
		if err := remote.Add(path, args[1], *token, only); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s has access. Its token is in %s, and nowhere else.\n", args[1], *token)
		return err
	case args[0] == "remove" && len(args) == 2:
		if err := remote.Remove(path, args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s has no access any more.\n", args[1])
		return err
	case args[0] == "list" && len(args) == 1:
		c, err := remote.Open(path)
		if err != nil {
			return err
		}
		list, err := c.List()
		for _, x := range list {
			_, _ = fmt.Fprintf(out, "%s: %s\n", x.Name, strings.Join(x.Tools, ", "))
		}
		return err
	}
	return errors.New(remoteUsage)
}

// openHistory is what this process has of the database.
func openHistory(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	return postgres.OpenReadOnly(ctx, cfg.DatabaseURL.Reveal(), cfg.DatabasePassword.Reveal())
}

func serveRemote(ctx context.Context, path string, getenv func(string) string, stdout io.Writer, ready chan<- string) error {
	// What reaches the outside is somebody else's work, such as a tunnel. One
	// that runs in another container cannot reach loopback: that takes a setting
	// of its own, so that nobody opens this by changing the main gateway.
	addr := cmp.Or(getenv("OCG_REMOTE_ADDR"), "127.0.0.1:8081")
	a, err := netip.ParseAddrPort(addr)
	if err != nil {
		return fmt.Errorf("OCG_REMOTE_ADDR: %q is not an IP address and a port, such as 127.0.0.1:8081", addr)
	}
	beyond := !a.Addr().IsLoopback()
	if beyond && getenv("OCG_REMOTE_ALLOW_NON_LOOPBACK") != "true" {
		return fmt.Errorf("OCG_REMOTE_ADDR: %q can be reached from other machines; if it is a private network of containers, set OCG_REMOTE_ALLOW_NON_LOOPBACK=true", addr)
	}
	cfg, err := config.LoadTools(getenv)
	if err != nil {
		return err
	}
	clients, err := remote.Open(path)
	if err != nil {
		return err
	}
	logger := remote.NewLogger(stdout, cfg.LogLevel)
	svc, stores, err := app.NewService(cfg, logger, world)
	if err != nil {
		return err
	}
	if beyond {
		logger.Warn("listening beyond loopback without TLS: only a private network may reach this address", "addr", addr)
	}
	// Without a database there is no get_offer and no price_history.
	if cfg.DatabaseURL != "" {
		pool, err := openHistory(ctx, cfg)
		if err != nil {
			return err
		}
		defer pool.Close()
		svc.Store = postgres.NewOfferStore(pool)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	bg, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	for _, st := range stores {
		wg.Go(func() { st.Run(bg) })
	}
	srv := httpapi.NewServer(addr, remote.New(svc, version, clients, remote.DefaultLimits, logger).Handler(), logger)
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	list, _ := clients.List()
	logger.Info("listening for remote clients", "version", version, "addr", ln.Addr().String(), "clients", len(list), "history", svc.Store != nil)
	if ready != nil {
		ready <- ln.Addr().String()
	}
	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	stop, done := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer done()
	if err := srv.Shutdown(stop); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
