package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/inference/anthropic"
)

func (o options) resultName() string {
	if o.strategy == "D" {
		return "result-" + o.mode + "-D.json"
	}
	return "result-" + o.mode + ".json"
}

// meaning returns what makes the model of strategy D, one for each case so
// that each has its own cost, all with one budget. Without an amount to spend
// they only have the kept answers.
func (o options) meaning(getenv func(string) string) (func() *inference.Meaning, error) {
	switch {
	case o.strategy == "A" && o.spend == "":
		return func() *inference.Meaning { return nil }, nil
	case o.strategy == "A":
		return nil, errors.New("strategy A costs nothing: -spend-up-to-usd is for strategy D")
	case o.strategy != "D":
		return nil, fmt.Errorf("strategy %q does not run here: see strategies", o.strategy)
	case !slices.Contains([]string{"low", "medium", "high", "xhigh", "max"}, o.effort):
		return nil, fmt.Errorf("unknown -effort %q", o.effort)
	}
	dir, err := o.answersDir(getenv)
	if err != nil {
		return nil, err
	}
	answers := &inference.Replay{Dir: dir}
	run := "commercebench " + time.Now().UTC().Format(time.RFC3339Nano)
	if o.spend != "" {
		most, err := bench.ParseMicroUSD(o.spend)
		if err != nil || most == 0 {
			return nil, errors.Join(errors.New("-spend-up-to-usd is not an amount to spend"), err)
		}
		day := inference.Ceiling // the ledger has its own
		if o.spendDay != "" {
			if day, err = bench.ParseMicroUSD(o.spendDay); err != nil {
				return nil, fmt.Errorf("-day-limit-usd: %w", err)
			}
		}
		key, ledger := getenv("OCG_ANTHROPIC_API_KEY_FILE"), getenv("OCG_INFERENCE_LEDGER")
		if key == "" || !filepath.IsAbs(ledger) {
			return nil, errors.New("paid answers need OCG_ANTHROPIC_API_KEY_FILE, and in OCG_INFERENCE_LEDGER the full path of the one file where all spending is written down")
		}
		client, err := anthropic.New(key)
		if err != nil {
			return nil, err
		}
		guard, err := inference.NewGuard(client, ledger, inference.Limits{
			TotalMicroUSD: inference.Ceiling, DayMicroUSD: day, TaskMicroUSD: most, CallsPerTask: o.maxCalls, Concurrent: 1,
		})
		if err != nil {
			return nil, err
		}
		answers.Next = guard
	}
	return func() *inference.Meaning {
		return &inference.Meaning{Completer: answers, Model: o.model, Effort: o.effort, Task: run}
	}, nil
}

// dataDir is where this project keeps what has to outlive a working copy.
func dataDir(getenv func(string) string) (string, error) {
	base := getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) { // the specification says to ignore the others
		if base = getenv("HOME"); !filepath.IsAbs(base) {
			return "", errors.New("neither XDG_DATA_HOME nor HOME says where to keep data")
		}
		base = filepath.Join(base, ".local", "share")
	}
	return filepath.Join(base, "opencommerce-gateway"), nil
}

// answersDir is where paid answers are kept. They are not in the repository:
// git removes the ignored files of a worktree with it, and the next one would
// pay for the same answers again.
func (o options) answersDir(getenv func(string) string) (string, error) {
	if o.answers != "" {
		return o.answers, nil
	}
	dir, err := dataDir(getenv)
	if err != nil {
		return "", fmt.Errorf("-answers is needed: %w", err)
	}
	return filepath.Join(dir, "inference", "answers"), nil
}

// runLedger starts a ledger, or says what is in the one there is.
func (o options) runLedger(getenv func(string) string, stdout io.Writer) error {
	if o.ledger != "" {
		total, err := bench.ParseMicroUSD(o.spend)
		if err != nil {
			return fmt.Errorf("-total-limit-usd: %w", err)
		}
		day, err := bench.ParseMicroUSD(o.spendDay)
		if err != nil {
			return fmt.Errorf("-day-limit-usd: %w", err)
		}
		return inference.NewLedger(o.ledger, total, day)
	}
	path := getenv("OCG_INFERENCE_LEDGER")
	if path == "" {
		return errors.New("-new is needed to start a ledger, or OCG_INFERENCE_LEDGER to show one")
	}
	s, err := inference.ReadLedger(path)
	if err != nil {
		return err
	}
	usd := func(micro int64) float64 { return float64(micro) / 1e6 }
	_, err = fmt.Fprintf(stdout, "US$ %.4f of %.2f spent in all, and %.4f of %.2f today (UTC), in %d calls\n",
		usd(s.TotalMicroUSD), usd(s.TotalLimit), usd(s.DayMicroUSD), usd(s.DayLimit), s.Calls)
	return err
}
