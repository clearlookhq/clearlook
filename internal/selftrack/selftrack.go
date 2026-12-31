// Package selftrack is Clearlook on Clearlook (admin spec AD-0): the app's own funnel, sent as
// events to the internal project, so our own dashboards show how people get started.
//
//	what     once a minute it reads the main database for new facts and sends one event each:
//	         signup_completed, site_added, first_event_received, teammate_invited,
//	         alert_channel_connected, feature_enabled (uptime, errors, links, flags),
//	         link_app_added, link_setup_tested (the Growth Bot scores app-links posts by them)
//	who      a person is "u<id>": no email, name or address ever leaves here
//	         (the browser joins in: web/lib/selftrack.ts selfIdentify sends the same "u<id>" once a
//	         day from a signed-in tab, so the consent-free signup_started links to the account)
//	left out the install's owners, the sample data, and the internal project itself
//	once     each fact is sent once (selftrack_seen); the first run only notes what is already
//	         there, so history before it is never replayed as new
//	off      without PLATFORM_SELF_KEY nothing runs, so a self-hosted install never sends anything
package selftrack

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log/slog"
	"time"
)

// Event is one fact for the internal project.
type Event struct {
	ID     string // a UUID made from the fact itself, so a retried send is dropped as a copy
	Name   string
	Person string // u<id>
	At     time.Time
	Props  map[string]any
}

type Service struct {
	DB   *sql.DB
	Send func(ctx context.Context, evs []Event) error
	Now  func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Run checks once a minute until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil {
			slog.Warn("selftrack: tick", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// the people and sites that count: not the install's owners, not the sample, not ourselves
const realUsers = `u.is_instance_admin = 0 AND u.email NOT LIKE '%@example.com' AND u.email NOT LIKE '%@example.test'`
const realProjects = `json_extract(p.settings, '$.demo') IS NULL AND coalesce(json_extract(p.settings, '$.internal'), 0) = 0`

// owner: the first owner of a project's team, the person a site event is about
const owner = `(SELECT m.user_id FROM memberships m JOIN roles r ON r.id = m.role_id JOIN users u ON u.id = m.user_id
	WHERE m.organisation_id = p.organisation_id AND r.name = 'owner' AND ` + realUsers + ` ORDER BY m.created_at LIMIT 1)`

type fact struct {
	kind, ref string
	ev        Event
}

// Tick reads every kind of fact once and sends what is new.
func (s *Service) Tick(ctx context.Context) error {
	// the first run on an install: note what is already there, send nothing (a marker row says it ran)
	var baseline int
	s.DB.QueryRowContext(ctx, `SELECT count(*) = 0 FROM selftrack_seen WHERE kind = 'baseline'`).Scan(&baseline)
	var facts []fact
	add := func(kind, query string, make func(r *sql.Rows) (string, Event, error)) error {
		rows, err := s.DB.QueryContext(ctx, query)
		if err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
		defer rows.Close()
		for rows.Next() {
			ref, ev, err := make(rows)
			if err != nil {
				return err
			}
			if ev.Person != "u0" {
				facts = append(facts, fact{kind, ref, ev})
			}
		}
		return rows.Err()
	}
	at := func(s string) time.Time {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t, _ = time.Parse("2006-01-02 15:04:05", s)
		}
		return t
	}
	notSeen := func(kind, ref string) string {
		return fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM selftrack_seen x WHERE x.kind = '%s' AND x.ref = %s)`, kind, ref)
	}

	// signed up: an account whose email is confirmed, with how it first signed in
	if err := add("signup", `SELECT u.id, u.email_verified_at, coalesce((SELECT method FROM sessions WHERE user_id = u.id ORDER BY created_at LIMIT 1), '')
		FROM users u WHERE u.email_verified_at IS NOT NULL AND `+realUsers+` AND `+notSeen("signup", "CAST(u.id AS TEXT)"), func(r *sql.Rows) (string, Event, error) {
		var id int64
		var when, method string
		err := r.Scan(&id, &when, &method)
		return fmt.Sprint(id), Event{Name: "signup_completed", Person: fmt.Sprintf("u%d", id), At: at(when), Props: map[string]any{"method": method}}, err
	}); err != nil {
		return err
	}
	// a site added
	if err := add("site", `SELECT p.id, p.created_at, coalesce(`+owner+`, 0), CASE WHEN EXISTS (SELECT 1 FROM project_collectors c WHERE c.project_id = p.id) THEN 'cloudflare' ELSE 'script' END
		FROM projects p WHERE `+realProjects+` AND `+notSeen("site", "CAST(p.id AS TEXT)"), func(r *sql.Rows) (string, Event, error) {
		var id, uid int64
		var when, path string
		err := r.Scan(&id, &when, &uid, &path)
		return fmt.Sprint(id), Event{Name: "site_added", Person: fmt.Sprintf("u%d", uid), At: at(when), Props: map[string]any{"setup_path": path}}, err
	}); err != nil {
		return err
	}
	// installed: the site's first counted event (or first error), with minutes since its owner signed up
	if err := add("installed", `SELECT p.id, coalesce(`+owner+`, 0),
		coalesce(CAST((julianday('now') - julianday((SELECT email_verified_at FROM users WHERE id = `+owner+`))) * 1440 AS INTEGER), -1)
		FROM projects p WHERE `+realProjects+` AND (EXISTS (SELECT 1 FROM site_usage su WHERE su.project_id = p.id AND su.used > 0)
			OR EXISTS (SELECT 1 FROM ingest_counters ic WHERE ic.project_id = p.id AND ic.n > 0)) AND `+notSeen("installed", "CAST(p.id AS TEXT)"), func(r *sql.Rows) (string, Event, error) {
		var id, uid, mins int64
		err := r.Scan(&id, &uid, &mins)
		p := map[string]any{}
		if mins >= 0 {
			p["minutes_since_signup"] = mins
		}
		return fmt.Sprint(id), Event{Name: "first_event_received", Person: fmt.Sprintf("u%d", uid), At: s.now(), Props: p}, err
	}); err != nil {
		return err
	}
	// a teammate invited
	if err := add("invite", `SELECT hex(t.token_hash), coalesce(t.invited_by, 0) FROM auth_tokens t JOIN users u ON u.id = t.invited_by
		WHERE t.kind = 'invite' AND `+realUsers+` AND `+notSeen("invite", "hex(t.token_hash)"), func(r *sql.Rows) (string, Event, error) {
		var ref string
		var uid int64
		err := r.Scan(&ref, &uid)
		return ref, Event{Name: "teammate_invited", Person: fmt.Sprintf("u%d", uid), At: s.now()}, err
	}); err != nil {
		return err
	}
	// an alert channel connected (Slack, email, a webhook…)
	if err := add("channel", `SELECT c.id, c.kind, c.created_at, coalesce(`+owner+`, 0) FROM notify_channels c JOIN projects p ON p.id = c.project_id
		WHERE `+realProjects+` AND `+notSeen("channel", "c.id"), func(r *sql.Rows) (string, Event, error) {
		var id, kind, when string
		var uid int64
		err := r.Scan(&id, &kind, &when, &uid)
		return id, Event{Name: "alert_channel_connected", Person: fmt.Sprintf("u%d", uid), At: at(when), Props: map[string]any{"channel": kind}}, err
	}); err != nil {
		return err
	}
	// an app added under Links › App links, and its first Test my setup
	for _, f := range []struct{ kind, name, when string }{{"link_app", "link_app_added", "a.created_at"}, {"link_tested", "link_setup_tested", "a.tested_at"}} {
		name := f.name
		if err := add(f.kind, `SELECT a.id, `+f.when+`, coalesce(`+owner+`, 0) FROM link_apps a JOIN projects p ON p.id = a.project_id
			WHERE a.deleted_at IS NULL AND `+f.when+` IS NOT NULL AND `+realProjects+` AND `+notSeen(f.kind, "a.id"), func(r *sql.Rows) (string, Event, error) {
			var id, when string
			var uid int64
			err := r.Scan(&id, &when, &uid)
			return id, Event{Name: name, Person: fmt.Sprintf("u%d", uid), At: at(when), Props: map[string]any{}}, err
		}); err != nil {
			return err
		}
	}
	// went deeper: the first use of another product on a site
	for _, f := range []struct{ feature, exists string }{
		{"uptime", `SELECT 1 FROM monitors x WHERE x.project_id = p.id`},
		{"errors", `SELECT 1 FROM issues x WHERE x.project_id = p.id`},
		{"links", `SELECT 1 FROM links x WHERE x.project_id = p.id`},
		{"flags", `SELECT 1 FROM flags x WHERE x.project_id = p.id`},
	} {
		kind := "feature_" + f.feature
		feature := f.feature
		if err := add(kind, `SELECT p.id, coalesce(`+owner+`, 0) FROM projects p WHERE `+realProjects+` AND EXISTS (`+f.exists+`) AND `+notSeen(kind, "CAST(p.id AS TEXT)"), func(r *sql.Rows) (string, Event, error) {
			var id, uid int64
			err := r.Scan(&id, &uid)
			return fmt.Sprint(id), Event{Name: "feature_enabled", Person: fmt.Sprintf("u%d", uid), At: s.now(), Props: map[string]any{"feature": feature}}, err
		}); err != nil {
			return err
		}
	}

	if len(facts) == 0 && baseline == 0 {
		return nil
	}
	if baseline == 0 {
		var evs []Event
		for _, f := range facts {
			f.ev.ID = factID(f.kind, f.ref)
			evs = append(evs, f.ev)
		}
		if err := s.Send(ctx, evs); err != nil {
			return err // try again next minute; nothing marked
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := s.now().Format(time.RFC3339Nano)
	if baseline == 1 {
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO selftrack_seen (kind, ref, at) VALUES ('baseline', '1', ?)`, stamp)
	}
	for _, f := range facts {
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO selftrack_seen (kind, ref, at) VALUES (?, ?, ?)`, f.kind, f.ref, stamp)
	}
	return tx.Commit()
}

// factID is a UUID (version 8, name-based) from the fact's kind and ref: capture wants a UUID on
// every event, and the same fact always gets the same one
func factID(kind, ref string) string {
	h := sha256.Sum256([]byte("selftrack\x00" + kind + "\x00" + ref))
	h[6] = h[6]&0x0f | 0x80
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
