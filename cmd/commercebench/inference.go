package main

import (
	"errors"
	"fmt"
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
	answers := &inference.Replay{Dir: o.answers}
	run := "commercebench " + time.Now().UTC().Format(time.RFC3339Nano)
	if o.spend != "" {
		most, err := bench.ParseMicroUSD(o.spend)
		if err != nil || most == 0 {
			return nil, errors.Join(errors.New("-spend-up-to-usd is not an amount to spend"), err)
		}
		day, err := bench.ParseMicroUSD(o.spendDay)
		if err != nil {
			return nil, fmt.Errorf("-day-limit-usd: %w", err)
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
