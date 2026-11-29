package replay

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Guard checks the caller's role on the project in the path.
type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

// Mount adds the app's replay routes (11.7). Watching a recording is logged (SR-11).
func (s *Service) Mount(mux *http.ServeMux, guard Guard, who func(*http.Request) int64, role func(*http.Request) string) {
	s.init()
	s.mountCollab(mux, guard, who, role)
	p := "/api/projects/{id}/replays"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("GET "+p+"/{sid}", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		slog.Info("audit", "action", "replay_viewed", "project_id", pid(r), "session_id", r.PathValue("sid"), "by", who(r))
		s.detail(w, r)
	}))
	mux.HandleFunc("GET "+p+"/{sid}/chunks/{file}", guard("viewer", s.chunkFile))
	mux.HandleFunc("DELETE "+p+"/{sid}", guard("admin", func(w http.ResponseWriter, r *http.Request) {
		n, err := s.Delete(r.Context(), pid(r), []string{r.PathValue("sid")})
		if err != nil {
			send(w, 500, problem("internal", "The recording could not be deleted."))
			return
		}
		slog.Info("audit", "action", "replay_deleted", "project_id", pid(r), "session_id", r.PathValue("sid"), "by", who(r))
		send(w, 200, map[string]any{"deleted": n})
	}))
	mux.HandleFunc("GET /api/projects/{id}/heatmaps", guard("viewer", s.heatmap))
	mux.HandleFunc("GET /api/projects/{id}/replay-settings", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		rules, err := s.RulesFor(r.Context(), pid(r))
		if err != nil {
			send(w, 500, problem("internal", "Replay settings could not be read."))
			return
		}
		send(w, 200, rules)
	}))
	mux.HandleFunc("PATCH /api/projects/{id}/replay-settings", guard("admin", func(w http.ResponseWriter, r *http.Request) {
		cur, _ := s.RulesFor(r.Context(), pid(r))
		var in map[string]json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			send(w, 400, problem("invalid_body", "Send the settings as JSON."))
			return
		}
		// only what is sent changes; unknown keys are refused, so a typo is never silently ignored
		for k, v := range in {
			var err error
			switch k {
			case "enabled":
				err = json.Unmarshal(v, &cur.Enabled)
			case "sample_rate":
				err = json.Unmarshal(v, &cur.SampleRate)
			case "min_duration_ms":
				err = json.Unmarshal(v, &cur.MinDurationMs)
			case "retention_days":
				err = json.Unmarshal(v, &cur.RetentionDays)
			case "url_block_list":
				err = json.Unmarshal(v, &cur.URLBlockList)
			case "url_triggers":
				err = json.Unmarshal(v, &cur.URLTriggers)
			case "heatmaps":
				err = json.Unmarshal(v, &cur.Heatmaps)
			default:
				send(w, 400, map[string]any{"code": "unknown_setting", "message": "There is no replay setting called " + k + ".", "field": k})
				return
			}
			if err != nil {
				send(w, 400, map[string]any{"code": "invalid_value", "message": "That value does not fit " + k + ".", "field": k})
				return
			}
		}
		switch {
		case cur.SampleRate < 0 || cur.SampleRate > 1:
			send(w, 400, map[string]any{"code": "invalid_value", "message": "The share of sessions to record is between 0% and 100%.", "field": "sample_rate"})
			return
		case cur.MinDurationMs < 0 || cur.MinDurationMs > 15000:
			send(w, 400, map[string]any{"code": "invalid_value", "message": "The shortest recording kept is between 0 and 15 seconds.", "field": "min_duration_ms"})
			return
		case cur.RetentionDays < 1 || cur.RetentionDays > 3650:
			send(w, 400, map[string]any{"code": "invalid_value", "message": "Recordings are kept between 1 and 3,650 days.", "field": "retention_days"})
			return
		case s.MaxRetentionDays > 0 && cur.RetentionDays > s.MaxRetentionDays:
			send(w, 400, map[string]any{"code": "invalid_value", "message": fmt.Sprintf("On the free server, recordings are kept up to %d days. Keep your own copy, or run Clearlook yourself, to keep them longer.", s.MaxRetentionDays), "field": "retention_days"})
			return
		case len(cur.URLBlockList) > 50 || len(cur.URLTriggers) > 50:
			send(w, 400, map[string]any{"code": "invalid_value", "message": "Up to 50 addresses in each list.", "field": "url_block_list"})
			return
		}
		b, _ := json.Marshal(cur)
		if _, err := s.Meta.ExecContext(r.Context(), `UPDATE projects SET settings = json_set(settings, '$.replay', json(?)), updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, string(b), pid(r)); err != nil {
			send(w, 500, problem("internal", "Replay settings could not be saved."))
			return
		}
		slog.Info("audit", "action", "replay_settings_changed", "project_id", pid(r), "by", who(r))
		send(w, 200, cur)
	}))
}

/* ── the list (11.8): answered from chunk rows and the events table, never from chunks ── */

type session struct {
	ID          string    `json:"session_id"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Duration    int64     `json:"duration_ms"`
	Active      int64     `json:"active_ms"`
	Clicks      int64     `json:"clicks"`
	Keys        int64     `json:"keypresses"`
	Errors      int64     `json:"console_errors"`
	Rage        int64     `json:"rage_clicks"`
	Dead        int64     `json:"dead_clicks"`
	FirstURL    string    `json:"first_url"`
	Pages       int64     `json:"pages"`
	Chunks      int64     `json:"chunks"`
	Bytes       int64     `json:"bytes"`
	Snapshot    bool      `json:"has_full_snapshot"`
	Stop        string    `json:"stop_reason"`
	UserID      string    `json:"user_id"`
	Country     string    `json:"country"`
	Browser     string    `json:"browser"`
	OS          string    `json:"os"`
	Device      string    `json:"device"`
	EventsCount int64     `json:"events"`
}

const sessionSelect = `
	WITH s AS (
		SELECT session_id, min(first_ts) AS start, max(last_ts) AS stop, sum(active_ms) AS active,
		       sum(clicks) AS clicks, sum(keypresses) AS keys, sum(console_errors) AS errors,
		       sum(rage_clicks) AS rage, sum(dead_clicks) AS dead,
		       arg_min(first_url, first_ts) FILTER (WHERE first_url <> '') AS first_url,
		       len(list_distinct(flatten(list(urls)))) AS pages,
		       count(*) AS chunks, sum(bytes) AS bytes, bool_or(full_snapshot) AS snap,
		       max(stop_reason) AS stop_reason
		FROM replay_chunks WHERE project_id = $1 %s GROUP BY session_id
	), e AS (
		SELECT session_id, max(user_id) AS user_id, arg_max(country_code, timestamp) AS country,
		       arg_max(browser, timestamp) AS browser, arg_max(os, timestamp) AS os,
		       arg_max(device_type, timestamp) AS device, count(*) AS n
		FROM events WHERE project_id = $1 AND session_id IN (SELECT session_id FROM s) GROUP BY session_id
	)
	SELECT s.session_id, s.start, s.stop, s.active, s.clicks, s.keys, s.errors, s.rage, s.dead,
	       coalesce(s.first_url, ''), s.pages, s.chunks, s.bytes, s.snap, coalesce(s.stop_reason, ''),
	       coalesce(e.user_id, ''), coalesce(e.country, ''), coalesce(e.browser, ''), coalesce(e.os, ''), coalesce(e.device, ''), coalesce(e.n, 0)
	FROM s LEFT JOIN e USING (session_id)`

func scanSession(rows *sql.Rows) (session, error) {
	var x session
	err := rows.Scan(&x.ID, &x.Start, &x.End, &x.Active, &x.Clicks, &x.Keys, &x.Errors, &x.Rage, &x.Dead,
		&x.FirstURL, &x.Pages, &x.Chunks, &x.Bytes, &x.Snapshot, &x.Stop,
		&x.UserID, &x.Country, &x.Browser, &x.OS, &x.Device, &x.EventsCount)
	x.Duration = x.End.Sub(x.Start).Milliseconds()
	return x, err
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	args := []any{pid(r)}
	add := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	var where []string
	if v := q.Get("from"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			where = append(where, "last_ts >= "+add(t.UTC()))
		}
	}
	if v := q.Get("to"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			where = append(where, "first_ts < "+add(t.UTC()))
		}
	}
	filter := ""
	if len(where) > 0 {
		filter = "AND " + strings.Join(where, " AND ")
	}
	var having []string
	if v, err := strconv.ParseInt(q.Get("min_duration"), 10, 64); err == nil && v > 0 {
		having = append(having, "epoch_ms(s.stop) - epoch_ms(s.start) >= "+add(v))
	}
	if v := strings.TrimSpace(q.Get("url")); v != "" {
		having = append(having, "s.session_id IN (SELECT session_id FROM replay_chunks WHERE project_id = $1 AND array_to_string(urls, ' ') ILIKE "+add("%"+v+"%")+")")
	}
	if q.Get("errors") == "1" {
		having = append(having, "s.errors > 0")
	}
	if q.Get("frustrated") == "1" {
		having = append(having, "(s.rage + s.dead) > 0")
	}
	if v := strings.TrimSpace(q.Get("user")); v != "" {
		having = append(having, "coalesce(e.user_id, '') ILIKE "+add("%"+v+"%"))
	}
	// one collection (SR-30): its recordings, from the meta store
	if v := q.Get("collection"); v != "" {
		ids, _ := json.Marshal(s.inCollection(r, pid(r), v))
		having = append(having, "list_contains(from_json("+add(string(ids))+", '[\"VARCHAR\"]'), s.session_id)")
	}
	// one person exactly (SR-38): their own sessions, and earlier ones on a device they signed in on
	if v := strings.TrimSpace(q.Get("person")); v != "" {
		x := add(v)
		having = append(having, `s.session_id IN (SELECT session_id FROM events WHERE project_id = $1 AND session_id <> '' AND (user_id = `+x+` OR device_id = `+x+`
			OR device_id IN (SELECT DISTINCT device_id FROM events WHERE project_id = $1 AND user_id = `+x+` AND device_id <> '')))`)
	}
	sql := fmt.Sprintf(sessionSelect, filter)
	if len(having) > 0 {
		sql += " WHERE " + strings.Join(having, " AND ")
	}
	order := map[string]string{"start": "s.start DESC", "duration": "epoch_ms(s.stop) - epoch_ms(s.start) DESC", "active": "s.active DESC", "errors": "s.errors DESC, s.start DESC", "frustration": "s.rage + s.dead DESC, s.start DESC"}[q.Get("sort")]
	if order == "" {
		order = "s.start DESC"
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	sql += fmt.Sprintf(" ORDER BY %s LIMIT %d OFFSET %d", order, limit+1, max(0, offset))
	rows, err := s.Events.QueryContext(r.Context(), sql, args...)
	if err != nil {
		slog.Error("replay list failed", "err", err)
		send(w, 500, problem("query_failed", "Recordings could not be listed."))
		return
	}
	defer rows.Close()
	out := []session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			slog.Error("replay list scan failed", "err", err)
			continue
		}
		out = append(out, x)
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	rules, _ := s.RulesFor(r.Context(), pid(r))
	send(w, 200, map[string]any{"recordings": out, "more": more, "enabled": rules.Enabled})
}

/* ── one recording: its details, the chunks to load in order, the analytics events, why it may be partial ── */

func (s *Service) detail(w http.ResponseWriter, r *http.Request) {
	s.detailOf(w, r, pid(r), r.PathValue("sid"), false)
}

// detailOf answers for one recording. public (a share link) leaves out who it was and event properties.
func (s *Service) detailOf(w http.ResponseWriter, r *http.Request, project int64, sid string, public bool) {
	if !uuidRe.MatchString(sid) {
		send(w, 404, problem("not_found", "This recording does not exist."))
		return
	}
	rows, err := s.Events.QueryContext(r.Context(), fmt.Sprintf(sessionSelect, "AND session_id = $2"), project, sid)
	if err != nil {
		send(w, 500, problem("query_failed", "The recording could not be read."))
		return
	}
	var x *session
	for rows.Next() {
		v, err := scanSession(rows)
		if err == nil {
			x = &v
		}
	}
	rows.Close()
	if x == nil {
		send(w, 404, problem("not_found", "This recording does not exist, or it was deleted."))
		return
	}
	type chunk struct {
		File   string    `json:"file"`
		Window string    `json:"window_id"`
		Seq    int       `json:"seq"`
		First  time.Time `json:"first"`
		Last   time.Time `json:"last"`
	}
	chunks := []chunk{}
	cr, err := s.Events.QueryContext(r.Context(), `SELECT file, window_id, seq, first_ts, last_ts FROM replay_chunks WHERE project_id = $1 AND session_id = $2 ORDER BY first_ts, window_id, seq`, project, sid)
	if err == nil {
		for cr.Next() {
			var c chunk
			if cr.Scan(&c.File, &c.Window, &c.Seq, &c.First, &c.Last) == nil {
				chunks = append(chunks, c)
			}
		}
		cr.Close()
	}
	type ev struct {
		Event string    `json:"event"`
		At    time.Time `json:"timestamp"`
		Path  string    `json:"pathname"`
		Props string    `json:"properties"`
	}
	events := []ev{}
	er, err := s.Events.QueryContext(r.Context(), `SELECT event, timestamp, pathname, CAST(properties AS VARCHAR) FROM events
		WHERE project_id = $1 AND session_id = $2 AND event <> 'replay_health' ORDER BY timestamp LIMIT 1000`, project, sid)
	if err == nil {
		for er.Next() {
			var e ev
			if er.Scan(&e.Event, &e.At, &e.Path, &e.Props) == nil {
				if len(e.Props) > 2000 {
					e.Props = e.Props[:2000]
				}
				events = append(events, e)
			}
		}
		er.Close()
	}
	// the recorder's own health events say why a recording may be partial (11.12)
	health := []string{}
	hr, err := s.Events.QueryContext(r.Context(), `SELECT DISTINCT json_extract_string(properties, '$.reason') FROM events
		WHERE project_id = $1 AND session_id = $2 AND event = 'replay_health'`, project, sid)
	if err == nil {
		for hr.Next() {
			var h sql.NullString
			if hr.Scan(&h) == nil && h.Valid {
				health = append(health, h.String)
			}
		}
		hr.Close()
	}
	if public {
		x.UserID, x.Country = "", ""
		for i := range events {
			events[i].Props = "{}"
		}
	}
	send(w, 200, map[string]any{"recording": x, "chunks": chunks, "events": events, "health": health})
}

func (s *Service) chunkFile(w http.ResponseWriter, r *http.Request) {
	s.chunkOf(w, r, pid(r), r.PathValue("sid"), r.PathValue("file"))
}

func (s *Service) chunkOf(w http.ResponseWriter, r *http.Request, project int64, sid, file string) {
	if !uuidRe.MatchString(sid) || strings.ContainsAny(file, `/\`) || !strings.HasSuffix(file, ".json.zst") {
		send(w, 404, problem("not_found", "This part of the recording does not exist."))
		return
	}
	// the file must be one this project's rows name: a path is never trusted on its own
	var n int
	s.Events.QueryRowContext(r.Context(), `SELECT count(*) FROM replay_chunks WHERE project_id = $1 AND session_id = $2 AND file = $3`, project, sid, file).Scan(&n)
	if n == 0 {
		send(w, 404, problem("not_found", "This part of the recording does not exist."))
		return
	}
	b, err := s.readChunk(r.Context(), project, sid, file)
	if err != nil {
		send(w, 404, problem("not_found", "This part of the recording is missing."))
		return
	}
	raw, err := s.dec.DecodeAll(b, nil)
	if err != nil {
		send(w, 500, problem("corrupt", "This part of the recording could not be read."))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=3600") // a chunk never changes once written
	w.Write(raw)
}

/* ── deletion and retention (11.6) ── */

// Delete removes recordings: their folders on disk, then their rows.
func (s *Service) Delete(ctx context.Context, projectID int64, sessions []string) (int, error) {
	n := 0
	for _, sid := range sessions {
		if !uuidRe.MatchString(sid) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.Dir, strconv.FormatInt(projectID, 10), sid)); err != nil {
			return n, err
		}
		if err := s.dropArchived(ctx, projectID, sid); err != nil {
			return n, err
		}
		if _, err := s.Events.ExecContext(ctx, `DELETE FROM replay_chunks WHERE project_id = $1 AND session_id = $2`, projectID, sid); err != nil {
			return n, err
		}
		for _, q := range []string{`DELETE FROM replay_shares WHERE project_id = ? AND session_id = ?`, `DELETE FROM replay_comments WHERE project_id = ? AND session_id = ?`,
			`DELETE FROM replay_collection_items WHERE session_id = ? AND collection_id IN (SELECT id FROM replay_collections WHERE project_id = ?)`} {
			if strings.Contains(q, "collection_items") {
				s.Meta.ExecContext(ctx, q, sid, projectID)
			} else {
				s.Meta.ExecContext(ctx, q, projectID, sid)
			}
		}
		s.mu.Lock()
		delete(s.budget, fmt.Sprintf("%d/%s", projectID, sid))
		s.mu.Unlock()
		n++
	}
	return n, nil
}

// Sweep applies each project's retention: recordings whose last chunk is older are deleted, then
// folders with no rows at all (a crash between file and row) are removed. Run once a day.
func (s *Service) Sweep(ctx context.Context) {
	s.init()
	prs, err := s.Meta.QueryContext(ctx, `SELECT id FROM projects`)
	if err != nil {
		return
	}
	var ids []int64
	for prs.Next() {
		var id int64
		if prs.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	prs.Close()
	total := 0
	for _, id := range ids {
		rules, err := s.RulesFor(ctx, id)
		if err != nil {
			continue
		}
		rows, err := s.Events.QueryContext(ctx, `SELECT session_id FROM replay_chunks WHERE project_id = $1 GROUP BY session_id
			HAVING max(last_ts) < now() - to_days(CAST($2 AS INTEGER))`, id, rules.RetentionDays)
		if err != nil {
			continue
		}
		var old []string
		for rows.Next() {
			var sid string
			if rows.Scan(&sid) == nil {
				old = append(old, sid)
			}
		}
		rows.Close()
		n, _ := s.Delete(ctx, id, old)
		total += n
		// orphans: folders older than a day that no row names
		dir := filepath.Join(s.Dir, strconv.FormatInt(id, 10))
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if !e.IsDir() || !uuidRe.MatchString(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil || time.Since(info.ModTime()) < 24*time.Hour {
				continue
			}
			var c int
			s.Events.QueryRowContext(ctx, `SELECT count(*) FROM replay_chunks WHERE project_id = $1 AND session_id = $2`, id, e.Name()).Scan(&c)
			if c == 0 {
				os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	if total > 0 {
		slog.Info("replay retention", "deleted", total)
	}
}
