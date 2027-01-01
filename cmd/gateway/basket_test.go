package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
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

// planInMarket asks "gateway mcp" for a plan, as an agent would. Only the
// market is invented: its list and its pages are read like those of any store.
func planInMarket(t *testing.T, offers []bench.Offer, list any) service.BasketOutput {
	t.Helper()
	s := bench.Scenario{Steps: []bench.Step{{Offers: offers}}}
	market := bench.NewMarket(s, time.Now)
	old := world
	t.Cleanup(func() { world = old })
	world = app.Options{Fetcher: func(egress.Config) jsonld.Fetcher { return market }, Gap: time.Millisecond}
	env := map[string]string{
		"OCG_DISCOVERY_DIR": t.TempDir(), "OCG_EGRESS_ALLOWED_DOMAINS": strings.Join(s.Hosts(), ","), "OCG_DISCOVERY_STORES": strings.Join(s.Hosts(), ","),
	}
	ctx, cancel := context.WithCancel(t.Context())
	ct, st := mcp.NewInMemoryTransports()
	var logs safeBuffer
	done := make(chan error, 1)
	go func() { done <- runMCPStdio(ctx, func(k string) string { return env[k] }, &logs, st) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil && ctx.Err() == nil {
			t.Errorf("server: %v", err)
		}
	})
	waitFor(t, "the market's list", &logs, func() bool { return strings.Contains(logs.String(), `"msg":"store list refreshed"`) })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "plan_basket", Arguments: list})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	var out service.BasketOutput
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAnAgentPlansTheExample(t *testing.T) {
	list, err := os.ReadFile("../../examples/mcp-client/basket.json")
	if err != nil {
		t.Fatal(err)
	}
	out := planInMarket(t, []bench.Offer{
		{Page: "mercado.example/p/leite-condensado-aurora-395g", Title: "Leite Condensado Aurora 395g", Price: "7.90"},
		{Page: "mercado.example/p/creme-de-leite-aurora-caixinha-200g", Title: "Creme de Leite Aurora Caixinha 200g", Price: "3.50"},
		{Page: "mercado.example/p/suco-concentrado-de-maracuja-vale-500ml", Title: "Suco Concentrado de Maracujá Vale 500ml", Price: "12.90"},
	}, json.RawMessage(list))
	if out.Best != nil || len(out.Markets) != 1 || out.Markets[0].Total != nil || !slices.Equal(out.Markets[0].Missing, []int{1}) || out.Markets[0].Orders[0].Items.AmountMinor != 2080 {
		t.Errorf("%+v, %+v", out.Best, out.Markets)
	}
	if len(out.ToApprove) != 1 || !slices.Contains(out.Caveats, service.CaveatTerms) || len(out.Incomplete) > 0 {
		t.Errorf("%+v, %q, %q", out.ToApprove, out.Caveats, out.Incomplete)
	}
}

// A list asks a store for many things in a row. Looking through its list of
// pages costs the store nothing, so nothing on it is refused for that.
func TestALongListIsSearchedWhole(t *testing.T) {
	var offers []bench.Offer
	var in service.BasketInput
	for _, name := range strings.Fields("arroz feijao cafe sal oleo farinha macarrao aveia milho ervilha lentilha canela vinagre mostarda") {
		offers = append(offers, bench.Offer{Page: "mercado.example/p/" + name + "-aurora-pacote-500g", Title: fmt.Sprintf("%s Aurora Pacote 500g", name), Price: "5.00"})
		in.Needs = append(in.Needs, service.BasketNeed{Name: name, BasketWant: service.BasketWant{Query: name, Packaging: "pacote", Amount: "500 g"}})
	}
	out := planInMarket(t, offers, in)
	if len(out.Incomplete) > 0 || len(out.Markets) != 1 || len(out.Markets[0].Missing) > 0 {
		t.Errorf("incomplete %q, sources %+v, markets %+v", out.Incomplete, out.Sources, out.Markets)
	}
}
