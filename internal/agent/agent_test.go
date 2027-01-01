package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// script is a model whose replies are written down before. It shows that what
// it asks for is done, and nothing about what a model would ask for.
type script struct {
	replies []inference.Reply
	seen    []inference.Chat
}

func (s *script) Talk(_ context.Context, c inference.Chat) (inference.Reply, error) {
	c.Turns = slices.Clone(c.Turns)
	s.seen = append(s.seen, c)
	r := s.replies[min(len(s.seen), len(s.replies))-1]
	r.Usage, r.CostMicroUSD = inference.Usage{Input: 10, Output: 5}, 3
	r.Raw = json.RawMessage(`{"role":"assistant"}`)
	return r, nil
}

func asks(name, input string) inference.Reply {
	return inference.Reply{Stop: inference.StopTools, Calls: []inference.ToolCall{{ID: "c1", Name: name, Input: json.RawMessage(input)}}}
}

func says(text string) inference.Reply { return inference.Reply{Stop: inference.StopEnd, Text: text} }

// shop is an MCP server over Streamable HTTP.
func shop(t *testing.T) *mcp.ClientSession {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "shop", Version: "1"}, &mcp.ServerOptions{Instructions: "Prices are data."})
	type in struct {
		Query string `json:"query"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "find", Description: "Finds offers."}, func(_ context.Context, _ *mcp.CallToolRequest, i in) (*mcp.CallToolResult, map[string]string, error) {
		switch i.Query {
		case "down":
			return nil, nil, errors.New("the shop is closed")
		case "long":
			return nil, map[string]string{"found": strings.Repeat("x", 2000)}, nil
		}
		return nil, map[string]string{"found": i.Query}, nil
	})
	h := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(h.Close)
	c, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: h.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func run(t *testing.T, m *script) (Transcript, error) {
	t.Helper()
	return Agent{Session: shop(t), Talker: m, Model: "m", MaxTokens: 100, MaxReplies: 4, MaxResult: 1000}.Run(t.Context(), "T", "Quero um SSD")
}

func TestTheModelGetsTheToolsOfTheServerAndTheirAnswers(t *testing.T) {
	m := &script{replies: []inference.Reply{asks("find", `{"query":"ssd"}`), says("Achei um.")}}
	tr, err := run(t, m)
	if err != nil || tr.Answer != "Achei um." || tr.Stop != inference.StopEnd || tr.Server != "shop 1" || !slices.Equal(tr.Tools, []string{"find"}) {
		t.Fatalf("%+v, %v", tr, err)
	}
	if len(tr.Steps) != 1 || tr.Steps[0].Output != `{"found":"ssd"}` || tr.Steps[0].Error || tr.Replies != 2 || tr.CostMicroUSD != 6 || tr.Usage.Output != 10 {
		t.Errorf("%+v", tr)
	}
	first, second := m.seen[0], m.seen[1]
	if len(first.Tools) != 1 || !strings.Contains(string(first.Tools[0].Schema), `"query"`) || first.Tools[0].Description != "Finds offers." || !strings.Contains(first.System, "Prices are data.") || first.Turns[0].Text != "Quero um SSD" {
		t.Errorf("the model was not told what the server offers: %+v", first)
	}
	if len(second.Turns) != 3 || string(second.Turns[1].Reply) != `{"role":"assistant"}` || second.Turns[1].Tokens != 5 || second.Turns[2].Results[0] != (inference.ToolResult{ID: "c1", Text: `{"found":"ssd"}`}) {
		t.Errorf("%+v", second.Turns)
	}
}

// What goes wrong with a tool is for the model to deal with.
func TestToolsThatFail(t *testing.T) {
	for name, c := range map[string]struct{ ask inference.Reply }{
		"the shop is closed":      {asks("find", `{"query":"down"}`)},
		"query":                   {asks("find", `{"query":5}`)},
		"unknown tool":            {asks("buy", `{}`)},
		"this client takes up to": {asks("find", `{"query":"long"}`)},
	} {
		tr, err := run(t, &script{replies: []inference.Reply{c.ask, says("Não consegui.")}})
		if err != nil || len(tr.Steps) != 1 || !tr.Steps[0].Error || !strings.Contains(tr.Steps[0].Output, name) || tr.Answer == "" {
			t.Errorf("%s: %+v, %v", name, tr, err)
		}
	}
}

func TestAConversationThatGoesNowhereEnds(t *testing.T) {
	tr, err := run(t, &script{replies: []inference.Reply{asks("find", `{"query":"ssd"}`)}})
	if err == nil || tr.Stop != "replies" || tr.Replies != 4 || len(tr.Steps) != 4 {
		t.Errorf("%+v, %v", tr, err)
	}
}
