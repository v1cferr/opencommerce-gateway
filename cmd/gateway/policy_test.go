package main

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

// site answers robots.txt, and remembers what it was asked.
type site struct {
	status int
	robots string
	moved  string
	err    error
	asked  []string
}

func (s *site) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	s.asked = append(s.asked, raw)
	if s.moved != "" {
		to, _ := url.Parse(s.moved)
		if err := onRedirect(ctx, to); err != nil {
			return egress.Response{}, err
		}
		s.asked = append(s.asked, s.moved)
	}
	return egress.Response{StatusCode: s.status, Body: []byte(s.robots)}, s.err
}

func policy(s *site, args ...string) (string, int, error) {
	var out bytes.Buffer
	o := app.Options{Fetcher: func(egress.Config) jsonld.Fetcher { return s }}
	err := runStores(context.Background(), append([]string{"policy"}, args...), func(string) string { return "" }, &out, &out, o)
	var code exitCode
	if errors.As(err, &code) {
		return out.String(), int(code), nil
	}
	return out.String(), 0, err
}

func TestPolicyAsksNothingOfAHostThatSaidNo(t *testing.T) {
	s := &site{status: 200}
	out, code, err := policy(s, "www.polishop.com.br", "https://covabra.vteximg.com.br/arquivos/x.pdf", "https://www.brastemp.com.br/api/catalog_system/pub/products/search")
	if err != nil || code != 3 || strings.Count(out, "stop") < 3 || len(s.asked) != 0 {
		t.Errorf("%s%d, %v, asked %v", out, code, err, s.asked)
	}
}

func TestPolicyReadsRobotsOnceAndNothingElse(t *testing.T) {
	const closed = "User-agent: *\nDisallow: /busca\n"
	for name, c := range map[string]struct {
		site  site
		args  []string
		code  int
		says  string
		asked int
	}{
		"known, and open":            {site{status: 200, robots: closed}, []string{"https://www.kabum.com.br/produto/1"}, 0, "allowed", 1},
		"known, and no robots.txt":   {site{status: 404}, []string{"www.kabum.com.br"}, 0, "allowed", 1},
		"known, and the path is not": {site{status: 200, robots: closed}, []string{"https://www.kabum.com.br/busca?q=x"}, 3, "robots.txt", 1},
		"unknown":                    {site{status: 200, robots: closed}, []string{"nova.example"}, 4, "read its terms before any other page", 1},
		"unknown, and closed":        {site{status: 403}, []string{"nova.example"}, 3, "stop", 1},
		"it refuses for now":         {site{status: 429}, []string{"nova.example", "https://nova.example/x"}, 3, "could not be read", 1},
		"it does not answer":         {site{err: errors.New("no route")}, []string{"nova.example", "https://nova.example/x"}, 3, "no route", 1},
		"it is elsewhere":            {site{moved: "https://www.nova.example/robots.txt"}, []string{"nova.example"}, 3, "www.nova.example", 1},
		"two paths of one host":      {site{status: 200, robots: closed}, []string{"https://www.kabum.com.br/a", "https://www.kabum.com.br/b"}, 0, "allowed", 1},
		"the worst one counts":       {site{status: 200, robots: closed}, []string{"www.polishop.com.br", "nova.example", "www.kabum.com.br"}, 3, "stop", 2},
	} {
		out, code, err := policy(&c.site, c.args...)
		if err != nil || code != c.code || !strings.Contains(out, c.says) || len(c.site.asked) != c.asked {
			t.Errorf("%s: %s%d, %v, asked %v", name, out, code, err, c.site.asked)
		}
		for _, a := range c.site.asked {
			if !strings.HasSuffix(a, "/robots.txt") {
				t.Errorf("%s: asked %s", name, a)
			}
		}
	}
}

func TestPolicySaysWhereTheTermsWereRead(t *testing.T) {
	out, _, _ := policy(&site{status: 404}, "www.brastemp.com.br")
	for _, want := range []string{"2027-", "https://www.brastemp.com.br/", "One page a second"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing: %s", want, out)
		}
	}
}

func TestPolicySaysWhatTheReviewSaid(t *testing.T) {
	out, _, _ := policy(&site{status: 404}, "www.kabum.com.br")
	if !strings.Contains(out, "advises: activate") || strings.Contains(out, "Nobody") {
		t.Error(out)
	}
}

func TestPolicyDoesNotRepeatWhatIsInAnAddress(t *testing.T) {
	out, _, err := policy(&site{status: 200, robots: "User-agent: *\nDisallow: /"}, "https://somebody:token-a@nova.example/p?key=token-b")
	if err != nil || strings.Contains(out, "token-") {
		t.Errorf("%s, %v", out, err)
	}
}

func TestPolicyNeedsAHost(t *testing.T) {
	for _, args := range [][]string{{}, {"kabum"}, {"ftp://a.example"}, {"https://"}, {"-x"}} {
		s := &site{}
		if _, code, err := policy(s, args...); err == nil || code != 0 || len(s.asked) != 0 {
			t.Errorf("%v: accepted, asked %v", args, s.asked)
		}
	}
}

func TestCheckObeysThePolicy(t *testing.T) {
	s := &site{status: 200}
	o := app.Options{Fetcher: func(egress.Config) jsonld.Fetcher { return s }}
	var out bytes.Buffer
	for _, host := range []string{"arno", "www.arno.com.br", "savegnago", "www.tauste.com.br"} {
		err := runStores(context.Background(), []string{"check", "-dir", t.TempDir(), host}, func(string) string { return "" }, &out, &out, o)
		if err == nil || len(s.asked) != 0 {
			t.Errorf("%s: %v, asked %v", host, err, s.asked)
		}
	}
}
