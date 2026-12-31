// Package query compiles typed question specs into parameterised SQL for the event store's dialect
// (PRD 6.4, 32.3). The client sends JSON, never SQL. Every user value travels as a bound argument;
// only names from the allow-lists here are written into SQL text.
//
// Dialects: DuckDB (tiny mode) here; ClickHouse (scale mode) is packages/query today and moves here
// with the scale backend. Both answer the same specs with the same row shapes, so one UI reads both.
package query

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/sources"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/webgoals"
)

// Error is a question that cannot be answered as asked; its message is for the person.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Message }

func bad(code, format string, a ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

type Range struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Timezone string `json:"timezone"`
}

type Filter struct {
	Dimension string `json:"dimension"`
	Op        string `json:"op"`
	Value     string `json:"value"`
}

// Spec is the union of question kinds; Kind says which fields apply.
type Spec struct {
	Kind      string   `json:"kind"`
	Range     *Range   `json:"range"`
	Compare   *Range   `json:"compare"`
	Filters   []Filter `json:"filters"`
	Metric    string   `json:"metric"`
	Interval  string   `json:"interval"`
	Dimension string   `json:"dimension"`
	Limit     int      `json:"limit"`
	// web vitals: which percentile (50, 75, 90, 95, 99; default 75)
	Percentile int `json:"percentile"`
	Series     []struct {
		Event string `json:"event"`
		Math  string `json:"math"`
	} `json:"series"`
	Breakdown string `json:"breakdown"`

	// web goals (PRD 9.11): the project's definitions, sent by the page
	Goals []webgoals.Goal `json:"goals"`

	// path cleaning (PRD 9.10): set by the server from the project's settings, never read from a request
	PathRules []webgoals.PathRule `json:"-"`

	// days rolled up into daily totals before their events left for the team's own copy (PRD 39.8):
	// set by the server; web totals and charts count raw events only from this day on, and the days
	// before from the rollups. Exact asks for the raw events instead, read back from the copy.
	RolledUntil string `json:"-"`
	RolledTZ    string `json:"-"` // the calendar the rollups were cut in; other zones read raw events
	Exact       bool   `json:"exact"`

	// funnels (PRD 10.4)
	Steps       []Events `json:"steps"`
	Window      float64  `json:"window"`
	Order       string   `json:"order"`
	Unit        string   `json:"unit"`
	AccountType string   `json:"accountType"`
	Exclusions  []struct {
		Events []string `json:"events"`
		From   int      `json:"from"`
		To     int      `json:"to"`
	} `json:"exclusions"`
	Conversions string `json:"conversions"`
	Step        int    `json:"step"`
	Outcome     string `json:"outcome"`
	Offset      int    `json:"offset"`

	// paths (PRD 10, "user paths"): pages (or pages and events) in order within a visit
	PathUnit  string   `json:"pathUnit"`  // page (default) | event
	StartAt   string   `json:"startAt"`   // begin at this page or event
	EndAt     string   `json:"endAt"`     // or lead up to it
	Length    int      `json:"length"`    // steps shown, 3 to 10
	Exclude   []string `json:"exclude"`   // pages or events left out before steps are counted
	DrillStep int      `json:"drillStep"` // with DrillNode: who was there at that step
	DrillNode string   `json:"drillNode"`

	// retention (PRD 10.5)
	Start   Events `json:"start"`
	Back    Events `json:"back"`
	Period  string `json:"period"`
	Periods int    `json:"periods"`
	Entry   string `json:"entry"`
	Mode    string `json:"mode"`
	Cohort  string `json:"cohort"`
	Index   int    `json:"index"`

	// people and accounts
	ID       string        `json:"id"`
	Events   []string      `json:"events"`
	Search   string        `json:"search"`
	Filter   *PersonFilter `json:"filter"`
	Type     string        `json:"type"`
	Sort     string        `json:"sort"`
	Desc     *bool         `json:"desc"`
	KeyEvent string        `json:"keyEvent"`
}

// Events is a step or a start: any of these events counts.
type Events struct {
	Events []string `json:"events"`
}

// PersonFilter narrows the people list.
type PersonFilter struct {
	Seen      string   `json:"seen"`
	Account   string   `json:"account"`
	Countries []string `json:"countries"`
	// identified: "yes" (signed in at least once) or "no"; sessions: "1", "2+" or "3+"
	Identified string `json:"identified"`
	Sessions   string `json:"sessions"`
}

// Parse reads a spec from JSON.
func Parse(b []byte) (Spec, error) {
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil || s.Kind == "" {
		return s, bad("invalid_query", "The question could not be read.")
	}
	return s, nil
}

// dimensions a filter or breakdown may use, as DuckDB expressions
var dimensions = map[string]string{
	"pathname":        "pathname",
	"host":            "host",
	"channel":         "channel",
	"referrer_domain": "CASE WHEN referrer_domain = '' THEN '(direct)' ELSE referrer_domain END",
	// named sources (X, Instagram, Google…): the utm_source tag first, then the referrer, else Direct
	"source":       sources.SQL(),
	"utm_source":   "utm_source",
	"utm_medium":   "utm_medium",
	"utm_campaign": "utm_campaign",
	"country_code": "country_code",
	"region_code":  "region_code",
	"city":         "city",
	"device_type":  "device_type",
	"browser":      "browser",
	"os":           "os",
	"event":        "event",
	// audience (Databuddy parity): the browser with its major version, and what script 0.3.10 sends
	"browser_version": "CASE WHEN browser = '' THEN '' WHEN browser_version = '' THEN browser ELSE browser || ' ' || split_part(browser_version, '.', 1) END",
	"language":        "coalesce(json_extract_string(properties, '$.\"$language\"'), '')",
	"timezone":        "coalesce(json_extract_string(properties, '$.\"$timezone\"'), '')",
	"screen":          "coalesce(json_extract_string(properties, '$.\"$screen_width\"') || '×' || json_extract_string(properties, '$.\"$screen_height\"'), '')",
}

// DimensionSQL is a Web dimension's expression over the events table ("" when there is none).
func DimensionSQL(name string) string { return dimensions[name] }

var tzRe = regexp.MustCompile(`^[A-Za-z_]+(?:/[A-Za-z_+-]+){0,2}$|^UTC$`)

// plan builds one statement with numbered arguments ($1, $2, ...), so a value can be used in several
// places and the text can be assembled in any order.
type plan struct {
	args     []any
	from, to time.Time // the widest range any where() in this plan reads
}

func (p *plan) add(v any) string {
	p.args = append(p.args, v)
	return fmt.Sprintf("$%d", len(p.args))
}

func zone(r *Range) (string, error) {
	t := r.Timezone
	if t == "" {
		t = "UTC"
	}
	if !tzRe.MatchString(t) {
		return "", bad("invalid_timezone", "Timezone '%s' is not recognised. Use an IANA name such as Europe/London.", t)
	}
	if _, err := time.LoadLocation(t); err != nil {
		return "", bad("invalid_timezone", "Timezone '%s' is not recognised. Use an IANA name such as Europe/London.", t)
	}
	return t, nil
}

func when(v, field string) (time.Time, error) {
	for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(l, v); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, bad("invalid_range", "The %s date is not a valid date.", field)
}

// where: tenant scope first, always (change log row 4), then bots out, then range and filters.
func where(p *plan, s store.Scope, r *Range, filters []Filter) (string, error) {
	parts := []string{"project_id = " + p.add(uint64(s.ProjectID)), "environment = " + p.add(s.Environment), "NOT is_bot"}
	if r != nil {
		from, err := when(r.From, "start")
		if err != nil {
			return "", err
		}
		to, err := when(r.To, "end")
		if err != nil {
			return "", err
		}
		parts = append(parts, "timestamp >= "+p.add(from), "timestamp < "+p.add(to))
		if p.from.IsZero() || from.Before(p.from) {
			p.from = from
		}
		if to.After(p.to) {
			p.to = to
		}
	}
	for _, f := range filters {
		if f.Dimension == "cohort" {
			c, err := cohortFilter(f, s)
			if err != nil {
				return "", err
			}
			parts = append(parts, c)
			continue
		}
		d, ok := dimensions[f.Dimension]
		if !ok {
			return "", bad("invalid_filter", "There is no filter called '%s'.", f.Dimension)
		}
		switch f.Op {
		case "is":
			parts = append(parts, d+" = "+p.add(f.Value))
		case "is_not":
			parts = append(parts, d+" != "+p.add(f.Value))
		case "contains":
			parts = append(parts, "contains(lower("+d+"), lower("+p.add(f.Value)+"))")
		case "not_contains":
			parts = append(parts, "NOT contains(lower("+d+"), lower("+p.add(f.Value)+"))")
		default:
			return "", bad("invalid_filter", "The filter '%s' is not supported.", f.Op)
		}
	}
	return strings.Join(parts, " AND "), nil
}

// scoped: web filters pick whole visits, then count everything in them (a channel is set on a
// visit's first pageview only; filtering events would make every visit a bounce).
func scoped(p *plan, s store.Scope, r *Range, filters []Filter) (string, error) {
	base, err := where(p, s, r, nil)
	if err != nil || len(filters) == 0 {
		return base, err
	}
	inner, err := where(p, s, r, filters)
	if err != nil {
		return "", err
	}
	return base + " AND session_id IN (SELECT session_id FROM events WHERE " + inner + " AND session_id != '')", nil
}

var intervals = map[string]string{"minute": "minute", "hour": "hour", "day": "day", "week": "week", "month": "month"}

// local turns a UTC column into wall time in zone (DuckDB's bundled ICU, no download).
func local(col, zone string) string {
	return fmt.Sprintf("timezone('%s', %s AT TIME ZONE 'UTC')", zone, col)
}

func bucket(interval, zone, col string) string {
	return fmt.Sprintf("date_trunc('%s', %s)", intervals[interval], local(col, zone))
}

// filled wraps a grouped query (with column t) so every bucket from the range start to its end
// appears, empty ones as zero: what ClickHouse's WITH FILL does.
func filled(p *plan, inner, interval, zone string, r *Range, cols []string) (string, error) {
	from, err := when(r.From, "start")
	if err != nil {
		return "", err
	}
	to, err := when(r.To, "end")
	if err != nil {
		return "", err
	}
	f := fmt.Sprintf("date_trunc('%s', %s)", intervals[interval], local("CAST("+p.add(from)+" AS TIMESTAMP)", zone))
	// never past now: an hour that hasn't happened is not a zero (it read as a collapse)
	t := local("least(CAST("+p.add(to)+" AS TIMESTAMP), CAST(timezone('UTC', current_timestamp) AS TIMESTAMP) + INTERVAL 1 MICROSECOND)", zone)
	sel := make([]string, 0, len(cols))
	for _, c := range cols {
		sel = append(sel, fmt.Sprintf("coalesce(d.%s, 0) AS %s", c, c))
	}
	return fmt.Sprintf(`WITH d AS (%s), g AS (SELECT unnest(range(%s, %s, INTERVAL 1 %s)) AS t)
		SELECT strftime(g.t, '%%Y-%%m-%%d %%H:%%M:%%S') AS t, %s FROM g LEFT JOIN d ON d.t = g.t ORDER BY g.t`,
		inner, f, t, strings.ToUpper(intervals[interval]), strings.Join(sel, ", ")), nil
}

// sessions built from events (PRD 9.4): a bounce is under 2 pageviews and no interaction;
// duration is last event minus first.
func sessions(w string) string {
	return `SELECT session_id, any_value(device_id) AS device_id,
		count(*) FILTER (WHERE event = '$pageview') AS s_pv,
		count(*) FILTER (WHERE event NOT IN ('$pageview', '$pageleave', '$heartbeat', '$web_vitals', '$script_inventory')) AS s_int,
		date_diff('second', min(timestamp), max(timestamp)) AS s_dur,
		arg_min(pathname, timestamp) AS entry_page,
		arg_max(pathname, timestamp) FILTER (WHERE event = '$pageview') AS exit_page,
		min(timestamp) AS started_at
		FROM events WHERE ` + w + ` AND session_id != '' GROUP BY session_id`
}

const bounce = "CASE WHEN count(*) = 0 THEN 0 ELSE round(100.0 * count(*) FILTER (WHERE s_pv < 2 AND s_int = 0) / count(*), 1) END"

var overview = `count(DISTINCT device_id) AS visitors,
	count(*) AS visits,
	CAST(coalesce(sum(s_pv), 0) AS BIGINT) AS pageviews,
	` + bounce + ` AS bounce_rate,
	CASE WHEN count(*) = 0 THEN 0 ELSE round(avg(s_dur)) END AS visit_duration,
	CASE WHEN count(*) = 0 THEN 0 ELSE round(sum(s_pv) / count(*), 2) END AS views_per_visit`

var overviewCols = []string{"visitors", "visits", "pageviews", "bounce_rate", "visit_duration", "views_per_visit"}

var metrics = map[string]string{
	"visitors":        "count(DISTINCT device_id)",
	"visits":          "count(*)",
	"pageviews":       "CAST(coalesce(sum(s_pv), 0) AS BIGINT)",
	"bounce_rate":     bounce,
	"visit_duration":  "CASE WHEN count(*) = 0 THEN 0 ELSE round(avg(s_dur)) END",
	"views_per_visit": "CASE WHEN count(*) = 0 THEN 0 ELSE round(sum(s_pv) / count(*), 2) END",
}

// Compile turns one spec into the plans that answer it.
func Compile(spec Spec, s store.Scope) ([]store.Plan, error) {
	var out []store.Plan
	one := func(build func(p *plan) (string, error)) error {
		p := &plan{}
		sql, err := build(p)
		if err != nil {
			return err
		}
		if len(spec.PathRules) > 0 {
			sql = cleanPaths(p, sql, spec.PathRules)
		}
		out = append(out, store.Plan{SQL: sql, Args: p.args, ProjectID: s.ProjectID, From: p.from, To: p.to})
		return nil
	}
	ranges := func() []*Range {
		rs := []*Range{spec.Range}
		if spec.Compare != nil {
			rs = append(rs, spec.Compare)
		}
		return rs
	}
	needRange := func() error {
		if spec.Range == nil {
			return bad("invalid_range", "Pick a date range.")
		}
		if _, ok := intervals[spec.Interval]; spec.Interval != "" && !ok {
			return bad("invalid_interval", "'%s' is not an interval.", spec.Interval)
		}
		return nil
	}

	switch spec.Kind {
	case "web_overview":
		if err := needRange(); err != nil {
			return nil, err
		}
		for _, r := range ranges() {
			if err := one(func(p *plan) (string, error) {
				w, err := scoped(p, s, spec.raw(r), spec.Filters)
				if err != nil {
					return "", err
				}
				if len(spec.Filters) == 0 {
					imp, _ := spec.importedDays(p, s, r)
					// rolled-up days: visitors come from merged sketches over those days and the raw
					// part together (each person once, about 0.8% off); imported history still adds
					nv, iv, approx, h := "n.v", "coalesce(sum(visitors), 0)", "false", ""
					if spec.raw(r) != r {
						nv, iv, approx = "h.hv", "coalesce(sum(visitors) FILTER (WHERE import_id != '"+RolledImportID+"'), 0)", "true"
						h = ", (" + hllEstimate(hllRegs("", "SELECT reg, rank FROM visitor_sketch WHERE "+spec.sketchDays(p, s, r)+" AND dimension = ''",
							"SELECT "+hllReg("device_id")+" AS reg, "+hllRank("device_id")+" AS rank FROM ("+sessions(w)+")"), "") + ") h"
					}
					// imported history adds in (PRD 9.13): rates come from the summed raw numbers
					return `SELECT CAST(` + nv + ` + i.v AS BIGINT) AS visitors, CAST(n.n + i.n AS BIGINT) AS visits, CAST(n.pv + i.pv AS BIGINT) AS pageviews,
						CASE WHEN n.n + i.n = 0 THEN 0 ELSE round(100.0 * (n.b + i.b) / (n.n + i.n), 1) END AS bounce_rate,
						CASE WHEN n.n + i.n = 0 THEN 0 ELSE round((n.dur + i.dur) / (n.n + i.n)) END AS visit_duration,
						CASE WHEN n.n + i.n = 0 THEN 0 ELSE round((n.pv + i.pv) / (n.n + i.n), 2) END AS views_per_visit, ` + approx + ` AS approx
						FROM (SELECT ` + rawCols + ` FROM (` + sessions(w) + `)) n,
						(SELECT ` + iv + ` AS v, coalesce(sum(visits), 0) AS n, coalesce(sum(bounces), 0) AS b,
							coalesce(sum(duration), 0) AS dur, coalesce(sum(pageviews), 0) AS pv FROM imported_daily WHERE ` + imp + ` AND dimension = '') i` + h, nil
				}
				return "SELECT " + overview + ", false AS approx FROM (" + sessions(w) + ")", nil
			}); err != nil {
				return nil, err
			}
		}

	case "web_series", "web_buckets":
		if err := needRange(); err != nil {
			return nil, err
		}
		sel, cols := overview, overviewCols
		if spec.Kind == "web_series" {
			m, ok := metrics[spec.Metric]
			if !ok {
				return nil, bad("invalid_metric", "'%s' is not a web metric.", spec.Metric)
			}
			sel, cols = m+" AS value", []string{"value"}
		}
		for _, r := range ranges() {
			if err := one(func(p *plan) (string, error) {
				z, err := zone(r)
				if err != nil {
					return "", err
				}
				rr := r
				if spec.Interval == "day" || spec.Interval == "week" || spec.Interval == "month" {
					rr = spec.raw(r) // the rolled-up days come from imported_daily below
				}
				w, err := scoped(p, s, rr, spec.Filters)
				if err != nil {
					return "", err
				}
				inner := "SELECT " + bucket(spec.Interval, z, "started_at") + " AS t, " + sel + " FROM (" + sessions(w) + ") GROUP BY 1"
				// imported history is daily: it adds into day, week and month charts, never hourly ones
				if len(spec.Filters) == 0 && (spec.Interval == "day" || spec.Interval == "week" || spec.Interval == "month") {
					imp, _ := spec.importedDays(p, s, r)
					msel := mergedOverview
					if spec.Kind == "web_series" {
						msel = mergedMetrics[spec.Metric] + " AS value"
					}
					raw, iv, hb := rawCols, "sum(visitors)", ""
					if spec.Interval != "day" && rr != r {
						// a week or month spans rolled days: one merged sketch per bucket counts each person once
						unit := "date_trunc('" + intervals[spec.Interval] + "', CAST(date AS TIMESTAMP))"
						raw, iv = noV, "coalesce(sum(visitors) FILTER (WHERE import_id != '"+RolledImportID+"'), 0)"
						hb = " UNION ALL SELECT t, hv, 0, 0, 0, 0 FROM (" + hllEstimate(hllRegs("t",
							"SELECT "+unit+" AS t, reg, rank FROM visitor_sketch WHERE "+spec.sketchDays(p, s, r)+" AND dimension = ''",
							"SELECT "+bucket(spec.Interval, z, "started_at")+" AS t, "+hllReg("device_id")+" AS reg, "+hllRank("device_id")+" AS rank FROM ("+sessions(w)+")"), "t") + ")"
					}
					inner = `SELECT t, ` + msel + ` FROM (
						SELECT ` + bucket(spec.Interval, z, "started_at") + ` AS t, ` + raw + ` FROM (` + sessions(w) + `) GROUP BY 1
						UNION ALL
						SELECT date_trunc('` + intervals[spec.Interval] + `', CAST(date AS TIMESTAMP)) AS t, ` + iv + ` AS v, sum(visits) AS n,
							sum(bounces) AS b, sum(duration) AS dur, sum(pageviews) AS pv FROM imported_daily WHERE ` + imp + ` AND dimension = '' GROUP BY 1` + hb + `
					) GROUP BY t`
				}
				return filled(p, inner, spec.Interval, z, r, cols)
			}); err != nil {
				return nil, err
			}
		}

	case "web_breakdown":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		limit := min(max(spec.Limit, 1), 200)
		if spec.Limit == 0 {
			limit = 10
		}
		if err := one(func(p *plan) (string, error) {
			rr := spec.Range
			if spec.Dimension == "entry_page" || spec.Dimension == "exit_page" || importedDims[spec.Dimension] {
				rr = spec.raw(spec.Range)
			}
			w, err := scoped(p, s, rr, spec.Filters)
			if err != nil {
				return "", err
			}
			if spec.Dimension == "entry_page" || spec.Dimension == "exit_page" {
				if len(spec.Filters) == 0 {
					imp, _ := spec.importedDays(p, s, spec.Range)
					raw, iv, hb, approx := rawCols, "sum(visitors)", "", ""
					if rr != spec.Range {
						raw, iv, approx = noV, "coalesce(sum(visitors) FILTER (WHERE import_id != '"+RolledImportID+"'), 0)", ", true AS approx"
						hb = " UNION ALL SELECT key, hv, 0, 0, 0, 0 FROM (" + hllEstimate(hllRegs("key",
							"SELECT key, reg, rank FROM visitor_sketch WHERE "+spec.sketchDays(p, s, spec.Range)+" AND dimension = "+p.add(spec.Dimension),
							"SELECT "+spec.Dimension+" AS key, "+hllReg("device_id")+" AS reg, "+hllRank("device_id")+" AS rank FROM ("+sessions(w)+") WHERE coalesce("+spec.Dimension+", '') != ''"), "key") + ")"
					}
					return fmt.Sprintf(`SELECT key, CAST(sum(v) AS BIGINT) AS visitors, CAST(sum(n) AS BIGINT) AS visits, CAST(sum(pv) AS BIGINT) AS pageviews,
						CASE WHEN sum(n) = 0 THEN 0 ELSE round(100.0 * sum(b) / sum(n), 1) END AS bounce_rate%s FROM (
						SELECT %s AS key, %s FROM (%s) WHERE coalesce(%s, '') != '' GROUP BY 1
						UNION ALL
						SELECT key, %s, sum(visits), sum(bounces), sum(duration), sum(pageviews) FROM imported_daily WHERE %s AND dimension = %s GROUP BY key%s
					) GROUP BY key ORDER BY visitors DESC, key LIMIT %d`, approx, spec.Dimension, raw, sessions(w), spec.Dimension, iv, imp, p.add(spec.Dimension), hb, limit), nil
				}
				return fmt.Sprintf(`SELECT %s AS key, count(DISTINCT device_id) AS visitors, count(*) AS visits,
					CAST(coalesce(sum(s_pv), 0) AS BIGINT) AS pageviews, %s AS bounce_rate
					FROM (%s) WHERE coalesce(%s, '') != '' GROUP BY 1 ORDER BY visitors DESC, key LIMIT %d`,
					spec.Dimension, bounce, sessions(w), spec.Dimension, limit), nil
			}
			d, ok := dimensions[spec.Dimension]
			if !ok {
				return "", bad("invalid_breakdown", "There is no breakdown called '%s'.", spec.Dimension)
			}
			pageOnly := ""
			if spec.Dimension == "pathname" {
				pageOnly = " AND event = '$pageview'"
			}
			native := fmt.Sprintf(`SELECT %s AS key, count(DISTINCT device_id) AS visitors, count(*) AS events, count(DISTINCT session_id) AS visits,
				count(*) FILTER (WHERE event = '$pageview') AS pageviews
				FROM events WHERE %s%s GROUP BY 1 HAVING key != ''`, d, w, pageOnly)
			if len(spec.Filters) == 0 && importedDims[spec.Dimension] {
				imp, _ := spec.importedDays(p, s, spec.Range)
				counts := "sum(pageviews)"
				if spec.Dimension == "event" {
					counts = "sum(events)"
				}
				iv, hb, approx := "sum(visitors)", "", ""
				if rr != spec.Range {
					native = fmt.Sprintf(`SELECT %s AS key, 0 AS visitors, count(*) AS events, count(DISTINCT session_id) AS visits,
						count(*) FILTER (WHERE event = '$pageview') AS pageviews
						FROM events WHERE %s%s GROUP BY 1 HAVING key != ''`, d, w, pageOnly)
					iv, approx = "coalesce(sum(visitors) FILTER (WHERE import_id != '"+RolledImportID+"'), 0)", ", true AS approx"
					hb = " UNION ALL SELECT key, hv, 0, 0, 0 FROM (" + hllEstimate(hllRegs("key",
						"SELECT key, reg, rank FROM visitor_sketch WHERE "+spec.sketchDays(p, s, spec.Range)+" AND dimension = "+p.add(spec.Dimension),
						"SELECT key, reg, rank FROM (SELECT "+d+" AS key, "+hllReg("device_id")+" AS reg, "+hllRank("device_id")+" AS rank FROM events WHERE "+w+pageOnly+") WHERE key != ''"), "key") + ")"
				}
				// total: every row's visitors, before the limit, so a row's share is of the whole
				return fmt.Sprintf(`SELECT *, CAST(sum(visitors) OVER () AS BIGINT) AS total FROM (SELECT key, CAST(sum(visitors) AS BIGINT) AS visitors, CAST(sum(events) AS BIGINT) AS events, CAST(sum(visits) AS BIGINT) AS visits, CAST(sum(pageviews) AS BIGINT) AS pageviews%s FROM (
					%s
					UNION ALL
					SELECT key, %s, %s, sum(visits), sum(pageviews) FROM imported_daily WHERE %s AND dimension = %s GROUP BY key%s
				) GROUP BY key) ORDER BY visitors DESC, key LIMIT %d`, approx, native, iv, counts, imp, p.add(spec.Dimension), hb, limit), nil
			}
			return "SELECT *, CAST(sum(visitors) OVER () AS BIGINT) AS total FROM (" + native + fmt.Sprintf(") ORDER BY visitors DESC, key LIMIT %d", limit), nil
		}); err != nil {
			return nil, err
		}

	case "web_vitals":
		// page speed (Core Web Vitals) from the script's $web_vitals events at one percentile (p50 to
		// p99, default p75): the site, with the share of loads rated good for each metric (the
		// experience score is weighted from those), then a breakdown (pages by default; or country,
		// region, city, browser), each with 10 or more loads
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		pct := map[int]string{50: "0.5", 75: "0.75", 90: "0.9", 95: "0.95", 99: "0.99"}[spec.Percentile]
		if spec.Percentile == 0 {
			pct = "0.75"
		}
		if pct == "" {
			return nil, bad("invalid_percentile", "percentile is 50, 75, 90, 95 or 99.")
		}
		val := func(k string) string {
			return fmt.Sprintf(`TRY_CAST(json_extract_string(properties, '$."$%s"') AS DOUBLE)`, k)
		}
		qp := func(k string) string {
			// fps: the low end is the slow one, so its percentile counts from the bottom
			q := pct
			if k == "fps" {
				q = strings.TrimSuffix(fmt.Sprintf("%.2f", 1-mustFloat(pct)), "0")
			}
			return fmt.Sprintf(`round(quantile_cont(%s, %s), 3) AS %s`, val(k), q, k)
		}
		// good thresholds (web.dev): FCP 1.8 s, LCP 2.5 s, INP 200 ms, CLS 0.1
		good := func(k string, at float64) string {
			return fmt.Sprintf(`round(avg(CASE WHEN %s IS NULL THEN NULL WHEN %s <= %g THEN 1.0 ELSE 0.0 END), 4) AS good_%s`, val(k), val(k), at, k)
		}
		cols := strings.Join([]string{qp("lcp"), qp("inp"), qp("cls"), qp("fcp"), qp("ttfb"), qp("fps"),
			good("fcp", 1800), good("lcp", 2500), good("inp", 200), good("cls", 0.1)}, ", ")
		dim := "pathname"
		if spec.Dimension != "" {
			d, ok := map[string]string{"pathname": "pathname", "country_code": "country_code", "region_code": "region_code", "city": "city", "browser": "browser"}[spec.Dimension]
			if !ok {
				return nil, bad("invalid_dimension", "Page speed breaks down by pathname, country_code, region_code, city or browser.")
			}
			dim = d
		}
		for _, byKey := range []bool{false, true} {
			if err := one(func(p *plan) (string, error) {
				w, err := scoped(p, s, spec.Range, spec.Filters)
				if err != nil {
					return "", err
				}
				if byKey {
					return "SELECT " + dim + " AS key, count(*) AS loads, " + cols + " FROM events WHERE " + w + " AND event = '$web_vitals' AND " + dim + " <> '' GROUP BY 1 HAVING count(*) >= 10 ORDER BY lcp DESC NULLS LAST LIMIT 12", nil
				}
				return "SELECT count(*) AS loads, " + cols + " FROM events WHERE " + w + " AND event = '$web_vitals'", nil
			}); err != nil {
				return nil, err
			}
		}

	case "web_contacts":
		// who reached out (script 0.4.0's $contact): the total against all visitors, then by channel,
		// by the page they tapped on, and by the source of the visit they tapped in
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		// website taps only (app taps have no page; the App page shows those), against website visitors
		ch := `coalesce(json_extract_string(properties, '$.channel'), '')`
		web := `event = '$contact' AND pathname != ''`
		for _, q := range []string{
			`SELECT count(*) FILTER (WHERE ` + web + `) AS contacts, count(DISTINCT device_id) FILTER (WHERE ` + web + `) AS contacted, count(DISTINCT device_id) FILTER (WHERE event = '$pageview') AS visitors FROM events WHERE %[1]s`,
			`SELECT ` + ch + ` AS key, count(*) AS contacts, count(DISTINCT device_id) AS visitors FROM events WHERE %[1]s AND ` + web + ` GROUP BY 1 HAVING key != '' ORDER BY contacts DESC LIMIT 12`,
			`SELECT pathname AS key, count(*) AS contacts, count(DISTINCT device_id) AS visitors FROM events WHERE %[1]s AND ` + web + ` GROUP BY 1 ORDER BY contacts DESC LIMIT 12`,
			`WITH c AS (SELECT session_id, device_id FROM events WHERE %[1]s AND ` + web + ` AND session_id != ''),
				src AS (SELECT session_id, arg_min(%[2]s, timestamp) AS key FROM events WHERE %[1]s AND session_id IN (SELECT session_id FROM c) GROUP BY 1)
				SELECT coalesce(src.key, 'Direct') AS key, count(*) AS contacts, count(DISTINCT c.device_id) AS visitors FROM c LEFT JOIN src USING (session_id) GROUP BY 1 ORDER BY contacts DESC LIMIT 12`,
		} {
			if err := one(func(p *plan) (string, error) {
				w, err := scoped(p, s, spec.Range, spec.Filters)
				return fmt.Sprintf(q, w, dimensions["source"]), err
			}); err != nil {
				return nil, err
			}
		}

	case "web_reading":
		// how far people read (script 0.4.0's $pageleave): read to the end = 90% of the page or more,
		// and 15 seconds or more in view; then each page with 5 or more reads, and how many got past
		// each quarter
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		depth := `TRY_CAST(json_extract_string(properties, '$."$scroll_depth"') AS DOUBLE)`
		ms := `TRY_CAST(json_extract_string(properties, '$."$engaged_ms"') AS DOUBLE)`
		cols := `count(*) AS reads,
			round(100.0 * avg(CASE WHEN ` + depth + ` >= 90 AND ` + ms + ` >= 15000 THEN 1.0 ELSE 0.0 END), 1) AS read_to_end,
			round(avg(` + depth + `)) AS depth,
			round(median(` + ms + `) / 1000) AS seconds,
			round(100.0 * avg(CASE WHEN ` + depth + ` >= 25 THEN 1.0 ELSE 0.0 END), 1) AS d25,
			round(100.0 * avg(CASE WHEN ` + depth + ` >= 50 THEN 1.0 ELSE 0.0 END), 1) AS d50,
			round(100.0 * avg(CASE WHEN ` + depth + ` >= 75 THEN 1.0 ELSE 0.0 END), 1) AS d75,
			round(100.0 * avg(CASE WHEN ` + depth + ` >= 90 THEN 1.0 ELSE 0.0 END), 1) AS d100`
		for _, byPage := range []bool{false, true} {
			if err := one(func(p *plan) (string, error) {
				w, err := scoped(p, s, spec.Range, spec.Filters)
				w += " AND event = '$pageleave' AND " + depth + " IS NOT NULL"
				if byPage {
					return "SELECT pathname AS key, " + cols + " FROM events WHERE " + w + " AND pathname != '' GROUP BY 1 HAVING count(*) >= 5 ORDER BY reads DESC, key LIMIT 20", err
				}
				return "SELECT " + cols + " FROM events WHERE " + w, err
			}); err != nil {
				return nil, err
			}
		}

	case "web_goals":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		if len(spec.Goals) == 0 || len(spec.Goals) > 50 {
			return nil, bad("invalid_goals", "Send between 1 and 50 goals.")
		}
		if err := one(func(p *plan) (string, error) {
			w, err := scoped(p, s, spec.Range, spec.Filters)
			if err != nil {
				return "", err
			}
			var parts []string
			for i := range spec.Goals {
				g := spec.Goals[i]
				if f, m := webgoals.Check(&g); f != "" {
					return "", bad("invalid_goals", "%s", m)
				}
				cond := goalCond(p, g)
				revenue := "CAST(NULL AS DOUBLE)"
				if g.RevenueProp != "" {
					revenue = "sum(TRY_CAST(json_extract_string(properties, " + p.add(`$."`+g.RevenueProp+`"`) + ") AS DOUBLE))"
				}
				parts = append(parts, fmt.Sprintf(`SELECT %s AS id, %d AS ord, count(DISTINCT device_id) AS uniques, count(*) AS total, %s AS revenue
					FROM base WHERE %s`, p.add(g.ID), i, revenue, cond))
			}
			return `WITH base AS (SELECT device_id, event, pathname, properties FROM events WHERE ` + w + `)
				SELECT id, uniques, total, revenue FROM (` + strings.Join(parts, " UNION ALL ") + `) ORDER BY ord`, nil
		}); err != nil {
			return nil, err
		}
		// everyone in the same range and filters, for the conversion rate
		if err := one(func(p *plan) (string, error) {
			w, err := scoped(p, s, spec.Range, spec.Filters)
			if err != nil {
				return "", err
			}
			return `SELECT count(DISTINCT device_id) AS visitors FROM events WHERE ` + w, nil
		}); err != nil {
			return nil, err
		}

	case "web_funnel":
		// goals in order within one visit: each step's first time at or after the step before
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		if len(spec.Goals) < 2 || len(spec.Goals) > 10 {
			return nil, bad("invalid_goals", "A funnel has 2 to 10 steps.")
		}
		if err := one(func(p *plan) (string, error) {
			w, err := scoped(p, s, spec.Range, spec.Filters)
			if err != nil {
				return "", err
			}
			ctes := []string{`base AS (SELECT session_id, timestamp, event, pathname, properties FROM events WHERE ` + w + ` AND session_id != '')`}
			var counts []string
			for i := range spec.Goals {
				g := spec.Goals[i]
				if f, m := webgoals.Check(&g); f != "" {
					return "", bad("invalid_goals", "%s", m)
				}
				c := goalCond(p, g)
				if i == 0 {
					ctes = append(ctes, fmt.Sprintf(`s0 AS (SELECT session_id, min(timestamp) AS t FROM base WHERE %s GROUP BY 1)`, c))
				} else {
					ctes = append(ctes, fmt.Sprintf(`s%d AS (SELECT b.session_id, min(b.timestamp) AS t FROM base b JOIN s%d prev ON prev.session_id = b.session_id
						WHERE %s AND b.timestamp >= prev.t GROUP BY 1)`, i, i-1, strings.ReplaceAll(c, "pathname", "b.pathname")))
				}
				counts = append(counts, fmt.Sprintf(`SELECT %d AS step, count(*) AS visits FROM s%d`, i, i))
			}
			return `WITH ` + strings.Join(ctes, ",\n") + ` ` + strings.Join(counts, " UNION ALL ") + ` ORDER BY step`, nil
		}); err != nil {
			return nil, err
		}

	case "web_live":
		now := time.Now().UTC()
		recent := func(p *plan, since, until time.Time) (string, error) {
			w, err := where(p, s, nil, spec.Filters)
			if err != nil {
				return "", err
			}
			w += " AND timestamp >= " + p.add(since)
			if !until.IsZero() {
				w += " AND timestamp < " + p.add(until)
			}
			return w, nil
		}
		if err := one(func(p *plan) (string, error) {
			w, err := recent(p, now.Add(-5*time.Minute), time.Time{})
			return "SELECT count(DISTINCT device_id) AS visitors FROM events WHERE " + w, err
		}); err != nil {
			return nil, err
		}
		for _, d := range []struct{ dim, extra string }{{"pathname", " AND event = '$pageview'"}, {"referrer_domain", ""}, {"country_code", ""}} {
			if err := one(func(p *plan) (string, error) {
				w, err := recent(p, now.Add(-5*time.Minute), time.Time{})
				return fmt.Sprintf("SELECT %s AS key, count(DISTINCT device_id) AS visitors FROM events WHERE %s%s GROUP BY 1 HAVING key != '' ORDER BY visitors DESC LIMIT 3", dimensions[d.dim], w, d.extra), err
			}); err != nil {
				return nil, err
			}
		}
		if err := one(func(p *plan) (string, error) {
			w, err := recent(p, now.Add(-30*time.Minute), time.Time{})
			if err != nil {
				return "", err
			}
			start := now.Truncate(time.Minute).Add(-29 * time.Minute)
			return fmt.Sprintf(`WITH d AS (SELECT date_trunc('minute', timestamp) AS t, count(DISTINCT device_id) AS value FROM events WHERE %s GROUP BY 1),
				g AS (SELECT unnest(range(CAST(%s AS TIMESTAMP), CAST(%s AS TIMESTAMP), INTERVAL 1 MINUTE)) AS t)
				SELECT strftime(g.t, '%%Y-%%m-%%d %%H:%%M:%%S') AS t, coalesce(d.value, 0) AS value FROM g LEFT JOIN d ON d.t = g.t ORDER BY g.t`,
				w, p.add(start), p.add(start.Add(30*time.Minute))), nil
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			w, err := recent(p, now.Add(-10*time.Minute), now.Add(-5*time.Minute))
			return "SELECT count(DISTINCT device_id) AS visitors FROM events WHERE " + w, err
		}); err != nil {
			return nil, err
		}

	case "event_names":
		if err := one(func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			return "SELECT event, count(*) AS total, strftime(max(timestamp), '%Y-%m-%dT%H:%M:%S.000Z') AS last_seen FROM events WHERE " + w + " GROUP BY 1 ORDER BY total DESC LIMIT 500", err
		}); err != nil {
			return nil, err
		}

	case "flag_exposures":
		// feature flags (FX-8): who saw each flag's variants in the range, from $flag_exposure
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		if err := one(func(p *plan) (string, error) {
			w, err := scoped(p, s, spec.Range, nil)
			if err != nil {
				return "", err
			}
			return `SELECT json_extract_string(properties, '$."$flag"') AS flag, json_extract_string(properties, '$."$variant"') AS variant,
				count(DISTINCT device_id) AS people, count(*) AS exposures, strftime(max(timestamp), '%Y-%m-%dT%H:%M:%S.000Z') AS last_seen
				FROM events WHERE ` + w + ` AND event = '$flag_exposure' GROUP BY 1, 2 ORDER BY 1, people DESC LIMIT 2000`, nil
		}); err != nil {
			return nil, err
		}

	case "paths":
		if err := one(func(p *plan) (string, error) { return pathsSQL(p, spec, s) }); err != nil {
			return nil, err
		}

	case "web_stuck":
		// where people got stuck: rage and dead clicks, and quick backs (stuck.go)
		if err := one(func(p *plan) (string, error) { return stuckSQL(p, spec, s) }); err != nil {
			return nil, err
		}

	default:
		plans, err := compileMore(spec, s)
		if err != nil {
			return nil, err
		}
		out = append(out, plans...)
	}
	return out, nil
}

// goalCond: the rows that count for a goal (PRD 9.11): a page by path (* matches anything), or an
// event, optionally only when one property has one value
func goalCond(p *plan, g webgoals.Goal) string {
	if g.Kind == "path" {
		pat := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(g.Match)
		return "event = '$pageview' AND pathname LIKE " + p.add(strings.ReplaceAll(pat, "*", "%")) + ` ESCAPE '\'`
	}
	c := "event = " + p.add(g.Match)
	if g.PropKey != "" {
		c += " AND json_extract_string(properties, " + p.add(`$."`+g.PropKey+`"`) + ") = " + p.add(g.PropValue)
	}
	return c
}

var fromEvents = regexp.MustCompile(`FROM events( e)?\b`)

// cleanPaths makes every read of the events table see cleaned page paths: the first rule whose
// pattern matches the whole path gives its alias (PRD 9.10). Rules are applied at query time, so they
// cover past data, and cards, filters, goals and funnels all agree.
func cleanPaths(p *plan, sql string, rules []webgoals.PathRule) string {
	expr := "CASE"
	for _, r := range rules {
		expr += " WHEN regexp_full_match(pathname, " + p.add(r.Pattern) + ") THEN " + p.add(r.Alias)
	}
	expr += " ELSE pathname END"
	src := "(SELECT * REPLACE (" + expr + " AS pathname) FROM events)"
	return fromEvents.ReplaceAllStringFunc(sql, func(m string) string {
		if strings.HasSuffix(m, " e") {
			return "FROM " + src + " AS e"
		}
		return "FROM " + src + " AS events"
	})
}

/* ── imported history (PRD 9.13) ── */

// rawCols: a set of visits as raw totals (visitors, visits, bounces, seconds, pageviews), so rates
// can be worked out after native and imported numbers are added together
const rawRest = `count(*) AS n, count(*) FILTER (WHERE s_pv < 2 AND s_int = 0) AS b,
	coalesce(sum(s_dur), 0) AS dur, coalesce(sum(s_pv), 0) AS pv`
const rawCols = `count(DISTINCT device_id) AS v, ` + rawRest

// noV: the raw columns without visitors, when merged sketches count them instead
const noV = `0 AS v, ` + rawRest

var mergedMetrics = map[string]string{
	"visitors":        "CAST(sum(v) AS BIGINT)",
	"visits":          "CAST(sum(n) AS BIGINT)",
	"pageviews":       "CAST(sum(pv) AS BIGINT)",
	"bounce_rate":     "CASE WHEN sum(n) = 0 THEN 0 ELSE round(100.0 * sum(b) / sum(n), 1) END",
	"visit_duration":  "CASE WHEN sum(n) = 0 THEN 0 ELSE round(sum(dur) / sum(n)) END",
	"views_per_visit": "CASE WHEN sum(n) = 0 THEN 0 ELSE round(sum(pv) / sum(n), 2) END",
}

var mergedOverview = mergedMetrics["visitors"] + " AS visitors, " + mergedMetrics["visits"] + " AS visits, " + mergedMetrics["pageviews"] + " AS pageviews, " +
	mergedMetrics["bounce_rate"] + " AS bounce_rate, " + mergedMetrics["visit_duration"] + " AS visit_duration, " + mergedMetrics["views_per_visit"] + " AS views_per_visit"

// importedDims: the cards an export can fill (channel comes only from GA4's files)
var importedDims = map[string]bool{"channel": true, "pathname": true, "referrer_domain": true, "utm_source": true, "utm_medium": true, "utm_campaign": true,
	"country_code": true, "region_code": true, "device_type": true, "browser": true, "os": true, "event": true}

// importedDays: the condition for this project's imported days inside a range, by the range's own
// calendar (imported rows are whole days in the project's time)
// spec.importedDays: importedDays, plus this project's own rollups for exactly the days the raw
// events leave out (none when the question reads raw events for the whole range)
func (spec Spec) importedDays(p *plan, s store.Scope, r *Range) (string, bool) {
	cond, ok := importedDays(p, s, r)
	if !ok {
		return cond, ok
	}
	if rr := spec.raw(r); rr != r {
		return cond + " AND (import_id != '" + RolledImportID + "' OR date < CAST(" + p.add(spec.RolledUntil) + " AS DATE))", true
	}
	return cond + " AND import_id != '" + RolledImportID + "'", true
}

func importedDays(p *plan, s store.Scope, r *Range) (string, bool) {
	if r == nil {
		return "false", false
	}
	from, err1 := when(r.From, "start")
	to, err2 := when(r.To, "end")
	if err1 != nil || err2 != nil {
		return "false", false
	}
	loc := time.UTC
	if r.Timezone != "" {
		if l, err := time.LoadLocation(r.Timezone); err == nil {
			loc = l
		}
	}
	f, t := from.In(loc).Format("2006-01-02"), to.In(loc).Format("2006-01-02")
	return "project_id = " + p.add(uint64(s.ProjectID)) + " AND environment = " + p.add(s.Environment) +
		" AND date >= CAST(" + p.add(f) + " AS DATE) AND date < CAST(" + p.add(t) + " AS DATE)", true
}

// raw is the part of a range raw events answer: all of it, unless days at its start were rolled up
// (and the question has no filters, which rollups cannot apply, and did not ask for exact numbers)
func (spec Spec) raw(r *Range) *Range {
	if r == nil || spec.RolledUntil == "" || spec.Exact || len(spec.Filters) > 0 {
		return r
	}
	if tz := r.Timezone; tz != spec.RolledTZ && !(tz == "" && spec.RolledTZ == "UTC") {
		return r // day edges differ from the rollups': the raw events (read back if need be) answer
	}
	loc := time.UTC
	if r.Timezone != "" {
		if l, err := time.LoadLocation(r.Timezone); err == nil {
			loc = l
		}
	}
	d, err := time.ParseInLocation("2006-01-02", spec.RolledUntil, loc)
	if err != nil {
		return r
	}
	from, err := when(r.From, "start")
	if err != nil || !from.Before(d) {
		return r
	}
	out := *r
	out.From = d.UTC().Format(time.RFC3339)
	if to, err := when(r.To, "end"); err == nil && !d.Before(to) {
		out.From = out.To // the whole range is rolled up: raw events add nothing
	}
	return &out
}

// RolledImportID marks the rows the rollup writes in imported_daily, apart from imported history
const RolledImportID = "rollup:native"

// Rollup gives the statements that turn one day of a project's events into daily rows in
// imported_daily: the totals and every dimension web breakdowns merge (PRD 39.8, offload). The day
// is a calendar day in tz. Run them in one transaction; a day rolled again replaces its rows.
func Rollup(s store.Scope, day string, tz string) ([]store.Plan, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
		tz = "UTC"
	}
	d, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return nil, err
	}
	r := &Range{From: d.UTC().Format(time.RFC3339), To: d.AddDate(0, 0, 1).UTC().Format(time.RFC3339), Timezone: tz}
	var out []store.Plan
	add := func(build func(p *plan) (string, error)) error {
		p := &plan{}
		sql, err := build(p)
		if err != nil {
			return err
		}
		out = append(out, store.Plan{SQL: sql, Args: p.args})
		return nil
	}
	head := func(p *plan) string {
		return "INSERT INTO imported_daily (project_id, environment, import_id, date, dimension, key, visitors, visits, bounces, duration, pageviews, events) SELECT " +
			p.add(uint64(s.ProjectID)) + ", " + p.add(s.Environment) + ", '" + RolledImportID + "', CAST(" + p.add(day) + " AS DATE), "
	}
	if err := add(func(p *plan) (string, error) {
		return "DELETE FROM imported_daily WHERE project_id = " + p.add(uint64(s.ProjectID)) + " AND environment = " + p.add(s.Environment) +
			" AND import_id = '" + RolledImportID + "' AND date = CAST(" + p.add(day) + " AS DATE)", nil
	}); err != nil {
		return nil, err
	}
	sk := func(p *plan) string {
		return "INSERT INTO visitor_sketch (project_id, environment, date, dimension, key, reg, rank) SELECT " +
			p.add(uint64(s.ProjectID)) + ", " + p.add(s.Environment) + ", CAST(" + p.add(day) + " AS DATE), "
	}
	if err := add(func(p *plan) (string, error) {
		return "DELETE FROM visitor_sketch WHERE project_id = " + p.add(uint64(s.ProjectID)) + " AND environment = " + p.add(s.Environment) +
			" AND date = CAST(" + p.add(day) + " AS DATE)", nil
	}); err != nil {
		return nil, err
	}
	// sketches: the day's visitors, overall and per card key, as HyperLogLog registers
	if err := add(func(p *plan) (string, error) {
		w, err := where(p, s, r, nil)
		if err != nil {
			return "", err
		}
		h := sk(p)
		return h + "'', '', reg, max(rank) FROM (SELECT " + hllReg("device_id") + " AS reg, " + hllRank("device_id") + " AS rank FROM (" + sessions(w) + ")) GROUP BY reg", nil
	}); err != nil {
		return nil, err
	}
	for _, dim := range []string{"entry_page", "exit_page"} {
		dim := dim
		if err := add(func(p *plan) (string, error) {
			w, err := where(p, s, r, nil)
			if err != nil {
				return "", err
			}
			h := sk(p)
			return h + "'" + dim + "', key, reg, max(rank) FROM (SELECT " + dim + " AS key, " + hllReg("device_id") + " AS reg, " + hllRank("device_id") + " AS rank FROM (" + sessions(w) + ") WHERE coalesce(" + dim + ", '') != '') GROUP BY key, reg", nil
		}); err != nil {
			return nil, err
		}
	}
	// the day's totals
	if err := add(func(p *plan) (string, error) {
		w, err := where(p, s, r, nil)
		if err != nil {
			return "", err
		}
		h := head(p)
		return h + "'', '', v, n, b, dur, pv, 0 FROM (SELECT " + rawCols + " FROM (" + sessions(w) + "))", nil
	}); err != nil {
		return nil, err
	}
	// entry and exit pages come from visits
	for _, dim := range []string{"entry_page", "exit_page"} {
		dim := dim
		if err := add(func(p *plan) (string, error) {
			w, err := where(p, s, r, nil)
			if err != nil {
				return "", err
			}
			h := head(p)
			return h + "'" + dim + "', key, v, n, b, dur, pv, 0 FROM (SELECT " + dim + " AS key, " + rawCols + " FROM (" + sessions(w) + ") WHERE coalesce(" + dim + ", '') != '' GROUP BY 1)", nil
		}); err != nil {
			return nil, err
		}
	}
	// the other breakdowns count events
	dims := make([]string, 0, len(importedDims))
	for k := range importedDims {
		dims = append(dims, k)
	}
	sort.Strings(dims)
	for _, dim := range dims {
		dim := dim
		col, ok := dimensions[dim]
		if !ok {
			continue
		}
		if err := add(func(p *plan) (string, error) {
			w, err := where(p, s, r, nil)
			if err != nil {
				return "", err
			}
			pageOnly := ""
			if dim == "pathname" {
				pageOnly = " AND event = '$pageview'"
			}
			h := head(p)
			return h + "'" + dim + "', key, visitors, visits, 0, 0, CASE WHEN '" + dim + "' = 'event' THEN 0 ELSE events END, CASE WHEN '" + dim + "' = 'event' THEN events ELSE 0 END FROM (" +
				"SELECT " + col + " AS key, count(DISTINCT device_id) AS visitors, count(*) AS events, count(DISTINCT session_id) AS visits FROM events WHERE " + w + pageOnly + " GROUP BY 1 HAVING key != '')", nil
		}); err != nil {
			return nil, err
		}
		if err := add(func(p *plan) (string, error) {
			w, err := where(p, s, r, nil)
			if err != nil {
				return "", err
			}
			pageOnly := ""
			if dim == "pathname" {
				pageOnly = " AND event = '$pageview'"
			}
			h := sk(p)
			return h + "'" + dim + "', key, reg, max(rank) FROM (SELECT " + col + " AS key, " + hllReg("device_id") + " AS reg, " + hllRank("device_id") + " AS rank FROM events WHERE " + w + pageOnly + ") WHERE key != '' GROUP BY key, reg", nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Rolled reads how far a project's rollups reach, for Spec.RolledUntil and Spec.RolledTZ
func Rolled(db *sql.DB, project int64, env string) (until, tz string) {
	if db != nil {
		db.QueryRow(`SELECT rolled_until, tz FROM rollup_state WHERE project_id = ? AND environment = ?`, project, env).Scan(&until, &tz)
	}
	return until, tz
}

/* ── HyperLogLog in SQL (PRD 40): p = 14, 16384 registers, about 0.8% standard error. The 64-bit
 * hash's top 14 bits pick the register; the rank is where the first 1 falls in the other 50. Sketches
 * merge by max(rank) per register, so days, late events and the raw part all fold in safely. */

const hllMask = "1125899906842623" // 2^50 - 1

func hllReg(c string) string { return "CAST(hash(" + c + ") >> 50 AS USMALLINT)" }

func hllRank(c string) string {
	w := "(hash(" + c + ") & " + hllMask + ")"
	return "CAST(CASE WHEN " + w + " = 0 THEN 51 ELSE 50 - CAST(floor(log2(CAST(" + w + " AS DOUBLE))) AS INTEGER) END AS UTINYINT)"
}

// hllRegs merges register rows (g..., reg, rank) from every part
func hllRegs(g string, parts ...string) string {
	if g != "" {
		return "SELECT " + g + ", reg, max(rank) AS rank FROM (" + strings.Join(parts, " UNION ALL ") + ") GROUP BY " + g + ", reg"
	}
	return "SELECT reg, max(rank) AS rank FROM (" + strings.Join(parts, " UNION ALL ") + ") GROUP BY reg"
}

// hllEstimate counts merged registers: hv per g (linear counting while registers are mostly empty)
func hllEstimate(regs, g string) string {
	sel, grp := "", ""
	if g != "" {
		sel, grp = g+", ", " GROUP BY "+g
	}
	const m = "16384.0"
	return "SELECT " + sel + "CAST(round(CASE WHEN e <= 2.5 * " + m + " AND k < " + m + " THEN " + m + " * ln(" + m + " / (" + m + " - k)) ELSE e END) AS BIGINT) AS hv FROM (SELECT " + sel +
		"count(*) AS k, (0.7213 / (1 + 1.079 / " + m + ")) * " + m + " * " + m + " / (coalesce(sum(pow(2.0, -CAST(rank AS DOUBLE))), 0) + " + m + " - count(*)) AS e FROM (" + regs + ")" + grp + ")"
}

// sketchDays: the rolled days of a range whose sketches stand in for raw events
func (spec Spec) sketchDays(p *plan, s store.Scope, r *Range) string {
	loc := time.UTC
	if l, err := time.LoadLocation(spec.RolledTZ); err == nil {
		loc = l
	}
	from, _ := when(r.From, "start")
	return "project_id = " + p.add(uint64(s.ProjectID)) + " AND environment = " + p.add(s.Environment) +
		" AND date >= CAST(" + p.add(from.In(loc).Format("2006-01-02")) + " AS DATE) AND date < CAST(" + p.add(spec.RolledUntil) + " AS DATE)"
}

func mustFloat(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}
