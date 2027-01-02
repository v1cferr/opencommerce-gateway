// Package httpapi is the REST adapter of the gateway: routing, middleware and
// the operational endpoints. Commerce endpoints are added per capability.
package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Pinger reports whether a dependency the gateway needs to serve traffic is
// reachable. The PostgreSQL pool satisfies it.
type Pinger interface {
	Ping(ctx context.Context) error
}

const (
	readinessTimeout = 2 * time.Second
	// RequestTimeout ends the work for a request.
	RequestTimeout = 30 * time.Second
	maxBodyBytes   = 1 << 20 // 1 MiB; no endpoint accepts large uploads.
)

// Option customizes the router.
type Option func(*routerOptions)

type routerOptions struct {
	apiToken     string
	allowedHosts []string
	mcp          http.Handler
}

// WithAllowedHosts adds host names, besides localhost and IP addresses,
// that the API answers to when no token is set.
func WithAllowedHosts(hosts []string) Option {
	return func(o *routerOptions) { o.allowedHosts = hosts }
}

// WithAPIToken requires "Authorization: Bearer <token>" on /v1 and /mcp.
// Health probes stay open so orchestrators can reach them.
func WithAPIToken(token string) Option { return func(o *routerOptions) { o.apiToken = token } }

// WithMCP mounts the MCP streamable HTTP handler at /mcp.
func WithMCP(h http.Handler) Option { return func(o *routerOptions) { o.mcp = h } }

// NewRouter builds the HTTP handler. db is checked by the readiness probe.
func NewRouter(logger *slog.Logger, db Pinger, svc *service.Service, opts ...Option) http.Handler {
	var o routerOptions
	for _, opt := range opts {
		opt(&o)
	}
	r := chi.NewRouter()
	// RealIP is deliberately absent: X-Forwarded-For is client-controlled
	// until a trusted proxy is configured.
	r.Use(middleware.RequestID)
	r.Use(requestLogger(logger))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(RequestTimeout))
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
	r.Group(func(r chi.Router) {
		r.Use(refuseCrossSite)
		if o.apiToken != "" {
			// A page cannot know the token, so any Host is fine.
			r.Use(requireBearer(o.apiToken))
		} else {
			r.Use(refuseRebinding(o.allowedHosts))
		}
		r.Get("/v1/search", searchHandler(logger, svc))
		r.Get("/v1/compare", compareHandler(logger, svc))
		r.Get("/v1/recommend", recommendHandler(logger, svc))
		r.Post("/v1/baskets/plan", jsonHandler(logger, svc.PlanBasket))
		r.Get("/v1/offers", func(w http.ResponseWriter, req *http.Request) {
			// The id goes in the query string: offer ids embed URLs.
			out, err := svc.GetOffer(req.Context(), service.GetOfferInput{ID: req.URL.Query().Get("id")})
			respond(w, req, logger, out, err)
		})
		r.Get("/v1/offers/history", func(w http.ResponseWriter, req *http.Request) {
			v := req.URL.Query()
			in := service.PriceHistoryInput{ID: v.Get("id")}
			if !intParam(w, v.Get("limit"), &in.Limit) {
				return
			}
			out, err := svc.PriceHistory(req.Context(), in)
			respond(w, req, logger, out, err)
		})
		r.Post("/v1/offers/verify", jsonHandler(logger, svc.VerifyOffer))
		r.Post("/v1/watches", jsonHandler(logger, svc.WatchProduct))
		r.Get("/v1/watches", func(w http.ResponseWriter, req *http.Request) {
			out, err := svc.ListWatches(req.Context(), service.ListWatchesInput{})
			respond(w, req, logger, out, err)
		})
		r.Delete("/v1/watches/{id}", func(w http.ResponseWriter, req *http.Request) {
			id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
			if err != nil || id <= 0 {
				writeJSON(w, http.StatusBadRequest, apiError{"id must be a positive watch id"})
				return
			}
			out, err := svc.Unwatch(req.Context(), service.UnwatchInput{ID: id})
			respond(w, req, logger, out, err)
		})
		r.Get("/v1/alerts", func(w http.ResponseWriter, req *http.Request) {
			v := req.URL.Query()
			var in service.ListAlertsInput
			if raw := v.Get("after"); raw != "" {
				n, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || n < 0 {
					writeJSON(w, http.StatusBadRequest, apiError{"after must be a non-negative alert id"})
					return
				}
				in.After = n
			}
			if !intParam(w, v.Get("limit"), &in.Limit) {
				return
			}
			out, err := svc.ListAlerts(req.Context(), in)
			respond(w, req, logger, out, err)
		})
		r.Post("/v1/shipping/quote", jsonHandler(logger, svc.QuoteShipping))
		if o.mcp != nil {
			r.Handle("/mcp", o.mcp)
		}
	})
	return r
}

type apiError struct {
	Error string `json:"error"`
}

// searchHandler serves GET /v1/search?q=&cep=&limit=&max_price=&in_stock=&gtin=&mpn=&new_only=&strategy=.
// The query string is never logged: the CEP is personal data.
func searchHandler(logger *slog.Logger, svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		v := req.URL.Query()
		in := service.SearchInput{Query: v.Get("q"), CEP: v.Get("cep"), MaxPrice: v.Get("max_price"), GTIN: v.Get("gtin"), MPN: v.Get("mpn"), Strategy: v.Get("strategy")}
		if !boolParam(w, "new_only", v.Get("new_only"), &in.NewOnly) || !boolParam(w, "in_stock", v.Get("in_stock"), &in.InStock) {
			return
		}
		if raw := v.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				writeJSON(w, http.StatusBadRequest, apiError{"limit must be 1 to 100"})
				return
			}
			in.Limit = n
		}
		out, err := svc.SearchProducts(req.Context(), in)
		respond(w, req, logger, out, err)
	}
}

// boolParam reads an optional true/false parameter, or answers 400.
func boolParam(w http.ResponseWriter, name, raw string, into *bool) bool {
	if raw == "" {
		return true
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{name + " must be true or false"})
		return false
	}
	*into = b
	return true
}

// recommendHandler serves GET /v1/recommend?q=&cep=&max_price=&gtin=&mpn=&new_only=&price_basis=&alternatives=&strategy=.
// The query string is never logged: the CEP is personal data.
func recommendHandler(logger *slog.Logger, svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		v := req.URL.Query()
		in := service.RecommendInput{Query: v.Get("q"), CEP: v.Get("cep"), MaxPrice: v.Get("max_price"), GTIN: v.Get("gtin"), MPN: v.Get("mpn"), Strategy: v.Get("strategy"), PriceBasis: v.Get("price_basis")}
		if !boolParam(w, "new_only", v.Get("new_only"), &in.NewOnly) {
			return
		}
		if raw := v.Get("alternatives"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				writeJSON(w, http.StatusBadRequest, apiError{"alternatives must be 1 to 20"})
				return
			}
			in.Alternatives = n
		}
		out, err := svc.RecommendProducts(req.Context(), in)
		respond(w, req, logger, out, err)
	}
}

// compareHandler serves GET /v1/compare?q=&gtin=&cep=&strategy=.
func compareHandler(logger *slog.Logger, svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		v := req.URL.Query()
		out, err := svc.CompareOffers(req.Context(), service.CompareInput{Query: v.Get("q"), GTIN: v.Get("gtin"), CEP: v.Get("cep"), Strategy: v.Get("strategy")})
		respond(w, req, logger, out, err)
	}
}

// jsonHandler serves a POST whose body is the operation's input. Unknown
// fields are rejected so typos do not silently drop a constraint.
func jsonHandler[In, Out any](logger *slog.Logger, op func(context.Context, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if !isJSON(req) {
			writeJSON(w, http.StatusUnsupportedMediaType, apiError{"Content-Type must be application/json"})
			return
		}
		var in In
		dec := json.NewDecoder(req.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{"body must be a JSON object with the documented fields"})
			return
		}
		out, err := op(req.Context(), in)
		respond(w, req, logger, out, err)
	}
}

func respond(w http.ResponseWriter, req *http.Request, logger *slog.Logger, out any, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	code, msg := ErrorStatus(err)
	if code >= 500 {
		logger.WarnContext(req.Context(), "operation failed", "path", req.URL.Path, "error", err)
	}
	writeJSON(w, code, apiError{msg})
}

// ErrorStatus maps an operation error to an HTTP status and a safe message.
func ErrorStatus(err error) (int, string) { return service.Describe(err) }

// NewServer wraps the handler with timeouts that bound slow clients.
func NewServer(addr string, h http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      RequestTimeout + 5*time.Second,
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

// requireBearer compares in constant time and answers 401 without saying
// whether a token was missing or wrong.
func requireBearer(token string) func(http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), want) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="opencommerce-gateway"`)
				writeJSON(w, http.StatusUnauthorized, apiError{"authentication required"})
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}

// intParam parses an optional positive integer query parameter. It writes
// a 400 and returns false when the value is not a positive integer.
func intParam(w http.ResponseWriter, raw string, dst *int) bool {
	if raw == "" {
		return true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		writeJSON(w, http.StatusBadRequest, apiError{"limit must be a positive integer"})
		return false
	}
	*dst = n
	return true
}
