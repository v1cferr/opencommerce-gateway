package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"

	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// TokenHeader has the token where Authorization is already used for something
// else, as in a tunnel that passes on what its other end sent.
const TokenHeader = "X-Ocg-Client-Token" //nolint:gosec // G101: the name of a header.

// Limits are for each client.
type Limits struct {
	// Requests of HTTP in a minute. A call of a tool may take up to six: some
	// clients introduce themselves each time.
	Requests int
	Calls    int // of tools in a minute
	AtOnce   int // calls at the same time
	MaxBytes int64
	Timeout  time.Duration
}

// DefaultLimits are for one person with one agent.
var DefaultLimits = Limits{Requests: 120, Calls: 20, AtOnce: 3, MaxBytes: 64 << 10, Timeout: 30 * time.Second}

// Server answers outside clients.
type Server struct {
	svc     *service.Service
	version string
	clients *Clients
	limits  Limits
	logger  *slog.Logger
	now     func() time.Time
	// refusals limits what is written about them, not the refusals.
	refusals *rate.Limiter

	mu   sync.Mutex
	open map[string]*seat
}

// seat is what the gateway keeps about a client while it runs.
type seat struct {
	server   *mcp.Server
	requests *rate.Limiter
	calls    *rate.Limiter
	busy     chan struct{}
}

// New prepares a server. What is personal in svc is left out.
func New(svc *service.Service, version string, clients *Clients, limits Limits, logger *slog.Logger) *Server {
	return &Server{svc: mcpserver.RemoteService(svc), version: version, clients: clients, limits: limits, logger: logger, now: time.Now, refusals: perMinute(10), open: map[string]*seat{}}
}

func perMinute(n int) *rate.Limiter {
	return rate.NewLimiter(rate.Limit(float64(n)/60), max(n/2, 1))
}

// seatOf is of the client as it is now: with another token or other tools it
// starts again.
func (s *Server) seatOf(c Client) *seat {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x, ok := s.open[c.line()]; ok {
		return x
	}
	for k := range s.open {
		if strings.HasPrefix(k, c.Name+" ") {
			delete(s.open, k)
		}
	}
	x := &seat{requests: perMinute(s.limits.Requests), calls: perMinute(s.limits.Calls), busy: make(chan struct{}, s.limits.AtOnce)}
	x.server = mcpserver.NewRemote(s.svc, s.version, c.May)
	x.server.AddReceivingMiddleware(s.guard(c, x))
	s.open[c.line()] = x
	return x
}

type seatKey struct{}

// Handler serves /mcp to clients with a token, and /healthz. Nothing else is
// there.
func (s *Server) Handler() http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return r.Context().Value(seatKey{}).(*seat).server
	}, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, Logger: s.logger, MaxRequestBodyBytes: s.limits.MaxBytes,
		DisableLocalhostProtection: true, // a page of a browser does not have a token
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { say(w, http.StatusOK, "ok") })
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get(TokenHeader)
		if token == "" {
			token, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		c, ok := s.clients.Who(token)
		if !ok {
			// The same answer for no token, a wrong one and one taken away.
			if s.refusals.Allow() { // who has no token is not to fill the disk
				s.logger.WarnContext(r.Context(), "remote request refused")
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			say(w, http.StatusUnauthorized, "a token of a client is needed")
			return
		}
		x := s.seatOf(c)
		if !x.requests.Allow() {
			w.Header().Set("Retry-After", "30")
			say(w, http.StatusTooManyRequests, "too many requests")
			return
		}
		// Older versions of the protocol allow many requests in one, which would
		// count as one.
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.limits.MaxBytes))
		if err != nil {
			say(w, http.StatusRequestEntityTooLarge, "the request is too long, or did not arrive whole")
			return
		}
		if b := bytes.TrimLeft(body, " \t\r\n"); len(b) > 0 && b[0] == '[' {
			say(w, http.StatusBadRequest, "one request at a time")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), seatKey{}, x)))
	})
	return http.NewCrossOriginProtection().Handler(mux)
}

func failed(run, text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Meta: mcp.Meta{"run_id": run}, Content: []mcp.Content{&mcp.TextContent{Text: text}, runText(run)}}
}

// runText is the run again, as text: some clients show no _meta to the model.
func runText(run string) mcp.Content { return &mcp.TextContent{Text: "run_id: " + run} }

func say(w http.ResponseWriter, code int, text string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": text})
}

// postalCode is a CEP as people write it, with any kind of hyphen. It has no
// use here, and where someone lives is not to be sent by mistake.
var postalCode = regexp.MustCompile(`(^|\D)\d{5}\s?[-\x{2010}-\x{2015}\x{2212}]\s?\d{3}(\D|$)`)

// hasPostalCode looks in the words, as they are once the JSON is read.
func hasPostalCode(args json.RawMessage) bool {
	var v any
	return json.Unmarshal(args, &v) == nil && inWords(v)
}

func inWords(v any) bool {
	switch v := v.(type) {
	case string:
		return postalCode.MatchString(v)
	case []any:
		return slices.ContainsFunc(v, inWords)
	case map[string]any:
		for _, x := range v {
			if inWords(x) {
				return true
			}
		}
	}
	return false
}

// addressed are the tools that take the address of a page or the id of an
// offer, which has one. Those may have such digits.
var addressed = []string{"verify_offer", "get_offer", "price_history"}

// methods are what a client needs to use tools. Others of the protocol may keep
// a connection open, and there is nothing here to tell.
var methods = []string{"initialize", "notifications/initialized", "notifications/cancelled", "ping", "server/discover", "tools/call", "tools/list"}

// guard holds the calls of a client to its limits, and writes each down: who,
// which tool, how it ended and how long it took. What was asked is not there.
func (s *Server) guard(c Client, x *seat) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
			if !slices.Contains(methods, method) {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "not offered here"}
			}
			p, ok := req.GetParams().(*mcp.CallToolParamsRaw)
			if method != "tools/call" || !ok {
				return next(ctx, method, req)
			}
			var id [8]byte
			_, _ = rand.Read(id[:])
			run, start := hex.EncodeToString(id[:]), s.now()
			tool, outcome, size := p.Name, "ok", 0
			if !c.May(tool) {
				tool = "not allowed" // what a client sent is not for the log
			}
			defer func() {
				if v := recover(); v != nil { // one bad page is not to stop the others
					outcome = "panic"
					res, err = failed(run, "error 500: internal error"), nil
				}
				s.logger.InfoContext(ctx, "remote call", "run", run, "client", c.Name, "tool", tool, "outcome", outcome, "bytes", size, "duration_ms", s.now().Sub(start).Milliseconds())
			}()
			refuse := func(why, text string) (mcp.Result, error) {
				outcome = why
				return failed(run, text), nil
			}
			switch {
			case !x.calls.Allow(): // first, so that refusals count too
				return refuse("rate limited", "too many calls: wait a minute")
			case !c.May(p.Name):
				return refuse("denied", "this client does not have that tool")
			case !slices.Contains(addressed, p.Name) && hasPostalCode(p.Arguments):
				return refuse("postal code", "no postal code is taken here: ask again without it, and say that the delivery cost is not known")
			}
			select {
			case x.busy <- struct{}{}:
				defer func() { <-x.busy }()
			default:
				return refuse("busy", "too many calls at the same time: wait for the others")
			}
			ctx, cancel := context.WithTimeout(ctx, s.limits.Timeout)
			defer cancel()
			res, err = next(ctx, method, req)
			r, ok := res.(*mcp.CallToolResult)
			switch {
			case err != nil || !ok || r == nil:
				outcome = "error"
				return res, err
			case r.IsError:
				outcome = "tool error"
			}
			for _, x := range r.Content {
				if t, ok := x.(*mcp.TextContent); ok {
					size += len(t.Text)
				}
			}
			if r.Meta == nil {
				r.Meta = mcp.Meta{}
			}
			r.Meta["run_id"] = run // to find the line of this call
			r.Content = append(r.Content, runText(run))
			return r, nil
		}
	}
}
