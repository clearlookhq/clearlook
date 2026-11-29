// Package status renders and serves public status pages (PRD 27).
//
//	status    a component's colour comes from its bound monitors and its rule (any_down, all_down,
//	          majority), unless set by hand; groups and the banner take the worst colour
//	history   every change is a row in status_component_history; day bars and uptime come from it,
//	          so they do not depend on how often monitors check (27.5)
//	render    after any change (2 s debounce) and every 2 minutes, each page is rendered to static
//	          files: index.html, status.json, feed.atom, feed.rss, badge.svg (27.8)
//	serve     the public handler maps the path or Host to a page in memory and serves bytes:
//	          no database on the request path, so a locked database cannot slow the page
//	stale     each page carries generated_at; a 1 KB script turns a green banner grey when the copy
//	          is more than 10 minutes old, so a frozen page never claims all is well
package status

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"strings"
	"time"
)

func now() time.Time           { return time.Now().UTC() }
func iso(t time.Time) string   { return t.UTC().Format(time.RFC3339Nano) }
func parse(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

func newID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:16]
}

// public status names, worst last
var order = map[string]int{"operational": 0, "maintenance": 1, "degraded": 2, "partial_outage": 3, "major_outage": 4, "unknown": -1}

var Words = map[string]string{
	"operational": "Operational", "degraded": "Degraded performance", "partial_outage": "Partial outage",
	"major_outage": "Major outage", "maintenance": "Under maintenance", "unknown": "Status unknown",
}

func worst(a, b string) string {
	if order[b] > order[a] {
		return b
	}
	return a
}

type Theme struct {
	Colour  string `json:"colour"`
	Mode    string `json:"mode"` // auto | light | dark
	LogoURL string `json:"logo_url"`
	Website string `json:"website"`
	Footer  string `json:"footer"`
}

type Page struct {
	ID, ProjectID, Slug, Name, Visibility, AutoPost string
	PasswordHash                                    string
	Theme                                           Theme
	CustomCSS                                       string
	PoweredBy                                       bool
	PartialWeight                                   float64
	Domains                                         []string // verified hostnames
}

type Component struct {
	ID, Name, Description, Group, Rule string
	Status                             string
	Manual                             bool
	ShowUptime                         bool
	Monitors                           []string
	Days                               []Day
	Uptime30, Uptime90                 *float64
}

type Day struct {
	Date   string  `json:"date"`
	Status string  `json:"status"` // operational | partial_outage | major_outage | none
	Uptime float64 `json:"uptime"`
	Note   string  `json:"note"`
}

type Incident struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Impact     string   `json:"impact"`
	State      string   `json:"state"`
	Components []string `json:"components"`
	CreatedAt  string   `json:"started_at"`
	ResolvedAt string   `json:"resolved_at,omitempty"`
	StartsAt   string   `json:"starts_at,omitempty"`
	EndsAt     string   `json:"ends_at,omitempty"`
	Updates    []Update `json:"updates"`
}

type Update struct {
	State string `json:"state"`
	Body  string `json:"body"`
	At    string `json:"at"`
}

// Snapshot is everything one render needs.
type Snapshot struct {
	Page        Page
	Components  []Component
	Overall     string
	Active      []Incident
	Maintenance []Incident
	Past        []Incident
	Generated   time.Time
}

/* ── live status of one component from its monitors ── */

func monitorStatus(ctx context.Context, db *sql.DB, ids []string) (up, degraded, down, known int) {
	for _, id := range ids {
		var st string
		var paused int
		if db.QueryRowContext(ctx, `SELECT coalesce(s.status, 'pending'), m.paused FROM monitors m LEFT JOIN monitor_state s ON s.monitor_id = m.id WHERE m.id = ?`, id).Scan(&st, &paused) != nil || paused == 1 {
			continue
		}
		switch st {
		case "up":
			up++
			known++
		case "degraded":
			degraded++
			known++
		case "down":
			down++
			known++
		case "suspect":
			// only confirmed states change public colours (27.3): a suspect monitor still counts as up
			up++
			known++
		}
	}
	return
}

func ruleStatus(rule string, up, degraded, down, known int) string {
	if known == 0 {
		return "operational"
	}
	switch rule {
	case "all_down":
		if down == known {
			return "major_outage"
		}
	case "majority":
		if down*2 > known {
			return "major_outage"
		}
		if down > 0 {
			return "partial_outage"
		}
	default: // any_down
		if down == known {
			return "major_outage"
		}
		if down > 0 {
			return "partial_outage"
		}
	}
	if degraded > 0 {
		return "degraded"
	}
	return "operational"
}

/* ── load ── */

func load(ctx context.Context, db *sql.DB, pageID string) (Snapshot, error) {
	var s Snapshot
	p := &s.Page
	var theme string
	var pw, css sql.NullString
	var powered int
	var project int64
	err := db.QueryRowContext(ctx, `SELECT id, project_id, slug, name, visibility, password_hash, theme, custom_css, show_powered_by, auto_post_mode, partial_weight FROM status_pages WHERE id = ? AND taken_down_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM projects pr JOIN organisations o ON o.id = pr.organisation_id WHERE pr.id = status_pages.project_id AND o.suspended_at IS NOT NULL)`, pageID).
		Scan(&p.ID, &project, &p.Slug, &p.Name, &p.Visibility, &pw, &theme, &css, &powered, &p.AutoPost, &p.PartialWeight)
	if err != nil {
		return s, err
	}
	p.ProjectID = itoa(project)
	p.PasswordHash, p.CustomCSS, p.PoweredBy = pw.String, css.String, powered == 1
	json.Unmarshal([]byte(theme), &p.Theme)
	if p.Theme.Colour == "" {
		p.Theme.Colour = "#2563eb"
	}
	rows, _ := db.QueryContext(ctx, `SELECT hostname FROM status_page_domains WHERE page_id = ? AND state IN ('verified','active')`, pageID)
	if rows != nil {
		for rows.Next() {
			var h string
			rows.Scan(&h)
			p.Domains = append(p.Domains, h)
		}
		rows.Close()
	}

	rows, err = db.QueryContext(ctx, `SELECT id, name, coalesce(description,''), coalesce(group_name,''), rule, manual_status, manual_until, show_uptime, created_at FROM status_components WHERE page_id = ? ORDER BY position, created_at`, pageID)
	if err != nil {
		return s, err
	}
	type raw struct {
		c       Component
		manual  sql.NullString
		until   sql.NullString
		created string
	}
	var list []raw
	for rows.Next() {
		var r raw
		var show int
		rows.Scan(&r.c.ID, &r.c.Name, &r.c.Description, &r.c.Group, &r.c.Rule, &r.manual, &r.until, &show, &r.created)
		r.c.ShowUptime = show == 1
		list = append(list, r)
	}
	rows.Close()
	s.Overall = "operational"
	under := maintenanceNow(ctx, db, pageID)
	for _, r := range list {
		c := r.c
		mr, _ := db.QueryContext(ctx, `SELECT monitor_id FROM status_component_monitors WHERE component_id = ?`, c.ID)
		if mr != nil {
			for mr.Next() {
				var id string
				mr.Scan(&id)
				c.Monitors = append(c.Monitors, id)
			}
			mr.Close()
		}
		if r.manual.Valid && (!r.until.Valid || parse(r.until.String).After(now())) {
			c.Status, c.Manual = r.manual.String, true
		} else if under[c.ID] || under["*"] {
			// inside a maintenance window: shown as maintenance, which uptime leaves out (IN-4)
			c.Status = "maintenance"
		} else {
			up, degraded, down, known := monitorStatus(ctx, db, c.Monitors)
			c.Status = ruleStatus(c.Rule, up, degraded, down, known)
		}
		record(ctx, db, c.ID, c.Status, map[bool]string{true: "manual", false: "monitors"}[c.Manual])
		c.Days, c.Uptime30, c.Uptime90 = history(ctx, db, c.ID, parse(r.created), p.PartialWeight)
		s.Overall = worst(s.Overall, c.Status)
		s.Components = append(s.Components, c)
	}

	inc, _ := db.QueryContext(ctx, `SELECT id, title, impact, state, components, created_at, coalesce(resolved_at,''), coalesce(starts_at,''), coalesce(ends_at,'') FROM status_incidents
		WHERE page_id = ? AND state <> 'draft' AND (resolved_at IS NULL OR resolved_at > ?) ORDER BY created_at DESC LIMIT 50`, pageID, iso(now().Add(-14*24*time.Hour)))
	if inc != nil {
		var all []Incident
		for inc.Next() {
			var i Incident
			var comps string
			inc.Scan(&i.ID, &i.Title, &i.Impact, &i.State, &comps, &i.CreatedAt, &i.ResolvedAt, &i.StartsAt, &i.EndsAt)
			json.Unmarshal([]byte(comps), &i.Components)
			all = append(all, i)
		}
		inc.Close()
		for _, i := range all {
			ur, _ := db.QueryContext(ctx, `SELECT state, body, at FROM status_incident_updates WHERE incident_id = ? ORDER BY at DESC`, i.ID)
			if ur != nil {
				for ur.Next() {
					var u Update
					ur.Scan(&u.State, &u.Body, &u.At)
					i.Updates = append(i.Updates, u)
				}
				ur.Close()
			}
			switch {
			case i.Impact == "maintenance" && i.State != "completed":
				s.Maintenance = append(s.Maintenance, i)
			case i.State == "resolved" || i.State == "completed":
				s.Past = append(s.Past, i)
			default:
				s.Active = append(s.Active, i)
			}
		}
	}
	s.Generated = now()
	return s, nil
}

// record writes a history row when a component's public status changes.
func record(ctx context.Context, db *sql.DB, componentID, status, source string) {
	var last string
	db.QueryRowContext(ctx, `SELECT status FROM status_component_history WHERE component_id = ? ORDER BY started_at DESC LIMIT 1`, componentID).Scan(&last)
	if last == status {
		return
	}
	db.ExecContext(ctx, `INSERT OR IGNORE INTO status_component_history (component_id, started_at, status, source) VALUES (?, ?, ?, ?)`, componentID, iso(now()), status, source)
}

// history turns the status spans into 90 day blocks and uptime (27.5):
// uptime = 1 − (major + weight × partial) / (day − maintenance); degraded counts as up.
func history(ctx context.Context, db *sql.DB, componentID string, created time.Time, weight float64) ([]Day, *float64, *float64) {
	type span struct {
		from   time.Time
		status string
	}
	var spans []span
	rows, err := db.QueryContext(ctx, `SELECT started_at, status FROM status_component_history WHERE component_id = ? ORDER BY started_at`, componentID)
	if err == nil {
		for rows.Next() {
			var a, st string
			rows.Scan(&a, &st)
			spans = append(spans, span{parse(a), st})
		}
		rows.Close()
	}
	end := now()
	measure := func(from, to time.Time) (major, partial, maint, total float64) {
		from = later(from, created)
		if !to.After(from) {
			return
		}
		for i, sp := range spans {
			next := end
			if i+1 < len(spans) {
				next = spans[i+1].from
			}
			a, b := later(sp.from, from), earlier(next, to)
			if !b.After(a) {
				continue
			}
			d := b.Sub(a).Seconds()
			switch sp.status {
			case "major_outage":
				major += d
			case "partial_outage":
				partial += d
			case "maintenance":
				maint += d
			}
		}
		total = to.Sub(from).Seconds()
		return
	}
	pct := func(from time.Time) *float64 {
		mj, pt, mt, tot := measure(from, end)
		if tot-mt <= 0 {
			return nil
		}
		v := 100 * (1 - (mj+weight*pt)/(tot-mt))
		v = float64(int(v*100+0.5)) / 100
		return &v
	}
	day0 := end.Truncate(24*time.Hour).AddDate(0, 0, -89)
	days := make([]Day, 90)
	for i := range days {
		ds := day0.AddDate(0, 0, i)
		de := earlier(ds.Add(24*time.Hour), end)
		d := Day{Date: ds.Format("2006-01-02"), Status: "none"}
		if de.After(created) {
			mj, pt, mt, tot := measure(ds, de)
			if tot > 0 {
				d.Uptime = 100
				if tot-mt > 0 {
					d.Uptime = float64(int(10000*(1-(mj+weight*pt)/(tot-mt))+0.5)) / 100
				}
				switch {
				case mj > 0:
					d.Status, d.Note = "major_outage", "Major outage for "+dur(mj)
				case pt > 0:
					d.Status, d.Note = "partial_outage", "Partial outage for "+dur(pt)
				default:
					d.Status, d.Note = "operational", "No downtime"
				}
			}
		}
		days[i] = d
	}
	return days, pct(end.Add(-30 * 24 * time.Hour)), pct(end.Add(-90 * 24 * time.Hour))
}

func dur(sec float64) string {
	d := time.Duration(sec) * time.Second
	switch {
	case d < time.Minute:
		return itoa(int64(d.Seconds())) + " seconds"
	case d < time.Hour:
		return itoa(int64(d.Minutes())) + " minutes"
	}
	h := int64(d.Hours())
	if h == 1 {
		return "1 hour"
	}
	return itoa(h) + " hours"
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// maintenanceNow moves planned maintenance along by the clock (scheduled → in progress at its
// start, completed at its end, each with an update) and says which components are inside a
// window right now ("*" when a window names none: the whole page).
func maintenanceNow(ctx context.Context, db *sql.DB, pageID string) map[string]bool {
	t := iso(now())
	type win struct{ id, state, comps, ends string }
	var list []win
	rows, err := db.QueryContext(ctx, `SELECT id, state, components, coalesce(ends_at, '') FROM status_incidents
		WHERE page_id = ? AND impact = 'maintenance' AND state IN ('scheduled', 'in_progress') AND starts_at IS NOT NULL AND starts_at <= ?`, pageID, t)
	if err != nil {
		return nil
	}
	for rows.Next() {
		var w win
		rows.Scan(&w.id, &w.state, &w.comps, &w.ends)
		list = append(list, w)
	}
	rows.Close()
	out := map[string]bool{}
	for _, w := range list {
		if w.ends != "" && parse(w.ends).Before(now()) {
			db.ExecContext(ctx, `UPDATE status_incidents SET state = 'completed', resolved_at = ? WHERE id = ?`, w.ends, w.id)
			db.ExecContext(ctx, `INSERT INTO status_incident_updates (id, incident_id, state, body, notify, at) VALUES (?, ?, 'completed', 'The maintenance is complete.', 0, ?)`, newID("upd_"), w.id, w.ends)
			continue
		}
		if w.state == "scheduled" {
			db.ExecContext(ctx, `UPDATE status_incidents SET state = 'in_progress' WHERE id = ?`, w.id)
			db.ExecContext(ctx, `INSERT INTO status_incident_updates (id, incident_id, state, body, notify, at) VALUES (?, ?, 'in_progress', 'The maintenance has started.', 0, ?)`, newID("upd_"), w.id, t)
		}
		var ids []string
		json.Unmarshal([]byte(w.comps), &ids)
		if len(ids) == 0 {
			out["*"] = true
		}
		for _, id := range ids {
			out[id] = true
		}
	}
	return out
}
