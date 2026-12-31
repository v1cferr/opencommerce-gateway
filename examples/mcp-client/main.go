// Command mcp-client shows how an external agent talks to the gateway over
// MCP: it starts "gateway mcp" as a subprocess (stdio, no network), lists
// the tools and runs one search. Build the gateway first:
//
//	go build -o bin/gateway ./cmd/gateway
//	go run ./examples/mcp-client -gateway bin/gateway -q "fone bluetooth"
//
// Without provider credentials the search succeeds with no sources; see
// docs/DEVELOPMENT.md to enable providers.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	gateway := flag.String("gateway", "bin/gateway", "path to the gateway binary")
	query := flag.String("q", "fone bluetooth", "search text")
	maxPrice := flag.String("max-price", "", "optional maximum price in BRL, e.g. 350.00")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, *gateway, "mcp") //nolint:gosec // G204: the operator names the binary.
	cmd.Env = os.Environ()                           // pass OCG_* provider settings through
	client := mcp.NewClient(&mcp.Implementation{Name: "example-agent", Version: "0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		log.Fatalf("list tools: %v", err)
	}
	for _, t := range tools.Tools {
		fmt.Printf("tool %-16s read-only=%v\n", t.Name, t.Annotations != nil && t.Annotations.ReadOnlyHint)
	}

	args := map[string]any{"query": *query}
	if *maxPrice != "" {
		args["max_price"] = *maxPrice
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "search_products", Arguments: args})
	if err != nil {
		log.Fatalf("call: %v", err)
	}
	if res.IsError {
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				log.Fatalf("tool error: %s", t.Text)
			}
		}
	}
	out, _ := json.MarshalIndent(res.StructuredContent, "", "  ")
	// An agent must read each field's status before repeating a value:
	// only "verified" and "corroborated" are confirmed.
	fmt.Println(string(out))
}
