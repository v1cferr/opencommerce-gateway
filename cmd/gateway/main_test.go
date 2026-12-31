package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRunFailsFastOnInvalidConfig(t *testing.T) {
	env := map[string]string{"OCG_PAYMENTS_ENABLED": "true"}
	err := run(context.Background(), func(k string) string { return env[k] }, io.Discard, nil)
	if err == nil {
		t.Fatal("run succeeded with invalid configuration")
	}
	for _, want := range []string{"OCG_DATABASE_URL", "OCG_PAYMENTS_ENABLED"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestHealthcheck(t *testing.T) {
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	defer srv.Close()

	if err := healthcheck(srv.URL); err != nil {
		t.Fatalf("healthy server: %v", err)
	}
	code = http.StatusServiceUnavailable
	if err := healthcheck(srv.URL); err == nil {
		t.Fatal("unready server reported healthy")
	}
	srv.Close()
	if err := healthcheck(srv.URL); err == nil {
		t.Fatal("closed server reported healthy")
	}
}

func TestHealthcheckRefusesNonLoopback(t *testing.T) {
	for _, u := range []string{"http://169.254.169.254/latest/meta-data", "http://example.com/readyz", "file:///etc/passwd", "://bad"} {
		if err := healthcheck(u); err == nil {
			t.Errorf("%s: accepted", u)
		}
	}
}
