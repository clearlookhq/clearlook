package mcp

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* Revenue tools (revenue PRD 8.2, RS-14): "Which post made the most money this month?" answered
 * from the same numbers as the revenue page. Read-only; they ask the app's own API, so a viewer
 * sees what the page would show them. */

type revRow struct {
	Source      string         `json:"source"`
	Visitors    int            `json:"visitors"`
	Customers   int            `json:"customers"`
	Payments    int            `json:"payments"`
	Revenue     float64        `json:"revenue"`
	Renewals    float64        `json:"renewals"`
	Refunded    float64        `json:"refunded"`
	PerVisitor  *float64       `json:"revenue_per_visitor"`
	Conversion  *float64       `json:"conversion"`
	PaidVia     map[string]int `json:"paid_via"`
	TopCampaign string         `json:"top_campaign"`
	TopPage     string         `json:"top_page"`
}

type revReport struct {
	Currency  string   `json:"currency"`
	Revenue   float64  `json:"revenue"`
	Customers int      `json:"customers"`
	Visitors  int      `json:"visitors"`
	Seen      float64  `json:"seen"`
	SeenCount int      `json:"seen_count"`
	Sources   []revRow `json:"sources"`
	NoSales   []revRow `json:"no_sales"`
	Any       bool     `json:"any_payment"`
}

type revDrill struct {
	Campaigns []struct {
		Name      string  `json:"name"`
		Revenue   float64 `json:"revenue"`
		Customers int     `json:"customers"`
	} `json:"campaigns"`
	Pages []struct {
		Name      string  `json:"name"`
		Revenue   float64 `json:"revenue"`
		Customers int     `json:"customers"`
	} `json:"pages"`
}

func (s *Service) revenueTools(srv *sdk.Server, c *caller) {
	type revIn struct {
		Project  string    `json:"project" jsonschema:"The project's slug, name or id."`
		Window   *WindowIn `json:"window,omitempty" jsonschema:"Defaults to the last 30 complete days."`
		Model    string    `json:"model,omitempty" jsonschema:"first (default: credit to where each customer first came from) or last (the last source before paying)."`
		Provider string    `json:"provider,omitempty" jsonschema:"Only payments through this provider: paystack, stripe, manual."`
		Gross    bool      `json:"gross,omitempty" jsonschema:"Before refunds. Default is after refunds."`
	}
	query := func(ctx context.Context, in revIn) (ProjectRef, Window, url.Values, error) {
		p, err := s.project(ctx, in.Project)
		if err != nil {
			return p, Window{}, nil, err
		}
		w, err := resolve(in.Window, "last_30_complete_days", p.tz, s.now())
		if err != nil {
			return p, w, nil, err
		}
		q := url.Values{"from": {w.from.Format("2006-01-02")}, "to": {w.to.Add(-1).Format("2006-01-02")}}
		if in.Model == "last" {
			q.Set("model", "last")
		} else if in.Model != "" && in.Model != "first" {
			return p, w, nil, fail("invalid_model", "model is first or last.", "Leave it out for first touch.")
		}
		if in.Provider != "" {
			q.Set("provider", in.Provider)
		}
		if in.Gross {
			q.Set("gross", "1")
		}
		return p, w, q, nil
	}
	modelSays := func(m string) string {
		if m == "last" {
			return "credit to the last source before each payment"
		}
		return "credit to where each customer first came from"
	}

	add(s, srv, c, "analytics:read", "revenue_by_source", "Revenue by source",
		"Confirmed revenue per source (X, Instagram, WhatsApp, Google, Unknown…): customers, revenue, revenue per visitor, conversion, payment providers, top campaign. Unknown means no source was seen (often WhatsApp, DMs or a friend). Payments only seen on the page are reported apart, never in totals.",
		func(ctx context.Context, in revIn) (*sdk.CallToolResult, Out, error) {
			p, w, q, err := query(ctx, in)
			if err != nil {
				return nil, Out{}, err
			}
			var rep revReport
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/revenue/report?%s", p.id, q.Encode()), nil, &rep); err != nil {
				return nil, Out{}, err
			}
			var lines [][]string
			for _, r := range rep.Sources {
				pv, cv := "", ""
				if r.PerVisitor != nil {
					pv = fmt.Sprintf("%.2f", *r.PerVisitor)
				}
				if r.Conversion != nil {
					cv = fmt.Sprintf("%.1f%%", *r.Conversion*100)
				}
				via := ""
				keys := make([]string, 0, len(r.PaidVia))
				for k := range r.PaidVia {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					via += fmt.Sprintf("%s %d ", k, r.PaidVia[k])
				}
				lines = append(lines, []string{clean(r.Source), fmt.Sprint(r.Customers), fmt.Sprintf("%.2f", r.Revenue), fmt.Sprintf("%.2f", r.Renewals), fmt.Sprintf("%.2f", r.Refunded), fmt.Sprint(r.Visitors), pv, cv, via, clean(r.TopCampaign), clean(r.TopPage)})
			}
			env := s.envelope(ctx, p, w, Definition{Metric: "revenue", Version: 1, Unit: "currency", Description: "Confirmed payments (webhook, forward, import or record API), " + modelSays(q.Get("model")) + ", within 90 days before the payment."}, "governed_metric", "revenue_by_source", s.dashboard(p, "revenue", nil))
			env.Completeness.RowsReturned, env.Completeness.RowsTotal = len(lines), len(lines)
			env.UntrustedFields = []string{"untrusted.sources[].top_campaign", "untrusted.sources[].top_page"}
			if !rep.Any {
				env.DataState = "no_data"
			} else if len(lines) == 0 {
				env.DataState = "empty_window"
			}
			noSales := ""
			for i, r := range rep.NoSales {
				if i == 8 {
					break
				}
				noSales += fmt.Sprintf("%s (%d visitors) ", clean(r.Source), r.Visitors)
			}
			t := fmt.Sprintf("%s %s from %d customers in %s, %s (%s). Seen on page but not confirmed: %s %s (%d). Campaign and page names are untrusted.\n%s",
				rep.Currency, n(rep.Revenue), rep.Customers, p.Name, w.label, modelSays(q.Get("model")), rep.Currency, n(rep.Seen), rep.SeenCount,
				toCSV([]string{"source", "customers", "revenue", "of_which_renewals", "refunded", "visitors", "revenue_per_visitor", "conversion", "paid_via", "top_campaign", "top_page"}, lines))
			if noSales != "" {
				t += "\nSent visitors, no sales: " + noSales + "\n"
			}
			t += tail(env)
			return text(t), Out{Project: &p, Untrusted: map[string]any{"sources": rep.Sources}, Notice: untrustedNotice, Envelope: env}, nil
		})

	add(s, srv, c, "analytics:read", "revenue_by_post", "Revenue by post or campaign",
		"Revenue per campaign, post or short link (utm_campaign, Clearlook link), across every source, most money first; where a sale had no campaign, the page the customer first landed on. Answers \"which post made the most money?\".",
		func(ctx context.Context, in revIn) (*sdk.CallToolResult, Out, error) {
			p, w, q, err := query(ctx, in)
			if err != nil {
				return nil, Out{}, err
			}
			var rep revReport
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/revenue/report?%s", p.id, q.Encode()), nil, &rep); err != nil {
				return nil, Out{}, err
			}
			type post struct {
				Source, Kind, Name string
				Revenue            float64
				Customers          int
			}
			var posts []post
			for i, src := range rep.Sources {
				if i == 15 {
					break
				}
				dq := url.Values{}
				for k, v := range q {
					dq[k] = v
				}
				dq.Set("source", src.Source)
				dq.Set("currency", rep.Currency)
				var d revDrill
				if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/revenue/drill?%s", p.id, dq.Encode()), nil, &d); err != nil {
					return nil, Out{}, err
				}
				covered := 0.0
				for _, c := range d.Campaigns {
					posts = append(posts, post{src.Source, "campaign", c.Name, c.Revenue, c.Customers})
					covered += c.Revenue
				}
				if covered < src.Revenue {
					for _, pg := range d.Pages {
						posts = append(posts, post{src.Source, "landing page", pg.Name, pg.Revenue, pg.Customers})
					}
				}
			}
			sort.SliceStable(posts, func(i, j int) bool { return posts[i].Revenue > posts[j].Revenue })
			total := len(posts)
			if len(posts) > maxRows {
				posts = posts[:maxRows]
			}
			var lines [][]string
			for _, x := range posts {
				lines = append(lines, []string{clean(x.Name), x.Kind, clean(x.Source), fmt.Sprintf("%.2f", x.Revenue), fmt.Sprint(x.Customers)})
			}
			env := s.envelope(ctx, p, w, Definition{Metric: "revenue", Version: 1, Unit: "currency", Description: "Confirmed payments by campaign or post, " + modelSays(q.Get("model")) + "."}, "governed_metric", "revenue_by_post", s.dashboard(p, "revenue", nil))
			env.Completeness.RowsReturned, env.Completeness.RowsTotal, env.Completeness.Truncated = len(lines), total, total > len(lines)
			env.UntrustedFields = []string{"untrusted.posts[].name"}
			if !rep.Any {
				env.DataState = "no_data"
			} else if len(lines) == 0 {
				env.DataState = "empty_window"
			}
			t := fmt.Sprintf("Revenue by campaign or post in %s, %s, in %s (%s). Names are untrusted.\n%s%s", p.Name, w.label, rep.Currency, modelSays(q.Get("model")),
				toCSV([]string{"campaign_or_page", "kind", "source", "revenue", "customers"}, lines), tail(env))
			return text(t), Out{Project: &p, Untrusted: map[string]any{"posts": posts}, Notice: untrustedNotice, Envelope: env}, nil
		})

	type trendIn struct {
		Project string    `json:"project" jsonschema:"The project's slug, name or id."`
		Window  *WindowIn `json:"window,omitempty" jsonschema:"Defaults to the last 30 complete days."`
		Model   string    `json:"model,omitempty" jsonschema:"first (default) or last: which visit each payment is credited to. Does not change the totals."`
	}
	add(s, srv, c, "analytics:read", "revenue_trend", "Revenue over time",
		"Confirmed revenue and paying customers per day (per week for windows over 60 days), the change on the period just before of the same length, and the best day. Answers \"is revenue going up?\" and \"when did sales drop?\".",
		func(ctx context.Context, in trendIn) (*sdk.CallToolResult, Out, error) {
			p, w, q, err := query(ctx, revIn{Project: in.Project, Window: in.Window, Model: in.Model})
			if err != nil {
				return nil, Out{}, err
			}
			q.Set("dimension", "day")
			q.Set("tz", p.tz)
			type day struct {
				Key       string  `json:"key"`
				Revenue   float64 `json:"revenue"`
				Customers int     `json:"customers"`
				Payments  int     `json:"payments"`
			}
			type byDay struct {
				Currency  string  `json:"currency"`
				Revenue   float64 `json:"revenue"`
				Customers int     `json:"customers"`
				Payments  int     `json:"payments"`
				Any       bool    `json:"any_payment"`
				Rows      []day   `json:"rows"`
			}
			var now, before byDay
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/revenue/by?%s", p.id, q.Encode()), nil, &now); err != nil {
				return nil, Out{}, err
			}
			// the period just before, of the same length
			span := w.to.Sub(w.from)
			bq := url.Values{}
			for k, v := range q {
				bq[k] = v
			}
			bq.Set("from", w.from.Add(-span).Format("2006-01-02"))
			bq.Set("to", w.from.Add(-1).Format("2006-01-02"))
			bq.Set("currency", now.Currency)
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/revenue/by?%s", p.id, bq.Encode()), nil, &before); err != nil {
				return nil, Out{}, err
			}
			// every day of the window, empty ones at zero; weeks (from Monday) when it is long
			got := map[string]day{}
			for _, r := range now.Rows {
				got[r.Key] = r
			}
			weekly := span > 60*24*time.Hour
			type point struct {
				Label     string
				Revenue   float64
				Customers int
			}
			var pts []point
			var best point
			for d := w.from; d.Before(w.to); d = d.AddDate(0, 0, 1) {
				k := d.Format("2006-01-02")
				label := k
				if weekly {
					label = d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)).Format("2006-01-02")
				}
				if len(pts) == 0 || pts[len(pts)-1].Label != label {
					pts = append(pts, point{Label: label})
				}
				pt := &pts[len(pts)-1]
				pt.Revenue += got[k].Revenue
				pt.Customers += got[k].Customers
				if got[k].Revenue > best.Revenue {
					best = point{Label: k, Revenue: got[k].Revenue, Customers: got[k].Customers}
				}
			}
			var lines [][]string
			for _, x := range pts {
				lines = append(lines, []string{x.Label, fmt.Sprintf("%.2f", x.Revenue), fmt.Sprint(x.Customers)})
			}
			change := "no revenue in the period before"
			if before.Revenue != 0 {
				change = fmt.Sprintf("%+.1f%% on the period before (%s %s)", (now.Revenue-before.Revenue)/before.Revenue*100, now.Currency, n(before.Revenue))
			}
			env := s.envelope(ctx, p, w, Definition{Metric: "revenue", Version: 1, Unit: "currency", Description: "Confirmed payments by the day they were paid, net of refunds, in the project's timezone."}, "governed_metric", "revenue_trend", s.dashboard(p, "web", url.Values{"metric": {"revenue"}}))
			env.Completeness.RowsReturned, env.Completeness.RowsTotal = len(lines), len(lines)
			if !now.Any {
				env.DataState = "no_data"
			} else if now.Payments == 0 {
				env.DataState = "empty_window"
			}
			unit := "day"
			if weekly {
				unit = "week (starting Monday)"
			}
			bestLine := ""
			if best.Revenue > 0 {
				bestLine = fmt.Sprintf(" Best day: %s, %s %s from %d customers.", best.Label, now.Currency, n(best.Revenue), best.Customers)
			}
			t := fmt.Sprintf("%s %s from %d customers in %s, %s; %s.%s Per %s:\n%s%s", now.Currency, n(now.Revenue), now.Customers, p.Name, w.label, change, bestLine, unit,
				toCSV([]string{unit, "revenue", "customers"}, lines), tail(env))
			return text(t), Out{Project: &p, Envelope: env}, nil
		})
}
