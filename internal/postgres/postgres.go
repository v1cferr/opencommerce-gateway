// Package postgres is the PostgreSQL adapter: connection pool and schema
// migrations, which are embedded in the binary so a release carries its
// own schema.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open creates a connection pool and checks that the database answers.
// password, when not empty, overrides any password in url. Errors never
// include the connection string, which may hold a password.
func Open(ctx context.Context, url, password string) (*pgxpool.Pool, error) {
	return open(ctx, url, password, nil)
}

// OpenReadOnly is Open for who only reads: the database refuses the rest.
func OpenReadOnly(ctx context.Context, url, password string) (*pgxpool.Pool, error) {
	return open(ctx, url, password, map[string]string{"default_transaction_read_only": "on"})
}

func open(ctx context.Context, url, password string, params map[string]string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// pgx parse errors can quote the URL; drop the detail.
		return nil, errors.New("postgres: invalid connection string")
	}
	if password != "" {
		cfg.ConnConfig.Password = password
	}
	cfg.MaxConns = 10
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.RuntimeParams["application_name"] = "opencommerce-gateway"
	maps.Copy(cfg.ConnConfig.RuntimeParams, params)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return pool, nil
}

// Migrate applies every pending migration and returns how many ran.
func Migrate(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (int, error) {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return 0, err
	}
	db := stdlib.OpenDBFromPool(pool)
	// Closing the wrapper does not close the shared pool.
	defer func() { _ = db.Close() }()

	// An advisory lock serializes migrations across gateway replicas (and
	// test packages) that start at the same time.
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return 0, fmt.Errorf("postgres: migration lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, sub, goose.WithSessionLocker(locker))
	if err != nil {
		return 0, fmt.Errorf("postgres: migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("postgres: migrate up: %w", err)
	}
	for _, r := range results {
		logger.InfoContext(ctx, "migration applied", "version", r.Source.Version, "file", r.Source.Path, "duration", r.Duration)
	}
	return len(results), nil
}
