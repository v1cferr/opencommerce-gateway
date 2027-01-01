package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func get(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, status) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil))
	var body status
	if rec.Code != http.StatusNotFound {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: body %q is not JSON: %v", path, rec.Body, err)
		}
	}
	return rec, body
}

func TestHealthz(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{err: errors.New("db down")}, svcFor(fakeSearch{}))
	rec, body := get(t, h, "/healthz")
	// Liveness must not depend on the database.
	if rec.Code != http.StatusOK || body.Status != "ok" {
		t.Fatalf("got %d %+v", rec.Code, body)
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestReadyz(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		rec, body := get(t, NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{})), "/readyz")
		if rec.Code != http.StatusOK || body.Checks["database"] != "up" {
			t.Fatalf("got %d %+v", rec.Code, body)
		}
	})
	t.Run("database down", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		cause := errors.New("dial tcp db.internal:5432: connection refused")
		rec, body := get(t, NewRouter(logger, fakePinger{err: cause}, svcFor(fakeSearch{})), "/readyz")
		if rec.Code != http.StatusServiceUnavailable || body.Checks["database"] != "down" {
			t.Fatalf("got %d %+v", rec.Code, body)
		}
		if strings.Contains(rec.Body.String(), "db.internal") {
			t.Error("response leaks the internal error")
		}
		if !strings.Contains(logs.String(), "db.internal") {
			t.Error("the cause should be logged for operators")
		}
	})
}

func TestUnknownRoute(t *testing.T) {
	rec, _ := get(t, NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{})), "/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestRequestLogOmitsQuery(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewRouter(logger, fakePinger{}, svcFor(fakeSearch{}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://localhost/healthz?token=abc123&cep=01001000", nil))
	if !strings.Contains(logs.String(), `"path":"/healthz"`) {
		t.Fatalf("request not logged: %s", logs.String())
	}
	if strings.Contains(logs.String(), "abc123") || strings.Contains(logs.String(), "01001000") {
		t.Fatalf("query string leaked into logs: %s", logs.String())
	}
}

func TestBodyLimit(t *testing.T) {
	var read error
	h := limitBody(8)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, read = io.ReadAll(r.Body)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "http://localhost/", strings.NewReader("more than eight bytes")))
	var tooLarge *http.MaxBytesError
	if !errors.As(read, &tooLarge) {
		t.Fatalf("got %v, want MaxBytesError", read)
	}
}

func svcFor(f fakeSearch) *service.Service { return &service.Service{Searcher: f} }

type fakeSearch struct {
	got *provider.SearchQuery
	res federation.Result
	err error
}

func (f fakeSearch) Search(_ context.Context, q provider.SearchQuery) (federation.Result, error) {
	if f.got != nil {
		*f.got = q
	}
	return f.res, f.err
}

func TestSearchEndpoint(t *testing.T) {
	var got provider.SearchQuery
	res := federation.Result{
		Sources: []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeTimeout}},
		Partial: true,
	}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{got: &got, res: res}))

	rec, body := getRaw(h, "/v1/search?q=fone+bluetooth&cep=01001-000&limit=5")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
	if got.Text != "fone bluetooth" || got.CEP != "01001000" || got.Limit != 5 {
		t.Errorf("query passed as %+v", got)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if offers, ok := out["offers"].([]any); !ok || len(offers) != 0 || out["partial"] != true {
		t.Errorf("body = %s (offers must be [], not null)", body)
	}

	for _, bad := range []string{
		"/v1/search", "/v1/search?q=%20%20", "/v1/search?q=" + strings.Repeat("a", 201),
		"/v1/search?q=x&cep=123", "/v1/search?q=x&limit=0", "/v1/search?q=x&limit=abc",
		"/v1/search?q=x&max_price=12,50", "/v1/search?q=x&max_price=0", "/v1/search?q=x&in_stock=sim",
		"/v1/search?q=x&gtin=7891234567890",
	} {
		if rec, _ := getRaw(h, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad, rec.Code)
		}
	}
	failing := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{err: errors.New("bad")}))
	if rec, _ := getRaw(failing, "/v1/search?q=x"); rec.Code != http.StatusBadRequest {
		t.Errorf("router error: status %d", rec.Code)
	}
}

func TestSearchQueryIsNotLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewRouter(logger, fakePinger{}, svcFor(fakeSearch{}))
	getRaw(h, "/v1/search?q=segredo&cep=01001000")
	if strings.Contains(buf.String(), "01001000") || strings.Contains(buf.String(), "segredo") {
		t.Fatalf("query string leaked into logs: %s", buf.String())
	}
}

func getRaw(h http.Handler, path string) (*httptest.ResponseRecorder, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil))
	return rec, rec.Body.String()
}

func searchOffer(provider, variant string, priceMinor int64, stock commerce.StockState) commerce.Offer {
	at := time.Now().UTC()
	m, _ := commerce.New(priceMinor, commerce.BRL)
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion, ID: provider + ":" + variant, VariantID: variant,
		Merchant: commerce.Merchant{ID: "loja.example", Name: "Loja", Domain: "loja.example"},
		URL:      "https://loja.example/p/" + variant, ObservedAt: at,
		ListPrice:    commerce.Known(commerce.StatusVerified, m, "e1"),
		PixPrice:     commerce.Unknown[commerce.Money](),
		Installments: commerce.Unknown[commerce.InstallmentPlan](),
		Stock:        commerce.Known(commerce.StatusVerified, stock, "e1"),
		Evidence:     []commerce.Evidence{{ID: "e1", ProviderID: provider, SourceURL: "https://loja.example/p/" + variant, RetrievedAt: at, Method: commerce.MethodOfficialAPI}},
	}
}

func TestSearchMergesAndAppliesConstraints(t *testing.T) {
	res := federation.Result{Offers: []commerce.Offer{
		searchOffer("lomadee", "gtin:7891234567895", 34990, commerce.StockInStock),
		searchOffer("jsonld-verifier", "gtin:7891234567895", 34990, commerce.StockInStock),
		searchOffer("lomadee", "gtin:7891234567888", 39990, commerce.StockInStock),
		searchOffer("lomadee", "lomadee:opt-9", 19990, commerce.StockOutOfStock),
	}}
	res.Offers[3].Stock = commerce.Unknown[commerce.StockState]()
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{res: res}))

	_, body := getRaw(h, "/v1/search?q=fone&max_price=350.00&in_stock=true")
	var out struct {
		Offers      []commerce.Offer              `json:"offers"`
		Assessments map[string]resolve.Assessment `json:"assessments"`
		Rejected    int                           `json:"rejected_by_constraints"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Offers) != 2 || out.Rejected != 1 {
		t.Fatalf("offers=%d rejected=%d body=%s", len(out.Offers), out.Rejected, body)
	}
	merged := out.Offers[0]
	if merged.ListPrice.Status != commerce.StatusCorroborated || out.Assessments[merged.ID].Verdict != resolve.Match {
		t.Errorf("merged = %+v, assessment %+v", merged.ListPrice, out.Assessments[merged.ID])
	}
	if out.Assessments[out.Offers[1].ID].Verdict != resolve.Unverified {
		t.Errorf("unknown stock must be unverified: %+v", out.Assessments)
	}

	_, body = getRaw(h, "/v1/search?q=fone")
	if strings.Contains(body, "assessments") || !strings.Contains(body, `"rejected_by_constraints":0`) {
		t.Errorf("unconstrained search: %s", body)
	}
}

type stubVerifier struct{ err error }

func (stubVerifier) Info() provider.Info { return provider.Info{ID: "jsonld-verifier"} }
func (s stubVerifier) LookupOffer(context.Context, provider.OfferRef) (commerce.Offer, error) {
	return searchOffer("jsonld-verifier", "gtin:7891234567895", 100, commerce.StockInStock), s.err
}

// stubQuoter answers as the carriers do: with estimates.
type stubQuoter struct{ err error }

func (stubQuoter) Info() provider.Info { return provider.Info{ID: "melhorenvio"} }
func (s stubQuoter) QuoteShipping(_ context.Context, r provider.ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	if s.err != nil {
		return nil, nil, s.err
	}
	cost, _ := commerce.New(3510, commerce.BRL)
	return []commerce.ShippingQuote{{
		DestinationCEP: r.Destination, Service: "Correios PAC", Cost: commerce.Known(commerce.StatusInferred, cost, "ev"),
		DeliveryDays: commerce.Known(commerce.StatusInferred, commerce.DayRange{Min: 6, Max: 7}, "ev"),
	}}, []commerce.Evidence{{
		ID: "ev", ProviderID: "melhorenvio", SourceURL: "https://sandbox.melhorenvio.com.br/api/v2/me/shipment/calculate",
		RetrievedAt: time.Now().UTC(), Method: commerce.MethodOfficialAPI,
	}}, nil
}

const parcel = `{"origin_cep":"01001000","destination_cep":"20040-002","width_cm":15,"height_cm":10,"length_cm":20,"weight_grams":400,"declared_value":"349.90"}`

func post(h http.Handler, path, body string) (*httptest.ResponseRecorder, string) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://localhost"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	h.ServeHTTP(rec, req)
	return rec, rec.Body.String()
}

func TestVerifyAndQuoteEndpoints(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	disabled := NewRouter(logger, fakePinger{}, svcFor(fakeSearch{}))
	if rec, body := post(disabled, "/v1/offers/verify", `{"url":"https://loja.example/p/1"}`); rec.Code != http.StatusNotImplemented || !strings.Contains(body, "OCG_EGRESS_ALLOWED_DOMAINS") {
		t.Errorf("disabled verify: %d %s", rec.Code, body)
	}
	if rec, _ := post(disabled, "/v1/shipping/quote", `{}`); rec.Code != http.StatusNotImplemented {
		t.Errorf("disabled quote: %d", rec.Code)
	}

	svc := &service.Service{Searcher: fakeSearch{}, Verifier: stubVerifier{}}
	h := NewRouter(logger, fakePinger{}, svc)
	if rec, body := post(h, "/v1/offers/verify", `{"url":"https://loja.example/p/1"}`); rec.Code != http.StatusOK || !strings.Contains(body, `"notice"`) {
		t.Errorf("verify: %d %s", rec.Code, body)
	}
	svc.Quoter = stubQuoter{}
	rec, body := post(h, "/v1/shipping/quote", parcel)
	var quoted service.QuoteOutput
	if err := json.Unmarshal([]byte(body), &quoted); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("quote: %d %s", rec.Code, body)
	}
	if len(quoted.Quotes) != 1 || quoted.Quotes[0].Cost.Status != commerce.StatusInferred || quoted.Quotes[0].DestinationCEP != "20040002" || len(quoted.Evidence) != 1 {
		t.Errorf("quote: %s", body)
	}
	for body, code := range map[string]int{
		`{"url":"https://loja.example/p/1","extra":1}`: http.StatusBadRequest, // unknown field
		`not json`:                          http.StatusBadRequest,
		`{"url":"http://loja.example/p/1"}`: http.StatusBadRequest,
	} {
		if rec, _ := post(h, "/v1/offers/verify", body); rec.Code != code {
			t.Errorf("%s: %d, want %d", body, rec.Code, code)
		}
	}
}

func TestErrorStatus(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{
		{provider.ErrNotFound, 404}, {provider.ErrRateLimited, 429}, {provider.ErrUnavailable, 502},
		{context.DeadlineExceeded, 502}, {errors.New("boom: secret detail"), 500},
	} {
		code, msg := ErrorStatus(tc.err)
		if code != tc.code {
			t.Errorf("%v: %d, want %d", tc.err, code, tc.code)
		}
		if strings.Contains(msg, "secret detail") {
			t.Errorf("internal error text leaked: %q", msg)
		}
	}
}

func TestCompareEndpoint(t *testing.T) {
	res := federation.Result{Offers: []commerce.Offer{
		searchOffer("lomadee", "gtin:7891234567895", 39990, commerce.StockInStock),
	}}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{res: res}))
	if rec, body := getRaw(h, "/v1/compare?q=fone&gtin=7891234567895"); rec.Code != http.StatusOK || !strings.Contains(body, `"cheapest"`) {
		t.Errorf("compare: %d %s", rec.Code, body)
	}
	if rec, _ := getRaw(h, "/v1/compare?q=fone"); rec.Code != http.StatusBadRequest {
		t.Errorf("compare without gtin: %d", rec.Code)
	}
}

func TestAPIToken(t *testing.T) {
	token := strings.Repeat("t", 32)
	mcpHit := false
	mcpStub := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { mcpHit = true })
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}), WithAPIToken(token), WithMCP(mcpStub))

	for _, auth := range []string{"", "Bearer wrong", "Bearer " + token + "x", token} {
		for _, path := range []string{"/v1/search?q=x", "/mcp"} {
			req := httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil)
			if auth != "" {
				req.Header.Set("Authorization", auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
				t.Errorf("%s with %q: %d", path, auth, rec.Code)
			}
		}
	}
	if mcpHit {
		t.Fatal("MCP reached without a token")
	}
	req := httptest.NewRequest(http.MethodGet, "http://localhost/v1/search?q=x", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("valid token: %d", rec.Code)
	}
	if rec, _ := getRaw(h, "/healthz"); rec.Code != http.StatusOK {
		t.Error("health probe must stay open")
	}
}

type memStore map[string]commerce.Offer

func (m memStore) RecordOffers(_ context.Context, os []commerce.Offer) error {
	for _, o := range os {
		m[o.ID] = o
	}
	return nil
}

func (m memStore) LatestOffer(_ context.Context, id string) (commerce.Offer, error) {
	if o, ok := m[id]; ok {
		return o, nil
	}
	return commerce.Offer{}, provider.ErrNotFound
}

func TestGetOfferEndpoint(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}))
	if rec, _ := getRaw(h, "/v1/offers?id=x"); rec.Code != http.StatusNotImplemented {
		t.Errorf("without a database: %d", rec.Code)
	}
	o := searchOffer("jsonld", "url:https://loja.example/p/1?a=b", 100, commerce.StockInStock)
	svc := svcFor(fakeSearch{})
	svc.Store = memStore{o.ID: o}
	h = NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svc)
	for path, want := range map[string]int{
		"/v1/offers?id=" + url.QueryEscape(o.ID): http.StatusOK,
		"/v1/offers?id=jsonld:nope":              http.StatusNotFound,
		"/v1/offers":                             http.StatusBadRequest,
	} {
		if rec, body := getRaw(h, path); rec.Code != want {
			t.Errorf("%s: %d %s", path, rec.Code, body)
		}
	}
}

func TestRecommendEndpoint(t *testing.T) {
	res := federation.Result{Offers: []commerce.Offer{
		searchOffer("lomadee", "gtin:7891234567895", 219900, commerce.StockInStock),
		searchOffer("lomadee", "gtin:7891234567888", 209900, commerce.StockOutOfStock),
	}}
	title := commerce.Known(commerce.StatusVerified, "ThinkPad T480", "e1")
	for i := range res.Offers {
		res.Offers[i].Title = &title
	}
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{res: res}))
	rec, body := getRaw(h, "/v1/recommend?q=thinkpad+t480&alternatives=3")
	var out service.RecommendOutput
	if err := json.Unmarshal([]byte(body), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, body)
	}
	// The cheaper offer is out of stock: it is only counted.
	if out.Pick == nil || out.Pick.Price.AmountMinor != 219900 || len(out.ToCheck) != 0 || out.Unavailable != 1 {
		t.Errorf("out = %s", body)
	}
	for _, q := range []string{"/v1/recommend?q=t480&alternatives=0", "/v1/recommend?q=t480&alternatives=x", "/v1/recommend?q=t480&alternatives=21", "/v1/recommend"} {
		if rec, _ := getRaw(h, q); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

func TestWatchEndpoints(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}))
	if rec, _ := post(h, "/v1/watches", `{"query":"thinkpad t480"}`); rec.Code != http.StatusNotImplemented {
		t.Errorf("without a database: %d", rec.Code)
	}
	svc := svcFor(fakeSearch{})
	svc.Monitor, svc.MaxWatches = monitor.NewMemoryStore(), 1
	h = NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svc)
	rec, body := post(h, "/v1/watches", `{"query":"thinkpad t480","target_price":"1800.00"}`)
	var out service.WatchOutput
	if err := json.Unmarshal([]byte(body), &out); err != nil || rec.Code != http.StatusOK || out.Watch.ID == 0 {
		t.Fatalf("create: %d %s", rec.Code, body)
	}
	if rec, _ := post(h, "/v1/watches", `{"query":"outro produto"}`); rec.Code != http.StatusConflict {
		t.Errorf("over the cap: %d", rec.Code)
	}
	if rec, body := getRaw(h, "/v1/watches"); rec.Code != http.StatusOK || !strings.Contains(body, `"thinkpad t480"`) {
		t.Errorf("list: %d %s", rec.Code, body)
	}
	for path, want := range map[string]int{
		"/v1/alerts":                 http.StatusOK,
		"/v1/alerts?after=0&limit=5": http.StatusOK,
		"/v1/alerts?after=-1":        http.StatusBadRequest,
		"/v1/alerts?limit=0":         http.StatusBadRequest,
	} {
		if rec, body := getRaw(h, path); rec.Code != want {
			t.Errorf("%s: %d %s", path, rec.Code, body)
		}
	}
	del := func(path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "http://localhost"+path, nil))
		return rec.Code
	}
	if code := del("/v1/watches/x"); code != http.StatusBadRequest {
		t.Errorf("bad id: %d", code)
	}
	if code := del(fmt.Sprintf("/v1/watches/%d", out.Watch.ID)); code != http.StatusOK {
		t.Errorf("unwatch: %d", code)
	}
	if code := del(fmt.Sprintf("/v1/watches/%d", out.Watch.ID)); code != http.StatusNotFound {
		t.Errorf("unwatch twice: %d", code)
	}
}

func TestExactItemParameters(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}))
	for path, want := range map[string]int{
		"/v1/recommend?q=mouse&mpn=AB01-04640100&new_only=true": http.StatusOK,
		"/v1/search?q=mouse&mpn=AB01-04640100&new_only=1":       http.StatusOK,
		"/v1/recommend?q=mouse&mpn=V3":                          http.StatusBadRequest,
		"/v1/recommend?q=mouse&new_only=maybe":                  http.StatusBadRequest,
		"/v1/search?q=mouse&in_stock=maybe":                     http.StatusBadRequest,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil))
		if rec.Code != want {
			t.Errorf("%s = %d %s, want %d", path, rec.Code, rec.Body, want)
		}
	}
}
