package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
)

const proxyToken = "token-of-the-test-0123456789-abcdef"

// backend is a gateway as the command makes it, and counts what reaches it.
func backend(t *testing.T, opts ...Option) (*url.URL, *atomic.Int64) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	svc := svcFor(fakeSearch{})
	h := NewRouter(log, fakePinger{}, svc, append(opts, WithMCP(mcpserver.HTTPHandler(mcpserver.New(svc, "test"), log)))...)
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u, &n
}

// publicName sends any host name to this machine: nothing leaves it.
type publicName struct {
	to     string
	client *http.Client
	header http.Header
}

func (p publicName) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host, r.URL.Host = r.URL.Host, p.to
	for k, v := range p.header {
		r.Header[k] = v
	}
	return p.client.Transport.RoundTrip(r)
}

// askThrough is a client outside, that knows only the public address of a proxy
// that ends TLS and passes requests on as rewrite says.
func askThrough(t *testing.T, endpoint string, header http.Header, rewrite func(*httputil.ProxyRequest)) error {
	t.Helper()
	front := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: rewrite, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)})
	t.Cleanup(front.Close)
	hc := &http.Client{Transport: publicName{strings.TrimPrefix(front.URL, "https://"), front.Client(), header}}
	ctx := context.Background()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "outside", Version: "test"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, MaxRetries: -1}, nil)
	if err != nil {
		return err
	}
	defer func() { _ = cs.Close() }()
	if _, err := cs.ListTools(ctx, nil); err != nil {
		return err
	}
	for range 3 {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search_products", Arguments: map[string]any{"query": "fone"}})
		if err != nil {
			return err
		}
		if res.IsError || res.StructuredContent == nil {
			t.Errorf("the tool failed: %+v", res.Content)
		}
	}
	return nil
}

func TestMCPBehindAReverseProxy(t *testing.T) {
	const public = "https://mcp.example.com/mcp"
	bearer := http.Header{"Authorization": {"Bearer " + proxyToken}}
	keepHost := func(u *url.URL) func(*httputil.ProxyRequest) {
		return func(p *httputil.ProxyRequest) {
			p.SetURL(u)
			p.Out.Host = p.In.Host
			p.SetXForwarded()
		}
	}
	replaceHost := func(u *url.URL) func(*httputil.ProxyRequest) {
		return func(p *httputil.ProxyRequest) { p.SetURL(u) }
	}
	for name, tc := range map[string]struct {
		opts     []Option
		header   http.Header
		endpoint string
		rewrite  func(*url.URL) func(*httputil.ProxyRequest)
		refused  bool
	}{
		"a public name and the token":  {opts: []Option{WithAPIToken(proxyToken)}, header: bearer, rewrite: keepHost},
		"the token, and Host replaced": {opts: []Option{WithAPIToken(proxyToken)}, header: bearer, rewrite: replaceHost},
		"without the token":            {opts: []Option{WithAPIToken(proxyToken)}, rewrite: keepHost, refused: true},
		"another token":                {opts: []Option{WithAPIToken(proxyToken)}, header: http.Header{"Authorization": {"Bearer x"}}, rewrite: keepHost, refused: true},
		"no token, name not listed":    {rewrite: keepHost, refused: true},
		"no token, name listed":        {opts: []Option{WithAllowedHosts([]string{"mcp.example.com"})}, rewrite: keepHost},
		// Nothing tells this from a program on this machine: a gateway behind
		// such a proxy needs the token. docs/MCP-CONTRACT.md says so.
		"no token, and Host replaced": {rewrite: replaceHost},
		"under a prefix": {
			opts: []Option{WithAPIToken(proxyToken)}, header: bearer, endpoint: "https://example.com/tools/mcp",
			rewrite: func(u *url.URL) func(*httputil.ProxyRequest) {
				return func(p *httputil.ProxyRequest) {
					p.SetURL(u)
					p.Out.URL.Path = strings.TrimPrefix(p.In.URL.Path, "/tools")
				}
			},
		},
		// The proxy knows the token, and who is outside never sees it.
		"the proxy adds the token": {
			opts: []Option{WithAPIToken(proxyToken)}, header: http.Header{"Authorization": {"Bearer of the proxy"}},
			rewrite: func(u *url.URL) func(*httputil.ProxyRequest) {
				return func(p *httputil.ProxyRequest) {
					p.SetURL(u)
					p.Out.Header.Set("Authorization", "Bearer "+proxyToken)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			u, _ := backend(t, tc.opts...)
			if tc.endpoint == "" {
				tc.endpoint = public
			}
			if err := askThrough(t, tc.endpoint, tc.header, tc.rewrite(u)); (err != nil) != tc.refused {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// Nothing of a client is kept between requests, so each may go to another
// gateway, and one may be replaced while clients are connected.
func TestMCPOverSeveralGateways(t *testing.T) {
	a, na := backend(t)
	b, nb := backend(t)
	var turn atomic.Int64
	err := askThrough(t, "https://mcp.example.com/mcp", nil, func(p *httputil.ProxyRequest) {
		p.SetURL([]*url.URL{a, b}[turn.Add(1)%2])
	})
	if err != nil || na.Load() < 2 || nb.Load() < 2 {
		t.Errorf("err = %v, requests = %d and %d", err, na.Load(), nb.Load())
	}
}

// A proxy may hold an answer back until it is whole, and some clients first ask
// for a stream. What they get has to be an answer that ends.
func TestMCPAnswersAreWhole(t *testing.T) {
	u, _ := backend(t)
	for _, tc := range []struct {
		method, body, accept string
		code                 int
	}{
		{http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "application/json, text/event-stream", http.StatusOK},
		{http.MethodGet, "", "text/event-stream", http.StatusMethodNotAllowed},
		{http.MethodOptions, "", "*/*", http.StatusMethodNotAllowed}, // no page of another site is let in
	} {
		req, err := http.NewRequestWithContext(t.Context(), tc.method, u.String()+"/mcp", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", tc.accept)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.code {
			t.Errorf("%s: %d, want %d", tc.method, resp.StatusCode, tc.code)
		}
		if resp.Header.Get("Mcp-Session-Id") != "" {
			t.Errorf("%s: a session was opened", tc.method)
		}
		if ct := resp.Header.Get("Content-Type"); tc.code == http.StatusOK && ct != "application/json" {
			t.Errorf("%s: %s", tc.method, ct)
		}
	}
}

// From version 2026-07-28 on a request says in headers what it asks for, and a
// proxy that drops them breaks it. Only then can a client have a stream.
func TestTheNewestMCPNeedsItsHeaders(t *testing.T) {
	u, _ := backend(t)
	const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}`
	for name, tc := range map[string]struct {
		method, params string
		header         map[string]string
		code           int
		stream         bool
	}{
		"list":             {"tools/list", "", map[string]string{"Mcp-Method": "tools/list"}, http.StatusOK, false},
		"call":             {"tools/call", `"name":"search_products","arguments":{"query":"fone"},`, map[string]string{"Mcp-Method": "tools/call", "Mcp-Name": "search_products"}, http.StatusOK, false},
		"without a method": {"tools/list", "", nil, http.StatusBadRequest, false},
		"without a name":   {"tools/call", `"name":"search_products","arguments":{"query":"fone"},`, map[string]string{"Mcp-Method": "tools/call"}, http.StatusBadRequest, false},
		"subscription":     {"subscriptions/listen", `"notifications":{"toolsListChanged":true},`, map[string]string{"Mcp-Method": "subscriptions/listen"}, http.StatusOK, true},
	} {
		t.Run(name, func(t *testing.T) {
			body := `{"jsonrpc":"2.0","id":1,"method":"` + tc.method + `","params":{` + tc.params + meta + `}}`
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, u.String()+"/mcp", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
			for k, v := range tc.header {
				req.Header.Set(k, v)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if stream := resp.Header.Get("Content-Type") == "text/event-stream"; resp.StatusCode != tc.code || stream != tc.stream {
				t.Errorf("%d, %s", resp.StatusCode, resp.Header.Get("Content-Type"))
			}
		})
	}
}
