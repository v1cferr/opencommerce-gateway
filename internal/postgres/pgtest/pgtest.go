//go:build integration

// Package pgtest helps integration tests of several packages share one
// database.
package pgtest

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// testLock is an arbitrary key for the advisory lock below.
const testLock = 7_305_511

// URL returns the test database's URL once no other test uses it, and keeps
// it for this test alone. Go runs packages in parallel, and a gateway started
// by one would take the watches that another has just created. Call it once
// per test.
func URL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("OCG_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("OCG_TEST_DATABASE_URL is required for integration tests (see docs/DEVELOPMENT.md)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	// Closing the connection releases the lock, also when a test crashes.
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, testLock); err != nil {
		t.Fatalf("waiting for the test database: %v", err)
	}
	return url
}
