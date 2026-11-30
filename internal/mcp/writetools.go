package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* The write tools (AI agents PRD 4.2). Each says exactly what it will do, waits for the person's yes
 * (addWrite), then makes the change through the app's own route, which checks their role again.
 * Values that came from the AI are quoted and cut short in what the person reads. */

func q(s string) string { return fmt.Sprintf("%q", clean(trunc(strings.TrimSpace(s), 80))) }

func (s *Service) writes(srv *sdk.Server, c *caller) {
	/* ── annotate: no confirmation (PRD 4.2: very low risk, undo in the app) ── */
	if c.grants[writeScope] {
		type noteIn struct {
			Project string `json:"project" jsonschema:"The project's slug, name or id."`
			Text    string `json:"text" jsonschema:"The note, up to 140 characters, like Launched pricing page."`
			At      string `json:"at,omitempty" jsonschema:"When: a date (2026-11-25) or a UTC time. Defaults to now."`
		}
		f := false
		sdk.AddTool(srv, &sdk.Tool{Name: "annotate", Title: "Add a chart note", Description: "Adds a note on the project's charts (a launch, a campaign, a fix) so later questions see it. Shown in the app, undoable for 7 days.",
			Annotations: &sdk.ToolAnnotations{Title: "Add a chart note", DestructiveHint: &f, OpenWorldHint: no()}},
			func(ctx context.Context, req *sdk.CallToolRequest, in noteIn) (*sdk.CallToolResult, Out, error) {
				cc := callerOf(ctx)
				if cc == nil || !cc.grants[writeScope] {
					return nil, Out{}, fail("insufficient_scope", "This connection may not make changes.", "Reconnect the app and tick Make changes on the consent screen.")
				}
				p, err := s.project(ctx, in.Project)
				if err != nil {
					return nil, Out{}, asTool(err)
				}
				var demo int
				s.Meta.QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE id = ? AND json_extract(settings, '$.demo') IS NOT NULL`, p.id).Scan(&demo)
				if demo > 0 {
					return text("The demo is read-only, so no note was added."), Out{Project: &p}, nil
				}
				if !s.underLimit(cc.who.UserID) {
					return nil, Out{}, fail("rate_limited", "That's 30 changes in the last hour, the limit.", "Wait a while, or add the note in the app.")
				}
				return doWrite(s, ctx, cc, "annotate", plan{Project: p}, in, map[string]string{"text": in.Text, "at": in.At},
					func(ctx context.Context, p plan, in noteIn, v map[string]string) (string, string, error) {
						var out struct{ ID, At, Text string }
						if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/notes", p.Project.id), map[string]string{"text": in.Text, "at": in.At}, &out); err != nil {
							return "", "", err
						}
						return fmt.Sprintf("Added the note %s at %s on %s. Undo it in Settings › AI › Changes.", q(out.Text), out.At, p.Project.Name), out.ID, nil
					})
			})
	}

	/* ── create_project: a new site, for setup from one prompt (go-to-market PRD 2) ── */
	type siteIn struct {
		URL  string `json:"url" jsonschema:"The site's address, like example.com or https://shop.example.com."`
		Name string `json:"name,omitempty" jsonschema:"What to call it; default the address. Use package.json's name or the folder name."`
		Team string `json:"team,omitempty" jsonschema:"The team's name, when the user is in more than one."`
		confirmIn
	}
	type team struct {
		id   int64
		name string
	}
	teamFor := func(ctx context.Context, uid int64, want string) (team, error) {
		rows, err := s.Meta.QueryContext(ctx, `SELECT o.id, o.name FROM memberships m JOIN organisations o ON o.id = m.organisation_id JOIN roles r ON r.id = m.role_id
			WHERE m.user_id = ? AND r.name IN ('owner', 'admin') ORDER BY o.id`, uid)
		if err != nil {
			return team{}, err
		}
		defer rows.Close()
		var ts []team
		var names []string
		for rows.Next() {
			var t team
			rows.Scan(&t.id, &t.name)
			ts = append(ts, t)
			names = append(names, t.name)
		}
		for _, t := range ts {
			if want != "" && strings.EqualFold(t.name, strings.TrimSpace(want)) {
				return t, nil
			}
		}
		switch {
		case len(ts) == 0:
			return team{}, fail("forbidden", "Only a team's owner or admin can add a site, and this account isn't one.", "Ask a team admin, or sign up for your own team.")
		case len(ts) == 1 && want == "":
			return ts[0], nil
		}
		return team{}, fail("which_team", "Say which team gets the site.", "Teams: "+strings.Join(names, ", ")+".")
	}
	addWrite(s, srv, c, "create_project", "Add a site", "Adds a website as a new project and gives back its write key, after the user confirms. Use it during setup when the site has no project yet.", false,
		func(ctx context.Context, in siteIn) (plan, error) {
			cc := callerOf(ctx)
			t, err := teamFor(ctx, cc.who.UserID, in.Team)
			if err != nil {
				return plan{}, err
			}
			u := strings.TrimSpace(in.URL)
			if u == "" {
				return plan{}, fail("missing_url", "Give the site's address, like example.com.", "")
			}
			name := strings.TrimSpace(in.Name)
			says := fmt.Sprintf("Add the site %s to the team %s", q(u), q(t.name))
			if name != "" {
				says += " as " + q(name)
			}
			return plan{Says: says, Fields: []field{{Key: "url", Title: "Address", Default: u, Required: true}, {Key: "name", Title: "Name (empty uses the address)", Default: name}}}, nil
		},
		func(ctx context.Context, p plan, in siteIn, v map[string]string) (string, string, error) {
			cc := callerOf(ctx)
			t, err := teamFor(ctx, cc.who.UserID, in.Team)
			if err != nil {
				return "", "", err
			}
			var out struct {
				ProjectID int64  `json:"project_id"`
				Name      string `json:"name"`
				Key       string `json:"key"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/orgs/%d/projects", t.id), map[string]string{"url": v["url"], "name": v["name"]}, &out); err != nil {
				return "", "", err
			}
			// an AI app that was given a list of projects gets this one too, so setup can go on
			if cc.who.Connection != 0 {
				s.Meta.ExecContext(ctx, `UPDATE mcp_connections SET project_ids = json_insert(project_ids, '$[#]', ?) WHERE id = ? AND json_valid(project_ids)`, out.ProjectID, cc.who.Connection)
			}
			return fmt.Sprintf("Added %s (project id %d). Its write key, public and safe in client code: %s\nNext: add the script with get_install_config, then verify_install.", q(out.Name), out.ProjectID, out.Key),
				strconv.FormatInt(out.ProjectID, 10), nil
		})

	/* ── start_import: the browser fallback for file uploads (PRD 5, 7.2) ── */
	type importIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Source  string `json:"source,omitempty" jsonschema:"What the file is from, if known: ga4, plausible, posthog, shopify or other."`
	}
	f := false
	sdk.AddTool(srv, &sdk.Tool{Name: "start_import", Title: "Import a file", Description: "Gives the user a link to import a history file (Google Analytics, Plausible, PostHog…) in the browser. Nothing is imported until they confirm there.",
		Annotations: &sdk.ToolAnnotations{Title: "Import a file", ReadOnlyHint: true, DestructiveHint: &f, OpenWorldHint: no()}},
		func(ctx context.Context, req *sdk.CallToolRequest, in importIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, asTool(err)
			}
			link := strings.TrimSuffix(s.BaseURL, "/") + fmt.Sprintf("/p/%d/settings?tab=project#import", p.id)
			return text("Ask the user to open this link and choose the file there (it needs a project admin; imports only fill days before the project's own data begins, and can be undone for 7 days):\n" + link),
				Out{Project: &p, Result: map[string]any{"url": link}}, nil
		})

	/* ── create_goal ── */
	type goalIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Name    string `json:"name" jsonschema:"What people call it, like Sign up."`
		Kind    string `json:"kind" jsonschema:"event (an event name from get_schema), path (a page, * matches anything) or payment (a payment confirmed by the site's payment provider; match is ignored)."`
		Match   string `json:"match" jsonschema:"The event name, like signed_up, or the path, like /thank-you."`
		confirmIn
	}
	addWrite(s, srv, c, "create_goal", "Create a goal", "Adds a goal (a page or an event) after the user confirms it.", false,
		func(ctx context.Context, in goalIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if in.Kind != "event" && in.Kind != "path" && in.Kind != "payment" {
				return plan{}, fail("invalid_kind", "kind must be event, path or payment.", "")
			}
			if in.Kind == "payment" {
				in.Match = "$payment"
			}
			if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Match) == "" {
				return plan{}, fail("missing_fields", "A goal needs a name and what to match.", "")
			}
			return plan{Project: p, Says: fmt.Sprintf("Create goal %s (%s %s) on %s", q(in.Name), in.Kind, q(in.Match), p.Name),
				Fields: []field{{Key: "name", Title: "Name", Default: in.Name, Required: true}, {Key: "kind", Title: "Kind", Default: in.Kind, Choices: []string{"event", "path", "payment"}, Required: true},
					{Key: "match", Title: "Event name or page", Default: in.Match, Required: true}}}, nil
		},
		func(ctx context.Context, p plan, _ goalIn, v map[string]string) (string, string, error) {
			var out map[string]any
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/goals", p.Project.id), map[string]string{"name": v["name"], "kind": v["kind"], "match": v["match"]}, &out); err != nil {
				return "", "", err
			}
			id := fmt.Sprint(out["id"])
			return fmt.Sprintf("Created goal %s on %s. It counts past visits too. Undo: delete_goal.", q(v["name"]), p.Project.Name), id, nil
		})

	/* ── create_funnel (scan --apply, Databuddy PRD SC-3): a web funnel from goals, by name ── */
	type funnelIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		Name    string   `json:"name" jsonschema:"What people call it, like Pricing to paid."`
		Steps   []string `json:"steps" jsonschema:"2 to 10 goal names, in the order people reach them (list_goals shows them)."`
		confirmIn
	}
	goalIDs := func(ctx context.Context, p ProjectRef, names []string) ([]string, error) {
		var out struct {
			Goals []struct{ ID, Name string } `json:"goals"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/goals", p.id), nil, &out); err != nil {
			return nil, err
		}
		var ids []string
		for _, n := range names {
			id := ""
			for _, g := range out.Goals {
				if strings.EqualFold(g.Name, strings.TrimSpace(n)) {
					id = g.ID
				}
			}
			if id == "" {
				return nil, fail("unknown_goal", "No goal called "+q(n)+".", "Create it first with create_goal.")
			}
			ids = append(ids, id)
		}
		return ids, nil
	}
	addWrite(s, srv, c, "create_funnel", "Create a funnel", "Adds a web funnel made of goals, in order, after the user confirms it.", false,
		func(ctx context.Context, in funnelIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if strings.TrimSpace(in.Name) == "" || len(in.Steps) < 2 || len(in.Steps) > 10 {
				return plan{}, fail("invalid_funnel", "A funnel needs a name and 2 to 10 steps.", "")
			}
			if _, err := goalIDs(ctx, p, in.Steps); err != nil {
				return plan{}, err
			}
			return plan{Project: p, Says: fmt.Sprintf("Create funnel %s (%s) on %s", q(in.Name), strings.Join(in.Steps, " → "), p.Name),
				Fields: []field{{Key: "name", Title: "Name", Default: in.Name, Required: true}}}, nil
		},
		func(ctx context.Context, p plan, in funnelIn, v map[string]string) (string, string, error) {
			ids, err := goalIDs(ctx, p.Project, in.Steps)
			if err != nil {
				return "", "", err
			}
			var out map[string]any
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/web-funnels", p.Project.id), map[string]any{"name": v["name"], "goal_ids": ids}, &out); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Created funnel %s on %s. It counts past visits too.", q(v["name"]), p.Project.Name), fmt.Sprint(out["id"]), nil
		})

	/* ── create_monitor ── */
	type monitorIn struct {
		Project   string `json:"project" jsonschema:"The project's slug, name or id."`
		URL       string `json:"url" jsonschema:"The page to check, like https://example.com."`
		IntervalS int    `json:"interval_s,omitempty" jsonschema:"How often to check, in seconds: 60, 180 (default) or 300."`
		confirmIn
	}
	addWrite(s, srv, c, "create_monitor", "Create an uptime monitor", "Adds an uptime monitor for a page after the user confirms it. Counts towards the plan's monitors.", false,
		func(ctx context.Context, in monitorIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			u, err := url.Parse(strings.TrimSpace(in.URL))
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return plan{}, fail("invalid_url", "Give a full address, like https://example.com.", "")
			}
			iv := in.IntervalS
			if iv != 60 && iv != 300 {
				iv = 180
			}
			return plan{Project: p, Says: fmt.Sprintf("Check %s every %d minutes on %s", q(u.String()), iv/60, p.Name),
				Fields: []field{{Key: "url", Title: "Address", Default: u.String(), Required: true}, {Key: "interval_s", Title: "Check every (seconds)", Default: strconv.Itoa(iv), Choices: []string{"60", "180", "300"}, Required: true}}}, nil
		},
		func(ctx context.Context, p plan, _ monitorIn, v map[string]string) (string, string, error) {
			iv, _ := strconv.Atoi(v["interval_s"])
			var out map[string]any
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/monitors", p.Project.id), map[string]any{"input": v["url"], "interval_s": iv}, &out); err != nil {
				return "", "", err
			}
			ref := fmt.Sprint(orAny(out["id"], out["monitor"]))
			return fmt.Sprintf("Watching %s every %d minutes. Undo: pause_monitor.", q(v["url"]), iv/60), ref, nil
		})

	/* ── create_short_link ── */
	type linkIn struct {
		Project     string `json:"project" jsonschema:"The project's slug, name or id."`
		Destination string `json:"destination" jsonschema:"Where the link goes, a full https address."`
		Slug        string `json:"slug,omitempty" jsonschema:"The short part, like spring; empty picks one."`
		UTMSource   string `json:"utm_source,omitempty"`
		UTMMedium   string `json:"utm_medium,omitempty"`
		UTMCampaign string `json:"utm_campaign,omitempty"`
		confirmIn
	}
	addWrite(s, srv, c, "create_short_link", "Create a short link", "Creates a short link with campaign tags after the user confirms it. It's public once shared.", false,
		func(ctx context.Context, in linkIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			u, err := url.Parse(strings.TrimSpace(in.Destination))
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return plan{}, fail("invalid_url", "The destination must be a full address, like https://example.com/pricing.", "")
			}
			return plan{Project: p, Says: fmt.Sprintf("Create a short link to %s on %s", q(u.String()), p.Name),
				Fields: []field{{Key: "destination", Title: "Goes to", Default: u.String(), Required: true}, {Key: "slug", Title: "Short part (empty picks one)", Default: in.Slug},
					{Key: "utm_source", Title: "utm_source", Default: in.UTMSource}, {Key: "utm_medium", Title: "utm_medium", Default: in.UTMMedium}, {Key: "utm_campaign", Title: "utm_campaign", Default: in.UTMCampaign}}}, nil
		},
		func(ctx context.Context, p plan, _ linkIn, v map[string]string) (string, string, error) {
			body := map[string]any{"destination": v["destination"]}
			if v["slug"] != "" {
				body["slug"] = v["slug"]
			}
			utm := map[string]string{}
			for _, k := range []string{"utm_source", "utm_medium", "utm_campaign"} {
				if v[k] != "" {
					utm[strings.TrimPrefix(k, "utm_")] = v[k]
				}
			}
			if len(utm) > 0 {
				body["utm"] = utm
			}
			var out map[string]any
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/links", p.Project.id), body, &out); err != nil {
				return "", "", err
			}
			short := fmt.Sprint(orAny(out["short_url"], out["url"]))
			return fmt.Sprintf("Created %s, going to %s.", short, q(v["destination"])), fmt.Sprint(out["id"]), nil
		})

	/* ── create_alert ── */
	type alertIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Kind    string `json:"kind" jsonschema:"traffic_drop, goal_drop, error_spike, new_error, tracking_stopped or site_down."`
		Value   string `json:"value,omitempty" jsonschema:"traffic_drop and goal_drop: how far below usual in % (30, 50, 70); error_spike: times the usual (2, 3, 5, 10)."`
		confirmIn
	}
	alertNames := map[string]string{"traffic_drop": "Traffic drops", "goal_drop": "A goal drops", "error_spike": "Errors spike", "new_error": "A new error appears", "tracking_stopped": "Tracking stops", "site_down": "My site goes down"}
	alertParam := map[string]string{"traffic_drop": "drop", "goal_drop": "drop", "error_spike": "times"}
	addWrite(s, srv, c, "create_alert", "Turn on an alert", "Turns on an alert (and its threshold) after the user confirms it; it goes to the project's alert channels.", false,
		func(ctx context.Context, in alertIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			title, ok := alertNames[in.Kind]
			if !ok {
				return plan{}, fail("invalid_kind", "Unknown alert "+q(in.Kind)+".", "Use traffic_drop, goal_drop, error_spike, new_error, tracking_stopped or site_down.")
			}
			f := []field{{Key: "kind", Title: "Alert", Default: in.Kind, Choices: []string{in.Kind}, Required: true}}
			says := fmt.Sprintf("Turn on the alert %q on %s", title, p.Name)
			if alertParam[in.Kind] != "" && in.Value != "" {
				f = append(f, field{Key: "value", Title: "Threshold", Default: in.Value})
				says += " with threshold " + q(in.Value)
			}
			return plan{Project: p, Says: says, Fields: f}, nil
		},
		func(ctx context.Context, p plan, in alertIn, v map[string]string) (string, string, error) {
			body := map[string]any{"enabled": true}
			if k := alertParam[in.Kind]; k != "" && v["value"] != "" {
				n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(v["value"], "%"), "x"), 64)
				if err != nil {
					return "", "", fail("invalid_value", "The threshold must be a number.", "")
				}
				body["values"] = map[string]float64{k: n}
			}
			if err := s.call(ctx, "PATCH", fmt.Sprintf("/api/projects/%d/alert-rules/%s", p.Project.id, url.PathEscape(in.Kind)), body, nil); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Alert %q is on; it goes to %s's alert channels. Undo: delete_alert.", alertNames[in.Kind], p.Project.Name), in.Kind, nil
		})

	/* ── delete_alert (turns it off) ── */
	type offIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Kind    string `json:"kind" jsonschema:"The alert to turn off, like traffic_drop."`
		confirmIn
	}
	addWrite(s, srv, c, "delete_alert", "Turn off an alert", "Turns an alert off after the user types its name to confirm.", true,
		func(ctx context.Context, in offIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			title, ok := alertNames[in.Kind]
			if !ok {
				return plan{}, fail("invalid_kind", "Unknown alert "+q(in.Kind)+".", "")
			}
			return plan{Project: p, Says: fmt.Sprintf("Turn off the alert %q on %s", title, p.Name), TypeName: in.Kind}, nil
		},
		func(ctx context.Context, p plan, in offIn, _ map[string]string) (string, string, error) {
			if err := s.call(ctx, "PATCH", fmt.Sprintf("/api/projects/%d/alert-rules/%s", p.Project.id, url.PathEscape(in.Kind)), map[string]any{"enabled": false}, nil); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Alert %q is off.", alertNames[in.Kind]), in.Kind, nil
		})

	/* ── delete_goal ── */
	type delGoalIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Goal    string `json:"goal" jsonschema:"The goal's name."`
		confirmIn
	}
	findGoal := func(ctx context.Context, p ProjectRef, name string) (string, string, error) {
		var out struct {
			Goals []struct{ ID, Name string } `json:"goals"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/goals", p.id), nil, &out); err != nil {
			return "", "", err
		}
		var names []string
		for _, g := range out.Goals {
			if strings.EqualFold(g.Name, strings.TrimSpace(name)) {
				return g.ID, g.Name, nil
			}
			names = append(names, g.Name)
		}
		return "", "", fail("unknown_goal", "No goal called "+q(name)+".", "Goals in this project: "+strings.Join(names, ", ")+".")
	}
	addWrite(s, srv, c, "delete_goal", "Delete a goal", "Deletes a goal after the user types its name to confirm. Its past numbers go with it.", true,
		func(ctx context.Context, in delGoalIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			_, name, err := findGoal(ctx, p, in.Goal)
			if err != nil {
				return plan{}, err
			}
			return plan{Project: p, Says: fmt.Sprintf("Delete the goal %s on %s", q(name), p.Name), TypeName: name}, nil
		},
		func(ctx context.Context, p plan, in delGoalIn, _ map[string]string) (string, string, error) {
			id, name, err := findGoal(ctx, p.Project, in.Goal)
			if err != nil {
				return "", "", err
			}
			if err := s.call(ctx, "DELETE", fmt.Sprintf("/api/projects/%d/goals/%s", p.Project.id, url.PathEscape(id)), nil, nil); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Deleted the goal %s.", q(name)), id, nil
		})

	/* ── pause_monitor ── */
	type pauseIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Monitor string `json:"monitor" jsonschema:"The monitor's name or address."`
		confirmIn
	}
	findMonitor := func(ctx context.Context, p ProjectRef, which string) (string, string, error) {
		var out struct {
			Monitors []struct{ ID, Name, Target string } `json:"monitors"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/monitors", p.id), nil, &out); err != nil {
			return "", "", err
		}
		var names []string
		for _, m := range out.Monitors {
			if strings.EqualFold(m.Name, strings.TrimSpace(which)) || strings.EqualFold(m.Target, strings.TrimSpace(which)) {
				return m.ID, orStr(m.Name, m.Target), nil
			}
			names = append(names, orStr(m.Name, m.Target))
		}
		return "", "", fail("unknown_monitor", "No monitor called "+q(which)+".", "Monitors: "+strings.Join(names, ", ")+".")
	}
	addWrite(s, srv, c, "pause_monitor", "Pause a monitor", "Pauses an uptime monitor after the user types its name to confirm.", true,
		func(ctx context.Context, in pauseIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			_, name, err := findMonitor(ctx, p, in.Monitor)
			if err != nil {
				return plan{}, err
			}
			return plan{Project: p, Says: fmt.Sprintf("Pause the monitor %s on %s", q(name), p.Name), TypeName: name}, nil
		},
		func(ctx context.Context, p plan, in pauseIn, _ map[string]string) (string, string, error) {
			id, name, err := findMonitor(ctx, p.Project, in.Monitor)
			if err != nil {
				return "", "", err
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/monitors/%s/pause", p.Project.id, url.PathEscape(id)), map[string]any{}, nil); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Paused %s. It stops checking until you resume it in the app.", q(name)), id, nil
		})
}
