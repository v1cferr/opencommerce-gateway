package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/capture"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/reviewui"
)

// keepPilot keeps the pages of an invented store for a set of one request.
func keepPilot(t *testing.T, split string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	set := "schema_version: commercebench-pilot/v1\nversion: 1\nsplit: " + split + "\nneeds:\n  - {id: PD-01, topics: [exact], request: quero um mouse, rules: [o certo], ask: {query: mouse exemplo viper}}\n"
	path := filepath.Join(t.TempDir(), "set.yaml")
	if err := os.WriteFile(path, []byte(set), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, "pilot", "check", "-set", path); err != nil || !strings.Contains(out, "1 requests, "+split) {
		t.Fatalf("%v\n%s", err, out)
	}
	p, err := bench.LoadPilot(path)
	if err != nil {
		t.Fatal(err)
	}
	s := bench.Scenario{Steps: []bench.Step{{Offers: []bench.Offer{{Page: "loja.example/p/mouse-exemplo-viper", Title: "Mouse Exemplo Viper", Price: "100.00"}}}}}
	rec, err := capture.NewRecorder(bench.NewMarket(s, time.Now), dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bench.RunPilot(context.Background(), p, bench.World{Mode: "live", Dir: dir, Stores: s.Hosts(), Gap: -1, Refresh: time.Minute,
		Fetcher: func(egress.Config) jsonld.Fetcher { return rec }}, discard()); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"stores.json": s.Hosts(), "capture.json": kept{p.Name(), p.Split}} {
		if err := save(dir, name, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, setFile), []byte(set), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPilotFromPagesToScore(t *testing.T) {
	dir := keepPilot(t, bench.Development)
	if _, err := command(t, "pilot", "review", "-dir", dir); err == nil {
		t.Error("a review without a result")
	}
	if out, err := command(t, "pilot", "run", "-dir", dir); err != nil || !strings.Contains(out, "1 requests, 1 with something to recommend, 0 failed") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := command(t, "pilot", "run", "-dir", dir, "-strategy", "D", "-estimate"); err != nil || !strings.Contains(out, "1 questions to claude-opus-5-6. Nothing was asked") {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := command(t, "pilot", "run", "-dir", dir, "-strategy", "D", "-answers", t.TempDir()); err == nil {
		t.Error("strategy D ran without answers and without an amount to spend")
	}
	if _, err := os.Stat(filepath.Join(dir, "result-D.json")); err == nil {
		t.Error("an incomplete run was kept")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := run(ctx, []string{"pilot", "review", "-dir", dir}, func(string) string { return "" }, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var s reviewui.Sheet
	if err := read(dir, "sheet.json", &s); err != nil || len(s.Queries[0].Items) != 1 {
		t.Fatalf("%v, %+v", err, s)
	}
	a := reviewui.Answers{Sheet: s.ID, Items: map[string]reviewui.ItemAnswer{s.Queries[0].Items[0].ID: {Matches: reviewui.Yes}}}
	if err := save(dir, "answers.json", a); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, "pilot", "score", "-dir", dir); err != nil || !strings.Contains(out, "1.00 over 1") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestHeldOutPilotNeedsAReason(t *testing.T) {
	dir := keepPilot(t, bench.HeldOut)
	if _, err := command(t, "pilot", "run", "-dir", dir); err == nil {
		t.Fatal("held-out requests were used without a reason")
	}
	out, err := command(t, "pilot", "run", "-dir", dir, "-reason", "the end of the pilot")
	if err != nil || strings.Contains(out, "mouse") || strings.Contains(out, "Viper") {
		t.Errorf("%v\n%s", err, out)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "held-out-log.jsonl")); err != nil || !strings.Contains(string(b), "the end of the pilot") {
		t.Errorf("%v\n%s", err, b)
	}
}

func TestPilotCaptureIsBounded(t *testing.T) {
	set := "../../benchmarks/commercebench-br/pilot/development.yaml"
	for name, args := range map[string][]string{"no stores": {"-max-requests", "5"}, "no limit": {"-stores", "loja.example"}, "too fast": {"-stores", "loja.example", "-max-requests", "5", "-gap", "1s"}} {
		dir := filepath.Join(t.TempDir(), "run")
		if _, err := command(t, append([]string{"pilot", "capture", "-set", set, "-dir", dir}, args...)...); err == nil || !strings.Contains(err.Error(), "live needs") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestListsKeepTheirAge(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "lists")
	old := time.Now().Add(-100 * time.Hour).Truncate(time.Second)
	path := filepath.Join(from, "loja.example.urls")
	if err := os.WriteFile(path, []byte("https://loja.example/p/1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := copyLists(from, to); err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(filepath.Join(to, "loja.example.urls")); err != nil || !i.ModTime().Equal(old) {
		t.Errorf("%v, %v", i, err)
	}
}
