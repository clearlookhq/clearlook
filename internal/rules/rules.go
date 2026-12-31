// Package rules is "Tell me when": the short list of alert rules a project can switch on and off,
// and the detectors behind the ones no product raises by itself.
//
//	site_down        uptime's own check (a monitor goes down, a heartbeat is late)      gate
//	renewal          a certificate or domain is about to expire                         gate
//	new_error        a new or returning error issue                                     gate
//	error_spike      errors in 15 minutes reach N times the usual, and at least 10       detector
//	traffic_drop     visitors in the last hour fall N% below the same hour last week   detector
//	tracking_stopped no events for an hour when that hour usually has some             detector
//	goal_drop        a goal's completions in 24 hours fall N% below the usual day       detector
//
// A "gate" rule only decides whether an existing signal reaches the hub; a "resolved" signal always
// passes, so switching a rule off never leaves an alert open forever. Detectors run every five
// minutes on every project except sample ones (their data stops on purpose), record each check
// (value, usual, threshold, outcome) and send the hub one signal per problem: the hub's dedup means
// a long breach notifies once, and the first clean check resolves it.
package rules

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
)

// Param is one number a person can choose for a rule, from a few sensible choices.
type Param struct {
	Key     string    `json:"key"`
	Label   string    `json:"label"`
	Default float64   `json:"default"`
	Choices []float64 `json:"choices"`
	Unit    string    `json:"unit"` // "%" | "x"
}

// Kind describes one rule.
type Kind struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Detail   string  `json:"detail"`
	Group    string  `json:"group"` // site | errors | traffic
	Default  bool    `json:"default"`
	Severity string  `json:"severity"`
	Params   []Param `json:"params"`
	detector bool
}

var Kinds = []Kind{
	{ID: "site_down", Title: "My site goes down", Detail: "Any watched site or heartbeat stops answering.", Group: "site", Default: true, Severity: "critical"},
	{ID: "renewal", Title: "A certificate or domain is about to expire", Detail: "30, 14, 7 and 1 days before.", Group: "site", Default: true, Severity: "warning"},
	{ID: "security", Title: "A serious security problem appears", Detail: "The daily check finds something new to fix now, like a broken certificate.", Group: "site", Default: true, Severity: "warning"},
	{ID: "found_blocked", Title: "My site gets hidden from search or AI", Detail: "Google, ChatGPT, Claude or Perplexity can no longer read it, or its link picture breaks.", Group: "site", Default: true, Severity: "warning"},
	{ID: "new_error", Title: "A new error appears", Detail: "Or an error you resolved comes back.", Group: "errors", Default: true, Severity: "warning"},
	{ID: "error_spike", Title: "Errors spike", Detail: "Errors in 15 minutes reach {n} the usual, and at least 10.", Group: "errors", Default: true, Severity: "warning", detector: true,
		Params: []Param{{Key: "times", Label: "How many times the usual", Default: 3, Choices: []float64{2, 3, 5, 10}, Unit: "x"}}},
	{ID: "traffic_drop", Title: "Traffic drops", Detail: "Visitors in the last hour fall {n} below the same hour on recent days.", Group: "traffic", Default: true, Severity: "warning", detector: true,
		Params: []Param{{Key: "drop", Label: "How far below", Default: 50, Choices: []float64{30, 50, 70}, Unit: "%"}}},
	{ID: "tracking_stopped", Title: "Tracking stops", Detail: "No events arrive for an hour that usually has them.", Group: "traffic", Default: true, Severity: "critical", detector: true},
	{ID: "goal_drop", Title: "A goal drops", Detail: "A goal's completions in a day fall {n} below its usual day.", Group: "traffic", Default: false, Severity: "warning", detector: true,
		Params: []Param{{Key: "drop", Label: "How far below", Default: 50, Choices: []float64{30, 50, 70}, Unit: "%"}}},
}

func kindByID(id string) (Kind, bool) {
	for _, k := range Kinds {
		if k.ID == id {
			return k, true
		}
	}
	return Kind{}, false
}

// Rule is a kind as one project has it.
type Rule struct {
	Kind
	Enabled bool               `json:"enabled"`
	Values  map[string]float64 `json:"values"`
	Last    *Check             `json:"last"`
}

type Check struct {
	At        string   `json:"at"`
	Subject   string   `json:"subject,omitempty"`
	Value     *float64 `json:"value"`
	Usual     *float64 `json:"usual"`
	Threshold *float64 `json:"threshold"`
	Outcome   string   `json:"outcome"`
	Note      string   `json:"note"`
}

type Service struct {
	Meta   *sql.DB
	Events *sql.DB // DuckDB; nil switches the detectors off
	Emit   func(ctx context.Context, s notify.Signal)
	Who    func(*http.Request) int64
	Now    func() time.Time // tests

	mu    sync.Mutex
	cache map[string]cached // project/kind → enabled, for the gates
}

type cached struct {
	on bool
	at time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Rules lists a project's rules, defaults filled in, each with its latest check.
func (s *Service) Rules(ctx context.Context, pid int64) ([]Rule, error) {
	saved := map[string]Rule{}
	rows, err := s.Meta.QueryContext(ctx, `SELECT kind, enabled, params FROM alert_rules WHERE project_id = ?`, pid)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, params string
		var on int
		rows.Scan(&kind, &on, &params)
		r := Rule{Enabled: on == 1, Values: map[string]float64{}}
		json.Unmarshal([]byte(params), &r.Values)
		saved[kind] = r
	}
	rows.Close()
	out := make([]Rule, 0, len(Kinds))
	for _, k := range Kinds {
		r, ok := saved[k.ID]
		if !ok {
			r = Rule{Enabled: k.Default, Values: map[string]float64{}}
		}
		r.Kind = k
		for _, p := range k.Params {
			if _, set := r.Values[p.Key]; !set {
				r.Values[p.Key] = p.Default
			}
		}
		var c Check
		var value, usual, threshold sql.NullFloat64
		if s.Meta.QueryRowContext(ctx, `SELECT at, subject, value, usual, threshold, outcome, note FROM alert_rule_checks WHERE project_id = ? AND kind = ? ORDER BY at DESC LIMIT 1`, pid, k.ID).
			Scan(&c.At, &c.Subject, &value, &usual, &threshold, &c.Outcome, &c.Note) == nil {
			c.Value, c.Usual, c.Threshold = fptr(value), fptr(usual), fptr(threshold)
			r.Last = &c
		}
		out = append(out, r)
	}
	return out, nil
}

func fptr(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

// Allows says whether a rule is on for a project (a short cache: products ask on every signal).
func (s *Service) Allows(ctx context.Context, pid int64, kind string) bool {
	key := fmt.Sprintf("%d/%s", pid, kind)
	s.mu.Lock()
	if c, ok := s.cache[key]; ok && time.Since(c.at) < 30*time.Second {
		s.mu.Unlock()
		return c.on
	}
	s.mu.Unlock()
	k, ok := kindByID(kind)
	if !ok {
		return true
	}
	on := k.Default
	var v int
	if s.Meta.QueryRowContext(ctx, `SELECT enabled FROM alert_rules WHERE project_id = ? AND kind = ?`, pid, kind).Scan(&v) == nil {
		on = v == 1
	}
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	s.cache[key] = cached{on, time.Now()}
	s.mu.Unlock()
	return on
}

// Gate passes a product's signal to the hub when its rule is on; a resolve always passes.
func (s *Service) Gate(ctx context.Context, kind string, sig notify.Signal) {
	if !sig.Firing || s.Allows(ctx, sig.ProjectID, kind) {
		s.Emit(ctx, sig)
	}
}

/* ── API ───────────────────────────────────────────────── */

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/alert-rules"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("PATCH "+p+"/{kind}", guard("editor", s.change))
	mux.HandleFunc("GET "+p+"/{kind}/checks", guard("viewer", s.checks))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pidOf(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rs, err := s.Rules(r.Context(), pidOf(r))
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Rules could not be read."})
		return
	}
	send(w, 200, map[string]any{"rules": rs})
}

func (s *Service) change(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := pidOf(r)
	k, ok := kindByID(r.PathValue("kind"))
	if !ok {
		send(w, 404, map[string]string{"code": "not_found", "message": "No such rule."})
		return
	}
	var b struct {
		Enabled *bool              `json:"enabled"`
		Values  map[string]float64 `json:"values"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&b); err != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "The change could not be read."})
		return
	}
	cur, _ := s.Rules(ctx, pid)
	var rule Rule
	for _, x := range cur {
		if x.ID == k.ID {
			rule = x
		}
	}
	if b.Enabled != nil {
		rule.Enabled = *b.Enabled
	}
	for key, v := range b.Values {
		var p *Param
		for i := range k.Params {
			if k.Params[i].Key == key {
				p = &k.Params[i]
			}
		}
		if p == nil || !allowed(p.Choices, v) {
			send(w, 400, map[string]string{"code": "invalid_value", "message": "Pick one of the choices.", "field": key})
			return
		}
		rule.Values[key] = v
	}
	params, _ := json.Marshal(rule.Values)
	on := 0
	if rule.Enabled {
		on = 1
	}
	var by any
	if s.Who != nil {
		if u := s.Who(r); u != 0 {
			by = u
		}
	}
	if _, err := s.Meta.ExecContext(ctx, `INSERT INTO alert_rules (project_id, kind, enabled, params, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id, kind) DO UPDATE SET enabled = excluded.enabled, params = excluded.params, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		pid, k.ID, on, string(params), by, s.now().Format(time.RFC3339Nano)); err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "The rule could not be saved."})
		return
	}
	s.mu.Lock()
	delete(s.cache, fmt.Sprintf("%d/%s", pid, k.ID))
	s.mu.Unlock()
	// switched off while firing: close what it opened
	if !rule.Enabled && k.detector {
		s.closeAll(ctx, pid, k.ID, "The rule was switched off.")
	}
	rs, _ := s.Rules(ctx, pid)
	for _, x := range rs {
		if x.ID == k.ID {
			send(w, 200, x)
			return
		}
	}
}

func allowed(xs []float64, v float64) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func (s *Service) checks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Meta.QueryContext(r.Context(), `SELECT at, subject, value, usual, threshold, outcome, note FROM alert_rule_checks
		WHERE project_id = ? AND kind = ? ORDER BY at DESC LIMIT 100`, pidOf(r), r.PathValue("kind"))
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Checks could not be read."})
		return
	}
	defer rows.Close()
	out := []Check{}
	for rows.Next() {
		var c Check
		var value, usual, threshold sql.NullFloat64
		rows.Scan(&c.At, &c.Subject, &value, &usual, &threshold, &c.Outcome, &c.Note)
		c.Value, c.Usual, c.Threshold = fptr(value), fptr(usual), fptr(threshold)
		out = append(out, c)
	}
	send(w, 200, map[string]any{"checks": out})
}

/* ── detectors ─────────────────────────────────────────── */

// Run checks every project every five minutes, the first time a minute after start.
func (s *Service) Run(ctx context.Context) {
	if s.Events == nil {
		return
	}
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.CheckAll(ctx)
			t.Reset(5 * time.Minute)
		}
	}
}

// CheckAll runs every detector once for every project (exported for tests).
func (s *Service) CheckAll(ctx context.Context) {
	rows, err := s.Meta.QueryContext(ctx, `SELECT id FROM projects WHERE json_extract(settings, '$.demo') IS NULL`)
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
	for _, pid := range ids {
		rs, err := s.Rules(ctx, pid)
		if err != nil {
			continue
		}
		for _, r := range rs {
			if !r.detector || !r.Enabled {
				continue
			}
			var err error
			switch r.ID {
			case "traffic_drop":
				err = s.trafficDrop(ctx, pid, r)
			case "tracking_stopped":
				err = s.trackingStopped(ctx, pid, r)
			case "error_spike":
				err = s.errorSpike(ctx, pid, r)
			case "goal_drop":
				err = s.goalDrops(ctx, pid, r)
			}
			if err != nil {
				slog.Warn("rules: check failed", "project", pid, "rule", r.ID, "err", err)
				s.record(ctx, pid, r.ID, "", nil, nil, nil, "failed", "The check could not run: "+err.Error())
			}
		}
	}
	s.Meta.ExecContext(ctx, `DELETE FROM alert_rule_checks WHERE at < ?`, s.now().Add(-14*24*time.Hour).Format(time.RFC3339Nano))
}

func (s *Service) record(ctx context.Context, pid int64, kind, subject string, value, usual, threshold *float64, outcome, note string) {
	s.Meta.ExecContext(ctx, `INSERT INTO alert_rule_checks (project_id, kind, subject, at, value, usual, threshold, outcome, note) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pid, kind, subject, s.now().Format(time.RFC3339Nano), value, usual, threshold, outcome, note)
}

// wasFiring: the latest check of this rule (and subject) found a problem.
func (s *Service) wasFiring(ctx context.Context, pid int64, kind, subject string) bool {
	var o string
	s.Meta.QueryRowContext(ctx, `SELECT outcome FROM alert_rule_checks WHERE project_id = ? AND kind = ? AND subject = ? AND outcome IN ('ok','firing','resolved') ORDER BY at DESC LIMIT 1`, pid, kind, subject).Scan(&o)
	return o == "firing"
}

func (s *Service) closeAll(ctx context.Context, pid int64, kind, why string) {
	rows, err := s.Meta.QueryContext(ctx, `SELECT DISTINCT subject FROM alert_rule_checks WHERE project_id = ? AND kind = ?`, pid, kind)
	if err != nil {
		return
	}
	var subs []string
	for rows.Next() {
		var x string
		rows.Scan(&x)
		subs = append(subs, x)
	}
	rows.Close()
	for _, sub := range subs {
		if s.wasFiring(ctx, pid, kind, sub) {
			s.Emit(ctx, notify.Signal{ProjectID: pid, Source: "rules", DedupKey: dedup(kind, sub), Firing: false, Summary: why})
			s.record(ctx, pid, kind, sub, nil, nil, nil, "resolved", why)
		}
	}
}

func dedup(kind, subject string) string {
	if subject == "" {
		return "rule:" + kind
	}
	return "rule:" + kind + ":" + subject
}

// decide records the check and tells the hub when the state changes (or keeps a breach counted).
func (s *Service) decide(ctx context.Context, pid int64, r Rule, subject string, value, usual, threshold float64, breach bool, title, summary, link string) {
	v, u, th := value, usual, threshold
	was := s.wasFiring(ctx, pid, r.ID, subject)
	switch {
	case breach:
		s.record(ctx, pid, r.ID, subject, &v, &u, &th, "firing", summary)
		s.Emit(ctx, notify.Signal{ProjectID: pid, Source: "rules", SourceRef: r.ID, DedupKey: dedup(r.ID, subject), Severity: r.Severity, Firing: true, Title: title, Summary: summary, Link: link})
	case was:
		s.record(ctx, pid, r.ID, subject, &v, &u, &th, "resolved", "Back to usual.")
		s.Emit(ctx, notify.Signal{ProjectID: pid, Source: "rules", SourceRef: r.ID, DedupKey: dedup(r.ID, subject), Firing: false, Summary: "Back to usual."})
	default:
		s.record(ctx, pid, r.ID, subject, &v, &u, &th, "ok", "")
	}
}

// windows counts something in the hour (or other window) just ended and in the same window on each
// of the previous `days` days: index 0 is now, 1..days the past days. distinct counts device ids.
func (s *Service) windows(ctx context.Context, table, where string, args []any, distinct bool, window time.Duration, days int) ([]float64, error) {
	now := s.now()
	measure := "count(*)"
	if distinct {
		measure = "count(DISTINCT device_id)"
	}
	if table == "error_events" {
		measure = "sum(occurrences)"
	}
	q := `SELECT d, ` + measure + ` AS n FROM (
		SELECT *, floor((epoch(?::TIMESTAMP) - epoch(timestamp)) / 86400)::INTEGER AS d,
		          (epoch(?::TIMESTAMP) - epoch(timestamp)) - floor((epoch(?::TIMESTAMP) - epoch(timestamp)) / 86400) * 86400 AS into_day
		FROM ` + table + ` WHERE ` + where + ` AND timestamp <= ?::TIMESTAMP AND timestamp > ?::TIMESTAMP
	) WHERE into_day < ? GROUP BY d`
	all := append([]any{now, now, now}, args...)
	all = append(all, now, now.Add(-time.Duration(days)*24*time.Hour-window), window.Seconds())
	rows, err := s.Events.QueryContext(ctx, q, all...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]float64, days+1)
	for rows.Next() {
		var d int
		var n sql.NullFloat64
		if err := rows.Scan(&d, &n); err != nil {
			return nil, err
		}
		if d >= 0 && d <= days {
			out[d] = n.Float64
		}
	}
	return out, rows.Err()
}

// history: how many whole days of events this project has (a usual needs a week).
func (s *Service) history(ctx context.Context, pid int64) float64 {
	var first sql.NullTime
	s.Events.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = ? AND environment = 'production'`, uint64(pid)).Scan(&first)
	if !first.Valid {
		return 0
	}
	return s.now().Sub(first.Time).Hours() / 24
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t / float64(len(xs))
}

func (s *Service) learning(ctx context.Context, pid int64, r Rule, subject, note string) {
	s.record(ctx, pid, r.ID, subject, nil, nil, nil, "learning", note)
}

const learnNote = "Learning what is usual. Needs a week of data."

func (s *Service) trafficDrop(ctx context.Context, pid int64, r Rule) error {
	if s.history(ctx, pid) < 7 {
		s.learning(ctx, pid, r, "", learnNote)
		return nil
	}
	w, err := s.windows(ctx, "events", `project_id = ? AND environment = 'production' AND event = '$pageview' AND NOT is_bot`, []any{uint64(pid)}, true, time.Hour, 7)
	if err != nil {
		return err
	}
	usual := mean(w[1:])
	if usual < 20 {
		s.learning(ctx, pid, r, "", "Too few visitors at this hour to judge a drop (fewer than 20 usually).")
		return nil
	}
	drop := r.Values["drop"] / 100
	threshold := usual * (1 - drop)
	cur := w[0]
	breach := cur < threshold
	summary := fmt.Sprintf("%s visitors in the last hour; usually about %s at this time.", fmtN(cur), fmtN(usual))
	s.decide(ctx, pid, r, "", cur, usual, threshold, breach, fmt.Sprintf("Traffic is down %d%%", int(math.Round(100*(1-cur/usual)))), summary, fmt.Sprintf("/p/%d/web?range=today", pid))
	return nil
}

func (s *Service) trackingStopped(ctx context.Context, pid int64, r Rule) error {
	if s.history(ctx, pid) < 7 {
		s.learning(ctx, pid, r, "", learnNote)
		return nil
	}
	w, err := s.windows(ctx, "events", `project_id = ? AND environment = 'production'`, []any{uint64(pid)}, false, time.Hour, 7)
	if err != nil {
		return err
	}
	usual := mean(w[1:])
	if usual < 20 {
		s.learning(ctx, pid, r, "", "This hour is usually quiet, so silence says nothing.")
		return nil
	}
	cur := w[0]
	s.decide(ctx, pid, r, "", cur, usual, 0, cur == 0, "No events for an hour",
		fmt.Sprintf("Nothing arrived in the last hour; usually about %s events. The script may be missing from your site.", fmtN(usual)), fmt.Sprintf("/p/%d/connect", pid))
	return nil
}

func (s *Service) errorSpike(ctx context.Context, pid int64, r Rule) error {
	if s.history(ctx, pid) < 1 {
		s.learning(ctx, pid, r, "", "Learning what is usual. Needs a day of data.")
		return nil
	}
	now := s.now()
	var cur, past sql.NullFloat64
	err := s.Events.QueryRowContext(ctx, `SELECT
		sum(occurrences) FILTER (WHERE timestamp > ?::TIMESTAMP),
		sum(occurrences) FILTER (WHERE timestamp <= ?::TIMESTAMP)
		FROM error_events WHERE project_id = ? AND environment = 'production' AND level IN ('error','fatal') AND timestamp > ?::TIMESTAMP AND timestamp <= ?::TIMESTAMP`,
		now.Add(-15*time.Minute), now.Add(-15*time.Minute), uint64(pid), now.Add(-7*24*time.Hour-15*time.Minute), now).Scan(&cur, &past)
	if err != nil {
		return err
	}
	slots := math.Min(7*24*4, s.history(ctx, pid)*24*4)
	usual := past.Float64 / math.Max(slots, 1)
	threshold := math.Max(10, usual*r.Values["times"])
	c := cur.Float64
	s.decide(ctx, pid, r, "", c, usual, threshold, c >= threshold, "Errors are spiking",
		fmt.Sprintf("%s errors in the last 15 minutes; usually about %s.", fmtN(c), fmtN(usual)), fmt.Sprintf("/p/%d/errors", pid))
	return nil
}

func (s *Service) goalDrops(ctx context.Context, pid int64, r Rule) error {
	rows, err := s.Meta.QueryContext(ctx, `SELECT id, name, kind, match, coalesce(prop_key, ''), coalesce(prop_value, '') FROM web_goals WHERE project_id = ?`, pid)
	if err != nil {
		return err
	}
	type goal struct{ id, name, kind, match, key, value string }
	var goals []goal
	for rows.Next() {
		var g goal
		rows.Scan(&g.id, &g.name, &g.kind, &g.match, &g.key, &g.value)
		goals = append(goals, g)
	}
	rows.Close()
	if len(goals) == 0 {
		s.learning(ctx, pid, r, "", "No goals yet. Add one on Web to watch it.")
		return nil
	}
	if s.history(ctx, pid) < 14 {
		s.learning(ctx, pid, r, "", "Learning what is usual. Needs two weeks of data.")
		return nil
	}
	for _, g := range goals {
		where := `project_id = ? AND environment = 'production' AND NOT is_bot AND `
		args := []any{uint64(pid)}
		if g.kind == "path" {
			where += `event = '$pageview' AND pathname LIKE ?`
			args = append(args, strings.ReplaceAll(strings.ReplaceAll(g.match, "%", `\%`), "*", "%"))
		} else {
			where += `event = ?`
			args = append(args, g.match)
			if g.key != "" {
				where += ` AND json_extract_string(properties, '$."' || ? || '"') = ?`
				args = append(args, g.key, g.value)
			}
		}
		w, err := s.windows(ctx, "events", where, args, true, 24*time.Hour, 14)
		if err != nil {
			return err
		}
		usual := mean(w[1:])
		if usual < 10 {
			s.learning(ctx, pid, r, g.id, fmt.Sprintf("%s: too few completions to judge a drop (fewer than 10 a day).", g.name))
			continue
		}
		threshold := usual * (1 - r.Values["drop"]/100)
		s.decide(ctx, pid, r, g.id, w[0], usual, threshold, w[0] < threshold, fmt.Sprintf("%s is down", g.name),
			fmt.Sprintf("%s completed %s times in the last day; usually about %s.", g.name, fmtN(w[0]), fmtN(usual)), fmt.Sprintf("/p/%d/web", pid))
	}
	return nil
}

func fmtN(f float64) string {
	if f >= 10 || f == math.Trunc(f) {
		return strconv.FormatFloat(math.Round(f), 'f', 0, 64)
	}
	return strconv.FormatFloat(f, 'f', 1, 64)
}
