package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// Nothing is paid without saying how much, and nothing of a run without a
// model is taken for a result of one.
func TestPaidAnswersAreNeverAnAccident(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(dir, "ledger.jsonl")
	env := map[string]string{"OCG_ANTHROPIC_API_KEY_FILE": key, "OCG_INFERENCE_LEDGER": ledger}
	for name, tc := range map[string]struct {
		env  map[string]string
		args []string
		want string
	}{
		"no amount, all set":  {env, nil, "paid calls are off"},
		"no key":              {map[string]string{"OCG_INFERENCE_LEDGER": ledger}, []string{"-spend-up-to-usd", "1"}, "OCG_ANTHROPIC_API_KEY_FILE"},
		"other tools' key":    {map[string]string{"ANTHROPIC_API_KEY": "k", "OCG_INFERENCE_LEDGER": ledger}, []string{"-spend-up-to-usd", "1"}, "OCG_ANTHROPIC_API_KEY_FILE"},
		"no ledger":           {map[string]string{"OCG_ANTHROPIC_API_KEY_FILE": key}, []string{"-spend-up-to-usd", "1"}, "OCG_INFERENCE_LEDGER"},
		"a ledger per folder": {map[string]string{"OCG_ANTHROPIC_API_KEY_FILE": key, "OCG_INFERENCE_LEDGER": "ledger.jsonl"}, []string{"-spend-up-to-usd", "1"}, "full path"},
		"zero":                {env, []string{"-spend-up-to-usd", "0"}, "not an amount"},
		"negative":            {env, []string{"-spend-up-to-usd", "-1"}, "not an amount"},
		"too little":          {env, []string{"-spend-up-to-usd", "0.000001"}, "budget"},
		"day limit":           {env, []string{"-spend-up-to-usd", "1", "-day-limit-usd", "0"}, "budget"},
		"no calls":            {env, []string{"-spend-up-to-usd", "1", "-max-calls", "0"}, "budget"},
		"unknown model":       {env, []string{"-spend-up-to-usd", "1", "-model", "other"}, "price of model"},
		"strategy A":          {env, []string{"-spend-up-to-usd", "1", "-strategy", "A"}, "costs nothing"},
		"strategy C":          {env, []string{"-strategy", "C"}, "does not run here"},
	} {
		args := append([]string{"run", "-cases", casesDir, "-case", "OCB-BR-HW-001", "-strategy", "D", "-answers", filepath.Join(dir, "answers"), "-dir", filepath.Join(dir, "out")}, tc.args...)
		var out bytes.Buffer
		err := run(context.Background(), args, func(k string) string { return tc.env[k] }, &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if b, err := os.ReadFile(ledger); err == nil && len(b) > 0 {
		t.Errorf("something was reserved: %s", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "result-deterministic-D.json")); err == nil {
		t.Error("a run without answers left a result")
	}
}

// With kept answers, strategy D runs offline next to strategy A.
func TestStrategyDFromKeptAnswers(t *testing.T) {
	c, err := bench.Load(referenceCase)
	if err != nil {
		t.Fatal(err)
	}
	dir, answers := t.TempDir(), t.TempDir()
	number := regexp.MustCompile(`"n":(\d+)`)
	m := &inference.Meaning{Model: "claude-opus-5-6", Effort: "medium", Completer: &inference.Replay{Dir: answers, Next: inference.Func(
		func(_ context.Context, r inference.Request) (inference.Response, error) {
			var as []string
			for _, n := range number.FindAllStringSubmatch(r.Input, -1) {
				as = append(as, `{"n":`+n[1]+`,"answer":"different"}`)
			}
			return inference.Response{Output: []byte(`{"answers":[` + strings.Join(as, ",") + `]}`), CostMicroUSD: 1000}, nil
		})}}
	if _, err := bench.Deterministic(context.Background(), c, m, discard()); err != nil {
		t.Fatal(err)
	}
	args := []string{"run", "-cases", casesDir, "-case", c.ID, "-dir", dir}
	if out, err := command(t, args...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := command(t, append(args, "-strategy", "D", "-answers", answers)...)
	if err != nil || !strings.Contains(out, "strategy D") || !strings.Contains(out, "claude-opus-5-6") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = command(t, "compare", filepath.Join(dir, "result-deterministic.json"), filepath.Join(dir, "result-deterministic-D.json"))
	if err == nil || !strings.Contains(out, "D deterministic") || !strings.Contains(out, "Fails now") {
		t.Errorf("%v\n%s", err, out)
	}
}
