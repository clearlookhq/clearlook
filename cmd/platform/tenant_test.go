package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* ─────────────────────────────────────────────────────────
 * NO TEAM EVER SEES ANOTHER'S DATA (security PRD 4.4, B4)
 *   setup    a real server on a free port; team A (one empty site) and
 *            team B (a site, plus the full sample project); every named
 *            thing of B's renamed to include a marker
 *   layer 1  every route that takes a project or team id, called as A
 *            with B's ids, by every method: never 2xx, never B's marker
 *   layer 2  every route with a child id, called as A with A's project
 *            and B's child ids: never B's marker
 *   writes   B's rows in every project table are counted before and
 *            after: nothing of B's changed or went missing
 *   routes   read from the source (routes_test.go), so new routes are
 *            covered without anyone adding them here
 * ───────────────────────────────────────────────────────── */

const marker = "BRAVOSECRET"

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

// seg → table: which table a child id after this path segment comes from
var childTable = map[string]string{
	"insights": "insights", "dashboards": "dashboards", "monitors": "monitors", "links": "links", "alerts": "alerts",
	"cohorts": "cohorts", "issues": "issues", "errors": "issues", "status-pages": "status_pages", "channels": "notify_channels",
	"keys": "api_keys", "goals": "web_goals", "web-funnels": "web_funnels", "shares": "web_shares", "shields": "shields",
	"sql": "sql_queries", "collections": "replay_collections", "subscriptions": "subscriptions", "maintenance": "maintenance_windows",
	"alert-rules": "alert_rules", "destinations": "export_destinations", "releases": "releases", "environments": "environments",
}

func TestCrossTenant(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	ctx := context.Background()
	dir := t.TempDir()
	port := freePort(t)
	base := "http://127.0.0.1:" + port
	t.Setenv("PLATFORM_RATE_LIMITS", "off")
	t.Setenv("PLATFORM_SAMPLE", "on")

	// two teams, each with an owner and a site
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	var owner int64
	db.QueryRow(`SELECT id FROM roles WHERE name = 'owner' AND organisation_id IS NULL`).Scan(&owner)
	mk := func(tag, email string) (org, project int64) {
		r, err := db.Exec(`INSERT INTO organisations (name, slug) VALUES (?, ?)`, "Team "+tag, strings.ToLower(strings.Fields(tag)[0]))
		if err != nil {
			t.Fatal(err)
		}
		org, _ = r.LastInsertId()
		r, _ = db.Exec(`INSERT INTO users (email, password_hash, email_verified_at) VALUES (?, ?, ?)`, email, auth.HashPassword("a long enough password"), time.Now().UTC().Format(time.RFC3339))
		uid, _ := r.LastInsertId()
		db.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, ?, ?)`, uid, org, owner)
		r, _ = db.Exec(`INSERT INTO projects (organisation_id, name) VALUES (?, ?)`, org, "Site "+tag)
		project, _ = r.LastInsertId()
		return
	}
	orgA, projA := mk("Alpha", "a@example.com")
	orgB, _ := mk("Bravo "+marker, "b@example.com")
	meta.Close()

	go serve([]string{"--dev", "--data-dir", dir, "--addr", "127.0.0.1:" + port, "--base-url", base})
	for i := 0; ; i++ {
		if r, err := http.Get(base + "/healthz"); err == nil && r.StatusCode == 200 {
			break
		}
		if i > 100 {
			t.Fatal("the server did not start")
		}
		time.Sleep(200 * time.Millisecond)
	}
	client := func(email string) *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := c.Post(base+"/api/auth/login", "application/json", strings.NewReader(`{"email":"`+email+`","password":"a long enough password"}`))
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("sign in %s: %v %v", email, err, r)
		}
		return c
	}
	a, b := client("a@example.com"), client("b@example.com")
	meta, _, _ = tiny.OpenMeta(ctx, dir)
	defer meta.Close()
	db = meta.DB()
	db.Exec(`UPDATE sessions SET mfa = 1`) // both owners passed a second step, so the gate stays out of the way

	// B gets the full sample project, then every named thing of B's carries the marker
	if r, err := b.Post(fmt.Sprintf("%s/api/orgs/%d/demo", base, orgB), "application/json", strings.NewReader(`{}`)); err != nil || r.StatusCode >= 300 {
		t.Fatalf("sample project: %v %v", err, r)
	}
	for i := 0; ; i++ {
		r, _ := b.Get(fmt.Sprintf("%s/api/orgs/%d/demo", base, orgB))
		var st struct{ Status string }
		json.NewDecoder(r.Body).Decode(&st)
		r.Body.Close()
		if st.Status == "ready" {
			break
		}
		if i > 600 { // a busy CI machine running other whole-server tests needs up to ~5 minutes
			t.Fatal("the sample project did not fill")
		}
		time.Sleep(time.Second)
	}
	var bProjects []int64
	rows, _ := db.Query(`SELECT id FROM projects WHERE organisation_id = ?`, orgB)
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		bProjects = append(bProjects, id)
	}
	rows.Close()
	inB := strings.Trim(strings.Replace(fmt.Sprint(bProjects), " ", ",", -1), "[]")
	tables := map[string]bool{}
	rows, _ = db.Query(`SELECT m.name FROM sqlite_master m WHERE m.type = 'table' AND EXISTS (SELECT 1 FROM pragma_table_info(m.name) WHERE name = 'project_id')`)
	for rows.Next() {
		var n string
		rows.Scan(&n)
		tables[n] = true
	}
	rows.Close()
	for tbl := range tables {
		for _, col := range []string{"name", "title"} {
			db.Exec(fmt.Sprintf(`UPDATE %s SET %s = %s || ' %s' WHERE project_id IN (%s) AND %s IS NOT NULL`, tbl, col, col, marker, inB, col))
		}
	}
	db.Exec(fmt.Sprintf(`UPDATE projects SET name = name || ' %s' WHERE id IN (%s)`, marker, inB))
	var uidB int64
	db.QueryRow(`SELECT id FROM users WHERE email = 'b@example.com'`).Scan(&uidB)
	db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', ?, 'pat_x', randomblob(32), '[]', ?)`, orgB, "Key "+marker, uidB)
	db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'service', ?, 'svc_x', randomblob(32), '[]', ?)`, orgB, "Service "+marker, uidB)
	db.Exec(`INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, device) VALUES (?, 'https://push.example/b', 'p', 'a', ?)`, uidB, "Phone "+marker)
	db.Exec(`INSERT INTO passkeys (user_id, user_handle, credential_id, credential, name) VALUES (?, randomblob(16), randomblob(16), '{}', ?)`, uidB, "Passkey "+marker)
	const cardB = "B7KX2QM8H"
	if _, err := db.Exec(`INSERT INTO share_cards (id, code, project_id, type, snapshot_json, options_json, template_version, created_at) VALUES ('crd_b', ?, ?, 'weekly', ?, '{}', '1', '2026-12-01T00:00:00Z')`,
		cardB, bProjects[0], `{"site":"`+marker+`","type":"weekly"}`); err != nil {
		t.Fatal(err)
	}
	const photoB = "pho_b7kx2qm8hb7kx2qm"
	if _, err := db.Exec(`INSERT INTO share_photos (id, project_id, jpeg, lum, created_at) VALUES (?, ?, CAST(? AS BLOB), 0.5, '2026-12-01T00:00:00Z')`, photoB, bProjects[0], marker); err != nil {
		t.Fatal(err)
	}
	db.Exec(`INSERT INTO share_milestones (project_id, metric, value, found_at) VALUES (?, 'visitors', 1000, ?)`, bProjects[0], time.Now().UTC().Format(time.RFC3339))
	// a fingerprint of every row of B's: a cross-team edit or soft delete shows, not only a delete
	print := func(q string) string {
		rows, err := db.Query(q)
		if err != nil {
			return "error: " + err.Error()
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		var b strings.Builder
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			rows.Scan(ptrs...)
			for i, c := range cols {
				if c == "last_seen_at" {
					continue
				}
				fmt.Fprintf(&b, "%v|", vals[i])
			}
			b.WriteByte('\n')
		}
		return b.String()
	}
	count := func() map[string]string {
		out := map[string]string{}
		for tbl := range tables {
			out[tbl] = print(fmt.Sprintf(`SELECT * FROM %s WHERE project_id IN (%s) ORDER BY rowid`, tbl, inB))
		}
		out["organisations"] = print(fmt.Sprintf(`SELECT * FROM organisations WHERE id = %d`, orgB))
		out["memberships"] = print(fmt.Sprintf(`SELECT * FROM memberships WHERE organisation_id = %d`, orgB))
		out["users"] = print(fmt.Sprintf(`SELECT id, email, password_hash, is_instance_admin, totp_on_at FROM users WHERE id = %d`, uidB))
		out["api_keys (team)"] = print(fmt.Sprintf(`SELECT * FROM api_keys WHERE organisation_id = %d OR created_by = %d ORDER BY id`, orgB, uidB))
		out["push_subscriptions"] = print(fmt.Sprintf(`SELECT * FROM push_subscriptions WHERE user_id = %d`, uidB))
		out["passkeys"] = print(fmt.Sprintf(`SELECT id, user_id, name FROM passkeys WHERE user_id = %d`, uidB))
		out["sessions"] = print(fmt.Sprintf(`SELECT id, revoked_at FROM sessions WHERE user_id = %d`, uidB))
		return out
	}
	// B's own setup batches finish processing first (the worker stamps processed_at), so a change
	// below can only come from A's calls
	// (and stay finished: the same count twice, 2 s apart, with nothing pending)
	settled := false
	for i, last := 0, -1; i < 240 && !settled; i++ {
		var pending, all int
		db.QueryRow(fmt.Sprintf(`SELECT count(*) FILTER (WHERE processed_at IS NULL), count(*) FROM batch_log_index WHERE project_id IN (%s)`, inB)).Scan(&pending, &all)
		settled = pending == 0 && all == last
		last = all
		if !settled {
			time.Sleep(2 * time.Second)
		}
	}
	if !settled {
		t.Fatal("team B's own batches never finished processing, so the check could not start")
	}
	before := count()
	for _, k := range []string{"dashboards", "insights", "monitors", "links", "api_keys (team)", "push_subscriptions", "passkeys", "sessions"} {
		if strings.TrimSpace(before[k]) == "" {
			t.Fatalf("team B has no %s, so the check would prove nothing", k)
		}
	}
	own := map[string]string{
		"keys":     fmt.Sprintf(`SELECT id FROM api_keys WHERE created_by = %d ORDER BY id LIMIT 1`, uidB),
		"devices":  fmt.Sprintf(`SELECT id FROM push_subscriptions WHERE user_id = %d LIMIT 1`, uidB),
		"passkeys": fmt.Sprintf(`SELECT id FROM passkeys WHERE user_id = %d LIMIT 1`, uidB),
		"members":  fmt.Sprintf(`SELECT %d`, uidB),
	}
	childOf := func(seg string) string {
		if seg == "share-cards" { // known by a code, not a number
			return cardB
		}
		if seg == "share-photos" {
			return photoB
		}
		if q, ok := own[seg]; ok {
			var id int64
			if db.QueryRow(q).Scan(&id) == nil {
				return fmt.Sprint(id)
			}
		}
		if tbl, ok := childTable[seg]; ok && tables[tbl] {
			var id int64
			if db.QueryRow(fmt.Sprintf(`SELECT id FROM %s WHERE project_id IN (%s) ORDER BY id LIMIT 1`, tbl, inB)).Scan(&id) == nil {
				return fmt.Sprint(id)
			}
		}
		return "999999"
	}

	ph := regexp.MustCompile(`\{([a-z_]+)(\.\.\.)?\}`)
	fill := func(pattern string, project, org int64) string {
		parts := strings.Split(pattern, "/")
		for i, p := range parts {
			m := ph.FindStringSubmatch(p)
			if m == nil {
				continue
			}
			isProject := (m[1] == "id" || m[1] == "pid") && i == 3 && parts[1] == "api" && parts[2] == "projects"
			switch {
			case isProject:
				parts[i] = fmt.Sprint(project)
			case m[1] == "oid":
				parts[i] = fmt.Sprint(org)
			default:
				prev := ""
				if i > 0 {
					prev = parts[i-1]
				}
				parts[i] = childOf(prev)
			}
		}
		return strings.Join(parts, "/")
	}
	call := func(c *http.Client, method, path string) (int, string) {
		var body io.Reader
		if method != "GET" && method != "DELETE" {
			body = strings.NewReader(`{}`)
		}
		req, _ := http.NewRequest(method, base+path, body)
		req.Header.Set("Content-Type", "application/json")
		r, err := c.Do(req)
		if err != nil {
			return 0, ""
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		return r.StatusCode, string(b)
	}

	routes := routesFromSource(t)
	checked := 0
	for _, rt := range routes {
		method, pattern, _ := strings.Cut(rt, " ")
		if !strings.HasPrefix(pattern, "/api/") {
			continue
		}
		hasProject := strings.HasPrefix(pattern, "/api/projects/{id}") || strings.HasPrefix(pattern, "/api/projects/{pid}")
		hasOrg := strings.Contains(pattern, "{oid}")
		// layer 1: as A, B's project or team
		// routes keyed by the caller's own things (their phones, keys, sessions): B's ids must not work either
		hasOwn := !hasProject && !hasOrg && len(ph.FindAllString(pattern, -1)) > 0 && !strings.Contains(pattern, "{token}")
		if hasOwn {
			path := fill(pattern, 0, 0)
			code, out := call(a, method, path)
			checked++
			if code >= 200 && code < 300 && method != "GET" {
				t.Errorf("LEAK? %s %s answered %d for an id that isn't theirs", method, path, code)
			}
			if strings.Contains(out, marker) {
				t.Errorf("LEAK: %s %s returned another team's data", method, path)
			}
		}
		if hasProject || hasOrg {
			for _, pb := range bProjects {
				path := fill(pattern, pb, orgB)
				code, out := call(a, method, path)
				checked++
				if code >= 200 && code < 300 {
					t.Errorf("LEAK? %s %s answered %d for another team's id", method, path, code)
				}
				if strings.Contains(out, marker) {
					t.Errorf("LEAK: %s %s returned another team's data", method, path)
				}
			}
		}
		// layer 2: as A, A's own project with B's child ids
		if hasProject && len(ph.FindAllString(pattern, -1)) > 1 {
			path := fill(pattern, projA, orgA)
			code, out := call(a, method, path)
			checked++
			if strings.Contains(out, marker) {
				t.Errorf("LEAK: %s %s (%d) returned another team's data through a child id", method, path, code)
			}
		}
	}
	after := count()
	for tbl, n := range before {
		if after[tbl] != n {
			{ // say which rows, so a failure explains itself
				bl, al := strings.Split(n, "\n"), strings.Split(after[tbl], "\n")
				seen := map[string]bool{}
				for _, l := range bl {
					seen[l] = true
				}
				for _, l := range al {
					if !seen[l] {
						t.Logf("%s: new or changed row: %.400s", tbl, l)
					}
				}
				t.Logf("%s: %d rows before, %d after", tbl, len(bl), len(al))
			}
			t.Errorf("another team's %s changed", tbl)
		}
	}
	if checked < 200 {
		t.Fatalf("only %d calls made; the route list looks short", checked)
	}
	t.Logf("%d calls across %d routes, %d of team B's tables watched", checked, len(routes), len(tables))
	_ = os.Getenv
}
