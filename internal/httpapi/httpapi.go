// Package httpapi is the REST adapter of the gateway: routing, middleware and
// the operational endpoints. Commerce endpoints are added per capability.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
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
	maxQueryRunes    = 200
)

// Searcher answers federated product searches.
type Searcher interface {
	Search(ctx context.Context, q provider.SearchQuery) (federation.Result, error)
}

// NewRouter builds the HTTP handler. db is checked by the readiness probe.
func NewRouter(logger *slog.Logger, db Pinger, search Searcher) http.Handler {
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
	r.Get("/v1/search", searchHandler(search))
	return r
}

type apiError struct {
	Error string `json:"error"`
}

// searchResponse is the federated result after freshness and merging,
// plus, when constraints were given, one assessment per offer ID. Offers
// that verified data rules out are dropped and counted.
type searchResponse struct {
	Offers      []commerce.Offer              `json:"offers"`
	Sources     []federation.SourceReport     `json:"sources"`
	Partial     bool                          `json:"partial"`
	Assessments map[string]resolve.Assessment `json:"assessments,omitempty"`
	Rejected    int                           `json:"rejected_by_constraints"`
}

// searchHandler serves GET /v1/search?q=&cep=&limit=&max_price=&in_stock=&gtin=.
// The query string is never logged: the CEP is personal data.
func searchHandler(search Searcher) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		v := req.URL.Query()
		q := provider.SearchQuery{Text: strings.TrimSpace(v.Get("q"))}
		if n := utf8.RuneCountInString(q.Text); n == 0 || n > maxQueryRunes {
			writeJSON(w, http.StatusBadRequest, apiError{fmt.Sprintf("q must have 1 to %d characters", maxQueryRunes)})
			return
		}
		if raw := v.Get("cep"); raw != "" {
			cep, err := commerce.ParseCEP(raw)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, apiError{"cep must have 8 digits"})
				return
			}
			q.CEP = cep
		}
		if raw := v.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 100 {
				writeJSON(w, http.StatusBadRequest, apiError{"limit must be 1 to 100"})
				return
			}
			q.Limit = n
		}
		var c resolve.Constraints
		if raw := v.Get("max_price"); raw != "" {
			m, err := commerce.Parse(raw, commerce.BRL)
			if err != nil || m.AmountMinor <= 0 {
				writeJSON(w, http.StatusBadRequest, apiError{"max_price must be a positive BRL amount like 349.90"})
				return
			}
			c.MaxPrice = &m
		}
		if raw := v.Get("in_stock"); raw != "" {
			b, err := strconv.ParseBool(raw)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, apiError{"in_stock must be true or false"})
				return
			}
			c.InStock = b
		}
		c.GTIN = v.Get("gtin")
		if err := c.Validate(); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{"gtin must be a valid GTIN-8, 12, 13 or 14"})
			return
		}
		constrained := c != (resolve.Constraints{})

		res, err := search.Search(req.Context(), q)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{"invalid search"})
			return
		}
		now := time.Now()
		for i := range res.Offers {
			res.Offers[i] = resolve.Freshen(res.Offers[i], now, resolve.DefaultTTL)
		}
		out := searchResponse{Offers: []commerce.Offer{}, Sources: res.Sources, Partial: res.Partial}
		if out.Sources == nil {
			out.Sources = []federation.SourceReport{}
		}
		if constrained {
			out.Assessments = map[string]resolve.Assessment{}
		}
		for _, o := range resolve.Merge(res.Offers) {
			if constrained {
				a := resolve.Check(o, c)
				if a.Verdict == resolve.Reject {
					out.Rejected++
					continue
				}
				out.Assessments[o.ID] = a
			}
			out.Offers = append(out.Offers, o)
		}
		writeJSON(w, http.StatusOK, out)
	}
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
