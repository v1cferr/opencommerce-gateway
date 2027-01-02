package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/stores"
)

// exitCode ends the program without a message: what there is to say was said.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// What a script may use. 1 is a command that is wrong.
const (
	exitStop exitCode = 3
	exitAsk  exitCode = 4
)

// storesPolicy says of each address if an automated request may go there. What
// the repository knows comes first, and a stop there ends it. Then it reads
// robots.txt, which is the only thing that it ever asks for.
func storesPolicy(ctx context.Context, args []string, out io.Writer, o app.Options) error {
	var todo []*url.URL
	for _, a := range args {
		if !strings.Contains(a, "://") {
			a = "https://" + a
		}
		u, err := url.Parse(a)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || !strings.Contains(u.Hostname(), ".") || strings.HasPrefix(u.Host, "-") {
			return errors.New("policy needs hosts or addresses, such as www.store.example or https://www.store.example/product/1")
		}
		u.Scheme, u.User = "https", nil
		todo = append(todo, u)
	}
	if len(todo) == 0 {
		return errors.New(storesUsage)
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	robots := map[string]*jsonld.Verifier{}
	var worst exitCode
	for _, u := range todo {
		v, why, err := stores.Known(u, now())
		if err != nil {
			return err
		}
		if v != stores.Stop {
			if robots[u.Host] == nil {
				robots[u.Host] = jsonld.New(&once{from: fetcher(o, u.Hostname())})
			}
			err := robots[u.Host].Allowed(ctx, u)
			switch {
			case errors.Is(err, jsonld.ErrDisallowed):
				v, why = stores.Stop, "Its robots.txt closes this path, or refuses programs."
			case err != nil:
				v, why = stores.Stop, "Its robots.txt could not be read, so its rules are not known: leave it for today. "+err.Error()
			case v == "":
				v, why = stores.AskPerson, "robots.txt leaves this path open, and nothing else is known: read its terms before any other page, and write down what they say."
			case v == stores.Allowed:
				why = "robots.txt leaves this path open. " + why
			}
		}
		switch {
		case v == stores.Stop:
			worst = exitStop
		case v == stores.AskPerson && worst == 0:
			worst = exitAsk
		}
		// Not the query: it may have a key.
		_, _ = fmt.Fprintf(out, "%s\t%s\t%s\n", v, u.Host+u.EscapedPath(), why)
	}
	if worst != 0 {
		return worst
	}
	return nil
}

func fetcher(o app.Options, host string) jsonld.Fetcher {
	c := egress.Config{AllowedDomains: []string{host}}
	if o.Fetcher != nil {
		return o.Fetcher(c)
	}
	return egress.New(c)
}

// once asks a host for its robots.txt one time, also when that fails, and
// follows it nowhere.
type once struct {
	from  jsonld.Fetcher
	asked bool
	resp  egress.Response
	err   error
}

func (f *once) Get(ctx context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	if !f.asked {
		f.asked = true
		f.resp, f.err = f.from.Get(ctx, raw, func(_ context.Context, to *url.URL) error {
			return fmt.Errorf("it is at %s now: ask about that host", to.Host)
		})
	}
	return f.resp, f.err
}
