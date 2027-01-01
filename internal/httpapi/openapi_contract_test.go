package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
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

// contract checks answers against what the REST contract says of their
// operation.
type contract struct {
	t     *testing.T
	paths map[string]map[string]struct {
		Responses map[string]map[string]any `json:"responses"`
	}
	schemas map[string]any
}

func newContract(t *testing.T) contract {
	t.Helper()
	c := contract{t: t}
	var spec struct {
		Paths      json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := errors.Join(json.Unmarshal(api.OpenAPIV1(), &spec), json.Unmarshal(spec.Paths, &c.paths)); err != nil {
		t.Fatal(err)
	}
	c.schemas = spec.Components.Schemas
	return c
}

// ask sends a request and checks the whole answer: the operation documents the
// status, and its schema accepts the body and knows every field in it.
func (c contract) ask(h http.Handler, want int, method, target, body string, headers ...string) map[string]any {
	c.t.Helper()
	req := httptest.NewRequest(method, "http://localhost"+target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	name := method + " " + target
	if rec.Code != want {
		c.t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body, want)
	}
	path, _, _ := strings.Cut(target, "?")
	if strings.HasPrefix(path, "/v1/watches/") {
		path = "/v1/watches/{id}"
	}
	answer, ok := c.paths[path][strings.ToLower(method)].Responses[strconv.Itoa(rec.Code)]
	if !ok {
		c.t.Errorf("%s: the contract does not say that it answers %d", name, rec.Code)
		return nil
	}
	component := "Error"
	if answer["$ref"] != "#/components/responses/Err" {
		b, _ := json.Marshal(answer)
		m := regexp.MustCompile(`#/components/schemas/(\w+)`).FindStringSubmatch(string(b))
		if m == nil {
			c.t.Fatalf("%s: the contract has no schema for %d", name, rec.Code)
		}
		component = m[1]
	}
	if err := honors(c.t, component, rec.Body.String()); err != nil {
		c.t.Errorf("%s: %s refuses the answer: %v\n%s", name, component, err, rec.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		c.t.Fatal(err)
	}
	for _, f := range c.unknown(c.schemas[component], out, "") {
		c.t.Errorf("%s: %s does not know the field %s", name, component, f)
	}
	return out
}

// unknown lists the fields of v that schema does not name. Validation lets
// them through, because most schemas leave room for more. Those of the commerce
// schema do not, so it stops there.
func (c contract) unknown(schema, v any, path string) (out []string) {
	s, _ := schema.(map[string]any)
	if ref, ok := s["$ref"].(string); ok {
		name, ok := strings.CutPrefix(ref, "#/components/schemas/")
		if !ok {
			return nil
		}
		return c.unknown(c.schemas[name], v, path)
	}
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			out = append(out, c.unknown(s["items"], x, path+"[]")...)
		}
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		for k, x := range v {
			sub, ok := props[k]
			if !ok {
				if sub, ok = s["additionalProperties"]; !ok {
					out = append(out, path+"."+k)
					continue
				}
			}
			out = append(out, c.unknown(sub, x, path+"."+k)...)
		}
	}
	return out
}

func brl(minor int64) commerce.Money {
	m, _ := commerce.New(minor, commerce.BRL)
	return m
}

// full is an offer that states everything there is a field for.
func full(variant string, price int64) commerce.Offer {
	o := searchOffer("lomadee", variant, price, commerce.StockInStock)
	title, mpn := commerce.Known(commerce.StatusVerified, "Fone Exemplo", "e1"), commerce.Known(commerce.StatusVerified, "AB01-04640100", "e1")
	condition, warranty := commerce.Known(commerce.StatusVerified, commerce.ConditionNew, "e1"), commerce.Known(commerce.StatusVerified, 12, "e1")
	o.Title, o.MPN, o.Condition, o.WarrantyMonths = &title, &mpn, &condition, &warranty
	o.PixPrice = commerce.Known(commerce.StatusVerified, brl(price-100), "e1")
	o.Installments = commerce.Known(commerce.StatusVerified, commerce.InstallmentPlan{Count: 10, Installment: brl(price / 10), Total: brl(price / 10 * 10), InterestFree: true}, "e1")
	o.Shipping = []commerce.ShippingQuote{{
		DestinationCEP: "01001000", Service: "Entrega", Cost: commerce.Known(commerce.StatusVerified, brl(1990), "e1"),
		DeliveryDays: commerce.Known(commerce.StatusVerified, commerce.DayRange{Min: 2, Max: 5}, "e1"),
	}}
	return o
}

// everyOffer has one of each kind that a search may find: whole, in dispute,
// old, with an estimated delivery, silent about it and the stock, from an
// address as long as they come, and with names that nobody can see.
func everyOffer() []commerce.Offer {
	disputed := full("gtin:7891234567888", 29990)
	disputed.ListPrice = commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
		{Value: brl(29990), Evidence: []string{"e1"}}, {Value: brl(19990), Evidence: []string{"e1"}},
	}}
	disputed.PixPrice = commerce.Unknown[commerce.Money]()
	old := full("lomadee:old", 25990)
	old.ObservedAt = old.ObservedAt.AddDate(0, 0, -30)
	old.Evidence[0].RetrievedAt = old.ObservedAt
	estimated := full("lomadee:estimated", 24990)
	estimated.Shipping[0].Cost.Status = commerce.StatusInferred
	silent := full("lomadee:silent", 23990)
	silent.Shipping, silent.Stock = nil, commerce.Unknown[commerce.StockState]()
	u := "https://loja.example/p/" + strings.Repeat("fone-", 380)
	long := full("url:"+u, 26990)
	long.ID, long.URL = "jsonld:"+u, u
	long.Evidence[0].SourceURL = u
	blank := full("lomadee:blank", 22990)
	nothing := commerce.Known(commerce.StatusVerified, "\u200b", "e1")
	blank.Title, blank.MPN, blank.Merchant.Name, blank.Shipping[0].Service = &nothing, &nothing, "\u200b", ""
	return []commerce.Offer{full("gtin:7891234567895", 34990), disputed, old, estimated, silent, long, blank}
}

// everySource is one report for each thing that may happen to a provider.
func everySource() (out []federation.SourceReport) {
	for _, o := range []federation.Outcome{
		federation.OutcomeOK, federation.OutcomePartial, federation.OutcomeTimeout, federation.OutcomeError, federation.OutcomeRateLimited, federation.OutcomeCircuitOpen,
	} {
		out = append(out, federation.SourceReport{ProviderID: "p-" + string(o), Outcome: o, Offers: 1, Duration: time.Second, Error: "why"})
	}
	return out
}

func TestSearchesHonorContract(t *testing.T) {
	c := newContract(t)
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{res: federation.Result{Offers: everyOffer(), Sources: everySource(), Partial: true}}))
	empty := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}))
	for path, filled := range map[string][]string{
		"/v1/search?q=fone": {"offers", "sources"},
		"/v1/search?q=fone&max_price=400.00&in_stock=true":                          {"offers", "sources", "assessments"},
		"/v1/compare?q=fone&gtin=7891234567895":                                     {"offers", "sources", "cheapest"},
		"/v1/recommend?q=fone":                                                      {"pick", "alternatives", "to_check", "caveats", "sources"},
		"/v1/recommend?q=fone&price_basis=delivered&cep=01001000&mpn=AB01-04640100": {"pick", "to_check", "caveats", "sources"},
	} {
		out := c.ask(h, http.StatusOK, http.MethodGet, path, "")
		for _, f := range filled {
			if v := out[f]; v == nil || len(jsonText(t, v)) < 4 { // "[]" and "{}" show nothing
				t.Errorf("%s: no %s to check", path, f)
			}
		}
		c.ask(empty, http.StatusOK, http.MethodGet, path, "")
	}
}

func jsonText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (m memStore) OfferHistory(ctx context.Context, id string, _ int) ([]service.PastOffer, error) {
	o, err := m.LatestOffer(ctx, id)
	if err != nil {
		return nil, err
	}
	return []service.PastOffer{{Offer: o, Since: o.ObservedAt.Add(-time.Hour)}}, nil
}

func TestOffersHonorContract(t *testing.T) {
	c := newContract(t)
	svc := svcFor(fakeSearch{})
	store := memStore{}
	svc.Store, svc.Verifier, svc.Quoter = store, stubVerifier{}, stubQuoter{}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svc)
	for _, o := range everyOffer() {
		store[o.ID] = o
		id := url.QueryEscape(o.ID)
		c.ask(h, http.StatusOK, http.MethodGet, "/v1/offers?id="+id, "")
		out := c.ask(h, http.StatusOK, http.MethodGet, "/v1/offers/history?id="+id, "")
		if points, _ := out["points"].([]any); len(points) != 1 {
			t.Errorf("%.40s: history = %v", o.ID, out)
		}
	}
	c.ask(h, http.StatusOK, http.MethodPost, "/v1/offers/verify", `{"url":"https://loja.example/p/1","cep":"01001-000"}`)
	c.ask(h, http.StatusOK, http.MethodPost, "/v1/shipping/quote", parcel)
}

// A watch is checked with everything that it can say about itself, and there is
// an alert of each kind.
func TestWatchesHonorContract(t *testing.T) {
	c := newContract(t)
	st := monitor.NewMemoryStore()
	svc := svcFor(fakeSearch{})
	svc.Monitor, svc.Verifier = st, stubVerifier{}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svc)
	c.ask(h, http.StatusOK, http.MethodGet, "/v1/watches", "")
	c.ask(h, http.StatusOK, http.MethodGet, "/v1/alerts", "")
	c.ask(h, http.StatusOK, http.MethodPost, "/v1/watches", `{"url":"https://loja.example/p/1"}`)
	c.ask(h, http.StatusOK, http.MethodPost, "/v1/watches", `{"query":"fone","mpn":"AB01-04640100","new_only":true,"target_price":"299.99","price_basis":"delivered","cep":"01001-000"}`)

	now, yes, price := time.Now().UTC(), true, brl(29990)
	due, err := st.Claim(t.Context(), now.Add(time.Minute), time.Hour, 2)
	if err != nil || len(due) != 2 {
		t.Fatalf("%v %v", due, err)
	}
	var alerts []monitor.Alert
	for _, k := range []monitor.AlertKind{monitor.AlertPriceDrop, monitor.AlertBelowTarget, monitor.AlertBackInStock, monitor.AlertItemBelowTarget} {
		alerts = append(alerts, monitor.Alert{WatchID: due[0].ID, Kind: k, OfferID: "lomadee:1", Price: &price, PreviousPrice: &price, ObservedAt: now, CreatedAt: now, DedupKey: string(k)})
	}
	alerts[2].Price, alerts[2].PreviousPrice = nil, nil // back, and the price is not confirmed
	for i, w := range due {
		w.LastRunAt, w.LastSuccessAt, w.LastConfirmedAt, w.Failures, w.LastError = &now, &now, &now, 1, "provider unavailable"
		w.Last = monitor.State{OfferID: "lomadee:1", Item: "gtin:07891234567895", Price: &price, Available: &yes}
		if err := st.Complete(t.Context(), w, alerts[:len(alerts)*(1-i)]); err != nil {
			t.Fatal(err)
		}
	}
	if out := c.ask(h, http.StatusOK, http.MethodGet, "/v1/watches", ""); len(out["watches"].([]any)) != 2 {
		t.Errorf("watches = %v", out)
	}
	if out := c.ask(h, http.StatusOK, http.MethodGet, "/v1/alerts?limit=10", ""); len(out["alerts"].([]any)) != 4 {
		t.Errorf("alerts = %v", out)
	}
	c.ask(h, http.StatusOK, http.MethodDelete, "/v1/watches/1", "")
}

// brokenStore is a database that fails.
type brokenStore struct{ memStore }

func (brokenStore) LatestOffer(context.Context, string) (commerce.Offer, error) {
	return commerce.Offer{}, errors.New("postgres: connection refused")
}

// Every operation answers an error that its contract has, in the same form.
func TestErrorsHonorContract(t *testing.T) {
	c := newContract(t)
	logger := slog.New(slog.DiscardHandler)
	bare := NewRouter(logger, fakePinger{}, svcFor(fakeSearch{}))
	svc := svcFor(fakeSearch{})
	svc.Store, svc.Monitor, svc.MaxWatches, svc.Verifier, svc.Quoter = memStore{}, monitor.NewMemoryStore(), 1, stubVerifier{}, stubQuoter{}
	h := NewRouter(logger, fakePinger{}, svc)
	locked := NewRouter(logger, fakePinger{}, svc, WithAPIToken(strings.Repeat("t", 32)))

	type request struct{ method, target, body string }
	good := []request{
		{http.MethodGet, "/v1/search?q=fone", ""}, {http.MethodGet, "/v1/compare?q=fone&gtin=7891234567895", ""}, {http.MethodGet, "/v1/recommend?q=fone", ""},
		{http.MethodPost, "/v1/baskets/plan", `{"needs":[{"name":"leite","query":"leite","amount":"1 l"}]}`},
		{http.MethodGet, "/v1/offers?id=x", ""}, {http.MethodGet, "/v1/offers/history?id=x", ""},
		{http.MethodPost, "/v1/offers/verify", `{"url":"https://loja.example/p/1"}`}, {http.MethodPost, "/v1/shipping/quote", parcel},
		{http.MethodPost, "/v1/watches", `{"query":"fone"}`}, {http.MethodGet, "/v1/watches", ""}, {http.MethodDelete, "/v1/watches/1", ""}, {http.MethodGet, "/v1/alerts", ""},
	}
	served := 0
	for path, ops := range c.paths {
		if strings.HasPrefix(path, "/v1/") {
			served += len(ops)
		}
	}
	if len(good) != served {
		t.Errorf("%d operations are tried, and the contract has %d", len(good), served)
	}
	for _, r := range good {
		c.ask(locked, http.StatusUnauthorized, r.method, r.target, r.body)
		c.ask(h, http.StatusForbidden, r.method, r.target, r.body, "Sec-Fetch-Site", "cross-site")
		if r.method == http.MethodPost {
			c.ask(h, http.StatusUnsupportedMediaType, r.method, r.target, r.body, "Content-Type", "text/plain")
			c.ask(h, http.StatusBadRequest, r.method, r.target, `{"unknown":1}`)
		}
	}
	for _, r := range good[4:] { // those that need to be configured
		c.ask(bare, http.StatusNotImplemented, r.method, r.target, r.body)
	}
	for _, target := range []string{
		"/v1/search", "/v1/search?q=x&limit=0", "/v1/compare?q=x", "/v1/recommend?q=x&alternatives=21", "/v1/offers", "/v1/offers/history?id=x&limit=201",
		"/v1/alerts?after=-1", "/v1/alerts?limit=101",
	} {
		c.ask(h, http.StatusBadRequest, http.MethodGet, target, "")
	}
	c.ask(h, http.StatusBadRequest, http.MethodDelete, "/v1/watches/x", "")
	c.ask(h, http.StatusNotFound, http.MethodDelete, "/v1/watches/9", "")
	c.ask(h, http.StatusNotFound, http.MethodGet, "/v1/offers?id=x", "")
	c.ask(h, http.StatusNotFound, http.MethodGet, "/v1/offers/history?id=x", "")
	c.ask(h, http.StatusOK, http.MethodPost, "/v1/watches", `{"query":"fone"}`)
	c.ask(h, http.StatusConflict, http.MethodPost, "/v1/watches", `{"query":"outro"}`)
	svc.Store = brokenStore{}
	c.ask(h, http.StatusInternalServerError, http.MethodGet, "/v1/offers?id=x", "")

	// What the other side may do, which both of these have to pass on.
	for err, code := range map[error]int{
		provider.ErrNotFound: http.StatusNotFound, provider.ErrRateLimited: http.StatusTooManyRequests, provider.ErrUnavailable: http.StatusBadGateway,
		context.DeadlineExceeded: http.StatusBadGateway, egress.ErrBlocked: http.StatusUnprocessableEntity, errors.New("unexpected"): http.StatusInternalServerError,
	} {
		svc.Verifier, svc.Quoter = stubVerifier{err}, stubQuoter{err}
		for _, r := range good[6:8] {
			out := c.ask(h, code, r.method, r.target, r.body)
			if strings.Contains(jsonText(t, out), "unexpected") {
				t.Errorf("an internal error is shown: %v", out)
			}
		}
	}
}
