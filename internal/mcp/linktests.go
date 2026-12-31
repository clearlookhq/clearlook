package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// linkTests: tested suggestions (Deep Links PRD A9, DL-44). Suggestions to send one source's taps
// another way run as A/B tests with stop rules; an agent may read them, ask for one, and start,
// stop, apply or undo one only after the person says yes (addWrite asks).
func (s *Service) linkTests(srv *sdk.Server, c *caller) {
	type test struct {
		ID         string `json:"id"`
		AppID      string `json:"app_id"`
		AppName    string `json:"app_name"`
		Source     string `json:"source"`
		SourceName string `json:"source_name"`
		State      string `json:"state"`
		Title      string `json:"title"`
		Reason     string `json:"reason"`
		Summary    string `json:"summary"`
		Winner     string `json:"winner"`
		Variant    string `json:"variant"`
	}
	type listOut struct {
		Tests   []test `json:"tests"`
		Sources []struct {
			AppID  string  `json:"app_id"`
			Source string  `json:"source"`
			Name   string  `json:"name"`
			Path   string  `json:"path"`
			People int64   `json:"people"`
			Rate   float64 `json:"rate"`
		} `json:"sources"`
		Note string `json:"note"`
	}
	type listIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
	}
	add(s, srv, c, "links:read", "list_link_tests", "Link tests",
		"Suggested and running A/B tests of how one place's taps reach the app on Android (the landing page first, or straight to the app or store), with why each was suggested, the numbers so far and the verdict: a winner, no difference, or a split that went wrong. Also lists each source's people and install rate over 4 weeks.",
		func(ctx context.Context, in listIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var res listOut
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-tests", p.id), nil, &res); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			if len(res.Tests) == 0 {
				b.WriteString("No tests yet. One is suggested when the numbers show another way may do better; ask_link_test asks for one.\n")
			}
			for _, t := range res.Tests {
				fmt.Fprintf(&b, "%s · %s · %s (%s)\n%s\n", t.ID, clean(t.AppName), t.Title, strings.ReplaceAll(t.State, "_", " "), t.Reason)
				if t.Summary != "" {
					b.WriteString(t.Summary + "\n")
				}
				b.WriteString("\n")
			}
			if len(res.Sources) > 0 {
				b.WriteString("Sources over 4 weeks (Android):\n")
				for _, x := range res.Sources {
					fmt.Fprintf(&b, "  %s (source %s, app_id %s): %d people, %.1f%% installed, path %s\n", x.Name, x.Source, x.AppID, x.People, x.Rate*100, x.Path)
				}
			}
			b.WriteString(res.Note)
			return text(strings.TrimSpace(b.String())), Out{Project: &p, Result: res}, nil
		})

	type askIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		App     string `json:"app_id" jsonschema:"The app's id (app_…), as list_link_tests shows it with each source."`
		Source  string `json:"source" jsonschema:"Where taps come from: an app's browser (instagram, tiktok, facebook, threads, line, gmail) or a browser (chrome, samsung_internet, firefox, edge, opera, google)."`
		confirmIn
	}
	addWrite(s, srv, c, "ask_link_test", "Suggest a link test", "Adds a suggested test for one app and source: the other way from today's (the landing page first, or straight to the app or store). Nothing changes until link_test starts it.", false,
		func(ctx context.Context, in askIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if in.App == "" || in.Source == "" {
				return plan{}, fail("missing", "Pass app_id and source.", "list_link_tests lists each source with its app id and numbers.")
			}
			return plan{Project: p, Says: "Suggest a test of the other way for " + in.Source + " taps on Android"}, nil
		},
		func(ctx context.Context, p plan, in askIn, _ map[string]string) (string, string, error) {
			var t test
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-tests", p.Project.id), map[string]any{"app_id": in.App, "source": in.Source}, &t); err != nil {
				return "", "", err
			}
			return "Suggested " + t.ID + ": " + t.Title + ". Start it with link_test.", t.ID, nil
		})

	type actIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Test    string `json:"test" jsonschema:"The test's id (abt_…), from list_link_tests."`
		Action  string `json:"action" jsonschema:"start (half of the source's taps go the other way), stop, apply (send them all the winning way), undo, or dismiss."`
		confirmIn
	}
	addWrite(s, srv, c, "link_test", "Run a link test", "Starts, stops, applies, undoes or dismisses a link test, after the person confirms. Starting and applying change where real people's taps go on Android.", false,
		func(ctx context.Context, in actIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			verbs := map[string]string{"start": "Start", "stop": "Stop", "apply": "Apply the winner of", "undo": "Undo", "dismiss": "Dismiss"}
			if verbs[in.Action] == "" {
				return plan{}, fail("invalid_action", "action must be start, stop, apply, undo or dismiss.", "start runs a suggested test; apply sends every tap the winning way; undo puts it back.")
			}
			var res listOut
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-tests", p.id), nil, &res); err != nil {
				return plan{}, err
			}
			for _, t := range res.Tests {
				if t.ID == in.Test {
					says := verbs[in.Action] + " the test: " + t.Title
					if in.Action == "start" {
						says += ". Half of " + t.SourceName + "'s taps on Android go the other way for up to 4 weeks"
					}
					return plan{Project: p, Says: says}, nil
				}
			}
			return plan{}, fail("not_found", "No test "+in.Test+" in "+p.Name+".", "Call list_link_tests and pass one of its ids.")
		},
		func(ctx context.Context, p plan, in actIn, _ map[string]string) (string, string, error) {
			var res struct {
				Message string `json:"message"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-tests/%s", p.Project.id, in.Test), map[string]any{"action": in.Action}, &res); err != nil {
				return "", "", err
			}
			return res.Message, in.Test, nil
		})
}
