package main

import (
	"bytes"
	"context"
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

const referenceCase = "../../" + defaultCase

func command(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, func(string) string { return "" }, &out, io.Discard)
	return out.String(), err
}

func TestDeterministicRun(t *testing.T) {
	out, err := command(t, "run", "-case", referenceCase)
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
		if _, err := command(t, append([]string{"run", "-case", referenceCase}, args...)...); err == nil {
			t.Errorf("%v ran", args)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a refused run left files")
	}
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// Record, replay, review, score: with pages of an invented store.
func TestReplayAndReview(t *testing.T) {
	c, err := bench.Load(referenceCase)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	s := c.Scenarios[0]
	dir := filepath.Join(t.TempDir(), "run")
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
	out, err := command(t, "run", "-case", referenceCase, "-mode", "replay", "-dir", dir)
	u, _ := url.Parse(c.Given[0])
	if err != nil || !strings.Contains(out, "1. Mouse Gamer Razer") || !strings.Contains(out, u.Host) || !strings.Contains(out, "P@1 1.00") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := command(t, "review", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, "review", "-dir", dir); err == nil {
		t.Error("a second review replaced the first, which may have answers")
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
