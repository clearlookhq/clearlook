package links

import (
	"net/url"
	"strings"

	"github.com/clearlookhq/clearlook/internal/aiagents"
	"github.com/clearlookhq/clearlook/internal/ua"
)

// aiReferrer: the assistant that sent a person (ChatGPT, Gemini, Claude, Perplexity and others), from
// the tap's referrer host or the utm_source assistants add to links (chatgpt.com), or ""
func aiReferrer(refHost, utmSource string) string {
	if n := aiagents.AssistantOf(refHost); n != "" {
		return n
	}
	src := strings.ToLower(strings.TrimSpace(utmSource))
	if u, err := url.Parse(src); err == nil && u.Host != "" {
		src = u.Host
	}
	return aiagents.AssistantOf(src)
}

// Who tapped a link (Deep Links PRD, "Visitor classes on link clicks"): a person, a link preview
// (WhatsApp, Slack, X drawing the card), an AI assistant fetching the page for someone, or another
// bot. Only people count as clicks; the rest are kept apart so the numbers stay clean.

// aiAgents: assistants that fetch a page because a person asked them to, and their crawlers
var aiAgents = []string{"chatgpt-user", "oai-searchbot", "gptbot", "claude-user", "claude-searchbot", "claudebot", "anthropic-ai",
	"perplexity-user", "perplexitybot", "google-extended", "gemini", "mistralai-user", "duckassistbot", "youbot", "meta-externalagent", "meta-externalfetcher",
	"amazonbot", "applebot-extended", "bytespider", "cohere-ai", "deepseekbot", "grok", "xai-"}

func visitorClass(userAgent string, agent ua.Agent, head bool) string {
	a := strings.ToLower(userAgent)
	for _, x := range aiAgents {
		if strings.Contains(a, x) {
			return "ai_agent"
		}
	}
	switch {
	case isPreview(userAgent):
		return "preview"
	case head || agent.IsBot:
		return "bot"
	}
	return "human"
}
