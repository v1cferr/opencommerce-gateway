package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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
