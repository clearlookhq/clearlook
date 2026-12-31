package admin

/* ─────────────────────────────────────────────────────────
 * DELETE YOUR ACCOUNT (Settings › Account; privacy policy "Retention and deletion")
 *   GET  /api/auth/me/close   what would happen to each of your teams, and whether you may go now
 *   POST /api/auth/me/close   {email}: do it
 *
 *   each team   you are its only member      the team goes, with every site and everything in them
 *               others stay, you're an owner  needs another owner first (refused, team named)
 *                 and nobody else is
 *               others stay                   you leave it; what you made in it stays, without your name
 *   you         sessions, passkeys, keys, sign-ins and memberships go; where a row names you and can
 *               live without you (created_by), the name is cleared; then the user row goes
 *   safety      a session signed in within the last 15 minutes, and your email typed again; the person
 *               who runs the server can't delete their account here
 *   outside     events, recordings and source maps of removed sites leave through purge_queue: now,
 *               and again a day later for anything that arrived in between
 *   kept        the audit log (append-only) keeps the action with your user number, no email
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/calm"
)

// closeFresh: how recent the sign-in must be to delete the account
const closeFresh = 15 * time.Minute

type closeTeam struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Outcome string `json:"outcome"` // delete | leave | blocked
	Sites   int    `json:"sites"`
	Others  int    `json:"others"`
}

func (a *API) closeTeams(ctx context.Context, uid int64) ([]closeTeam, error) {
	rows, err := a.db().QueryContext(ctx, `SELECT o.id, o.name, r.name,
		(SELECT count(*) FROM memberships x WHERE x.organisation_id = o.id AND x.user_id <> ?1),
		(SELECT count(*) FROM memberships x JOIN roles xr ON xr.id = x.role_id WHERE x.organisation_id = o.id AND x.user_id <> ?1 AND xr.name = 'owner'),
		(SELECT count(*) FROM projects p WHERE p.organisation_id = o.id)
		FROM memberships m JOIN organisations o ON o.id = m.organisation_id JOIN roles r ON r.id = m.role_id
		WHERE m.user_id = ?1 ORDER BY o.name`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []closeTeam{}
	for rows.Next() {
		var t closeTeam
		var role string
		var owners int
		if err := rows.Scan(&t.ID, &t.Name, &role, &t.Others, &owners, &t.Sites); err != nil {
			return nil, err
		}
		switch {
		case t.Others == 0:
			t.Outcome = "delete"
		case role == "owner" && owners == 0:
			t.Outcome = "blocked"
		default:
			t.Outcome = "leave"
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// freshSession: the request's session was made within closeFresh (a key never counts)
func (a *API) freshSession(ctx context.Context, who *auth.Who) bool {
	if len(who.SessionID) == 0 {
		return false
	}
	var created string
	if a.db().QueryRowContext(ctx, `SELECT created_at FROM sessions WHERE id = ? AND revoked_at IS NULL`, who.SessionID).Scan(&created) != nil {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		t, err = time.Parse("2006-01-02T15:04:05.000Z", created)
	}
	return err == nil && time.Since(t) <= closeFresh
}

func (a *API) closeInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.who(r)
	if who.UserID == 0 {
		send(w, 400, bad("not_a_person", "Service keys have no account."))
		return
	}
	teams, err := a.closeTeams(ctx, who.UserID)
	if err != nil {
		send(w, 500, bad("internal", "Your teams could not be read."))
		return
	}
	send(w, 200, map[string]any{"teams": teams, "fresh": a.freshSession(ctx, who), "operator": who.Admin})
}

func (a *API) closeAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.who(r)
	if who.UserID == 0 || len(who.SessionID) == 0 {
		send(w, 400, bad("not_a_person", "Sign in on the web to delete your account."))
		return
	}
	var b struct {
		Email string `json:"email"`
	}
	read(r, &b)
	var email string
	var operator bool
	if a.db().QueryRowContext(ctx, `SELECT email, is_instance_admin FROM users WHERE id = ?`, who.UserID).Scan(&email, &operator) != nil {
		send(w, 404, bad("not_found", "That account does not exist."))
		return
	}
	if operator {
		send(w, 409, bad("operator", "You run this server, so your account can't be deleted here. Hand the server to someone else first."))
		return
	}
	if !strings.EqualFold(strings.TrimSpace(b.Email), email) {
		send(w, 400, bad("wrong_email", "Type the email address you sign in with.", "email"))
		return
	}
	if !a.freshSession(ctx, who) {
		send(w, 403, bad("sign_in_again", "For your safety, sign in again, then delete your account within 15 minutes."))
		return
	}
	teams, err := a.closeTeams(ctx, who.UserID)
	if err != nil {
		send(w, 500, bad("internal", "Your teams could not be read."))
		return
	}
	var blocked []string
	for _, t := range teams {
		if t.Outcome == "blocked" {
			blocked = append(blocked, t.Name)
		}
	}
	if len(blocked) > 0 {
		send(w, 409, bad("last_owner", "Make someone else an owner of "+strings.Join(blocked, ", ")+" first, or remove its other members."))
		return
	}
	gone, sites, err := a.closeNow(ctx, who.UserID, teams)
	if err != nil {
		slog.Error("account close", "user_id", who.UserID, "err", err)
		send(w, 500, bad("internal", "Your account could not be deleted. Nothing was changed. Try again, or email privacy@clearlook.dev."))
		return
	}
	audit("account_deleted", "user_id", who.UserID, "teams_deleted", gone, "sites_deleted", sites)
	http.SetCookie(w, &http.Cookie{Name: auth.Cookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	go a.purgeDue(context.WithoutCancel(ctx))
	send(w, 200, map[string]any{"ok": true, "teams_deleted": gone, "sites_deleted": sites})
}

// closeNow removes the account in one transaction: teams it alone belongs to, its other memberships,
// and every row about the person. It returns how many teams and sites went.
func (a *API) closeNow(ctx context.Context, uid int64, teams []closeTeam) (int, int, error) {
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	g, err := loadGraph(ctx, tx)
	if err != nil {
		return 0, 0, err
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	var zips []string
	gone, sites := 0, 0
	for _, t := range teams {
		if t.Outcome != "delete" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM memberships WHERE user_id = ? AND organisation_id = ?`, uid, t.ID); err != nil {
				return 0, 0, err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO purge_queue (project_id, organisation_id, queued_at, next_at) SELECT id, organisation_id, ?, ? FROM projects WHERE organisation_id = ?`, at, at, t.ID); err != nil {
			return 0, 0, err
		}
		if rows, err := tx.QueryContext(ctx, `SELECT id FROM data_exports WHERE organisation_id = ?`, t.ID); err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					zips = append(zips, filepath.Join(a.exportsDir(), id+".zip"))
				}
			}
			rows.Close()
		}
		if err := g.purge(ctx, tx, "organisations", "id = ?", []any{t.ID}, 0); err != nil {
			return 0, 0, fmt.Errorf("team %d: %w", t.ID, err)
		}
		gone++
		sites += t.Sites
	}
	if err := g.forget(ctx, tx, "users", uid); err != nil {
		return 0, 0, fmt.Errorf("user: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	for _, z := range zips {
		os.Remove(z)
	}
	return gone, sites, nil
}

/* ── the purge: what lives outside this database ── */

// RunPurge works through purge_queue every 10 minutes.
func (a *API) RunPurge(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		a.purgeDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *API) purgeDue(ctx context.Context) {
	now := time.Now().UTC()
	rows, err := a.db().QueryContext(ctx, `SELECT project_id, passes FROM purge_queue WHERE done_at IS NULL AND next_at <= ? ORDER BY next_at LIMIT 50`, now.Format(time.RFC3339Nano))
	if err != nil {
		return
	}
	type job struct{ pid, passes int64 }
	var jobs []job
	for rows.Next() {
		var j job
		if rows.Scan(&j.pid, &j.passes) == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	start := time.Now()
	for _, j := range jobs {
		// one site at a time, after people, at about half a core
		calm.Yield(ctx, 5*time.Second)
		t0 := time.Now()
		// a site with this number is here: whatever put it in the queue, its data is not ours to clear
		var here int
		if err := a.db().QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE id = ?`, j.pid).Scan(&here); err != nil {
			continue
		}
		if here > 0 {
			slog.Error("purge: a live site has this number, nothing was removed", "project_id", j.pid)
			a.db().ExecContext(ctx, `UPDATE purge_queue SET error = 'a live site has this number', done_at = ? WHERE project_id = ?`, now.Format(time.RFC3339Nano), j.pid)
			continue
		}
		err := a.purgeProject(ctx, j.pid)
		calm.Pace(ctx, t0)
		next := now.Add(24 * time.Hour).Format(time.RFC3339Nano)
		if err != nil {
			slog.Warn("purge", "project_id", j.pid, "err", err)
			a.db().ExecContext(ctx, `UPDATE purge_queue SET error = ?, next_at = ? WHERE project_id = ?`, err.Error(), now.Add(time.Hour).Format(time.RFC3339Nano), j.pid)
			continue
		}
		var done any
		if j.passes+1 >= 2 {
			done = now.Format(time.RFC3339Nano)
		}
		a.db().ExecContext(ctx, `UPDATE purge_queue SET passes = passes + 1, error = NULL, next_at = ?, done_at = ? WHERE project_id = ?`, next, done, j.pid)
		if done != nil {
			audit("site_purged", "project_id", j.pid)
		}
	}
	if len(jobs) > 0 {
		slog.Info("purge: done", "sites", len(jobs), "took", time.Since(start).Round(100*time.Millisecond))
	}
}

// purgeProject removes a removed site's recordings, event rows, source maps and any rows that reached
// this database after the site went.
func (a *API) purgeProject(ctx context.Context, pid int64) error {
	var sessions []string
	seen := map[string]bool{}
	add := func(rows *sql.Rows, err error) {
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil && !seen[s] {
				seen[s] = true
				sessions = append(sessions, s)
			}
		}
	}
	if a.EventsDB != nil && hasTable(ctx, a.EventsDB, "replay_chunks") {
		add(a.EventsDB.QueryContext(ctx, `SELECT DISTINCT session_id FROM replay_chunks WHERE project_id = $1`, pid))
	}
	add(a.db().QueryContext(ctx, `SELECT session_id FROM replay_archive WHERE project_id = ?`, pid))
	if a.ReplayDelete != nil && len(sessions) > 0 {
		if _, err := a.ReplayDelete(ctx, pid, sessions); err != nil {
			return fmt.Errorf("recordings: %w", err)
		}
	}
	if a.EventsDB != nil {
		tables, err := eventTables(ctx, a.EventsDB)
		if err != nil {
			return err
		}
		for _, t := range tables {
			if _, err := a.EventsDB.ExecContext(ctx, `DELETE FROM "`+t+`" WHERE project_id = $1`, pid); err != nil {
				return fmt.Errorf("events %s: %w", t, err)
			}
		}
	}
	if a.ForgetCards != nil {
		if err := a.ForgetCards(ctx, pid); err != nil {
			return fmt.Errorf("share cards: %w", err)
		}
	}
	p := strconv.FormatInt(pid, 10)
	for _, dir := range []string{filepath.Join(a.DataDir, "blobs", "sourcemaps", p), a.replayDir(p)} {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}
	// rows that arrived here after the site went (a counter, a late recording)
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	g, err := loadGraph(ctx, tx)
	if err != nil {
		return err
	}
	for _, t := range g.loose["projects"] {
		if err := g.purge(ctx, tx, t.table, `"`+t.col+`" = ?`, []any{pid}, 0); err != nil {
			return fmt.Errorf("leftovers %s: %w", t.table, err)
		}
	}
	return tx.Commit()
}

func (a *API) replayDir(p string) string {
	if a.ReplayDir == "" {
		return ""
	}
	return filepath.Join(a.ReplayDir, p)
}

func hasTable(ctx context.Context, db *sql.DB, name string) bool {
	var n int
	db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name = $1`, name).Scan(&n)
	return n > 0
}

// eventTables: every table in the event store with a project_id column
func eventTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.table_name FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_name = c.table_name AND t.table_schema = c.table_schema
		WHERE c.column_name = 'project_id' AND t.table_type = 'BASE TABLE' AND c.table_schema = 'main'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

/* ── the foreign key graph of this database ── */

type fkRef struct {
	table    string   // the referring table
	from, to []string // its columns, and the columns they point at
	onDelete string
	nullable bool // every referring column may be NULL
}

type looseRef struct{ table, col string }

type graph struct {
	refs  map[string][]fkRef    // table → the foreign keys that point at it
	loose map[string][]looseRef // projects/organisations → tables naming them without a foreign key
	pk    map[string]string     // table → its single primary key column, else rowid
}

// tables that are never purged: the append-only audit log, and the purge queue itself
var keepTables = map[string]bool{"audit_log": true, "purge_queue": true}

func loadGraph(ctx context.Context, tx *sql.Tx) (*graph, error) {
	g := &graph{refs: map[string][]fkRef{}, loose: map[string][]looseRef{}, pk: map[string]string{}}
	var tables []string
	rows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			tables = append(tables, t)
		}
	}
	rows.Close()
	for _, t := range tables {
		notNull := map[string]bool{}
		cols := map[string]bool{}
		var pks []string
		ci, err := tx.QueryContext(ctx, `SELECT name, "notnull", pk FROM pragma_table_info(?)`, t)
		if err != nil {
			return nil, err
		}
		for ci.Next() {
			var name string
			var nn, pk int
			if ci.Scan(&name, &nn, &pk) == nil {
				cols[name] = true
				notNull[name] = nn == 1 || pk > 0
				if pk > 0 {
					pks = append(pks, name)
				}
			}
		}
		ci.Close()
		if len(pks) == 1 {
			g.pk[t] = pks[0]
		} else {
			g.pk[t] = "rowid"
		}
		// foreign keys, grouped by id (a key may span columns)
		fi, err := tx.QueryContext(ctx, `SELECT id, "table", "from", coalesce("to", ''), on_delete FROM pragma_foreign_key_list(?) ORDER BY id, seq`, t)
		if err != nil {
			return nil, err
		}
		byID := map[int]*fkRef{}
		parentOf := map[int]string{}
		var order []int
		fkTo := map[string]map[string]bool{} // parent → our columns that point at it
		for fi.Next() {
			var id int
			var parent, from, to, onDel string
			if fi.Scan(&id, &parent, &from, &to, &onDel) != nil {
				continue
			}
			r := byID[id]
			if r == nil {
				r = &fkRef{table: t, onDelete: strings.ToUpper(onDel), nullable: true}
				byID[id], parentOf[id] = r, parent
				order = append(order, id)
				if fkTo[parent] == nil {
					fkTo[parent] = map[string]bool{}
				}
			}
			r.from = append(r.from, from)
			r.to = append(r.to, to)
			if notNull[from] {
				r.nullable = false
			}
			fkTo[parent][from] = true
		}
		fi.Close()
		for _, id := range order {
			g.refs[parentOf[id]] = append(g.refs[parentOf[id]], *byID[id])
		}
		if keepTables[t] {
			continue
		}
		for parent, col := range map[string]string{"projects": "project_id", "organisations": "organisation_id"} {
			if cols[col] && !fkTo[parent][col] && t != parent {
				g.loose[parent] = append(g.loose[parent], looseRef{t, col})
			}
		}
	}
	return g, nil
}

func quoteAll(cols []string) string {
	q := make([]string, len(cols))
	for i, c := range cols {
		q[i] = `"` + c + `"`
	}
	return strings.Join(q, ", ")
}

// purge deletes the rows of table matching where, after every row that refers to them, however deep.
// The where clause keeps its own ? placeholders; nesting wraps it once per level, so args stay the same.
func (g *graph) purge(ctx context.Context, tx *sql.Tx, table, where string, args []any, depth int) error {
	if keepTables[table] {
		return nil
	}
	if depth > 12 {
		return fmt.Errorf("references nest too deep at %s", table)
	}
	for _, r := range g.refs[table] {
		if r.table == table || r.onDelete == "SET NULL" || r.onDelete == "SET DEFAULT" {
			continue
		}
		to := make([]string, len(r.to))
		for i, c := range r.to {
			if c == "" {
				c = g.pk[table]
			}
			to[i] = c
		}
		lhs := quoteAll(r.from)
		if len(r.from) > 1 {
			lhs = "(" + lhs + ")"
		}
		child := fmt.Sprintf(`%s IN (SELECT %s FROM "%s" WHERE %s)`, lhs, quoteAll(to), table, where)
		if err := g.purge(ctx, tx, r.table, child, args, depth+1); err != nil {
			return err
		}
	}
	for _, l := range g.loose[table] {
		child := fmt.Sprintf(`"%s" IN (SELECT "%s" FROM "%s" WHERE %s)`, l.col, g.pk[table], table, where)
		if err := g.purge(ctx, tx, l.table, child, args, depth+1); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM "%s" WHERE %s`, table, where), args...); err != nil {
		return fmt.Errorf("%s: %w", table, err)
	}
	return nil
}

// forget removes one row of table (a person) where others may still point at it: a reference that can
// be empty is cleared, one that can't goes with the row, then the row itself goes.
func (g *graph) forget(ctx context.Context, tx *sql.Tx, table string, id int64) error {
	for _, r := range g.refs[table] {
		if r.table == table || keepTables[r.table] || len(r.from) != 1 {
			continue
		}
		where := `"` + r.from[0] + `" = ?`
		switch {
		case r.onDelete == "SET NULL":
			continue
		case r.nullable && r.onDelete != "CASCADE":
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE "%s" SET "%s" = NULL WHERE %s`, r.table, r.from[0], where), id); err != nil {
				return fmt.Errorf("%s.%s: %w", r.table, r.from[0], err)
			}
		default:
			if err := g.purge(ctx, tx, r.table, where, []any{id}, 1); err != nil {
				return err
			}
		}
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM "%s" WHERE "%s" = ?`, table, g.pk[table]), id)
	return err
}
