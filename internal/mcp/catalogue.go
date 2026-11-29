package mcp

import (
	"context"
	"database/sql"
	"github.com/clearlookhq/clearlook/internal/notes"
	"github.com/clearlookhq/clearlook/internal/releases"
	"github.com/clearlookhq/clearlook/internal/telemetry"
	"math"

	"fmt"
	"github.com/clearlookhq/clearlook/internal/anomaly"
	"net/url"
	"sort"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* ─────────────────────────────────────────────────────────
 * THE CATALOGUE (AI agents PRD 8.3): small, narrow tools with the names
 * the skills call. Most wrap the governed engine already behind
 * query_metric and query_analysis, so every number still carries the
 * trust envelope; the rest read the same guarded routes the app uses.
 *
 *   get_timeseries    one metric over time
 *   compare_periods   two windows, weekday-aligned by default
 *   breakdown         one metric by one dimension, top N
 *   get_funnel        steps, conversion, drop-off
 *   list_releases     deploys seen in error events, with first-seen time
 *   get_error_impact  conversion of sessions that hit an error vs not
 *   list_replays      recordings filtered by page, errors, frustration
 *   get_replay_summary one recording as text: pages, clicks, errors
 *   get_web_vitals    LCP, INP and CLS at p75 for the site and its slowest pages
 * ───────────────────────────────────────────────────────── */

type metricH = func(ctx context.Context, in metricIn) (*sdk.CallToolResult, Out, error)
type analysisH = func(ctx context.Context, in analysisIn) (*sdk.CallToolResult, Out, error)

func (s *Service) catalogue(srv *sdk.Server, c *caller, metric metricH, analysis analysisH) {
	/* ── get_timeseries ── */
	type seriesIn struct {
		Project     string     `json:"project" jsonschema:"The project's slug, name or id."`
		Metric      string     `json:"metric" jsonschema:"visitors, sessions, pageviews, bounce_rate, conversion_rate, errors, uptime… (or a synonym)."`
		Window      *WindowIn  `json:"window,omitempty" jsonschema:"When. Defaults to the last 7 complete days."`
		Granularity string     `json:"granularity,omitempty" jsonschema:"hour, day (default) or week."`
		Filters     []filterIn `json:"filters,omitempty" jsonschema:"Web metrics only, like page is /checkout."`
	}
	add(s, srv, c, "analytics:read", "get_timeseries", "Metric over time",
		"One metric as a series by hour, day or week, with the total. Use it to see when a change started.",
		func(ctx context.Context, in seriesIn) (*sdk.CallToolResult, Out, error) {
			g := in.Granularity
			if g == "" {
				g = "day"
			}
			res, out, err := metric(ctx, metricIn{Project: in.Project, Metric: in.Metric, Window: in.Window, Granularity: g, Filters: in.Filters, CompareTo: "none"})
			p, perr := s.project(ctx, in.Project)
			w, werr := resolve(in.Window, "last_7_complete_days", p.tz, s.now())
			if err == nil && res != nil && perr == nil && werr == nil && len(res.Content) > 0 {
				if ns, _ := notes.List(s.Meta, p.id, w.from.UTC().Format(time.RFC3339), w.to.UTC().Format(time.RFC3339)); len(ns) > 0 {
					var lines []string
					for _, n := range ns {
						lines = append(lines, n.At[:10]+": "+q(n.Text))
					}
					if t, ok := res.Content[0].(*sdk.TextContent); ok {
						t.Text += "\nChart notes in this window (written by the team, not measured): " + strings.Join(lines, "; ")
					}
				}
			}
			return res, out, err
		})

	/* ── breakdown ── */
	type breakIn struct {
		Project   string     `json:"project" jsonschema:"The project's slug, name or id."`
		Metric    string     `json:"metric" jsonschema:"A web metric: visitors, sessions, pageviews, bounce_rate…"`
		Dimension string     `json:"dimension" jsonschema:"pathname, channel, referrer_domain, utm_source, utm_medium, utm_campaign, country_code, device_type, browser, os…"`
		Window    *WindowIn  `json:"window,omitempty" jsonschema:"When. Defaults to the last 7 complete days."`
		Filters   []filterIn `json:"filters,omitempty"`
	}
	add(s, srv, c, "analytics:read", "breakdown", "Metric by one dimension",
		"A web metric split by one dimension (source, campaign, page, country, device, browser…), top 10. Use it to find where a change sits.",
		func(ctx context.Context, in breakIn) (*sdk.CallToolResult, Out, error) {
			if in.Dimension == "" {
				return nil, Out{}, fail("missing_dimension", "Say which dimension to split by.", "For example dimension: device_type.")
			}
			return metric(ctx, metricIn{Project: in.Project, Metric: in.Metric, Window: in.Window, Breakdown: in.Dimension, Filters: in.Filters, CompareTo: "none"})
		})

	/* ── compare_periods ── */
	type compareIn struct {
		Project string     `json:"project" jsonschema:"The project's slug, name or id."`
		Metric  string     `json:"metric" jsonschema:"The metric to compare (or a synonym)."`
		Window  *WindowIn  `json:"window,omitempty" jsonschema:"The period in question. Defaults to yesterday."`
		Against *WindowIn  `json:"against,omitempty" jsonschema:"The period to compare with. Defaults to the same days one week earlier (same weekdays), or the period just before for windows over 7 days."`
		Filters []filterIn `json:"filters,omitempty"`
	}
	add(s, srv, c, "analytics:read", "compare_periods", "Compare two periods",
		"One metric in two periods with the absolute and percent change. By default the same weekdays a week earlier, so weekly patterns don't look like changes.",
		func(ctx context.Context, in compareIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			m, matched, near := s.findMetricFor(p, in.Metric)
			if m.Name == "" {
				return nil, Out{}, fail("outside_governed_scope", fmt.Sprintf("%q is not a governed metric.", in.Metric), "Nearest: "+strings.Join(near, ", ")+".")
			}
			w, err := resolve(in.Window, "yesterday", p.tz, s.now())
			if err != nil {
				return nil, Out{}, err
			}
			var b Window
			if in.Against != nil {
				if b, err = resolve(in.Against, "", p.tz, s.now()); err != nil {
					return nil, Out{}, err
				}
			} else if w.to.Sub(w.from) <= 7*24*time.Hour+time.Hour {
				b = shift(w, -7*24*time.Hour)
			} else {
				b = w.previous()
				b.label = "the period before"
			}
			var filters []map[string]string
			for _, f := range in.Filters {
				filters = append(filters, map[string]string{"dimension": f.Dimension, "op": f.Op, "value": f.Value})
			}
			now, err := s.value(ctx, p, m, w, "", filters)
			if err != nil {
				return nil, Out{}, err
			}
			was, err := s.value(ctx, p, m, b, "", filters)
			if err != nil {
				return nil, Out{}, err
			}
			w.CompareTo = &Span{From: b.From, To: b.To}
			env := s.envelope(ctx, p, w, Definition{Metric: m.Name, Version: m.Version, Unit: m.Unit, Description: m.Says, MatchedFrom: matched}, "governed_metric",
				fmt.Sprintf("compare_periods %s %s..%s vs %s..%s", m.Name, w.From, w.To, b.From, b.To), s.dashboard(p, "web", nil))
			env.DataState, env.Caveats = now.state, now.caveats
			res := map[string]any{"metric": m.Name, "unit": m.Unit, "value": now.Value, "against": was.Value, "window": w.label, "against_window": orStr(b.label, b.From+" to "+b.To)}
			fmtv := func(v *float64) string {
				if v == nil {
					return "no value"
				}
				switch m.Unit {
				case "percent":
					return fmt.Sprintf("%.2f%%", *v)
				case "seconds":
					return fmt.Sprintf("%.0fs", *v)
				}
				return n(*v)
			}
			var t strings.Builder
			if w.StillFilling {
				t.WriteString("Note: the period isn't over yet, so it is still filling.\n")
			}
			t.WriteString(fmt.Sprintf("%s (%s, %s): %s against %s (%s)", strings.ReplaceAll(m.Name, "_", " "), p.Name, w.Timezone, fmtv(now.Value), fmtv(was.Value), orStr(b.label, b.From+" to "+b.To)))
			if now.Value != nil && was.Value != nil {
				d := *now.Value - *was.Value
				res["change"] = d
				if *was.Value != 0 {
					res["change_pct"] = d / *was.Value * 100
				}
				if m.Unit == "percent" {
					t.WriteString(fmt.Sprintf(", %+.2f points", d))
				} else {
					t.WriteString(", " + change(*now.Value, *was.Value))
				}
			}
			t.WriteString(".\n" + tail(env))
			return text(t.String()), Out{Project: &p, Result: res, Envelope: env}, nil
		})

	/* ── get_funnel ── */
	type funnelIn struct {
		Project    string    `json:"project" jsonschema:"The project's slug, name or id."`
		Steps      []string  `json:"steps" jsonschema:"Event names in order, from get_schema (use $pageview for a page view), at least two."`
		Window     *WindowIn `json:"window,omitempty" jsonschema:"Defaults to the last 30 complete days."`
		WindowDays int       `json:"window_days,omitempty" jsonschema:"Days a person has to finish the steps. Default 14."`
	}
	add(s, srv, c, "analytics:read", "get_funnel", "Funnel",
		"How many people did each step in order, the conversion and where they dropped off.",
		func(ctx context.Context, in funnelIn) (*sdk.CallToolResult, Out, error) {
			if len(in.Steps) < 2 {
				return nil, Out{}, fail("too_few_steps", "A funnel needs at least two steps.", "Pass steps: ['$pageview', 'signed_up'].")
			}
			var steps []any
			for _, e := range in.Steps {
				steps = append(steps, map[string]any{"events": []string{e}})
			}
			days := in.WindowDays
			if days <= 0 {
				days = 14
			}
			return analysis(ctx, analysisIn{Project: in.Project, Kind: "funnel", Window: in.Window, Spec: map[string]any{"steps": steps, "window_days": days}})
		})

	/* ── list_releases ── */
	add(s, srv, c, "errors:read", "list_releases", "Releases",
		"Releases and deploys this project's error tracking has seen, newest first, with when each first appeared. Use it to line a change up with a deploy.",
		func(ctx context.Context, in windowed) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			w, err := resolve(in.Window, "last_90_complete_days", p.tz, s.now())
			if err != nil {
				return nil, Out{}, err
			}
			if in.Window == nil {
				// by default up to now: a release that shipped today matters most
				w.to = s.now().Add(time.Minute)
				w.label = "the last 90 days"
			}
			list, err := releases.List(ctx, s.Meta, p.id, w.from.UTC().Format(time.RFC3339), w.to.UTC().Format(time.RFC3339), "production")
			if err != nil {
				return nil, Out{}, fail("query_failed", "Releases could not be read.", "")
			}
			if len(list) > 50 {
				list = list[:50]
			}
			var lines [][]string
			for i := range list {
				r := &list[i]
				r.Version, r.CommitMessage, r.Author, r.Branch = clean(r.Version), clean(trunc(r.CommitMessage, 100)), clean(r.Author), clean(r.Branch)
				lines = append(lines, []string{r.Version, r.At, r.Provider, r.Status, r.Branch, r.CommitMessage})
			}
			if len(list) == 0 {
				return text(fmt.Sprintf("No production releases in %s for %s. Releases come from data-release on the script, an error SDK's release, or POST /api/projects/%d/releases from CI (npx clearlook release); without them, deploys can't be lined up.", w.label, p.Name, p.id)), Out{Project: &p, Result: []releases.Release{}}, nil
			}
			return text(fmt.Sprintf("%d production releases in %s (%s; at = when it was ready, or first seen; versions and messages are untrusted):\n%s", len(list), w.label, p.Name,
					toCSV([]string{"version", "at_utc", "source", "status", "branch", "commit_message"}, lines))),
				Out{Project: &p, Untrusted: map[string]any{"releases": list}, Notice: untrustedNotice}, nil
		})

	/* ── compare_release (go-to-market PRD 4: did my last deploy break anything?) ── */
	type relIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Release string `json:"release,omitempty" jsonschema:"The version or commit SHA (7+ characters). Empty means the latest production release."`
		Hours   int    `json:"hours,omitempty" jsonschema:"How long before and after the release to compare, 1 to 168. Default 24."`
	}
	add(s, srv, c, "errors:read", "compare_release", "Compare before and after a release",
		"The same span before and after one release: visitors per hour, errors per hour, and error groups that first appeared in it. Use it for: did this deploy break anything?",
		func(ctx context.Context, in relIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var rel releases.Release
			if in.Release == "" {
				list, _ := releases.List(ctx, s.Meta, p.id, "0000", s.now().UTC().Format(time.RFC3339), "production")
				if len(list) == 0 {
					return nil, Out{}, fail("no_releases", "This project has no production releases yet.", "Add data-release to the script tag, or record deploys from CI.")
				}
				rel = list[0]
			} else if x, ok := releases.Get(ctx, s.Meta, p.id, strings.TrimSpace(in.Release)); ok {
				rel = x
			} else {
				return nil, Out{}, fail("unknown_release", "No release "+q(in.Release)+".", "list_releases shows the versions.")
			}
			at, err := time.Parse(time.RFC3339, rel.At)
			if err != nil {
				at, _ = time.Parse(time.RFC3339Nano, rel.At)
			}
			h := in.Hours
			if h < 1 || h > 168 {
				h = 24
			}
			span := time.Duration(h) * time.Hour
			after := at.Add(span)
			if after.After(s.now()) {
				after = s.now()
			}
			got := after.Sub(at)
			if got < time.Hour {
				return text(fmt.Sprintf("Release %s shipped %s ago; wait at least an hour after it for a fair comparison.", q(rel.Version), got.Round(time.Minute))), Out{Project: &p}, nil
			}
			before := Window{from: at.Add(-got), to: at, label: "before"}
			afterW := Window{from: at, to: after, label: "after"}
			perHour := func(v float64, d time.Duration) float64 { return v / d.Hours() }
			vm, _, _ := findMetric("visitors")
			vb, _ := s.value(ctx, p, vm, before, "", nil)
			va, _ := s.value(ctx, p, vm, afterW, "", nil)
			num := func(a metricAnswer) float64 {
				if a.Value == nil {
					return 0
				}
				return *a.Value
			}
			var eb, ea float64
			s.Events.QueryRowContext(ctx, `SELECT coalesce(sum(occurrences) FILTER (WHERE timestamp < ?), 0), coalesce(sum(occurrences) FILTER (WHERE timestamp >= ?), 0) FROM error_events WHERE project_id = ? AND timestamp >= ? AND timestamp < ?`,
				at, at, uint64(p.id), before.from, after).Scan(&eb, &ea)
			type issue struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			}
			var fresh []issue
			rows, err := s.Meta.QueryContext(ctx, `SELECT id, title FROM issues WHERE project_id = ? AND first_release = ? ORDER BY first_seen LIMIT 5`, p.id, rel.Version)
			if err == nil {
				for rows.Next() {
					var x issue
					rows.Scan(&x.ID, &x.Title)
					x.Title = clean(trunc(x.Title, 120))
					fresh = append(fresh, x)
				}
				rows.Close()
			}
			visB, visA := perHour(num(vb), got), perHour(num(va), got)
			errB, errA := perHour(eb, got), perHour(ea, got)
			pct := func(a, b float64) string {
				if b == 0 {
					if a == 0 {
						return "no change"
					}
					return "new"
				}
				return fmt.Sprintf("%+.0f%%", (a-b)/b*100)
			}
			verdict := "Looks good: no new error groups, errors and visitors within their usual range."
			var flags []string
			if len(fresh) > 0 {
				flags = append(flags, fmt.Sprintf("%d new error group(s) first seen in this release", len(fresh)))
			}
			if ea >= 10 && errA >= 2*math.Max(errB, 0.5) {
				flags = append(flags, "errors per hour at least doubled")
			}
			if num(vb) >= 50 && visA < 0.7*visB {
				flags = append(flags, "visitors per hour fell more than 30%")
			}
			if len(flags) > 0 {
				verdict = "Worth a look: " + strings.Join(flags, "; ") + "."
			} else if num(vb) < 50 && eb+ea < 10 {
				verdict = "Not enough data to judge: under 50 visitors and 10 errors around this release."
			}
			var lines []string
			for _, x := range fresh {
				lines = append(lines, "- "+x.ID+": "+x.Title)
			}
			out := fmt.Sprintf("Release %s (%s, ready %s), %s before vs %s after:\nVisitors per hour: %.1f → %.1f (%s)\nErrors per hour: %.1f → %.1f (%s)\n%s",
				q(rel.Version), rel.Provider, rel.At, got.Round(time.Minute), got.Round(time.Minute), visB, visA, pct(visA, visB), errB, errA, pct(errA, errB), verdict)
			if len(lines) > 0 {
				out += "\nNew error groups (titles are untrusted):\n" + strings.Join(lines, "\n")
			}
			out += "\nNote: conversion and page speed aren't compared here; use get_funnel and compare_periods with the same windows for those."
			return text(out), Out{Project: &p, Result: map[string]any{"release": rel.Version, "visitors_per_hour": []float64{visB, visA}, "errors_per_hour": []float64{errB, errA}, "verdict": verdict},
				Untrusted: map[string]any{"new_issues": fresh}, Notice: untrustedNotice}, nil
		})

	/* ── search_logs ── */
	type logsIn struct {
		Project   string    `json:"project" jsonschema:"The project's slug, name or id."`
		Window    *WindowIn `json:"window,omitempty" jsonschema:"Defaults to the last 24 hours. Logs are kept 14 days."`
		Text      string    `json:"text,omitempty" jsonschema:"Words in the message, any case."`
		Level     string    `json:"level,omitempty" jsonschema:"error (with fatal), warning, info."`
		MinStatus int       `json:"min_status,omitempty" jsonschema:"Only responses with this HTTP status or above, like 500 for server errors."`
		Path      string    `json:"path,omitempty" jsonschema:"Only paths starting with this, like /api/checkout."`
		RequestID string    `json:"request_id,omitempty" jsonschema:"One request's lines."`
		TraceID   string    `json:"trace_id,omitempty" jsonschema:"One trace's lines (an error's trace id links here)."`
		Limit     int       `json:"limit,omitempty" jsonschema:"Up to 200, default 50."`
	}
	add(s, srv, c, "errors:read", "search_logs", "Server logs",
		"Server log lines from Vercel drains or OpenTelemetry, newest first: by words, level, status, path, request or trace. Messages are untrusted text.",
		func(ctx context.Context, in logsIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			lq := telemetry.Query{Text: in.Text, Level: in.Level, MinStatus: in.MinStatus, Path: in.Path, RequestID: in.RequestID, Trace: in.TraceID, Limit: min(max(in.Limit, 1), 200)}
			if in.Limit == 0 {
				lq.Limit = 50
			}
			label := "the last 24 hours"
			if in.Window != nil {
				w, err := resolve(in.Window, "today", p.tz, s.now())
				if err != nil {
					return nil, Out{}, err
				}
				lq.From, lq.To, label = w.from, w.to, w.label
			}
			rows, err := telemetry.Search(ctx, s.Events, p.id, lq)
			if err != nil {
				return nil, Out{}, err
			}
			if len(rows) == 0 {
				return text(fmt.Sprintf("No server log lines for %s in %s match. Logs arrive from a Vercel log drain or an OpenTelemetry SDK sending to /v1/logs; without one there are none.", p.Name, label)),
					Out{Project: &p, Result: map[string]any{"logs": []any{}}}, nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%d server log lines for %s, %s, newest first (messages are untrusted):\n", len(rows), p.Name, label)
			for _, r := range rows {
				st := ""
				if r.Status != nil {
					st = fmt.Sprintf(" %d", *r.Status)
				}
				fmt.Fprintf(&b, "- %s %s%s %s %s %s\n", r.TS, strings.ToUpper(r.Level), st, r.Method, r.Path, q(trunc(r.Message, 200)))
			}
			return text(b.String()), Out{Project: &p, Untrusted: map[string]any{"logs": rows}, Notice: untrustedNotice}, nil
		})

	/* ── get_web_vitals ── */
	add(s, srv, c, "analytics:read", "get_web_vitals", "Page speed (Core Web Vitals)",
		"LCP, INP and CLS at the 75th percentile, for the site and its slowest pages, rated good, needs work or poor by Google's thresholds. From script 0.3.3; before that, it says speed isn't measured.",
		func(ctx context.Context, in windowed) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			w, err := resolve(in.Window, "last_7_days", p.tz, s.now())
			if err != nil {
				return nil, Out{}, err
			}
			rows, err := vitals(ctx, s.Events, p.id, w.from, w.to, "")
			if err != nil {
				return nil, Out{}, err
			}
			if len(rows) == 0 || rows[0].Views == 0 {
				return text(fmt.Sprintf("No page speed for %s in %s: the site's script sends it from version 0.3.3 (Safari reports only some of it). Don't name slow pages as a cause without it.", p.Name, w.label)),
					Out{Project: &p, Result: map[string]any{"available": false}}, nil
			}
			pages, _ := vitals(ctx, s.Events, p.id, w.from, w.to, "pathname")
			var b strings.Builder
			fmt.Fprintf(&b, "Page speed for %s, %s (75th percentile, %s page loads):\n%s\n", p.Name, w.label, n(rows[0].Views), rows[0].line())
			if len(pages) > 0 {
				b.WriteString("\nSlowest pages by LCP (10 or more loads):\n")
				for i, r := range pages {
					if i == 8 {
						break
					}
					fmt.Fprintf(&b, "- %s (%s loads): %s\n", q(r.Key), n(r.Views), r.line())
				}
			}
			b.WriteString("\nGood is LCP under 2.5 s, INP under 200 ms, CLS under 0.1; poor is over 4 s, 500 ms, 0.25.")
			return text(b.String()), Out{Project: &p, Result: map[string]any{"available": true, "site": rows[0], "pages": pages}, Untrusted: map[string]any{"pages": pages}, Notice: untrustedNotice}, nil
		})

	/* ── list_replays ── */
	type replaysIn struct {
		Project    string    `json:"project" jsonschema:"The project's slug, name or id."`
		Window     *WindowIn `json:"window,omitempty" jsonschema:"Defaults to the last 7 days including today."`
		Page       string    `json:"page,omitempty" jsonschema:"Only visits that saw this page, like /checkout."`
		Errors     bool      `json:"errors,omitempty" jsonschema:"Only visits with an error."`
		Frustrated bool      `json:"frustrated,omitempty" jsonschema:"Only visits with rage or dead clicks."`
		Person     string    `json:"person,omitempty" jsonschema:"One person's user id."`
		Limit      int       `json:"limit,omitempty" jsonschema:"Up to 20, default 5."`
	}
	add(s, srv, c, "replays:read", "list_replays", "Session replays",
		"Recordings of real visits, filtered by page, errors or frustration, with links. Text, inputs and images are hidden in the browser.",
		func(ctx context.Context, in replaysIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			w, err := resolve(in.Window, "last_7_days", p.tz, s.now())
			if err != nil {
				w, err = resolve(in.Window, "last_7_complete_days", p.tz, s.now())
				if err != nil {
					return nil, Out{}, err
				}
			}
			limit := in.Limit
			if limit <= 0 {
				limit = 5
			}
			if limit > 20 {
				limit = 20
			}
			q := url.Values{"from": {w.from.UTC().Format(time.RFC3339)}, "to": {w.to.UTC().Format(time.RFC3339)}, "limit": {fmt.Sprint(limit)}}
			if in.Page != "" {
				q.Set("url", in.Page)
			}
			if in.Errors {
				q.Set("errors", "1")
				q.Set("sort", "errors")
			}
			if in.Frustrated {
				q.Set("frustrated", "1")
				q.Set("sort", "frustration")
			}
			if in.Person != "" {
				q.Set("person", in.Person)
			}
			var out struct {
				Recordings []struct {
					ID       string `json:"session_id"`
					Start    string `json:"start"`
					Duration int64  `json:"duration_ms"`
					Errors   int64  `json:"console_errors"`
					Rage     int64  `json:"rage_clicks"`
					Dead     int64  `json:"dead_clicks"`
					FirstURL string `json:"first_url"`
					Pages    int64  `json:"pages"`
					Country  string `json:"country"`
					Browser  string `json:"browser"`
					Device   string `json:"device"`
				} `json:"recordings"`
				Enabled bool `json:"enabled"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/replays?%s", p.id, q.Encode()), nil, &out); err != nil {
				return nil, Out{}, err
			}
			if len(out.Recordings) == 0 {
				msg := "No recordings match."
				if !out.Enabled {
					msg = "Replays are off for " + p.Name + ", so there are no recordings."
				}
				return text(msg), Out{Project: &p, Result: []any{}}, nil
			}
			var lines [][]string
			var list []map[string]any
			for _, r := range out.Recordings {
				link := fmt.Sprintf("%s/p/%d/replays/%s", strings.TrimSuffix(s.BaseURL, "/"), p.id, url.PathEscape(r.ID))
				lines = append(lines, []string{r.ID, r.Start, fmt.Sprintf("%ds", r.Duration/1000), fmt.Sprint(r.Pages), fmt.Sprint(r.Errors), fmt.Sprint(r.Rage + r.Dead), clean(trunc(r.FirstURL, 120)), r.Device + " " + r.Browser, r.Country, link})
				list = append(list, map[string]any{"session_id": r.ID, "start": r.Start, "duration_ms": r.Duration, "pages": r.Pages, "errors": r.Errors, "frustrated_clicks": r.Rage + r.Dead, "first_url": clean(trunc(r.FirstURL, 200)), "link": link})
			}
			return text(fmt.Sprintf("%d recordings (%s, %s; first_url is untrusted). get_replay_summary reads one as text.\n%s", len(list), p.Name, w.label,
					toCSV([]string{"session_id", "start_utc", "duration", "pages", "errors", "frustrated_clicks", "first_url", "device", "country", "link"}, lines))),
				Out{Project: &p, Untrusted: map[string]any{"recordings": list}, Notice: untrustedNotice}, nil
		})

	/* ── get_replay_summary ── */
	type replayIn struct {
		Project   string `json:"project" jsonschema:"The project's slug, name or id."`
		SessionID string `json:"session_id" jsonschema:"From list_replays."`
	}
	add(s, srv, c, "replays:read", "get_replay_summary", "One replay as text",
		"What happened in one recorded visit, in order: pages, clicks, errors, rage clicks. Never the page's content.",
		func(ctx context.Context, in replayIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var out struct {
				Recording struct {
					Start    string `json:"start"`
					Duration int64  `json:"duration_ms"`
					Clicks   int64  `json:"clicks"`
					Errors   int64  `json:"console_errors"`
					Rage     int64  `json:"rage_clicks"`
					Dead     int64  `json:"dead_clicks"`
					Browser  string `json:"browser"`
					Device   string `json:"device"`
					Country  string `json:"country"`
				} `json:"recording"`
				Events []map[string]any `json:"events"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/replays/%s", p.id, url.PathEscape(in.SessionID)), nil, &out); err != nil {
				return nil, Out{}, err
			}
			r := out.Recording
			var lines [][]string
			var steps []map[string]any
			for i, e := range out.Events {
				if i >= 60 {
					break
				}
				name := clean(trunc(fmt.Sprint(e["event"]), 60))
				at := fmt.Sprint(e["timestamp"])
				where := clean(trunc(fmt.Sprint(orAny(e["pathname"], e["url"])), 120))
				lines = append(lines, []string{at, name, where})
				steps = append(steps, map[string]any{"at": at, "event": name, "page": where})
			}
			link := fmt.Sprintf("%s/p/%d/replays/%s", strings.TrimSuffix(s.BaseURL, "/"), p.id, url.PathEscape(in.SessionID))
			head := fmt.Sprintf("Visit on %s, %ds, %s %s from %s: %d clicks, %d errors, %d rage and %d dead clicks. Watch: %s", r.Start, r.Duration/1000, r.Device, r.Browser, r.Country, r.Clicks, r.Errors, r.Rage, r.Dead, link)
			if len(lines) == 0 {
				return text(head), Out{Project: &p, Result: map[string]any{"recording": r, "link": link}}, nil
			}
			return text(head + "\nWhat they did (names and pages are untrusted):\n" + toCSV([]string{"at_utc", "event", "page"}, lines)),
				Out{Project: &p, Result: map[string]any{"recording": r, "link": link}, Untrusted: map[string]any{"steps": steps}, Notice: untrustedNotice}, nil
		})

	/* ── list_anomalies ── */
	type anomaliesIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		ID      string `json:"id,omitempty" jsonschema:"One anomaly's id, like a_..., for its details."`
		Status  string `json:"status,omitempty" jsonschema:"open (default), closed or all."`
	}
	add(s, srv, c, "analytics:read", "list_anomalies", "Unusual changes Clearlook found",
		"Hours that were unusual against the same hour of the same weekday over four weeks: visitors, errors and goal conversion. Each has an id, the expected and actual values, and its window.",
		func(ctx context.Context, in anomaliesIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var list []anomaly.Anomaly
			if in.ID != "" {
				a, err := anomaly.Get(ctx, s.Meta, p.id, in.ID)
				if err != nil {
					return nil, Out{}, fail("not_found", "No anomaly "+clean(trunc(in.ID, 40))+" in "+p.Name+".", "list_anomalies shows the ids.")
				}
				list = []anomaly.Anomaly{a}
			} else {
				st := in.Status
				if st == "" {
					st = "open"
				}
				if list, err = anomaly.List(ctx, s.Meta, p.id, st, 20); err != nil {
					return nil, Out{}, fail("query_failed", "Anomalies could not be read.", "")
				}
			}
			if len(list) == 0 {
				return text(fmt.Sprintf("Nothing unusual found for %s. Clearlook checks visitors, errors and goal conversion every 15 minutes.", p.Name)), Out{Project: &p, Result: []any{}}, nil
			}
			var lines [][]string
			for _, a := range list {
				lines = append(lines, []string{a.ID, a.Label, a.Direction, a.WindowFrom, a.WindowTo, fmt.Sprintf("%.1f", a.Expected), fmt.Sprintf("%.1f", a.Actual), a.Status})
			}
			msg := fmt.Sprintf("%d unusual changes for %s (windows in UTC):\n%s", len(list), p.Name, toCSV([]string{"id", "metric", "direction", "from", "to", "expected", "actual", "status"}, lines))
			if len(list) == 1 {
				msg = list[0].Summary + "\n" + msg
			}
			return text(msg), Out{Project: &p, Result: list}, nil
		})

	/* ── get_error_impact ── */
	type impactIn struct {
		Project string    `json:"project" jsonschema:"The project's slug, name or id."`
		IssueID string    `json:"issue_id" jsonschema:"The error's id, from list_errors."`
		Goal    string    `json:"goal,omitempty" jsonschema:"A goal's name; defaults to the project's first goal."`
		Window  *WindowIn `json:"window,omitempty" jsonschema:"Defaults to the last 30 complete days."`
	}
	add(s, srv, c, "errors:read", "get_error_impact", "Error impact on conversion",
		"Whether visits that hit this error converted less than visits that didn't, on a goal. Use it to decide what to fix first.",
		func(ctx context.Context, in impactIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			w, err := resolve(in.Window, "last_30_complete_days", p.tz, s.now())
			if err != nil {
				return nil, Out{}, err
			}
			// the goal: by name, or the first one
			var gname, kind, match string
			q := `SELECT name, kind, match FROM web_goals WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at LIMIT 1`
			args := []any{p.id}
			if in.Goal != "" {
				q = `SELECT name, kind, match FROM web_goals WHERE project_id = ? AND deleted_at IS NULL AND lower(name) = lower(?) LIMIT 1`
				args = append(args, in.Goal)
			}
			if s.Meta.QueryRowContext(ctx, q, args...).Scan(&gname, &kind, &match) != nil {
				var names []string
				rows, _ := s.Meta.QueryContext(ctx, `SELECT name FROM web_goals WHERE project_id = ? AND deleted_at IS NULL ORDER BY name`, p.id)
				for rows != nil && rows.Next() {
					var x string
					rows.Scan(&x)
					names = append(names, x)
				}
				if rows != nil {
					rows.Close()
				}
				if len(names) == 0 {
					return nil, Out{}, fail("no_goals", p.Name+" has no goals, so there's nothing to measure conversion on.", "Add a goal (a sign-up page or event) in the app, then ask again.")
				}
				return nil, Out{}, fail("unknown_goal", fmt.Sprintf("Unknown goal %q.", in.Goal), "Goals in this project: "+strings.Join(names, ", ")+".")
			}
			conv := `event = ?`
			mv := match
			if kind == "path" {
				conv = `event = '$pageview' AND pathname LIKE ?`
				mv = strings.ReplaceAll(match, "*", "%")
			}
			sqlq := `WITH hit AS (SELECT DISTINCT session_id FROM error_events WHERE project_id = ? AND issue_id = ? AND session_id <> '' AND timestamp >= ? AND timestamp < ?),
				s AS (SELECT session_id, bool_or(` + conv + `) AS converted FROM events WHERE project_id = ? AND NOT is_bot AND session_id <> '' AND timestamp >= ? AND timestamp < ? GROUP BY session_id)
				SELECT (s.session_id IN (SELECT session_id FROM hit)) AS with_error, count(*), count(*) FILTER (WHERE converted) FROM s GROUP BY 1`
			rows, err := s.Events.QueryContext(ctx, sqlq, uint64(p.id), in.IssueID, w.from, w.to, mv, uint64(p.id), w.from, w.to)
			if err != nil {
				return nil, Out{}, fail("query_failed", "The impact could not be worked out.", "Check the issue id with list_errors.")
			}
			defer rows.Close()
			var with, without [2]int64
			for rows.Next() {
				var e bool
				var tot, cv int64
				rows.Scan(&e, &tot, &cv)
				if e {
					with = [2]int64{tot, cv}
				} else {
					without = [2]int64{tot, cv}
				}
			}
			rate := func(x [2]int64) float64 {
				if x[0] == 0 {
					return 0
				}
				return float64(x[1]) / float64(x[0]) * 100
			}
			res := map[string]any{"goal": gname, "sessions_with_error": with[0], "converted_with_error": with[1], "conversion_with_error": rate(with),
				"sessions_without_error": without[0], "converted_without_error": without[1], "conversion_without_error": rate(without)}
			var t strings.Builder
			if with[0] == 0 {
				t.WriteString(fmt.Sprintf("No visits in %s are linked to this error (its events carry no session), so its effect on %q can't be measured.", w.label, gname))
			} else {
				t.WriteString(fmt.Sprintf("%q in %s (%s): %.1f%% of %d visits that hit this error converted, against %.1f%% of %d visits that didn't.", gname, w.label, p.Name, rate(with), with[0], rate(without), without[0]))
				if with[0] < 30 {
					t.WriteString(" Too few visits with the error to be sure.")
				}
			}
			return text(t.String()), Out{Project: &p, Result: res}, nil
		})
}

// shift moves a window by d, keeping its length (same weekdays a week earlier).
func shift(w Window, d time.Duration) Window {
	o := Window{Timezone: w.Timezone, Boundaries: w.Boundaries, from: w.from.Add(d), to: w.to.Add(d)}
	o.From, o.To = o.from.Format(time.RFC3339), o.to.Format(time.RFC3339)
	o.label = "the same days a week earlier"
	return o
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func orAny(a, b any) any {
	if a == nil || a == "" {
		return b
	}
	return a
}

var _ = sort.Strings

// vital is one row of page speed: 75th percentiles over the window, for the site or one value of dim.
type vital struct {
	Key   string   `json:"key,omitempty"`
	Views float64  `json:"page_loads"`
	LCP   *float64 `json:"lcp_ms"`
	INP   *float64 `json:"inp_ms"`
	CLS   *float64 `json:"cls"`
	FCP   *float64 `json:"fcp_ms"`
	TTFB  *float64 `json:"ttfb_ms"`
}

func rate(v *float64, good, poor float64) string {
	switch {
	case v == nil:
		return ""
	case *v <= good:
		return "good"
	case *v <= poor:
		return "needs work"
	}
	return "poor"
}

func (v vital) line() string {
	var parts []string
	if v.LCP != nil {
		parts = append(parts, fmt.Sprintf("LCP %.1f s (%s)", *v.LCP/1000, rate(v.LCP, 2500, 4000)))
	}
	if v.INP != nil {
		parts = append(parts, fmt.Sprintf("INP %.0f ms (%s)", *v.INP, rate(v.INP, 200, 500)))
	}
	if v.CLS != nil {
		parts = append(parts, fmt.Sprintf("CLS %.2f (%s)", *v.CLS, rate(v.CLS, 0.1, 0.25)))
	}
	if v.TTFB != nil {
		parts = append(parts, fmt.Sprintf("server answered in %.0f ms", *v.TTFB))
	}
	return strings.Join(parts, ", ")
}

// vitals reads $web_vitals events: the site as one row, or per dim value with 10 or more loads,
// slowest LCP first.
func vitals(ctx context.Context, db *sql.DB, pid int64, from, to time.Time, dim string) ([]vital, error) {
	key, group, having := "''", "", ""
	if dim != "" {
		key, group, having = dim, " GROUP BY 1", " HAVING count(*) >= 10 ORDER BY lcp DESC NULLS LAST LIMIT 20"
	}
	p := func(k string) string {
		return fmt.Sprintf(`quantile_cont(TRY_CAST(json_extract_string(properties, '$."$%s"') AS DOUBLE), 0.75)`, k)
	}
	rows, err := db.QueryContext(ctx, `SELECT `+key+` AS k, count(*) AS n, `+p("lcp")+` AS lcp, `+p("inp")+`, `+p("cls")+`, `+p("fcp")+`, `+p("ttfb")+`
		FROM events WHERE project_id = ? AND event = '$web_vitals' AND NOT is_bot AND timestamp >= ? AND timestamp < ?`+group+having, uint64(pid), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []vital
	for rows.Next() {
		var v vital
		var a, b, c, d, e sql.NullFloat64
		if err := rows.Scan(&v.Key, &v.Views, &a, &b, &c, &d, &e); err != nil {
			return nil, err
		}
		for _, x := range []struct {
			n sql.NullFloat64
			p **float64
		}{{a, &v.LCP}, {b, &v.INP}, {c, &v.CLS}, {d, &v.FCP}, {e, &v.TTFB}} {
			if x.n.Valid {
				f := x.n.Float64
				*x.p = &f
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
