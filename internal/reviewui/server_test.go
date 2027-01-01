package reviewui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// page is a running review and a browser without JavaScript.
type page struct {
	t    *testing.T
	base string
	path string
	stop func() error
}

func open(t *testing.T, s Sheet, path string) page {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- Serve(ctx, l, s, path) }()
	stop := sync.OnceValue(func() error {
		cancel()
		http.DefaultClient.CloseIdleConnections()
		select {
		case err := <-ended:
			return err
		case <-time.After(20 * time.Second):
			return errors.New("did not stop")
		}
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	return page{t, "http://" + l.Addr().String(), path, stop}
}

func openNew(t *testing.T) page {
	return open(t, testSheet(), filepath.Join(t.TempDir(), "answers.json"))
}

// reply is a response whose body was read.
type reply struct {
	StatusCode int
	Header     http.Header
}

// do sends a request and does not follow redirects. A header called Host
// replaces the one of the address.
func (p page) do(method, path, body string, header ...string) (reply, string) {
	p.t.Helper()
	req, err := http.NewRequest(method, p.base+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
			continue
		}
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return reply{res.StatusCode, res.Header}, string(b)
}

func (p page) get(path string, header ...string) string {
	p.t.Helper()
	res, body := p.do(http.MethodGet, path, "", header...)
	if res.StatusCode != http.StatusOK {
		p.t.Fatalf("GET %s: %d\n%s", path, res.StatusCode, body)
	}
	return body
}

var tokenField = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func (p page) token() string {
	p.t.Helper()
	m := tokenField.FindStringSubmatch(p.get("/q?id=gpu"))
	if m == nil {
		p.t.Fatal("no token in the form")
	}
	return m[1]
}

func (p page) post(query, form string, header ...string) reply {
	p.t.Helper()
	res, _ := p.do(http.MethodPost, "/q?id="+query, "csrf="+p.token()+"&"+form, header...)
	return res
}

func (p page) saved() Answers {
	p.t.Helper()
	a, err := LoadAnswers(p.path, testSheet())
	if err != nil {
		p.t.Fatal(err)
	}
	return a
}

func TestSaveResumeAndClear(t *testing.T) {
	p := openNew(t)
	res := p.post("gpu", "go=next&matches.a=yes&would_buy.a=unsure&note.a=boa&clear=yes")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/q?id=list" {
		t.Fatalf("%d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	if a := p.saved(); a.Items["a"] != (ItemAnswer{Yes, Unsure, "boa"}) || a.Queries["gpu"].Clear != Yes || time.Since(a.Updated) > time.Minute {
		t.Errorf("saved %+v", a)
	}
	if err := p.stop(); err != nil {
		t.Fatal(err)
	}

	p = open(t, testSheet(), p.path)
	body := p.get("/q?id=gpu")
	for _, want := range []string{
		`name="matches.a" value="yes" checked`, `name="was.matches.a" value="yes"`,
		`name="would_buy.a" value="unsure" checked`, `name="matches.b" value="" checked`, ">\nboa</textarea>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("after a restart, no %s", want)
		}
	}
	if index := p.get("/"); !strings.Contains(index, "2 de 3") || !strings.Contains(index, `href="/q?id=list"`) {
		t.Errorf("index: %s", index)
	}
	p.post("gpu", "go=next&matches.a=&was.matches.a=yes&would_buy.a=no&was.would_buy.a=unsure&note.a=boa&was.note.a=boa")
	if a := p.saved(); a.Items["a"] != (ItemAnswer{"", No, "boa"}) {
		t.Errorf("cleared: %+v", a)
	}
}

func TestWhereAFormLeads(t *testing.T) {
	p := openNew(t)
	for _, tc := range []struct{ query, next, want string }{
		{"gpu", "next", "/q?id=list"}, {"list", "prev", "/q?id=gpu"}, {"none", "next", "/done"}, {"gpu", "prev", "/"}, {"list", "list", "/"},
	} {
		if got := p.post(tc.query, "go="+tc.next).Header.Get("Location"); got != tc.want {
			t.Errorf("%s, %s: to %q, want %q", tc.query, tc.next, got, tc.want)
		}
	}
	if res := p.post("gpu", "go=stay&matches.b=no"); res.StatusCode != http.StatusNoContent || p.saved().Items["b"].Matches != No {
		t.Errorf("autosave: %d", res.StatusCode)
	}
	if res := p.post("gpu", "go=https://evil.example"); res.StatusCode != http.StatusBadRequest {
		t.Errorf("elsewhere: %d", res.StatusCode)
	}
}

func TestLastPage(t *testing.T) {
	p := openNew(t)
	p.post("gpu", "go=next&matches.a=yes&matches.b=no&clear=yes")
	p.post("list", "go=next&matches.c=yes")
	body := p.get("/done")
	if !strings.Contains(body, "2") || !strings.Contains(body, `href="/q?id=list"`) || !strings.Contains(body, `href="/q?id=none"`) || strings.Contains(body, `href="/q?id=gpu"`) {
		t.Errorf("what is missing: %s", body)
	}
	p.post("list", "go=next&clear=yes")
	p.post("none", "go=next&clear=no")
	body = p.get("/done")
	if !strings.Contains(body, "commercebench pilot score") || !strings.Contains(body, "Ctrl") || strings.Contains(body, `href="/q?id=list"`) {
		t.Errorf("finished: %s", body)
	}
}

func TestStoreTextIsOnlyText(t *testing.T) {
	const script = `<script>alert(1)</script>`
	s := Sheet{ID: "s", Queries: []Query{{ID: `q"&<`, Request: script, Rules: []string{script}, Items: []Item{
		{ID: `i"><img src=x>`, Need: script, Title: `"><img src=x onerror=alert(1)>` + script, URL: "javascript:alert(1)", Seller: script, Facts: []Fact{{script, `" onload="x`}}},
		{ID: "data", Title: "t", URL: "data:text/html," + script},
		{ID: "user", Title: "t", URL: "https://loja.example@evil.example/"},
		{ID: "none", Title: "", URL: ""},
		{ID: "relative", Title: "t", URL: "//evil.example/x"},
		{ID: "good", Title: "t", URL: `https://loja.example/p?a=1&b="><script>x</script>`},
		{ID: "plain", Title: "t", URL: "http://loja.example/"},
	}}}}
	p := open(t, s, filepath.Join(t.TempDir(), "answers.json"))
	id := url.QueryEscape(s.Queries[0].ID)
	body := p.get("/q?id=" + id)
	for _, bad := range []string{"<script>alert", "<script>x", "<img", `href="javascript`, `href="data`, `href="//`, "evil.example/\"", `" onload="x`, "ZgotmplZ"} {
		if strings.Contains(body, bad) {
			t.Errorf("the page has %s", bad)
		}
	}
	links := regexp.MustCompile(`<a [^>]*href="http[^>]*>`).FindAllString(body, -1)
	if len(links) != 2 {
		t.Errorf("links to stores: %q", links)
	}
	for _, l := range links {
		if !strings.Contains(l, `rel="noreferrer noopener"`) || !strings.Contains(l, `target="_blank"`) {
			t.Errorf("link %s", l)
		}
	}
	if index := p.get("/"); strings.Contains(index, script) || !strings.Contains(index, `href="/q?id=q%22%26%3c"`) {
		t.Errorf("index: %s", index)
	}
	m := tokenField.FindStringSubmatch(body)
	form := url.Values{"csrf": {m[1]}, "go": {"next"}, "matches." + s.Queries[0].Items[0].ID: {"yes"}, "note.good": {"</textarea>" + script}}
	if res, _ := p.do(http.MethodPost, "/q?id="+id, form.Encode()); res.StatusCode != http.StatusSeeOther {
		t.Errorf("odd IDs: %d", res.StatusCode)
	}
	if strings.Contains(p.get("/q?id="+id), "</textarea><script>") {
		t.Error("a note left its field")
	}
}

func TestOnlyThisMachine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answers.json")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := Serve(ctx, l, testSheet(), path); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Errorf("0.0.0.0: %v", err)
	}
	if _, err := l.Accept(); err == nil {
		t.Error("the refused listener was left open")
	}
	if l, err := net.Listen("unix", filepath.Join(t.TempDir(), "s")); err == nil {
		if Serve(ctx, l, testSheet(), path) == nil {
			t.Error("unix socket accepted")
		}
	}
}

func TestHostIsChecked(t *testing.T) {
	p := openNew(t)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(p.base, "http://"))
	for host, want := range map[string]int{
		"127.0.0.1:" + port: http.StatusOK, "localhost:" + port: http.StatusOK, "LOCALHOST:" + port: http.StatusOK, "[::1]:" + port: http.StatusOK,
		"evil.example:" + port: http.StatusForbidden, "localhost.evil.example:" + port: http.StatusForbidden, "0.0.0.0:" + port: http.StatusForbidden,
		"192.168.0.10:" + port: http.StatusForbidden, "127.0.0.1": http.StatusForbidden, "127.0.0.1:1": http.StatusForbidden, "localhost": http.StatusForbidden,
	} {
		for _, path := range []string{"/", "/q?id=gpu", "/assets/style.css"} {
			if res, _ := p.do(http.MethodGet, path, "", "Host", host); res.StatusCode != want {
				t.Errorf("%s with Host %s: %d, want %d", path, host, res.StatusCode, want)
			}
		}
	}
}

func TestOnlyThePageCanPost(t *testing.T) {
	p := openNew(t)
	token := p.token()
	with := "csrf=" + token + "&go=next&matches.a=yes"
	for _, tc := range []struct {
		name, body string
		header     []string
		want       int
	}{
		{"no token", "go=next&matches.a=yes", nil, http.StatusForbidden},
		{"another token", "csrf=x&go=next&matches.a=yes", nil, http.StatusForbidden},
		{"two tokens", with + "&csrf=x", nil, http.StatusForbidden},
		{"another site", with, []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example"}, http.StatusForbidden},
		{"another port", with, []string{"Sec-Fetch-Site", "same-site", "Origin", "http://127.0.0.1:1"}, http.StatusForbidden},
		{"only Origin", with, []string{"Origin", "https://evil.example"}, http.StatusForbidden},
		{"https", with, []string{"Origin", strings.Replace(p.base, "http", "https", 1)}, http.StatusForbidden},
		{"Origin that differs", with, []string{"Sec-Fetch-Site", "same-origin", "Origin", "https://evil.example"}, http.StatusForbidden},
		{"frame without origin", with, []string{"Origin", "null"}, http.StatusForbidden},
		{"sandbox", with, []string{"Sec-Fetch-Site", "cross-site", "Origin", "null"}, http.StatusForbidden},
		{"JSON", `{}`, []string{"Content-Type", "application/json"}, http.StatusForbidden},
		{"unknown offer", "csrf=" + token + "&go=next&matches.z=yes", nil, http.StatusBadRequest},
		{"unknown value", "csrf=" + token + "&go=next&matches.a=maybe", nil, http.StatusBadRequest},
		{"too large", with + "&note.a=" + strings.Repeat("a", maxBody), nil, http.StatusRequestEntityTooLarge},
	} {
		if res, body := p.do(http.MethodPost, "/q?id=gpu", tc.body, tc.header...); res.StatusCode != tc.want {
			t.Errorf("%s: %d, want %d\n%s", tc.name, res.StatusCode, tc.want, body)
		}
	}
	if _, err := os.Stat(p.path); err == nil {
		t.Fatal("a refused request was saved")
	}
	if res, _ := p.do(http.MethodPost, "/q?id=zzz", with); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown query: %d", res.StatusCode)
	}
	// Referrer-Policy: no-referrer makes a browser send "null" with the
	// page's own forms; Sec-Fetch-Site is what tells them apart.
	for _, origin := range []string{"null", p.base} {
		if res, _ := p.do(http.MethodPost, "/q?id=gpu", with, "Sec-Fetch-Site", "same-origin", "Origin", origin); res.StatusCode != http.StatusSeeOther {
			t.Errorf("own form with Origin %s: %d", origin, res.StatusCode)
		}
	}
}

func TestHeaders(t *testing.T) {
	p := openNew(t)
	for path, want := range map[string]int{"/": 200, "/q?id=gpu": 200, "/done": 200, "/assets/style.css": 200, "/assets/script.js": 200, "/q?id=zzz": 404, "/q": 404, "/nothing": 404, "/assets/": 404} {
		res, _ := p.do(http.MethodGet, path, "")
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, res.StatusCode, want)
		}
		csp := res.Header.Get("Content-Security-Policy")
		for _, d := range []string{"default-src 'none'", "style-src 'self'", "script-src 'self'", "form-action 'self'", "base-uri 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, d) {
				t.Errorf("%s: no %s", path, d)
			}
		}
		if h := res.Header; h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", path, h)
		}
	}
}

// Each of many requests at once answers one offer of the same query.
func TestConcurrentSaves(t *testing.T) {
	const n = 40
	s := Sheet{ID: "s", Queries: []Query{{ID: "gpu"}}}
	for i := range n {
		s.Queries[0].Items = append(s.Queries[0].Items, Item{ID: fmt.Sprint(i)})
	}
	p := open(t, s, filepath.Join(t.TempDir(), "answers.json"))
	token := p.token()
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			body := fmt.Sprintf("csrf=%s&go=stay&matches.%d=yes", token, i)
			res, err := http.Post(p.base+"/q?id=gpu", "application/x-www-form-urlencoded", strings.NewReader(body))
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusNoContent {
				t.Errorf("%d: %d", i, res.StatusCode)
			}
		})
	}
	wg.Wait()
	a, err := LoadAnswers(p.path, s)
	if err != nil || len(a.Items) != n {
		t.Errorf("%d of %d answers, %v", len(a.Items), n, err)
	}
}

func TestLanguage(t *testing.T) {
	p := openNew(t)
	for accept, lang := range map[string]string{
		"": "pt-BR", "pt-BR,pt;q=0.9,en;q=0.8": "pt-BR", "en-US,en;q=0.9": "en", "en;q=0.5,pt;q=0.9": "pt-BR",
		"en,pt": "en", "pt,en": "pt-BR", "de": "pt-BR", "de,en;q=0.1": "en", "en;q=0": "pt-BR", "en;q=x,;;,": "pt-BR", "EN-gb": "en",
	} {
		for _, path := range []string{"/", "/q?id=gpu", "/done"} {
			if body := p.get(path, "Accept-Language", accept); !strings.Contains(body, `<html lang="`+lang+`">`) {
				t.Errorf("%q, %s: not in %s", accept, path, lang)
			}
		}
	}
	for _, w := range []words{portuguese, english} {
		v := reflect.ValueOf(w)
		for i := range v.NumField() {
			if v.Field(i).IsZero() {
				t.Errorf("%s: no words for %s", w.Lang, v.Type().Field(i).Name)
			}
		}
	}
}

func TestNothingFound(t *testing.T) {
	body := openNew(t).get("/q?id=none", "Accept-Language", "en")
	if !strings.Contains(body, english.NothingFound) || !strings.Contains(body, `name="clear"`) {
		t.Errorf("a query without offers: %s", body)
	}
}

func TestServeRefuses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "answers.json")
	serve := func(s Sheet, path string) error {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return Serve(ctx, l, s, path)
	}
	if err := serve(Sheet{}, path); err == nil {
		t.Error("an empty sheet was served")
	}
	if err := serve(testSheet(), filepath.Join(dir, "missing", "a.json")); err == nil {
		t.Error("a folder that does not exist was found only when saving")
	}
	p := open(t, testSheet(), path)
	p.post("gpu", "go=next&matches.a=yes")
	if err := serve(testSheet(), path); err == nil || !strings.Contains(err.Error(), "another") {
		t.Errorf("two reviews of the same folder: %v", err)
	}
	if err := p.stop(); err != nil {
		t.Fatal(err)
	}
	other := testSheet()
	other.ID = "sheet-2"
	if err := serve(other, path); err == nil || !strings.Contains(err.Error(), "sheet-1") {
		t.Errorf("answers about another sheet: %v", err)
	}
}

func TestFailedSaveIsSaid(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := open(t, testSheet(), filepath.Join(dir, "answers.json"))
	p.get("/") // it has started
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if res := p.post("gpu", "go=next&matches.a=yes"); res.StatusCode != http.StatusInternalServerError {
		t.Errorf("%d", res.StatusCode)
	}
	if body := p.get("/q?id=gpu"); strings.Contains(body, `name="matches.a" value="yes" checked`) {
		t.Error("shows an answer that was not saved")
	}
}

func TestStopsWhenAsked(t *testing.T) {
	p := openNew(t)
	p.post("gpu", "go=next&matches.a=yes")
	if err := p.stop(); err != nil {
		t.Fatal(err)
	}
	if res, err := http.Get(p.base); err == nil {
		_ = res.Body.Close()
		t.Error("still answers")
	}
}

// A person who stops in the middle has to see how much is left, on every page.
func TestWhatIsLeft(t *testing.T) {
	p := openNew(t)
	p.post("gpu", "go=stay&matches.a=yes&would_buy.b=no&clear=yes") // buying is optional: two of six
	for path, want := range map[string]string{
		"/":          "Faltam 4 de 6 respostas",
		"/q?id=gpu":  "Faltam 4 de 6 respostas",
		"/q?id=none": "Faltam 4 de 6 respostas",
		"/done":      "Faltam 4 de 6 respostas",
	} {
		if body := p.get(path); !strings.Contains(body, want) {
			t.Errorf("%s does not say %q", path, want)
		}
	}
	// For the script: what is left on the other pages, and which questions count.
	body := p.get("/q?id=gpu")
	if !strings.Contains(body, `data-others="3"`) {
		t.Error("the page does not say how much is left elsewhere")
	}
	if n := strings.Count(body, "<fieldset data-counts>"); n != 3 {
		t.Errorf("%d questions count, want two offers and the request", n)
	}
	p.post("gpu", "go=stay&matches.b=no")
	p.post("list", "go=stay&matches.c=unsure&clear=yes")
	if body := p.get("/"); !strings.Contains(body, "Falta 1 de 6 respostas") {
		t.Error("the list does not say that one is left")
	}
	p.post("none", "go=stay&clear=yes")
	if body := p.get("/"); !strings.Contains(body, "Todas as 6 respostas foram dadas") {
		t.Error("the list does not say that nothing is left")
	}
}

func TestHowToAnswer(t *testing.T) {
	p := openNew(t)
	open := `<details class="guide" open>`
	if body := p.get("/"); !strings.Contains(body, open) || !strings.Contains(body, "esgotada") || !strings.Contains(body, "Limite de preço") {
		t.Error("the first page does not explain how to answer")
	}
	// Each of these once made a literal reader refuse the right product.
	for _, w := range []string{"parcelas ou o frete falam da resposta", "embalagem menor que o pedido serve", "peça que esteja disponível"} {
		if !strings.Contains(strings.Join(portuguese.Guide, " "), w) {
			t.Errorf("the guide does not say: %s", w)
		}
	}
	p.post("gpu", "go=stay&matches.a=yes")
	if body := p.get("/"); strings.Contains(body, open) || !strings.Contains(body, `<details class="guide">`) {
		t.Error("the guide is in the way of a person who already started, or is gone")
	}
	if body := p.get("/q?id=gpu"); !strings.Contains(body, `<details class="guide">`) {
		t.Error("the guide is not at hand while answering")
	}
}

// The result names the strategies. Seen between two sets, it spoils the second.
func TestTheResultWaitsForTheOtherSets(t *testing.T) {
	p := openNew(t)
	p.post("gpu", "go=stay&matches.a=yes&matches.b=no&clear=yes")
	p.post("list", "go=stay&matches.c=yes&clear=yes")
	p.post("none", "go=stay&clear=yes")
	body := p.get("/done")
	other, score := strings.Index(body, "outro conjunto"), strings.Index(body, "pilot score")
	if other < 0 || score < 0 || other > score {
		t.Errorf("the last page tells the result before the other sets: %d, %d", other, score)
	}
}
