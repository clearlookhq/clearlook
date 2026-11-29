package query

import (
	"fmt"
	"strings"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* ── funnels (PRD 10.4) ─────────────────────────────────────
 * One row per person (or visit, or account): how far they got (level), the
 * second they reached each step (t1..tn, NULL when not), the breakdown value
 * of their first step, and `reached`: per step, how many runs got there.
 *
 *   ordered modes  every first-step event in the range is a possible start;
 *                  from it, each step is the first matching event after the
 *                  step before (strictly after when a step reuses the event
 *                  before it, or for strict_increase), inside the window.
 *                  The start that gets furthest wins (ClickHouse windowFunnel).
 *   strict_order   the next step must be their very next event
 *   any order      the first time of each step; level = how many of the
 *                  first k steps fall inside one window
 *   every          (in order only) runs one after another: after a finish the
 *                  next start must come later, after an expiry later than the
 *                  window; each run adds to `reached`
 *   exclusions     an excluded event between step `from` and step `to` (or
 *                  the window's end) leaves the person out
 * Entry must be inside the range; the scan runs one window past its end.
 * ──────────────────────────────────────────────────────────── */

func funnelAgg(n int) string {
	reached := make([]string, n)
	med := make([]string, n)
	p90 := make([]string, n)
	for i := 0; i < n; i++ {
		reached[i] = fmt.Sprintf("CAST(coalesce(sum(reached[%d]), 0) AS BIGINT)", i+1)
		if i == 0 {
			med[i], p90[i] = "0", "0"
			continue
		}
		g := fmt.Sprintf("t%d - t%d", i+1, i)
		c := fmt.Sprintf("level >= %d AND t%d >= t%d", i+1, i+1, i)
		med[i] = fmt.Sprintf("round(quantile_cont(%s, 0.5) FILTER (WHERE %s))", g, c)
		p90[i] = fmt.Sprintf("round(quantile_cont(%s, 0.9) FILTER (WHERE %s))", g, c)
	}
	return fmt.Sprintf("[%s] AS steps, [%s] AS median_s, [%s] AS p90_s", strings.Join(reached, ", "), strings.Join(med, ", "), strings.Join(p90, ", "))
}

func funnelPeople(p *plan, s store.Scope, spec Spec, conversions string) (string, error) {
	n := len(spec.Steps)
	if n < 2 || n > 20 {
		return "", bad("invalid_steps", "A funnel needs between 2 and 20 steps.")
	}
	if !(spec.Window >= 60 && spec.Window <= 365*86400) {
		return "", bad("invalid_window", "The conversion window must be between 1 minute and 365 days.")
	}
	order := spec.Order
	if order == "" {
		order = "sequential"
	}
	switch order {
	case "sequential", "strict_order", "strict_increase", "strict_dedup", "any":
	default:
		return "", bad("invalid_order", "'%s' is not a supported ordering.", order)
	}
	every := conversions == "every"
	if every && order != "sequential" {
		return "", bad("invalid_conversions", "Counting every conversion works with steps in order.")
	}
	if len(spec.Exclusions) > 5 {
		return "", bad("invalid_exclusion", "Use at most 5 exclusions.")
	}
	W := int64(spec.Window)
	unit, err := unitSQL(p, spec.Unit, spec.AccountType)
	if err != nil {
		return "", err
	}
	from, to, err := span(spec.Range)
	if err != nil {
		return "", err
	}
	bd, err := dim(spec.Breakdown, s)
	if err != nil {
		return "", err
	}

	var all []string
	evIn := func(evs []string, what string) (string, error) {
		c := clean(evs)
		if len(c) == 0 || len(c) > 10 {
			return "", bad("invalid_steps", "%s needs between 1 and 10 events.", what)
		}
		all = append(all, c...)
		return "list_contains(" + p.add(c) + ", event)", nil
	}
	conds := make([]string, n)
	for i, st := range spec.Steps {
		c, err := evIn(st.Events, fmt.Sprintf("Step %d", i+1))
		if err != nil {
			return "", err
		}
		conds[i] = c
	}
	type excl struct {
		cond     string
		from, to int
	}
	var ex []excl
	for i, e := range spec.Exclusions {
		if !(e.From >= 1 && e.To > e.From && e.To <= n) {
			return "", bad("invalid_exclusion", "Exclusion %d must run from one step to a later one.", i+1)
		}
		c, err := evIn(e.Events, fmt.Sprintf("Exclusion %d", i+1))
		if err != nil {
			return "", err
		}
		ex = append(ex, excl{c, e.From, e.To})
	}
	toSec := to.Unix()
	src := pev(p, s)
	w, err := where(p, s, nil, spec.Filters)
	if err != nil {
		return "", err
	}
	scan := fmt.Sprintf("%s AND timestamp >= %s AND timestamp < %s + INTERVAL (%d) SECOND AND %s != ''", w, p.add(from), tstamp(p, to), W, unit)
	if order != "strict_order" { // strict order reads every event: no other event may come between steps
		seen := map[string]bool{}
		var u []string
		for _, e := range all {
			if !seen[e] {
				seen[e] = true
				u = append(u, e)
			}
		}
		scan += " AND list_contains(" + p.add(u) + ", event)"
	}

	// per unit: sorted seconds of each step and exclusion, all events (strict order), and what we show
	empty := "CAST([] AS BIGINT[])"
	cols := []string{
		"pk",
		fmt.Sprintf("arg_min(bdv, sec) FILTER (WHERE m1 AND sec < %d) AS key", toSec),
		"CAST(bool_or(ident) AS INTEGER) AS identified",
		"arg_max(cc, sec) AS country",
		"max(ts) AS last_at",
	}
	evCols := []string{unit + " AS pk", "CAST(epoch(timestamp) AS BIGINT) AS sec", "timestamp AS ts", "CAST(" + bd + " AS VARCHAR) AS bdv", "user_id != '' AS ident", "country_code AS cc"}
	for i, c := range conds {
		evCols = append(evCols, fmt.Sprintf("%s AS m%d", c, i+1))
		extra := ""
		if i == 0 {
			extra = fmt.Sprintf(" AND sec < %d", toSec)
		}
		cols = append(cols, fmt.Sprintf("coalesce(list_sort(list(sec) FILTER (WHERE m%d%s)), %s) AS a%d", i+1, extra, empty, i+1))
	}
	for i, e := range ex {
		evCols = append(evCols, fmt.Sprintf("%s AS e%d", e.cond, i+1))
		cols = append(cols, fmt.Sprintf("coalesce(list_sort(list(sec) FILTER (WHERE e%d)), %s) AS x%d", i+1, empty, i+1))
	}
	if order == "strict_order" {
		cols = append(cols, "list_sort(list(sec)) AS al")
	}
	per := fmt.Sprintf("SELECT %s FROM (SELECT %s FROM %s WHERE %s) GROUP BY pk HAVING len(a1) > 0",
		strings.Join(cols, ", "), strings.Join(evCols, ", "), src, scan)

	shares := func(i int) bool { // step i (0-based) reuses an event of the step before
		for _, e := range spec.Steps[i].Events {
			for _, f := range spec.Steps[i-1].Events {
				if e != "" && e == f {
					return true
				}
			}
		}
		return false
	}
	tcols := make([]string, n)
	for i := range tcols {
		tcols[i] = fmt.Sprintf("t%d", i+1)
	}
	reachedFirst := make([]string, n)
	for i := range reachedFirst {
		reachedFirst[i] = fmt.Sprintf("CASE WHEN level >= %d THEN 1 ELSE 0 END", i+1)
	}
	xs := ""
	for i := range ex {
		xs += fmt.Sprintf(", x%d", i+1)
	}
	excluded := "false"
	if len(ex) > 0 {
		var e []string
		for i, x := range ex {
			e = append(e, fmt.Sprintf("coalesce(len(list_filter(x%d, lambda x: x > t%d AND x < coalesce(t%d, t%d + %d))) > 0, false)", i+1, x.from, x.to, x.from, W))
		}
		excluded = strings.Join(e, " OR ")
	}
	final := func(body string) string {
		return "SELECT * FROM (" + body + ") WHERE NOT (" + excluded + ")"
	}

	if order == "any" {
		firsts := make([]string, n)
		for i := range firsts {
			firsts[i] = fmt.Sprintf("a%d[1]", i+1)
		}
		ts := "[" + strings.Join(firsts, ", ") + "]"
		lvl := fmt.Sprintf(`len(list_filter(range(1, %d), lambda k: list_count(list_slice(%s, 1, k)) = k AND list_max(list_slice(%s, 1, k)) - list_min(list_slice(%s, 1, k)) <= %d))`, n+1, ts, ts, ts, W)
		tsel := make([]string, n)
		for i := range tsel {
			tsel[i] = fmt.Sprintf("%s AS t%d", firsts[i], i+1)
		}
		body := fmt.Sprintf(`SELECT pk, key, identified, country, last_at, level, [%s] AS reached, %s%s FROM (
			SELECT *, %s AS level, %s FROM (%s))`,
			strings.Join(reachedFirst, ", "), strings.Join(tcols, ", "), xs, lvl, strings.Join(tsel, ", "), per)
		return final(body), nil
	}

	// ordered: one row per possible start, the chain built step by step
	chain := fmt.Sprintf("SELECT *, unnest(a1) AS t1 FROM (%s)", per)
	for i := 1; i < n; i++ {
		var next string
		if order == "strict_order" {
			nx := fmt.Sprintf("list_min(list_filter(al, lambda x: x > t%d))", i)
			next = fmt.Sprintf("CASE WHEN t%d IS NULL THEN NULL WHEN %s <= t1 + %d AND list_contains(a%d, %s) THEN %s END", i, nx, W, i+1, nx, nx)
		} else {
			op := ">="
			if shares(i) || order == "strict_increase" {
				op = ">"
			}
			next = fmt.Sprintf("CASE WHEN t%d IS NULL THEN NULL ELSE list_min(list_filter(a%d, lambda x: x %s t%d AND x <= t1 + %d)) END", i, i+1, op, i, W)
		}
		chain = fmt.Sprintf("SELECT *, %s AS t%d FROM (%s)", next, i+1, chain)
	}
	lvl := make([]string, n)
	for i := range lvl {
		lvl[i] = fmt.Sprintf("CASE WHEN t%d IS NULL THEN 0 ELSE 1 END", i+1)
	}
	cands := fmt.Sprintf("SELECT *, %s AS level, row_number() OVER (PARTITION BY pk ORDER BY t1) AS idx FROM (%s)", strings.Join(lvl, " + "), chain)

	if !every {
		body := fmt.Sprintf(`SELECT pk, key, identified, country, last_at, level, [%s] AS reached, %s%s FROM (%s)
			QUALIFY row_number() OVER (PARTITION BY pk ORDER BY level DESC, t1) = 1`,
			strings.Join(reachedFirst, ", "), strings.Join(tcols, ", "), xs, cands)
		return final(body), nil
	}

	// every: walk runs one after another (each run's end is its finish, or its start plus the window)
	runFlags := make([]string, n)
	for i := range runFlags {
		runFlags[i] = fmt.Sprintf("CAST(sum(CASE WHEN r.t%d IS NULL THEN 0 ELSE 1 END) AS BIGINT)", i+1)
	}
	firstT := make([]string, n)
	for i := range firstT {
		firstT[i] = fmt.Sprintf("arg_min(r.t%d, r.idx) AS t%d", i+1, i+1)
	}
	firstX := ""
	for i := range ex {
		firstX += fmt.Sprintf(", any_value(r.x%d) AS x%d", i+1, i+1)
	}
	body := fmt.Sprintf(`WITH RECURSIVE c AS (SELECT *, CASE WHEN level = %d THEN t%d ELSE t1 + %d END AS stop FROM (%s)),
		nx AS (SELECT a.pk AS pk, a.idx AS idx, min(b.idx) AS nxt FROM c a LEFT JOIN c b ON b.pk = a.pk AND b.t1 > a.stop GROUP BY a.pk, a.idx),
		walk(pk, idx) AS (SELECT pk, 1 FROM c WHERE idx = 1
			UNION ALL SELECT nx.pk, nx.nxt FROM walk JOIN nx ON nx.pk = walk.pk AND nx.idx = walk.idx WHERE nx.nxt IS NOT NULL)
		SELECT pk, key, identified, country, last_at, len(list_filter(reached, lambda v: v > 0)) AS level, reached, %s%s FROM (
			SELECT r.pk AS pk, any_value(r.key) AS key, any_value(r.identified) AS identified, any_value(r.country) AS country, any_value(r.last_at) AS last_at,
				[%s] AS reached, %s%s
			FROM c r JOIN walk w ON w.pk = r.pk AND w.idx = r.idx GROUP BY r.pk)`,
		n, n, W, cands, strings.Join(tcols, ", "), xs, strings.Join(runFlags, ", "), strings.Join(firstT, ", "), firstX)
	return final(body), nil
}

/* ── retention (PRD 10.5) ───────────────────────────────────
 * One row per (person, cohort): c = the cohort period (local time), key =
 * breakdown at entry, r = for periods 1..N, 1 if they came back (in N, or in
 * N or later). Periods are counted on the project's calendar (Monday weeks).
 * Only people recognisable across days take part.
 * ──────────────────────────────────────────────────────────── */

func retentionRows(p *plan, s store.Scope, spec Spec) (string, int, error) {
	n := spec.Periods
	if n < 1 || n > 52 {
		return "", 0, bad("invalid_periods", "Show between 1 and 52 periods.")
	}
	periodUnit := map[string]string{"day": "DAY", "week": "WEEK", "month": "MONTH"}[spec.Period]
	if periodUnit == "" {
		return "", 0, bad("invalid_period", "'%s' is not a supported period.", spec.Period)
	}
	start := clean(spec.Start.Events)
	if len(start) == 0 || len(start) > 10 {
		return "", 0, bad("invalid_start", "Pick between 1 and 10 starting events.")
	}
	back := clean(spec.Back.Events)
	if len(back) > 10 {
		return "", 0, bad("invalid_return", "Pick at most 10 returning events.")
	}
	z, err := zone(spec.Range)
	if err != nil {
		return "", 0, err
	}
	from, to, err := span(spec.Range)
	if err != nil {
		return "", 0, err
	}
	unit := "person"
	kn := known
	if spec.Unit == "account" {
		if unit, err = unitSQL(p, "account", spec.AccountType); err != nil {
			return "", 0, err
		}
		kn = unit + " != ''"
	}
	bd, err := dim(spec.Breakdown, s)
	if err != nil {
		return "", 0, err
	}
	b := func(col string) string { return bucket(spec.Period, z, col) }
	startIn := p.add(start)
	fromT := tstamp(p, from)
	src := pev(p, s)
	wr, err := where(p, s, spec.Range, spec.Filters)
	if err != nil {
		return "", 0, err
	}
	wAll, err := where(p, s, nil, nil)
	if err != nil {
		return "", 0, err
	}
	idx := func(c, v string) string {
		if spec.Period == "week" {
			return fmt.Sprintf("(date_diff('day', CAST(%s AS DATE), CAST(%s AS DATE)) // 7)", c, v)
		}
		return fmt.Sprintf("date_diff('%s', CAST(%s AS DATE), CAST(%s AS DATE))", spec.Period, c, v)
	}
	entries := fmt.Sprintf(`SELECT %s AS pk, %s AS c, arg_min(CAST(%s AS VARCHAR), timestamp) FILTER (WHERE CAST(%s AS VARCHAR) != '') AS key
		FROM %s WHERE %s AND %s GROUP BY 1, 2 HAVING count(*) FILTER (WHERE list_contains(%s, event)) > 0`,
		unit, b("timestamp"), bd, bd, src, wr, kn, startIn)
	var cohorts string
	switch {
	case spec.Entry == "first" && spec.Unit == "account":
		cohorts = fmt.Sprintf(`SELECT pk, min(c) AS c, arg_min(key, c) AS key FROM (%s)
			WHERE pk IN (SELECT %s FROM %s WHERE %s AND %s != '' AND list_contains(%s, event) GROUP BY 1 HAVING min(timestamp) >= %s)
			GROUP BY pk`, entries, unit, src, wAll, unit, startIn, fromT)
	case spec.Entry == "first":
		// first-ever start event per person, grouped by person alone (not event and person)
		cohorts = fmt.Sprintf(`SELECT pk, min(c) AS c, arg_min(key, c) AS key FROM (%s)
			WHERE pk IN (SELECT person FROM %s WHERE NOT is_bot AND %s AND list_contains(%s, event)
				GROUP BY 1 HAVING min(timestamp) >= %s)
			GROUP BY pk`, entries, pev(p, s), known, startIn, fromT)
	default:
		cohorts = entries
	}
	backIn := ""
	if len(back) > 0 {
		backIn = " AND list_contains(" + p.add(back) + ", event)"
	}
	returns := fmt.Sprintf(`SELECT %s AS pk, list(DISTINCT %s) AS bs, max(timestamp) AS last_at,
		arg_max(country_code, timestamp) AS country, CAST(bool_or(user_id != '') AS INTEGER) AS identified
		FROM %s WHERE %s AND %s AND timestamp >= %s AND timestamp < %s + INTERVAL (%d) %s%s GROUP BY 1`,
		unit, b("timestamp"), src, wAll, kn, fromT, tstamp(p, to), n+1, periodUnit, backIn)
	hit := "list_contains(ks, k)"
	if spec.Mode == "unbounded" {
		hit = "len(list_filter(ks, lambda v: v >= k)) > 0"
	}
	body := fmt.Sprintf(`SELECT pk, c, key, last_at, country, identified, ks,
			list_transform(range(1, %d), lambda k: CASE WHEN coalesce(%s, false) THEN 1 ELSE 0 END) AS r
		FROM (SELECT e.pk AS pk, e.c AS c, e.key AS key, x.last_at AS last_at, x.country AS country, x.identified AS identified,
			coalesce(list_transform(x.bs, lambda v: %s), CAST([] AS BIGINT[])) AS ks
			FROM (%s) AS e LEFT JOIN (%s) AS x ON e.pk = x.pk)`,
		n+1, hit, idx("e.c", "v"), cohorts, returns)
	return body, n, nil
}
