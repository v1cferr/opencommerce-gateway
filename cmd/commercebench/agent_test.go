package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// With this, the program of the tests is a gateway over stdio.
const asGateway = "OCG_TEST_AS_GATEWAY"

func TestMain(m *testing.M) {
	if os.Getenv(asGateway) != "" {
		if err := mcpserver.New(&service.Service{}, "stdio").Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		if os.Getenv(asGateway) == "3" {
			os.Exit(3)
		}
		return
	}
	os.Exit(m.Run())
}

// searches is a model that looks for a drive once and says what the test
// wrote. It shows the way from the command to the stores and back, and nothing
// about what a real model would do.
type searches struct {
	asked int
	fail  error // from the second question on
	then  func()
}

func (s *searches) Talk(_ context.Context, c inference.Chat) (inference.Reply, error) {
	s.asked++
	if s.fail != nil && s.asked > 1 {
		return inference.Reply{}, s.fail
	}
	if s.then != nil {
		s.then()
	}
	r := inference.Reply{Model: c.Model, Raw: json.RawMessage(`{}`), Usage: inference.Usage{Input: 1000, Output: 100}}
	if len(c.Turns) == 1 {
		r.Stop, r.Calls = inference.StopTools, []inference.ToolCall{{ID: "1", Name: "recommend_products", Input: json.RawMessage(`{"query":"ssd nvme 1tb","max_price":"400.00"}`)}}
		return r, nil
	}
	r.Stop, r.Text = inference.StopEnd, "O Aurora X4, por R$ 379,90."
	return r, nil
}

func agentEnv(t *testing.T, total string) (func(string) string, *searches) {
	t.Helper()
	dir := t.TempDir()
	env := map[string]string{"OCG_ANTHROPIC_API_KEY_FILE": filepath.Join(dir, "key"), "OCG_INFERENCE_LEDGER": filepath.Join(dir, "ledger.jsonl")}
	if err := run(t.Context(), []string{"ledger", "-new", env["OCG_INFERENCE_LEDGER"], "-total-limit-usd", total, "-day-limit-usd", total}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	m, old := &searches{}, newTalker
	newTalker = func(string) (inference.Talker, error) { return m, nil }
	t.Cleanup(func() { newTalker = old })
	return func(k string) string { return env[k] }, m
}

func runAgentWith(t *testing.T, getenv func(string) string, args ...string) (string, error) {
	t.Helper()
	var out, errs bytes.Buffer
	err := run(t.Context(), append([]string{"agent", "-tasks", "../../" + defaultAgentTasks, "-cases", "../../" + defaultCases}, args...), getenv, &out, &errs)
	return out.String(), err
}

func TestAgentAnswersFromInventedStores(t *testing.T) {
	getenv, m := agentEnv(t, "10")
	dir := filepath.Join(t.TempDir(), "out")
	out, err := runAgentWith(t, getenv, "-task", "AD-07", "-out", dir, "-spend-up-to-usd", "1", "-model", "claude-haiku-5-5")
	if err != nil || !strings.Contains(out, "PASS AD-07") || !strings.Contains(out, "US$ 0.0003") || m.asked != 2 {
		t.Fatalf("%v\n%s", err, out)
	}
	fs, _ := filepath.Glob(filepath.Join(dir, "AD-07-invented-stores-*.json"))
	if len(fs) != 1 {
		t.Fatalf("%v", fs)
	}
	if i, err := os.Stat(fs[0]); err != nil || i.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", i.Mode(), err)
	}
	b, _ := os.ReadFile(fs[0])
	var r bench.AgentRun
	if err := json.Unmarshal(b, &r); err != nil || len(r.Transcript.Steps) != 1 || !strings.Contains(r.Transcript.Steps[0].Output, "Aurora X4") {
		t.Errorf("%+v, %v", r, err)
	}
	s, err := inference.ReadLedger(getenv("OCG_INFERENCE_LEDGER"))
	if err != nil || s.TotalMicroUSD != 300 || s.Calls != 2 {
		t.Errorf("%+v, %v", s, err)
	}
}

// Each limit stops the run by itself, before the call that could go over it.
// That says nothing about the model, and no other request is tried.
func TestAgentStopsAtEachLimit(t *testing.T) {
	// A first reply of this model reserves about 0.006.
	for name, c := range map[string]struct {
		ledger string
		args   []string
		asked  int
	}{
		"the ledger's": {"0.001", []string{"-spend-up-to-usd", "1"}, 0},
		"the run's":    {"10", []string{"-spend-up-to-usd", "0.001"}, 0},
		"the day's":    {"10", []string{"-spend-up-to-usd", "1", "-day-limit-usd", "0.001"}, 0},
		"the calls'":   {"10", []string{"-spend-up-to-usd", "1", "-max-calls", "1"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			getenv, m := agentEnv(t, c.ledger)
			out, err := runAgentWith(t, getenv, append([]string{"-model", "claude-haiku-5-5", "-out", t.TempDir()}, c.args...)...)
			if err == nil || m.asked != c.asked || !strings.Contains(out, "NOT MEASURED") || strings.Contains(out, "FAIL") || !strings.Contains(out, "0 of 0 tasks") {
				t.Errorf("asked %d times, %v\n%s", m.asked, err, out)
			}
		})
	}
}

// After a question without an answer nothing more is asked, and what was paid
// for is kept.
func TestAgentStopsWhenTheModelIsGone(t *testing.T) {
	getenv, m := agentEnv(t, "10")
	m.fail = errors.New("connection reset")
	dir := t.TempDir()
	out, err := runAgentWith(t, getenv, "-out", dir, "-spend-up-to-usd", "10")
	if err == nil || m.asked != 2 || !strings.Contains(out, "NOT MEASURED AD-01") || strings.Contains(out, "AD-02") {
		t.Errorf("asked %d times, %v\n%s", m.asked, err, out)
	}
	if fs, _ := filepath.Glob(filepath.Join(dir, "AD-01-*.json")); len(fs) != 1 {
		t.Errorf("kept %v", fs)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err != nil || string(b) != "*\n" {
		t.Errorf("Git would take it: %q, %v", b, err)
	}
}

// A gateway that ends badly does not take the conversation with it.
func TestAgentKeepsWhatWasPaidFor(t *testing.T) {
	t.Setenv(asGateway, "3")
	getenv, _ := agentEnv(t, "10")
	dir := t.TempDir()
	out, err := runAgentWith(t, getenv, "-task", "AD-07", "-out", dir, "-spend-up-to-usd", "1", "-command", os.Args[0])
	if fs, _ := filepath.Glob(filepath.Join(dir, "AD-07-*.json")); err == nil || len(fs) != 1 || !strings.Contains(out, "AD-07") {
		t.Errorf("kept %v, %v\n%s", fs, err, out)
	}
}

// Nothing is paid for a request that cannot be done there.
func TestAgentNeedsTheToolsOfTheRequest(t *testing.T) {
	t.Setenv(asGateway, "1")
	getenv, m := agentEnv(t, "10")
	_, err := runAgentWith(t, getenv, "-task", "AD-01", "-out", t.TempDir(), "-spend-up-to-usd", "1", "-command", os.Args[0])
	if err == nil || !strings.Contains(err.Error(), "watch_product") || m.asked != 0 {
		t.Errorf("asked %d times, %v", m.asked, err)
	}
}

func TestLivePagesKeepTheirSet(t *testing.T) {
	o := options{dir: t.TempDir(), stores: "loja.example", maxRequests: 1, gap: 5 * time.Second}
	if _, _, err := o.live(kept{"x", bench.Validation}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []kept{{"x", bench.Development}, {"y", bench.Validation}} {
		if _, _, err := o.live(k); err == nil {
			t.Errorf("the pages became %+v", k)
		}
	}
	if _, _, err := o.live(kept{"x", bench.Validation}); err != nil {
		t.Error(err)
	}
}

func TestTheTokenGoesThroughNoProxy(t *testing.T) {
	if tr, ok := withToken("secret").Transport.(bearer); !ok || tr.next.Proxy != nil {
		t.Errorf("%+v", tr)
	}
}

func TestAgentRefuses(t *testing.T) {
	getenv, m := agentEnv(t, "10")
	out := t.TempDir()
	for name, c := range map[string]struct {
		args []string
		say  string
	}{
		"no amount":             {[]string{"-out", out}, "-spend-up-to-usd"},
		"no folder":             {[]string{"-spend-up-to-usd", "1"}, "-out"},
		"unknown request":       {[]string{"-task", "AD-99", "-out", out}, "AD-99"},
		"two worlds":            {[]string{"-dir", out, "-endpoint", "http://127.0.0.1:1/mcp"}, "one of"},
		"empty command":         {[]string{"-tools", "-command", " "}, "-command"},
		"many requests for all": {[]string{"-endpoint", "http://127.0.0.1:1/mcp", "-out", out, "-spend-up-to-usd", "1"}, "one request at a time"},
	} {
		if _, err := runAgentWith(t, getenv, c.args...); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("%s: %v", name, err)
		}
	}
	pages := t.TempDir()
	if err := save(pages, "capture.json", kept{"x", bench.Validation}); err != nil {
		t.Fatal(err)
	}
	if _, err := runAgentWith(t, getenv, "-dir", pages, "-task", "AD-07", "-out", out, "-spend-up-to-usd", "1"); err == nil || !strings.Contains(err.Error(), "for development") {
		t.Errorf("pages of another set: %v", err)
	}
	if m.asked != 0 {
		t.Errorf("the model was asked %d times", m.asked)
	}
}

// Without a model, a key or an amount: what would be offered to one.
func TestAgentListsTools(t *testing.T) {
	out, err := runAgentWith(t, func(string) string { return "" }, "-tools")
	if err != nil || !strings.Contains(out, "plan_basket") || !strings.Contains(out, "watch_product") || !strings.Contains(out, "Nothing was asked") {
		t.Errorf("%v\n%s", err, out)
	}
	t.Setenv(asGateway, "1")
	out, err = runAgentWith(t, func(string) string { return "" }, "-tools", "-command", os.Args[0])
	if err != nil || !strings.Contains(out, "opencommerce-gateway stdio, a gateway over stdio") || !strings.Contains(out, "plan_basket") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestAgentSendsTheTokenToTheGatewayOnly(t *testing.T) {
	stolen := ""
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { stolen = r.Header.Get("Authorization") }))
	defer other.Close()
	h := mcpserver.HTTPHandler(mcpserver.New(&service.Service{}, "http"), slog.New(slog.DiscardHandler))
	away := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer s.Close()
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	none := func(string) string { return "" }
	if out, err := runAgentWith(t, none, "-tools", "-endpoint", s.URL, "-token-file", file); err != nil || !strings.Contains(out, "a running gateway") {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := runAgentWith(t, none, "-tools", "-endpoint", s.URL); err == nil {
		t.Error("it worked without the token")
	}
	away = true
	if _, err := runAgentWith(t, none, "-tools", "-endpoint", s.URL, "-token-file", file); err == nil || stolen != "" {
		t.Errorf("the token went to another address: %q, %v", stolen, err)
	}
}
