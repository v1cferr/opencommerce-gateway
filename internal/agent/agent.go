// Package agent lets a model use the gateway as somebody else's agent would:
// it connects over MCP, learns there what tools exist, and the model chooses.
// It exists to measure that. The gateway does not use it.
package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// Agent is a model with the tools of one MCP server.
type Agent struct {
	Session   *mcp.ClientSession
	Talker    inference.Talker
	Model     string
	Effort    string
	MaxTokens int64 // of each reply
	// MaxReplies ends a conversation that goes nowhere.
	MaxReplies int
	// MaxResult is the longest answer of a tool that the model gets, in bytes.
	// It is told when one is longer, as other clients do.
	MaxResult int
	Now       func() time.Time
}

// ErrCutShort is of a conversation that ended for a reason that is not the
// model's: no answer came, the budget is over, or the gateway is gone. It says
// nothing about the model.
var ErrCutShort = errors.New("agent: the conversation was cut short")

// Step is one use of a tool.
type Step struct {
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
	Output string          `json:"output"`
	Error  bool            `json:"error,omitempty"`
	Bytes  int             `json:"bytes"`
	Millis float64         `json:"millis"`
}

// Transcript is all that happened. It has text of stores and of a person: it
// is not to be published.
type Transcript struct {
	Prompt string   `json:"prompt"`
	Model  string   `json:"model"`
	Effort string   `json:"effort"`
	Server string   `json:"server"`
	Tools  []string `json:"tools"`
	Steps  []Step   `json:"steps"`
	Answer string   `json:"answer"`
	// Stop is why it ended: inference.StopEnd when there is an answer.
	Stop         string          `json:"stop"`
	Replies      int             `json:"replies"`
	Usage        inference.Usage `json:"usage"`
	CostMicroUSD int64           `json:"cost_micro_usd"`
	ModelMillis  float64         `json:"model_millis"`
	ToolMillis   float64         `json:"tool_millis"`
}

// What is told to the model besides what the server says about itself. It
// names no tool, and does not say how to use them: that is what is measured.
const system = `You help a person in Brazil to decide what to buy. Answer in Brazilian Portuguese.
Today is %s. You learn about offers only through your tools.
Nobody can answer a question before your final message, so go as far as you can, and ask in it what you still need to know.`

// Run has one conversation about prompt, whose cost is that of task. The
// transcript is as far as it got, also with an error.
func (a Agent) Run(ctx context.Context, task, prompt string) (Transcript, error) {
	t := Transcript{Prompt: prompt, Model: a.Model, Effort: a.Effort, Steps: []Step{}}
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	c := inference.Chat{Task: task, Model: a.Model, MaxTokens: a.MaxTokens, Effort: a.Effort,
		System: fmt.Sprintf(system, now().Format("2006-01-02")), Turns: []inference.Turn{{Text: prompt}}}
	if s := a.Session.InitializeResult(); s != nil {
		t.Server = s.ServerInfo.Name + " " + s.ServerInfo.Version
		if s.Instructions != "" {
			c.System += "\n\nAbout the tools:\n" + s.Instructions
		}
	}
	for tool, err := range a.Session.Tools(ctx, nil) {
		if err != nil {
			return t, fmt.Errorf("%w: list of tools: %w", ErrCutShort, err)
		}
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return t, fmt.Errorf("agent: tool %s: %w", tool.Name, err)
		}
		t.Tools = append(t.Tools, tool.Name)
		c.Tools = append(c.Tools, inference.Tool{Name: tool.Name, Description: tool.Description, Schema: schema})
	}
	for t.Replies < a.MaxReplies {
		r, err := a.Talker.Talk(ctx, c)
		t.add(r)
		if err != nil {
			t.Stop = cmp.Or(r.Stop, "error")
			if r.Stop == "" || ctx.Err() != nil { // otherwise the model stopped by itself
				err = fmt.Errorf("%w: %w", ErrCutShort, err)
			}
			return t, err
		}
		if r.Stop == inference.StopEnd {
			t.Stop, t.Answer = r.Stop, r.Text
			return t, nil
		}
		if len(r.Calls) == 0 {
			t.Stop = "error"
			return t, errors.New("agent: the model waits for tools and asked for none")
		}
		var results []inference.ToolResult
		for _, call := range r.Calls {
			s, err := a.use(ctx, call)
			if err != nil {
				t.Stop = "error"
				return t, fmt.Errorf("%w: %w", ErrCutShort, err)
			}
			t.Steps = append(t.Steps, s)
			t.ToolMillis += s.Millis
			results = append(results, inference.ToolResult{ID: call.ID, Text: s.Output, Error: s.Error})
		}
		c.Turns = append(c.Turns, inference.Turn{Reply: r.Raw, Tokens: r.Usage.Output}, inference.Turn{Results: results})
	}
	t.Stop = "replies"
	return t, fmt.Errorf("agent: no answer after %d replies", t.Replies)
}

func (t *Transcript) add(r inference.Reply) {
	if r.Usage != (inference.Usage{}) {
		t.Replies++
	}
	t.Model = cmp.Or(r.Model, t.Model)
	t.Usage.Add(r.Usage)
	t.CostMicroUSD += r.CostMicroUSD
	t.ModelMillis += r.Millis
}

// use calls a tool. What goes wrong with the tool is for the model to read;
// only the end of ctx is an error.
func (a Agent) use(ctx context.Context, call inference.ToolCall) (Step, error) {
	s := Step{Tool: call.Name, Input: call.Input}
	start := time.Now()
	r, err := a.Session.CallTool(ctx, &mcp.CallToolParams{Name: call.Name, Arguments: call.Input})
	s.Millis = float64(time.Since(start).Microseconds()) / 1000
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	if err != nil {
		s.Output, s.Error = err.Error(), true
		return s, nil
	}
	var b strings.Builder
	for _, c := range r.Content {
		if x, ok := c.(*mcp.TextContent); ok {
			b.WriteString(x.Text)
		}
	}
	s.Output, s.Error, s.Bytes = b.String(), r.IsError, b.Len()
	if s.Bytes > a.MaxResult {
		s.Output, s.Error = fmt.Sprintf("the answer has %d bytes, and this client takes up to %d: ask for less", s.Bytes, a.MaxResult), true
	}
	return s, nil
}
