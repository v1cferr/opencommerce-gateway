package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

type openapiDoc struct {
	OpenAPI    string                               `json:"openapi"`
	Paths      map[string]map[string]map[string]any `json:"paths"`
	Components struct {
		Schemas map[string]struct {
			Required []string `json:"required"`
		} `json:"schemas"`
	} `json:"components"`
}

func loadSpec(t *testing.T) openapiDoc {
	t.Helper()
	var d openapiDoc
	if err := json.Unmarshal(api.OpenAPIV1(), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// Every served route is documented and every documented route is served.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	spec := loadSpec(t)
	if spec.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %s", spec.OpenAPI)
	}
	var documented []string
	for path, ops := range spec.Paths {
		for method := range ops {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}),
		WithMCP(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	var served []string
	err := chi.Walk(h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if route == "/mcp" && method != http.MethodPost {
			return nil // the MCP handler is mounted for all methods; POST is the documented one
		}
		served = append(served, method+" "+route)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(documented)
	slices.Sort(served)
	if !slices.Equal(documented, served) {
		t.Fatalf("routes differ:\n documented %v\n served     %v", documented, served)
	}
}

// Every reference into the commerce schema names an existing definition.
func TestOpenAPIReferencesResolve(t *testing.T) {
	raw, err := api.CommerceV1()
	if err != nil {
		t.Fatal(err)
	}
	var commerceSchema struct {
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &commerceSchema); err != nil {
		t.Fatal(err)
	}
	spec := loadSpec(t)
	refs := regexp.MustCompile(`"\$ref":\s*"([^"]+)"`).FindAllStringSubmatch(string(api.OpenAPIV1()), -1)
	if len(refs) == 0 {
		t.Fatal("no references found")
	}
	for _, m := range refs {
		ref := m[1]
		switch {
		case strings.HasPrefix(ref, "../schemas/v1/commerce.schema.json#/$defs/"):
			if _, ok := commerceSchema.Defs[strings.TrimPrefix(ref, "../schemas/v1/commerce.schema.json#/$defs/")]; !ok {
				t.Errorf("dangling reference %s", ref)
			}
		case strings.HasPrefix(ref, "#/components/schemas/"):
			if _, ok := spec.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]; !ok {
				t.Errorf("dangling reference %s", ref)
			}
		case ref == "#/components/responses/Err":
		default:
			t.Errorf("unexpected reference %s", ref)
		}
	}
}

// Real responses carry every property the contract marks required, and
// their offers validate against the v1 commerce schema.
func TestResponsesHonorContract(t *testing.T) {
	spec := loadSpec(t)
	offer := searchOffer("lomadee", "gtin:7891234567895", 34990, commerce.StockInStock)
	title := commerce.Known(commerce.StatusVerified, "Fone Exemplo", "e1")
	offer.Title = &title
	svc := &service.Service{Searcher: fakeSearch{res: federation.Result{Offers: []commerce.Offer{offer}}}, Verifier: stubVerifier{}, Store: memStore{offer.ID: offer}}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svc)
	offerSchema, err := api.CompileV1(api.Offer)
	if err != nil {
		t.Fatal(err)
	}
	for schema, call := range map[string]func() string{
		"SearchOutput":    func() string { _, b := getRaw(h, "/v1/search?q=fone&max_price=400.00"); return b },
		"CompareOutput":   func() string { _, b := getRaw(h, "/v1/compare?q=fone&gtin=7891234567895"); return b },
		"VerifyOutput":    func() string { _, b := post(h, "/v1/offers/verify", `{"url":"https://loja.example/p/1"}`); return b },
		"RecommendOutput": func() string { _, b := getRaw(h, "/v1/recommend?q=fone&max_price=400.00"); return b },
		"GetOfferOutput": func() string {
			_, b := getRaw(h, "/v1/offers?id="+url.QueryEscape(offer.ID))
			return b
		},
	} {
		var body map[string]any
		if err := json.Unmarshal([]byte(call()), &body); err != nil {
			t.Fatal(err)
		}
		for _, field := range spec.Components.Schemas[schema].Required {
			if _, ok := body[field]; !ok {
				t.Errorf("%s: required %q missing in %v", schema, field, body)
			}
		}
		var offers []any
		if o, ok := body["offer"]; ok {
			offers = append(offers, o)
		}
		if p, ok := body["pick"].(map[string]any); ok {
			offers = append(offers, p["offer"])
		}
		if os, ok := body["offers"].([]any); ok {
			offers = append(offers, os...)
		}
		if len(offers) == 0 {
			t.Errorf("%s: no offers to check", schema)
		}
		for _, o := range offers {
			if err := offerSchema.Validate(o); err != nil {
				t.Errorf("%s: offer violates the v1 schema: %v", schema, err)
			}
		}
	}
}
