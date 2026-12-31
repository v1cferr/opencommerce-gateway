package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/lomadee"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// TestBrazilianSearchCarriesProvenance is the V1C-139 acceptance check,
// offline: a pt-BR query through the public endpoint, the federated
// router and the real Lomadee client (against the documented response
// format) returns offers that each cite a source URL and a retrieval
// time, and that validate against the published v1 JSON Schema. A second,
// broken provider shows the answer degrades instead of failing.
func TestBrazilianSearchCarriesProvenance(t *testing.T) {
	fixture, err := os.ReadFile("../../internal/provider/lomadee/testdata/products.json")
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(fixture) }))
	defer upstream.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer down.Close()

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	reg := provider.NewRegistry()
	for _, p := range []provider.Provider{
		lomadee.New("k", lomadee.WithBaseURL(upstream.URL), lomadee.WithClock(func() time.Time { return now })),
		renamed{lomadee.New("k", lomadee.WithBaseURL(down.URL)), "lomadee-down"},
	} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	logger := slog.New(slog.DiscardHandler)
	router := federation.NewRouter(reg, provider.Region{Country: "BR", Locale: "pt-BR"}, logger)
	h := httpapi.NewRouter(logger, pingOK{}, &service.Service{Searcher: router})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/v1/search?q=fone+de+ouvido+bluetooth", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var res struct {
		Offers  []json.RawMessage         `json:"offers"`
		Sources []federation.SourceReport `json:"sources"`
		Partial bool                      `json:"partial"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Offers) == 0 || !res.Partial || len(res.Sources) != 2 {
		t.Fatalf("offers=%d partial=%v sources=%+v", len(res.Offers), res.Partial, res.Sources)
	}

	schema, err := api.CompileV1(api.Offer)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range res.Offers {
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(doc); err != nil {
			t.Errorf("offer violates the v1 schema: %v\n%s", err, raw)
		}
		var o struct {
			Evidence []struct {
				SourceURL   string    `json:"source_url"`
				RetrievedAt time.Time `json:"retrieved_at"`
			} `json:"evidence"`
		}
		if err := json.Unmarshal(raw, &o); err != nil {
			t.Fatal(err)
		}
		if len(o.Evidence) == 0 || o.Evidence[0].SourceURL == "" || o.Evidence[0].RetrievedAt.IsZero() {
			t.Errorf("offer without source URL or timestamp: %s", raw)
		}
	}
}

// The recommendation over the same providers: one pick with a confirmed
// price and stock, the rest to check, and the partial answer flagged.
func TestRecommendationEndToEnd(t *testing.T) {
	fixture, err := os.ReadFile("../../internal/provider/lomadee/testdata/products.json")
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(fixture) }))
	defer upstream.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer down.Close()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	reg := provider.NewRegistry()
	for _, p := range []provider.Provider{
		lomadee.New("k", lomadee.WithBaseURL(upstream.URL), lomadee.WithClock(func() time.Time { return now })),
		renamed{lomadee.New("k", lomadee.WithBaseURL(down.URL)), "lomadee-down"},
	} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	logger := slog.New(slog.DiscardHandler)
	router := federation.NewRouter(reg, provider.Region{Country: "BR", Locale: "pt-BR"}, logger)
	h := httpapi.NewRouter(logger, pingOK{}, &service.Service{Searcher: router, Now: func() time.Time { return now }})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/v1/recommend?q=fone+bluetooth", nil))
	var out service.RecommendOutput
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if out.Pick == nil || out.Pick.Price.AmountMinor != 34990 || out.Pick.Offer.Title == nil ||
		*out.Pick.Offer.Title.Value != "Fone de ouvido Bluetooth Exemplo" {
		t.Fatalf("pick = %+v", out.Pick)
	}
	// The white option is out of stock and the speaker is not what was
	// asked for: both are counted, not listed.
	if len(out.ToCheck) != 0 || out.Unavailable != 1 || out.OtherProducts != 1 || !slices.Contains(out.Caveats, service.CaveatPartial) {
		t.Errorf("to_check = %d, unavailable = %d, other_products = %d, caveats = %v", len(out.ToCheck), out.Unavailable, out.OtherProducts, out.Caveats)
	}
	if err := out.Pick.Offer.Validate(); err != nil {
		t.Error(err)
	}
}

type renamed struct {
	*lomadee.Client
	id string
}

func (r renamed) Info() provider.Info {
	i := r.Client.Info()
	i.ID = r.id
	return i
}

type pingOK struct{}

func (pingOK) Ping(_ context.Context) error { return nil }
