package uptime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/probe"
	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/store"
)

// Guard wraps a handler with the project check: need is the least role ("viewer", "editor", "admin").
type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// Mount adds the uptime routes (PRD 26.11) and the public heartbeat URL.
func (s *Service) Mount(mux *http.ServeMux, guard Guard, baseURL string) {
	p := "/api/projects/{id}/monitors"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("POST "+p, guard("editor", s.create(baseURL)))
	mux.HandleFunc("POST "+p+"/test", guard("editor", s.test))
	mux.HandleFunc("GET "+p+"/{mid}", guard("viewer", s.detail))
	mux.HandleFunc("PATCH "+p+"/{mid}", guard("editor", s.edit))
	mux.HandleFunc("DELETE "+p+"/{mid}", guard("editor", s.remove))
	mux.HandleFunc("POST "+p+"/{mid}/pause", guard("editor", s.setPaused(true)))
	mux.HandleFunc("POST "+p+"/{mid}/resume", guard("editor", s.setPaused(false)))
	mux.HandleFunc("POST "+p+"/{mid}/check-now", guard("editor", s.checkNow))
	mux.HandleFunc("POST "+p+"/{mid}/rotate-url", guard("editor", s.rotate(baseURL)))
	mux.HandleFunc("GET "+p+"/{mid}/response-times", guard("viewer", s.responseTimes))

	// heartbeats: public, keyless, short; an unknown token is a bare 404 (26.11)
	for _, suffix := range []string{"", "/start", "/fail"} {
		kind := map[string]string{"": "success", "/start": "start", "/fail": "fail"}[suffix]
		h := s.ping(kind)
		mux.HandleFunc("GET /hb/{token}"+suffix, h)
		mux.HandleFunc("POST /hb/{token}"+suffix, h)
		mux.HandleFunc("HEAD /hb/{token}"+suffix, h)
	}
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string, field ...string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if len(field) > 0 {
		m["field"] = field[0]
	}
	return m
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

// owned reads a monitor that belongs to the project in the path; anything else is not found.
func (s *Service) owned(w http.ResponseWriter, r *http.Request) (monitor, bool) {
	m, err := s.get(r.Context(), r.PathValue("mid"))
	if err != nil || m.ProjectID != pid(r) {
		send(w, 404, problem("not_found", "That monitor does not exist."))
		return m, false
	}
	return m, true
}

/* ── list: one row per monitor with its state and 90 day blocks ── */

type day struct {
	Day    string  `json:"day"`
	Status string  `json:"status"` // none | up | partial | down
	Uptime float64 `json:"uptime"`
	DownS  int     `json:"down_s"`
	Checks int     `json:"checks"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.db().QueryContext(ctx, `SELECT m.id, m.name, m.type, m.target, m.interval_s, m.tags, m.paused, m.created_at,
		coalesce(st.status, 'pending'), coalesce(st.since, m.created_at), st.last_check_at, st.last_ms, st.last_error, st.cert_expires_at, st.domain_expires_at
		FROM monitors m LEFT JOIN monitor_state st ON st.monitor_id = m.id WHERE m.project_id = ? ORDER BY m.created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Monitors could not be read."))
		return
	}
	type item struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Type      string   `json:"type"`
		Target    string   `json:"target"`
		IntervalS int      `json:"interval_s"`
		Tags      []string `json:"tags"`
		Paused    bool     `json:"paused"`
		CreatedAt string   `json:"created_at"`
		Status    string   `json:"status"`
		Since     string   `json:"since"`
		LastCheck *string  `json:"last_check_at"`
		LastMs    *int64   `json:"last_ms"`
		LastError *string  `json:"last_error"`
		CertExp   *string  `json:"cert_expires_at"`
		DomainExp *string  `json:"domain_expires_at"`
		Uptime90  *float64 `json:"uptime_90d"`
		Days      []day    `json:"days"`
	}
	var items []item
	for rows.Next() {
		var it item
		var tags string
		var paused int
		var last, lerr, cert, dom sql.NullString
		var lms sql.NullInt64
		rows.Scan(&it.ID, &it.Name, &it.Type, &it.Target, &it.IntervalS, &tags, &paused, &it.CreatedAt, &it.Status, &it.Since, &last, &lms, &lerr, &cert, &dom)
		json.Unmarshal([]byte(tags), &it.Tags)
		if it.Tags == nil {
			it.Tags = []string{}
		}
		it.Paused = paused == 1
		if it.Paused {
			it.Status = "paused"
		}
		it.LastCheck, it.LastError, it.CertExp, it.DomainExp = strp(last), strp(lerr), strp(cert), strp(dom)
		if lms.Valid {
			it.LastMs = &lms.Int64
		}
		items = append(items, it)
	}
	rows.Close()
	if items == nil {
		items = []item{}
	}
	for i := range items {
		created, _ := time.Parse(time.RFC3339Nano, items[i].CreatedAt)
		items[i].Days = s.days(ctx, items[i].ID, created, 90)
		// a check that has not run yet has no uptime to show, not 100%
		if items[i].Status != "pending" {
			items[i].Uptime90 = s.uptime(ctx, items[i].ID, created, 90*24*time.Hour)
		}
	}
	send(w, 200, map[string]any{"monitors": items})
}

// days: one block per day, newest last. A day's colour comes from outage time, not check counts,
// so it does not depend on the interval (26.10).
func (s *Service) days(ctx context.Context, id string, created time.Time, n int) []day {
	end := now().Truncate(24 * time.Hour).Add(24 * time.Hour)
	start := end.Add(-time.Duration(n) * 24 * time.Hour)
	out := make([]day, n)
	for i := range out {
		d := start.Add(time.Duration(i) * 24 * time.Hour)
		out[i] = day{Day: d.Format("2006-01-02"), Status: "none", Uptime: 0}
	}
	checks := map[string]int{}
	if res, err := s.Events.Query(ctx, []store.Plan{{SQL: `SELECT strftime(date_trunc('day', ts), '%Y-%m-%d') AS d, count(*) AS n FROM uptime_checks WHERE monitor_id = ? AND ts >= ? GROUP BY 1`, Args: []any{id, start}}}, store.Limits{Timeout: 5 * time.Second}); err == nil {
		for _, row := range res[0] {
			checks[fmt.Sprint(row["d"])] = toInt(row["n"])
		}
	}
	downs := s.outageSpans(ctx, id, start)
	for i := range out {
		ds := start.Add(time.Duration(i) * 24 * time.Hour)
		de := ds.Add(24 * time.Hour)
		from := maxTime(ds, created)
		to := minTime(de, now())
		if !to.After(from) {
			continue
		}
		down := overlap(downs, from, to)
		total := to.Sub(from)
		out[i].Checks = checks[out[i].Day]
		out[i].DownS = int(down.Seconds())
		out[i].Uptime = round(100 * (1 - down.Seconds()/total.Seconds()))
		switch {
		case out[i].Checks == 0 && down == 0:
			out[i].Status = "none"
		case down == 0:
			out[i].Status = "up"
		case down < total/2:
			out[i].Status = "partial"
		default:
			out[i].Status = "down"
		}
	}
	return out
}

type span struct{ from, to time.Time }

func (s *Service) outageSpans(ctx context.Context, id string, since time.Time) []span {
	rows, err := s.db().QueryContext(ctx, `SELECT started_at, ended_at FROM uptime_outages WHERE monitor_id = ? AND false_alarm = 0 AND (ended_at IS NULL OR ended_at > ?)`, id, iso(since))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []span
	for rows.Next() {
		var a string
		var b sql.NullString
		rows.Scan(&a, &b)
		f, _ := time.Parse(time.RFC3339Nano, a)
		t := now()
		if b.Valid {
			t, _ = time.Parse(time.RFC3339Nano, b.String)
		}
		out = append(out, span{f, t})
	}
	return out
}

func overlap(spans []span, from, to time.Time) time.Duration {
	var d time.Duration
	for _, s := range spans {
		a, b := maxTime(s.from, from), minTime(s.to, to)
		if b.After(a) {
			d += b.Sub(a)
		}
	}
	return d
}

// uptime over a window ending now, from outage time; nil before the monitor has run at all.
func (s *Service) uptime(ctx context.Context, id string, created time.Time, w time.Duration) *float64 {
	from := maxTime(now().Add(-w), created)
	if !now().After(from) {
		return nil
	}
	down := overlap(s.outageSpans(ctx, id, from), from, now())
	v := round(100 * (1 - down.Seconds()/now().Sub(from).Seconds()))
	return &v
}

/* ── detail ── */

func (s *Service) detail(w http.ResponseWriter, r *http.Request) {
	m, ok := s.owned(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	created, _ := time.Parse(time.RFC3339Nano, m.CreatedAt)
	state := map[string]any{"status": "pending"}
	var st, since string
	var last, lerr, cert, dom, due sql.NullString
	var lms sql.NullInt64
	if s.db().QueryRowContext(ctx, `SELECT status, since, last_check_at, last_ms, last_error, cert_expires_at, domain_expires_at, next_due_at FROM monitor_state WHERE monitor_id = ?`, m.ID).
		Scan(&st, &since, &last, &lms, &lerr, &cert, &dom, &due) == nil {
		state = map[string]any{"status": st, "since": since, "last_check_at": strp(last), "last_ms": intp(lms), "last_error": strp(lerr),
			"cert_expires_at": strp(cert), "domain_expires_at": strp(dom), "next_due_at": strp(due)}
	}
	if m.Paused {
		state["status"] = "paused"
	}
	windows := map[string]*float64{}
	for k, d := range map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour} {
		if state["status"] != "pending" {
			windows[k] = s.uptime(ctx, m.ID, created, d)
		} else {
			windows[k] = nil
		}
	}
	var outages []map[string]any
	rows, _ := s.db().QueryContext(ctx, `SELECT id, started_at, confirmed_at, ended_at, cause, summary, evidence FROM uptime_outages WHERE monitor_id = ? AND false_alarm = 0 ORDER BY started_at DESC LIMIT 50`, m.ID)
	if rows != nil {
		for rows.Next() {
			var id, sa, ca, cause, summary, ev string
			var ea sql.NullString
			rows.Scan(&id, &sa, &ca, &ea, &cause, &summary, &ev)
			var evidence any
			json.Unmarshal([]byte(ev), &evidence)
			outages = append(outages, map[string]any{"id": id, "started_at": sa, "confirmed_at": ca, "ended_at": strp(ea), "cause": cause, "summary": summary, "evidence": evidence})
		}
		rows.Close()
	}
	if outages == nil {
		outages = []map[string]any{}
	}
	var cfg any
	json.Unmarshal(m.Config, &cfg)
	send(w, 200, map[string]any{
		"monitor": map[string]any{"id": m.ID, "name": m.Name, "type": m.Type, "target": m.Target, "config": cfg, "interval_s": m.IntervalS,
			"timeout_ms": m.TimeoutMs, "retries": m.Retries, "degraded_ms": intp(m.DegradedMs), "paused": m.Paused, "created_at": m.CreatedAt},
		"state": state, "uptime": windows, "outages": outages, "days": s.days(ctx, m.ID, created, 90),
	})
}

func (s *Service) responseTimes(w http.ResponseWriter, r *http.Request) {
	m, ok := s.owned(w, r)
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 || hours > 24*90 {
		hours = 24
	}
	since := now().Add(-time.Duration(hours) * time.Hour)
	var plan store.Plan
	if hours <= 48 {
		// raw points up to two days
		plan = store.Plan{SQL: `SELECT strftime(ts, '%Y-%m-%dT%H:%M:%SZ') AS t, total_ms AS ms, dns_ms, connect_ms, tls_ms, ttfb_ms, ok, status
			FROM uptime_checks WHERE project_id = ? AND monitor_id = ? AND ts >= ? AND heartbeat_kind != 'start' ORDER BY ts`, Args: []any{uint64(m.ProjectID), m.ID, since}}
	} else {
		plan = store.Plan{SQL: `SELECT strftime(date_trunc('hour', ts), '%Y-%m-%dT%H:%M:%SZ') AS t, CAST(quantile_cont(total_ms, 0.5) AS INTEGER) AS ms,
			CAST(quantile_cont(total_ms, 0.95) AS INTEGER) AS p95, max(total_ms) AS max, bool_and(ok) AS ok, count(*) AS checks
			FROM uptime_checks WHERE project_id = ? AND monitor_id = ? AND ts >= ? AND heartbeat_kind != 'start' GROUP BY 1 ORDER BY 1`, Args: []any{uint64(m.ProjectID), m.ID, since}}
	}
	res, err := s.Events.Query(r.Context(), []store.Plan{plan}, store.Limits{Timeout: 10 * time.Second, MaxRows: 20000})
	if err != nil {
		send(w, 500, problem("query_failed", "Response times could not be read."))
		return
	}
	send(w, 200, map[string]any{"points": res[0], "raw": hours <= 48})
}

/* ── create, test, edit ── */

type input struct {
	Input      string          `json:"input"`
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Target     string          `json:"target"`
	IntervalS  int             `json:"interval_s"`
	TimeoutMs  int             `json:"timeout_ms"`
	Retries    *int            `json:"retries"`
	DegradedMs *int            `json:"degraded_ms"`
	Config     json.RawMessage `json:"config"`
	Tags       []string        `json:"tags"`
	WithExpiry *bool           `json:"with_expiry"` // a website also gets certificate and domain monitors (26.7)
}

var minInterval = map[string]int{"ssl": 3600, "domain": 6 * 3600, "heartbeat": 30}
var defaultInterval = map[string]int{"ssl": 86400, "domain": 86400}

func (in *input) resolve() error {
	if in.Type == "" || in.Target == "" {
		typ, target, err := probe.Guess(in.Input)
		if err != nil {
			return &fieldErr{"input", err.Error()}
		}
		if in.Type == "" {
			in.Type = typ
		}
		if in.Target == "" {
			in.Target = target
		}
	}
	switch in.Type {
	case "http", "api", "tcp", "ssl", "domain", "heartbeat", "ping":
	case "dns", "udp", "browser":
		return &fieldErr{"type", fmt.Sprintf("%s checks are not in this build yet.", in.Type)}
	default:
		return &fieldErr{"type", "Pick what kind of check this is."}
	}
	if in.IntervalS == 0 {
		in.IntervalS = defaultInterval[in.Type]
		if in.IntervalS == 0 {
			in.IntervalS = 60
		}
	}
	if min := max(minInterval[in.Type], 20); in.IntervalS < min {
		return &fieldErr{"interval_s", fmt.Sprintf("Check at most every %d seconds.", min)}
	}
	if in.TimeoutMs == 0 {
		in.TimeoutMs = map[string]int{"tcp": 5000, "domain": 15000, "ping": 5000}[in.Type]
		if in.TimeoutMs == 0 {
			in.TimeoutMs = 10000
		}
	}
	if in.Type != "heartbeat" && in.TimeoutMs >= in.IntervalS*1000 {
		return &fieldErr{"timeout_ms", "The timeout must be shorter than the time between checks. Lower the timeout or check less often."}
	}
	if in.Name == "" {
		in.Name = nameFor(in.Type, in.Target)
	}
	if len(in.Config) == 0 {
		in.Config = json.RawMessage("{}")
	}
	if in.Tags == nil {
		in.Tags = []string{}
	}
	return nil
}

func nameFor(typ, target string) string {
	host := target
	if i := strings.Index(host, "://"); i >= 0 {
		host = host[i+3:]
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "www."), "/")
	switch typ {
	case "ssl":
		return host + " certificate"
	case "domain":
		h := strings.Split(strings.Split(host, "/")[0], ".")
		if len(h) >= 2 {
			host = strings.Join(h[len(h)-2:], ".")
		}
		return host + " domain"
	case "heartbeat":
		return "Scheduled job"
	case "ping":
		return host + " ping"
	}
	return host
}

type fieldErr struct{ field, msg string }

func (e *fieldErr) Error() string { return e.msg }

// errFull: the shared instance's monitor limit (PRD 34.4.3)
type errFull struct{ msg string }

func (e errFull) Error() string { return e.msg }

// slowest: on the shared instance checks run every 5 minutes at most (quota.Defaults.MonitorMinS) (heartbeats are the job's own period)
func slowest(ctx context.Context, db *sql.DB, projectID int64, in *input) {
	if m := quota.MinInterval(ctx, db, projectID); m > 0 && in.Type != "heartbeat" && in.IntervalS < m {
		in.IntervalS = m
		if in.TimeoutMs >= m*1000 {
			in.TimeoutMs = m*1000 - 1000
		}
	}
}

func (s *Service) insert(ctx context.Context, projectID int64, in input, origin string) (string, error) {
	if ok, msg := quota.RoomInProject(ctx, s.db(), projectID, "monitors"); !ok {
		return "", errFull{msg}
	}
	slowest(ctx, s.db(), projectID, &in)
	id := NewID("mon_")
	tags, _ := json.Marshal(in.Tags)
	retries := 2
	if in.Retries != nil {
		retries = min(max(*in.Retries, 0), 5)
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO monitors (id, project_id, name, type, target, config, interval_s, timeout_ms, retries, degraded_ms, origin, tags, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, projectID, in.Name, in.Type, in.Target, string(in.Config), in.IntervalS, in.TimeoutMs, retries, in.DegradedMs, origin, string(tags), iso(now()), iso(now()))
	return id, err
}

func (s *Service) create(baseURL string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in input
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			send(w, 400, problem("invalid_body", "The form could not be read."))
			return
		}
		simple := in.Type == "" && in.Input != ""
		var fe *fieldErr
		if err := in.resolve(); errors.As(err, &fe) {
			send(w, 400, problem("invalid_monitor", fe.msg, fe.field))
			return
		}
		ctx := r.Context()
		id, err := s.insert(ctx, pid(r), in, "manual")
		var full errFull
		if errors.As(err, &full) {
			send(w, 403, problem("quota_reached", full.msg))
			return
		}
		if err != nil {
			send(w, 500, problem("internal", "The monitor could not be saved."))
			return
		}
		out := map[string]any{"id": id, "created": []string{id}}
		if in.Type == "heartbeat" {
			url, err := s.newToken(ctx, id, baseURL)
			if err != nil {
				send(w, 500, problem("internal", "The heartbeat address could not be made."))
				return
			}
			out["ping_url"] = url
		}
		if simple && in.Type == "http" && s.Created != nil {
			s.Created(ctx, pid(r), id, in.Name)
		}
		// a website typed into the one field also gets its certificate and domain watched
		if in.Type == "http" && strings.HasPrefix(in.Target, "https://") && (simple && (in.WithExpiry == nil || *in.WithExpiry)) {
			for _, typ := range []string{"ssl", "domain"} {
				extra := input{Type: typ, Target: in.Target, Tags: in.Tags}
				if extra.resolve() == nil {
					if xid, err := s.insert(ctx, pid(r), extra, "setup"); err == nil {
						out["created"] = append(out["created"].([]string), xid)
					}
				}
			}
		}
		// the first real check, so the answer is "Your website is up" and not "pending" (26.7)
		if in.Type != "heartbeat" {
			m, _ := s.get(ctx, id)
			res := probe.Run(ctx, m.probe())
			s.record(ctx, m, res, "")
			out["first"] = map[string]any{"ok": res.OK, "status": res.Status, "summary": res.Summary, "total_ms": res.TotalMs, "http_status": res.HTTPStatus}
			if !res.OK && strings.HasPrefix(in.Target, "https://") && (res.Cause == "tls" || res.Cause == "connect" || res.Cause == "timeout") {
				plain := input{Type: "http", Target: "http://" + strings.TrimPrefix(in.Target, "https://"), TimeoutMs: in.TimeoutMs}
				if r2 := probe.Run(ctx, probe.Monitor{Type: "http", Target: plain.Target, TimeoutMs: in.TimeoutMs}); r2.OK {
					out["hint"] = "Your site works but is not secure (no https). Visitors see a warning, and some browsers block it."
				}
			}
		}
		s.Wake()
		send(w, 201, out)
	}
}

func (s *Service) test(w http.ResponseWriter, r *http.Request) {
	var in input
	json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	var fe *fieldErr
	if err := in.resolve(); errors.As(err, &fe) {
		send(w, 400, problem("invalid_monitor", fe.msg, fe.field))
		return
	}
	if in.Type == "heartbeat" {
		send(w, 400, problem("invalid_monitor", "A heartbeat is tested by calling its address from your job."))
		return
	}
	res := probe.Run(r.Context(), probe.Monitor{Type: in.Type, Target: in.Target, Config: in.Config, TimeoutMs: in.TimeoutMs})
	send(w, 200, map[string]any{"type": in.Type, "target": in.Target, "name": in.Name, "result": res})
}

func (s *Service) edit(w http.ResponseWriter, r *http.Request) {
	m, ok := s.owned(w, r)
	if !ok {
		return
	}
	in := input{Name: m.Name, Type: m.Type, Target: m.Target, IntervalS: m.IntervalS, TimeoutMs: m.TimeoutMs, Config: m.Config}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	in.Type = m.Type // the kind of check never changes; make a new monitor instead
	var fe *fieldErr
	if err := in.resolve(); errors.As(err, &fe) {
		send(w, 400, problem("invalid_monitor", fe.msg, fe.field))
		return
	}
	slowest(r.Context(), s.db(), m.ProjectID, &in)
	tags, _ := json.Marshal(in.Tags)
	s.db().ExecContext(r.Context(), `UPDATE monitors SET name = ?, target = ?, config = ?, interval_s = ?, timeout_ms = ?, degraded_ms = ?, tags = ?, updated_at = ? WHERE id = ?`,
		in.Name, in.Target, string(in.Config), in.IntervalS, in.TimeoutMs, in.DegradedMs, string(tags), iso(now()), m.ID)
	s.Wake()
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	m, ok := s.owned(w, r)
	if !ok {
		return
	}
	s.db().ExecContext(r.Context(), `DELETE FROM monitors WHERE id = ?`, m.ID)
	s.Wake()
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) setPaused(p bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := s.owned(w, r)
		if !ok {
			return
		}
		s.db().ExecContext(r.Context(), `UPDATE monitors SET paused = ?, updated_at = ? WHERE id = ?`, p, iso(now()), m.ID)
		if !p {
			// back from a pause: start clean, without inheriting an old outage
			s.db().ExecContext(r.Context(), `UPDATE monitor_state SET status = 'pending', since = ?, consecutive_fail = 0, consecutive_ok = 0 WHERE monitor_id = ?`, iso(now()), m.ID)
			s.db().ExecContext(r.Context(), `UPDATE uptime_outages SET ended_at = ? WHERE monitor_id = ? AND ended_at IS NULL`, iso(now()), m.ID)
		}
		s.Wake()
		send(w, 200, map[string]bool{"ok": true})
	}
}

func (s *Service) checkNow(w http.ResponseWriter, r *http.Request) {
	m, ok := s.owned(w, r)
	if !ok {
		return
	}
	if m.Type == "heartbeat" {
		send(w, 400, problem("invalid_monitor", "A heartbeat waits for your job to call it."))
		return
	}
	res := probe.Run(r.Context(), m.probe())
	s.record(r.Context(), m, res, "")
	send(w, 200, map[string]any{"result": res})
}

/* ── heartbeat tokens ── */

func (s *Service) newToken(ctx context.Context, monitorID, baseURL string) (string, error) {
	b := make([]byte, 16)
	rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b) // 22 characters
	h := sha256.Sum256([]byte(tok))
	if _, err := s.db().ExecContext(ctx, `INSERT INTO heartbeat_tokens (token_hash, monitor_id, created_at) VALUES (?, ?, ?)`, h[:], monitorID, iso(now())); err != nil {
		return "", err
	}
	return strings.TrimSuffix(baseURL, "/") + "/hb/" + tok, nil
}

func (s *Service) rotate(baseURL string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := s.owned(w, r)
		if !ok {
			return
		}
		if m.Type != "heartbeat" {
			send(w, 400, problem("invalid_monitor", "Only heartbeats have an address to rotate."))
			return
		}
		s.db().ExecContext(r.Context(), `UPDATE heartbeat_tokens SET revoked_at = ? WHERE monitor_id = ? AND revoked_at IS NULL`, iso(now()), m.ID)
		url, err := s.newToken(r.Context(), m.ID, baseURL)
		if err != nil {
			send(w, 500, problem("internal", "A new address could not be made."))
			return
		}
		send(w, 200, map[string]string{"ping_url": url})
	}
}

func (s *Service) ping(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.PathValue("token")
		h := sha256.Sum256([]byte(tok))
		k := kind
		if code := r.URL.Query().Get("exit_code"); code != "" && code != "0" {
			k = "fail"
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 10<<10))
		if err := s.Ping(r.Context(), h[:], k, string(body)); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, `{"ok":false}`, 503)
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	}
}

/* ── small things ── */

func strp(n sql.NullString) *string {
	if n.Valid {
		return &n.String
	}
	return nil
}

func intp(n sql.NullInt64) any {
	if n.Valid {
		return n.Int64
	}
	return nil
}

func toInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case int32:
		return int(x)
	case float64:
		return int(x)
	}
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}

func round(f float64) float64 { return float64(int(f*1000+0.5)) / 1000 }

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// WatchSite sets up uptime for a newly added website (PRD 34.5.2): the site every 60 s (every
// 3 minutes on the shared instance), its certificate and domain when it is on HTTPS, and the
// project's first status page through Created. Errors leave what was made; a site that does not
// answer yet is still watched.
func (s *Service) WatchSite(ctx context.Context, projectID int64, siteURL string) []string {
	in := input{Input: siteURL}
	if in.resolve() != nil || in.Type != "http" {
		return nil
	}
	id, err := s.insert(ctx, projectID, in, "setup")
	if err != nil {
		return nil
	}
	made := []string{id}
	if s.Created != nil {
		s.Created(ctx, projectID, id, in.Name)
	}
	if strings.HasPrefix(in.Target, "https://") {
		for _, typ := range []string{"ssl", "domain"} {
			extra := input{Type: typ, Target: in.Target}
			if extra.resolve() == nil {
				if xid, err := s.insert(ctx, projectID, extra, "setup"); err == nil {
					made = append(made, xid)
				}
			}
		}
	}
	s.Wake()
	return made
}
