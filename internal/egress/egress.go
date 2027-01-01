// Package egress is the only way the gateway fetches third-party URLs. It
// enforces an HTTPS-only domain allowlist, refuses private and special
// addresses after DNS resolution (which defeats DNS rebinding, because the
// checked IP is the one dialed), re-checks every redirect, bounds response
// size and time, and identifies the gateway honestly.
package egress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

// UserAgent identifies the gateway to the sites it reads.
const UserAgent = "OpenCommerceGatewayBot/0.1 (+https://github.com/v1cferr/opencommerce-gateway)"

// ErrBlocked means the request was refused before any byte left.
var ErrBlocked = errors.New("egress: blocked")

// Config controls a Client.
type Config struct {
	// AllowedDomains lists registrable domains; subdomains are included.
	AllowedDomains []string
	Timeout        time.Duration
	MaxBodyBytes   int64
	// allowPrivate lets tests reach httptest servers on loopback.
	allowPrivate bool
}

// Client fetches allowlisted HTTPS URLs.
type Client struct {
	cfg  Config
	http *http.Client
}

// New builds a Client.
func New(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.MaxBodyBytes == 0 {
		cfg.MaxBodyBytes = 2 << 20
	}
	c := &Client{cfg: cfg}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy: nil, // never route through an environment proxy implicitly
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if err := c.checkIP(ip); err != nil {
					continue
				}
				// Dial the vetted IP itself, not the name again.
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			return nil, fmt.Errorf("%w: %s resolves only to disallowed addresses", ErrBlocked, host)
		},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: cfg.Timeout,
		MaxIdleConnsPerHost:   2,
	}
	c.http = &http.Client{
		Timeout:   cfg.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("%w: too many redirects", ErrBlocked)
			}
			if err := c.checkURL(req.URL); err != nil {
				return err
			}
			if check, ok := req.Context().Value(redirectCheckKey{}).(RedirectCheck); ok && check != nil {
				return check(req.Context(), req.URL)
			}
			return nil
		},
	}
	return c
}

func (c *Client) checkIP(ip netip.Addr) error {
	ip = ip.Unmap()
	if c.cfg.allowPrivate && ip.IsLoopback() {
		return nil
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		return fmt.Errorf("%w: address %s", ErrBlocked, ip)
	}
	return nil
}

// special lists ranges that count as global unicast in net/netip but are
// not public hosts, or that embed an IPv4 address the checks would miss.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved
	netip.MustParsePrefix("::/96"),           // IPv4-compatible
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local NAT64
	netip.MustParsePrefix("2001::/32"),       // Teredo
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("2002::/16"),       // 6to4
}

// RedirectCheck decides whether a redirect may be followed.
type RedirectCheck func(ctx context.Context, target *url.URL) error

type redirectCheckKey struct{}

func (c *Client) checkURL(u *url.URL) error {
	if u.Scheme != "https" && (!c.cfg.allowPrivate || u.Scheme != "http") {
		return fmt.Errorf("%w: %s is not https", ErrBlocked, u.Redacted())
	}
	if u.User != nil {
		return fmt.Errorf("%w: credentials in URL", ErrBlocked)
	}
	if !c.Allowed(u.Hostname()) {
		return fmt.Errorf("%w: %s is not on the allowlist", ErrBlocked, u.Hostname())
	}
	return nil
}

// Allowed reports whether host is an allowlisted domain or a subdomain.
func (c *Client) Allowed(host string) bool { return DomainOf(host, c.cfg.AllowedDomains) != "" }

// DomainOf returns the domain that host is, or is a subdomain of, and "" when it
// is of none. With a domain and its subdomain it is the first, so that all names
// of a site give the same one.
func DomainOf(host string, domains []string) (found string) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, d := range domains {
		d = strings.ToLower(d)
		if (host == d || strings.HasSuffix(host, "."+d)) && (found == "" || len(d) < len(found)) {
			found = d
		}
	}
	return found
}

// Response is a fetched body with what is needed to cite it.
type Response struct {
	URL        *url.URL // final URL after redirects
	StatusCode int
	Body       []byte
	FetchedAt  time.Time
}

// Get fetches rawURL. Bodies over MaxBodyBytes are an error, not truncated.
// Every redirect is checked against the allowlist, and by onRedirect when it
// is not nil.
func (c *Client) Get(ctx context.Context, rawURL string, onRedirect RedirectCheck) (Response, error) {
	// Set even when nil: a check that fetches something itself must not
	// pass its own caller's check on, or it would call itself forever.
	ctx = context.WithValue(ctx, redirectCheckKey{}, onRedirect)
	u, err := url.Parse(rawURL)
	if err != nil {
		return Response{}, fmt.Errorf("%w: unparseable URL", ErrBlocked)
	}
	if err := c.checkURL(u); err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9")
	return c.do(req)
}

// Post sends a JSON body to rawURL, for endpoints that are made for programs.
// It follows no redirect: the body is for that address only.
func (c *Client) Post(ctx context.Context, rawURL string, body []byte) (Response, error) {
	stay := RedirectCheck(func(context.Context, *url.URL) error { return fmt.Errorf("%w: redirect of a POST", ErrBlocked) })
	ctx = context.WithValue(ctx, redirectCheckKey{}, stay)
	u, err := url.Parse(rawURL)
	if err != nil {
		return Response{}, fmt.Errorf("%w: unparseable URL", ErrBlocked)
	}
	if err := c.checkURL(u); err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	return c.do(req)
}

func (c *Client) do(req *http.Request) (Response, error) {
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxBodyBytes+1))
	if err != nil {
		return Response{}, err
	}
	if int64(len(body)) > c.cfg.MaxBodyBytes {
		return Response{}, fmt.Errorf("%w: body over %d bytes", ErrBlocked, c.cfg.MaxBodyBytes)
	}
	return Response{URL: resp.Request.URL, StatusCode: resp.StatusCode, Body: body, FetchedAt: time.Now().UTC()}, nil
}
