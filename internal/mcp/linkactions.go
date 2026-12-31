package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// linkActions: links for AI agents (Deep Links PRD A11, DL-45). Each app's link domain publishes the
// screens a link can open (/.well-known/clearlook-links.json and /llms.txt), so an assistant can send
// a person to the right one; an agent reads the list and its checks, and renames or hides screens
// once the person says yes.
func (s *Service) linkActions(srv *sdk.Server, c *caller) {
	type action struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Path        string `json:"path"`
		Link        string `json:"link"`
		Example     string `json:"example"`
		Hidden      bool   `json:"hidden"`
		Route       string `json:"route"`
		File        string `json:"file"`
	}
	type res struct {
		Doc struct {
			App struct {
				Name string `json:"name"`
			} `json:"app"`
			Actions []action `json:"actions"`
		} `json:"doc"`
		Published int      `json:"published"`
		Problems  []string `json:"problems"`
		HasRoutes bool     `json:"has_routes"`
		JSONURL   string   `json:"json_url"`
		TextURL   string   `json:"text_url"`
		AI        struct {
			Days  int              `json:"days"`
			Taps  map[string]int64 `json:"taps"`
			Opens map[string]int64 `json:"opens"`
		} `json:"ai"`
	}
	// the app named, or the project's only one
	appOf := func(ctx context.Context, p ProjectRef, id string) (string, error) {
		if id != "" {
			return id, nil
		}
		var apps struct {
			Apps []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"apps"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-apps", p.id), nil, &apps); err != nil {
			return "", err
		}
		switch len(apps.Apps) {
		case 1:
			return apps.Apps[0].ID, nil
		case 0:
			return "", fail("no_app", "This project has no app yet.", "setup_deep_links adds one.")
		}
		var names []string
		for _, a := range apps.Apps {
			names = append(names, a.ID+" ("+clean(a.Name)+")")
		}
		return "", fail("which_app", "This project has more than one app.", "Pass app_id: "+strings.Join(names, ", ")+".")
	}
	counts := func(m map[string]int64) string {
		var k []string
		for n := range m {
			k = append(k, n)
		}
		sort.Slice(k, func(i, j int) bool { return m[k[i]] > m[k[j]] })
		var out []string
		for _, n := range k {
			out = append(out, fmt.Sprintf("%s %d", n, m[n]))
		}
		return strings.Join(out, ", ")
	}

	type readIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		App     string `json:"app_id,omitempty" jsonschema:"The app's id (app_…); leave out when the project has one app."`
	}
	add(s, srv, c, "links:read", "link_actions", "Links for AI agents",
		"The screens an app's link domain publishes for AI assistants (ChatGPT, Gemini, Claude, Perplexity) at /.well-known/clearlook-links.json and /llms.txt: each one's title, link and example, which are hidden, whether the list passes its checks, and how many people assistants sent through the app's links in 30 days.",
		func(ctx context.Context, in readIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			app, err := appOf(ctx, p, in.App)
			if err != nil {
				return nil, Out{}, err
			}
			var r res
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-apps/%s/actions", p.id, app), nil, &r); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			if !r.HasRoutes {
				b.WriteString("No route map yet, so only the home screen is listed. Run `platform links routes` in the app's code (or setup_deep_links) to add its screens.\n")
			}
			fmt.Fprintf(&b, "%s publishes %d screens at %s and %s\n", clean(r.Doc.App.Name), r.Published, r.JSONURL, r.TextURL)
			if len(r.Problems) == 0 {
				b.WriteString("The list passes its checks.\n\n")
			} else {
				b.WriteString("The list fails its checks:\n  " + strings.Join(r.Problems, "\n  ") + "\n\n")
			}
			for _, a := range r.Doc.Actions {
				state := ""
				if a.Hidden {
					state = " (hidden)"
				}
				fmt.Fprintf(&b, "%s%s · route %s\n  %s\n", clean(a.Title), state, a.Route, a.Link)
				if a.Description != "" {
					b.WriteString("  " + clean(a.Description) + "\n")
				}
			}
			if t := counts(r.AI.Taps); t != "" {
				fmt.Fprintf(&b, "\nPeople sent by AI assistants in %d days: %s.", r.AI.Days, t)
			}
			if o := counts(r.AI.Opens); o != "" {
				fmt.Fprintf(&b, "\nApp opens assistants handed over: %s.", o)
			}
			return text(strings.TrimSpace(b.String())), Out{Project: &p, Result: r}, nil
		})

	type change struct {
		Route       string `json:"route" jsonschema:"The screen's route as link_actions shows it (/product/:id)."`
		Title       string `json:"title,omitempty" jsonschema:"What an assistant shows a person, up to 120 characters: Open a product. Empty keeps the made-up one."`
		Description string `json:"description,omitempty" jsonschema:"When to use it and what to fill in, up to 500 characters."`
		Hidden      bool   `json:"hidden,omitempty" jsonschema:"true leaves the screen out of the published list."`
	}
	type writeIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		App     string   `json:"app_id,omitempty" jsonschema:"The app's id (app_…); leave out when the project has one app."`
		Actions []change `json:"actions" jsonschema:"The screens to change; the others stay as they are."`
		confirmIn
	}
	addWrite(s, srv, c, "set_link_actions", "Name screens for AI agents", "Renames, describes or hides screens in the list an app publishes for AI assistants, after the person confirms. The published list changes within a minute.", false,
		func(ctx context.Context, in writeIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if len(in.Actions) == 0 {
				return plan{}, fail("missing", "Pass actions: the screens to change.", "link_actions lists each screen with its route.")
			}
			var says []string
			for _, a := range in.Actions {
				switch {
				case a.Route == "":
					return plan{}, fail("missing", "Each action needs its route.", "link_actions shows each screen's route, /product/:id.")
				case a.Hidden:
					says = append(says, "hide "+a.Route)
				case a.Title != "":
					says = append(says, "call "+a.Route+" \""+clean(a.Title)+"\"")
				default:
					says = append(says, "describe "+a.Route)
				}
			}
			return plan{Project: p, Says: "For AI assistants, " + strings.Join(says, ", ")}, nil
		},
		func(ctx context.Context, p plan, in writeIn, _ map[string]string) (string, string, error) {
			app, err := appOf(ctx, p.Project, in.App)
			if err != nil {
				return "", "", err
			}
			body := []map[string]any{}
			for _, a := range in.Actions {
				body = append(body, map[string]any{"path": a.Route, "title": a.Title, "description": a.Description, "hidden": a.Hidden})
			}
			var r res
			if err := s.call(ctx, "PUT", fmt.Sprintf("/api/projects/%d/link-apps/%s/actions", p.Project.id, app), map[string]any{"actions": body}, &r); err != nil {
				return "", "", err
			}
			msg := fmt.Sprintf("Saved. %s now lists %d screens at %s", clean(r.Doc.App.Name), r.Published, r.JSONURL)
			if len(r.Problems) > 0 {
				msg += ". The list fails its checks: " + strings.Join(r.Problems, "; ")
			}
			return msg, app, nil
		})
}
