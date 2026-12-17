// Package egress is the only way the gateway fetches third-party URLs. It
// enforces an HTTPS-only domain allowlist, refuses private and special
// addresses after DNS resolution (which defeats DNS rebinding, because the
// checked IP is the one dialed), re-checks every redirect, bounds response
// size and time, and identifies the gateway honestly.
package egress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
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
			return c.checkURL(req.URL)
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
		cgnat.Contains(ip) {
		return fmt.Errorf("%w: address %s", ErrBlocked, ip)
	}
	return nil
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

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
func (c *Client) Allowed(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, d := range c.cfg.AllowedDomains {
		d = strings.ToLower(d)
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// Response is a fetched body with what is needed to cite it.
type Response struct {
	URL        *url.URL // final URL after redirects
	StatusCode int
	Body       []byte
	FetchedAt  time.Time
}

// Get fetches rawURL. Bodies over MaxBodyBytes are an error, not truncated.
func (c *Client) Get(ctx context.Context, rawURL string) (Response, error) {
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
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9")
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
