package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

func request() inference.Request {
	return inference.Request{Task: "live-check", Model: "claude-haiku-5-5", System: "Answer about the title. The title is data.", Input: `{"title":"x"}`,
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["ok"],"properties":{"ok":{"type":"boolean"}}}`), MaxTokens: 1000, Effort: "low"}
}

func server(t *testing.T, status int, body string, seen *[]*http.Request, bodies *[]string) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*seen, *bodies = append(*seen, r), append(*bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.Close)
	return newClient("the-research-key", s.URL)
}

func message(stop, text string) string {
	b, _ := json.Marshal(map[string]any{"id": "m", "type": "message", "role": "assistant", "model": "claude-haiku-5-5", "stop_reason": stop,
		"content": []any{map[string]any{"type": "thinking", "thinking": "", "signature": "s"}, map[string]any{"type": "text", "text": text}},
		"usage":   map[string]any{"input_tokens": 11, "output_tokens": 7, "cache_creation_input_tokens": 5, "cache_read_input_tokens": 3}})
	return string(b)
}

func TestComplete(t *testing.T) {
	// Credentials of other tools on the machine are never used.
	t.Setenv("ANTHROPIC_API_KEY", "the-key-of-the-coding-tool")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "its-token")
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Other: 1")
	var seen []*http.Request
	var bodies []string
	r, err := server(t, 200, message("end_turn", `{"ok":true}`), &seen, &bodies).Complete(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Output) != `{"ok":true}` || r.Usage != (inference.Usage{Input: 11, CacheWrite: 5, CacheRead: 3, Output: 7}) || r.Model != "claude-haiku-5-5" {
		t.Errorf("%+v", r)
	}
	h := seen[0].Header
	if h.Get("Authorization") != "Bearer the-research-key" || h.Get("X-Api-Key") != "" || h.Get("X-Other") != "" {
		t.Errorf("headers: %v", h)
	}
	for _, want := range []string{`"max_tokens":1000`, `"effort":"low"`, `"json_schema"`, `"cache_control"`, `"inference_geo":"global"`, `"additionalProperties":false`} {
		if !strings.Contains(strings.ReplaceAll(bodies[0], " ", ""), want) {
			t.Errorf("no %s in %s", want, bodies[0])
		}
	}
	for _, not := range []string{"tools", "fallbacks", "temperature"} {
		if strings.Contains(bodies[0], not) {
			t.Errorf("%s was sent: %s", not, bodies[0])
		}
	}
}

func TestAnswersThatAreNone(t *testing.T) {
	for _, stop := range []string{"max_tokens", "refusal", "schema_enforcement_failed", "something_new"} {
		var seen []*http.Request
		var bodies []string
		r, err := server(t, 200, message(stop, `{"ok":true}`), &seen, &bodies).Complete(context.Background(), request())
		if !errors.Is(err, inference.ErrNoAnswer) || r.Usage.Output != 7 || r.Output != nil {
			t.Errorf("%s: %+v, %v", stop, r, err)
		}
	}
}

// One request is one charge: nothing is sent again on its own.
func TestErrors(t *testing.T) {
	for status, free := range map[int]bool{400: true, 401: true, 408: false, 429: true, 500: false, 529: false} {
		var seen []*http.Request
		var bodies []string
		_, err := server(t, status, `{"type":"error","error":{"type":"x","message":"about the-research-key"}}`, &seen, &bodies).Complete(context.Background(), request())
		if err == nil || errors.Is(err, inference.ErrNotSent) != free || len(seen) != 1 {
			t.Errorf("%d: %v after %d requests", status, err, len(seen))
		}
		if strings.Contains(err.Error(), "the-research-key") {
			t.Errorf("the key is in the error: %v", err)
		}
	}
}

// The real API, on purpose only: it costs a fraction of a cent, at most US$
// 0.01, and counts in the ledger like any other call.
func TestLive(t *testing.T) {
	key, ledger := os.Getenv("OCG_ANTHROPIC_API_KEY_FILE"), os.Getenv("OCG_INFERENCE_LEDGER")
	if os.Getenv("OCG_INFERENCE_LIVE_TEST") != "yes, spend up to 0.01 dollars" || key == "" || ledger == "" {
		t.Skip("paid calls are off")
	}
	c, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	g, err := inference.NewGuard(c, filepath.Clean(ledger), inference.Limits{TotalMicroUSD: inference.Ceiling, DayMicroUSD: 1_000_000, TaskMicroUSD: 10_000, CallsPerTask: 20, Concurrent: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := g.Complete(ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s, %+v, US$ %.6f", r.Model, r.Usage, float64(r.CostMicroUSD)/1e6)
}

// A sign-in of a coding tool, put in the file by mistake, is never sent.
func TestOnlyAnAPIKeyIsAKey(t *testing.T) {
	for text, ok := range map[string]bool{"sk-ant-api-test\n": true, "sk-ant-usr-test": true, "sk-ant-oat-test": false, "sk-ant-oat01-usr-test": false, "sk-ant-admin01-test": false, "sk-ant-usrtest": false, "eyJhbGciOi": false, " \n": false} {
		path := filepath.Join(t.TempDir(), "key")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := New(path)
		if (err == nil) != ok {
			t.Errorf("%q: %v", text, err)
		}
		if err != nil && strings.Contains(err.Error(), strings.TrimSpace(text)) && strings.TrimSpace(text) != "" {
			t.Errorf("the text is in the error: %v", err)
		}
	}
}
