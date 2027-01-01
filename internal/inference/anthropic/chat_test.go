package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

const asksForATool = `{"id":"m","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"tool_use",
	"content":[{"type":"thinking","thinking":"","signature":"hidden"},{"type":"text","text":"Vou procurar."},
		{"type":"tool_use","id":"toolu_1","name":"search_products","input":{"query":"ssd 1 tb"}}],
	"usage":{"input_tokens":10,"output_tokens":20,"cache_creation_input_tokens":30,"cache_read_input_tokens":40}}`

func chat() inference.Chat {
	return inference.Chat{Model: "claude-haiku-5-5", System: "Be honest.", MaxTokens: 1000, Effort: "low",
		Tools: []inference.Tool{{Name: "search_products", Description: "Finds things.", Schema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","maxLength":200}},"additionalProperties":false}`)}},
		Turns: []inference.Turn{{Text: "Quero um SSD"}}}
}

func TestTalk(t *testing.T) {
	var seen []*http.Request
	var bodies []string
	c := server(t, 200, asksForATool, &seen, &bodies)
	r, err := c.Talk(t.Context(), chat())
	if err != nil {
		t.Fatal(err)
	}
	if r.Stop != inference.StopTools || r.Text != "Vou procurar." || len(r.Calls) != 1 || r.Calls[0].ID != "toolu_1" || string(r.Calls[0].Input) != `{"query":"ssd 1 tb"}` ||
		r.Usage != (inference.Usage{Input: 10, CacheWrite: 30, CacheRead: 40, Output: 20}) {
		t.Errorf("%+v", r)
	}
	h := chat()
	h.Turns = append(h.Turns, inference.Turn{Reply: r.Raw, Tokens: 20}, inference.Turn{Results: []inference.ToolResult{{ID: "toolu_1", Text: `{"offers":[]}`, Error: true}}})
	if _, err := c.Talk(t.Context(), h); err != nil {
		t.Fatal(err)
	}
	// The prices that are reserved are those of this.
	if !strings.Contains(bodies[0], `"inference_geo":"global"`) {
		t.Error(bodies[0])
	}
	var sent struct {
		Tools []struct {
			Name, Description string
			InputSchema       map[string]any `json:"input_schema"`
		}
		ToolChoice any `json:"tool_choice"`
		Messages   []struct {
			Role    string
			Content []map[string]any
		}
	}
	if err := json.Unmarshal([]byte(bodies[1]), &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Tools) != 1 || sent.Tools[0].Description != "Finds things." || sent.Tools[0].InputSchema["additionalProperties"] != false || sent.ToolChoice != nil {
		t.Errorf("tools: %+v, choice: %v", sent.Tools, sent.ToolChoice)
	}
	if len(sent.Messages) != 3 || sent.Messages[1].Role != "assistant" || sent.Messages[2].Role != "user" {
		t.Fatalf("%+v", sent.Messages)
	}
	// What the model thought goes back as it came, or the provider refuses it.
	if b := sent.Messages[1].Content; len(b) != 3 || b[0]["type"] != "thinking" || b[0]["signature"] != "hidden" || b[2]["id"] != "toolu_1" || !reflect.DeepEqual(b[2]["input"], map[string]any{"query": "ssd 1 tb"}) {
		t.Errorf("the reply was not sent back as it came: %v", b)
	}
	if b := sent.Messages[2].Content[0]; b["type"] != "tool_result" || b["tool_use_id"] != "toolu_1" || b["is_error"] != true {
		t.Errorf("%v", b)
	}
}

// A reply that was cut may ask for a tool with half of its input.
func TestTalkThatStopsEarlyAsksForNothing(t *testing.T) {
	for _, stop := range []string{"max_tokens", "refusal", "schema_enforcement_failed", "pause_turn", "something_new"} {
		var seen []*http.Request
		var bodies []string
		r, err := server(t, 200, strings.Replace(asksForATool, `"stop_reason":"tool_use"`, `"stop_reason":"`+stop+`"`, 1), &seen, &bodies).Talk(context.Background(), chat())
		if !errors.Is(err, inference.ErrNoAnswer) || r.Calls != nil || r.Stop != stop || r.Usage.Output != 20 {
			t.Errorf("%s: %+v, %v", stop, r, err)
		}
	}
}
