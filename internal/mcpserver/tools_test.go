package mcpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/melhorenvio"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

const pageURL = "https://loja.example/p/fone-exemplo"

// onePage is a store with one product page and no robots.txt.
type onePage []byte

func (p onePage) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	u, err := url.Parse(raw)
	r := egress.Response{URL: u, StatusCode: http.StatusNotFound, FetchedAt: now}
	if raw == pageURL {
		r.StatusCode, r.Body = http.StatusOK, p
	}
	return r, err
}

func fixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile("../provider/" + path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// whole is a service with every capability, read through the real adapters.
// Only the store, the carriers and the database are invented.
func whole(t *testing.T) *service.Service {
	t.Helper()
	carriers := fixture(t, "melhorenvio/testdata/calculate.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(carriers) }))
	t.Cleanup(srv.Close)
	svc := newService()
	svc.Verifier = jsonld.New(onePage(fixture(t, "jsonld/testdata/product-page.html")))
	svc.Quoter = melhorenvio.New(srv.URL, "test-token", "ocg-test (ops@example.invalid)")
	svc.Store, svc.Monitor = memStore{}, monitor.NewMemoryStore()
	return svc
}

// overHTTP connects to the streamable HTTP transport of svc.
func overHTTP(t *testing.T, svc *service.Service) *mcp.ClientSession {
	t.Helper()
	srv := httptest.NewServer(HTTPHandler(New(svc, "test"), slog.New(slog.DiscardHandler)))
	t.Cleanup(srv.Close)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "smoke", Version: "test"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// call runs a tool that must succeed, and decodes its answer into out.
func call(t *testing.T, cs *mcp.ClientSession, tool string, in, out any) (structured any) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: in})
	if err != nil || res.IsError {
		t.Fatalf("%s: %v %+v", tool, err, res)
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
	return res.StructuredContent
}

func TestVerifyOfferOverHTTP(t *testing.T) {
	var out service.VerifyOutput
	call(t, overHTTP(t, whole(t)), "verify_offer", service.VerifyInput{URL: pageURL}, &out)
	p := out.Offer.ListPrice
	if p.Status != commerce.StatusVerified || p.Value.AmountMinor != 34990 || out.Offer.URL != pageURL || out.Notice == "" {
		t.Errorf("out = %+v", out)
	}
	if len(out.Offer.Evidence) != 1 || out.Offer.Evidence[0].SourceURL != pageURL {
		t.Errorf("evidence lost over MCP: %+v", out.Offer.Evidence)
	}
}

var parcel = service.QuoteInput{OriginCEP: "01001000", DestinationCEP: "20040-002", WidthCM: 15, HeightCM: 10, LengthCM: 20, WeightGrams: 400, DeclaredValue: "349.90"}

func TestQuoteShippingOverHTTP(t *testing.T) {
	var out service.QuoteOutput
	call(t, overHTTP(t, whole(t)), "quote_shipping", parcel, &out)
	if len(out.Quotes) != 2 || out.Quotes[0].Service != "Correios PAC" || out.Quotes[0].Cost.Value.AmountMinor != 3510 || out.Notice == "" {
		t.Fatalf("out = %+v", out)
	}
	// What a shipper would pay is never the store's own freight.
	if q := out.Quotes[0]; q.Cost.Status != commerce.StatusInferred || q.DestinationCEP != "20040002" || out.Evidence[0].ProviderID != melhorenvio.ID {
		t.Errorf("quote = %+v, evidence = %+v", q, out.Evidence)
	}
}

// Every tool answers with what the REST contract says of the same operation.
func TestEveryToolHonorsContract(t *testing.T) {
	cs := overHTTP(t, whole(t))
	basket, err := os.ReadFile("../../examples/mcp-client/basket.json")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tc := range []struct {
		tool, component string
		in              any
	}{ // in this order: the last ones need what the first ones found
		{"search_products", "SearchOutput", service.SearchInput{Query: "fone", MaxPrice: "400.00"}},
		{"compare_offers", "CompareOutput", service.CompareInput{Query: "fone", GTIN: "7891234567895"}},
		{"recommend_products", "RecommendOutput", service.RecommendInput{Query: "fone"}},
		{"plan_basket", "BasketOutput", json.RawMessage(basket)},
		{"verify_offer", "VerifyOutput", service.VerifyInput{URL: pageURL, CEP: "01001-000"}},
		{"quote_shipping", "QuoteOutput", parcel},
		{"get_offer", "GetOfferOutput", service.GetOfferInput{ID: "jsonld:" + pageURL}},
		{"price_history", "PriceHistoryOutput", service.PriceHistoryInput{ID: "jsonld:" + pageURL}},
		{"watch_product", "WatchOutput", service.WatchInput{URL: pageURL, TargetPrice: "300.00"}},
		{"list_watches", "ListWatchesOutput", service.ListWatchesInput{}},
		{"list_alerts", "ListAlertsOutput", service.ListAlertsInput{}},
		{"unwatch", "UnwatchOutput", service.UnwatchInput{ID: 1}},
	} {
		seen[tc.tool] = true
		contract, err := api.CompileOpenAPIV1(tc.component)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := contract.Validate(call(t, cs, tc.tool, tc.in, &out)); err != nil {
			t.Errorf("%s: %s refuses the answer: %v\n%v", tc.tool, tc.component, err, out)
		}
	}
	for name := range effects {
		if !seen[name] {
			t.Errorf("%s is not checked", name)
		}
	}
}
