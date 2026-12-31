package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// linkFixes: self-healing links (Deep Links PRD A6, DL-42). The daily check finds the cause of
// each failure and proposes one fix; an agent may read them, and apply one only after the person
// says yes (addWrite asks).
func (s *Service) linkFixes(srv *sdk.Server, c *caller) {
	type fix struct {
		Kind    string `json:"kind"`
		Title   string `json:"title"`
		Detail  string `json:"detail"`
		Applies bool   `json:"applies"`
	}
	type repair struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Check     string `json:"check"`
		Cause     string `json:"cause"`
		State     string `json:"state"`
		Title     string `json:"title"`
		Diagnosis string `json:"diagnosis"`
		Evidence  []struct {
			What string `json:"what"`
			Saw  string `json:"saw"`
			OK   bool   `json:"ok"`
		} `json:"evidence"`
		Fix  fix  `json:"fix"`
		Back bool `json:"back"`
	}
	type listIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		State   string `json:"state,omitempty" jsonschema:"open (default: waiting for a person, and applied ones whose old page is back), applied, or closed."`
	}
	add(s, srv, c, "links:read", "list_link_fixes", "Link fixes",
		"What the daily link check found broken, with the cause, what it looked at, and the one fix it proposes: send taps to a page that works, open the nearest screen the app still has, give links a web fallback when the app is gone from a store, or check again after a change outside Clearlook. Apply one with fix_link once the person agrees.",
		func(ctx context.Context, in listIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			st := orElse(in.State, "open")
			var res struct {
				Repairs []repair `json:"repairs"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-repairs?state=%s", p.id, st), nil, &res); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			if len(res.Repairs) == 0 {
				b.WriteString(map[string]string{"open": "Nothing to fix: every link and app passed its last daily check.", "applied": "No applied fixes.", "closed": "No closed fixes."}[st])
			}
			for _, r := range res.Repairs {
				fmt.Fprintf(&b, "%s · %s (%s)\n%s\n%s\n", r.ID, clean(r.Name), r.State, r.Title, r.Diagnosis)
				for _, e := range r.Evidence {
					fmt.Fprintf(&b, "  %s %s: %s\n", map[bool]string{true: "ok", false: "x "}[e.OK], e.What, clean(e.Saw))
				}
				switch {
				case r.Back:
					b.WriteString("Fix (applied): the old page answers again; fix_link with action undo switches back.\n")
				case r.Fix.Applies:
					fmt.Fprintf(&b, "Fix: %s. %s\n", r.Fix.Title, r.Fix.Detail)
				default:
					fmt.Fprintf(&b, "Fix (done outside Clearlook): %s. %s\n", r.Fix.Title, r.Fix.Detail)
				}
				b.WriteString("\n")
			}
			return text(strings.TrimSpace(b.String())), Out{Project: &p, Result: map[string]any{"repairs": res.Repairs}}, nil
		})

	type fixIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Fix     string `json:"fix" jsonschema:"The fix's id (rep_…), from list_link_fixes."`
		Action  string `json:"action" jsonschema:"apply, dismiss or undo."`
		confirmIn
	}
	addWrite(s, srv, c, "fix_link", "Apply a link fix", "Applies, dismisses or undoes a fix that list_link_fixes proposed, after the person confirms. Only the change the fix names is made (a link's page, a link's path, or web fallbacks for an app's links), and undo puts it back.", false,
		func(ctx context.Context, in fixIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if in.Action != "apply" && in.Action != "dismiss" && in.Action != "undo" {
				return plan{}, fail("invalid_action", "action must be apply, dismiss or undo.", "Pass apply to make the change, dismiss to close it unchanged, or undo to put an applied fix back.")
			}
			var res struct {
				Repairs []repair `json:"repairs"`
			}
			says := ""
			for _, st := range []string{"open", "applied"} {
				if s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-repairs?state=%s", p.id, st), nil, &res) != nil {
					continue
				}
				for _, r := range res.Repairs {
					if r.ID == in.Fix {
						says = map[string]string{"apply": "Apply to " + r.Name + ": " + r.Fix.Title + ".", "dismiss": "Dismiss the fix for " + r.Name + ": " + r.Title + ".", "undo": "Undo the fix on " + r.Name + ": " + r.Fix.Title + "."}[in.Action]
					}
				}
			}
			if says == "" {
				return plan{}, fail("not_found", "No open or applied fix "+in.Fix+" in "+p.Name+".", "Call list_link_fixes and pass one of its ids.")
			}
			return plan{Project: p, Says: says}, nil
		},
		func(ctx context.Context, p plan, in fixIn, _ map[string]string) (string, string, error) {
			var res struct {
				Message string `json:"message"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-repairs/%s", p.Project.id, in.Fix), map[string]any{"action": in.Action}, &res); err != nil {
				return "", "", err
			}
			return res.Message, in.Fix, nil
		})
}
