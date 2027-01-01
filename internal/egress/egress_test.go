package egress

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestBlocksBeforeConnecting(t *testing.T) {
	c := New(Config{AllowedDomains: []string{"loja.example"}})
	for _, u := range []string{
		"http://loja.example/p/1",                  // not https
		"https://evil.example/p/1",                 // not allowlisted
		"https://loja.example.evil.example/",       // suffix trick
		"https://user:pw@loja.example/",            // credentials
		"https://169.254.169.254/latest/meta-data", // metadata IP, not allowlisted
		"file:///etc/passwd",
		"://bad",
	} {
		if _, err := c.Get(context.Background(), u, nil); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: err = %v, want ErrBlocked", u, err)
		}
	}
	if !c.Allowed("www.loja.example") || !c.Allowed("LOJA.example.") || c.Allowed("xloja.example") {
		t.Error("allowlist matching is wrong")
	}
}

func TestRefusesPrivateAddresses(t *testing.T) {
	c := New(Config{})
	for _, s := range []string{"10.0.0.1", "192.168.1.1", "127.0.0.1", "169.254.169.254", "100.64.0.1", "::1", "fe80::1", "fd00::1", "0.0.0.0", "224.0.0.1",
		"64:ff9b::a00:1", "64:ff9b:1::a00:1", "2002:a00:1::1", "::10.0.0.1", "2001::1", "198.18.0.1", "240.0.0.1", "192.0.2.1"} {
		if err := c.checkIP(netip.MustParseAddr(s)); err == nil {
			t.Errorf("%s allowed", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2001:4860:4860::8888"} {
		if err := c.checkIP(netip.MustParseAddr(s)); err != nil {
			t.Errorf("%s refused: %v", s, err)
		}
	}
}

// A public name that resolves to loopback (DNS rebinding) is refused at
// dial time: "localhost" stands in for such a name here.
func TestDialRefusesNamesResolvingToLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	c := New(Config{AllowedDomains: []string{"localhost"}})
	c.cfg.allowPrivate = false
	// Bypass the scheme check to exercise the dialer alone.
	req, _ := http.NewRequest(http.MethodGet, "http://localhost"+port, nil)
	resp, err := c.http.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "disallowed addresses") {
		t.Fatalf("got %v", err)
	}
}

func TestRedirectAndSizeLimits(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 100)) })
	mux.HandleFunc("/out", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/", http.StatusFound)
	})
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != UserAgent {
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = w.Write([]byte("hi"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{AllowedDomains: []string{"127.0.0.1"}, MaxBodyBytes: 10, allowPrivate: true})

	if _, err := c.Get(context.Background(), srv.URL+"/big", nil); !errors.Is(err, ErrBlocked) {
		t.Errorf("oversized body: %v", err)
	}
	if _, err := c.Get(context.Background(), srv.URL+"/out", nil); !errors.Is(err, ErrBlocked) {
		t.Errorf("redirect off the allowlist: %v", err)
	}
	resp, err := c.Get(context.Background(), srv.URL+"/ok", nil)
	if err != nil || resp.StatusCode != 200 || string(resp.Body) != "hi" || resp.FetchedAt.IsZero() {
		t.Fatalf("ok fetch: %+v %v", resp, err)
	}
}

// The jsonld verifier reads robots.txt from inside its redirect check. That
// read must not run the check again.
func TestRedirectCheckIsNotInherited(t *testing.T) {
	mux := http.NewServeMux()
	redirect := func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) }
	mux.HandleFunc("/page", redirect)
	mux.HandleFunc("/robots.txt", redirect)
	mux.HandleFunc("/login", func(http.ResponseWriter, *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{AllowedDomains: []string{"127.0.0.1"}, allowPrivate: true})

	checks := 0
	check := func(ctx context.Context, _ *url.URL) error {
		if checks++; checks > 5 {
			return errors.New("the check called itself")
		}
		_, err := c.Get(ctx, srv.URL+"/robots.txt", nil)
		return err
	}
	if _, err := c.Get(context.Background(), srv.URL+"/page", check); err != nil || checks != 1 {
		t.Fatalf("checks = %d, err = %v; want one check", checks, err)
	}
}

func TestRedirectCheckRunsBeforeFollowing(t *testing.T) {
	reached := false
	mux := http.NewServeMux()
	mux.HandleFunc("/from", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/private", http.StatusFound) })
	mux.HandleFunc("/private", func(http.ResponseWriter, *http.Request) { reached = true })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{AllowedDomains: []string{"127.0.0.1"}, allowPrivate: true})

	refused := errors.New("refused")
	_, err := c.Get(context.Background(), srv.URL+"/from", func(_ context.Context, u *url.URL) error {
		if u.Path != "/private" {
			t.Errorf("checked %s", u)
		}
		return refused
	})
	if !errors.Is(err, refused) || reached {
		t.Fatalf("err = %v, target reached = %v", err, reached)
	}
}

func TestDomainOf(t *testing.T) {
	domains := []string{"loja.example", "outra.com.br"}
	for host, want := range map[string]string{
		"loja.example": "loja.example", "www.loja.example": "loja.example", "WWW.Loja.Example.": "loja.example", "m.outra.com.br": "outra.com.br",
		"naoloja.example": "", "loja.example.evil.test": "", "": "",
	} {
		if got := DomainOf(host, domains); got != want {
			t.Errorf("%q: %q, want %q", host, got, want)
		}
	}
}

func TestPostStaysWhereItWasSent(t *testing.T) {
	var got []string
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.Header.Get("Content-Type")+" "+r.Header.Get("User-Agent")+" "+string(b))
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mcp", http.StatusTemporaryRedirect)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{AllowedDomains: []string{"127.0.0.1"}, allowPrivate: true})
	r, err := c.Post(context.Background(), srv.URL+"/mcp", []byte(`{"a":1}`))
	if err != nil || string(r.Body) != "ok" || len(got) != 1 || got[0] != "POST application/json "+UserAgent+` {"a":1}` {
		t.Fatalf("%v, %q", err, got)
	}
	if _, err := c.Post(context.Background(), srv.URL+"/moved", []byte(`{"a":1}`)); !errors.Is(err, ErrBlocked) || len(got) != 1 {
		t.Errorf("followed a redirect: %v, %q", err, got)
	}
	if _, err := c.Post(context.Background(), "https://evil.example/mcp", nil); !errors.Is(err, ErrBlocked) {
		t.Errorf("not on the allowlist: %v", err)
	}
}
