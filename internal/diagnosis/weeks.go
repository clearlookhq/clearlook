package diagnosis

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

/* ─────────────────────────────────────────────────────────
 * WEEK BY WEEK: DO PEOPLE LOOK FOR YOU, AND WHO SENDS THEM
 *   names   how often Google showed the site to people who typed its
 *           name, and to people who typed something else, with the five
 *           biggest of those. From the owner's Search Console
 *   links   the sites people came from. New means it never sent anyone
 *           in a week before
 *
 *   A week is read once, when it is over and settled (Google needs three
 *   days), and kept, so it is still there when the visits are not. The
 *   first time, the eight weeks before are read too.
 *
 *   Google leaves out searches only a few people make, so the figures are
 *   a little under its own total. We say so.
 * ───────────────────────────────────────────────────────── */

const weeksShown = 8

type Weeks struct {
	Name  string     `json:"name"`  // what counts as the site's name
	Names []NameWeek `json:"names"` // oldest first
	Links []LinkWeek `json:"links"`
	New   []NewLink  `json:"new"` // sites that sent someone for the first time in the last four weeks
}

type Tally struct {
	Shown  float64 `json:"shown"`
	Clicks float64 `json:"clicks"`
	Place  float64 `json:"place,omitempty"`
}

type Term struct {
	Q string `json:"q"`
	Tally
	Was float64 `json:"was,omitempty"` // its place the week before
}

type NameWeek struct {
	Week string `json:"week"`
	Own  Tally  `json:"own"`
	Rest Tally  `json:"rest"`
	Top  []Term `json:"top"`
}

type LinkWeek struct {
	Week  string         `json:"week"`
	Sites map[string]int `json:"sites"` // visits from each
}

type NewLink struct {
	Host   string `json:"host"`
	Visits int    `json:"visits"`
	Week   string `json:"week"`
}

func monday(t time.Time) time.Time {
	t = t.UTC().Truncate(24 * time.Hour)
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
}

// siteName is the site's name as people type it: letters and digits of its domain's own part
func siteName(host string) string {
	parts := strings.Split(strings.TrimPrefix(strings.ToLower(host), "www."), ".")
	if len(parts) > 2 && len(parts[len(parts)-2]) > 3 { // shop.example.com
		parts = parts[len(parts)-2:]
	}
	return squeezed(parts[0])
}

func squeezed(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// weeks reads the weeks we don't have yet, and gives back the last eight
func (s *Service) weeks(ctx context.Context, pid int64, in *Input) *Weeks {
	host := hostOnly(in.Host)
	w := &Weeks{Name: siteName(host)}
	last := func(settle int) time.Time { return monday(in.Now.AddDate(0, 0, -settle)).AddDate(0, 0, -7) } // the last whole week
	have := func(kind string) map[string]string {
		m := map[string]string{}
		rows, err := s.DB.QueryContext(ctx, `SELECT week, body FROM diagnosis_weeks WHERE project_id = ? AND kind = ? AND site = ? ORDER BY week`, pid, kind, host)
		if err != nil {
			return m
		}
		defer rows.Close()
		for rows.Next() {
			var k, b string
			rows.Scan(&k, &b)
			m[k] = b
		}
		return m
	}
	keep := func(kind, week string, v any) {
		b, _ := json.Marshal(v)
		s.DB.ExecContext(ctx, `INSERT INTO diagnosis_weeks (project_id, week, kind, site, body) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, pid, week, kind, host, string(b))
	}

	if in.Google != nil && in.Google.State == "ok" && s.Search != nil {
		had, end := have("names"), last(3)
		for i := weeksShown - 1; i >= 0; i-- {
			from := end.AddDate(0, 0, -7*i)
			key := from.Format("2006-01-02")
			if b, ok := had[key]; ok {
				var x NameWeek
				if json.Unmarshal([]byte(b), &x) == nil {
					w.Names = append(w.Names, x)
				}
				continue
			}
			rows, err := s.Search.Split(ctx, pid, host, "query", from, from.AddDate(0, 0, 6))
			if err != nil {
				slog.Info("diagnosis: searches by week", "project_id", pid, "err", err)
				break // tomorrow's check tries again
			}
			x := NameWeek{Week: key, Top: []Term{}}
			for _, r := range rows {
				t := &x.Rest
				if len(w.Name) >= 3 && strings.Contains(squeezed(r.Key), w.Name) {
					t = &x.Own
				} else if len(x.Top) < 25 {
					x.Top = append(x.Top, Term{Q: clip(masked(r.Key), 80), Tally: Tally{r.Impressions, r.Clicks, tenth(r.Position)}})
				}
				t.Place += r.Position * r.Impressions
				t.Shown += r.Impressions
				t.Clicks += r.Clicks
			}
			for _, t := range []*Tally{&x.Own, &x.Rest} {
				if t.Shown > 0 {
					t.Place = tenth(t.Place / t.Shown)
				}
			}
			sort.SliceStable(x.Top, func(a, b int) bool { return x.Top[a].Shown > x.Top[b].Shown })
			keep("names", key, x)
			w.Names = append(w.Names, x)
		}
	}

	if s.Events != nil {
		had, end := have("links"), last(0)
		var first time.Time
		s.Events.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$pageview'`, pid).Scan(&first)
		for i := weeksShown - 1; i >= 0 && !first.IsZero(); i-- {
			from := end.AddDate(0, 0, -7*i)
			key := from.Format("2006-01-02")
			if had[key] != "" || from.Before(monday(first)) {
				continue
			}
			x := LinkWeek{Week: key, Sites: map[string]int{}}
			rows, err := s.Events.QueryContext(ctx, `SELECT referrer_domain, count(DISTINCT session_id) AS n FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$pageview' AND channel = 'Referral' AND referrer_domain <> '' AND timestamp >= ? AND timestamp < ? GROUP BY 1 ORDER BY n DESC, 1 LIMIT 100`, pid, from, from.AddDate(0, 0, 7))
			if err != nil {
				break
			}
			for rows.Next() {
				var h string
				var n int
				if rows.Scan(&h, &n) == nil && !sameSite(h, host) && realHost(h) {
					x.Sites[bare(h)] += n
				}
			}
			rows.Close()
			keep("links", key, x)
		}
		// every week kept counts for "never before", not only the ones shown
		before := map[string]bool{}
		all := have("links")
		keys := make([]string, 0, len(all))
		for k := range all {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fresh := end.AddDate(0, 0, -7*3).Format("2006-01-02")
		for n, k := range keys {
			var x LinkWeek
			if json.Unmarshal([]byte(all[k]), &x) != nil {
				continue
			}
			for h, v := range x.Sites {
				if !before[h] && n > 0 && k >= fresh { // the first week can't have anything new
					w.New = append(w.New, NewLink{h, v, k})
				}
				before[h] = true
			}
			if k >= end.AddDate(0, 0, -7*(weeksShown-1)).Format("2006-01-02") {
				w.Links = append(w.Links, x)
			}
		}
		sort.Slice(w.New, func(a, b int) bool {
			x, y := w.New[a], w.New[b]
			if x.Week != y.Week {
				return x.Week > y.Week
			}
			return x.Visits > y.Visits || x.Visits == y.Visits && x.Host < y.Host
		})
		w.New = w.New[:min(len(w.New), 12)]
	}
	return w.ready()
}

// ready puts last week's places beside this week's, and drops what there is nothing to say about
func (w *Weeks) ready() *Weeks {
	if n := len(w.Names); n > 0 {
		was := map[string]float64{}
		if n > 1 {
			for _, t := range w.Names[n-2].Top {
				was[t.Q] = t.Place
			}
		}
		for i := range w.Names {
			top := append([]Term{}, w.Names[i].Top[:min(len(w.Names[i].Top), 5)]...)
			if i != n-1 {
				top = []Term{}
			}
			for k := range top {
				top[k].Was = was[top[k].Q]
			}
			w.Names[i].Top = top
		}
	}
	seen := false
	for _, n := range w.Names {
		seen = seen || n.Own.Shown+n.Rest.Shown > 0
	}
	if !seen {
		w.Names = nil
	}
	any := false
	for _, l := range w.Links {
		any = any || len(l.Sites) > 0
	}
	if !any {
		w.Links = nil
	}
	if w.Names == nil && w.Links == nil {
		return nil
	}
	return w
}

func tenth(n float64) float64 { return math.Round(n*10) / 10 }

// realHost leaves out addresses nobody can open
func realHost(h string) bool {
	_, why := PublicHost(h)
	return why == ""
}

// news is the weekly email's lines: only what moved enough to mean something
func (w *Weeks) news(from string) []string {
	if w == nil {
		return nil
	}
	var out []string
	if n := len(w.Names); n > 1 {
		a, b := w.Names[n-2].Own.Shown, w.Names[n-1].Own.Shown
		if max(a, b) >= 30 && math.Abs(b-a) >= 0.3*max(a, 1) {
			way := "up from"
			if b < a {
				way = "down from"
			}
			out = append(out, fmt.Sprintf("Google showed you %.0f times to people who typed your name, %s %.0f the week before.", b, way, a))
		}
	}
	var hosts []string
	// only the newest week: the one before was in the last email
	if n := len(w.Links); n > 0 {
		t, _ := time.Parse("2006-01-02", w.Links[n-1].Week)
		for _, l := range w.New {
			if l.Week == w.Links[n-1].Week && t.AddDate(0, 0, 7).Format("2006-01-02") >= from[:min(len(from), 10)] {
				hosts = append(hosts, l.Host)
			}
		}
	}
	switch n := len(hosts); {
	case n == 1:
		out = append(out, "A new site sent you visitors: "+hosts[0]+".")
	case n > 3:
		out = append(out, fmt.Sprintf("%d new sites sent you visitors: %s and %d more.", n, strings.Join(hosts[:3], ", "), n-3))
	case n > 1:
		out = append(out, fmt.Sprintf("%d new sites sent you visitors: %s.", n, strings.Join(hosts, ", ")))
	}
	return out
}
