package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// localRouter counts the requests that get past the middlewares.
func localRouter(opts ...Option) (http.Handler, *int) {
	hits := 0
	mcp := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ })
	return NewRouter(slog.New(slog.DiscardHandler), fakePinger{}, svcFor(fakeSearch{}), append(opts, WithMCP(mcp))...), &hits
}

func send(h http.Handler, method, url string, header map[string]string, body string) int {
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestDNSRebindingIsRefused(t *testing.T) {
	h, hits := localRouter(WithAllowedHosts([]string{"gateway"}))
	for host, want := range map[string]int{
		"localhost:8080": http.StatusOK, "LOCALHOST": http.StatusOK, "127.0.0.1:8080": http.StatusOK,
		"[::1]:8080": http.StatusOK, "192.168.0.10:8080": http.StatusOK, "gateway:8080": http.StatusOK,
		"0.0.0.0:8080": http.StatusForbidden, "[::]:8080": http.StatusForbidden, "[::ffff:0:0]:8080": http.StatusForbidden,
		"evil.example:8080": http.StatusForbidden, "localhost.evil.example": http.StatusForbidden,
		"127.0.0.1.evil.example:8080": http.StatusForbidden, "sub.gateway": http.StatusForbidden,
	} {
		if got := send(h, http.MethodGet, "http://"+host+"/v1/search?q=x", nil, ""); got != want {
			t.Errorf("/v1 with Host %s: %d, want %d", host, got, want)
		}
		before := *hits
		if got := send(h, http.MethodPost, "http://"+host+"/mcp", nil, "{}"); got != want || (*hits > before) != (want == http.StatusOK) {
			t.Errorf("/mcp with Host %s: %d, want %d", host, got, want)
		}
	}
	if got := send(h, http.MethodGet, "http://evil.example/healthz", nil, ""); got != http.StatusOK {
		t.Errorf("health probes must not depend on Host: %d", got)
	}

	// A token already keeps pages out, so a public name needs no listing.
	token := strings.Repeat("t", 32)
	h, _ = localRouter(WithAPIToken(token))
	auth := map[string]string{"Authorization": "Bearer " + token}
	if got := send(h, http.MethodGet, "http://gateway.example/v1/search?q=x", auth, ""); got != http.StatusOK {
		t.Errorf("with a token: %d", got)
	}
}

func TestOtherSitesCannotUseTheAPI(t *testing.T) {
	const quote = `{"origin_cep":"01001000"}`
	jsonBody := map[string]string{"Content-Type": "application/json"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{"Content-Type": "application/json"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	h, hits := localRouter(WithAllowedHosts([]string{"gw.example"}))
	cases := []struct {
		name, method, path string
		header             map[string]string
		want               int
	}{
		{"page posting", http.MethodPost, "/v1/shipping/quote", with("Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example"), http.StatusForbidden},
		{"old browser posting", http.MethodPost, "/v1/shipping/quote", with("Origin", "https://evil.example"), http.StatusForbidden},
		{"page spending search quota", http.MethodGet, "/v1/search?q=x", with("Sec-Fetch-Site", "cross-site"), http.StatusForbidden},
		{"another local port", http.MethodGet, "/v1/search?q=x", with("Sec-Fetch-Site", "same-site"), http.StatusForbidden},
		{"page calling MCP", http.MethodPost, "/mcp", with("Sec-Fetch-Site", "cross-site"), http.StatusForbidden},
		{"form without preflight", http.MethodPost, "/v1/shipping/quote", map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"no content type", http.MethodPost, "/v1/shipping/quote", nil, http.StatusUnsupportedMediaType},
		{"reading without Sec-Fetch-Site", http.MethodGet, "/v1/search?q=x", with("Origin", "http://evil.example"), http.StatusForbidden},
		{"sandboxed frame", http.MethodGet, "/v1/search?q=x", with("Origin", "null"), http.StatusForbidden},
		{"same origin", http.MethodGet, "/v1/search?q=x", with("Origin", "http://localhost:8080"), http.StatusOK},
		{"proxy that rewrites Host", http.MethodGet, "/v1/search?q=x", with("Sec-Fetch-Site", "same-origin", "Origin", "https://gw.example"), http.StatusOK},
		{"rebound name behind that proxy", http.MethodPost, "/v1/shipping/quote", with("Sec-Fetch-Site", "same-origin", "Origin", "http://evil.example"), http.StatusForbidden},
		{"typed address", http.MethodGet, "/v1/search?q=x", map[string]string{"Sec-Fetch-Site": "none"}, http.StatusOK},
		{"command line", http.MethodPost, "/v1/shipping/quote", jsonBody, http.StatusNotImplemented}, // reached the service
	}
	for _, tc := range cases {
		if got := send(h, tc.method, "http://localhost:8080"+tc.path, tc.header, quote); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
	if *hits != 0 {
		t.Error("a cross-site page reached MCP")
	}
}
