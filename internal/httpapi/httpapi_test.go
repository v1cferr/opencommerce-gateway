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
	h := NewRouter(slog.New(slog.DiscardHandler), fakePinger{err: errors.New("db down")})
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
		rec, body := get(t, NewRouter(slog.New(slog.DiscardHandler), fakePinger{}), "/readyz")
		if rec.Code != http.StatusOK || body.Checks["database"] != "up" {
			t.Fatalf("got %d %+v", rec.Code, body)
		}
	})
	t.Run("database down", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		cause := errors.New("dial tcp db.internal:5432: connection refused")
		rec, body := get(t, NewRouter(logger, fakePinger{err: cause}), "/readyz")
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
	rec, _ := get(t, NewRouter(slog.New(slog.DiscardHandler), fakePinger{}), "/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestRequestLogOmitsQuery(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewRouter(logger, fakePinger{})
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
