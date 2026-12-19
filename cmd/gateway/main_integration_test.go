//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
)

// safeBuffer lets the test read logs while the server goroutine writes them.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func databaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("OCG_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("OCG_TEST_DATABASE_URL is required for integration tests (see docs/DEVELOPMENT.md)")
	}
	return url
}

// TestGatewayLifecycle starts the real binary entry point against PostgreSQL,
// probes it, and checks that cancellation shuts it down cleanly.
func TestGatewayLifecycle(t *testing.T) {
	dsn := databaseURL(t)
	env := map[string]string{
		"OCG_DATABASE_URL": dsn,
		"OCG_HTTP_ADDR":    "127.0.0.1:0",
		"OCG_LOG_LEVEL":    "debug",
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var logs safeBuffer
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return env[k] }, &logs, ready) }()

	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("run exited early: %v\n%s", err, logs.String())
	case <-time.After(20 * time.Second):
		t.Fatalf("gateway did not start\n%s", logs.String())
	}

	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d %s", path, resp.StatusCode, body)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("shutdown: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("gateway did not stop after cancellation")
	}

	out := logs.String()
	if !strings.Contains(out, `"msg":"stopped"`) {
		t.Errorf("no clean stop in logs:\n%s", out)
	}
	// The password must never reach the logs.
	if pw := os.Getenv("PGPASSWORD"); pw != "" && strings.Contains(out, pw) {
		t.Error("PGPASSWORD leaked into logs")
	}
	if i := strings.Index(dsn, "@"); i > 0 {
		if j := strings.LastIndex(dsn[:i], ":"); j > 0 && strings.Contains(out, dsn[j+1:i]) {
			t.Error("database password leaked into logs")
		}
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL(t), "")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if _, err := postgres.Migrate(ctx, pool, discardLogger()); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	n, err := postgres.Migrate(ctx, pool, discardLogger())
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if n != 0 {
		t.Errorf("second migrate applied %d migrations, want 0", n)
	}
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'commerce')").Scan(&exists); err != nil || !exists {
		t.Errorf("commerce schema missing (err=%v)", err)
	}
}

func TestOpenRejectsBadURLWithoutLeaking(t *testing.T) {
	_, err := postgres.Open(context.Background(), "postgres://u:s3cr3t@%zz", "")
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("want redacted error, got %v", err)
	}
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// startGateway runs the real entry point and returns its address and a
// stop function that waits for a clean shutdown.
func startGateway(t *testing.T, logs *safeBuffer) (string, func()) {
	t.Helper()
	env := map[string]string{"OCG_DATABASE_URL": databaseURL(t), "OCG_HTTP_ADDR": "127.0.0.1:0", "OCG_LOG_LEVEL": "debug"}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return env[k] }, logs, ready) }()
	select {
	case addr := <-ready:
		return addr, func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("shutdown: %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("gateway did not stop: a background job may be stuck")
			}
		}
	case err := <-done:
		cancel()
		t.Fatalf("run exited early: %v\n%s", err, logs.String())
	case <-time.After(20 * time.Second):
		cancel()
		t.Fatalf("gateway did not start\n%s", logs.String())
	}
	return "", nil
}

// Acceptance: a restart recovers jobs. A watch created before a restart
// is still there after it and is run by the new process.
func TestWatchSurvivesRestart(t *testing.T) {
	query := fmt.Sprintf("itest restart %d", time.Now().UnixNano())
	var logs safeBuffer
	addr, stop := startGateway(t, &logs)
	resp, err := http.Post("http://"+addr+"/v1/watches", "application/json", strings.NewReader(`{"query":"`+query+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		Watch struct {
			ID int64 `json:"id"`
		} `json:"watch"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || created.Watch.ID == 0 {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	stop()

	var logs2 safeBuffer
	addr, stop = startGateway(t, &logs2)
	defer stop()
	defer func() {
		req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("http://%s/v1/watches/%d", addr, created.Watch.ID), nil)
		if r, err := http.DefaultClient.Do(req); err == nil {
			_ = r.Body.Close()
		}
	}()
	// The new process's scheduler runs the watch: with no provider it
	// fails and backs off, which shows the job was picked up.
	deadline := time.Now().Add(15 * time.Second)
	for {
		r, err := http.Get("http://" + addr + "/v1/watches")
		if err != nil {
			t.Fatal(err)
		}
		var list struct {
			Watches []struct {
				ID        int64      `json:"id"`
				Target    string     `json:"target"`
				LastRunAt *time.Time `json:"last_run_at"`
				Failures  int        `json:"failures"`
			} `json:"watches"`
		}
		_ = json.NewDecoder(r.Body).Decode(&list)
		_ = r.Body.Close()
		for _, w := range list.Watches {
			if w.ID == created.Watch.ID && w.LastRunAt != nil {
				if w.Failures == 0 {
					t.Errorf("a query watch without providers should fail and back off: %+v", w)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("watch %d was not run after the restart\n%s", created.Watch.ID, logs2.String())
		}
		time.Sleep(200 * time.Millisecond)
	}
}
