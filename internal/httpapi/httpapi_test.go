package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func get(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, status) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body status
	if rec.Code != http.StatusNotFound {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: body %q is not JSON: %v", path, rec.Body, err)
		}
	}
	return rec, body
}

func TestHealthz(t *testing.T) {
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{err: errors.New("db down")}, fakeSearch{})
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
		rec, body := get(t, NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, fakeSearch{}), "/readyz")
		if rec.Code != http.StatusOK || body.Checks["database"] != "up" {
			t.Fatalf("got %d %+v", rec.Code, body)
		}
	})
	t.Run("database down", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		cause := errors.New("dial tcp db.internal:5432: connection refused")
		rec, body := get(t, NewRouter(logger, fakePinger{err: cause}, fakeSearch{}), "/readyz")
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
	rec, _ := get(t, NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, fakeSearch{}), "/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestRequestLogOmitsQuery(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewRouter(logger, fakePinger{}, fakeSearch{})
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz?token=abc123&cep=01001000", nil))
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
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader("more than eight bytes")))
	var tooLarge *http.MaxBytesError
	if !errors.As(read, &tooLarge) {
		t.Fatalf("got %v, want MaxBytesError", read)
	}
}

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
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, fakeSearch{got: &got, res: res})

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
	} {
		if rec, _ := getRaw(h, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad, rec.Code)
		}
	}
	failing := NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, fakeSearch{err: errors.New("bad")})
	if rec, _ := getRaw(failing, "/v1/search?q=x"); rec.Code != http.StatusBadRequest {
		t.Errorf("router error: status %d", rec.Code)
	}
}

func TestSearchQueryIsNotLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewRouter(logger, fakePinger{}, fakeSearch{})
	getRaw(h, "/v1/search?q=segredo&cep=01001000")
	if strings.Contains(buf.String(), "01001000") || strings.Contains(buf.String(), "segredo") {
		t.Fatalf("query string leaked into logs: %s", buf.String())
	}
}

func getRaw(h http.Handler, path string) (*httptest.ResponseRecorder, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec, rec.Body.String()
}
