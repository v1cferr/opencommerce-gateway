//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres/pgtest"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// TestReferenceCaseEndToEnd runs OCB-BR-HW-001 through the whole gateway: a
// person's agent asks over MCP, the scheduler of the process checks the watch,
// PostgreSQL keeps it, and REST gives the alerts back. Only the stores and the
// clock are invented. The process restarts between the days of a scenario.
func TestReferenceCaseEndToEnd(t *testing.T) {
	c, err := bench.Load("../../benchmarks/commercebench-br/cases/OCB-BR-HW-001.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dsn := pgtest.URL(t)
	oldTick, oldWorld := monitorTick, world
	t.Cleanup(func() { monitorTick, world = oldTick, oldWorld })
	monitorTick = 20 * time.Millisecond
	cep := strings.ReplaceAll(c.Watch.CEP, "-", "")

	// Days never repeat, also not from one run of the test to the next: the
	// database may be the same one.
	var mu sync.Mutex
	clock := time.Now().UTC().Truncate(time.Second)
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	nextDay := func() { mu.Lock(); defer mu.Unlock(); clock = clock.Add(bench.Day) }

	for _, s := range c.Scenarios {
		t.Run(s.Name, func(t *testing.T) {
			market := bench.NewMarket(s, now)
			world = app.Options{Fetcher: func(egress.Config) jsonld.Fetcher { return market }, Now: now, Gap: -1}
			env := map[string]string{
				"OCG_DATABASE_URL": dsn, "OCG_HTTP_ADDR": "127.0.0.1:0", "OCG_LOG_LEVEL": "debug", "OCG_DISCOVERY_DIR": t.TempDir(),
				"OCG_EGRESS_ALLOWED_DOMAINS": strings.Join(s.Hosts(), ","), "OCG_DISCOVERY_STORES": strings.Join(s.Hosts(), ","),
			}
			watch := int64(0)
			lastAlert := lastAlertID(t, dsn)
			for i, st := range s.Steps {
				nextDay()
				market.Set(st)
				var logs safeBuffer
				addr, stop := startGatewayEnv(t, env, &logs)
				waitFor(t, "the stores' lists", &logs, func() bool {
					return i > 0 || strings.Count(logs.String(), `"msg":"store list refreshed"`) == len(s.Hosts())
				})
				tools := connectMCP(t, addr)
				if watch == 0 {
					var w service.WatchOutput
					callTool(t, tools, "watch_product", c.Watch, &w)
					watch = w.Watch.ID
				}
				var got service.RecommendOutput
				callTool(t, tools, "recommend_products", c.Queries[0].RecommendInput, &got)
				pick, want := "", ""
				if got.Pick != nil {
					pick = strings.TrimPrefix(got.Pick.Offer.URL, "https://")
				}
				if want = st.Pick; pick != want {
					t.Errorf("step %d: pick %q, want %q", i+1, pick, want)
				}
				if len(st.Down) > 0 && !got.Partial {
					t.Errorf("step %d: a store is down and the answer does not say so", i+1)
				}

				today := now()
				waitFor(t, "the check of the watch", &logs, func() bool {
					var list service.ListWatchesOutput
					getJSON(t, "http://"+addr+"/v1/watches", &list)
					j := slices.IndexFunc(list.Watches, func(w service.WatchStatus) bool { return w.ID == watch })
					if j < 0 {
						t.Fatalf("step %d: watch %d is gone", i+1, watch)
					}
					w := list.Watches[j]
					if w.PriceBasis != service.BasisDelivered || w.MPN != resolve.PartNumber(c.Watch.MPN) || !w.NewOnly || w.Destination != cep[:5]+"-***" {
						t.Fatalf("step %d: watch = %+v", i+1, w)
					}
					return w.LastRunAt != nil && !w.LastRunAt.Before(today)
				})
				var alerts service.ListAlertsOutput
				getJSON(t, fmt.Sprintf("http://%s/v1/alerts?after=%d", addr, lastAlert), &alerts)
				var kinds []monitor.AlertKind
				for _, a := range alerts.Alerts {
					lastAlert = max(lastAlert, a.ID)
					if a.WatchID == watch {
						kinds = append(kinds, a.Kind)
					}
				}
				if !slices.Equal(kinds, st.Alerts) {
					t.Errorf("step %d: alerts %v, want %v", i+1, kinds, st.Alerts)
				}
				if i == len(s.Steps)-1 {
					req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("http://%s/v1/watches/%d", addr, watch), nil)
					if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode >= 300 {
						t.Errorf("delete: %v %v", r, err)
					} else {
						_ = r.Body.Close()
					}
				}
				if len(s.Steps) > 1 && i == len(s.Steps)-1 {
					var h service.PriceHistoryOutput
					callTool(t, tools, "price_history", service.PriceHistoryInput{ID: got.Pick.Offer.ID}, &h)
					if len(h.Points) < 3 {
						t.Errorf("price history has %d points, want the price of each day it changed", len(h.Points))
					}
				}
				_ = tools.Close()
				stop()
				if strings.Contains(logs.String(), cep) || strings.Contains(logs.String(), c.Watch.CEP) {
					t.Errorf("step %d: the CEP is in the logs", i+1)
				}
			}
		})
	}
}

func startGatewayEnv(t *testing.T, env map[string]string, logs *safeBuffer) (string, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return env[k] }, logs, ready) }()
	select {
	case addr := <-ready:
		return addr, func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("shutdown: %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("gateway did not stop")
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

func waitFor(t *testing.T, what string, logs *safeBuffer, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no sign of %s\n%s", what, logs.String())
		}
	}
}

func lastAlertID(t *testing.T, dsn string) (last int64) {
	t.Helper()
	pool, err := postgres.Open(context.Background(), dsn, "")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := postgres.Migrate(context.Background(), pool, discardLogger()); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT coalesce(max(id), 0) FROM commerce.alerts`).Scan(&last); err != nil {
		t.Fatal(err)
	}
	return last
}

func connectMCP(t *testing.T, addr string) *mcp.ClientSession {
	t.Helper()
	s, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "0"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func callTool(t *testing.T, s *mcp.ClientSession, name string, in, out any) {
	t.Helper()
	r, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r.StructuredContent)
	if r.IsError {
		c, _ := json.Marshal(r.Content)
		t.Fatalf("%s: %s", name, c)
	}
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(out); err != nil {
		t.Fatal(err)
	}
}

func getJSON(t *testing.T, u string, out any) {
	t.Helper()
	r, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d", u, r.StatusCode)
	}
	if err := json.NewDecoder(r.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
}
