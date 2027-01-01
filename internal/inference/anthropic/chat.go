package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// Talk implements inference.Talker. The model chooses by itself whether to
// use a tool, and which: nothing in the request says so.
func (c *Client) Talk(ctx context.Context, h inference.Chat) (inference.Reply, error) {
	p := sdk.MessageNewParams{
		Model: h.Model, MaxTokens: h.MaxTokens,
		InferenceGeo: sdk.String("global"), // as in Complete
		System:       []sdk.TextBlockParam{{Text: h.System}},
		OutputConfig: sdk.OutputConfigParam{Effort: sdk.OutputConfigEffort(h.Effort)},
		// The whole conversation so far is the same in the next call.
		CacheControl: sdk.NewCacheControlEphemeralParam(),
	}
	for _, t := range h.Tools {
		if !json.Valid(t.Schema) {
			return inference.Reply{}, fmt.Errorf("%w: the schema of tool %s", inference.ErrNotSent, t.Name)
		}
		tool := sdk.ToolUnionParamOfTool(param.Override[sdk.ToolInputSchemaParam](t.Schema), t.Name)
		tool.OfTool.Description = sdk.String(t.Description)
		p.Tools = append(p.Tools, tool)
	}
	for _, t := range h.Turns {
		switch {
		case t.Reply != nil:
			p.Messages = append(p.Messages, param.Override[sdk.MessageParam](t.Reply))
		case t.Results != nil:
			var bs []sdk.ContentBlockParamUnion
			for _, r := range t.Results {
				bs = append(bs, sdk.NewToolResultBlock(r.ID, r.Text, r.Error))
			}
			p.Messages = append(p.Messages, sdk.NewUserMessage(bs...))
		default:
			p.Messages = append(p.Messages, sdk.NewUserMessage(sdk.NewTextBlock(t.Text)))
		}
	}
	m, err := c.api.Messages.New(ctx, p)
	if err != nil {
		return inference.Reply{}, failure(err)
	}
	r := inference.Reply{Model: m.Model, Usage: usage(m)}
	if r.Raw, err = json.Marshal(m.ToParam()); err != nil {
		return r, fmt.Errorf("anthropic: %w", err)
	}
	var text []string
	for _, b := range m.Content {
		switch b := b.AsAny().(type) {
		case sdk.TextBlock:
			text = append(text, b.Text)
		case sdk.ToolUseBlock:
			r.Calls = append(r.Calls, inference.ToolCall{ID: b.ID, Name: b.Name, Input: b.Input})
		}
	}
	r.Text = strings.Join(text, "\n")
	switch m.StopReason {
	case sdk.StopReasonEndTurn:
		r.Stop = inference.StopEnd
	case sdk.StopReasonToolUse:
		r.Stop = inference.StopTools
	default: // cut off, refused, or something new: no call in it is to be made
		r.Stop, r.Calls = string(m.StopReason), nil
		return r, fmt.Errorf("%w: it stopped because of %q", inference.ErrNoAnswer, m.StopReason)
	}
	return r, nil
}

func usage(m *sdk.Message) inference.Usage {
	return inference.Usage{Input: m.Usage.InputTokens, CacheWrite: m.Usage.CacheCreationInputTokens, CacheRead: m.Usage.CacheReadInputTokens, Output: m.Usage.OutputTokens}
}
