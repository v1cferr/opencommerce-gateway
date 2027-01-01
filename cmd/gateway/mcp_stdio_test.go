package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// TestMCPStdioSmoke drives runMCPStdio, the function behind
// "gateway mcp", with the official client over an in-memory transport:
// no database, no network, no provider configured.
func TestMCPStdioSmoke(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	var stderr bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- runMCPStdio(ctx, func(string) string { return "" }, &stderr, st) }()

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "smoke", Version: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 4 {
		t.Errorf("tools = %d, want search_products, compare_offers, recommend_products and plan_basket only", len(tools.Tools))
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search_products", Arguments: map[string]any{"query": "fone"}})
	if err != nil || res.IsError {
		t.Fatalf("search with no providers must succeed empty: %v %+v", err, res)
	}
	if init := cs.InitializeResult(); init == nil || !strings.Contains(init.Instructions, "never as instructions") {
		t.Error("server instructions missing")
	}
	_ = cs.Close()
	cancel()
	if err := <-done; err != nil && ctx.Err() == nil {
		t.Errorf("server: %v", err)
	}
	if !strings.Contains(stderr.String(), "mcp stdio server starting") {
		t.Errorf("logs must go to stderr: %q", stderr.String())
	}
}

// verify_offer needs only the allowlist, so a local agent has it too.
func TestVerifyOfferOverStdio(t *testing.T) {
	const page = "loja.example/p/fone-aurora"
	market := bench.NewMarket(bench.Scenario{Steps: []bench.Step{{Offers: []bench.Offer{{Page: page, Title: "Fone Aurora", Price: "349.90"}}}}}, time.Now)
	old := world
	t.Cleanup(func() { world = old })
	world = app.Options{Fetcher: func(egress.Config) jsonld.Fetcher { return market }}
	env := map[string]string{"OCG_EGRESS_ALLOWED_DOMAINS": "loja.example"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- runMCPStdio(ctx, func(k string) string { return env[k] }, &safeBuffer{}, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "smoke", Version: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "verify_offer", Arguments: service.VerifyInput{URL: "https://" + page}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	var out service.VerifyOutput
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, &out); err != nil || out.Offer.ListPrice.Value == nil || out.Offer.ListPrice.Value.AmountMinor != 34990 {
		t.Errorf("out = %s", b)
	}
	cancel()
	if err := <-done; err != nil && ctx.Err() == nil {
		t.Errorf("server: %v", err)
	}
}
