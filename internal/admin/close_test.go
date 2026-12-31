package admin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store"
)

// TestCloseAccount: leaving a shared team, the last owner refused, a stale sign-in and the operator
// refused, and a team of one removed with everything in it, here and in the event store.
func TestCloseAccount(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	db := e.api.Meta.DB()
	e.api.EventsDB = e.ev.DB()
	e.api.DataDir = t.TempDir()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := db.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}

	// user 4 has a team of their own (org 2, site 2) and is a member of Acme, where they made an insight
	must(`INSERT INTO users (id, email, name) VALUES (4, 'u4@example.test', 'User 4')`)
	tok := auth.Token(32)
	must(`INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (?, 4, 'passkey', ?, ?)`, auth.Sha(tok), now(), ts(time.Now().Add(24*time.Hour)))
	e.tok[4] = tok
	must(`INSERT INTO organisations (id, name, slug) VALUES (2, 'Solo', 'solo')`)
	must(`INSERT INTO projects (id, organisation_id, name) VALUES (2, 2, 'Solo site')`)
	must(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (4, 2, (SELECT id FROM roles WHERE organisation_id IS NULL AND name = 'owner'))`)
	must(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (4, 1, (SELECT id FROM roles WHERE organisation_id IS NULL AND name = 'member'))`)
	must(`INSERT INTO insights (project_id, name, query_spec, created_by) VALUES (1, 'Kept', '{}', 4)`)
	must(`INSERT INTO insights (project_id, name, query_spec, created_by) VALUES (2, 'Gone', '{}', 4)`)
	must(`INSERT INTO dashboards (project_id, name) VALUES (2, 'Gone too')`)
	if code, out := e.do("POST", "/api/projects/2/keys", 4, "", map[string]any{"name": "web"}); code != 200 && code != 201 {
		t.Fatalf("write key: %d %v", code, out)
	}
	ev := func(id string, pid int64) {
		at := time.Now().Add(-time.Hour)
		if _, err := e.ev.Append(ctx, "b"+id, store.Scope{ProjectID: pid, Environment: "production"}, []store.Event{{ID: id, Event: "$pageview", Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(),
			DeviceID: "d1", TsStatus: "ok", TrackingMode: "consent_free", AccountIDs: map[string]string{}, Properties: map[string]any{}}}); err != nil {
			t.Fatal(err)
		}
	}
	ev("00000000-0000-0000-0000-0000000000a1", 1)
	ev("00000000-0000-0000-0000-0000000000a2", 2)
	maps := filepath.Join(e.api.DataDir, "blobs", "sourcemaps", "2")
	os.MkdirAll(maps, 0o755)
	os.WriteFile(filepath.Join(maps, "x.map"), []byte("{}"), 0o644)

	// what would happen: Solo goes, Acme is left
	code, out := e.do("GET", "/api/auth/me/close", 4, "", nil)
	if code != 200 || out["fresh"] != true {
		t.Fatalf("info: %d %v", code, out)
	}
	outcome := map[string]string{}
	for _, x := range out["teams"].([]any) {
		m := x.(map[string]any)
		outcome[m["name"].(string)] = m["outcome"].(string)
	}
	if outcome["Solo"] != "delete" || outcome["Acme"] != "leave" {
		t.Fatalf("outcomes: %v", outcome)
	}

	// the only owner of a team with others is refused, and so is a wrong email
	if code, out := e.do("POST", "/api/auth/me/close", 1, "", map[string]any{"email": "u1@example.test"}); code != 409 || out["code"] != "last_owner" {
		t.Fatalf("last owner: %d %v", code, out)
	}
	if code, out := e.do("POST", "/api/auth/me/close", 4, "", map[string]any{"email": "someone@example.test"}); code != 400 || out["code"] != "wrong_email" {
		t.Fatalf("wrong email: %d %v", code, out)
	}
	// an old sign-in must sign in again
	must(`UPDATE sessions SET created_at = ? WHERE user_id = 3`, ts(time.Now().Add(-time.Hour)))
	if code, out := e.do("POST", "/api/auth/me/close", 3, "", map[string]any{"email": "u3@example.test"}); code != 403 || out["code"] != "sign_in_again" {
		t.Fatalf("stale: %d %v", code, out)
	}
	// the operator can't delete their account here
	must(`UPDATE users SET is_instance_admin = 1 WHERE id = 2`)
	if code, out := e.do("POST", "/api/auth/me/close", 2, "", map[string]any{"email": "u2@example.test"}); code != 409 || out["code"] != "operator" {
		t.Fatalf("operator: %d %v", code, out)
	}

	// user 4 goes
	code, out = e.do("POST", "/api/auth/me/close", 4, "", map[string]any{"email": " U4@example.test "})
	if code != 200 || out["teams_deleted"] != float64(1) || out["sites_deleted"] != float64(1) {
		t.Fatalf("close: %d %v", code, out)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM users WHERE id = 4`:                                  0,
		`SELECT count(*) FROM sessions WHERE user_id = 4`:                          0,
		`SELECT count(*) FROM memberships WHERE user_id = 4`:                       0,
		`SELECT count(*) FROM organisations WHERE id = 2`:                          0,
		`SELECT count(*) FROM projects WHERE id = 2`:                               0,
		`SELECT count(*) FROM insights WHERE project_id = 2`:                       0,
		`SELECT count(*) FROM dashboards WHERE project_id = 2`:                     0,
		`SELECT count(*) FROM insights WHERE name = 'Kept' AND created_by IS NULL`: 1,
		`SELECT count(*) FROM organisations WHERE id = 1`:                          1,
		`SELECT count(*) FROM memberships WHERE organisation_id = 1`:               3,
		`SELECT count(*) FROM purge_queue WHERE project_id = 2`:                    1,
	} {
		if n := count(q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
	// signed out: the old cookie no longer works
	if code, _ := e.do("GET", "/api/auth/sessions", 4, "", nil); code != 401 {
		t.Fatalf("still signed in: %d", code)
	}

	// the purge: site 2's events and files go, site 1's stay; a second pass a day later finishes it
	evCount := func(pid int64) int {
		var n int
		e.ev.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = $1`, pid).Scan(&n)
		return n
	}
	deadline := time.Now().Add(5 * time.Second)
	for count(`SELECT passes FROM purge_queue WHERE project_id = 2`) < 1 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := count(`SELECT passes FROM purge_queue WHERE project_id = 2`); n != 1 {
		t.Fatalf("first pass: passes %d", n)
	}
	if evCount(2) != 0 || evCount(1) != 1 {
		t.Fatalf("events after purge: site 2 %d, site 1 %d", evCount(2), evCount(1))
	}
	if _, err := os.Stat(maps); !os.IsNotExist(err) {
		t.Fatalf("source maps left: %v", err)
	}
	ev("00000000-0000-0000-0000-0000000000a3", 2) // arrived late
	must(`UPDATE purge_queue SET next_at = ? WHERE project_id = 2`, ts(time.Now().Add(-time.Minute)))
	e.api.purgeDue(ctx)
	if evCount(2) != 0 || count(`SELECT count(*) FROM purge_queue WHERE project_id = 2 AND done_at IS NOT NULL AND passes = 2`) != 1 {
		t.Fatalf("second pass: events %d, queue %v", evCount(2), fmt.Sprint(count(`SELECT passes FROM purge_queue WHERE project_id = 2`)))
	}

	// the next site never gets a removed site's number, however it is added
	if _, err := e.api.db().Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (2, 1, 'Reused')`); err == nil {
		t.Fatal("a removed site's number was given out again")
	}
	if _, err := e.api.db().Exec(`INSERT INTO projects (organisation_id, name) VALUES (1, 'Reused')`); err == nil && count(`SELECT count(*) FROM projects WHERE id = 2`) != 0 {
		t.Fatal("SQLite gave the number out again")
	}
	must(`DELETE FROM projects WHERE name = 'Reused'`)
	must(`INSERT INTO projects (id, organisation_id, name) VALUES (` + store.NextSite + `, 1, 'Next')`)
	if n := count(`SELECT id FROM projects WHERE name = 'Next'`); n != 3 {
		t.Fatalf("the next site is number %d, want 3", n)
	}
	// and even with its number in the queue, a site that is here keeps its data
	ev("00000000-0000-0000-0000-0000000000a4", 3)
	must(`INSERT INTO purge_queue (project_id, organisation_id, queued_at, next_at) VALUES (3, 1, ?, ?)`, now(), ts(time.Now().Add(-time.Minute)))
	e.api.purgeDue(ctx)
	if evCount(3) != 1 || count(`SELECT count(*) FROM purge_queue WHERE project_id = 3 AND done_at IS NOT NULL AND error <> ''`) != 1 {
		t.Fatalf("a live site was cleared: %d events left", evCount(3))
	}
}
