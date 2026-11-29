// Package anomaly flags unusual hours before anyone asks (AI agents PRD 2.5, R5).
//
//	every     15 minutes, for each site that had visits in the last two days
//	hour      the last complete hour, against the same hour of the same weekday over the four
//	          weeks before (four baselines), so daily and weekly patterns don't look like changes
//	metrics   visitors, errors, and the conversion rate of each goal
//	unusual   far from the baselines (3 standard deviations, with a floor so a flat history
//	          doesn't make every wobble unusual), a real relative change, and enough volume that
//	          a handful of visits can't trigger it (references: thresholds in the skill)
//	then      an anomaly with its own id and a one-line summary written from numbers only, an
//	          alert through the project's channels that ends with a ready prompt for the
//	          person's own AI, and list_anomalies for the AI. Open anomalies close after a day.
//
// No AI runs here: the reasoning happens in the person's own AI.
package anomaly

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
)

type Service struct {
	Meta   *sql.DB
	Events *sql.DB
	Emit   func(context.Context, notify.Signal)
	Now    func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Anomaly is one unusual hour.
type Anomaly struct {
	ID         string  `json:"id"`
	ProjectID  int64   `json:"project_id"`
	Metric     string  `json:"metric"`
	Label      string  `json:"label"`
	Direction  string  `json:"direction"`
	WindowFrom string  `json:"window_from"`
	WindowTo   string  `json:"window_to"`
	Expected   float64 `json:"expected"`
	Actual     float64 `json:"actual"`
	Score      float64 `json:"score"`
	Summary    string  `json:"summary"`
	Status     string  `json:"status"`
	CreatedAt  string  `json:"created_at"`
}

// Rule says when a value is unusual against its baselines.
type Rule struct {
	MinBaseline float64 // the baselines' mean must be at least this (or, for "up", the actual)
	MinChange   float64 // relative change, 0.3 = 30%
	MinZ        float64 // standard deviations
	Floor       float64 // the smallest standard deviation used, as a share of the mean
	Counts      bool    // a count (visitors, errors): chance's own spread is added to the baselines'
}

var (
	visitorsRule   = Rule{MinBaseline: 20, MinChange: 0.3, MinZ: 3, Floor: 0.1, Counts: true}
	errorsRule     = Rule{MinBaseline: 10, MinChange: 1.0, MinZ: 3, Floor: 0.25, Counts: true} // up only: errors that doubled
	conversionRule = Rule{MinBaseline: 0.5, MinChange: 0.3, MinZ: 3, Floor: 0.15}
)

// Judge says whether actual is unusual against base, and how unusual (z) and which way.
func Judge(actual float64, base []float64, r Rule) (bool, float64, string) {
	if len(base) < 3 {
		return false, 0, ""
	}
	var sum float64
	for _, b := range base {
		sum += b
	}
	mean := sum / float64(len(base))
	var v float64
	for _, b := range base {
		v += (b - mean) * (b - mean)
	}
	sd := math.Sqrt(v / float64(len(base)-1))
	if f := r.Floor * mean; sd < f {
		sd = f
	}
	// a new hour of a count varies by the baselines' spread plus chance's own (Poisson: variance =
	// mean), so four similar baselines can't make an ordinary lucky hour look unusual: at 12 to 15
	// visitors an hour, 24 is luck (z ≈ 2.9), 45 is news
	if r.Counts {
		sd = math.Sqrt(sd*sd + mean)
	}
	if sd < 1e-9 {
		sd = 1
	}
	z := (actual - mean) / sd
	dir := "up"
	if z < 0 {
		dir = "down"
	}
	if math.Max(mean, actual) < r.MinBaseline {
		return false, z, dir
	}
	change := math.Abs(actual-mean) / math.Max(mean, 1e-9)
	return math.Abs(z) >= r.MinZ && change >= r.MinChange, z, dir
}

// Run checks every 15 minutes.
func (s *Service) Run(ctx context.Context) {
	every := 15 * time.Minute
	// the whole-app tests check sooner; nothing else sets this
	if d, err := time.ParseDuration(os.Getenv("PLATFORM_ANOMALY_EVERY")); err == nil && d > 0 {
		every = d
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Check looks at the last complete hour for every active site.
func (s *Service) Check(ctx context.Context) {
	now := s.now()
	hour := now.Truncate(time.Hour).Add(-time.Hour)
	s.Meta.ExecContext(ctx, `UPDATE anomalies SET status = 'closed' WHERE status = 'open' AND created_at < ?`, now.Add(-24*time.Hour).Format(time.RFC3339))
	rows, err := s.Events.QueryContext(ctx, `SELECT DISTINCT project_id FROM events WHERE timestamp >= ? AND NOT is_bot`, now.Add(-48*time.Hour))
	if err != nil {
		return
	}
	var projects []int64
	for rows.Next() {
		var p uint64
		rows.Scan(&p)
		projects = append(projects, int64(p))
	}
	rows.Close()
	for _, p := range projects {
		// a sample project is written in bulk: look only once it has finished filling
		var filling int
		s.Meta.QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE id = ? AND json_extract(settings, '$.demo.status') = 'filling'`, p).Scan(&filling)
		if filling > 0 {
			continue
		}
		// every hour not yet checked, so a restart or a quiet spell skips nothing; a site's first
		// check looks back a week (older hours are recorded but not alerted)
		key := fmt.Sprintf("anomaly_checked_%d", p)
		from := hour.Add(-7*24*time.Hour + time.Hour)
		var last string
		if s.Meta.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = ?`, key).Scan(&last) == nil {
			if t, err := time.Parse(time.RFC3339, last); err == nil && t.Add(time.Hour).After(from) {
				from = t.Add(time.Hour)
			}
		}
		for h := from; !h.After(hour); h = h.Add(time.Hour) {
			if err := s.project(ctx, p, h); err != nil {
				slog.Warn("anomaly: check failed", "project", p, "err", err)
				break
			}
			s.Meta.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
				key, h.Format(time.RFC3339), now.Format(time.RFC3339))
		}
	}
}

// hours are the hour in question first, then the same hour 1 to 4 weeks earlier
func hours(h time.Time) []time.Time {
	out := []time.Time{h}
	for w := 1; w <= 4; w++ {
		out = append(out, h.Add(-time.Duration(w)*7*24*time.Hour))
	}
	return out
}

func (s *Service) project(ctx context.Context, pid int64, h time.Time) error {
	hs := hours(h)
	var ins []string
	for _, x := range hs {
		ins = append(ins, "'"+x.Format("2006-01-02 15:04:05")+"'")
	}
	list := strings.Join(ins, ",")
	// visitors per hour
	vis := map[int64]float64{}
	rows, err := s.Events.QueryContext(ctx, `SELECT date_trunc('hour', timestamp) AS h, count(DISTINCT device_id) FROM events
		WHERE project_id = ? AND NOT is_bot AND timestamp >= ? AND timestamp < ? AND date_trunc('hour', timestamp) IN (`+list+`) GROUP BY 1`,
		uint64(pid), hs[len(hs)-1], h.Add(time.Hour))
	if err != nil {
		return err
	}
	for rows.Next() {
		var t time.Time
		var n float64
		rows.Scan(&t, &n)
		vis[t.Unix()] = n
	}
	rows.Close()
	s.consider(ctx, pid, "visitors", "Visitors", h, vis, visitorsRule, false)

	// errors per hour
	errs := map[int64]float64{}
	rows, err = s.Events.QueryContext(ctx, `SELECT date_trunc('hour', timestamp) AS h, sum(occurrences) FROM error_events
		WHERE project_id = ? AND timestamp >= ? AND timestamp < ? AND date_trunc('hour', timestamp) IN (`+list+`) GROUP BY 1`,
		uint64(pid), hs[len(hs)-1], h.Add(time.Hour))
	if err == nil {
		for rows.Next() {
			var t time.Time
			var n float64
			rows.Scan(&t, &n)
			errs[t.Unix()] = n
		}
		rows.Close()
		s.consider(ctx, pid, "errors", "Errors", h, errs, errorsRule, true)
	}

	// each goal's conversion rate per hour (sessions that reached it / sessions)
	g, err := s.Meta.QueryContext(ctx, `SELECT id, name, kind, match FROM web_goals WHERE project_id = ? AND deleted_at IS NULL`, pid)
	if err != nil {
		return nil
	}
	type goal struct{ id, name, kind, match string }
	var goals []goal
	for g.Next() {
		var x goal
		g.Scan(&x.id, &x.name, &x.kind, &x.match)
		goals = append(goals, x)
	}
	g.Close()
	for _, x := range goals {
		cond, val := `event = ?`, x.match
		if x.kind == "path" {
			cond, val = `event = '$pageview' AND pathname LIKE ?`, strings.ReplaceAll(x.match, "*", "%")
		}
		rate := map[int64]float64{}
		rows, err := s.Events.QueryContext(ctx, `SELECT h, count(*) FILTER (WHERE hit)::DOUBLE / count(*) * 100, count(*) FROM (
				SELECT date_trunc('hour', min(timestamp)) AS h, session_id, bool_or(`+cond+`) AS hit FROM events
				WHERE project_id = ? AND NOT is_bot AND session_id <> '' AND timestamp >= ? AND timestamp < ? AND date_trunc('hour', timestamp) IN (`+list+`)
				GROUP BY session_id) GROUP BY h HAVING count(*) >= 30`, val, uint64(pid), hs[len(hs)-1], h.Add(time.Hour))
		if err != nil {
			continue
		}
		for rows.Next() {
			var t time.Time
			var r, n float64
			rows.Scan(&t, &r, &n)
			rate[t.Unix()] = r
		}
		rows.Close()
		s.consider(ctx, pid, "conversion:"+x.id, x.name+" conversion", h, rate, conversionRule, false)
	}
	return nil
}

// consider judges one metric's hour and records an anomaly when it is unusual.
func (s *Service) consider(ctx context.Context, pid int64, metric, label string, h time.Time, by map[int64]float64, r Rule, upOnly bool) {
	hs := hours(h)
	actual, ok := by[hs[0].Unix()]
	if !ok && metric != "visitors" && metric != "errors" {
		return // no sessions this hour: nothing to say about a rate
	}
	var base []float64
	for _, x := range hs[1:] {
		v, ok := by[x.Unix()]
		if !ok && strings.HasPrefix(metric, "conversion:") {
			continue
		}
		base = append(base, v)
	}
	unusual, z, dir := Judge(actual, base, r)
	if !unusual || (upOnly && dir != "up") {
		return
	}
	// one open anomaly per run of unusual hours: an open one that ended within 3 hours of this
	// hour is the same event going on; an older one (found while catching up a week) is not
	var open int
	s.Meta.QueryRowContext(ctx, `SELECT count(*) FROM anomalies WHERE project_id = ? AND metric = ? AND status = 'open' AND window_to >= ? AND window_from <= ?`,
		pid, metric, h.Add(-3*time.Hour).Format(time.RFC3339), h.Format(time.RFC3339)).Scan(&open)
	if open > 0 {
		return
	}
	// at most 3 open per metric (a week's catch-up can find many): a stronger one replaces the weakest
	var n int
	var weakID string
	var weakZ float64
	s.Meta.QueryRowContext(ctx, `SELECT count(*) FROM anomalies WHERE project_id = ? AND metric = ? AND status = 'open'`, pid, metric).Scan(&n)
	if n >= 3 {
		s.Meta.QueryRowContext(ctx, `SELECT id, coalesce(score, 0) FROM anomalies WHERE project_id = ? AND metric = ? AND status = 'open' ORDER BY abs(coalesce(score, 0)) LIMIT 1`, pid, metric).Scan(&weakID, &weakZ)
		if math.Abs(z) <= math.Abs(weakZ) {
			return
		}
		s.Meta.ExecContext(ctx, `UPDATE anomalies SET status = 'closed' WHERE id = ?`, weakID)
	}
	var sum float64
	for _, b := range base {
		sum += b
	}
	expected := sum / float64(len(base))
	unit := func(v float64) string {
		if strings.HasPrefix(metric, "conversion:") {
			return fmt.Sprintf("%.1f%%", v)
		}
		return fmt.Sprintf("%.0f", v)
	}
	word := map[string]string{"up": "rose", "down": "fell"}[dir]
	pct := (actual - expected) / math.Max(expected, 1e-9) * 100
	a := Anomaly{ID: newID(), ProjectID: pid, Metric: metric, Label: label, Direction: dir, WindowFrom: h.Format(time.RFC3339), WindowTo: h.Add(time.Hour).Format(time.RFC3339),
		Expected: expected, Actual: actual, Score: z, Status: "open", CreatedAt: s.now().Format(time.RFC3339)}
	// a percentage of almost nothing is noise ("+1100000000000%"): only say it when the usual is real
	change := ""
	if expected >= 1 && math.Abs(pct) < 10000 {
		change = fmt.Sprintf(" (%+.0f%%)", pct)
	}
	a.Summary = fmt.Sprintf("%s %s to %s between %s and %s UTC, against a usual %s for that hour%s.", label, word, unit(actual), h.Format("15:04"), h.Add(time.Hour).Format("15:04 on Mon 2 Jan"), unit(expected), change)
	if _, err := s.Meta.ExecContext(ctx, `INSERT INTO anomalies (id, project_id, metric, label, direction, window_from, window_to, expected, actual, score, summary, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?)`, a.ID, pid, metric, label, dir, a.WindowFrom, a.WindowTo, expected, actual, z, a.Summary, a.CreatedAt); err != nil {
		slog.Warn("anomaly: not saved", "err", err)
		return
	}
	slog.Info("anomaly", "project", pid, "id", a.ID, "metric", metric, "z", fmt.Sprintf("%.1f", z))
	if s.Emit != nil && s.now().Sub(h.Add(time.Hour)) <= 24*time.Hour {
		s.Emit(ctx, notify.Signal{ProjectID: pid, Source: "analytics", SourceRef: a.ID, DedupKey: "anomaly:" + metric, Severity: "warning", Firing: true,
			Title:   label + " " + word + " unusually",
			Summary: a.Summary + " Ask your AI: \"Investigate anomaly " + a.ID + " in Clearlook\".",
			Link:    fmt.Sprintf("/p/%d/web", pid)})
	}
}

// List gives a project's anomalies, newest first.
func List(ctx context.Context, db *sql.DB, pid int64, status string, limit int) ([]Anomaly, error) {
	q := `SELECT id, project_id, metric, label, direction, window_from, window_to, expected, actual, score, summary, status, created_at FROM anomalies WHERE project_id = ?`
	args := []any{pid}
	if status != "" && status != "all" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Anomaly
	for rows.Next() {
		var a Anomaly
		rows.Scan(&a.ID, &a.ProjectID, &a.Metric, &a.Label, &a.Direction, &a.WindowFrom, &a.WindowTo, &a.Expected, &a.Actual, &a.Score, &a.Summary, &a.Status, &a.CreatedAt)
		out = append(out, a)
	}
	return out, nil
}

// Get gives one anomaly of a project.
func Get(ctx context.Context, db *sql.DB, pid int64, id string) (Anomaly, error) {
	var a Anomaly
	err := db.QueryRowContext(ctx, `SELECT id, project_id, metric, label, direction, window_from, window_to, expected, actual, score, summary, status, created_at FROM anomalies WHERE project_id = ? AND id = ?`, pid, id).
		Scan(&a.ID, &a.ProjectID, &a.Metric, &a.Label, &a.Direction, &a.WindowFrom, &a.WindowTo, &a.Expected, &a.Actual, &a.Score, &a.Summary, &a.Status, &a.CreatedAt)
	return a, err
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "a_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:20]
}

// Mount adds GET /api/projects/{id}/anomalies for the dashboard (open ones, newest first).
func (s *Service) Mount(mux *http.ServeMux, guard func(need string, h http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/projects/{id}/anomalies", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		pid, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		list, err := List(r.Context(), s.Meta, pid, "open", 10)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			w.WriteHeader(500)
			json.NewEncoder(w).Encode(map[string]string{"code": "query_failed", "message": "Unusual changes could not be read."})
			return
		}
		if list == nil {
			list = []Anomaly{}
		}
		json.NewEncoder(w).Encode(map[string]any{"anomalies": list})
	}))
}
