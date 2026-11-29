// Package quota keeps each site inside the shared free instance's caps ("Your own Cloudflare" PRD
// 7.2, which replaces the per-team event limit of PRD 34.4.3). Self-hosted installs have no
// limits: everything here answers "allowed" unless Enabled.
//
//	per site  100,000 product events, 10,000 errors and 1,000 replays a month; 5 monitors checked
//	          every 5 minutes at most; 10 experiments running. Flags are unlimited. At 80% the team
//	          is told once; at 100% detail stops and daily totals go on for 7 days; then that
//	          feature pauses for the site until the month ends. Stored data is never deleted.
//	per team  3 sites, 3 status pages, 1,000 short links, 10 seats: the create button says why
//	          it is off.
package quota

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

)

// Enabled is set at start on the shared instance (--shared-instance).
var Enabled bool

// Defaults are the starting targets (34.4.3), until the benchmark sets them.
var Defaults = Limits{EventsMonth: 100_000, ErrorsMonth: 10_000, ReplaysMonth: 1_000, Experiments: 10,
	Projects: 3, Monitors: 5, MonitorMinS: 300, StatusPages: 3, Links: 1000, Seats: 10}

const grace = 7 * 24 * time.Hour

// Limits: EventsMonth, ErrorsMonth, ReplaysMonth, Monitors, MonitorMinS and Experiments are per
// site; the rest per team.
type Limits struct {
	EventsMonth, ErrorsMonth, ReplaysMonth, Experiments        int
	Projects, Monitors, MonitorMinS, StatusPages, Links, Seats int
}

// For is one team's limits: the defaults with the operator's grants on top.
func For(ctx context.Context, db *sql.DB, orgID int64) Limits {
	l := Defaults
	var ev, er, rp, ex, pr, mo, mi, sp, li, se sql.NullInt64
	if db.QueryRowContext(ctx, `SELECT events_month, errors_month, replays_month, experiments, projects, monitors, monitor_min_s, status_pages, links, seats FROM tenant_quotas WHERE organisation_id = ?`, orgID).
		Scan(&ev, &er, &rp, &ex, &pr, &mo, &mi, &sp, &li, &se) == nil {
		set := func(dst *int, v sql.NullInt64) {
			if v.Valid {
				*dst = int(v.Int64)
			}
		}
		set(&l.EventsMonth, ev)
		set(&l.ErrorsMonth, er)
		set(&l.ReplaysMonth, rp)
		set(&l.Experiments, ex)
		set(&l.Projects, pr)
		set(&l.Monitors, mo)
		set(&l.MonitorMinS, mi)
		set(&l.StatusPages, sp)
		set(&l.Links, li)
		set(&l.Seats, se)
	}
	return l
}

/* ── counted things ── */

// count: how many of a kind a team has, and the words when it is full
var counts = map[string]struct {
	sql  string
	full string
}{
	"projects":     {`SELECT count(*) FROM projects WHERE organisation_id = ?`, "The free server allows %d sites per team. Self-host for unlimited sites."},
	"status_pages": {`SELECT count(*) FROM status_pages s JOIN projects p ON p.id = s.project_id WHERE p.organisation_id = ?`, "The free server allows %d status pages per team."},
	"links":        {`SELECT count(*) FROM links l JOIN projects p ON p.id = l.project_id WHERE p.organisation_id = ?`, "The free server allows %d short links per team."},
	"seats": {`SELECT (SELECT count(*) FROM memberships WHERE organisation_id = ?1) + (SELECT count(*) FROM auth_tokens WHERE organisation_id = ?1 AND kind = 'invite' AND used_at IS NULL AND expires_at > strftime('%Y-%m-%dT%H:%M:%fZ','now'))`,
		"The free server allows %d people per team, counting open invitations."},
}

func (l Limits) of(kind string) int {
	switch kind {
	case "projects":
		return l.Projects
	case "status_pages":
		return l.StatusPages
	case "links":
		return l.Links
	case "seats":
		return l.Seats
	}
	return 0
}

// Room says whether a team may add one more of kind ("projects", "monitors", "status_pages",
// "links", "seats"); when not, msg says why in plain words.
func Room(ctx context.Context, db *sql.DB, orgID int64, kind string) (ok bool, msg string) {
	if !Enabled {
		return true, ""
	}
	c, known := counts[kind]
	if !known {
		return true, ""
	}
	limit := For(ctx, db, orgID).of(kind)
	var n int
	db.QueryRowContext(ctx, c.sql, orgID).Scan(&n)
	if n >= limit {
		return false, fmt.Sprintf(c.full, limit)
	}
	// and at most 3 new sites a day per team, so a script can't make hundreds (go-to-market PRD S-10)
	var granted int
	db.QueryRowContext(ctx, `SELECT count(*) FROM tenant_quotas WHERE organisation_id = ?`, orgID).Scan(&granted)
	if kind == "projects" && granted == 0 { // a team the admin gave more to isn't held to it
		var today int
		db.QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE organisation_id = ? AND created_at >= ? AND json_extract(settings, '$.demo') IS NULL`,
			orgID, time.Now().UTC().Add(-24*time.Hour).Format("2006-01-02T15:04:05.000Z")).Scan(&today)
		if today >= 3 {
			return false, "The free server allows 3 new sites a day per team. Try again tomorrow, or self-host for more."
		}
	}
	return true, ""
}

// RoomInProject is Room for a project's team.
func RoomInProject(ctx context.Context, db *sql.DB, projectID int64, kind string) (bool, string) {
	if !Enabled {
		return true, ""
	}
	var oid int64
	if db.QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, projectID).Scan(&oid) != nil {
		return true, ""
	}
	if c, ok := siteCounts[kind]; ok {
		limit := c.limit(For(ctx, db, oid))
		var n int
		db.QueryRowContext(ctx, c.sql, projectID).Scan(&n) // a table not there yet counts 0
		if n >= limit {
			return false, fmt.Sprintf(c.full, limit)
		}
		return true, ""
	}
	return Room(ctx, db, oid, kind)
}

// counted per site: monitors, and experiments running at once
var siteCounts = map[string]struct {
	sql   string
	full  string
	limit func(Limits) int
}{
	"monitors": {`SELECT count(*) FROM monitors WHERE project_id = ?`,
		"The free server allows %d monitors per site. Use your own Cloudflare or self-host for unlimited.", func(l Limits) int { return l.Monitors }},
	"experiments": {`SELECT count(*) FROM experiments WHERE project_id = ? AND status = 'running'`,
		"The free server allows %d experiments running at once per site. End one first, or self-host for unlimited.", func(l Limits) int { return l.Experiments }},
}

// MinInterval is the shortest check interval a project's monitors may use (0 = any).
func MinInterval(ctx context.Context, db *sql.DB, projectID int64) int {
	if !Enabled {
		return 0
	}
	var oid int64
	db.QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, projectID).Scan(&oid)
	return For(ctx, db, oid).MonitorMinS
}

func comma(n int64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}
