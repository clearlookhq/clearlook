package links

/* ─────────────────────────────────────────────────────────
 * THE WATCHER (Deep Links PRD A8, DL-43)
 *
 * Every 15 minutes, for each project whose app links were tapped in the last 8 days:
 *
 *   open rate   per phone and per place the tap came from (Instagram's browser, Safari, Gmail…),
 *               the share of taps that went on to the app or its store rather than the landing
 *               page. The last 7 days before today are the usual; the newest hours that sit well
 *               below it (at least 20 taps, 25 points lower and under 60% of usual) are a drop.
 *               "Open rate from Instagram on iPhone fell from 61% to 14% since Tuesday 14:00.
 *               The landing page took over; likely an Instagram update." Once it recovers (within
 *               10 points of usual) the alert closes.
 *   taps        all of the project's link taps in the last 6 hours against the same hours on the
 *               7 days before: under a quarter of usual (when usual is 60 or more) is a drop.
 *
 * Alerts go through the project's Places (notify hub), as warnings. Once a week, on Monday from
 * 08:00 UTC, a summary goes to the same Places: taps, how many opened the app, installs, the top
 * links and sources, what changed, and what waits (open alerts, fixes). A project turns the summary
 * off from Links › App links › Watch (projects.links_weekly). Numbers only; nothing about a person (P1).
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
)

type Watch struct {
	A    *API
	Emit func(context.Context, notify.Signal)
	// Every is the time between looks (default 15 minutes)
	Every time.Duration
	// Now is the clock; tests move it
	Now func() time.Time

	mu        sync.Mutex
	suggested map[int64]time.Time // DL-44: when each project's tests were last suggested
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

// Run looks every 15 minutes until ctx ends.
func (w *Watch) Run(ctx context.Context) {
	every := w.Every
	if every == 0 {
		every = 15 * time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		w.Once(ctx)
	}
}

// Once looks at every project with recent link taps.
func (w *Watch) Once(ctx context.Context) {
	if w.A == nil || w.A.Events == nil || w.Emit == nil {
		return
	}
	rows, err := w.A.S.db().QueryContext(ctx, `SELECT DISTINCT project_id FROM links WHERE deleted_at IS NULL`)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, p := range ids {
		if ctx.Err() != nil {
			return
		}
		w.Project(ctx, p)
	}
}

// Project runs every check for one project, and the weekly summary when it is due.
func (w *Watch) Project(ctx context.Context, project int64) {
	w.openRates(ctx, project)
	w.taps(ctx, project)
	w.tests(ctx, project) // DL-44
	if t := w.now(); t.Weekday() == time.Monday && t.Hour() >= 8 {
		w.Weekly(ctx, project)
	}
}

/* ── open rate by phone and source ── */

type segKey struct{ plat, src string }

type hourCount struct {
	at           time.Time
	app, landing int64
}

// share of taps that went to the app or its store
func share(app, landing int64) float64 {
	if app+landing == 0 {
		return 0
	}
	return float64(app) / float64(app+landing)
}

func pct(f float64) string { return fmt.Sprintf("%d%%", int(math.Round(f*100))) }

var platName = map[string]string{"ios": "iPhone", "android": "Android"}

func (w *Watch) openRates(ctx context.Context, project int64) {
	now := w.now()
	cut := now.Truncate(time.Hour)
	from := cut.Add(-8 * 24 * time.Hour)
	segs := map[segKey]map[time.Time]*hourCount{}
	names := map[segKey]string{}
	for _, row := range w.A.qc(ctx, `SELECT `+platformExpr+` AS platform, coalesce(json_extract_string(properties, '$."$link_in_app"'), '') AS in_app,
		coalesce(browser, '') AS browser, epoch_ms(date_trunc('hour', timestamp)) AS h, json_extract_string(properties, '$."$link_to"') AS to_, `+tapCount+` AS n
		FROM events WHERE project_id = ? AND timestamp >= ? AND event = '$link_click' AND NOT is_bot
		AND json_extract_string(properties, '$."$link_to"') IN ('app_or_store', 'landing')
		AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') != 'true' AND coalesce(json_extract_string(properties, '$."$doctor_replay"'), '') != 'true'
		GROUP BY ALL`, uint64(project), from) {
		plat := fmt.Sprint(row["platform"])
		if plat != "ios" && plat != "android" {
			continue
		}
		k := segKey{plat: plat}
		name := ""
		if id := fmt.Sprint(row["in_app"]); id != "" && inAppName(id) != "" {
			k.src, name = id, inAppName(id)
		} else {
			k.src, name = browserSource(fmt.Sprint(row["browser"]))
		}
		names[k] = name
		at := time.UnixMilli(num(row["h"])).UTC()
		if segs[k] == nil {
			segs[k] = map[time.Time]*hourCount{}
		}
		hc := segs[k][at]
		if hc == nil {
			hc = &hourCount{at: at}
			segs[k][at] = hc
		}
		if row["to_"] == "app_or_store" {
			hc.app += num(row["n"])
		} else {
			hc.landing += num(row["n"])
		}
	}
	today := cut.Add(-24 * time.Hour)
	for k, hours := range segs {
		var baseApp, baseLand int64
		var recent []*hourCount
		for _, hc := range hours {
			if hc.at.Before(today) {
				baseApp += hc.app
				baseLand += hc.landing
			} else {
				recent = append(recent, hc)
			}
		}
		key := fmt.Sprintf("links.watch.open:%d:%s:%s", project, k.plat, k.src)
		base := share(baseApp, baseLand)
		if baseApp+baseLand < 50 || base < 0.3 {
			continue
		}
		sort.Slice(recent, func(i, j int) bool { return recent[i].at.After(recent[j].at) }) // newest first
		// the longest run of newest hours that sits well below usual
		var app, land int64
		var since time.Time
		var cur float64
		found := false
		for _, hc := range recent {
			app += hc.app
			land += hc.landing
			s := share(app, land)
			if app+land >= 20 && s <= base-0.25 && s <= base*0.6 {
				found, cur = true, s
				since = hc.at
			}
		}
		if !found {
			// recovered (or never dropped): close any open alert once the newest day is near usual
			var a, l int64
			for _, hc := range recent {
				a += hc.app
				l += hc.landing
			}
			if a+l >= 10 && share(a, l) >= base-0.10 {
				w.Emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: key, Firing: false,
					Summary: fmt.Sprintf("Open rate from %s on %s is back to %s.", names[k], platName[k.plat], pct(share(a, l)))})
			}
			continue
		}
		// the run can begin with hours that were still usual: the drop began at the first low hour
		for i := len(recent) - 1; i >= 0; i-- {
			hc := recent[i]
			if !hc.at.Before(since) && hc.app+hc.landing > 0 && share(hc.app, hc.landing) <= (base+cur)/2 {
				since = hc.at
				break
			}
		}
		// the rate since then
		app, land = 0, 0
		for _, hc := range recent {
			if !hc.at.Before(since) {
				app += hc.app
				land += hc.landing
			}
		}
		cur = share(app, land)
		title := fmt.Sprintf("Open rate from %s on %s fell from %s to %s", names[k], platName[k.plat], pct(base), pct(cur))
		summary := fmt.Sprintf("%s since %s. The landing page took over: %s of taps there now, against %s usually. ",
			title, when(since, now), pct(1-cur), pct(1-base)) + w.likely(ctx, project, k, names[k])
		w.Emit(ctx, notify.Signal{ProjectID: project, Source: "links", SourceRef: k.plat + ":" + k.src, DedupKey: key, Severity: "warning", Firing: true,
			Title: title, Summary: summary, Link: fmt.Sprintf("/p/%d/links?tab=apps", project)})
	}
}

// when: "Tuesday 14:00 UTC", or "14:00 UTC" today
func when(t, now time.Time) string {
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04") + " UTC"
	}
	return t.Format("Monday 15:04") + " UTC"
}

// likely names the probable cause from what else is known
func (w *Watch) likely(ctx context.Context, project int64, k segKey, name string) string {
	file := map[string]string{"ios": "apple-app-site-association", "android": "assetlinks.json"}[k.plat]
	var failing int
	w.A.S.db().QueryRowContext(ctx, `SELECT count(*) FROM link_health_checks WHERE project_id = ? AND subject LIKE 'app:%' AND state = 'fail'`, project).Scan(&failing)
	if failing > 0 {
		return "The daily check is failing for the app too, so start there: the cause and a fix wait under Links › App links › Fixes."
	}
	if inAppName(k.src) != "" {
		return name + " stopped handing links to the app; likely an update to " + name + ". Everything on Clearlook's side checks out. Links › App links › Doctor shows what people see there."
	}
	return "Taps now stop at the page instead of opening the app. Check that " + file + " still lists the app (Links › App links, Check now), and whether a new app version changed how it opens links."
}

/* ── taps ── */

func (w *Watch) taps(ctx context.Context, project int64) {
	now := w.now().Truncate(time.Hour)
	key := fmt.Sprintf("links.watch.taps:%d", project)
	var recent int64
	usual := make([]int64, 7)
	// each tap's age in seconds: day 0 is the last 6 hours, days 1 to 7 the same 6 hours on each day before
	for _, row := range w.A.qc(ctx, `SELECT CAST(floor(age / 86400) AS INTEGER) AS d, `+tapCount+` AS n FROM (
		SELECT date_diff('second', timestamp, ?::TIMESTAMP) AS age, properties FROM events
		WHERE project_id = ? AND timestamp >= ? AND timestamp < ? AND event = '$link_click' AND NOT is_bot
		AND coalesce(json_extract_string(properties, '$."$link_to"'), '') != 'preview'
		AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') != 'true' AND coalesce(json_extract_string(properties, '$."$doctor_replay"'), '') != 'true'
	) WHERE age % 86400 < 21600 GROUP BY 1`, now, uint64(project), now.Add(-8*24*time.Hour), now) {
		switch d := int(num(row["d"])); {
		case d == 0:
			recent += num(row["n"])
		case d >= 1 && d <= 7:
			usual[d-1] += num(row["n"])
		}
	}
	var sum int64
	for _, u := range usual {
		sum += u
	}
	expected := sum / 7
	if expected < 60 {
		return
	}
	if float64(recent) <= float64(expected)*0.25 {
		w.Emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: key, Severity: "warning", Firing: true,
			Title:   fmt.Sprintf("Link taps fell to %d in the last 6 hours", recent),
			Summary: fmt.Sprintf("Your links were tapped %d times in the last 6 hours, against about %d at these hours on a usual day. Check that the links are still shared where they were (a post taken down, a campaign ended), and that the link domain answers: Links › App links, Check now.", recent, expected),
			Link:    fmt.Sprintf("/p/%d/links", project)})
	} else if float64(recent) >= float64(expected)*0.5 {
		w.Emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: key, Firing: false, Summary: fmt.Sprintf("Taps are back: %d in the last 6 hours.", recent)})
	}
}

/* ── the weekly summary ── */

// WeekSummary is a project's week of links, for the summary and GET …/links/week.
type WeekSummary struct {
	From       string   `json:"from"`
	To         string   `json:"to"`
	Taps       int64    `json:"taps"`
	TapsBefore int64    `json:"taps_before"`
	OpenRate   *float64 `json:"open_rate,omitempty"` // app links: share of page taps sent on to the app or store
	OpenBefore *float64 `json:"open_rate_before,omitempty"`
	Installs   int64    `json:"installs"`
	FirstOpens int64    `json:"first_opens"`
	Reopens    int64    `json:"reopens"`
	// the week before, for the changes
	OpensBefore    int64        `json:"opens_before"`
	InstallsBefore int64        `json:"installs_before"`
	Days           []WeekDay    `json:"days"`
	TopLinks       []WeekLink   `json:"top_links"`
	TopSources     []WeekSource `json:"top_sources"`
	Alerts         []string     `json:"alerts"`
	Fixes          int          `json:"fixes"`
	Text           string       `json:"text"`
}

// WeekDay: one day's taps, and how many of the page taps went on to the app
type WeekDay struct {
	Date     string `json:"date"`
	Taps     int64  `json:"taps"`
	App      int64  `json:"app"`
	Landing  int64  `json:"landing"`
	Opens    int64  `json:"opens"`
	Installs int64  `json:"installs"`
}

type WeekLink struct {
	Name   string `json:"name"`
	Taps   int64  `json:"taps"`
	Before int64  `json:"before"`
}

type WeekSource struct {
	Name string `json:"name"`
	Taps int64  `json:"taps"`
}

// Week sums up the 7 days to now against the 7 before.
func (w *Watch) Week(ctx context.Context, project int64) *WeekSummary {
	to := w.now().Truncate(time.Hour)
	from := to.Add(-7 * 24 * time.Hour)
	before := from.Add(-7 * 24 * time.Hour)
	s := &WeekSummary{From: iso(from), To: iso(to), TopLinks: []WeekLink{}, TopSources: []WeekSource{}, Alerts: []string{}, Days: make([]WeekDay, 7)}
	for i := range s.Days {
		// each day is the 24 hours to this hour, named by the day it ends
		s.Days[i].Date = from.Add(time.Duration(i+1)*24*time.Hour - time.Millisecond).Format("2006-01-02")
	}
	type lk struct{ now, before int64 }
	byLink := map[string]*lk{}
	var app, land, appB, landB int64
	for _, row := range w.A.qc(ctx, `SELECT event, timestamp >= ? AS this_week, CAST(floor(date_diff('second', ?::TIMESTAMP, timestamp) / 86400) AS INTEGER) AS day,
		`+linkIDExpr+` AS link, coalesce(json_extract_string(properties, '$."$link_to"'), '') AS to_, `+tapCount+` AS n
		FROM events WHERE project_id = ? AND timestamp >= ? AND timestamp < ? AND NOT is_bot AND event IN ('$link_click', '$install', '$deep_link')
		AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') != 'true' AND coalesce(json_extract_string(properties, '$."$doctor_replay"'), '') != 'true'
		GROUP BY ALL`, from, from, uint64(project), before, to) {
		n := num(row["n"])
		var day *WeekDay
		if d := int(num(row["day"])); d >= 0 && d < 7 {
			day = &s.Days[d]
		}
		this, _ := row["this_week"].(bool)
		ev, to_ := fmt.Sprint(row["event"]), fmt.Sprint(row["to_"])
		if ev == "$link_click" && to_ == "preview" {
			continue
		}
		switch {
		case ev == "$link_click" && this:
			s.Taps += n
			if to_ == "app_or_store" {
				app += n
			} else if to_ == "landing" {
				land += n
			}
			if day != nil {
				day.Taps += n
				if to_ == "app_or_store" {
					day.App += n
				} else if to_ == "landing" {
					day.Landing += n
				}
			}
		case ev == "$link_click":
			s.TapsBefore += n
			if to_ == "app_or_store" {
				appB += n
			} else if to_ == "landing" {
				landB += n
			}
		case this && (ev == "$install" || ev == "$deep_link"):
			if ev == "$install" {
				s.FirstOpens += n
			} else {
				s.Reopens += n
			}
			if day != nil {
				day.Opens += n
			}
		case ev == "$install" || ev == "$deep_link":
			s.OpensBefore += n
		}
		if ev == "$link_click" {
			id := fmt.Sprint(row["link"])
			if byLink[id] == nil {
				byLink[id] = &lk{}
			}
			if this {
				byLink[id].now += n
			} else {
				byLink[id].before += n
			}
		}
	}
	if app+land >= 10 {
		r := share(app, land)
		s.OpenRate = &r
	}
	if appB+landB >= 10 {
		r := share(appB, landB)
		s.OpenBefore = &r
	}
	if rows, err := w.A.S.db().QueryContext(ctx, `SELECT first_at FROM link_installs WHERE project_id = ? AND first_at >= ? AND first_at < ?`, project, iso(before), iso(to)); err == nil {
		for rows.Next() {
			var at string
			if rows.Scan(&at) != nil {
				continue
			}
			t := parseISO(at)
			if t.Before(from) {
				s.InstallsBefore++
				continue
			}
			s.Installs++
			if d := int(t.Sub(from) / (24 * time.Hour)); d >= 0 && d < 7 {
				s.Days[d].Installs++
			}
		}
		rows.Close()
	}
	ids := make([]string, 0, len(byLink))
	for id, x := range byLink {
		if x.now > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return byLink[ids[i]].now > byLink[ids[j]].now })
	for _, id := range ids[:min(3, len(ids))] {
		var domain, slug string
		if w.A.S.db().QueryRowContext(ctx, `SELECT domain, slug FROM links WHERE id = ?`, id).Scan(&domain, &slug) != nil {
			continue
		}
		s.TopLinks = append(s.TopLinks, WeekLink{Name: strings.TrimPrefix(domain+"/"+slug, "/"), Taps: byLink[id].now, Before: byLink[id].before})
	}
	for _, row := range w.A.qc(ctx, `SELECT coalesce(nullif(utm_source, ''), nullif(referrer_domain, ''), '') AS src, `+tapCount+` AS n
		FROM events WHERE project_id = ? AND timestamp >= ? AND timestamp < ? AND NOT is_bot AND event = '$link_click'
		AND coalesce(json_extract_string(properties, '$."$link_to"'), '') != 'preview' GROUP BY 1 ORDER BY n DESC LIMIT 4`, uint64(project), from, to) {
		name := fmt.Sprint(row["src"])
		if name == "" {
			name = "direct"
		}
		s.TopSources = append(s.TopSources, WeekSource{Name: name, Taps: num(row["n"])})
	}
	rows, err := w.A.S.db().QueryContext(ctx, `SELECT title FROM alerts WHERE project_id = ? AND source = 'links' AND status <> 'resolved' ORDER BY first_at DESC LIMIT 5`, project)
	if err == nil {
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				s.Alerts = append(s.Alerts, t)
			}
		}
		rows.Close()
	}
	w.A.S.db().QueryRowContext(ctx, `SELECT count(*) FROM link_repairs WHERE project_id = ? AND state = 'proposed'`, project).Scan(&s.Fixes)
	s.Text = s.words()
	return s
}

func change(now, before int64) string {
	if before == 0 {
		if now == 0 {
			return ""
		}
		return ", new this week"
	}
	d := float64(now-before) / float64(before)
	switch {
	case d >= 0.05:
		return fmt.Sprintf(", up %s on last week", pct(d))
	case d <= -0.05:
		return fmt.Sprintf(", down %s on last week", pct(-d))
	}
	return ", about the same as last week"
}

func thousands(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// words: the summary as a person reads it
func (s *WeekSummary) words() string {
	var b []string
	times := "times"
	if s.Taps == 1 {
		times = "time"
	}
	b = append(b, fmt.Sprintf("Your links were tapped %s %s%s.", thousands(s.Taps), times, change(s.Taps, s.TapsBefore)))
	if s.OpenRate != nil {
		b = append(b, fmt.Sprintf("%s of taps on a page went on to the app or its store.", pct(*s.OpenRate)))
	}
	if s.Installs+s.FirstOpens+s.Reopens > 0 {
		b = append(b, fmt.Sprintf("%s installs from links, %s first opens and %s opens of the app.", thousands(s.Installs), thousands(s.FirstOpens), thousands(s.Reopens)))
	}
	if len(s.TopLinks) > 0 {
		var xs []string
		for _, l := range s.TopLinks {
			xs = append(xs, fmt.Sprintf("%s (%s%s)", l.Name, thousands(l.Taps), change(l.Taps, l.Before)))
		}
		b = append(b, "Most tapped: "+strings.Join(xs, "; ")+".")
	}
	if len(s.TopSources) > 0 {
		var xs []string
		for _, x := range s.TopSources {
			xs = append(xs, fmt.Sprintf("%s %s", x.Name, thousands(x.Taps)))
		}
		b = append(b, "From: "+strings.Join(xs, ", ")+".")
	}
	if len(s.Alerts) > 0 {
		b = append(b, "Still open: "+strings.Join(s.Alerts, "; ")+".")
	}
	if s.Fixes > 0 {
		b = append(b, fmt.Sprintf("%d %s under Links › App links › Fixes.", s.Fixes, map[bool]string{true: "fix waits", false: "fixes wait"}[s.Fixes == 1]))
	}
	return strings.Join(b, " ")
}

// Weekly sends this week's summary once, if the project's links were tapped and it wants one.
func (w *Watch) Weekly(ctx context.Context, project int64) {
	var off int
	w.A.S.db().QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE id = ? AND links_weekly = 0`, project).Scan(&off)
	if off > 0 {
		return
	}
	y, wk := w.now().ISOWeek()
	key := fmt.Sprintf("links.week:%d-%02d", y, wk)
	var sent int
	w.A.S.db().QueryRowContext(ctx, `SELECT count(*) FROM alerts WHERE project_id = ? AND dedup_key = ?`, project, key).Scan(&sent)
	if sent > 0 {
		return
	}
	s := w.Week(ctx, project)
	if s.Taps == 0 && s.TapsBefore == 0 {
		return
	}
	var name string
	w.A.S.db().QueryRowContext(ctx, `SELECT name FROM projects WHERE id = ?`, project).Scan(&name)
	w.Emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: key, Digest: true,
		Title: fmt.Sprintf("%s's links this week: %s taps", first(name, "Your project"), thousands(s.Taps)), Summary: s.Text, Link: fmt.Sprintf("/p/%d/links", project)})
	slog.Info("links: weekly summary", "project", project, "taps", s.Taps)
}

/* ── HTTP: GET /api/projects/{id}/links/week, PUT …/links/week {weekly: bool} ── */

func (a *API) mountWeek(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/links/week", guard("viewer", a.getWeek))
	mux.HandleFunc("PUT /api/projects/{id}/links/week", guard("admin", a.putWeek))
}

func (a *API) watch() *Watch {
	if a.Watch != nil {
		return a.Watch
	}
	return &Watch{A: a}
}

func (a *API) getWeek(w http.ResponseWriter, r *http.Request) {
	if a.Events == nil {
		send(w, 503, problem("no_events", "This server keeps no events, so there is no week to sum up."))
		return
	}
	s := a.watch().Week(r.Context(), pid(r))
	var off int
	a.db().QueryRowContext(r.Context(), `SELECT count(*) FROM projects WHERE id = ? AND links_weekly = 0`, pid(r)).Scan(&off)
	send(w, 200, map[string]any{"week": s, "weekly": off == 0})
}

func (a *API) putWeek(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Weekly *bool `json:"weekly"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Weekly == nil {
		send(w, 400, problem("invalid_body", `Send {"weekly": true} or {"weekly": false}.`))
		return
	}
	v := 0
	if *in.Weekly {
		v = 1
	}
	if _, err := a.db().ExecContext(r.Context(), `UPDATE projects SET links_weekly = ? WHERE id = ?`, v, pid(r)); err != nil {
		send(w, 500, problem("not_saved", "The setting was not saved. Try again."))
		return
	}
	send(w, 200, map[string]any{"weekly": *in.Weekly})
}
