package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// Nothing is paid without saying how much, and nothing of a run without a
// model is taken for a result of one.
func TestPaidAnswersAreNeverAnAccident(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte("sk-ant-api-test"), 0o600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(dir, "ledger.jsonl")
	start := []string{"ledger", "-new", ledger, "-total-limit-usd", "10", "-day-limit-usd", "3"}
	for name, args := range map[string][]string{"no limits": start[:3], "no day limit": start[:5], "a day over the total": append(slices.Clone(start[:6]), "11")} {
		if _, err := command(t, args...); err == nil {
			t.Errorf("a ledger was started with %s", name)
		}
	}
	if out, err := command(t, start...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := command(t, start...); err == nil {
		t.Error("the ledger was started again")
	}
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
		"a lost ledger":       {map[string]string{"OCG_ANTHROPIC_API_KEY_FILE": key, "OCG_INFERENCE_LEDGER": ledger + "x"}, []string{"-spend-up-to-usd", "1"}, "ledger"},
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
	var out bytes.Buffer
	if err := run(context.Background(), []string{"ledger"}, func(k string) string { return env[k] }, &out, io.Discard); err != nil || !strings.Contains(out.String(), "US$ 0.0000 of 10.00 spent in all, and 0.0000 of 3.00 today (UTC), in 0 calls") {
		t.Errorf("something was reserved, or the limits are others: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "result-deterministic-D.json")); err == nil {
		t.Error("a run without answers left a result")
	}
}

// A worktree that is removed takes its ignored files with it.
func TestPaidAnswersOutliveTheWorkingCopy(t *testing.T) {
	for name, tc := range map[string]struct {
		o    options
		env  map[string]string
		want string
	}{
		"the standard place": {options{}, map[string]string{"XDG_DATA_HOME": "/data", "HOME": "/home/x"}, "/data/opencommerce-gateway/inference/answers"},
		"by default":         {options{}, map[string]string{"HOME": "/home/x"}, "/home/x/.local/share/opencommerce-gateway/inference/answers"},
		"a relative place":   {options{}, map[string]string{"XDG_DATA_HOME": "data", "HOME": "/home/x"}, "/home/x/.local/share/opencommerce-gateway/inference/answers"},
		"nowhere":            {options{}, nil, ""},
		"another place":      {options{answers: "kept"}, nil, "kept"},
	} {
		got, err := tc.o.answersDir(func(k string) string { return tc.env[k] })
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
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
			time.Sleep(20 * time.Millisecond)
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
	// Kept answers come back at once, but the model did take its time.
	var r bench.Result
	if err := read(dir, "result-deterministic-D.json", &r); err != nil || r.Inference.Replayed != r.Inference.Calls || r.Metrics.LatencyP50 < 20 {
		t.Errorf("%v, %+v, %+v", err, r.Inference, r.Metrics)
	}
}

// A held-out case that was tried is used, even when the model did not answer.
func TestAFailedHeldOutRunIsOnRecord(t *testing.T) {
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
	_, err = command(t, "run", "-cases", cases, "-split", "held_out", "-reason", "release 0.1", "-strategy", "D", "-answers", t.TempDir())
	if err == nil || strings.Contains(err.Error(), "279 + 15") {
		t.Errorf("%v", err)
	}
	log, err := os.ReadFile(filepath.Join(top, "held-out-log.jsonl"))
	if err != nil || !bytes.Contains(log, []byte(`"strategy":"D"`)) || !bytes.Contains(log, []byte(`"failed":true`)) || !bytes.Contains(log, []byte(`"model":"claude-opus-5-6"`)) {
		t.Errorf("%v\n%s", err, log)
	}
}

// The sheet has the offers of every strategy, without saying whose they are.
func TestReviewHasEveryStrategy(t *testing.T) {
	dir := t.TempDir()
	for name, r := range map[string]string{
		"result-live.json":     `{"strategy":"A","mode":"live","answers":[{"query":"q","output":{"pick":{"offer":{"url":"https://a.example/1"}}}}]}`,
		"result-replay.json":   `{"strategy":"A","mode":"replay","answers":[{"query":"q","output":{"pick":{"offer":{"url":"https://again.example/1"}}}}]}`,
		"result-replay-D.json": `{"strategy":"D","mode":"replay","answers":[{"query":"q","output":{"pick":{"offer":{"url":"https://d.example/1"}}}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(r), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := command(t, "review", "-dir", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "review.csv"))
	if err != nil || !bytes.Contains(b, []byte("https://a.example/1")) || !bytes.Contains(b, []byte("https://d.example/1")) || bytes.Contains(b, []byte("again.example")) {
		t.Errorf("%v\n%s", err, b)
	}
}
