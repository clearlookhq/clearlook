package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* Fallbacks for clients without Skills over MCP (AI agents PRD 7.2): the same playbooks as MCP
 * prompts (/clearlook:investigate-a-drop) and through get_playbook; the server instructions name
 * them so a client finds them even when tools are deferred. */

// skillNotes are one-line versions of each skill, for the server instructions (kept short:
// Claude Code truncates instructions over 4,096 characters).
var skillNotes = map[string]string{
	"investigate-a-drop":   "why a number dropped or spiked: tracking first, then breakdowns, funnel, releases, errors, incidents, replays; rank causes with evidence",
	"weekly-site-check-up": "a 10-line weekly report: headline, three good things, three to look at, one action",
	"check-a-release":      "was a deploy OK: errors, conversion and monitors before vs after; verdict first",
	"triage-errors":        "which errors to fix first, by people affected and conversion cost",
	"set-up-clearlook":     "install the tag, propose goals, add a monitor, wait for the first visit",
}

// Instructions is what the server tells every client at the start.
func Instructions() string {
	var b strings.Builder
	b.WriteString(instructions)
	b.WriteString("\n\nPlaybooks (skills) for common questions. Load one before answering its kind of question: as a skill (skill://clearlook/<name>/SKILL.md), the prompt /clearlook:<name>, or get_playbook.\n")
	for _, n := range SkillNames() {
		fmt.Fprintf(&b, "- %s: %s\n", n, skillNotes[n])
	}
	return b.String()
}

func (s *Service) playbooks(srv *sdk.Server, c *caller) {
	if !c.grants["mcp:read"] {
		return
	}
	for _, name := range SkillNames() {
		name := name
		sk, err := RenderSkill(name, SkillValues{Site: "your site", Project: "your-project", Timezone: "UTC"})
		if err != nil {
			continue
		}
		srv.AddPrompt(&sdk.Prompt{Name: name, Title: strings.ReplaceAll(strings.ToUpper(name[:1])+name[1:], "-", " "), Description: sk.Description},
			func(ctx context.Context, _ *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				sk, err := RenderSkill(name, s.skillValues(ctx))
				if err != nil {
					return nil, err
				}
				return &sdk.GetPromptResult{Description: sk.Description, Messages: []*sdk.PromptMessage{{Role: "user",
					Content: &sdk.TextContent{Text: "Follow this playbook from Clearlook to answer my question.\n\n" + body(sk)}}}}, nil
			})
	}
	type playbookIn struct {
		Name string `json:"name" jsonschema:"investigate-a-drop, weekly-site-check-up, check-a-release, triage-errors or set-up-clearlook."`
	}
	add(s, srv, c, "mcp:read", "get_playbook", "Get a playbook",
		"A step-by-step method for one kind of question about this site, tailored to it. For clients that can't load skills.",
		func(ctx context.Context, in playbookIn) (*sdk.CallToolResult, Out, error) {
			found := false
			for _, n := range SkillNames() {
				found = found || n == in.Name
			}
			if !found {
				return nil, Out{}, fail("unknown_playbook", "No playbook called "+clean(trunc(in.Name, 40))+".", "Playbooks: "+strings.Join(SkillNames(), ", ")+".")
			}
			sk, err := RenderSkill(in.Name, s.skillValues(ctx))
			if err != nil {
				return nil, Out{}, fail("internal", "The playbook could not be made.", "")
			}
			return text(body(sk)), Out{Result: map[string]any{"name": sk.Name}}, nil
		})
}

// body is a skill's SKILL.md followed by its reference files, for prompts and get_playbook.
func body(sk Skill) string {
	var b strings.Builder
	for i, f := range sk.Files {
		if i > 0 {
			fmt.Fprintf(&b, "\n\n---\n%s\n\n", f.Path)
		}
		b.Write(f.Body)
	}
	return b.String()
}
