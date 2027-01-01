package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/mcpcontract"
)

type in struct {
	Query string `json:"query"`
}
type out struct {
	Notice string `json:"notice"`
}

// gateway offers tools with these names, to who has the token.
func gateway(t *testing.T, names ...string) string {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "9"}, nil)
	for _, n := range names {
		mcp.AddTool(s, &mcp.Tool{Name: n, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(context.Context, *mcp.CallToolRequest, in) (*mcp.CallToolResult, out, error) {
				t.Error("a tool was called")
				return nil, out{}, nil
			})
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-of-the-test" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func write(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const contract = `{"version":"1.0","tools":{
	"search":{"readOnlyHint":true,"destructiveHint":true,"idempotentHint":false,"openWorldHint":true,"input":{"query":"string required"},"output":{"notice":"string required"}},
	"watch":{"readOnlyHint":false,"destructiveHint":true,"idempotentHint":false,"openWorldHint":true,"input":{},"output":{}}}}`

func TestCheckARunningGateway(t *testing.T) {
	headers, file := write(t, "headers", "Authorization: Bearer secret-of-the-test\n\n"), write(t, "contract.json", contract)
	for name, tc := range map[string]struct {
		tools  []string
		need   string
		breaks bool
		says   string
	}{
		"as promised":               {tools: []string{"search"}, need: "search", says: "not offered   watch"},
		"one more tool":             {tools: []string{"search", "find"}, need: " search ,", says: "compatible    find: new tool"},
		"renamed, and it is needed": {tools: []string{"find"}, need: "search", breaks: true, says: "MISSING       search"},
		"not configured, needed":    {tools: []string{"search"}, need: "search,watch", breaks: true, says: "MISSING       watch"},
		"takes something else":      {tools: []string{"search", "watch"}, breaks: true, says: "INCOMPATIBLE  watch: input query is new"},
	} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			err := run(t.Context(), []string{"check", "-endpoint", gateway(t, tc.tools...), "-need", tc.need, "-headers-file", headers, "-contract", file}, &b)
			if errors.Is(err, errBreaks) != tc.breaks || (err != nil) != tc.breaks {
				t.Errorf("err = %v", err)
			}
			if !strings.Contains(b.String(), tc.says) || !strings.Contains(b.String(), "fake 9") {
				t.Errorf("no %q in:\n%s", tc.says, &b)
			}
		})
	}
}

// What could not be looked at is not called incompatible, nor fine.
func TestCheckThatCannotTell(t *testing.T) {
	bad := write(t, "bad", "Bearer secret-of-the-test")
	colon := write(t, "colon", "Authorization Bearer secret-of-the-test:x")
	long := write(t, "long", "X-A: "+strings.Repeat("a", 70_000)+"\nAuthorization: Bearer secret-of-the-test")
	for name, args := range map[string][]string{
		"no token":         {"check", "-endpoint", gateway(t, "search")},
		"nobody there":     {"check", "-endpoint", "http://127.0.0.1:1/mcp"},
		"headers, no name": {"check", "-endpoint", gateway(t, "search"), "-headers-file", bad},
		"a space in one":   {"check", "-endpoint", gateway(t, "search"), "-headers-file", colon},
		"a line too long":  {"check", "-endpoint", gateway(t, "search"), "-headers-file", long},
		"no endpoint":      {"check"},
		"no such file":     {"diff", "nowhere.json", "nowhere.json"},
		"nothing":          nil,
	} {
		err := run(t.Context(), args, &bytes.Buffer{})
		if err == nil || errors.Is(err, errBreaks) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(name, "line") && !strings.Contains(err.Error(), "too long") {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), "secret-of-the-test") {
			t.Errorf("%s: a credential is in the error: %v", name, err)
		}
	}
}

// A proxy with a login sends who has no session to a page on another host.
func TestHeadersStayWithTheEndpoint(t *testing.T) {
	login := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the login page got a request with %v", r.Header)
	}))
	defer login.Close()
	front := httptest.NewServer(http.RedirectHandler(login.URL, http.StatusTemporaryRedirect))
	defer front.Close()
	err := run(t.Context(), []string{"check", "-endpoint", front.URL, "-headers-file", write(t, "h", "X-Secret: a")}, &bytes.Buffer{})
	if err == nil || errors.Is(err, errBreaks) {
		t.Errorf("err = %v", err)
	}
}

func TestDiffOfFiles(t *testing.T) {
	a := write(t, "a", contract)
	for name, tc := range map[string]struct {
		from, to string
		ok       bool
	}{
		"the same":              {ok: true},
		"renamed":               {from: `"search":`, to: `"find":`},
		"renamed, next version": {from: `"version":"1.0","tools":{` + "\n\t" + `"search":`, to: `"version":"2.0","tools":{"find":`, ok: true},
	} {
		next := strings.Replace(contract, tc.from, tc.to, 1)
		if (next == contract) != (tc.from == "") {
			t.Fatalf("%s: nothing was replaced", name)
		}
		err := run(t.Context(), []string{"diff", a, write(t, "b", next)}, &bytes.Buffer{})
		if (err == nil) != tc.ok || err != nil && !errors.Is(err, errBreaks) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Without -contract the one in this repository is used.
func TestTheContractInside(t *testing.T) {
	c, err := read("../../api/mcp/gateway.json")
	if err != nil || len(mcpcontract.Diff(c, c)) != 0 || !c.Tools["search_products"].ReadOnly || c.Tools["watch_product"].ReadOnly {
		t.Errorf("%v %+v", err, c.Tools["watch_product"])
	}
	headers := write(t, "headers", "Authorization: Bearer secret-of-the-test")
	var b bytes.Buffer
	if err := run(t.Context(), []string{"check", "-endpoint", gateway(t, "search_products"), "-headers-file", headers}, &b); !errors.Is(err, errBreaks) {
		t.Errorf("%v\n%s", err, &b)
	}
}
