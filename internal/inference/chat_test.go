package inference

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func chat() Chat {
	return Chat{Task: "T", Model: "claude-haiku-5-5", System: "s", MaxTokens: 1000, Effort: "low",
		Tools: []Tool{{Name: "search", Description: "d", Schema: json.RawMessage(`{"type":"object"}`)}},
		Turns: []Turn{{Text: "a question"}}}
}

type talk func(context.Context, Chat) (Reply, error)

func (f talk) Talk(ctx context.Context, c Chat) (Reply, error) { return f(ctx, c) }

func talker(t *testing.T, l Limits, f talk) *Guard {
	t.Helper()
	g, err := NewTalkGuard(f, ledger(t), l)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestTalkIsInTheLedger(t *testing.T) {
	g := talker(t, limits(), func(context.Context, Chat) (Reply, error) {
		time.Sleep(time.Millisecond)
		return Reply{Text: "hello", Stop: StopEnd, Usage: Usage{Input: 1000, Output: 100}}, nil
	})
	r, err := g.Talk(t.Context(), chat())
	if err != nil || r.Text != "hello" || r.CostMicroUSD != 150 || r.Millis <= 0 {
		t.Errorf("%+v, %v", r, err)
	}
	s, err := g.Spent()
	if err != nil || s.TotalMicroUSD != 150 || s.Calls != 1 || s.Usage.Output != 100 {
		t.Errorf("%+v, %v", s, err)
	}
}

// Everything that is sent counts before it is sent: the tools, what they
// answered, and what the model thought before, which comes back hidden.
func TestTheMostAChatCanCost(t *testing.T) {
	c := chat()
	least, err := mostChat(c)
	if err != nil {
		t.Fatal(err)
	}
	for name, more := range map[string]func(*Chat){
		"system":    func(c *Chat) { c.System += strings.Repeat("x", 1000) },
		"tools":     func(c *Chat) { c.Tools[0].Description += strings.Repeat("x", 1000) },
		"schema":    func(c *Chat) { c.Tools[0].Schema = json.RawMessage(`"` + strings.Repeat("x", 1014) + `"`) },
		"text":      func(c *Chat) { c.Turns[0].Text += strings.Repeat("x", 1000) },
		"assistant": func(c *Chat) { c.Turns = append(c.Turns, Turn{Reply: json.RawMessage(strings.Repeat("x", 1000))}) },
		"thoughts":  func(c *Chat) { c.Turns = append(c.Turns, Turn{Reply: json.RawMessage(`[]`), Tokens: 1000}) },
		"results": func(c *Chat) {
			c.Turns = append(c.Turns, Turn{Results: []ToolResult{{Text: strings.Repeat("x", 1000)}}})
		},
		"answer": func(c *Chat) { c.MaxTokens += 1000 },
	} {
		c := chat()
		more(&c)
		if got, err := mostChat(c); err != nil || got < least+125 {
			t.Errorf("%s: %d, want at least %d, %v", name, got, least+125, err)
		}
	}
	c.Turns[0].Text = strings.Repeat("x", maxPrompt)
	if _, err := mostChat(c); !errors.Is(err, ErrNotSent) || !errors.Is(err, ErrTooLong) {
		t.Errorf("a prompt whose price is another: %v", err)
	}
	c.Model = "claude-opus-5-6" // has one price for every length
	if _, err := mostChat(c); err != nil {
		t.Error(err)
	}
	c.Model = "claude-unknown"
	if _, err := mostChat(c); !errors.Is(err, ErrNotSent) {
		t.Errorf("a model without a price: %v", err)
	}
}

func TestTalkStopsAtTheBudget(t *testing.T) {
	asked := 0
	l := limits()
	l.TaskMicroUSD = 2_000
	g := talker(t, l, func(context.Context, Chat) (Reply, error) {
		asked++
		return Reply{Stop: StopEnd, Usage: Usage{Input: 9000}}, nil // US$ 0.0009
	})
	var err error
	for range 10 {
		if _, err = g.Talk(t.Context(), chat()); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrBudget) || asked != 2 {
		t.Errorf("asked %d times, %v", asked, err)
	}
}

// A call that failed on the way may have been charged, so it counts in full.
func TestTalkThatFailedCounts(t *testing.T) {
	g := talker(t, limits(), func(context.Context, Chat) (Reply, error) { return Reply{}, errors.New("cut") })
	_, err := g.Talk(t.Context(), chat())
	s, _ := g.Spent()
	if worst, _ := mostChat(chat()); err == nil || s.TotalMicroUSD != worst {
		t.Errorf("%v, %+v", err, s)
	}
	g = talker(t, limits(), func(context.Context, Chat) (Reply, error) { return Reply{}, ErrNotSent })
	_, err = g.Talk(t.Context(), chat())
	if s, _ := g.Spent(); !errors.Is(err, ErrNotSent) || s.TotalMicroUSD != 0 {
		t.Errorf("%v, %+v", err, s)
	}
}

func TestAGuardDoesOnlyWhatItGuards(t *testing.T) {
	g := talker(t, limits(), nil)
	if _, err := g.Complete(t.Context(), request()); err == nil {
		t.Error("a guard of a conversation answered a question")
	}
	g = guard(t, limits(), answer)
	if _, err := g.Talk(t.Context(), chat()); err == nil {
		t.Error("a guard of questions had a conversation")
	}
}
