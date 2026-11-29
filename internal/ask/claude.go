package ask

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// ClaudeModel is the model a new "Anthropic" setup starts with; the admin can name another.
const ClaudeModel = "claude-opus-5-5"

// claude sends the conversation through Anthropic's own Messages API with the official SDK.
// A policy decline is retried on Anthropic's fallback model inside the same call (server-side
// fallbacks, "default" routing); if the whole chain declines, the person is told so.
func (s *Service) claude(ctx context.Context, c Config, msgs []message) (string, error) {
	if c.Key == "" {
		return "", errors.New("add an Anthropic API key")
	}
	opts := []option.RequestOption{option.WithAPIKey(c.Key), option.WithRequestTimeout(90 * time.Second), option.WithMaxRetries(2)}
	if c.BaseURL != "" && c.BaseURL != anthropicURL {
		opts = append(opts, option.WithBaseURL(c.BaseURL)) // a proxy or a test
	}
	if s.Client != nil {
		opts = append(opts, option.WithHTTPClient(s.Client))
	}
	client := anthropic.NewClient(opts...)
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(c.Model),
		MaxTokens: 16000,
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
	}
	for _, m := range msgs {
		switch m.Role {
		case "system":
			params.System = append(params.System, anthropic.BetaTextBlockParam{Text: m.Content})
		case "assistant":
			params.Messages = append(params.Messages, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(m.Content)}}})
		default:
			params.Messages = append(params.Messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(m.Content)))
		}
	}
	resp, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			switch apiErr.StatusCode {
			case 401, 403:
				return "", errors.New("Anthropic did not accept the API key")
			case 404:
				return "", fmt.Errorf("Anthropic has no model called %q", c.Model)
			case 429:
				return "", errors.New("Anthropic is busy or the key is over its limit; try again shortly")
			}
			return "", fmt.Errorf("Anthropic answered %d", apiErr.StatusCode)
		}
		return "", fmt.Errorf("Anthropic could not be reached: %w", err)
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return "", errors.New("the model declined to answer that question")
	}
	var b strings.Builder
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	if b.Len() == 0 {
		return "", errors.New("the model sent no text back")
	}
	return b.String(), nil
}
