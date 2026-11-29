// Package retention deletes data on purpose (PRD 7.6, 7.7): bulk deletion by filter, and rules that
// keep each kind of data only so long.
//
//	bulk       events by name, one property condition and a date range; a preview (count, sample,
//	           about how many bytes) comes first; then delete, reclaim the space, count again: zero
//	           left marks it verified, and the record keeps the counts as a certificate
//	rules      per project and kind: events, events matching names, error events, bot traffic
//	           (replays keep their own setting); NULL days keeps forever; a change takes effect at
//	           the next nightly run, which is 03:00 in the project's timezone
//	defaults   events forever; errors and bot traffic 90 days for projects made from now on;
//	           projects that already existed keep everything until someone sets a rule
//	who        anyone on the project reads; only project admins change rules or delete
package retention

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type Service struct {
	Meta   *sql.DB
	Events *sql.DB
	Who    func(*http.Request) (id int64, name string)
	// Replays reads and sets how long recordings are kept (the replay settings own that number)
	Replays    func(ctx context.Context, pid int64) int
	SetReplays func(ctx context.Context, pid int64, days int) error
	Now        func() time.Time
	// CopyErase sends a deletion to the team's own copies (export.Engine.Erase); nil: none
	CopyErase func(ctx context.Context, project int64, what, cond string, args []any, kinds []string) error

	mu      sync.Mutex
	running map[int64]bool
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

/* ── filters ─────────────────────────────────────────── */

// Filter says which events a bulk deletion removes. At least one part must be set.
type Filter struct {
	Events   []string `json:"events"`
	Property *struct {
		Key   string `json:"key"`
		Op    string `json:"op"` // is | is_not | contains | not_contains | is_set | is_not_set
		Value string `json:"value"`
	} `json:"property,omitempty"`
	From string `json:"from"` // YYYY-MM-DD, first day (inclusive), in the project's timezone
	To   string `json:"to"`   // YYYY-MM-DD, last day (inclusive)
	Bots bool   `json:"bots"` // only bot traffic
}

var keyRe = regexp.MustCompile(`^[\w$.\- ]{1,200}$`)
var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type badRequest struct{ field, msg string }

func (e *badRequest) Error() string { return e.msg }

// where builds the condition for one project's production events; the project predicate comes first
func (f Filter) where(pid int64, tz string) (string, []any, string, error) {
	parts := []string{"project_id = ?", "environment = 'production'"}
	args := []any{uint64(pid)}
	var said []string
	names := []string{}
	for _, e := range f.Events {
		if e = strings.TrimSpace(e); e != "" {
			names = append(names, e)
		}
	}
	if len(names) > 50 {
		return "", nil, "", &badRequest{"events", "Pick at most 50 events."}
	}
	if len(names) > 0 {
		parts = append(parts, "list_contains(?, event)")
		args = append(args, names)
		said = append(said, strings.Join(names, ", "))
	}
	if p := f.Property; p != nil && p.Key != "" {
		if !keyRe.MatchString(p.Key) {
			return "", nil, "", &badRequest{"property", "That property name has characters it cannot have."}
		}
		col := `json_extract_string(properties, '$."` + strings.ReplaceAll(p.Key, `"`, ``) + `"')`
		switch p.Op {
		case "is":
			parts, args = append(parts, col+" = ?"), append(args, p.Value)
			said = append(said, fmt.Sprintf("%s is %q", p.Key, p.Value))
		case "is_not":
			parts, args = append(parts, "coalesce("+col+", '') <> ?"), append(args, p.Value)
			said = append(said, fmt.Sprintf("%s is not %q", p.Key, p.Value))
		case "contains":
			parts, args = append(parts, "contains("+col+", ?)"), append(args, p.Value)
			said = append(said, fmt.Sprintf("%s contains %q", p.Key, p.Value))
		case "not_contains":
			parts, args = append(parts, "NOT contains(coalesce("+col+", ''), ?)"), append(args, p.Value)
			said = append(said, fmt.Sprintf("%s does not contain %q", p.Key, p.Value))
		case "is_set":
			parts = append(parts, col+" IS NOT NULL")
			said = append(said, p.Key+" is set")
		case "is_not_set":
			parts = append(parts, col+" IS NULL")
			said = append(said, p.Key+" is not set")
		default:
			return "", nil, "", &badRequest{"property", "Pick how the property should match."}
		}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	if f.From != "" {
		if !dayRe.MatchString(f.From) {
			return "", nil, "", &badRequest{"from", "The first day is not a date."}
		}
		t, _ := time.ParseInLocation("2006-01-02", f.From, loc)
		parts, args = append(parts, "timestamp >= ?"), append(args, t.UTC())
	}
	if f.To != "" {
		if !dayRe.MatchString(f.To) {
			return "", nil, "", &badRequest{"to", "The last day is not a date."}
		}
		t, _ := time.ParseInLocation("2006-01-02", f.To, loc)
		parts, args = append(parts, "timestamp < ?"), append(args, t.AddDate(0, 0, 1).UTC())
	}
	if f.From != "" && f.To != "" && f.To < f.From {
		return "", nil, "", &badRequest{"to", "The last day is before the first."}
	}
	switch {
	case f.From != "" && f.To != "":
		said = append(said, fmt.Sprintf("from %s to %s", f.From, f.To))
	case f.From != "":
		said = append(said, "from "+f.From)
	case f.To != "":
		said = append(said, "up to "+f.To)
	}
	if f.Bots {
		parts = append(parts, "is_bot")
		said = append(said, "bot traffic only")
	}
	if len(said) == 0 {
		return "", nil, "", &badRequest{"events", "Say what to delete: pick events, a property or dates. Deleting everything is not done from here."}
	}
	return strings.Join(parts, " AND "), args, strings.Join(said, "; "), nil
}

/* ── counting and the size it frees ──────────────────── */

// bytesFor estimates the space rows take: the store's size shared out by rows (a fair guide, not exact)
func (s *Service) bytesFor(ctx context.Context, rows int64) int64 {
	if rows == 0 {
		return 0
	}
	var size int64
	var total int64
	s.Events.QueryRowContext(ctx, `SELECT coalesce(sum(total_blocks * block_size), 0) FROM pragma_database_size()`).Scan(&size)
	s.Events.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events) + (SELECT count(*) FROM error_events)`).Scan(&total)
	if total == 0 {
		return 0
	}
	return int64(float64(size) * float64(rows) / float64(total))
}

func (s *Service) tz(ctx context.Context, pid int64) string {
	tz := "UTC"
	s.Meta.QueryRowContext(ctx, `SELECT timezone FROM projects WHERE id = ?`, pid).Scan(&tz)
	return tz
}

/* ── bulk deletion ───────────────────────────────────── */

type Preview struct {
	Rows   int64            `json:"rows"`
	Bytes  int64            `json:"bytes"`
	Says   string           `json:"says"`
	Sample []map[string]any `json:"sample"`
}

func (s *Service) preview(ctx context.Context, pid int64, f Filter) (*Preview, error) {
	cond, args, says, err := f.where(pid, s.tz(ctx, pid))
	if err != nil {
		return nil, err
	}
	p := &Preview{Says: says, Sample: []map[string]any{}}
	if err := s.Events.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE `+cond, args...).Scan(&p.Rows); err != nil {
		return nil, err
	}
	p.Bytes = s.bytesFor(ctx, p.Rows)
	rows, err := s.Events.QueryContext(ctx, `SELECT timestamp, event, CASE WHEN user_id <> '' THEN user_id ELSE device_id END, pathname, CAST(properties AS VARCHAR)
		FROM events WHERE `+cond+` ORDER BY timestamp DESC LIMIT 8`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t time.Time
		var ev, who, path, props string
		rows.Scan(&t, &ev, &who, &path, &props)
		if len(props) > 160 {
			props = props[:160] + "…"
		}
		p.Sample = append(p.Sample, map[string]any{"timestamp": t.UTC().Format(time.RFC3339), "event": ev, "person": who, "pathname": path, "properties": props})
	}
	return p, rows.Err()
}

// run deletes, reclaims the space, then counts again; zero left verifies it
func (s *Service) run(ctx context.Context, id, pid int64, table, cond string, args []any) {
	s.Meta.ExecContext(ctx, `UPDATE data_deletions SET status = 'deleting' WHERE id = ?`, id)
	fail := func(err error) {
		s.Meta.ExecContext(context.WithoutCancel(ctx), `UPDATE data_deletions SET status = 'failed', error = ?, finished_at = ? WHERE id = ?`, trim(err.Error(), 300), stamp(s.now()), id)
		slog.Error("retention: delete failed", "deletion", id, "project", pid, "err", err)
	}
	res, err := s.Events.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+cond, args...)
	if err != nil {
		fail(err)
		return
	}
	deleted, _ := res.RowsAffected()
	s.Events.ExecContext(ctx, `CHECKPOINT`)
	var left int64
	if err := s.Events.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE `+cond, args...).Scan(&left); err != nil {
		fail(err)
		return
	}
	status := "verified"
	if left > 0 {
		status = "failed"
	}
	counts, _ := json.Marshal(map[string]any{"deleted": map[string]int64{table: deleted}, "remaining": map[string]int64{table: left}, "verified_at": stamp(s.now())})
	s.Meta.ExecContext(context.WithoutCancel(ctx), `UPDATE data_deletions SET status = ?, counts = ?, finished_at = ? WHERE id = ?`, status, string(counts), stamp(s.now()), id)
	slog.Info("audit", "action", "data_deletion_"+status, "deletion", id, "project_id", pid, "table", table, "deleted", deleted, "remaining", left)
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

/* ── rules ───────────────────────────────────────────── */

type Rule struct {
	Kind    string   `json:"kind"`
	Days    *int     `json:"days"`
	Events  []string `json:"events"`
	Default bool     `json:"default"` // not set by anyone: the default applies
}

var defaults = map[string]*int{"events": nil, "events_filter": nil, "errors": ptr(90), "bots": ptr(90)}

func ptr(n int) *int { return &n }

func (s *Service) rules(ctx context.Context, pid int64) (map[string]Rule, error) {
	out := map[string]Rule{}
	for k, d := range defaults {
		out[k] = Rule{Kind: k, Days: d, Default: true, Events: []string{}}
	}
	rows, err := s.Meta.QueryContext(ctx, `SELECT kind, days, events FROM retention_rules WHERE project_id = ?`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Rule
		var days sql.NullInt64
		var ev string
		rows.Scan(&r.Kind, &days, &ev)
		if days.Valid {
			d := int(days.Int64)
			r.Days = &d
		}
		json.Unmarshal([]byte(ev), &r.Events)
		if r.Events == nil {
			r.Events = []string{}
		}
		out[r.Kind] = r
	}
	return out, rows.Err()
}

// target says which rows a rule removes now: table, condition, arguments
func target(pid int64, r Rule, now time.Time) (table, cond string, args []any, ok bool) {
	if r.Days == nil {
		return "", "", nil, false
	}
	cut := now.AddDate(0, 0, -*r.Days)
	switch r.Kind {
	case "events":
		return "events", "project_id = ? AND timestamp < ?", []any{uint64(pid), cut}, true
	case "events_filter":
		if len(r.Events) == 0 {
			return "", "", nil, false
		}
		return "events", "project_id = ? AND list_contains(?, event) AND timestamp < ?", []any{uint64(pid), r.Events, cut}, true
	case "errors":
		return "error_events", "project_id = ? AND timestamp < ?", []any{uint64(pid), cut}, true
	case "bots":
		return "events", "project_id = ? AND is_bot AND timestamp < ?", []any{uint64(pid), cut}, true
	}
	return "", "", nil, false
}

var says = map[string]string{"events": "Events", "events_filter": "Chosen events", "errors": "Error events", "bots": "Bot traffic"}

// Apply runs every rule of one project now (the nightly job calls it)
func (s *Service) Apply(ctx context.Context, pid int64) (int64, error) {
	if !s.claim(pid) {
		return 0, errors.New("already running")
	}
	defer s.release(pid)
	rules, err := s.rules(ctx, pid)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, kind := range []string{"events", "events_filter", "errors", "bots"} {
		r := rules[kind]
		table, cond, args, ok := target(pid, r, s.now())
		if !ok {
			continue
		}
		var n int64
		if err := s.Events.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE `+cond, args...).Scan(&n); err != nil || n == 0 {
			continue
		}
		f, _ := json.Marshal(r)
		res, err := s.Meta.ExecContext(ctx, `INSERT INTO data_deletions (project_id, kind, description, filter, expected, created_at, requested_by_name) VALUES (?, 'retention', ?, ?, ?, ?, 'Retention rule')`,
			pid, fmt.Sprintf("%s older than %d days", says[kind], *r.Days), string(f), n, stamp(s.now()))
		if err != nil {
			return total, err
		}
		id, _ := res.LastInsertId()
		s.run(ctx, id, pid, table, cond, args)
		total += n
	}
	return total, nil
}

func (s *Service) claim(pid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		s.running = map[int64]bool{}
	}
	if s.running[pid] {
		return false
	}
	s.running[pid] = true
	return true
}

func (s *Service) release(pid int64) {
	s.mu.Lock()
	delete(s.running, pid)
	s.mu.Unlock()
}

// Run applies the rules once a day per project, at 03:00 in its timezone (or on the first wake after)
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		s.nightly(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) nightly(ctx context.Context) {
	rows, err := s.Meta.QueryContext(ctx, `SELECT p.id, p.timezone, coalesce(r.local_day, '') FROM projects p LEFT JOIN retention_runs r ON r.project_id = p.id`)
	if err != nil {
		return
	}
	type due struct {
		id  int64
		day string
	}
	var list []due
	for rows.Next() {
		var id int64
		var tz, last string
		rows.Scan(&id, &tz, &last)
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		local := s.now().In(loc)
		day := local.Format("2006-01-02")
		if local.Hour() >= 3 && last != day {
			list = append(list, due{id, day})
		}
	}
	rows.Close()
	for _, d := range list {
		if ctx.Err() != nil {
			return
		}
		n, err := s.Apply(ctx, d.id)
		if err != nil {
			continue
		}
		s.Meta.ExecContext(ctx, `INSERT INTO retention_runs (project_id, ran_at, local_day) VALUES (?, ?, ?) ON CONFLICT (project_id) DO UPDATE SET ran_at = excluded.ran_at, local_day = excluded.local_day`,
			d.id, stamp(s.now()), d.day)
		if n > 0 {
			slog.Info("retention: nightly", "project", d.id, "rows", n)
		}
	}
}

/* ── HTTP ────────────────────────────────────────────── */

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}"
	mux.HandleFunc("GET "+p+"/retention", guard("viewer", s.getRules))
	mux.HandleFunc("POST "+p+"/retention/preview", guard("admin", s.previewRule))
	mux.HandleFunc("PUT "+p+"/retention/{kind}", guard("admin", s.setRule))
	mux.HandleFunc("GET "+p+"/deletions", guard("viewer", s.list))
	mux.HandleFunc("POST "+p+"/deletions/preview", guard("admin", s.previewBulk))
	mux.HandleFunc("POST "+p+"/deletions", guard("admin", s.bulk))
	mux.HandleFunc("GET "+p+"/deletions/{did}/certificate", guard("viewer", s.certificate))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(w http.ResponseWriter, status int, code, msg, field string) {
	m := map[string]string{"code": code, "message": msg}
	if field != "" {
		m["field"] = field
	}
	send(w, status, m)
}

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (s *Service) bad(w http.ResponseWriter, err error) {
	var b *badRequest
	if errors.As(err, &b) {
		problem(w, 400, "invalid_filter", b.msg, b.field)
		return
	}
	slog.Error("retention", "err", err)
	problem(w, 500, "internal", "That could not be worked out. Try again.", "")
}

func (s *Service) getRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.rules(r.Context(), pid(r))
	if err != nil {
		s.bad(w, err)
		return
	}
	out := map[string]any{"rules": rules, "replays": nil, "timezone": s.tz(r.Context(), pid(r))}
	if s.Replays != nil {
		out["replays"] = s.Replays(r.Context(), pid(r))
	}
	var ran sql.NullString
	s.Meta.QueryRowContext(r.Context(), `SELECT ran_at FROM retention_runs WHERE project_id = ?`, pid(r)).Scan(&ran)
	out["last_run"] = ran.String
	var stored int64
	s.Events.QueryRowContext(r.Context(), `SELECT (SELECT count(*) FROM events WHERE project_id = ?) + (SELECT count(*) FROM error_events WHERE project_id = ?)`, uint64(pid(r)), uint64(pid(r))).Scan(&stored)
	out["stored"] = map[string]int64{"rows": stored, "bytes": s.bytesFor(r.Context(), stored)}
	send(w, 200, out)
}

type ruleIn struct {
	Kind   string   `json:"kind"`
	Days   *int     `json:"days"`
	Events []string `json:"events"`
}

func checkRule(in *ruleIn) error {
	if _, ok := defaults[in.Kind]; !ok && in.Kind != "replays" {
		return &badRequest{"kind", "Unknown kind of data."}
	}
	if in.Days != nil && (*in.Days < 1 || *in.Days > 3650) {
		return &badRequest{"days", "Keep data between 1 and 3,650 days, or forever."}
	}
	if in.Kind == "replays" && in.Days == nil {
		return &badRequest{"days", "Recordings are kept between 1 and 3,650 days."}
	}
	if in.Kind == "events_filter" {
		var keep []string
		for _, e := range in.Events {
			if e = strings.TrimSpace(e); e != "" {
				keep = append(keep, e)
			}
		}
		if len(keep) > 50 {
			return &badRequest{"events", "Pick at most 50 events."}
		}
		if in.Days != nil && len(keep) == 0 {
			return &badRequest{"events", "Pick the events to delete sooner."}
		}
		in.Events = keep
	}
	return nil
}

// what a rule would remove now, before it is saved
func (s *Service) previewRule(w http.ResponseWriter, r *http.Request) {
	var in ruleIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		problem(w, 400, "invalid_body", "That could not be read.", "")
		return
	}
	if err := checkRule(&in); err != nil {
		s.bad(w, err)
		return
	}
	var n int64
	if in.Kind == "replays" {
		s.Events.QueryRowContext(r.Context(), `SELECT count(DISTINCT session_id) FROM replay_chunks WHERE project_id = ? AND session_id IN
			(SELECT session_id FROM replay_chunks WHERE project_id = ? GROUP BY session_id HAVING max(last_ts) < now() - to_days(CAST(? AS INTEGER)))`, pid(r), pid(r), *in.Days).Scan(&n)
		send(w, 200, map[string]any{"rows": n, "unit": "recordings"})
		return
	}
	table, cond, args, ok := target(pid(r), Rule{Kind: in.Kind, Days: in.Days, Events: in.Events}, s.now())
	if ok {
		if err := s.Events.QueryRowContext(r.Context(), `SELECT count(*) FROM `+table+` WHERE `+cond, args...).Scan(&n); err != nil {
			s.bad(w, err)
			return
		}
	}
	send(w, 200, map[string]any{"rows": n, "bytes": s.bytesFor(r.Context(), n), "unit": "rows"})
}

func (s *Service) setRule(w http.ResponseWriter, r *http.Request) {
	var in ruleIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		problem(w, 400, "invalid_body", "That could not be read.", "")
		return
	}
	in.Kind = r.PathValue("kind")
	if err := checkRule(&in); err != nil {
		s.bad(w, err)
		return
	}
	uid, name := s.Who(r)
	if in.Kind == "replays" {
		if s.SetReplays == nil {
			problem(w, 501, "not_available", "Recordings are not kept on this install.", "")
			return
		}
		if err := s.SetReplays(r.Context(), pid(r), *in.Days); err != nil {
			s.bad(w, err)
			return
		}
	} else {
		ev, _ := json.Marshal(in.Events)
		if in.Events == nil {
			ev = []byte("[]")
		}
		var by any
		if uid != 0 {
			by = uid
		}
		if _, err := s.Meta.ExecContext(r.Context(), `INSERT INTO retention_rules (project_id, kind, days, events, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, kind) DO UPDATE SET days = excluded.days, events = excluded.events, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
			pid(r), in.Kind, in.Days, string(ev), by, stamp(s.now())); err != nil {
			s.bad(w, err)
			return
		}
	}
	days := "forever"
	if in.Days != nil {
		days = strconv.Itoa(*in.Days) + " days"
	}
	slog.Info("audit", "action", "retention_rule_changed", "project_id", pid(r), "kind", in.Kind, "keep", days, "events", in.Events, "by", name)
	s.getRules(w, r)
}

func (s *Service) previewBulk(w http.ResponseWriter, r *http.Request) {
	var f Filter
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&f); err != nil {
		problem(w, 400, "invalid_body", "That could not be read.", "")
		return
	}
	p, err := s.preview(r.Context(), pid(r), f)
	if err != nil {
		s.bad(w, err)
		return
	}
	send(w, 200, p)
}

func (s *Service) bulk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filter
		Expected int64 `json:"expected"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		problem(w, 400, "invalid_body", "That could not be read.", "")
		return
	}
	cond, args, says, err := in.Filter.where(pid(r), s.tz(r.Context(), pid(r)))
	if err != nil {
		s.bad(w, err)
		return
	}
	// the count shown in the preview must still be about right: a filter that now matches far more
	// (a typo fixed after previewing, a burst of new events) needs a fresh look first
	var n int64
	s.Events.QueryRowContext(r.Context(), `SELECT count(*) FROM events WHERE `+cond, args...).Scan(&n)
	if in.Expected <= 0 || n > in.Expected+in.Expected/10+100 {
		problem(w, 409, "preview_stale", fmt.Sprintf("This now matches %d events. Preview again before deleting.", n), "")
		return
	}
	uid, name := s.Who(r)
	f, _ := json.Marshal(in.Filter)
	var by any
	if uid != 0 {
		by = uid
	}
	res, err := s.Meta.ExecContext(r.Context(), `INSERT INTO data_deletions (project_id, kind, description, filter, expected, requested_by, requested_by_name, created_at) VALUES (?, 'bulk', ?, ?, ?, ?, ?, ?)`,
		pid(r), "Events: "+says, string(f), n, by, name, stamp(s.now()))
	if err != nil {
		s.bad(w, err)
		return
	}
	id, _ := res.LastInsertId()
	slog.Info("audit", "action", "bulk_deletion_requested", "deletion", id, "project_id", pid(r), "filter", says, "rows", n, "by", name)
	p := pid(r)
	if s.CopyErase != nil {
		if err := s.CopyErase(r.Context(), p, "Events: "+says, cond, args, []string{"events"}); err != nil {
			slog.Error("retention: the deletion could not be queued for the copy", "deletion", id, "err", err)
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		s.run(ctx, id, p, "events", cond, args)
	}()
	send(w, 202, map[string]any{"id": id, "status": "received", "rows": n})
}

type deletion struct {
	ID          int64          `json:"id"`
	Kind        string         `json:"kind"`
	Description string         `json:"description"`
	Status      string         `json:"status"`
	Expected    int64          `json:"expected"`
	Counts      map[string]any `json:"counts"`
	Error       string         `json:"error,omitempty"`
	By          string         `json:"by"`
	CreatedAt   string         `json:"created_at"`
	FinishedAt  string         `json:"finished_at,omitempty"`
}

func (s *Service) deletions(ctx context.Context, pid int64, id int64) ([]deletion, error) {
	q := `SELECT id, kind, description, status, coalesce(expected, 0), counts, coalesce(error, ''), coalesce(requested_by_name, ''), created_at, coalesce(finished_at, '')
		FROM data_deletions WHERE project_id = ?`
	args := []any{pid}
	if id != 0 {
		q += ` AND id = ?`
		args = append(args, id)
	}
	rows, err := s.Meta.QueryContext(ctx, q+` ORDER BY id DESC LIMIT 50`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deletion{}
	for rows.Next() {
		var d deletion
		var counts string
		rows.Scan(&d.ID, &d.Kind, &d.Description, &d.Status, &d.Expected, &counts, &d.Error, &d.By, &d.CreatedAt, &d.FinishedAt)
		json.Unmarshal([]byte(counts), &d.Counts)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	list, err := s.deletions(r.Context(), pid(r), 0)
	if err != nil {
		s.bad(w, err)
		return
	}
	send(w, 200, map[string]any{"deletions": list})
}

// the certificate: what was asked, what was removed, and that nothing matching is left
func (s *Service) certificate(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("did"), 10, 64)
	list, err := s.deletions(r.Context(), pid(r), id)
	if err != nil || len(list) == 0 {
		problem(w, 404, "not_found", "That deletion does not exist.", "")
		return
	}
	d := list[0]
	if d.Status != "verified" {
		problem(w, 409, "not_verified", "The certificate is ready once the deletion is verified.", "")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="deletion-%d-certificate.json"`, d.ID))
	send(w, 200, map[string]any{"certificate": "data deletion", "project_id": pid(r), "deletion": d, "issued_at": stamp(s.now())})
}
