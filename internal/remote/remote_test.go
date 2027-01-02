package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// shop is every capability that a gateway may have, and counts what is asked.
type shop struct {
	mu       sync.Mutex
	searches int
	recorded int
	search   func(ctx context.Context) error
}

func offer() commerce.Offer {
	price, _ := commerce.New(34990, commerce.BRL)
	at := time.Now()
	title := commerce.Known(commerce.StatusVerified, "Mouse Aurora", "e1")
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion, ID: "s:1", Title: &title, URL: "https://loja.example/p/1", ObservedAt: at,
		Merchant:  commerce.Merchant{ID: "loja.example", Name: "Loja", Domain: "loja.example"},
		ListPrice: commerce.Known(commerce.StatusVerified, price, "e1"), PixPrice: commerce.Unknown[commerce.Money](),
		Installments: commerce.Unknown[commerce.InstallmentPlan](), Stock: commerce.Unknown[commerce.StockState](),
		Evidence: []commerce.Evidence{{ID: "e1", ProviderID: "s", SourceURL: "https://loja.example/p/1", RetrievedAt: at, Method: commerce.MethodOfficialAPI}},
	}
}

func (s *shop) Search(ctx context.Context, _ provider.SearchQuery) (federation.Result, error) {
	s.mu.Lock()
	s.searches++
	f := s.search
	s.mu.Unlock()
	if f != nil {
		if err := f(ctx); err != nil {
			return federation.Result{}, err
		}
	}
	return federation.Result{Offers: []commerce.Offer{offer()}, Sources: []federation.SourceReport{{ProviderID: "s", Outcome: federation.OutcomeOK, Offers: 1}}}, nil
}

func (s *shop) asked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.searches
}

func (*shop) Info() provider.Info { return provider.Info{ID: "s"} }
func (*shop) LookupOffer(context.Context, provider.OfferRef) (commerce.Offer, error) {
	return offer(), nil
}

func (*shop) QuoteShipping(context.Context, provider.ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	return nil, nil, errors.New("must not be reached")
}

func (s *shop) RecordOffers(context.Context, []commerce.Offer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorded++
	return nil
}
func (*shop) LatestOffer(_ context.Context, id string) (commerce.Offer, error) {
	if id == unseen {
		return commerce.Offer{}, fmt.Errorf("%w: secret detail", provider.ErrNotFound)
	}
	return offer(), nil
}
func (*shop) OfferHistory(_ context.Context, id string, _ int) ([]service.PastOffer, error) {
	if id == unseen {
		return nil, fmt.Errorf("%w: secret detail", provider.ErrNotFound)
	}
	return []service.PastOffer{{Offer: offer(), Since: time.Now()}}, nil
}

func (s *shop) RecordDeliveries(context.Context, []service.Delivery) error {
	return s.RecordOffers(context.Background(), nil)
}

func (*shop) DeliveryHistory(context.Context, string, int) ([]service.PastDelivery, error) {
	cost, _ := commerce.New(1990, commerce.BRL)
	return []service.PastDelivery{{Delivery: service.Delivery{OfferID: "s:1", Destination: "13560-***", Cost: &cost, ObservedAt: time.Now()}}}, nil
}

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// place is a running server, with the file of its clients.
type place struct {
	t    *testing.T
	shop *shop
	url  string
	file string
	logs *buffer
}

func start(t *testing.T, change func(*Limits)) *place {
	t.Helper()
	p := &place{t: t, shop: &shop{}, file: filepath.Join(t.TempDir(), "clients"), logs: &buffer{}}
	if err := write(p.file, nil); err != nil {
		t.Fatal(err)
	}
	clients, err := Open(p.file)
	if err != nil {
		t.Fatal(err)
	}
	limits := DefaultLimits
	if change != nil {
		change(&limits)
	}
	svc := &service.Service{Searcher: p.shop, Verifier: p.shop, Quoter: p.shop, Store: p.shop}
	srv := httptest.NewServer(New(svc, "test", clients, limits, slog.New(slog.NewJSONHandler(p.logs, nil))).Handler())
	t.Cleanup(srv.Close)
	p.url = srv.URL
	return p
}

// add lets a client in and returns its token.
func (p *place) add(name string, tools ...string) string {
	p.t.Helper()
	f := filepath.Join(p.t.TempDir(), "token")
	if err := Add(p.file, name, f, tools); err != nil {
		p.t.Fatal(err)
	}
	b, err := os.ReadFile(f) //nolint:gosec // G304: a file of this test.
	if err != nil {
		p.t.Fatal(err)
	}
	if i, _ := os.Stat(f); i.Mode().Perm() != 0o600 {
		p.t.Errorf("others can read the token: %v", i.Mode())
	}
	return strings.TrimSpace(string(b))
}

type headers struct{ h http.Header }

func (x headers) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range x.h {
		r.Header[k] = v
	}
	return http.DefaultTransport.RoundTrip(r)
}

func bearer(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}}
}

func (p *place) connect(h http.Header) (*mcp.ClientSession, error) {
	t := &mcp.StreamableClientTransport{Endpoint: p.url + "/mcp", HTTPClient: &http.Client{Transport: headers{h}}, DisableStandaloneSSE: true, MaxRetries: -1}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "test"}, nil).Connect(p.t.Context(), t, nil)
	if err == nil {
		p.t.Cleanup(func() { _ = cs.Close() })
	}
	return cs, err
}

func (p *place) as(token string) *mcp.ClientSession {
	p.t.Helper()
	cs, err := p.connect(bearer(token))
	if err != nil {
		p.t.Fatal(err)
	}
	return cs
}

func text(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if x, ok := c.(*mcp.TextContent); ok {
			b.WriteString(x.Text)
		}
	}
	return b.String()
}

func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	r, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return r
}

var mouse = map[string]any{"query": "mouse aurora"}

// calls has one that works for every tool.
var calls = map[string]map[string]any{
	"search_products": mouse, "recommend_products": mouse,
	"compare_offers": {"query": "mouse", "gtin": "7891234567895"},
	"plan_basket":    {"needs": []any{map[string]any{"name": "leite", "query": "leite integral 1l", "amount": "1 l"}}},
	"verify_offer":   {"url": "https://loja.example/p/1"},
	"get_offer":      {"id": "s:1"}, "price_history": {"id": "s:1"},
}

func TestAClientHasOnlyToolsThatRead(t *testing.T) {
	p := start(t, func(l *Limits) { l.Calls = 100 })
	cs := p.as(p.add("full"))
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if a := tool.Annotations; a == nil || !a.ReadOnlyHint || *a.DestructiveHint {
			t.Errorf("%s does not say that it only reads: %+v", tool.Name, a)
		}
		in, _ := json.Marshal(tool.InputSchema)
		if regexp.MustCompile(`(?i)cep"|postal|price_basis|address`).Match(in) {
			t.Errorf("%s asks where a person lives: %s", tool.Name, in)
		}
	}
	slices.Sort(names)
	// Written out, so that a tool added to the package is added here on purpose.
	want := []string{"compare_offers", "get_offer", "plan_basket", "price_history", "recommend_products", "search_products", "verify_offer"}
	if !slices.Equal(names, want) || !slices.Equal(mcpserver.RemoteTools, want) {
		t.Errorf("tools %v, and may have %v", names, mcpserver.RemoteTools)
	}
	for _, tool := range names {
		if r := call(t, cs, tool, calls[tool]); r.IsError {
			t.Errorf("%s: %s", tool, text(r))
		}
		args := map[string]any{"cep": "13560000"}
		for k, v := range calls[tool] {
			args[k] = v
		}
		why := ""
		if r, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args}); err != nil {
			why = err.Error()
		} else if r.IsError {
			why = text(r)
		}
		if !strings.Contains(why, `unexpected additional properties ["cep"]`) {
			t.Errorf("%s with a postal code: %q", tool, why)
		}
	}
	if p.shop.recorded != 0 {
		t.Error("what an outside client asked for was stored")
	}
}

func TestAToolThatAClientDoesNotHave(t *testing.T) {
	p := start(t, nil)
	cs := p.as(p.add("narrow", "verify_offer"))
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(res.Tools) != 1 || res.Tools[0].Name != "verify_offer" {
		t.Fatalf("%v %+v", err, res)
	}
	for _, tool := range []string{"search_products", "watch_product", "list_watches", "list_alerts", "unwatch", "quote_shipping"} {
		if r := call(t, cs, tool, mouse); !r.IsError || !strings.Contains(text(r), "does not have") {
			t.Errorf("%s: %s", tool, text(r))
		}
	}
	if p.shop.asked() != 0 {
		t.Error("a store was asked")
	}
	if err := Add(p.file, "greedy", filepath.Join(t.TempDir(), "t"), []string{"watch_product"}); err == nil {
		t.Error("a client was given a tool that is not for outside")
	}
}

func TestDeliveriesAreNotTold(t *testing.T) {
	p := start(t, nil)
	r := call(t, p.as(p.add("a")), "price_history", calls["price_history"])
	b, _ := json.Marshal(r.StructuredContent)
	if r.IsError || !strings.Contains(string(b), `"points":[{`) || strings.Contains(string(b)+text(r), "13560") {
		t.Errorf("%s", b)
	}
}

func TestAPostalCodeInTheWordsIsRefused(t *testing.T) {
	p := start(t, func(l *Limits) { l.Calls = 100 })
	cs := p.as(p.add("a"))
	for _, q := range []string{"mouse para 13560-000", "13560-000", "cep13560-000", "mouse\n13560-000", "13560-000_", "13560 - 000", "13560–000", "13560‑000"} {
		if r := call(t, cs, "search_products", map[string]any{"query": q}); !r.IsError || !strings.Contains(text(r), "postal code") {
			t.Errorf("%q: %s", q, text(r))
		}
	}
	if p.shop.asked() != 0 || strings.Contains(p.logs.String(), "13560") {
		t.Errorf("it went on: %d searches\n%s", p.shop.asked(), p.logs)
	}
	nested := map[string]any{"needs": []any{map[string]any{"name": "leite para 13560-000", "query": "leite"}}}
	if r := call(t, cs, "plan_basket", nested); !strings.Contains(text(r), "postal code") {
		t.Errorf("in a list: %s", text(r))
	}
	// Written as an escape, it is the same once it is read.
	if got := status(t, "POST", p.url+"/mcp", bearer(p.add("b")), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_products","arguments":{"query":"13560\u002d000"}}}`); got != 200 || p.shop.asked() != 0 {
		t.Errorf("escaped: %d, %d searches", got, p.shop.asked())
	}
	if r := call(t, cs, "search_products", map[string]any{"query": "mouse AB01-04640100"}); r.IsError {
		t.Errorf("a part number was taken for one: %s", text(r))
	}
}

func status(t *testing.T, method, url string, h http.Header, body string) int {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header = h.Clone()
	if r.Header == nil {
		r.Header = http.Header{}
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

func TestWhoMayComeIn(t *testing.T) {
	p := start(t, nil)
	token := p.add("a")
	mine := http.Header{TokenHeader: {token}}
	with := func(h http.Header, k, v string) http.Header { h = h.Clone(); h.Set(k, v); return h }
	for name, x := range map[string]struct {
		h    http.Header
		want int
	}{
		"bearer":                                {bearer(token), 200},
		"own header":                            {mine, 200},
		"own header beside another token":       {with(mine, "Authorization", "Bearer of-someone-else"), 200},
		"wrong own header beside a good bearer": {with(bearer(token), TokenHeader, "no"), 401},
		"nothing":                               {nil, 401},
		"empty":                                 {bearer(""), 401},
		"wrong":                                 {bearer(token + "x"), 401},
		"not a bearer":                          {http.Header{"Authorization": {"Basic " + token}}, 401},
		"the hash in place of it":               {bearer(hashOf(token)), 401},
		"a page of another website":             {with(with(bearer(token), "Origin", "https://bad.example"), "Sec-Fetch-Site", "cross-site"), 403},
	} {
		if got := status(t, "POST", p.url+"/mcp", x.h, list); got != x.want {
			t.Errorf("%s: %d, want %d", name, got, x.want)
		}
	}
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 404, "/v1/offers/search": 404, "/v1/watches": 404, "/openapi.json": 404, "/": 404, "/metrics": 404} {
		if got := status(t, "GET", p.url+path, bearer(token), ""); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
	if b, _ := os.ReadFile(p.file); strings.Contains(string(b), token) || strings.Contains(p.logs.String(), token) {
		t.Error("the token is in the file of clients, or in the log")
	}
}

func TestAccessIsTakenAwayAtOnce(t *testing.T) {
	p := start(t, nil)
	a, b := p.add("a"), p.add("b")
	sa, sb := p.as(a), p.as(b)
	call(t, sa, "search_products", mouse)
	if err := Remove(p.file, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := sa.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_products", Arguments: mouse}); err == nil {
		t.Error("an open session goes on")
	}
	if _, err := p.connect(bearer(a)); err == nil {
		t.Error("it can come in again")
	}
	if r := call(t, sb, "search_products", mouse); r.IsError {
		t.Errorf("the other lost it too: %s", text(r))
	}
	// The same name again has a token of its own.
	if again := p.add("a"); again == a || status(t, "POST", p.url+"/mcp", bearer(a), list) != 401 || status(t, "POST", p.url+"/mcp", bearer(again), list) != 200 {
		t.Error("the old token came back with the name")
	}
}

func TestAMistakeInTheFileClosesTheDoor(t *testing.T) {
	p := start(t, nil)
	h := bearer(p.add("a"))
	good, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	put := func(s string, mode os.FileMode) {
		t.Helper()
		if err := errors.Join(os.WriteFile(p.file, []byte(s), 0o600), os.Chmod(p.file, mode)); err != nil {
			t.Fatal(err)
		}
	}
	line := strings.TrimSpace(strings.SplitN(string(good), "\n", 2)[1])
	for name, s := range map[string]string{
		"a word too many":     line + " more\n",
		"a second bad line":   line + "\nbroken\n",
		"a tool that is not":  strings.Replace(line, "get_offer", "watch_product", 1),
		"twice the same name": line + "\n" + line + "\n",
		"empty":               "",
	} {
		put(s, 0o600)
		if got := status(t, "POST", p.url+"/mcp", h, list); got != 401 {
			t.Errorf("%s: %d", name, got)
		}
	}
	for _, mode := range []os.FileMode{0o666, 0o660, 0o602} {
		put(string(good), mode)
		if got := status(t, "POST", p.url+"/mcp", h, list); got != 401 {
			t.Errorf("others can write to it, %v: %d", mode, got)
		}
	}
	put(string(good), 0o600)
	if got := status(t, "POST", p.url+"/mcp", h, list); got != 200 {
		t.Errorf("put right: %d", got)
	}
	if err := os.Remove(p.file); err != nil {
		t.Fatal(err)
	}
	if got := status(t, "POST", p.url+"/mcp", h, list); got != 401 {
		t.Errorf("without the file: %d", got)
	}
}

// A file restored from a copy has an old time, and may have the same size.
func TestAnotherFileWithTheSameTimeAndSize(t *testing.T) {
	p := start(t, nil)
	old := p.add("a")
	i, err := os.Stat(p.file)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	if got := status(t, "POST", p.url+"/mcp", bearer(old), list); got != 200 {
		t.Fatal(got)
	}
	b = bytes.Replace(b, []byte(hashOf(old)), []byte(hashOf("another")), 1)
	if err := errors.Join(os.WriteFile(p.file, b, 0o600), os.Chtimes(p.file, i.ModTime(), i.ModTime())); err != nil {
		t.Fatal(err)
	}
	if got := status(t, "POST", p.url+"/mcp", bearer(old), list); got != 401 {
		t.Errorf("the old token: %d", got)
	}
}

func TestTwoCommandsAtTheSameTime(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clients")
	token := func(s string) string { return filepath.Join(filepath.Dir(file), s) }
	var wg sync.WaitGroup
	for i := range 20 {
		if err := Add(file, "gone", token("g"+strconv.Itoa(i)), nil); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			if err := Add(file, "new"+strconv.Itoa(i), token("n"+strconv.Itoa(i)), nil); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := Remove(file, "gone"); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		c, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := c.List()
		if len(got) != i+1 || slices.ContainsFunc(got, func(x Client) bool { return x.Name == "gone" }) {
			t.Fatalf("round %d: %+v", i, got)
		}
	}
}

// Many requests in one would count as one.
func TestOneRequestAtATime(t *testing.T) {
	p := start(t, nil)
	h := bearer(p.add("a"))
	for _, body := range []string{"[" + list + "," + list + "]", " \n\t[" + list + "]", "[]"} {
		if got := status(t, "POST", p.url+"/mcp", h, body); got != 400 {
			t.Errorf("%q: %d", body, got)
		}
	}
}

func TestRefusalsCountToo(t *testing.T) {
	p := start(t, func(l *Limits) { l.Calls = 4 }) // two in a row
	cs := p.as(p.add("a", "verify_offer"))
	for range 5 {
		call(t, cs, "search_products", mouse)
	}
	if n := strings.Count(p.logs.String(), `"outcome":"denied"`); n != 2 {
		t.Errorf("%d were let through to the rule", n)
	}
}

// The limits are in docs/REMOTE-MCP.md too.
func TestTheLimitsThatAreDocumented(t *testing.T) {
	if DefaultLimits != (Limits{Requests: 120, Calls: 20, AtOnce: 3, MaxBytes: 64 << 10, Timeout: 30 * time.Second}) {
		t.Errorf("%+v", DefaultLimits)
	}
}

func TestLimitsAreForEachClient(t *testing.T) {
	p := start(t, func(l *Limits) { l.Calls = 4 }) // two in a row
	a, b := p.as(p.add("a")), p.as(p.add("b"))
	for i := range 3 {
		if r := call(t, a, "search_products", mouse); r.IsError != (i == 2) {
			t.Errorf("call %d: %s", i, text(r))
		}
	}
	if r := call(t, b, "search_products", mouse); r.IsError {
		t.Errorf("the other client pays for it: %s", text(r))
	}
	if p.shop.asked() != 3 {
		t.Errorf("%d searches", p.shop.asked())
	}
}

func TestTooManyRequestsAndTooLong(t *testing.T) {
	p := start(t, func(l *Limits) { l.Requests = 4; l.MaxBytes = 2000 })
	h := bearer(p.add("a"))
	if got := status(t, "POST", p.url+"/mcp", h, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"x":"`+strings.Repeat("x", 3000)+`"}}}`); got < 400 || got >= 500 {
		t.Errorf("a long request: %d", got)
	}
	if got := status(t, "POST", p.url+"/mcp", h, list); got != 200 {
		t.Errorf("the second: %d", got)
	}
	if got := status(t, "POST", p.url+"/mcp", h, list); got != 429 {
		t.Errorf("the third: %d", got)
	}
}

func TestCallsAtTheSameTime(t *testing.T) {
	p := start(t, func(l *Limits) { l.AtOnce = 1 })
	in, out := make(chan struct{}), make(chan struct{})
	p.shop.search = func(ctx context.Context) error {
		select {
		case in <- struct{}{}:
			<-out
		case <-time.After(5 * time.Second): // a second one came through
		}
		return nil
	}
	cs := p.as(p.add("a"))
	first := make(chan *mcp.CallToolResult, 1)
	go func() {
		r, _ := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_products", Arguments: mouse})
		first <- r
	}()
	<-in
	if r := call(t, cs, "search_products", mouse); !r.IsError || !strings.Contains(text(r), "same time") {
		t.Errorf("%s", text(r))
	}
	close(out)
	if r := <-first; r == nil || r.IsError {
		t.Errorf("the first: %+v", r)
	}
	p.shop.mu.Lock()
	p.shop.search = nil
	p.shop.mu.Unlock()
	if r := call(t, cs, "search_products", mouse); r.IsError {
		t.Errorf("its place was not given back: %s", text(r))
	}
}

func TestACallEnds(t *testing.T) {
	p := start(t, func(l *Limits) { l.Timeout = 50 * time.Millisecond })
	p.shop.search = func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return nil
		}
	}
	begin := time.Now()
	if r := call(t, p.as(p.add("a")), "search_products", mouse); !r.IsError || time.Since(begin) > 5*time.Second {
		t.Errorf("after %v: %s", time.Since(begin), text(r))
	}
}

// A stream that waits for news would keep a connection, and count as no call.
func TestOnlyWhatToolsNeedIsAnswered(t *testing.T) {
	p := start(t, nil)
	token := p.add("a")
	for method, want := range map[string]int{
		"tools/list": 200, "server/discover": 200,
		"subscriptions/listen": 404, "resources/list": 404, "prompts/list": 404, "logging/setLevel": 404, "completion/complete": 404,
	} {
		h := bearer(token)
		h.Set("Mcp-Method", method)
		h.Set("Mcp-Protocol-Version", "2026-07-28")
		body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"notifications":{"toolsListChanged":true},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"x","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
		if got := status(t, "POST", p.url+"/mcp", h, body); got != want {
			t.Errorf("%s: %d, want %d", method, got, want)
		}
	}
	if c := p.as(token).InitializeResult().Capabilities; c.Tools == nil || c.Tools.ListChanged {
		t.Errorf("it promises more than it does: %+v", c)
	}
}

func TestAPanicIsOneFailedCall(t *testing.T) {
	p := start(t, nil)
	p.shop.search = func(context.Context) error { panic("secret detail") }
	cs := p.as(p.add("a"))
	if r := call(t, cs, "search_products", mouse); !r.IsError || strings.Contains(text(r), "secret") {
		t.Errorf("%s", text(r))
	}
	if r := call(t, cs, "verify_offer", calls["verify_offer"]); r.IsError {
		t.Errorf("the next: %s", text(r))
	}
}

func TestEachCallIsWrittenDownWithoutWhatWasAsked(t *testing.T) {
	p := start(t, nil)
	cs := p.as(p.add("claude-home"))
	r := call(t, cs, "search_products", map[string]any{"query": "presente para minha avó"})
	run, _ := r.Meta["run_id"].(string)
	// Some clients do not show the _meta of an answer, so it is in the text
	// too, last: who reads the first part as JSON still can.
	if n := len(r.Content); n != 2 || r.Content[1].(*mcp.TextContent).Text != "run_id: "+run || !json.Valid([]byte(r.Content[0].(*mcp.TextContent).Text)) {
		t.Errorf("%d parts: %s", n, text(r))
	}
	if r := call(t, cs, "minha-avó", nil); !strings.Contains(text(r), "run_id: "+r.Meta["run_id"].(string)) {
		t.Errorf("a refusal does not say its run: %s", text(r))
	}
	logs := p.logs.String()
	var line map[string]any
	for l := range strings.Lines(logs) {
		if strings.Contains(l, run) {
			_ = json.Unmarshal([]byte(l), &line)
		}
	}
	if run == "" || line["client"] != "claude-home" || line["tool"] != "search_products" || line["outcome"] != "ok" || line["bytes"] == 0.0 {
		t.Errorf("run %q: %v\n%s", run, line, logs)
	}
	if !strings.Contains(logs, `"outcome":"denied"`) || strings.Contains(logs, "avó") || strings.Contains(logs, "Aurora") {
		t.Errorf("%s", logs)
	}
}

func TestWhoHasNoTokenDoesNotFillTheLog(t *testing.T) {
	p := start(t, nil)
	for range 50 {
		status(t, "POST", p.url+"/mcp", nil, list)
	}
	if n := strings.Count(p.logs.String(), "refused"); n == 0 || n > 10 {
		t.Errorf("%d lines", n)
	}
}

func TestAddRefuses(t *testing.T) {
	dir := t.TempDir()
	file, token := filepath.Join(dir, "clients"), filepath.Join(dir, "token")
	if err := Add(file, "a", token, nil); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(token) //nolint:gosec // G304: a file of this test.
	for name, err := range map[string]error{
		"same name":          Add(file, "a", filepath.Join(dir, "t2"), nil),
		"a token file there": Add(file, "b", token, nil),
		"bad name":           Add(file, "A b", filepath.Join(dir, "t3"), nil),
		"nobody to remove":   Remove(file, "b"),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if now, _ := os.ReadFile(token); !bytes.Equal(now, old) { //nolint:gosec // G304: a file of this test.
		t.Error("the token was written over")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "t[23]")); len(left) > 0 {
		t.Errorf("a token that opens nothing: %v", left)
	}
}

const unseen = "store:nobody-saw-this"

// Nothing that a client from outside finds is stored, so an offer that it has
// just seen is not here. The answer says so, and what to do.
func TestAnOfferThatWasNotKept(t *testing.T) {
	p := start(t, nil)
	cs := p.as(p.add("a"))
	for _, tool := range []string{"get_offer", "price_history"} {
		r := call(t, cs, tool, map[string]any{"id": unseen})
		if got := text(r); !r.IsError || !strings.Contains(got, "404") || !strings.Contains(got, "not kept") || !strings.Contains(got, "verify_offer") || strings.Contains(got, "secret") {
			t.Errorf("%s: %s", tool, got)
		}
	}
}
