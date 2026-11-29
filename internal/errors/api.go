package errors

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/store"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	Meta    store.MetaStore
	Events  store.EventStore
	BaseURL string // where SDKs send: the DSN host
	Who     func(*http.Request) int64
	Maps    *Maps

	mux *http.ServeMux // the server's routes, for the test error
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]string {
	return map[string]string{"code": code, "message": msg}
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

func env(r *http.Request) string {
	if e := r.URL.Query().Get("env"); e != "" {
		return e
	}
	return "production"
}

// Mount adds the issue routes (PRD 14.7) and the setup endpoint.
func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/issues", guard("viewer", a.list))
	mux.HandleFunc("GET /api/projects/{id}/issues/{iid}", guard("viewer", a.detail))
	mux.HandleFunc("GET /api/projects/{id}/issues/{iid}/events", guard("viewer", a.events))
	mux.HandleFunc("PATCH /api/projects/{id}/issues/{iid}", guard("editor", a.edit))
	mux.HandleFunc("GET /api/projects/{id}/errors/setup", guard("viewer", a.setup))
	mux.HandleFunc("POST /api/projects/{id}/errors/test", guard("editor", a.test))
	a.mux = mux // the test error goes through the same Sentry endpoint as an SDK
	mux.HandleFunc("GET /api/projects/{id}/sourcemaps", guard("viewer", a.listMaps))
	mux.HandleFunc("POST /api/projects/{id}/sourcemaps", guard("editor", a.upload))
	mux.HandleFunc("DELETE /api/projects/{id}/sourcemaps/{smid}", guard("editor", a.removeMap))
}

func (a *API) db() *sql.DB { return a.Meta.DB() }

func (a *API) q(r *http.Request, sql string, args ...any) []store.Row {
	res, err := a.Events.Query(r.Context(), []store.Plan{{SQL: sql, Args: args}}, store.Limits{Timeout: 15 * time.Second, MaxRows: 20000})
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
	case uint32:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	}
	n, _ := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return n
}

/* ── list ── */

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	ctx, e := r.Context(), env(r)
	status := r.URL.Query().Get("status")
	if status != "resolved" && status != "muted" {
		status = "unresolved"
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	sqlText := `SELECT i.id, i.short_id, i.title, i.type, i.message, i.culprit, i.level, i.platform, s.first_seen, s.last_seen, i.first_release, i.last_release,
		s.status, s.substatus, coalesce(s.resolution,''), coalesce(s.resolved_release,''), s.events, coalesce(i.assignee_id, 0), coalesce(u.name, u.email, '')
		FROM issues i JOIN issue_states s ON s.issue_id = i.id LEFT JOIN users u ON u.id = i.assignee_id
		WHERE i.project_id = ? AND s.environment = ? AND s.status = ? AND i.merged_into IS NULL`
	args := []any{pid(r), e, status}
	if query != "" {
		sqlText += ` AND (i.title LIKE ? OR i.culprit LIKE ?)`
		args = append(args, "%"+query+"%", "%"+query+"%")
	}
	// the date filter (seen in the last 24 hours, 7, 30 or 90 days) and the browser noise filter
	// apply to the list and to the tab counts alike
	scope, scopeArgs := "", []any{}
	if d := sinceDays[r.URL.Query().Get("since")]; d > 0 {
		scope += ` AND s.last_seen >= ?`
		scopeArgs = append(scopeArgs, iso(time.Now().Add(-time.Duration(d)*24*time.Hour)))
	}
	// whose: me (the person asking), none, or a user id
	switch who := r.URL.Query().Get("assignee"); who {
	case "":
	case "none":
		scope += ` AND i.assignee_id IS NULL`
	case "me":
		var me int64
		if a.Who != nil {
			me = a.Who(r)
		}
		scope += ` AND i.assignee_id = ?`
		scopeArgs = append(scopeArgs, me)
	default:
		if n, err := strconv.ParseInt(who, 10, 64); err == nil {
			scope += ` AND i.assignee_id = ?`
			scopeArgs = append(scopeArgs, n)
		}
	}
	showNoise := r.URL.Query().Get("noise") == "1"
	if !showNoise {
		scope += ` AND NOT ` + noiseSQL
	}
	sqlText += scope
	args = append(args, scopeArgs...)
	order := map[string]string{"first_seen": "s.first_seen DESC", "events": "s.events DESC"}[r.URL.Query().Get("sort")]
	if order == "" {
		order = "s.last_seen DESC"
	}
	rows, err := a.db().QueryContext(ctx, sqlText+" ORDER BY "+order+" LIMIT 200", args...)
	if err != nil {
		send(w, 500, problem("internal", "Issues could not be read."))
		return
	}
	type item struct {
		ID           string  `json:"id"`
		ShortID      int     `json:"short_id"`
		Title        string  `json:"title"`
		Type         string  `json:"type"`
		Message      string  `json:"message"`
		Culprit      string  `json:"culprit"`
		Level        string  `json:"level"`
		Platform     string  `json:"platform"`
		FirstSeen    string  `json:"first_seen"`
		LastSeen     string  `json:"last_seen"`
		FirstRelease string  `json:"first_release"`
		LastRelease  string  `json:"last_release"`
		Status       string  `json:"status"`
		Substatus    string  `json:"substatus"`
		Resolution   string  `json:"resolution"`
		FixRelease   string  `json:"fix_release"`
		Events       int64   `json:"events"`
		Users        int64   `json:"users"`
		Trend        []int64 `json:"trend"` // 14 days, oldest first
		AssigneeID   int64   `json:"assignee_id"`
		Assignee     string  `json:"assignee"`
	}
	var items []*item
	idx := map[string]*item{}
	for rows.Next() {
		it := &item{Trend: make([]int64, 14)}
		rows.Scan(&it.ID, &it.ShortID, &it.Title, &it.Type, &it.Message, &it.Culprit, &it.Level, &it.Platform, &it.FirstSeen, &it.LastSeen, &it.FirstRelease, &it.LastRelease,
			&it.Status, &it.Substatus, &it.Resolution, &it.FixRelease, &it.Events, &it.AssigneeID, &it.Assignee)
		if it.Substatus == "new" && time.Since(parseT(it.FirstSeen)) > 72*time.Hour {
			it.Substatus = "ongoing"
		}
		items = append(items, it)
		idx[it.ID] = it
	}
	rows.Close()
	if len(items) > 0 {
		ids := make([]string, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		start := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -13)
		// one read for every listed issue: totals, users and a 14 day trend
		for _, row := range a.q(r, `SELECT issue_id, CAST(sum(occurrences) AS BIGINT) AS n, count(DISTINCT coalesce(nullif(user_id, ''), nullif(device_id, ''), nullif(session_id, ''))) AS users FROM error_events
			WHERE project_id = ? AND environment = ? AND list_contains(?, issue_id) GROUP BY 1`, uint64(pid(r)), e, ids) {
			if it := idx[fmt.Sprint(row["issue_id"])]; it != nil {
				it.Events, it.Users = num(row["n"]), num(row["users"])
			}
		}
		for _, row := range a.q(r, `SELECT issue_id, date_diff('day', CAST(? AS TIMESTAMP), date_trunc('day', timestamp)) AS d, CAST(sum(occurrences) AS BIGINT) AS n FROM error_events
			WHERE project_id = ? AND environment = ? AND timestamp >= ? AND list_contains(?, issue_id) GROUP BY 1, 2`, start, uint64(pid(r)), e, start, ids) {
			if it := idx[fmt.Sprint(row["issue_id"])]; it != nil {
				if d := num(row["d"]); d >= 0 && d < 14 {
					it.Trend[d] = num(row["n"])
				}
			}
		}
	}
	if items == nil {
		items = []*item{}
	}
	// how many in each state, for the tab counts
	counts := map[string]int{"unresolved": 0, "resolved": 0, "muted": 0}
	cr, _ := a.db().QueryContext(ctx, `SELECT s.status, count(*) FROM issue_states s JOIN issues i ON i.id = s.issue_id WHERE i.project_id = ? AND s.environment = ? AND i.merged_into IS NULL`+scope+` GROUP BY 1`, append([]any{pid(r), e}, scopeArgs...)...)
	if cr != nil {
		for cr.Next() {
			var st string
			var n int
			cr.Scan(&st, &n)
			counts[st] = n
		}
		cr.Close()
	}
	envs := []string{}
	er, _ := a.db().QueryContext(ctx, `SELECT DISTINCT s.environment FROM issue_states s JOIN issues i ON i.id = s.issue_id WHERE i.project_id = ? ORDER BY 1`, pid(r))
	if er != nil {
		for er.Next() {
			var x string
			er.Scan(&x)
			envs = append(envs, x)
		}
		er.Close()
	}
	// how much harmless browser noise is hidden from this view
	var noise int
	if !showNoise {
		a.db().QueryRowContext(ctx, `SELECT count(*) FROM issue_states s JOIN issues i ON i.id = s.issue_id WHERE i.project_id = ? AND s.environment = ? AND s.status = ? AND i.merged_into IS NULL AND `+noiseSQL, pid(r), e, status).Scan(&noise)
	}
	send(w, 200, map[string]any{"issues": items, "counts": counts, "environments": envs, "noise": noise})
}

// sinceDays: the issue list's date filter, by how recently an issue was last seen.
var sinceDays = map[string]int{"24h": 1, "7d": 7, "30d": 30, "90d": 90}

// IsNoise: the same browser warnings as noiseSQL, for one issue's title and message.
func IsNoise(title, message string) bool {
	for _, x := range []string{"ResizeObserver loop completed with undelivered notifications", "ResizeObserver loop limit exceeded"} {
		if strings.HasPrefix(message, x) || strings.Contains(title, x) {
			return true
		}
	}
	return false
}

// noiseSQL matches warnings browsers raise on healthy pages, which say nothing is broken:
// "ResizeObserver loop completed with undelivered notifications." and "ResizeObserver loop limit exceeded".
const noiseSQL = `(i.message LIKE 'ResizeObserver loop completed with undelivered notifications%' OR i.message LIKE 'ResizeObserver loop limit exceeded%' OR i.title LIKE '%ResizeObserver loop completed with undelivered notifications%' OR i.title LIKE '%ResizeObserver loop limit exceeded%')`

/* ── one issue ── */

func (a *API) owned(w http.ResponseWriter, r *http.Request) bool {
	var p int64
	if a.db().QueryRowContext(r.Context(), `SELECT project_id FROM issues WHERE id = ?`, r.PathValue("iid")).Scan(&p) != nil || p != pid(r) {
		send(w, 404, problem("not_found", "That issue does not exist."))
		return false
	}
	return true
}

func (a *API) detail(w http.ResponseWriter, r *http.Request) {
	if !a.owned(w, r) {
		return
	}
	ctx, id, e := r.Context(), r.PathValue("iid"), env(r)
	issue := map[string]any{}
	var short int
	var title, typ, msg, culprit, level, platform, fs, ls, fr, lr string
	a.db().QueryRowContext(ctx, `SELECT short_id, title, type, message, culprit, level, platform, first_seen, last_seen, first_release, last_release FROM issues WHERE id = ?`, id).
		Scan(&short, &title, &typ, &msg, &culprit, &level, &platform, &fs, &ls, &fr, &lr)
	issue = map[string]any{"id": id, "short_id": short, "title": title, "type": typ, "message": msg, "culprit": culprit, "level": level, "platform": platform,
		"first_seen": fs, "last_seen": ls, "first_release": fr, "last_release": lr}
	var aid int64
	var aname string
	a.db().QueryRowContext(ctx, `SELECT coalesce(i.assignee_id, 0), coalesce(u.name, u.email, '') FROM issues i LEFT JOIN users u ON u.id = i.assignee_id WHERE i.id = ?`, id).Scan(&aid, &aname)
	issue["assignee_id"], issue["assignee"] = aid, aname
	state := map[string]any{"status": "unresolved", "substatus": "new"}
	var st, sub, sfs, sls string
	var res, rel, rat, mute sql.NullString
	var events int64
	if a.db().QueryRowContext(ctx, `SELECT status, substatus, resolution, resolved_release, resolved_at, mute_until, first_seen, last_seen, events FROM issue_states WHERE issue_id = ? AND environment = ?`, id, e).
		Scan(&st, &sub, &res, &rel, &rat, &mute, &sfs, &sls, &events) == nil {
		if sub == "new" && time.Since(parseT(sfs)) > 72*time.Hour {
			sub = "ongoing"
		}
		state = map[string]any{"status": st, "substatus": sub, "resolution": res.String, "fix_release": strings.TrimPrefix(rel.String, "after:"), "resolved_at": rat.String,
			"mute_until": mute.String, "first_seen": sfs, "last_seen": sls}
	}
	pr := uint64(pid(r))
	totals := map[string]int64{}
	for _, row := range a.q(r, `SELECT CAST(sum(occurrences) AS BIGINT) AS total,
		CAST(coalesce(sum(occurrences) FILTER (WHERE timestamp >= now() - INTERVAL 1 DAY), 0) AS BIGINT) AS day,
		CAST(coalesce(sum(occurrences) FILTER (WHERE timestamp >= now() - INTERVAL 14 DAY), 0) AS BIGINT) AS fortnight,
		count(DISTINCT coalesce(nullif(user_id, ''), nullif(device_id, ''), nullif(session_id, ''))) AS users, count(DISTINCT nullif(session_id, '')) AS sessions,
		count(*) FILTER (WHERE handled) AS handled, count(*) FILTER (WHERE handled IS NOT NULL) AS known
		FROM error_events WHERE project_id = ? AND environment = ? AND issue_id = ?`, pr, e, id) {
		for _, k := range []string{"total", "day", "fortnight", "users", "sessions", "handled", "known"} {
			totals[k] = num(row[k])
		}
	}
	// events per day over 30 days, for the chart
	series := a.q(r, `SELECT strftime(date_trunc('day', timestamp), '%Y-%m-%dT00:00:00Z') AS t, CAST(sum(occurrences) AS BIGINT) AS value FROM error_events
		WHERE project_id = ? AND environment = ? AND issue_id = ? AND timestamp >= now() - INTERVAL 30 DAY GROUP BY 1 ORDER BY 1`, pr, e, id)
	// the latest event, whole
	var latest map[string]any
	if rows := a.q(r, `SELECT id, strftime(timestamp, '%Y-%m-%dT%H:%M:%S.%gZ') AS timestamp, exception_type, message, frames, level, handled, release, platform, user_id, session_id, trace_id, properties, occurrences
		FROM error_events WHERE project_id = ? AND environment = ? AND issue_id = ? ORDER BY timestamp DESC LIMIT 1`, pr, e, id); len(rows) > 0 {
		latest = rows[0]
		latest["frames"], latest["properties"] = decoded(latest["frames"]), decoded(latest["properties"])
	}
	// the recordings this error happened in (SR-38): the newest five, each with where in it the error fell
	recordings := []map[string]any{}
	for _, row := range a.q(r, `WITH e AS (
			SELECT session_id, timestamp, user_id FROM error_events
			WHERE project_id = ? AND environment = ? AND issue_id = ? AND session_id <> '' ORDER BY timestamp DESC LIMIT 200
		), rec AS (
			SELECT session_id, min(first_ts) AS start, max(last_ts) AS stop FROM replay_chunks
			WHERE project_id = ? AND session_id IN (SELECT session_id FROM e) GROUP BY session_id
		), who AS (
			SELECT session_id, max(user_id) AS uid FROM events WHERE project_id = ? AND session_id IN (SELECT session_id FROM rec) GROUP BY session_id
		)
		SELECT e.session_id, strftime(e.timestamp, '%Y-%m-%dT%H:%M:%S.%gZ') AS timestamp, coalesce(nullif(e.user_id, ''), who.uid, '') AS user_id,
		       CAST(epoch_ms(e.timestamp) - epoch_ms(rec.start) AS BIGINT) AS at_ms,
		       CAST(epoch_ms(rec.stop) - epoch_ms(rec.start) AS BIGINT) AS duration_ms
		FROM e JOIN rec USING (session_id) LEFT JOIN who USING (session_id)
		WHERE e.timestamp BETWEEN rec.start - INTERVAL 5 SECOND AND rec.stop + INTERVAL 30 SECOND
		QUALIFY row_number() OVER (PARTITION BY e.session_id ORDER BY e.timestamp DESC) = 1
		ORDER BY e.timestamp DESC LIMIT 5`, pr, e, id, pr, pr) {
		at := num(row["at_ms"])
		recordings = append(recordings, map[string]any{"session_id": row["session_id"], "timestamp": row["timestamp"], "user_id": row["user_id"],
			"at_ms": max(0, at), "duration_ms": num(row["duration_ms"])})
	}
	// the most common values of a few tags (browser, os, release, url)
	tags := map[string][]map[string]any{}
	for _, t := range []struct{ name, expr string }{
		{"release", "release"}, {"browser", "json_extract_string(properties, '$.contexts.browser.name')"}, {"os", "json_extract_string(properties, '$.contexts.os.name')"},
		{"url", "json_extract_string(properties, '$.request.url')"}, {"server", "json_extract_string(properties, '$.server_name')"},
	} {
		rows := a.q(r, `SELECT `+t.expr+` AS value, CAST(sum(occurrences) AS BIGINT) AS n FROM error_events WHERE project_id = ? AND environment = ? AND issue_id = ? AND coalesce(`+t.expr+`, '') <> '' GROUP BY 1 ORDER BY 2 DESC LIMIT 5`, pr, e, id)
		if len(rows) > 0 {
			list := []map[string]any{}
			for _, row := range rows {
				list = append(list, map[string]any{"value": row["value"], "n": num(row["n"])})
			}
			tags[t.name] = list
		}
	}
	hist := []map[string]any{}
	hr, _ := a.db().QueryContext(ctx, `SELECT at, kind, coalesce(actor,''), coalesce(detail_json,'{}') FROM issue_history WHERE issue_id = ? AND environment = ? ORDER BY at DESC LIMIT 50`, id, e)
	if hr != nil {
		for hr.Next() {
			var at, kind, actor, d string
			hr.Scan(&at, &kind, &actor, &d)
			var detail any
			json.Unmarshal([]byte(d), &detail)
			hist = append(hist, map[string]any{"at": at, "kind": kind, "actor": actor, "detail": detail})
		}
		hr.Close()
	}
	envs := []map[string]any{}
	vr, _ := a.db().QueryContext(ctx, `SELECT environment, status, events FROM issue_states WHERE issue_id = ? ORDER BY environment`, id)
	if vr != nil {
		for vr.Next() {
			var en, s string
			var n int64
			vr.Scan(&en, &s, &n)
			envs = append(envs, map[string]any{"name": en, "status": s, "events": n})
		}
		vr.Close()
	}
	releases := []string{}
	rr, _ := a.db().QueryContext(ctx, `SELECT version FROM releases WHERE project_id = ? ORDER BY seq DESC LIMIT 20`, pid(r))
	if rr != nil {
		for rr.Next() {
			var v string
			rr.Scan(&v)
			releases = append(releases, v)
		}
		rr.Close()
	}
	if series == nil {
		series = []store.Row{}
	}
	send(w, 200, map[string]any{"issue": issue, "state": state, "totals": totals, "series": series, "latest": latest, "recordings": recordings, "tags": tags, "history": hist, "environments": envs, "releases": releases})
}

func (a *API) events(w http.ResponseWriter, r *http.Request) {
	if !a.owned(w, r) {
		return
	}
	rows := a.q(r, `SELECT id, strftime(timestamp, '%Y-%m-%dT%H:%M:%S.%gZ') AS timestamp, message, release, user_id, occurrences,
		json_extract_string(properties, '$.request.url') AS url, json_extract_string(properties, '$.contexts.browser.name') AS browser
		FROM error_events WHERE project_id = ? AND environment = ? AND issue_id = ? ORDER BY timestamp DESC LIMIT 50`, uint64(pid(r)), env(r), r.PathValue("iid"))
	if rows == nil {
		rows = []store.Row{}
	}
	send(w, 200, map[string]any{"events": rows})
}

/* ── change state (14.7) ── */

func (a *API) edit(w http.ResponseWriter, r *http.Request) {
	if !a.owned(w, r) {
		return
	}
	var b struct {
		Environment string `json:"environment"`
		Status      string `json:"status"`     // resolved | unresolved | muted
		Resolution  string `json:"resolution"` // now | in_next_release | in_release
		Release     string `json:"release"`
		MuteHours   int    `json:"mute_hours"` // 0 = until unmuted
		Assignee    *int64 `json:"assignee"`   // a member's user id; 0 = nobody
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b); err != nil {
		send(w, 400, problem("invalid_body", "The change could not be read."))
		return
	}
	if b.Environment == "" {
		b.Environment = "production"
	}
	ctx, id, now := r.Context(), r.PathValue("iid"), iso(time.Now())
	who := ""
	if a.Who != nil {
		who = strconv.FormatInt(a.Who(r), 10)
	}
	log := func(kind string, d any) {
		j, _ := json.Marshal(d)
		a.db().ExecContext(ctx, `INSERT INTO issue_history (id, issue_id, environment, at, kind, actor, detail_json) VALUES (?, ?, ?, ?, ?, ?, ?)`, newID("ih_"), id, b.Environment, now, kind, who, string(j))
	}
	if b.Assignee != nil {
		if *b.Assignee == 0 {
			a.db().ExecContext(ctx, `UPDATE issues SET assignee_id = NULL WHERE id = ?`, id)
			log("unassigned", nil)
		} else {
			// only someone who can see this project
			var ok int
			a.db().QueryRowContext(ctx, `SELECT count(*) FROM memberships m JOIN projects p ON p.organisation_id = m.organisation_id WHERE p.id = ? AND m.user_id = ?`, pid(r), *b.Assignee).Scan(&ok)
			if ok == 0 {
				send(w, 400, problem("invalid_assignee", "Pick someone in this team."))
				return
			}
			a.db().ExecContext(ctx, `UPDATE issues SET assignee_id = ? WHERE id = ?`, *b.Assignee, id)
			log("assigned", map[string]int64{"user_id": *b.Assignee})
		}
		if b.Status == "" {
			send(w, 200, map[string]any{"ok": true})
			return
		}
	}
	switch b.Status {
	case "resolved":
		var fix any
		switch b.Resolution {
		case "in_release":
			if strings.TrimSpace(b.Release) == "" {
				send(w, 400, problem("invalid_change", "Pick the release that has the fix."))
				return
			}
			fix = strings.TrimSpace(b.Release)
		case "in_next_release":
			// the release that is newest now; only a newer one can carry the fix
			var latest string
			a.db().QueryRowContext(ctx, `SELECT version FROM releases WHERE project_id = ? ORDER BY seq DESC LIMIT 1`, pid(r)).Scan(&latest)
			fix = "after:" + latest
		default:
			b.Resolution = "now"
		}
		a.db().ExecContext(ctx, `UPDATE issue_states SET status = 'resolved', substatus = '', resolution = ?, resolved_release = ?, resolved_at = ?, resolved_by = ?, mute_until = NULL WHERE issue_id = ? AND environment = ?`,
			b.Resolution, fix, now, nullIf(who), id, b.Environment)
		log("resolved", map[string]any{"resolution": b.Resolution, "release": fix})
	case "muted":
		var until any
		if b.MuteHours > 0 {
			until = iso(time.Now().Add(time.Duration(b.MuteHours) * time.Hour))
		}
		a.db().ExecContext(ctx, `UPDATE issue_states SET status = 'muted', substatus = '', mute_until = ? WHERE issue_id = ? AND environment = ?`, until, id, b.Environment)
		log("muted", map[string]any{"until": until})
	case "unresolved":
		a.db().ExecContext(ctx, `UPDATE issue_states SET status = 'unresolved', substatus = 'ongoing', resolution = NULL, resolved_release = NULL, resolved_at = NULL, mute_until = NULL WHERE issue_id = ? AND environment = ?`, id, b.Environment)
		log("unresolved", nil)
	default:
		send(w, 400, problem("invalid_change", "Pick resolved, unresolved or muted."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func nullIf(s string) any {
	if s == "" {
		return nil
	}
	return s
}

/* ── setup: the DSN to paste, and what has arrived ── */

// DSNKey is the project's public DSN key, made on first use (for other packages).
func (a *API) DSNKey(ctx context.Context, project int64) string { return a.dsnKey(ctx, project) }

// dsnKey is the project's public DSN key, made on first use.
func (a *API) dsnKey(ctx context.Context, project int64) string {
	var k string
	err := a.db().QueryRowContext(ctx, `SELECT public_key FROM dsn_keys WHERE project_id = ? AND revoked_at IS NULL ORDER BY created_at LIMIT 1`, project).Scan(&k)
	if err == sql.ErrNoRows {
		b := make([]byte, 16)
		rand.Read(b)
		k = hex.EncodeToString(b)
		sum := sha256.Sum256([]byte(k))
		var org int64
		a.db().QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, project).Scan(&org)
		a.db().ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, name, prefix, key_hash) VALUES (?, ?, 'sentry_dsn', 'Error tracking DSN', ?, ?)`, project, org, k[:8], sum[:])
		a.db().ExecContext(ctx, `INSERT INTO dsn_keys (project_id, public_key, created_at) VALUES (?, ?, ?)`, project, k, iso(time.Now()))
	}
	return k
}

// test sends one sample error through the real Sentry endpoint (the same handler an SDK reaches),
// so the setup page can show it arriving: POST /api/projects/{id}/errors/test
func (a *API) test(w http.ResponseWriter, r *http.Request) {
	if a.mux == nil {
		send(w, 503, problem("unavailable", "Error capture is not running."))
		return
	}
	ctx := r.Context()
	k := a.dsnKey(ctx, pid(r))
	if k == "" {
		send(w, 500, problem("internal", "The DSN could not be read."))
		return
	}
	now := time.Now()
	ev := map[string]any{
		"event_id":    strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", ""),
		"timestamp":   float64(now.UnixMilli()) / 1000,
		"platform":    "javascript",
		"level":       "error",
		"environment": env(r),
		"exception": map[string]any{"values": []map[string]any{{
			"type":      "Error",
			"value":     "This is a test error. Your setup works.",
			"mechanism": map[string]any{"type": "generic", "handled": true},
			"stacktrace": map[string]any{"frames": []map[string]any{
				{"filename": "app/setup.js", "function": "sendTestError", "lineno": 12, "colno": 9, "in_app": true, "context_line": "  throw new Error('This is a test error. Your setup works.')"},
			}},
		}}},
		"tags": map[string]string{"test": "true"},
		"sdk":  map[string]any{"name": "platform.test", "version": "1.0.0"},
	}
	body, _ := json.Marshal(ev)
	req := httptest.NewRequestWithContext(ctx, "POST", fmt.Sprintf("/api/%d/store/?sentry_key=%s", pid(r), url.QueryEscape(k)), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		send(w, 502, problem("test_failed", "The test error was not accepted: "+strings.TrimSpace(rec.Body.String())))
		return
	}
	send(w, 200, map[string]any{"ok": true, "id": ev["event_id"]})
}

func (a *API) setup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	k := a.dsnKey(ctx, pid(r))
	u, _ := url.Parse(a.BaseURL)
	dsn := fmt.Sprintf("%s://%s@%s/%d", u.Scheme, k, u.Host, pid(r))
	counters := []map[string]any{}
	cr, _ := a.db().QueryContext(ctx, `SELECT kind, sum(n) FROM ingest_counters WHERE project_id = ? AND day >= ? GROUP BY 1 ORDER BY 2 DESC`, pid(r), time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02"))
	if cr != nil {
		for cr.Next() {
			var kind string
			var n int64
			cr.Scan(&kind, &n)
			counters = append(counters, map[string]any{"kind": kind, "n": n})
		}
		cr.Close()
	}
	var issues int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM issues WHERE project_id = ?`, pid(r)).Scan(&issues)
	send(w, 200, map[string]any{"dsn": dsn, "skipped_7d": counters, "issues": issues})
}

// decoded reads a JSON column: the driver may hand back text or an already-decoded value.
func decoded(v any) any {
	switch x := v.(type) {
	case string:
		var out any
		if json.Unmarshal([]byte(x), &out) == nil {
			return out
		}
		return nil
	case []byte:
		var out any
		if json.Unmarshal(x, &out) == nil {
			return out
		}
		return nil
	}
	return v
}

/* ── source maps (14.6): upload with a project key or a session, idempotent on Debug ID ── */

func (a *API) upload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		send(w, 400, problem("invalid_upload", "Send the map as multipart form data, in a field called map."))
		return
	}
	f, hdr, err := r.FormFile("map")
	if err != nil {
		if f, hdr, err = r.FormFile("file"); err != nil {
			send(w, 400, problem("invalid_upload", "Send the map in a field called map."))
			return
		}
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		send(w, 400, problem("invalid_upload", "The map could not be read."))
		return
	}
	release := strings.TrimSpace(r.FormValue("release"))
	fileURL := strings.TrimSpace(r.FormValue("url"))
	debugID := strings.TrimSpace(r.FormValue("debug_id"))
	if debugID == "" && DebugIDOf(body) == "" && (release == "" || fileURL == "") {
		send(w, 400, problem("invalid_upload", "Say which file this maps: a debug_id, or a release and the minified file's url (like ~/assets/app.js)."))
		return
	}
	id, existed, err := a.Maps.Save(r.Context(), pid(r), body, debugID, release, fileURL, hdr.Filename)
	switch {
	case err == ErrConflict:
		send(w, 409, problem("conflict", err.Error()+". Rebuild so the file gets a new Debug ID."))
	case err != nil:
		send(w, 400, problem("invalid_upload", err.Error()))
	case existed:
		send(w, 200, map[string]any{"id": id, "already_uploaded": true})
	default:
		send(w, 201, map[string]any{"id": id})
	}
}

func (a *API) listMaps(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, coalesce(debug_id,''), release, url, file_name, size, sources, created_at, coalesce(last_used_at,'') FROM sourcemaps WHERE project_id = ? ORDER BY created_at DESC LIMIT 500`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Source maps could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, dbg, rel, u, name, created, used string
		var size, sources int64
		rows.Scan(&id, &dbg, &rel, &u, &name, &size, &sources, &created, &used)
		out = append(out, map[string]any{"id": id, "debug_id": dbg, "release": rel, "url": u, "file_name": name, "size": size, "sources": sources, "created_at": created, "last_used_at": used})
	}
	send(w, 200, map[string]any{"sourcemaps": out})
}

func (a *API) removeMap(w http.ResponseWriter, r *http.Request) {
	a.db().ExecContext(r.Context(), `DELETE FROM sourcemaps WHERE id = ? AND project_id = ?`, r.PathValue("smid"), pid(r))
	send(w, 200, map[string]bool{"ok": true})
}
