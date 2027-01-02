package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/capture"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

const (
	casesDir      = "../../" + defaultCases
	referenceCase = casesDir + "/OCB-BR-HW-001.yaml"
)

func command(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, func(string) string { return "" }, &out, io.Discard)
	return out.String(), err
}

func TestDeterministicRun(t *testing.T) {
	out, err := command(t, "run", "-cases", casesDir, "-case", "OCB-BR-HW-001")
	if err != nil || strings.Contains(out, "FAIL") || !strings.Contains(out, "(paid: 0)") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Real stores are asked only on purpose, and within a budget.
func TestLiveIsNeverAnAccident(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	for _, args := range [][]string{
		{"-mode", "live"},
		{"-mode", "live", "-dir", dir, "-stores", "www.loja.example"},
		{"-mode", "live", "-dir", dir, "-max-requests", "5"},
		{"-mode", "live", "-dir", dir, "-stores", "www.loja.example", "-max-requests", "5", "-gap", "1s"},
		{"-mode", "other", "-dir", dir},
	} {
		if _, err := command(t, append([]string{"run", "-cases", casesDir, "-case", "OCB-BR-HW-001"}, args...)...); err == nil {
			t.Errorf("%v ran", args)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a refused run left files")
	}
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// keepOnePage records the pages of an invented store in dir, as a live run
// would, and returns the one that is known to be right.
func keepOnePage(t *testing.T, dir string) string {
	t.Helper()
	c, err := bench.Load(referenceCase)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	s := c.Scenarios[0]
	rec, err := capture.NewRecorder(bench.NewMarket(s, func() time.Time { return at }), dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	c.Given = []string{s.Steps[0].Offers[0].URL()}
	_, err = bench.Pages(context.Background(), c, bench.World{Mode: "live", Dir: dir, Stores: s.Hosts(), Gap: -1, Refresh: time.Minute,
		Fetcher: func(egress.Config) jsonld.Fetcher { return rec }}, discard())
	if err != nil {
		t.Fatal(err)
	}
	if err := save(dir, "stores.json", s.Hosts()); err != nil {
		t.Fatal(err)
	}
	if err := describe(dir); err != nil {
		t.Fatal(err)
	}
	truth := []bench.Truth{{URL: c.Given[0], Match: true, By: "assistant"}}
	if err := save(dir, "truth.json", truth); err != nil {
		t.Fatal(err)
	}
	return c.Given[0]
}

// Record, replay, review, score: with pages of an invented store.
func TestReplayAndReview(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	page := keepOnePage(t, dir)
	out, err := command(t, "run", "-cases", casesDir, "-case", "OCB-BR-HW-001", "-mode", "replay", "-dir", dir)
	u, _ := url.Parse(page)
	if err != nil || !strings.Contains(out, "1. Mouse Gamer Razer") || !strings.Contains(out, u.Host) || !strings.Contains(out, "P@1 1.00") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := command(t, "review", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, "review", "-dir", dir); err == nil {
		t.Error("a second review replaced the first, which may have answers")
	}
	// A new key would give the answers in the old sheet to other offers.
	sheet, away := filepath.Join(dir, "review.csv"), filepath.Join(dir, "review-1.csv")
	if err := os.Rename(sheet, away); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, "review", "-dir", dir); err == nil {
		t.Error("a second review replaced the key of the first")
	}
	if _, err := os.Stat(sheet); err == nil {
		t.Error("a sheet without a key was left behind")
	}
	if err := os.Rename(away, sheet); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, "score", "-dir", dir); err != nil || !strings.Contains(out, `"reviewed": 0`) {
		t.Errorf("%v\n%s", err, out)
	}
	for _, f := range []string{"pages.json", "review.csv", "review-key.json", "result-replay.json", "manifest.jsonl"} {
		if i, err := os.Stat(filepath.Join(dir, f)); err != nil || i.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, i, err)
		}
	}
}

func TestList(t *testing.T) {
	out, err := command(t, "list", "-cases", casesDir)
	if err != nil || !strings.Contains(out, "OCB-BR-HW-001 ") || !strings.Contains(out, "OCB-BR-GROCERY-008 ") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err = command(t, "list", "-cases", casesDir, "-status", "ready", "-domain", "goods", "-category", "peripherals")
	if err != nil || strings.Count(out, "OCB-BR-") != 2 {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err = command(t, "list", "-cases", casesDir, "-category", "nothing"); err == nil {
		t.Errorf("an empty list looks like an answer: %s", out)
	}
}

// Without a choice every ready case runs.
func TestRunManyCases(t *testing.T) {
	dir := t.TempDir()
	out, err := command(t, "run", "-cases", casesDir, "-dir", dir)
	if err != nil || !strings.Contains(out, "OCB-BR-HW-001") {
		t.Errorf("%v\n%s", err, out)
	}
	for _, id := range []string{"OCB-BR-HW-001", "OCB-BR-HW-007"} {
		if _, err := os.Stat(filepath.Join(dir, id, "result-deterministic.json")); err != nil {
			t.Error(err)
		}
	}
	if _, err := command(t, "run", "-cases", casesDir, "-case", "OCB-BR-HW-002"); err == nil {
		t.Error("a backlog case ran")
	}
	if _, err := command(t, "run", "-cases", casesDir, "-split", "validation", "-mode", "replay", "-dir", dir, "-case", "OCB-BR-HW-001"); err == nil {
		t.Error("a case of another split ran")
	}
}

func TestHeldOutIsUsedOnPurposeAndOnRecord(t *testing.T) {
	top := t.TempDir()
	cases := filepath.Join(top, "cases")
	if err := os.Mkdir(cases, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(referenceCase)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte("split: development"), []byte("split: held_out"), 1)
	if err := os.WriteFile(filepath.Join(cases, "OCB-BR-HW-001.yaml"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, "run", "-cases", cases); err == nil {
		t.Error("a held-out case ran without being asked for")
	}
	if _, err := command(t, "run", "-cases", cases, "-split", "held_out"); err == nil {
		t.Error("a held-out case ran without a reason")
	}
	dir := t.TempDir()
	out, err := command(t, "run", "-cases", cases, "-split", "held_out", "-reason", "release 0.1", "-dir", dir)
	if err != nil || strings.Contains(out, "279 + 15") || !strings.Contains(out, "scenario days") {
		t.Errorf("%v\n%s", err, out)
	}
	kept, err := os.ReadFile(filepath.Join(dir, "result-deterministic.json"))
	if err != nil || bytes.Contains(kept, []byte("279 + 15")) {
		t.Errorf("the kept result has the details: %v", err)
	}
	uses := func(want int, reason string) {
		t.Helper()
		log, err := os.ReadFile(filepath.Join(top, "held-out-log.jsonl"))
		if err != nil || !bytes.Contains(log, []byte(reason)) || !bytes.Contains(log, []byte(`"strategy":"A"`)) || bytes.Count(log, []byte("\n")) != want {
			t.Errorf("%v\n%s", err, log)
		}
	}
	uses(1, "release 0.1")

	// Neither pages kept for development nor a sheet filled in by hand make a
	// held-out case free to look at.
	dir = t.TempDir()
	keepOnePage(t, dir)
	replay := []string{"run", "-cases", cases, "-case", "OCB-BR-HW-001", "-mode", "replay", "-dir", dir}
	if _, err := command(t, replay...); err == nil {
		t.Error("a held-out case was replayed without a reason")
	}
	out, err = command(t, append(replay, "-reason", "release 0.2")...)
	if err != nil || !strings.Contains(out, "held_out") || strings.Contains(out, "Mouse Gamer") {
		t.Errorf("%v\n%s", err, out)
	}
	uses(2, "release 0.2")
	_, err = command(t, "run", "-cases", cases, "-case", "OCB-BR-HW-001", "-mode", "live", "-dir", t.TempDir(), "-stores", "loja.example", "-max-requests", "1")
	if err == nil || !strings.Contains(err.Error(), "-reason") {
		t.Errorf("a held-out case went live without a reason: %v", err)
	}
	filled := "case: OCB-BR-HW-001\nstrategy: G\nsystem: somebody\nhuman_minutes: 20\noffers:\n  - {url: 'https://loja.example/p', item_price: '400.00'}\n"
	if err := os.WriteFile(filepath.Join(dir, "answers-G.yaml"), []byte(filled), 0o600); err != nil {
		t.Fatal(err)
	}
	record := []string{"record", "-cases", cases, "-case", "OCB-BR-HW-001", "-strategy", "G", "-dir", dir}
	if _, err := command(t, record...); err == nil {
		t.Error("a held-out case was recorded without a reason")
	}
	if out, err := command(t, append(record, "-reason", "release 0.3")...); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	uses(3, "release 0.3")
	if kept, err := os.ReadFile(filepath.Join(dir, "result-G.json")); err != nil || bytes.Contains(kept, []byte("loja.example")) {
		t.Errorf("the kept answers have the details: %v", err)
	}
}

// The same case by hand and by the gateway, side by side.
func TestRecordCompareReport(t *testing.T) {
	dir := t.TempDir()
	args := []string{"record", "-cases", casesDir, "-case", "OCB-BR-HW-001", "-strategy", "G", "-dir", dir}
	if out, err := command(t, args...); err != nil || !strings.Contains(out, "answers-G.yaml") {
		t.Fatalf("%v\n%s", err, out)
	}
	path := filepath.Join(dir, "answers-G.yaml")
	if _, err := command(t, args...); err == nil {
		t.Error("an empty sheet became a result")
	}
	filled := "case: OCB-BR-HW-001\nstrategy: G\nsystem: somebody\nhuman_minutes: 20\noffers:\n  - {url: 'https://loja.example/p', item_price: '400.00', shipping: '10.00'}\n"
	if err := os.WriteFile(path, []byte(filled), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, args...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := command(t, "run", "-cases", casesDir, "-case", "OCB-BR-HW-001", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	g, a := filepath.Join(dir, "result-G.json"), filepath.Join(dir, "result-deterministic.json")
	if out, err := command(t, "record", "-result", a, "-human-minutes", "3", "-interventions", "1"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := command(t, "compare", g, a)
	if err != nil || !strings.Contains(out, "Minutes of a person saved: 17") || strings.Contains(out, "Money saved") {
		t.Errorf("%v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "result-other.json"), []byte(`{"case": "OCB-BR-HW-007"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, "report", "-cases", casesDir, "-dir", dir); err == nil {
		t.Error("the results of two cases became one report")
	}
	if err := os.Remove(filepath.Join(dir, "result-other.json")); err != nil {
		t.Fatal(err)
	}
	out, err = command(t, "report", "-cases", casesDir, "-dir", dir)
	if err != nil || !strings.Contains(out, "# OCB-BR-HW-001") || !strings.Contains(out, "a person searching") || !strings.Contains(out, "not judged by a person") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestCompareFailsWhenSomethingWasLost(t *testing.T) {
	dir := t.TempDir()
	old, fresh := bench.Result{Case: "A", Verdicts: []bench.Verdict{{Scenario: "s", Step: 1, Pass: true}}}, bench.Result{Case: "A", Verdicts: []bench.Verdict{{Scenario: "s", Step: 1}}}
	if err := errors.Join(save(dir, "old.json", old), save(dir, "new.json", fresh)); err != nil {
		t.Fatal(err)
	}
	out, err := command(t, "compare", filepath.Join(dir, "old.json"), filepath.Join(dir, "new.json"))
	if err == nil || !strings.Contains(out, "Fails now: s, day 1") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestRunFailsOnANewFailure(t *testing.T) {
	cases := filepath.Join(t.TempDir(), "cases")
	b, err := os.ReadFile(referenceCase)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte("alerts: [below_target]"), []byte("alerts: [price_drop]"), 1)
	if err := errors.Join(os.Mkdir(cases, 0o700), os.WriteFile(filepath.Join(cases, "OCB-BR-HW-001.yaml"), b, 0o600)); err != nil {
		t.Fatal(err)
	}
	out, err := command(t, "run", "-cases", cases)
	if err == nil || !strings.Contains(out, "not met") {
		t.Errorf("%v\n%s", err, out)
	}
	// One that is known is told, and does not stop the run.
	known := "OCB-BR-HW-001:\n  - \"279 + 15 of delivery\"\n"
	if err := os.WriteFile(filepath.Join(cases, "..", "known-failures.yaml"), []byte(known), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, "run", "-cases", cases); err != nil || !strings.Contains(out, "known to fail: 279 + 15") {
		t.Errorf("%v\n%s", err, out)
	}
}
