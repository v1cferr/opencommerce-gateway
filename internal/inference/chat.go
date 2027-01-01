package inference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Chat is a conversation in which the model may ask for tools. Whoever holds
// it runs them: a model only asks.
type Chat struct {
	Task      string // whose budget it is
	Model     string
	System    string
	Tools     []Tool
	Turns     []Turn
	MaxTokens int64 // of the next reply
	Effort    string
}

// Tool is what a model may ask for.
type Tool struct {
	Name        string
	Description string
	Schema      json.RawMessage // of its input
}

// Turn is one step: what a person said, what tools answered, or what the model
// replied before. Only one of them is set.
type Turn struct {
	Text    string
	Results []ToolResult
	// Reply is Reply.Raw, unchanged: providers refuse one that was edited.
	// Tokens is what it took, which may be more than it shows.
	Reply  json.RawMessage
	Tokens int64
}

// ToolCall is a model asking for a tool.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult answers a ToolCall.
type ToolResult struct {
	ID    string
	Text  string
	Error bool
}

// Why a reply ended. Others are as the provider says them, and have no answer.
const (
	StopEnd   = "end"
	StopTools = "tools"
)

// Reply is the next step of a conversation.
type Reply struct {
	Model        string
	Text         string
	Calls        []ToolCall
	Stop         string
	Raw          json.RawMessage
	Usage        Usage
	CostMicroUSD int64
	Millis       float64
}

// Talker continues conversations.
type Talker interface {
	Talk(ctx context.Context, c Chat) (Reply, error)
}

// ErrTooLong is a conversation that does not fit in what can be budgeted.
var ErrTooLong = errors.New("inference: the conversation is too long")

// maxChat bounds a conversation in bytes, for models that have one price for
// every length.
const maxChat = 400_000

// MostChat is the most that the next reply can cost: every byte is a token
// that is written to the cache, and so is every token that the model used
// before, since what it thought is sent back in a form that hides its length.
func MostChat(c Chat) (int64, error) {
	p, ok := prices[c.Model]
	if !ok {
		return 0, fmt.Errorf("%w: the price of model %q is not known", ErrNotSent, c.Model)
	}
	n := int64(len(c.System))
	for _, t := range c.Tools {
		n += int64(len(t.Name) + len(t.Description) + len(t.Schema))
	}
	for _, t := range c.Turns {
		n += int64(len(t.Text)+len(t.Reply)) + t.Tokens
		for _, r := range t.Results {
			n += int64(len(r.ID) + len(r.Text))
		}
	}
	limit := int64(maxChat)
	if p.long {
		limit = maxPrompt
	}
	if n > limit {
		return 0, fmt.Errorf("%w: %w: %d bytes, more than %d", ErrNotSent, ErrTooLong, n, limit)
	}
	if c.MaxTokens < 1 || c.MaxTokens > 32_000 {
		return 0, fmt.Errorf("%w: max_tokens is %d, and must be 1 to 32000", ErrNotSent, c.MaxTokens)
	}
	return p.cost(Usage{CacheWrite: n + overhead, Output: c.MaxTokens}), nil
}

// NewTalkGuard is NewGuard for conversations. Both may share a ledger.
func NewTalkGuard(next Talker, path string, l Limits) (*Guard, error) {
	g, err := NewGuard(nil, path, l)
	if err != nil {
		return nil, err
	}
	g.talker = next
	return g, nil
}

// Talk implements Talker.
func (g *Guard) Talk(ctx context.Context, c Chat) (Reply, error) {
	if g.talker == nil {
		return Reply{}, fmt.Errorf("%w: this budget is for questions, not for conversations", ErrNotSent)
	}
	worst, err := MostChat(c)
	if err != nil {
		return Reply{}, err
	}
	var r Reply
	cost, err := g.spend(ctx, c.Task, c.Model, worst, func() (Usage, error) {
		start := time.Now()
		var err error
		r, err = g.talker.Talk(ctx, c)
		r.Millis = float64(time.Since(start).Microseconds()) / 1000
		return r.Usage, err
	})
	r.CostMicroUSD = cost
	return r, err
}
