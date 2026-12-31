package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/leads"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* ── links between user ids (PRD 10.9) ──
 * Two user ids are never merged implicitly. An admin links one into another: an alias row, the
 * source of truth, read at query time. Unlinking marks it deleted; no event is rewritten. */

const env = "production"

var blockedIDs = map[string]bool{"anonymous": true, "guest": true, "null": true, "undefined": true, "0": true, "[object object]": true, "email": true, "true": true, "false": true, "": true, "-1": true}

func (a *API) canonical(ctx context.Context, pid int64, id string) string {
	var to string
	if a.db().QueryRowContext(ctx, `SELECT to_user_id FROM user_aliases WHERE project_id = ? AND environment = ? AND from_user_id = ? AND deleted_at IS NULL`, pid, env, id).Scan(&to) == nil {
		return to
	}
	return id
}

// The narrow event reads this package needs. They are plans of their own because internal/query
// answers questions from screens; these answer settings actions (counts, ids, an export).
func (a *API) q(ctx context.Context, sqlText string, args ...any) []store.Row {
	res, err := a.Events.Query(ctx, []store.Plan{{SQL: sqlText, Args: args}}, store.Limits{Timeout: 30 * time.Second, MaxRows: 200000})
	if err != nil || len(res) == 0 {
		return nil
	}
	return res[0]
}

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	}
	var n int64
	fmt.Sscan(fmt.Sprint(v), &n)
	return n
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (a *API) personCount(ctx context.Context, pid int64, id string) map[string]any {
	out := map[string]any{"id": id, "events": int64(0), "first_seen": "", "last_seen": ""}
	rows := a.q(ctx, `SELECT count(*) AS events, min(timestamp) AS first_seen, max(timestamp) AS last_seen FROM events
		WHERE project_id = ? AND environment = ? AND (user_id = ? OR (user_id = '' AND device_id = ?))`, uint64(pid), env, id, id)
	if len(rows) > 0 {
		out["events"] = num(rows[0]["events"])
		out["first_seen"] = str(rows[0]["first_seen"])
		out["last_seen"] = str(rows[0]["last_seen"])
	}
	return out
}

func (a *API) linkPreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" || to == "" || from == to {
		send(w, 400, bad("invalid_link", "Pick two different people."))
		return
	}
	target := a.canonical(ctx, pid, to)
	x, y := a.personCount(ctx, pid, from), a.personCount(ctx, pid, target)
	send(w, 200, map[string]any{"from": x, "to": y, "combined": x["events"].(int64) + y["events"].(int64), "redirected": target != to})
}

func (a *API) link(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	var b struct {
		From string `json:"from_user_id"`
		To   string `json:"to_user_id"`
	}
	read(r, &b)
	from, to := strings.TrimSpace(b.From), strings.TrimSpace(b.To)
	if from == "" || to == "" {
		send(w, 400, bad("invalid_link", "Send from_user_id and to_user_id."))
		return
	}
	if blockedIDs[strings.ToLower(from)] || blockedIDs[strings.ToLower(to)] {
		send(w, 400, bad("blocked_user_id", "That id is a placeholder and cannot be linked."))
		return
	}
	target := a.canonical(ctx, pid, to)
	if target == from {
		send(w, 409, bad("link_cycle", to+" is already linked into "+from+". Unlink it first."))
		return
	}
	if a.canonical(ctx, pid, from) != from {
		send(w, 409, bad("already_linked", from+" is already linked to someone. Unlink it first."))
		return
	}
	var by any
	if u := a.who(r).UserID; u != 0 {
		by = u
	}
	var id, moved int64
	err := a.Meta.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO user_aliases (project_id, environment, from_user_id, to_user_id, created_by) VALUES (?, ?, ?, ?, ?)`, pid, env, from, target, by)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		// anything that pointed at `from` now points at the canonical id, so links never chain
		res, err = tx.ExecContext(ctx, `UPDATE user_aliases SET to_user_id = ? WHERE project_id = ? AND environment = ? AND to_user_id = ? AND deleted_at IS NULL`, target, pid, env, from)
		if err != nil {
			return err
		}
		moved = affected(res)
		return nil
	})
	if err != nil {
		send(w, 500, bad("link_failed", "The link could not be saved. Try again."))
		return
	}
	a.SyncAliases(r.Context(), pid)
	send(w, 200, map[string]any{"id": id, "from_user_id": from, "to_user_id": target, "moved": moved})
}

func (a *API) links(w http.ResponseWriter, r *http.Request) {
	user := r.URL.Query().Get("user")
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, from_user_id, to_user_id, created_by, created_at FROM user_aliases
		WHERE project_id = ? AND environment = ? AND deleted_at IS NULL AND (to_user_id = ? OR from_user_id = ?) ORDER BY created_at DESC, id DESC`, intPath(r, "id"), env, user, user)
	if err != nil {
		send(w, 500, bad("internal", "Links could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var from, to, created string
		var by sql.NullInt64
		rows.Scan(&id, &from, &to, &by, &created)
		var b any
		if by.Valid {
			b = by.Int64
		}
		out = append(out, map[string]any{"id": id, "from_user_id": from, "to_user_id": to, "created_by": b, "created_at": created})
	}
	send(w, 200, map[string]any{"links": out})
}

func (a *API) unlink(w http.ResponseWriter, r *http.Request) {
	res, err := a.db().ExecContext(r.Context(), `UPDATE user_aliases SET deleted_at = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, now(), intPath(r, "id"), intPath(r, "lid"))
	if err != nil || affected(res) == 0 {
		send(w, 404, bad("not_found", "That link does not exist or was already removed."))
		return
	}
	a.SyncAliases(r.Context(), intPath(r, "id"))
	send(w, 200, map[string]bool{"ok": true})
}

/* ── erasure (PRD 7.6, 18) ──
 *   1 receive  a ledger row; the subject resolved to every id that is that person (linked user ids,
 *              their devices), frozen into target
 *   2 block    optional: for 30 days new events for those ids are dropped (erasure_blocks)
 *   3 delete   DuckDB deletes at once, so hide and purge are one step here; identity rows go too
 *   4 verify   rows counted again per store; zero everywhere gives the certificate */

const blockDays = 30

type target struct {
	UserIDs   []string `json:"user_ids"`
	DeviceIDs []string `json:"device_ids"`
}

func uniq(xs []string) []string {
	seen := map[string]bool{"": true}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func (a *API) resolve(ctx context.Context, pid int64, kind, subject string) target {
	users := []string{}
	devices := []string{}
	switch kind {
	case "device_id":
		devices = append(devices, subject)
	case "user_id":
		users = append(users, subject)
	default: // email: every user whose events carry this address
		for _, row := range a.q(ctx, `SELECT DISTINCT user_id FROM events WHERE project_id = ? AND environment = ? AND user_id <> ''
			AND lower(coalesce(json_extract_string(properties, '$.email'), json_extract_string(properties, '$."$email"'), '')) = ?`, uint64(pid), env, strings.ToLower(subject)) {
			users = append(users, str(row["user_id"]))
		}
	}
	// ids linked by an admin, in either direction, until nothing new turns up
	for round := 0; round < 3 && len(users) > 0; round++ {
		before := len(uniq(users))
		js, _ := json.Marshal(uniq(users))
		rows, err := a.db().QueryContext(ctx, `SELECT from_user_id, to_user_id FROM user_aliases WHERE project_id = ? AND environment = ?
			AND (from_user_id IN (SELECT value FROM json_each(?)) OR to_user_id IN (SELECT value FROM json_each(?)))`, pid, env, string(js), string(js))
		if err != nil {
			break
		}
		for rows.Next() {
			var f, t string
			rows.Scan(&f, &t)
			users = append(users, f, t)
		}
		rows.Close()
		if len(uniq(users)) == before {
			break
		}
	}
	users = uniq(users)
	// every device they signed in on
	if len(users) > 0 {
		js, _ := json.Marshal(users)
		rows, err := a.db().QueryContext(ctx, `SELECT DISTINCT device_id FROM device_user_links WHERE project_id = ? AND environment = ? AND user_id IN (SELECT value FROM json_each(?))`, pid, env, string(js))
		if err == nil {
			for rows.Next() {
				var d string
				rows.Scan(&d)
				devices = append(devices, d)
			}
			rows.Close()
		}
		for _, row := range a.q(ctx, `SELECT DISTINCT device_id FROM events WHERE project_id = ? AND environment = ? AND list_contains(?, user_id) AND device_id <> ''`, uint64(pid), env, users) {
			devices = append(devices, str(row["device_id"]))
		}
	}
	return target{UserIDs: users, DeviceIDs: uniq(devices)}
}

// Blocked says which ids may not be stored right now (erased with block_future); for the worker.
func Blocked(ctx context.Context, db *sql.DB, pid int64, ids []string) map[string]bool {
	out := map[string]bool{}
	ids = uniq(ids)
	if len(ids) == 0 {
		return out
	}
	js, _ := json.Marshal(ids)
	rows, err := db.QueryContext(ctx, `SELECT id FROM erasure_blocks WHERE project_id = ? AND until > ? AND id IN (SELECT value FROM json_each(?))`, pid, now(), string(js))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		rows.Scan(&id)
		out[id] = true
	}
	return out
}

// forget deletes a person's rows everywhere and returns the counts found, per store.
func (a *API) forget(ctx context.Context, pid int64, t target) (map[string]int64, error) {
	counts := map[string]int64{}
	if er, ok := a.Events.(store.Eraser); ok {
		if a.CopyErase != nil {
			uids, dids := t.UserIDs, t.DeviceIDs
			if uids == nil {
				uids = []string{}
			}
			if dids == nil {
				dids = []string{}
			}
			if err := a.CopyErase(ctx, pid, "A person's data", `project_id = ? AND environment = ? AND ((user_id <> '' AND list_contains(?, user_id)) OR (device_id <> '' AND list_contains(?, device_id)))`,
				[]any{uint64(pid), env, uids, dids}, []string{"events", "error_events"}); err != nil {
				return nil, fmt.Errorf("queueing the erasure for your copy: %w", err)
			}
		}
		// their recordings go too: found through their visits before those rows are deleted
		if a.ReplayDelete != nil {
			if db, ok := a.Events.(interface{ DB() *sql.DB }); ok {
				uids, dids := t.UserIDs, t.DeviceIDs
				if uids == nil {
					uids = []string{}
				}
				if dids == nil {
					dids = []string{}
				}
				var sessions []string
				rows, err := db.DB().QueryContext(ctx, `SELECT DISTINCT session_id FROM events WHERE project_id = ? AND session_id <> '' AND ((user_id <> '' AND list_contains(?, user_id)) OR (device_id <> '' AND list_contains(?, device_id)))`,
					uint64(pid), uids, dids)
				if err == nil {
					for rows.Next() {
						var sid string
						rows.Scan(&sid)
						sessions = append(sessions, sid)
					}
					rows.Close()
				}
				if len(sessions) > 0 {
					n, err := a.ReplayDelete(ctx, pid, sessions)
					if err != nil {
						return nil, fmt.Errorf("deleting the person's recordings: %w", err)
					}
					counts["replays"] = int64(n)
				}
			}
		}
		c, err := er.ErasePeople(ctx, pid, env, t.UserIDs, t.DeviceIDs, false)
		if err != nil {
			return nil, err
		}
		for k, v := range c {
			counts[k] = v
		}
	} else {
		return nil, fmt.Errorf("the event store cannot erase people")
	}
	uj, _ := json.Marshal(t.UserIDs)
	dj, _ := json.Marshal(t.DeviceIDs)
	res, err := a.db().ExecContext(ctx, `DELETE FROM device_user_links WHERE project_id = ? AND environment = ?
		AND (user_id IN (SELECT value FROM json_each(?)) OR device_id IN (SELECT value FROM json_each(?)))`, pid, env, string(uj), string(dj))
	if err != nil {
		return nil, err
	}
	counts["meta.device_user_links"] = affected(res)
	res, err = a.db().ExecContext(ctx, `UPDATE user_aliases SET deleted_at = ? WHERE project_id = ? AND environment = ? AND deleted_at IS NULL
		AND (from_user_id IN (SELECT value FROM json_each(?)) OR to_user_id IN (SELECT value FROM json_each(?)))`, now(), pid, env, string(uj), string(uj))
	if err != nil {
		return nil, err
	}
	counts["meta.user_aliases"] = affected(res)
	// what they typed into lead forms goes with them
	leads.Forget(ctx, a.db(), pid, t.DeviceIDs)
	return counts, nil
}

func (a *API) remaining(ctx context.Context, pid int64, t target) (map[string]int64, error) {
	er, ok := a.Events.(store.Eraser)
	if !ok {
		return nil, fmt.Errorf("the event store cannot erase people")
	}
	left, err := er.ErasePeople(ctx, pid, env, t.UserIDs, t.DeviceIDs, true)
	if err != nil {
		return nil, err
	}
	uj, _ := json.Marshal(t.UserIDs)
	dj, _ := json.Marshal(t.DeviceIDs)
	var n int64
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM device_user_links WHERE project_id = ? AND environment = ?
		AND (user_id IN (SELECT value FROM json_each(?)) OR device_id IN (SELECT value FROM json_each(?)))`, pid, env, string(uj), string(dj)).Scan(&n)
	left["meta.device_user_links"] = n
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM user_aliases WHERE project_id = ? AND environment = ? AND deleted_at IS NULL
		AND (from_user_id IN (SELECT value FROM json_each(?)) OR to_user_id IN (SELECT value FROM json_each(?)))`, pid, env, string(uj), string(uj)).Scan(&n)
	left["meta.user_aliases"] = n
	return left, nil
}

// process runs every waiting request of a project: delete, then count again; zero everywhere
// verifies the request.
func (a *API) process(ctx context.Context, pid int64) {
	rows, err := a.db().QueryContext(ctx, `SELECT id, target FROM deletion_requests WHERE project_id = ? AND status IN ('received','hidden') ORDER BY id`, pid)
	if err != nil {
		return
	}
	type req struct {
		id int64
		t  target
	}
	var list []req
	for rows.Next() {
		var x req
		var tj string
		rows.Scan(&x.id, &tj)
		json.Unmarshal([]byte(tj), &x.t)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		found, err := a.forget(ctx, pid, x.t)
		if err != nil {
			a.db().ExecContext(ctx, `UPDATE deletion_requests SET error = ? WHERE id = ?`, cut(err.Error(), 300), x.id)
			continue
		}
		at := now()
		left, err := a.remaining(ctx, pid, x.t)
		status := "verified"
		for _, n := range left {
			if n > 0 {
				status = "failed"
			}
		}
		if err != nil {
			status = "failed"
		}
		cj, _ := json.Marshal(map[string]any{"hidden": found, "remaining": left})
		var verified any
		if status == "verified" {
			verified = now()
		}
		a.db().ExecContext(ctx, `UPDATE deletion_requests SET status = ?, counts = ?, hidden_at = ?, purged_at = ?, verified_at = ?, error = NULL WHERE id = ?`,
			status, string(cj), at, at, verified, x.id)
		audit("erasure_"+status, "request_id", x.id, "project_id", pid, "found", found, "remaining", left)
	}
}

func (a *API) erase(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	var b struct {
		Kind        string   `json:"kind"`
		Subjects    []string `json:"subjects"`
		Subject     string   `json:"subject"`
		BlockFuture bool     `json:"block_future"`
	}
	read(r, &b)
	kind := b.Kind
	if kind != "user_id" && kind != "device_id" && kind != "email" {
		kind = "user_id"
	}
	subjects := b.Subjects
	if subjects == nil && b.Subject != "" {
		subjects = []string{b.Subject}
	}
	clean := []string{}
	seen := map[string]bool{}
	for _, s := range subjects {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] && len(clean) < 5000 {
			seen[s] = true
			clean = append(clean, s)
		}
	}
	if len(clean) == 0 {
		send(w, 400, bad("missing_subject", "Say who to erase."))
		return
	}
	who := a.who(r)
	var by any
	if who.UserID != 0 {
		by = who.UserID
	}
	made := []map[string]any{}
	for _, s := range clean {
		t := a.resolve(ctx, pid, kind, s)
		tj, _ := json.Marshal(t)
		res, err := a.db().ExecContext(ctx, `INSERT INTO deletion_requests (project_id, environment, subject_kind, subject, target, block_future, requested_by, requested_by_name) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			pid, env, kind, s, string(tj), b.BlockFuture, by, who.Email)
		if err != nil {
			send(w, 500, bad("internal", "The request could not be saved."))
			return
		}
		id, _ := res.LastInsertId()
		if b.BlockFuture {
			until := ts(time.Now().Add(blockDays * 24 * time.Hour))
			for _, x := range append(append([]string{}, t.UserIDs...), t.DeviceIDs...) {
				a.db().ExecContext(ctx, `INSERT INTO erasure_blocks (project_id, id, until) VALUES (?, ?, ?) ON CONFLICT (project_id, id) DO UPDATE SET until = excluded.until`, pid, x, until)
			}
		}
		audit("erasure_requested", "project_id", pid, "request_id", id, "subject_kind", kind, "ids", len(t.UserIDs)+len(t.DeviceIDs), "by", who.UserID)
		made = append(made, map[string]any{"id": id, "ids": len(t.UserIDs) + len(t.DeviceIDs)})
	}
	a.process(ctx, pid)
	send(w, 200, map[string]any{"requests": made})
}

// purge runs anything still waiting (a failed delete) now.
func (a *API) purge(w http.ResponseWriter, r *http.Request) {
	pid := intPath(r, "id")
	var n int64
	a.db().QueryRowContext(r.Context(), `SELECT count(*) FROM deletion_requests WHERE project_id = ? AND status IN ('received','hidden')`, pid).Scan(&n)
	a.process(r.Context(), pid)
	send(w, 200, map[string]any{"purged": n})
}

func (a *API) erasures(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, subject_kind, subject, status, block_future, counts, error, requested_by_name, created_at, hidden_at, purged_at, verified_at,
		json_array_length(target, '$.user_ids') + json_array_length(target, '$.device_ids')
		FROM deletion_requests WHERE project_id = ? ORDER BY id DESC LIMIT 200`, intPath(r, "id"))
	if err != nil {
		send(w, 500, bad("internal", "Requests could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, ids int64
		var kind, subject, status, counts, created string
		var block bool
		var e, by, hidden, purged, verified sql.NullString
		rows.Scan(&id, &kind, &subject, &status, &block, &counts, &e, &by, &created, &hidden, &purged, &verified, &ids)
		out = append(out, map[string]any{"id": id, "subject_kind": kind, "subject": subject, "status": status, "block_future": block, "counts": jsonOf(counts),
			"error": nullStr(e), "requested_by_name": nullStr(by), "created_at": created, "hidden_at": nullStr(hidden), "purged_at": nullStr(purged), "verified_at": nullStr(verified), "ids": ids})
	}
	send(w, 200, map[string]any{"requests": out})
}

// certificate: what was found, what is left, and when each step happened.
func (a *API) certificate(w http.ResponseWriter, r *http.Request) {
	var id, pid int64
	var kind, subject, tj, status, counts, created string
	var block bool
	var by, hidden, purged, verified sql.NullString
	if a.db().QueryRowContext(r.Context(), `SELECT id, project_id, subject_kind, subject, target, block_future, status, counts, requested_by_name, created_at, hidden_at, purged_at, verified_at
		FROM deletion_requests WHERE project_id = ? AND id = ?`, intPath(r, "id"), intPath(r, "eid")).
		Scan(&id, &pid, &kind, &subject, &tj, &block, &status, &counts, &by, &created, &hidden, &purged, &verified) != nil {
		send(w, 404, bad("not_found", "That request does not exist."))
		return
	}
	var c struct {
		Hidden    map[string]int64 `json:"hidden"`
		Remaining map[string]int64 `json:"remaining"`
	}
	json.Unmarshal([]byte(counts), &c)
	found := any(c.Hidden)
	if c.Hidden == nil {
		found = map[string]int64{}
	}
	var left any
	if c.Remaining != nil {
		left = c.Remaining
	}
	days := 0
	if block {
		days = blockDays
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="erasure-%d.json"`, id))
	send(w, 200, map[string]any{
		"certificate": "erasure", "request_id": id, "project_id": pid,
		"subject":          map[string]string{"kind": kind, "value": subject},
		"resolved_ids":     jsonOf(tj),
		"blocked_for_days": days,
		"status":           status,
		"requested":        map[string]any{"at": created, "by": nullStr(by)},
		"hidden_at":        nullStr(hidden), "purged_at": nullStr(purged), "verified_at": nullStr(verified),
		"rows_found": found, "rows_remaining": left,
	})
}

// ReplayLedger: after a restore, every erased person is deleted again before anything is asked of
// the data, and blocks still in their 30 days come back. Call it once at start-up.
func (a *API) ReplayLedger(ctx context.Context) error {
	rows, err := a.db().QueryContext(ctx, `SELECT project_id, target FROM deletion_requests WHERE status <> 'received'`)
	if err != nil {
		return err
	}
	by := map[int64]*target{}
	for rows.Next() {
		var pid int64
		var tj string
		rows.Scan(&pid, &tj)
		var t target
		json.Unmarshal([]byte(tj), &t)
		if by[pid] == nil {
			by[pid] = &target{}
		}
		by[pid].UserIDs = append(by[pid].UserIDs, t.UserIDs...)
		by[pid].DeviceIDs = append(by[pid].DeviceIDs, t.DeviceIDs...)
	}
	rows.Close()
	for pid, t := range by {
		counts, err := a.forget(ctx, pid, target{UserIDs: uniq(t.UserIDs), DeviceIDs: uniq(t.DeviceIDs)})
		if err != nil {
			return err
		}
		var sum int64
		for _, n := range counts {
			sum += n
		}
		if sum > 0 {
			audit("erasure_ledger_replayed", "project_id", pid, "counts", counts)
		}
	}
	return nil
}

/* ── access and portability: everything held about one person, as JSON Lines ── */

func (a *API) export(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	key := r.PathValue("pid")
	kind := "user_id"
	if r.URL.Query().Get("kind") == "device_id" {
		kind = "device_id"
	}
	t := a.resolve(ctx, pid, kind, key)
	audit("person_exported", "project_id", pid, "by", a.who(r).UserID, "ids", len(t.UserIDs)+len(t.DeviceIDs))
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="person-`+url.PathEscape(key)+`.jsonl"`)
	enc := json.NewEncoder(w)
	enc.Encode(map[string]any{"type": "subject", "schema": 1, "key": key, "resolved_ids": t, "generated_at": time.Now().UTC().Format(time.RFC3339)})
	uj, _ := json.Marshal(t.UserIDs)
	rows, err := a.db().QueryContext(ctx, `SELECT from_user_id, to_user_id, created_at, deleted_at FROM user_aliases WHERE project_id = ?
		AND (from_user_id IN (SELECT value FROM json_each(?)) OR to_user_id IN (SELECT value FROM json_each(?)))`, pid, string(uj), string(uj))
	if err == nil {
		for rows.Next() {
			var f, to, c string
			var d sql.NullString
			rows.Scan(&f, &to, &c, &d)
			enc.Encode(map[string]any{"type": "link", "from_user_id": f, "to_user_id": to, "created_at": c, "deleted_at": nullStr(d)})
		}
		rows.Close()
	}
	for _, table := range []string{"events", "error_events"} {
		typ := "event"
		if table == "error_events" {
			typ = "error"
		}
		for _, row := range a.q(ctx, `SELECT * EXCLUDE (project_id) FROM `+table+` WHERE project_id = ? AND environment = ?
			AND ((user_id <> '' AND list_contains(?, user_id)) OR (device_id <> '' AND list_contains(?, device_id))) ORDER BY timestamp`, uint64(pid), env, t.UserIDs, t.DeviceIDs) {
			line := map[string]any{"type": typ}
			for k, v := range row {
				line[k] = v
			}
			enc.Encode(line)
		}
	}
}

// SyncAliases copies a project's live merges into the event store, so queries resolve them.
func (a *API) SyncAliases(ctx context.Context, pid int64) {
	sy, ok := a.Events.(store.AliasSyncer)
	if !ok {
		return
	}
	rows, err := a.db().QueryContext(ctx, `SELECT from_user_id, to_user_id FROM user_aliases WHERE project_id = ? AND environment = ? AND deleted_at IS NULL`, pid, env)
	if err != nil {
		return
	}
	var pairs [][2]string
	for rows.Next() {
		var f, t string
		rows.Scan(&f, &t)
		pairs = append(pairs, [2]string{f, t})
	}
	rows.Close()
	if err := sy.SyncAliases(ctx, pid, env, pairs); err != nil {
		slog.Warn("person merges could not be copied to the event store", "project", pid, "err", err)
	}
}

// SyncAllAliases runs at start, so the copy matches meta.db after a restore or a crash.
func (a *API) SyncAllAliases(ctx context.Context) {
	rows, err := a.db().QueryContext(ctx, `SELECT DISTINCT project_id FROM user_aliases`)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		a.SyncAliases(ctx, id)
	}
}
