// Command mcp-client shows how an external agent talks to the gateway over
// MCP: it starts "gateway mcp" as a subprocess (stdio, no network), lists
// the tools and asks for the best options for one product, or for where to
// buy a whole list. Build the gateway first:
//
//	go build -o bin/gateway ./cmd/gateway
//	go run ./examples/mcp-client -gateway bin/gateway -q "thinkpad t480"
//	go run ./examples/mcp-client -gateway bin/gateway -basket examples/mcp-client/basket.json
//
// Without provider credentials the answer has no sources and no pick; see
// docs/DEVELOPMENT.md to enable providers. -json prints the raw result.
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
	maxPrice := flag.String("max-price", "", "optional budget in BRL, e.g. 2500.00")
	list := flag.String("basket", "", "plan the shopping list in this JSON file instead, see basket.json")
	raw := flag.Bool("json", false, "print the raw structured result")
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

	call := &mcp.CallToolParams{Name: "recommend_products"}
	if *list != "" {
		b, err := os.ReadFile(*list)
		if err != nil {
			log.Fatalf("basket: %v", err)
		}
		call = &mcp.CallToolParams{Name: "plan_basket", Arguments: json.RawMessage(b)}
	} else {
		args := map[string]any{"query": *query}
		if *maxPrice != "" {
			args["max_price"] = *maxPrice
		}
		call.Arguments = args
	}
	res, err := session.CallTool(ctx, call)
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
	if *raw {
		out, _ := json.MarshalIndent(res.StructuredContent, "", "  ")
		fmt.Println(string(out))
		return
	}
	b, _ := json.Marshal(res.StructuredContent)
	if *list != "" {
		var p plans
		if err := json.Unmarshal(b, &p); err != nil {
			log.Fatalf("decode: %v", err)
		}
		showPlans(p)
		return
	}
	var rec recommendation
	if err := json.Unmarshal(b, &rec); err != nil {
		log.Fatalf("decode: %v", err)
	}
	show(rec)
}

// recommendation is the part of recommend_products' result shown here.
type recommendation struct {
	Pick         *choice  `json:"pick"`
	Alternatives []choice `json:"alternatives"`
	ToCheck      []struct {
		Offer  offer  `json:"offer"`
		Reason string `json:"reason"`
	} `json:"to_check"`
	Caveats []string `json:"caveats"`
	Sources []struct {
		ProviderID string `json:"provider_id"`
		Outcome    string `json:"outcome"`
	} `json:"sources"`
}

type choice struct {
	Offer          offer  `json:"offer"`
	Price          money  `json:"price"`
	PriceKind      string `json:"price_kind"`
	OtherMerchants int    `json:"other_merchants"`
}

type offer struct {
	URL   string `json:"url"`
	Title *struct {
		Value string `json:"value"`
	} `json:"title"`
	Merchant struct {
		Name string `json:"name"`
	} `json:"merchant"`
}

type money struct {
	AmountMinor int64 `json:"amount_minor"`
}

func (m money) String() string {
	return fmt.Sprintf("R$ %d,%02d", m.AmountMinor/100, m.AmountMinor%100)
}

func (o offer) name() string {
	if o.Title != nil && o.Title.Value != "" {
		return o.Title.Value
	}
	return o.URL
}

// show prints offer text as plain data: it came from third parties.
func show(r recommendation) {
	for _, s := range r.Sources {
		fmt.Printf("source %s: %s\n", s.ProviderID, s.Outcome)
	}
	if r.Pick == nil {
		fmt.Println("\nNo recommendation: no offer has a confirmed price and stock.")
	} else {
		c := r.Pick
		fmt.Printf("\nPICK  %s (%s) at %s, %s price, %d other merchant(s)\n      %s\n",
			c.Offer.name(), c.Offer.Merchant.Name, c.Price, c.PriceKind, c.OtherMerchants, c.Offer.URL)
	}
	for i, c := range r.Alternatives {
		fmt.Printf("%2d.   %s (%s) at %s\n      %s\n", i+1, c.Offer.name(), c.Offer.Merchant.Name, c.Price, c.Offer.URL)
	}
	for _, t := range r.ToCheck {
		fmt.Printf("check %s (%s): %s\n", t.Offer.name(), t.Offer.Merchant.Name, t.Reason)
	}
	for _, c := range r.Caveats {
		fmt.Println("note:", c)
	}
}
