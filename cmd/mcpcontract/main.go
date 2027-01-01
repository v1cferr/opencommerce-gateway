// Command mcpcontract compares the MCP tools with what they promise to clients.
//
//	mcpcontract diff OLD NEW                 two contract files, as CI does
//	mcpcontract check -endpoint URL [...]    a running gateway with a contract
//
// It ends with 1 when a client could break, and with 2 when it could not tell.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/net/http/httpguts"

	contracts "github.com/v1cferr/opencommerce-gateway/api/mcp"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpcontract"
)

const usage = `usage:
  mcpcontract diff OLD NEW
  mcpcontract check -endpoint URL [-need tool,tool] [-headers-file FILE] [-contract FILE]

check lists the tools of a running gateway and calls none. -need are the tools
that your client is allowed to use: each has to be there. FILE of -headers-file
has one "Name: value" in each line, such as the Authorization of the gateway.`

var errUsage = errors.New("what to do is not clear")

// errBreaks is for what would stop a client, and not for a check that failed.
var errBreaks = errors.New("incompatible")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout)
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "mcpcontract:", err)
	if errors.Is(err, errUsage) {
		fmt.Fprintln(os.Stderr, usage)
	}
	if errors.Is(err, errBreaks) {
		os.Exit(1) //nolint:gocritic // nothing is left to clean up
	}
	os.Exit(2)
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 3 && args[0] == "diff" {
		return diff(args[1], args[2], out)
	}
	if len(args) == 0 || args[0] != "check" {
		return errUsage
	}
	f := flag.NewFlagSet("check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	endpoint := f.String("endpoint", "", "")
	need := f.String("need", "", "")
	headers := f.String("headers-file", "", "")
	file := f.String("contract", "", "")
	if err := f.Parse(args[1:]); err != nil || *endpoint == "" || f.NArg() > 0 {
		return errUsage
	}
	want, err := mcpcontract.Read(contracts.Gateway)
	if *file != "" {
		want, err = read(*file)
	}
	if err != nil {
		return err
	}
	h := http.Header{}
	if *headers != "" {
		if h, err = readHeaders(*headers); err != nil {
			return err
		}
	}
	var names []string
	for _, n := range strings.Split(*need, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	return check(ctx, *endpoint, h, want, names, out)
}

func read(path string) (mcpcontract.Contract, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file that the caller names
	if err != nil {
		return mcpcontract.Contract{}, err
	}
	c, err := mcpcontract.Read(b)
	if err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func diff(from, to string, out io.Writer) error {
	a, err := read(from)
	if err != nil {
		return err
	}
	b, err := read(to)
	if err != nil {
		return err
	}
	for _, c := range mcpcontract.Diff(a, b) {
		_, _ = fmt.Fprintln(out, c)
	}
	if err := mcpcontract.CheckVersion(a, b); err != nil {
		return fmt.Errorf("%w: %w", errBreaks, err)
	}
	_, _ = fmt.Fprintf(out, "ok: %s to %s\n", a.Version, b.Version)
	return nil
}

// withHeaders sends them with each request, to the endpoint only: see check.
type withHeaders struct{ h http.Header }

func (w withHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range w.h {
		r.Header[k] = v
	}
	return http.DefaultTransport.RoundTrip(r)
}

func readHeaders(path string) (http.Header, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file that the caller names
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	s := bufio.NewScanner(bytes.NewReader(b))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || value == "" || !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			// The line may be a credential: it is not repeated.
			return nil, fmt.Errorf("%s: a line is not \"Name: value\"", path)
		}
		h.Add(name, value)
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return h, nil
}

func check(ctx context.Context, endpoint string, h http.Header, want mcpcontract.Contract, need []string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	hc := &http.Client{
		Transport: withHeaders{h},
		// A page to sign in, on another host, is not to get the headers.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "mcpcontract", Version: want.Version}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, MaxRetries: -1}, nil)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = cs.Close() }()
	var tools []*mcp.Tool
	for t, err := range cs.Tools(ctx, nil) {
		if err != nil {
			return fmt.Errorf("list the tools: %w", err)
		}
		tools = append(tools, t)
	}
	is, err := mcpcontract.Of(want.Version, tools)
	if err != nil {
		return err
	}
	bad := 0
	for _, name := range need {
		if _, ok := is.Tools[name]; !ok {
			bad++
			_, _ = fmt.Fprintf(out, "MISSING       %s: your client needs it\n", name)
		}
	}
	for _, c := range mcpcontract.Diff(want, is) {
		if _, there := is.Tools[c.Tool]; !there {
			// A gateway offers only what is configured.
			_, _ = fmt.Fprintf(out, "not offered   %s\n", c.Tool)
			continue
		}
		if c.Breaking {
			bad++
		}
		_, _ = fmt.Fprintln(out, c)
	}
	info := cs.InitializeResult()
	_, _ = fmt.Fprintf(out, "%s %s, %d tools, contract %s\n", info.ServerInfo.Name, info.ServerInfo.Version, len(is.Tools), want.Version)
	if bad > 0 {
		return fmt.Errorf("%w: %d problems", errBreaks, bad)
	}
	return nil
}
