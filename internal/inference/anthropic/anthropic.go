// Package anthropic answers inference requests with the Anthropic API. It
// uses a key made for this project and nothing else: the credentials of
// coding tools on the same machine are ignored.
package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

// Client is an inference.Completer. Put an inference.Guard in front of it.
type Client struct{ api sdk.Client }

// New reads the key from a file, so that it is never in a command line or an
// environment.
func New(keyFile string) (*Client, error) {
	b, err := os.ReadFile(keyFile) //nolint:gosec // G304: the operator chooses this path.
	if err != nil {
		return nil, fmt.Errorf("anthropic: cannot read the key file %s", keyFile)
	}
	key := strings.TrimSpace(string(b))
	if key == "" {
		return nil, fmt.Errorf("anthropic: the key file %s is empty", keyFile)
	}
	// A sign-in token of a coding tool would be charged to another account.
	if !slices.ContainsFunc(keyPrefixes, func(p string) bool { return strings.HasPrefix(key, p) }) {
		return nil, fmt.Errorf("anthropic: %s does not have an API key, which starts with %s", keyFile, strings.Join(keyPrefixes, " or "))
	}
	return newClient(key, ""), nil
}

// keyPrefixes are those of API keys made in the Console: of a workspace, and of
// a person. The second was seen in a key, and is in no document.
var keyPrefixes = []string{"sk-ant-api", "sk-ant-usr-"}

func newClient(key, baseURL string) *Client {
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(), option.WithAPIKey(key),
		option.WithMaxRetries(0), // each request is budgeted by itself
		option.WithRequestTimeout(5 * time.Minute),
	}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	return &Client{api: sdk.NewClient(opts...)}
}

// Complete implements inference.Completer. No tool is offered to the model:
// all it can do is answer.
func (c *Client) Complete(ctx context.Context, r inference.Request) (inference.Response, error) {
	var schema map[string]any
	if err := json.Unmarshal(r.Schema, &schema); err != nil {
		return inference.Response{}, fmt.Errorf("%w: schema: %w", inference.ErrNotSent, err)
	}
	m, err := c.api.Messages.New(ctx, sdk.MessageNewParams{
		Model:     r.Model,
		MaxTokens: r.MaxTokens,
		// Elsewhere the prices are others than those in the budget.
		InferenceGeo: sdk.String("global"),
		// The instructions are the same in every call of a task, and come
		// first, so they can be read from the provider's cache.
		System:       []sdk.TextBlockParam{{Text: r.System, CacheControl: sdk.NewCacheControlEphemeralParam()}},
		Messages:     []sdk.MessageParam{sdk.NewUserMessage(sdk.NewTextBlock(r.Input))},
		OutputConfig: sdk.OutputConfigParam{Effort: sdk.OutputConfigEffort(r.Effort), Format: sdk.JSONOutputFormatParam{Schema: schema}},
	})
	if err != nil {
		return inference.Response{}, failure(err)
	}
	res := inference.Response{Model: m.Model, Usage: usage(m)}
	if m.StopReason != sdk.StopReasonEndTurn {
		return res, fmt.Errorf("%w: it stopped because of %q", inference.ErrNoAnswer, m.StopReason)
	}
	for _, b := range m.Content {
		if t, ok := b.AsAny().(sdk.TextBlock); ok {
			res.Output = json.RawMessage(t.Text) // the last one is the answer
		}
	}
	if res.Output == nil {
		return res, fmt.Errorf("%w: it has no text", inference.ErrNoAnswer)
	}
	return res, nil
}

// failure keeps the status of an error and drops its text, which may repeat
// what was sent.
func failure(err error) error {
	var e *sdk.Error
	if !errors.As(err, &e) {
		return errors.New("anthropic: no answer from the API")
	}
	switch e.StatusCode {
	case 400, 401, 402, 403, 404, 413, 429: // refused before the model ran
		return fmt.Errorf("%w: anthropic: status %d, request %s", inference.ErrNotSent, e.StatusCode, e.RequestID)
	}
	return fmt.Errorf("anthropic: status %d, request %s", e.StatusCode, e.RequestID)
}
