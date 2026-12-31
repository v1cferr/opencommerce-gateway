// Package httpapi is the REST adapter of the gateway: routing, middleware and
// the operational endpoints. Commerce endpoints are added per capability.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Pinger reports whether a dependency the gateway needs to serve traffic is
// reachable. The PostgreSQL pool satisfies it.
type Pinger interface {
	Ping(ctx context.Context) error
}

const (
	readinessTimeout = 2 * time.Second
	requestTimeout   = 30 * time.Second
	maxBodyBytes     = 1 << 20 // 1 MiB; no endpoint accepts large uploads.
)

// NewRouter builds the HTTP handler. db is checked by the readiness probe.
func NewRouter(logger *slog.Logger, db Pinger) http.Handler {
	r := chi.NewRouter()
	// RealIP is deliberately absent: X-Forwarded-For is client-controlled
	// until a trusted proxy is configured.
	r.Use(middleware.RequestID)
	r.Use(requestLogger(logger))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(requestTimeout))
	r.Use(limitBody(maxBodyBytes))

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, status{Status: "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), readinessTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			// The cause goes to the log only: it can name hosts and users.
			logger.WarnContext(req.Context(), "readiness check failed", "check", "database", "error", err)
			writeJSON(w, http.StatusServiceUnavailable, status{Status: "unavailable", Checks: map[string]string{"database": "down"}})
			return
		}
		writeJSON(w, http.StatusOK, status{Status: "ok", Checks: map[string]string{"database": "up"}})
	})
	return r
}

// NewServer wraps the handler with timeouts that bound slow clients.
func NewServer(addr string, h http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      requestTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

type status struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks,omitempty"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func limitBody(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}

// requestLogger logs method, path and outcome. Query strings and headers are
// left out on purpose: they may carry tokens or personal data such as a CEP.
func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			level := slog.LevelInfo
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				level = slog.LevelDebug // Probes would otherwise flood the log.
			}
			logger.LogAttrs(r.Context(), level, "http request",
				slog.String("request_id", middleware.GetReqID(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", ww.Status()),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Duration("duration", time.Since(start)),
			)
		})
	}
}
