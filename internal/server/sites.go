package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/revenue"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/uptime"
	"github.com/clearlookhq/clearlook/internal/webgoals"
)

/* The all-sites home: every project the person can read, each with its last 7 days against the 7
 * before. Visitors are the Web page's own number (the same question, rollups and imported history
 * included, or the site's Cloudflare collector), contacts are website taps ($contact with a page),
 * revenue is the Revenue page's confirmed net total, and uptime is the state of its checks. Who sees
 * what is the projects list's rule exactly (visible). */

type siteRevenue struct {
	Currency string  `json:"currency"`
	Amount   float64 `json:"amount"`
	Before   float64 `json:"before"`
}

type siteSummary struct {
	ID             int64           `json:"id"`
	Name           string          `json:"name"`
	Org            string          `json:"org"`
	OrgID          int64           `json:"orgId"`
	Role           string          `json:"role"`
	From           string          `json:"from"`
	To             string          `json:"to"`
	Visitors       *int64          `json:"visitors"`
	Trend          []int64         `json:"trend"` // visitors a day over the week, for the row's small chart
	VisitorsBefore *int64          `json:"visitors_before"`
	Approx         bool            `json:"approx"`
	Contacts       *int64          `json:"contacts"`
	ContactsBefore *int64          `json:"contacts_before"`
	Revenue        *siteRevenue    `json:"revenue"`
	Uptime         *uptime.Summary `json:"uptime"`
}

// summaryNow is the clock the summary reads (tests move it)
var summaryNow = func() time.Time { return time.Now().UTC() }

// weekOf: the Web page's "Last 7 days" in the project's timezone (six days back from today's
// midnight to tomorrow's), and the same length just before it
func weekOf(tz string) (cur, prev query.Range, from, to time.Time) {
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" {
		loc, tz = time.UTC, "UTC"
	}
	n := summaryNow().In(loc)
	mid := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	from, to = mid.AddDate(0, 0, -6), mid.AddDate(0, 0, 1)
	pf := mid.AddDate(0, 0, -13)
	f := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	return query.Range{From: f(from), To: f(to), Timezone: tz}, query.Range{From: f(pf), To: f(from), Timezone: tz}, from, to
}

func num(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		return int64(x), true
	case nil:
		return 0, false
	}
	i, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return i, err == nil
}

func first(rs [][]store.Row, i int, col string) *int64 {
	if i >= len(rs) || len(rs[i]) == 0 {
		return nil
	}
	n, ok := num(rs[i][0][col])
	if !ok {
		return nil
	}
	return &n
}

// web asks one Web question the way the Web page does: the site's collector first, else the event store
func (s *Server) web(ctx context.Context, project int64, spec query.Spec) ([][]store.Row, error) {
	if s.WebRemote != nil {
		if res, handled, err := s.WebRemote(ctx, project, spec); handled {
			return res, err
		}
	}
	spec.PathRules = webgoals.PathRules(s.db(), project)
	spec.RolledUntil, spec.RolledTZ = query.Rolled(s.db(), project, "production")
	plans, err := query.Compile(spec, store.Scope{ProjectID: project, Environment: "production"})
	if err != nil {
		return nil, err
	}
	if spec.Kind == "web_contacts" {
		plans = plans[:1] // the totals; the breakdowns are the Web page's business
	}
	return s.Events.Query(ctx, plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 100})
}

func (s *Server) summarise(ctx context.Context, p meProject) siteSummary {
	out := siteSummary{ID: p.ID, Name: p.Name, Org: p.Org, OrgID: p.OrgID, Role: p.Role}
	cur, prev, from, to := weekOf(p.Timezone)
	out.From, out.To = from.Format("2006-01-02"), to.AddDate(0, 0, -1).Format("2006-01-02")

	if res, err := s.web(ctx, p.ID, query.Spec{Kind: "web_overview", Range: &cur, Compare: &prev}); err == nil {
		out.Visitors, out.VisitorsBefore = first(res, 0, "visitors"), first(res, 1, "visitors")
		if len(res) > 0 && len(res[0]) > 0 {
			out.Approx, _ = res[0][0]["approx"].(bool)
		}
	} else {
		slog.Warn("sites summary: visitors", "project", p.ID, "err", err)
	}
	if res, err := s.web(ctx, p.ID, query.Spec{Kind: "web_series", Metric: "visitors", Interval: "day", Range: &cur}); err == nil && len(res) > 0 {
		for _, row := range res[0] {
			v, _ := num(row["value"])
			out.Trend = append(out.Trend, v)
		}
	}
	for i, r := range []*query.Range{&cur, &prev} {
		res, err := s.web(ctx, p.ID, query.Spec{Kind: "web_contacts", Range: r})
		if err != nil {
			break // a site whose numbers live elsewhere may not answer this: no number, not zero
		}
		if i == 0 {
			out.Contacts = first(res, 0, "contacts")
		} else {
			out.ContactsBefore = first(res, 0, "contacts")
		}
	}

	// revenue only for sites that have taken a payment; the Revenue page's net confirmed total
	var paid int
	s.db().QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM payments WHERE project_id = ? AND environment = 'production' LIMIT 1)`, p.ID).Scan(&paid)
	if paid > 0 {
		a := &revenue.API{DB: s.db()}
		now, err := revenue.BuildReport(ctx, a, p.ID, revenue.ReportQuery{From: from, To: to.Add(-time.Nanosecond), Net: true})
		if err == nil {
			before, err := revenue.BuildReport(ctx, a, p.ID, revenue.ReportQuery{From: from.AddDate(0, 0, -7), To: from.Add(-time.Nanosecond), Net: true, Currency: now.Currency})
			if err == nil {
				out.Revenue = &siteRevenue{Currency: now.Currency, Amount: now.Revenue, Before: before.Revenue}
			}
		}
	}

	out.Uptime = (&uptime.Service{Meta: s.Meta, Events: s.Events}).Summary(ctx, p.ID)
	return out
}

// sitesSummary: GET /api/sites/summary
func (s *Server) sitesSummary(w http.ResponseWriter, r *http.Request) {
	_, projects := s.visible(r.Context(), whoOf(r))
	out := make([]siteSummary, len(projects))
	// a few sites at a time: each is a handful of small reads, and the event store has few threads
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, p := range projects {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = s.summarise(r.Context(), p)
		}()
	}
	wg.Wait()
	send(w, 200, map[string]any{"days": 7, "sites": out})
}
