// Package experiments: a flag with a question attached (feature flags PRD FX-10, FX-12, FX-13;
// main PRD EX-01 to EX-06, EX-17 to EX-21, EX-25, EX-28). The flag assigns people, the first
// $flag_exposure marks when each person saw a variant, and every metric counts only after it.
//
//	setup     a flag, a hypothesis, the control variant, one primary metric (an event, a goal or
//	          revenue per visitor), up to 10 secondary and 5 guardrails, a minimum effect worth
//	          finding; starting it makes the flag send every exposure (no sampling)
//	analysis  per person, from the same DuckDB events as every chart; the stats package compares
//	          each variant with control (sequential, so checking daily is safe); a snapshot is
//	          kept per refresh: every 6 hours, Refresh now at most once per 10 minutes
//	verdict   Ship, Keep running or Stop, in one sentence; replaced by the check that failed when
//	          the sample ratio, the sample size or the data's freshness is wrong
//	end       the decision is recorded; shipping a variant rolls it out to everyone; a remove-by
//	          date says when the flag should leave the code; archiving stops evaluation
package experiments

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/experiments/stats"
	"github.com/clearlookhq/clearlook/internal/flags"
	"github.com/clearlookhq/clearlook/internal/webgoals"
)

// Engine names the analysis code in each snapshot (EX-28)
const Engine = "clearlook-stats/1 (gbstats 0.8.0 port)"

const (
	RefreshEvery   = 6 * time.Hour
	RefreshNowGap  = 10 * time.Minute
	HostedRunning  = 10 // running experiments per project on the hosted service (self-hosted: none)
	MaxSecondary   = 10
	MaxGuardrails  = 5
	minPerVariant  = 100 // below this the verdict waits, whatever the interval says
	srmThreshold   = 0.001
	staleExposures = 24 * time.Hour
)

// Metric is what an experiment counts per person after exposure
type Metric struct {
	Kind   string `json:"kind"`              // event | goal | revenue
	Event  string `json:"event,omitempty"`   // kind event
	GoalID string `json:"goal_id,omitempty"` // kind goal
	Name   string `json:"name"`              // shown on the page
	// LowerIsBetter: for guardrails like refunds or errors, going up is the bad direction
	LowerIsBetter bool `json:"lower_is_better,omitempty"`
}

type Experiment struct {
	ID           string   `json:"id"`
	FlagID       string   `json:"flag_id"`
	FlagKey      string   `json:"flag_key"`
	Name         string   `json:"name"`
	Hypothesis   string   `json:"hypothesis"`
	Control      string   `json:"control"`
	Primary      Metric   `json:"primary_metric"`
	Secondary    []Metric `json:"secondary"`
	Guardrails   []Metric `json:"guardrails"`
	MinEffect    float64  `json:"min_effect"` // relative, 0.05 = 5%
	Status       string   `json:"status"`     // draft | running | ended | archived
	StartedAt    string   `json:"started_at,omitempty"`
	EndedAt      string   `json:"ended_at,omitempty"`
	Decision     string   `json:"decision,omitempty"` // ship:<variant> | stop
	DecisionNote string   `json:"decision_note,omitempty"`
	RemoveBy     string   `json:"remove_by,omitempty"`
	RefreshedAt  string   `json:"refreshed_at,omitempty"`
	CreatedAt    string   `json:"created_at"`
}

// Problem is a refused request, with the field to blame
type Problem struct {
	Status        int
	Code, Message string
	Field         string
}

func (p *Problem) Error() string { return p.Message }

func bad(field, msg string) error { return &Problem{400, "invalid_experiment", msg, field} }

type Service struct {
	DB     *sql.DB
	Events *sql.DB // DuckDB
	Flags  *flags.Store
	Hosted bool // the shared service: at most HostedRunning running per project
	Now    func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func newID() string {
	b := make([]byte, 10)
	rand.Read(b)
	const a = "abcdefghijklmnopqrstuvwxyz234567"
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = a[int(c)%len(a)]
	}
	return "exp_" + string(out)
}

const cols = `e.id, e.flag_id, coalesce(f.key, ''), e.name, e.hypothesis, e.control, e.primary_metric, e.secondary, e.guardrails, e.min_effect, e.status,
	coalesce(e.started_at, ''), coalesce(e.ended_at, ''), coalesce(e.decision, ''), e.decision_note, coalesce(e.remove_by, ''), coalesce(e.refreshed_at, ''), e.created_at`

func scan(sc interface{ Scan(...any) error }) (*Experiment, error) {
	var e Experiment
	var p, sec, gr string
	if err := sc.Scan(&e.ID, &e.FlagID, &e.FlagKey, &e.Name, &e.Hypothesis, &e.Control, &p, &sec, &gr, &e.MinEffect, &e.Status,
		&e.StartedAt, &e.EndedAt, &e.Decision, &e.DecisionNote, &e.RemoveBy, &e.RefreshedAt, &e.CreatedAt); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(p), &e.Primary)
	json.Unmarshal([]byte(sec), &e.Secondary)
	json.Unmarshal([]byte(gr), &e.Guardrails)
	if e.Secondary == nil {
		e.Secondary = []Metric{}
	}
	if e.Guardrails == nil {
		e.Guardrails = []Metric{}
	}
	return &e, nil
}

func (s *Service) List(ctx context.Context, project int64) ([]*Experiment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+cols+` FROM experiments e LEFT JOIN flags f ON f.id = e.flag_id WHERE e.project_id = ? ORDER BY
		CASE e.status WHEN 'running' THEN 0 WHEN 'draft' THEN 1 WHEN 'ended' THEN 2 ELSE 3 END, e.created_at DESC`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Experiment{}
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) Get(ctx context.Context, project int64, id string) (*Experiment, error) {
	e, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM experiments e LEFT JOIN flags f ON f.id = e.flag_id WHERE e.project_id = ? AND e.id = ?`, project, id))
	if err != nil {
		return nil, &Problem{404, "not_found", "That experiment does not exist.", ""}
	}
	return e, nil
}

// checkMetric cleans one metric and gives it a name
func (s *Service) checkMetric(ctx context.Context, project int64, m *Metric, field string) error {
	m.Name = strings.TrimSpace(m.Name)
	switch m.Kind {
	case "event":
		m.Event = strings.TrimSpace(m.Event)
		if m.Event == "" || len(m.Event) > 200 {
			return bad(field, "Name the event to count, like signed_up.")
		}
		if m.Name == "" {
			m.Name = m.Event
		}
	case "goal":
		var name string
		if s.DB.QueryRowContext(ctx, `SELECT name FROM web_goals WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, project, m.GoalID).Scan(&name) != nil {
			return bad(field, "That goal does not exist.")
		}
		if m.Name == "" {
			m.Name = name
		}
	case "revenue":
		if m.Name == "" {
			m.Name = "Revenue per visitor"
		}
	default:
		return bad(field, "A metric is an event, a goal or revenue per visitor.")
	}
	return nil
}

// Create sets an experiment up on a flag (FX-10); it starts as a draft
func (s *Service) Create(ctx context.Context, project, user int64, in Experiment) (*Experiment, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return nil, bad("name", "Give the experiment a short name.")
	}
	f, err := s.Flags.Get(ctx, project, in.FlagID)
	if err != nil {
		return nil, bad("flag_id", "Pick the flag that splits people.")
	}
	if f.ArchivedAt != "" {
		return nil, bad("flag_id", "That flag is archived.")
	}
	if len(f.Variants) < 2 {
		return nil, bad("flag_id", "An experiment needs a flag with at least two variants.")
	}
	ok := false
	for _, v := range f.Variants {
		ok = ok || v.Key == in.Control
	}
	if !ok {
		in.Control = f.Variants[0].Key
	}
	if err := s.checkMetric(ctx, project, &in.Primary, "primary_metric"); err != nil {
		return nil, err
	}
	if len(in.Secondary) > MaxSecondary {
		return nil, bad("secondary", fmt.Sprintf("Up to %d secondary metrics.", MaxSecondary))
	}
	if len(in.Guardrails) > MaxGuardrails {
		return nil, bad("guardrails", fmt.Sprintf("Up to %d guardrails.", MaxGuardrails))
	}
	for i := range in.Secondary {
		if err := s.checkMetric(ctx, project, &in.Secondary[i], "secondary"); err != nil {
			return nil, err
		}
	}
	for i := range in.Guardrails {
		if err := s.checkMetric(ctx, project, &in.Guardrails[i], "guardrails"); err != nil {
			return nil, err
		}
	}
	if in.MinEffect <= 0 || in.MinEffect > 1 {
		in.MinEffect = 0.05
	}
	in.Secondary, in.Guardrails = orEmpty(in.Secondary), orEmpty(in.Guardrails)
	p, _ := json.Marshal(in.Primary)
	sec, _ := json.Marshal(in.Secondary)
	gr, _ := json.Marshal(in.Guardrails)
	id, t := newID(), s.now().UTC().Format(time.RFC3339)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO experiments (id, project_id, flag_id, name, hypothesis, control, primary_metric, secondary, guardrails, min_effect, status, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'draft', ?, ?, ?)`, id, project, f.ID, in.Name, strings.TrimSpace(in.Hypothesis), in.Control, string(p), string(sec), string(gr), in.MinEffect, user, t, t); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, bad("flag_id", "That flag already has an experiment that is not finished.")
		}
		return nil, err
	}
	return s.Get(ctx, project, id)
}

func orEmpty(m []Metric) []Metric {
	if m == nil {
		return []Metric{}
	}
	return m
}

// Start: the flag sends every exposure from now on, and it is switched on
func (s *Service) Start(ctx context.Context, project, user int64, id string) (*Experiment, error) {
	e, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, err
	}
	if e.Status != "draft" {
		return nil, &Problem{409, "not_draft", "Only a draft can be started.", ""}
	}
	if s.Hosted {
		var n int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM experiments WHERE project_id = ? AND status = 'running'`, project).Scan(&n)
		if n >= HostedRunning {
			return nil, &Problem{409, "too_many_running", fmt.Sprintf("%d experiments are already running here. End one first, or run Clearlook on your own server, which has no limit.", HostedRunning), ""}
		}
	}
	if _, err := s.Flags.Mark(ctx, project, user, e.FlagID, "experiment", "Experiment "+e.Name+" started: every exposure is sent", func(r *flags.Row) {
		r.SampleRate, r.Enabled = 1, true
	}); err != nil {
		return nil, err
	}
	t := s.now().UTC().Format(time.RFC3339)
	s.DB.ExecContext(ctx, `UPDATE experiments SET status = 'running', started_at = ?, updated_at = ? WHERE id = ?`, t, t, id)
	return s.Get(ctx, project, id)
}

// End records the decision (FX-13): "ship:<variant>" rolls that variant out to everyone the flag
// reaches; "stop" leaves the flag as it is. removeBy is when the flag should leave the code.
func (s *Service) End(ctx context.Context, project, user int64, id, decision, note, removeBy string) (*Experiment, error) {
	e, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, err
	}
	if e.Status != "running" {
		return nil, &Problem{409, "not_running", "Only a running experiment can be ended.", ""}
	}
	if removeBy != "" {
		if _, err := time.Parse("2006-01-02", removeBy); err != nil {
			return nil, bad("remove_by", "Pick a date, like 2027-01-15.")
		}
	}
	if winner, ok := strings.CutPrefix(decision, "ship:"); ok {
		f, err := s.Flags.Get(ctx, project, e.FlagID)
		if err != nil {
			return nil, err
		}
		found := false
		for _, v := range f.Variants {
			found = found || v.Key == winner
		}
		if !found {
			return nil, bad("decision", "Pick one of the flag's variants to ship.")
		}
		// everyone the flag reaches gets the winner: each rule serves it, and so does the default
		if _, err := s.Flags.Mark(ctx, project, user, e.FlagID, "experiment", "Experiment "+e.Name+" ended: shipped "+winner, func(r *flags.Row) {
			for i := range r.Rules {
				r.Rules[i].Variant, r.Rules[i].Rollout = winner, 10000
			}
			r.Default = winner
		}); err != nil {
			return nil, err
		}
	} else if decision != "stop" {
		return nil, bad("decision", "Ship a variant, or stop.")
	}
	t := s.now().UTC().Format(time.RFC3339)
	s.DB.ExecContext(ctx, `UPDATE experiments SET status = 'ended', ended_at = ?, decision = ?, decision_note = ?, remove_by = nullif(?, ''), updated_at = ? WHERE id = ?`,
		t, decision, strings.TrimSpace(note), removeBy, t, id)
	return s.Get(ctx, project, id)
}

// Archive takes an ended experiment (or a draft) off the list; archiving its flag too stops evaluation
func (s *Service) Archive(ctx context.Context, project, user int64, id string, flag bool) (*Experiment, error) {
	e, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, err
	}
	if e.Status == "running" {
		return nil, &Problem{409, "running", "End the experiment before archiving it.", ""}
	}
	if flag {
		if _, err := s.Flags.Archive(ctx, project, user, e.FlagID, "experiment"); err != nil {
			return nil, err
		}
	}
	s.DB.ExecContext(ctx, `UPDATE experiments SET status = 'archived', updated_at = ? WHERE id = ?`, s.now().UTC().Format(time.RFC3339), id)
	return s.Get(ctx, project, id)
}

/* ── analysis ── */

// VariantResult is one variant on one metric
type VariantResult struct {
	Variant  string        `json:"variant"`
	People   int           `json:"people"`
	Value    float64       `json:"value"` // conversion rate (0 to 1) or average per person
	Control  bool          `json:"control,omitempty"`
	Compare  *stats.Result `json:"compare,omitempty"` // against control: relative lift and its interval
	Adjusted float64       `json:"adjusted_p,omitempty"`
}

type MetricResult struct {
	Metric   Metric          `json:"metric"`
	Role     string          `json:"role"` // primary | secondary | guardrail
	Unit     string          `json:"unit"` // rate | amount
	Currency string          `json:"currency,omitempty"`
	Variants []VariantResult `json:"variants"`
}

type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type Result struct {
	ComputedAt string         `json:"computed_at"`
	Engine     string         `json:"engine"`
	Verdict    string         `json:"verdict"` // ship | keep_running | stop | check_failed | no_data
	Winner     string         `json:"winner,omitempty"`
	Sentence   string         `json:"sentence"`
	Checks     []Check        `json:"checks"`
	Exposed    map[string]int `json:"exposed"`
	BothSeen   int            `json:"seen_both"` // people seen in two variants, left out
	Metrics    []MetricResult `json:"metrics"`
	DaysLeft   *float64       `json:"days_left,omitempty"`
	LastSeen   string         `json:"last_exposure,omitempty"`
}

// metricSQL: each exposed person's value after their first exposure, as (device, value)
func metricSQL(m Metric, g *webgoals.Goal) (expr, cond string, args []any) {
	switch m.Kind {
	case "event":
		return "max(CASE WHEN m.device_id IS NOT NULL THEN 1 ELSE 0 END)", "m.event = ?", []any{m.Event}
	case "goal":
		if g.Kind == "path" {
			pat := strings.ReplaceAll(strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(g.Match), "*", "%")
			return "max(CASE WHEN m.device_id IS NOT NULL THEN 1 ELSE 0 END)", `m.event = '$pageview' AND m.pathname LIKE ? ESCAPE '\'`, []any{pat}
		}
		c, a := "m.event = ?", []any{g.Match}
		if g.PropKey != "" {
			c += ` AND json_extract_string(m.properties, ?) = ?`
			a = append(a, `$."`+g.PropKey+`"`, g.PropValue)
		}
		return "max(CASE WHEN m.device_id IS NOT NULL THEN 1 ELSE 0 END)", c, a
	default: // revenue per visitor: confirmed payments after exposure, in the experiment's currency
		return `coalesce(sum(TRY_CAST(json_extract_string(m.properties, '$."$amount"') AS DOUBLE)), 0)`, `m.event = '$payment' AND json_extract_string(m.properties, '$."$currency"') = ?`, nil
	}
}

// Analyze reads the exposures and metrics and makes the verdict; it does not store anything
func (s *Service) Analyze(ctx context.Context, project int64, e *Experiment) (*Result, error) {
	now := s.now().UTC()
	res := &Result{ComputedAt: now.Format(time.RFC3339), Engine: Engine, Exposed: map[string]int{}, Checks: []Check{}, Metrics: []MetricResult{}}
	if e.StartedAt == "" {
		res.Verdict, res.Sentence = "no_data", "Not started yet."
		return res, nil
	}
	from, _ := time.Parse(time.RFC3339, e.StartedAt)
	to := now
	if e.EndedAt != "" {
		to, _ = time.Parse(time.RFC3339, e.EndedAt)
	}
	f, err := s.Flags.Get(ctx, project, e.FlagID)
	if err != nil {
		return nil, err
	}
	// who was exposed, first variant and when; people seen in two variants are left out (EX-06)
	exposed := `WITH x AS (
		SELECT device_id, timestamp, json_extract_string(properties, '$."$variant"') AS v FROM events
		WHERE project_id = ? AND event = '$flag_exposure' AND NOT is_bot AND device_id <> ''
		  AND json_extract_string(properties, '$."$flag"') = ? AND timestamp >= ? AND timestamp < ?),
	  p AS (SELECT device_id, min(timestamp) AS first_at, arg_min(v, timestamp) AS v, count(DISTINCT v) AS nv FROM x GROUP BY 1)`
	base := []any{uint64(project), f.Key, from, to}
	rows, err := s.Events.QueryContext(ctx, exposed+` SELECT v, count(*) FILTER (WHERE nv = 1), count(*) FILTER (WHERE nv > 1), strftime(max(first_at), '%Y-%m-%dT%H:%M:%SZ') FROM p GROUP BY 1`, base...)
	if err != nil {
		return nil, fmt.Errorf("exposures: %w", err)
	}
	var last string
	for rows.Next() {
		var v sql.NullString
		var n, both int
		var l sql.NullString
		rows.Scan(&v, &n, &both, &l)
		if v.Valid {
			res.Exposed[v.String] += n
		}
		res.BothSeen += both
		if l.String > last {
			last = l.String
		}
	}
	rows.Close()
	res.LastSeen = last

	// the currency revenue is counted in: the one most payments used
	currency := ""
	s.Events.QueryRowContext(ctx, `SELECT json_extract_string(properties, '$."$currency"') FROM events WHERE project_id = ? AND event = '$payment' AND timestamp >= ? GROUP BY 1 ORDER BY count(*) DESC LIMIT 1`,
		uint64(project), from).Scan(&currency)

	goals := map[string]*webgoals.Goal{}
	if gs, err := webgoals.List(s.DB, project); err == nil {
		for i := range gs {
			goals[gs[i].ID] = &gs[i]
		}
	}
	one := func(m Metric, role string) (MetricResult, error) {
		mr := MetricResult{Metric: m, Role: role, Unit: "rate", Variants: []VariantResult{}}
		g := goals[m.GoalID]
		if m.Kind == "goal" && g == nil {
			return mr, fmt.Errorf("the goal behind %s was deleted", m.Name)
		}
		expr, cond, args := metricSQL(m, g)
		if m.Kind == "revenue" {
			mr.Unit, mr.Currency = "amount", currency
			args = []any{currency}
		}
		q := exposed + `, per AS (SELECT p.device_id, p.v, ` + expr + ` AS val FROM p LEFT JOIN events m
			ON m.project_id = ? AND m.device_id = p.device_id AND m.timestamp >= p.first_at AND m.timestamp < ? AND NOT m.is_bot AND ` + cond + `
			WHERE p.nv = 1 GROUP BY 1, 2)
			SELECT v, count(*), sum(val), sum(val * val) FROM per GROUP BY 1`
		all := append(append(append([]any{}, base...), uint64(project), to), args...)
		r, err := s.Events.QueryContext(ctx, q, all...)
		if err != nil {
			return mr, fmt.Errorf("metric %s: %w", m.Name, err)
		}
		type sums struct{ n, s, ss float64 }
		by := map[string]sums{}
		for r.Next() {
			var v sql.NullString
			var x sums
			r.Scan(&v, &x.n, &x.s, &x.ss)
			if v.Valid {
				by[v.String] = x
			}
		}
		r.Close()
		stat := func(x sums) stats.Statistic {
			if mr.Unit == "rate" {
				return stats.Proportion{Count: x.n, Sum: x.s}
			}
			return stats.Mean{Count: x.n, Sum: x.s, SumSquares: x.ss}
		}
		ctl := by[e.Control]
		for _, v := range f.Variants {
			x := by[v.Key]
			vr := VariantResult{Variant: v.Key, People: int(x.n), Control: v.Key == e.Control}
			if x.n > 0 {
				vr.Value = x.s / x.n
			}
			if !vr.Control && ctl.n > 1 && x.n > 1 {
				cfg := stats.Default()
				if role == "guardrail" {
					cfg.Relative = false // a guardrail often starts at zero; the absolute change still says "worse"
				}
				c := stats.Compare(stat(ctl), stat(x), cfg)
				vr.Compare = &c
			}
			mr.Variants = append(mr.Variants, vr)
		}
		return mr, nil
	}
	primary, err := one(e.Primary, "primary")
	if err != nil {
		return nil, err
	}
	res.Metrics = append(res.Metrics, primary)
	var secP []float64
	var secAt [][2]int
	for _, m := range e.Secondary {
		mr, err := one(m, "secondary")
		if err != nil {
			continue
		}
		for vi, v := range mr.Variants {
			if v.Compare != nil && v.Compare.Error == "" {
				secP = append(secP, v.Compare.PValue)
				secAt = append(secAt, [2]int{len(res.Metrics), vi})
			}
		}
		res.Metrics = append(res.Metrics, mr)
	}
	// Holm's correction across the secondary metrics (EX-15)
	for i, p := range stats.Holm(secP) {
		res.Metrics[secAt[i][0]].Variants[secAt[i][1]].Adjusted = p
	}
	var guards []MetricResult
	for _, m := range e.Guardrails {
		if mr, err := one(m, "guardrail"); err == nil {
			res.Metrics = append(res.Metrics, mr)
			guards = append(guards, mr)
		}
	}
	verdict(res, e, f, primary, guards, from, now)
	return res, nil
}

// verdict: the checks, then Ship, Keep running or Stop in one sentence (EX-17, EX-18)
func verdict(res *Result, e *Experiment, f *flags.Row, primary MetricResult, guards []MetricResult, from, now time.Time) {
	total := 0
	var users, weights []float64
	for _, v := range f.Variants {
		users = append(users, float64(res.Exposed[v.Key]))
		weights = append(weights, float64(v.Weight))
		total += res.Exposed[v.Key]
	}
	if total == 0 {
		res.Verdict, res.Sentence = "no_data", "No one has seen the flag since the experiment started. Check that the flag is on and its code is live."
		return
	}
	// sample ratio: people split the way the flag's weights say
	srm := stats.SRM(users, weights)
	res.Checks = append(res.Checks, Check{Name: "Sample ratio", OK: srm >= srmThreshold, Detail: map[bool]string{
		true:  "People are split between variants as the flag's weights say.",
		false: fmt.Sprintf("The split between variants is off (p = %.4f). Something assigns or counts people unevenly; fix it before trusting any result.", srm)}[srm >= srmThreshold]})
	// freshness: exposures still arriving
	fresh := true
	if res.LastSeen != "" && e.EndedAt == "" {
		if t, err := time.Parse(time.RFC3339, res.LastSeen); err == nil && now.Sub(t) > staleExposures {
			fresh = false
		}
	}
	res.Checks = append(res.Checks, Check{Name: "Data arriving", OK: fresh, Detail: map[bool]string{
		true:  "Exposures are still coming in.",
		false: "No one has seen the flag for over a day. Check that its code is still live."}[fresh]})
	// sample size: enough people to find the minimum effect (two-sided 5%, 80% power)
	need := sampleNeeded(primary, e.Control, e.MinEffect)
	smallest := math.MaxInt
	for _, v := range f.Variants {
		smallest = min(smallest, res.Exposed[v.Key])
	}
	// the sequential test is safe to read early, so a decisive interval can ship before the
	// planned sample; below minPerVariant nothing is decided
	enough := smallest >= minPerVariant
	planned := need == 0 || float64(smallest) >= need
	days := now.Sub(from).Hours() / 24
	if need > 0 && smallest < int(need) && days > 0 {
		perDay := float64(smallest) / days
		if perDay > 0 {
			left := math.Ceil((need - float64(smallest)) / perDay)
			res.DaysLeft = &left
		}
	}
	res.Checks = append(res.Checks, Check{Name: "Sample size", OK: enough && planned, Detail: map[bool]string{
		true:  "Enough people to find the effect you asked for.",
		false: fmt.Sprintf("Each variant needs about %s people to find a %.0f%% change; the smallest has %s.", comma(math.Max(need, minPerVariant)), e.MinEffect*100, comma(float64(smallest)))}[enough && planned]})

	if srm < srmThreshold {
		res.Verdict, res.Sentence = "check_failed", "Sample ratio is off, so the result can't be trusted yet."
		return
	}
	// a guardrail that clearly got worse stops it
	for _, g := range guards {
		for _, v := range g.Variants {
			worse := v.Compare != nil && v.Compare.Error == "" && ((g.Metric.LowerIsBetter && v.Compare.CI[0] > 0) || (!g.Metric.LowerIsBetter && v.Compare.CI[1] < 0))
			if v.Compare != nil && v.Compare.Error != "" && g.Unit == "rate" {
				worse = rateWorse(g, e.Control, v)
			}
			if worse {
				res.Verdict, res.Sentence = "stop", fmt.Sprintf("Stop: %s made %s worse.", v.Variant, strings.ToLower(g.Metric.Name))
				return
			}
		}
	}
	// the best variant on the primary metric
	var best *VariantResult
	for i := range primary.Variants {
		v := &primary.Variants[i]
		if v.Compare == nil || v.Compare.Error != "" {
			continue
		}
		if best == nil || v.Compare.Expected > best.Compare.Expected {
			best = v
		}
	}
	name := strings.ToLower(primary.Metric.Name)
	switch {
	case best != nil && best.Compare.CI[0] > 0 && enough:
		res.Verdict, res.Winner = "ship", best.Variant
		res.Sentence = fmt.Sprintf("Ship %s: it raised %s by %s (somewhere between %s and %s).", best.Variant, name, pct(best.Compare.Expected), pct(best.Compare.CI[0]), pct(best.Compare.CI[1]))
	case best != nil && best.Compare.CI[1] < 0 && enough:
		res.Verdict = "stop"
		res.Sentence = fmt.Sprintf("Stop: every variant did worse than %s on %s.", e.Control, name)
	case enough && planned && days >= 7:
		res.Verdict = "stop"
		res.Sentence = fmt.Sprintf("Stop: after %.0f days no variant changed %s by %.0f%% or more. Keep %s.", days, name, e.MinEffect*100, e.Control)
	default:
		res.Verdict = "keep_running"
		if res.DaysLeft != nil {
			res.Sentence = fmt.Sprintf("Keep running: about %.0f more %s to know.", *res.DaysLeft, plural(int(*res.DaysLeft), "day", "days"))
		} else {
			res.Sentence = "Keep running: not enough evidence yet either way."
		}
	}
}

// sampleNeeded: people per variant to find a relative change of minEffect (5% two-sided, 80% power)
func sampleNeeded(m MetricResult, control string, minEffect float64) float64 {
	var c *VariantResult
	for i := range m.Variants {
		if m.Variants[i].Variant == control {
			c = &m.Variants[i]
		}
	}
	if c == nil || c.People < 2 || c.Value <= 0 || minEffect <= 0 {
		return 0
	}
	variance := c.Value * (1 - c.Value) // a rate
	if m.Unit == "amount" {
		return 0 // spread of amounts needs the sum of squares; the interval decides instead
	}
	delta := c.Value * minEffect
	const z = 1.959964 + 0.841621
	return math.Ceil(2 * z * z * variance / (delta * delta))
}

func pct(x float64) string {
	sign := ""
	if x > 0 {
		sign = "+"
	}
	return fmt.Sprintf("%s%.1f%%", sign, x*100)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func comma(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

/* ── snapshots ── */

// Refresh analyzes and keeps the snapshot (EX-28); "now" refreshes wait 10 minutes between them
func (s *Service) Refresh(ctx context.Context, project int64, id string, byPerson bool) (*Result, error) {
	e, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, err
	}
	if byPerson && e.RefreshedAt != "" {
		if t, err := time.Parse(time.RFC3339, e.RefreshedAt); err == nil && s.now().Sub(t) < RefreshNowGap {
			wait := RefreshNowGap - s.now().Sub(t)
			return nil, &Problem{429, "refreshed_recently", fmt.Sprintf("Refreshed a moment ago. Try again in %d minutes.", int(math.Ceil(wait.Minutes()))), ""}
		}
	}
	res, err := s.Analyze(ctx, project, e)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(res)
	s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO experiment_results (experiment_id, computed_at, engine, result) VALUES (?, ?, ?, ?)`, id, res.ComputedAt, Engine, string(b))
	s.DB.ExecContext(ctx, `UPDATE experiments SET refreshed_at = ? WHERE id = ?`, res.ComputedAt, id)
	// keep the last 60 snapshots per experiment
	s.DB.ExecContext(ctx, `DELETE FROM experiment_results WHERE experiment_id = ? AND computed_at NOT IN (SELECT computed_at FROM experiment_results WHERE experiment_id = ? ORDER BY computed_at DESC LIMIT 60)`, id, id)
	return res, nil
}

// Latest is the newest stored snapshot (nil when there is none)
func (s *Service) Latest(ctx context.Context, id string) (*Result, error) {
	var b string
	if err := s.DB.QueryRowContext(ctx, `SELECT result FROM experiment_results WHERE experiment_id = ? ORDER BY computed_at DESC LIMIT 1`, id).Scan(&b); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var r Result
	return &r, json.Unmarshal([]byte(b), &r)
}

// Run refreshes every running experiment whose snapshot is older than RefreshEvery
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		rows, err := s.DB.QueryContext(ctx, `SELECT project_id, id FROM experiments WHERE status = 'running' AND (refreshed_at IS NULL OR refreshed_at < ?)`,
			s.now().Add(-RefreshEvery).UTC().Format(time.RFC3339))
		if err == nil {
			type due struct {
				p  int64
				id string
			}
			var list []due
			for rows.Next() {
				var d due
				rows.Scan(&d.p, &d.id)
				list = append(list, d)
			}
			rows.Close()
			sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
			for _, d := range list {
				s.Refresh(ctx, d.p, d.id, false)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// rateWorse: a two-proportion z-test (two-sided 5%) for a guardrail the stats engine can't compare,
// as when control's rate is exactly zero and has no spread
func rateWorse(g MetricResult, control string, v VariantResult) bool {
	var c *VariantResult
	for i := range g.Variants {
		if g.Variants[i].Variant == control {
			c = &g.Variants[i]
		}
	}
	if c == nil || c.People == 0 || v.People == 0 {
		return false
	}
	n1, n2 := float64(c.People), float64(v.People)
	p := (c.Value*n1 + v.Value*n2) / (n1 + n2)
	se := math.Sqrt(p * (1 - p) * (1/n1 + 1/n2))
	if se == 0 {
		return false
	}
	z := (v.Value - c.Value) / se
	if g.Metric.LowerIsBetter {
		return z > 1.959964
	}
	return z < -1.959964
}
