package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* ─────────────────────────────────────────────────────────
 * platform internal-project: Clearlook on Clearlook (admin spec AD-0)
 *
 *   what      the project "Clearlook (internal)" in the owner's team,
 *             for clearlook.dev, the docs, the status page and the app
 *   goals     one per funnel step (Visited, Started sign-up, Signed up,
 *             Added a site, Installed, Went deeper, Upgraded), and the
 *             funnel "Visit to paid" through them
 *   filter    a "team" shield: visits from where the team signs in
 *             are left out, so we never mistake ourselves for growth
 *   key       a write key, written only to --out (mode 600); run it
 *             again and it keeps what exists, adding only what is
 *             missing (a new key only with --new-key)
 * ───────────────────────────────────────────────────────── */

const internalName = "Clearlook (internal)"

// the funnel from first visit to paid upgrade; event names match what the app sends
var internalGoals = []struct{ id, name, kind, match string }{
	{"visited", "Visited the site", "path", "/*"},
	{"signup_started", "Started sign-up", "event", "signup_started"},
	{"signup_completed", "Signed up", "event", "signup_completed"},
	{"site_added", "Added a site", "event", "site_added"},
	{"first_event_received", "Installed", "event", "first_event_received"},
	{"feature_enabled", "Went deeper", "event", "feature_enabled"},
	{"link_app_added", "Added an app to links", "event", "link_app_added"},
	{"link_setup_tested", "Ran Test my setup", "event", "link_setup_tested"},
	{"upgrade_completed", "Upgraded", "event", "upgrade_completed"},
}

func internalProject(args []string) error {
	owner, out, newKey := "", "", false
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--owner" && i+1 < len(args):
			owner, i = args[i+1], i+1
		case strings.HasPrefix(a, "--owner="):
			owner = strings.TrimPrefix(a, "--owner=")
		case a == "--out" && i+1 < len(args):
			out, i = args[i+1], i+1
		case strings.HasPrefix(a, "--out="):
			out = strings.TrimPrefix(a, "--out=")
		case a == "--new-key":
			newKey = true
		default:
			rest = append(rest, a)
		}
	}
	if owner == "" || out == "" {
		return fmt.Errorf("say whose team it goes in and where the key goes: --owner you@example.com --out /path/to/file")
	}
	o, err := flags("internal-project", rest)
	if err != nil {
		return err
	}
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, o.dataDir)
	if err != nil {
		return err
	}
	defer meta.Close()
	tx, err := meta.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var uid, oid int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, owner).Scan(&uid); err != nil {
		return fmt.Errorf("no account for %s", owner)
	}
	if err := tx.QueryRowContext(ctx, `SELECT m.organisation_id FROM memberships m JOIN roles r ON r.id = m.role_id
		WHERE m.user_id = ? AND r.name = 'owner' ORDER BY m.organisation_id LIMIT 1`, uid).Scan(&oid); err != nil {
		return fmt.Errorf("%s owns no team", owner)
	}

	// the project, once
	var pid int64
	made := false
	switch err := tx.QueryRowContext(ctx, `SELECT id FROM projects WHERE organisation_id = ? AND name = ?`, oid, internalName).Scan(&pid); err {
	case nil:
	case sql.ErrNoRows:
		res, err := tx.ExecContext(ctx, `INSERT INTO projects (id, organisation_id, name, timezone, settings) VALUES (`+store.NextSite+`, ?, ?, 'Africa/Lagos', json_object('site_url', 'https://clearlook.dev', 'internal', 1))`, oid, internalName)
		if err != nil {
			return err
		}
		pid, _ = res.LastInsertId()
		for _, env := range []string{"production", "staging", "development"} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO environments (project_id, name) VALUES (?, ?)`, pid, env); err != nil {
				return err
			}
		}
		made = true
	default:
		return err
	}

	// goals and the funnel, adding only what is missing
	var ids []string
	for _, g := range internalGoals {
		id := fmt.Sprintf("gol_cl%d_%s", pid, g.id)
		ids = append(ids, id)
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO web_goals (id, project_id, name, kind, match, created_by) VALUES (?, ?, ?, ?, ?, ?)`, id, pid, g.name, g.kind, g.match, uid); err != nil {
			return err
		}
	}
	goalIDs, _ := json.Marshal(ids)
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO web_funnels (id, project_id, name, goal_ids, created_by) VALUES (?, ?, 'Visit to paid', ?, ?)`, fmt.Sprintf("fun_cl%d", pid), pid, string(goalIDs), uid); err != nil {
		return err
	}

	// our own visits left out
	var shield int
	tx.QueryRowContext(ctx, `SELECT count(*) FROM shields WHERE project_id = ? AND kind = 'team'`, pid).Scan(&shield)
	if shield == 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO shields (project_id, kind, name, items, created_by, created_at) VALUES (?, 'team', 'Our own team', '', ?, ?)`, pid, uid, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}

	// a write key, when there is none yet (or a fresh one when asked)
	var live int
	tx.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE project_id = ? AND kind = 'write' AND name = 'Clearlook sites' AND revoked_at IS NULL`, pid).Scan(&live)
	key := ""
	if live == 0 || newKey {
		if newKey {
			tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE project_id = ? AND kind = 'write' AND name = 'Clearlook sites' AND revoked_at IS NULL`, pid)
		}
		key = auth.NewWriteKey()
		if _, err := tx.ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, created_by, name) VALUES (?, ?, 'write', ?, ?, ?, 'Clearlook sites')`, pid, oid, key[:12], auth.Sha(key), uid); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if key != "" {
		if err := os.WriteFile(out, []byte(fmt.Sprintf("project=%d\nkey=%s\n", pid, key)), 0o600); err != nil {
			return err
		}
	}
	fmt.Printf("%s is project %d in team %d (%s). Goals, the Visit to paid funnel and the team shield are in place.\n", internalName, pid, oid, map[bool]string{true: "new", false: "already there"}[made])
	if key != "" {
		fmt.Printf("The write key is in %s (not printed).\n", out)
	} else {
		fmt.Println("It already has a write key; --new-key replaces it.")
	}
	return nil
}
