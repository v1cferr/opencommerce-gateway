package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func remoteEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{"OCG_REMOTE_CLIENTS_FILE": filepath.Join(t.TempDir(), "clients"), "OCG_REMOTE_ADDR": "127.0.0.1:0"}
}

// remoteSays runs one of the commands that change or list the clients.
func remoteSays(t *testing.T, env map[string]string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runRemote(t.Context(), args, func(k string) string { return env[k] }, &out, nil)
	return out.String(), err
}

// startRemote serves env until the test ends, and lets one client in.
func startRemote(t *testing.T, env map[string]string, logs *safeBuffer) *mcp.ClientSession {
	t.Helper()
	token := filepath.Join(t.TempDir(), "token")
	if _, err := remoteSays(t, env, "add", "phone", "-token-file", token); err != nil {
		t.Fatal(err)
	}
	secret, err := os.ReadFile(token) //nolint:gosec // G304: a file of this test.
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() { done <- runRemote(ctx, nil, func(k string) string { return env[k] }, logs, ready) }()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		cancel()
		t.Fatalf("it ended early: %v\n%s", err, logs)
	}
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("end: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("it does not end")
		}
	})
	tr := &mcp.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp", HTTPClient: withToken(strings.TrimSpace(string(secret))), DisableStandaloneSSE: true}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "phone", Version: "test"}, nil).Connect(t.Context(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) string {
	t.Helper()
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return strings.Join(names, " ")
}

func TestRemoteCommand(t *testing.T) {
	env := remoteEnv(t)
	var logs safeBuffer
	cs := startRemote(t, env, &logs)
	// Without a database there is no history, and without stores no page.
	if got := toolNames(t, cs); got != "compare_offers plan_basket recommend_products search_products" {
		t.Errorf("tools: %s", got)
	}
	if out, err := remoteSays(t, env, "list"); err != nil || !strings.HasPrefix(out, "phone: ") {
		t.Errorf("%v %q", err, out)
	}
	if _, err := remoteSays(t, env, "remove", "phone"); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.ListTools(t.Context(), nil); err == nil {
		t.Error("who was removed is still served")
	}
}

func TestRemoteStaysOnThisMachine(t *testing.T) {
	for addr, ok := range map[string]bool{"0.0.0.0:0": false, "[::]:0": false, "192.0.2.1:0": false, ":0": false, "localhost:0": false, "127.0.0.1:0": true, "[::1]:0": true} {
		env := remoteEnv(t)
		env["OCG_REMOTE_ADDR"] = addr
		env["OCG_ALLOW_NON_LOOPBACK"] = "true" // is about the main gateway
		if _, err := remoteSays(t, env, "add", "a", "-token-file", filepath.Join(t.TempDir(), "t")); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel() // one that would start ends at once
		err := runRemote(ctx, nil, func(k string) string { return env[k] }, &safeBuffer{}, make(chan string, 1))
		if refused := err != nil && strings.Contains(err.Error(), "OCG_REMOTE_ADDR"); refused == ok {
			t.Errorf("%s: %v", addr, err)
		}
	}
	env := remoteEnv(t)
	env["OCG_REMOTE_ADDR"], env["OCG_REMOTE_ALLOW_NON_LOOPBACK"] = "0.0.0.0:0", "true"
	if _, err := remoteSays(t, env, "add", "a", "-token-file", filepath.Join(t.TempDir(), "t")); err != nil {
		t.Fatal(err)
	}
	var logs safeBuffer
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() { done <- runRemote(ctx, nil, func(k string) string { return env[k] }, &logs, ready) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("said on purpose: %v", err)
	}
	cancel()
	if err := <-done; err != nil || !strings.Contains(logs.String(), "only a private network") {
		t.Errorf("%v\n%s", err, logs.String())
	}
}

func TestRemoteNeedsItsFile(t *testing.T) {
	if _, err := remoteSays(t, map[string]string{}); err == nil || !strings.Contains(err.Error(), "OCG_REMOTE_CLIENTS_FILE") {
		t.Errorf("not set: %v", err)
	}
	if _, err := remoteSays(t, remoteEnv(t)); err == nil {
		t.Error("it starts without the file")
	}
	for _, args := range [][]string{{"add"}, {"add", "a"}, {"add", "a", "-token-file", "x", "more"}, {"remove"}, {"what"}} {
		if _, err := remoteSays(t, remoteEnv(t), args...); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%v: %v", args, err)
		}
	}
}
