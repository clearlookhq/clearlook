package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// linkWatch: the watcher (Deep Links PRD A8, DL-43). It sends open-rate and tap drops as alerts and
// a weekly summary through the project's Places; an agent can read the same week, and turn the
// summary on or off once the person agrees.
func (s *Service) linkWatch(srv *sdk.Server, c *caller) {
	type weekIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
	}
	add(s, srv, c, "links:read", "links_week", "Links this week",
		"The project's links over the last 7 days against the 7 before: taps, the share of page taps that went on to the app, installs and opens, the most tapped links and where taps came from, open link alerts (open-rate and tap drops, failed checks) and fixes waiting. The same summary goes to the project's Places on Mondays.",
		func(ctx context.Context, in weekIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var res struct {
				Week   map[string]any `json:"week"`
				Weekly bool           `json:"weekly"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/links/week", p.id), nil, &res); err != nil {
				return nil, Out{}, err
			}
			t := fmt.Sprint(res.Week["text"])
			if res.Weekly {
				t += "\n\nThis summary goes to the project's Places every Monday."
			} else {
				t += "\n\nThe Monday summary is off; set_links_weekly turns it on."
			}
			return text(t), Out{Project: &p, Result: res}, nil
		})

	type setIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Weekly  bool   `json:"weekly" jsonschema:"true sends the links summary to the project's Places every Monday; false stops it. Drop alerts keep coming either way."`
		confirmIn
	}
	addWrite(s, srv, c, "set_links_weekly", "Weekly links summary", "Turns the Monday links summary on or off for the project's Places, after the person confirms. Alerts about drops keep coming either way.", false,
		func(ctx context.Context, in setIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			says := "Stop the Monday links summary for " + p.Name + "."
			if in.Weekly {
				says = "Send the links summary to " + p.Name + "'s Places every Monday."
			}
			return plan{Project: p, Says: says}, nil
		},
		func(ctx context.Context, p plan, in setIn, _ map[string]string) (string, string, error) {
			if err := s.call(ctx, "PUT", fmt.Sprintf("/api/projects/%d/links/week", p.Project.id), map[string]any{"weekly": in.Weekly}, nil); err != nil {
				return "", "", err
			}
			if in.Weekly {
				return "The links summary goes out every Monday.", "", nil
			}
			return "The Monday links summary is off.", "", nil
		})
}
