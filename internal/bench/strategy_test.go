package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// answering is a model that gives every title the same answer.
func answering(answer string) *inference.Meaning {
	return &inference.Meaning{Model: "m", Effort: "low", Completer: inference.Func(func(_ context.Context, r inference.Request) (inference.Response, error) {
		var in struct {
			Titles []struct{ N int } `json:"titles"`
		}
		if err := json.Unmarshal([]byte(r.Input), &in); err != nil {
			return inference.Response{}, err
		}
		type a struct {
			N      int    `json:"n"`
			Answer string `json:"answer"`
		}
		out := struct {
			Answers []a `json:"answers"`
		}{[]a{}}
		for _, t := range in.Titles {
			out.Answers = append(out.Answers, a{t.N, answer})
		}
		b, err := json.Marshal(out)
		return inference.Response{Output: b, Usage: inference.Usage{Input: 10, Output: 2}, CostMicroUSD: 7}, err
	})}
}

// Strategy D runs through the same gateway, and is told apart by its answers
// and by its cost.
func TestStrategyD(t *testing.T) {
	c, err := Load(reference)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Deterministic(context.Background(), c, answering("different"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	n := r.Inference
	if r.Strategy != "D" || r.Metrics.FalseNegatives == 0 || n == nil || n.Calls == 0 || r.Effort.CostMicroUSD != int64(7*n.Calls) || n.Tokens.Input != int64(10*n.Calls) {
		t.Errorf("%s, %+v, %+v", r.Strategy, n, r.Effort)
	}
	for _, a := range r.Answers {
		if a.Output.Pick != nil {
			t.Fatalf("%s was recommended although the model said that it is another product", a.Output.Pick.Offer.URL)
		}
	}
	var b bytes.Buffer
	if err := Report(&b, c, r); err != nil || !strings.Contains(b.String(), "m, effort low") {
		t.Errorf("%v\n%s", err, b.String())
	}
}

// The gateway goes on without its model. A measurement of the model does not.
func TestStrategyDWithoutAnswersIsNoResult(t *testing.T) {
	c, err := Load(reference)
	if err != nil {
		t.Fatal(err)
	}
	m := &inference.Meaning{Completer: &inference.Replay{Dir: t.TempDir()}}
	if _, err := Deterministic(context.Background(), c, m, slog.New(slog.DiscardHandler)); !errors.Is(err, inference.ErrNotRecorded) {
		t.Errorf("%v", err)
	}
}
