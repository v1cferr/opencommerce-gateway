// Package inference is the port to language models, and what keeps them from
// costing more than was agreed: a price is reserved before each call, and
// answers are kept and replayed. Nothing here is on by default.
package inference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Request asks a model for one JSON value. Input is data: text of stores goes
// there and never into System.
type Request struct {
	Task      string          `json:"-"` // whose budget it is, such as the id of a case
	Model     string          `json:"model"`
	System    string          `json:"system"`
	Input     string          `json:"input"`
	Schema    json.RawMessage `json:"schema"` // of the answer
	MaxTokens int64           `json:"max_tokens"`
	Effort    string          `json:"effort"`
	// Check, when set, refuses an answer that fits Schema and is still of no
	// use. Such an answer is paid for and not kept.
	Check func(json.RawMessage) error `json:"-"`
}

// Usage is what a call used, in tokens.
type Usage struct {
	Input      int64 `json:"input"`
	CacheWrite int64 `json:"cache_write"`
	CacheRead  int64 `json:"cache_read"`
	Output     int64 `json:"output"`
}

// Add counts v too.
func (u *Usage) Add(v Usage) {
	u.Input += v.Input
	u.CacheWrite += v.CacheWrite
	u.CacheRead += v.CacheRead
	u.Output += v.Output
}

// Response is the answer of a model. It is a guess, even when its form is
// right.
type Response struct {
	Model        string          `json:"model"` // as the provider names it
	Output       json.RawMessage `json:"output"`
	Usage        Usage           `json:"usage"`
	CostMicroUSD int64           `json:"cost_micro_usd"`
	// Millis is how long the model took.
	Millis float64 `json:"millis"`
	// Replayed answers take and cost nothing now. Millis and CostMicroUSD are
	// what they took and cost when the question was new.
	Replayed bool `json:"-"`
}

// Completer answers requests.
type Completer interface {
	Complete(ctx context.Context, r Request) (Response, error)
}

// Func is a Completer, for tests.
type Func func(context.Context, Request) (Response, error)

// Complete implements Completer.
func (f Func) Complete(ctx context.Context, r Request) (Response, error) { return f(ctx, r) }

// Errors that a caller can tell apart. None of them is a reason to ask
// another provider.
var (
	ErrBudget      = errors.New("inference: the budget does not allow this call")
	ErrNotRecorded = errors.New("inference: there is no kept answer, and paid calls are off")
	ErrNoAnswer    = errors.New("inference: the model gave no usable answer")
	// ErrNotSent is wrapped by an error of a call that surely cost nothing.
	ErrNotSent = errors.New("inference: not sent")
)

// price is in billionths of a dollar for each token. With long it is another
// one for long prompts.
type price struct {
	input, cacheWrite, cacheRead, output int64
	long                                 bool
}

// PricesAt is when the prices were read from
// https://platform.claude.com/docs/en/about-claude/pricing.
const PricesAt = "2026-12-31"

// Only these models can be used: one without a price has no limit.
var prices = map[string]price{
	"claude-opus-5-6":   {4000, 5000, 200, 20000, false},
	"claude-sonnet-5-6": {2000, 2500, 100, 10000, false},
	"claude-haiku-5-5":  {100, 125, 10, 500, true}, // up to 100,000 tokens of prompt
}

// maxPrompt bounds a request in bytes. A token has at least one, so the
// dearer prices for long prompts never apply.
const maxPrompt = 90_000

// overhead is more than what the provider adds to a prompt to explain the
// form of the answer.
const overhead = 4_000

func (p price) cost(u Usage) int64 {
	nano := u.Input*p.input + u.CacheWrite*p.cacheWrite + u.CacheRead*p.cacheRead + u.Output*p.output
	return (nano + 999) / 1000 // never rounds down
}

// most is the most that r can cost: every byte is a token that is written to
// the cache, and the answer is as long as it may be.
func most(r Request) (int64, error) {
	p, ok := prices[r.Model]
	if !ok {
		return 0, fmt.Errorf("%w: the price of model %q is not known", ErrNotSent, r.Model)
	}
	n := int64(len(r.System) + len(r.Input) + len(r.Schema))
	if n > maxPrompt {
		return 0, fmt.Errorf("%w: the request has %d bytes, more than %d", ErrNotSent, n, maxPrompt)
	}
	if r.MaxTokens < 1 || r.MaxTokens > 32_000 {
		return 0, fmt.Errorf("%w: max_tokens is %d, and must be 1 to 32000", ErrNotSent, r.MaxTokens)
	}
	return p.cost(Usage{CacheWrite: n + overhead, Output: r.MaxTokens}), nil
}
