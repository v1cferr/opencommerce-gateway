package capture

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/egress"
)

type site map[string]egress.Response

func (s site) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	r, ok := s[raw]
	if !ok {
		return r, errors.New("no route")
	}
	return r, nil
}

func TestReplaysWhatWasRecorded(t *testing.T) {
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	to, _ := url.Parse("https://loja.example/novo")
	from, _ := url.Parse("https://loja.example/gone")
	s := site{
		"https://loja.example/velho": {URL: to, StatusCode: 200, Body: []byte("<p>oi</p>"), FetchedAt: at},
		"https://loja.example/gone":  {URL: from, StatusCode: 404, FetchedAt: at.Add(time.Minute)},
	}
	dir := filepath.Join(t.TempDir(), "run")
	rec, err := NewRecorder(s, dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, u := range []string{"https://loja.example/velho", "https://loja.example/gone"} {
		if _, err := rec.Get(ctx, u, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rec.With(s).Get(ctx, "https://loja.example/x", nil); err == nil || errors.Is(err, ErrBudget) {
		t.Errorf("a failed request: %v", err)
	}
	if _, err := rec.Get(ctx, "https://loja.example/velho", nil); !errors.Is(err, ErrBudget) || rec.Requests() != 3 {
		t.Errorf("over the budget: %v after %d", err, rec.Requests())
	}

	rep, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if _, err := rep.Get(ctx, "https://loja.example/velho", func(context.Context, *url.URL) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("the redirect was not checked: %v", err)
	}
	r, err := rep.Get(ctx, "https://loja.example/velho", nil)
	if err != nil || string(r.Body) != "<p>oi</p>" || r.URL.String() != to.String() || !r.FetchedAt.Equal(at) {
		t.Errorf("replayed %+v, %v", r, err)
	}
	if r, err := rep.Get(ctx, "https://loja.example/gone", nil); err != nil || r.StatusCode != 404 {
		t.Errorf("replayed %+v, %v", r, err)
	}
	if _, err := rep.Get(ctx, "https://loja.example/x", nil); !errors.Is(err, ErrNotCaptured) {
		t.Errorf("not captured: %v", err)
	}
	if !rep.Time().Equal(at.Add(time.Minute)) {
		t.Errorf("time = %v", rep.Time())
	}

	// Private: nobody else reads it, Git ignores it, and edits are noticed.
	_ = filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err != nil || i.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v %v", p, i.Mode(), err)
		}
		return nil
	})
	if b, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(b) != "*\n" {
		t.Errorf(".gitignore = %q", b)
	}
	if err := os.WriteFile(filepath.Join(dir, rep.Entries()["https://loja.example/velho"].File), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rep.Get(ctx, "https://loja.example/velho", nil); err == nil {
		t.Error("replayed a page that was edited")
	}
	if err := os.WriteFile(filepath.Join(dir, manifest), []byte(`{"url":"https://a.example/","file":"../../etc/passwd"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("opened a manifest that points outside its folder")
	}
}

func TestDescribe(t *testing.T) {
	p := Describe(Entry{URL: "https://loja.example/p", SHA256: "x"}, []byte(`<title> Mouse </title><link rel="canonical" href="https://loja.example/mouse">
<meta property="og:title" content="Mouse M3"><meta name="description" content="Com fio"><meta property="og:title" content="outro">
<script type="application/ld+json">{ "@type": "Product" }</script><script type="application/ld+json">{ broken</script><span itemprop="sku"> 9 </span>`))
	if p.Title != "Mouse" || p.Canonical != "https://loja.example/mouse" || p.Meta["og:title"] != "Mouse M3" || p.Meta["description"] != "Com fio" ||
		len(p.JSONLD) != 1 || string(p.JSONLD[0]) != `{"@type":"Product"}` || p.BrokenBlock != 1 || p.Microdata["sku"] != "9" {
		t.Errorf("%+v", p)
	}
}

func TestDoesNotTakeOverAFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("bin/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRecorder(site{}, dir, 1); err == nil {
		t.Error("a folder of something else was used")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(b) != "bin/\n" {
		t.Errorf(".gitignore = %q", b)
	}
}

// hops redirects n times before it answers.
type hops int

func (h hops) Get(ctx context.Context, raw string, check egress.RedirectCheck) (egress.Response, error) {
	to, _ := url.Parse(raw)
	for range h {
		if err := check(ctx, to); err != nil {
			return egress.Response{}, err
		}
	}
	return egress.Response{URL: to, StatusCode: 200}, nil
}

// The budget is what the stores see: a redirect is one more request.
func TestRedirectsCount(t *testing.T) {
	ctx := context.Background()
	rec, err := NewRecorder(hops(2), t.TempDir(), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Get(ctx, "https://loja.example/a", nil); err != nil || rec.Requests() != 3 {
		t.Errorf("%d requests, %v", rec.Requests(), err)
	}
	if _, err := rec.Get(ctx, "https://loja.example/b", nil); !errors.Is(err, ErrBudget) || rec.Requests() != 4 {
		t.Errorf("%d requests, %v", rec.Requests(), err)
	}
	// One that is refused is not made.
	rec, err = NewRecorder(hops(1), t.TempDir(), 4)
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if _, err := rec.Get(ctx, "https://loja.example/a", func(context.Context, *url.URL) error { return refused }); !errors.Is(err, refused) || rec.Requests() != 1 {
		t.Errorf("%d requests, %v", rec.Requests(), err)
	}
}

// A folder that came from elsewhere may have a link to any file of its reader.
func TestReplayStaysInItsFolder(t *testing.T) {
	top := t.TempDir()
	dir := filepath.Join(top, "run")
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(
		os.WriteFile(filepath.Join(top, "secret"), []byte("secret"), 0o600),
		os.Symlink(filepath.Join(top, "secret"), filepath.Join(dir, "pages", "ln")),
		os.WriteFile(filepath.Join(dir, manifest), []byte(`{"url":"https://loja.example/","status":200,"file":"pages/ln"}`+"\n"), 0o600),
	); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := r.Get(context.Background(), "https://loja.example/", nil); err == nil {
		t.Errorf("it read %q", resp.Body)
	}
}

func TestProtect(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	for range 2 {
		if err := Protect(dir); err != nil {
			t.Fatal(err)
		}
	}
	ignore := filepath.Join(dir, ".gitignore")
	if b, err := os.ReadFile(ignore); err != nil || string(b) != "*\n" {
		t.Errorf("%q, %v", b, err)
	}
	if err := os.WriteFile(ignore, []byte("bin/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Protect(dir); err == nil {
		t.Error("the folder of something else was taken")
	}
}
