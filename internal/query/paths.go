package query

import (
	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * PATHS: the routes people take within a visit
 *
 *   nodes      pages ($pageview paths, after path cleaning), or
 *              pages and events together; excluded ones are
 *              dropped first, then repeats in a row collapse
 *              ("/pricing", "/pricing" is one step)
 *   anchor     the visit's first step; or the first time it
 *              reaches startAt; or the last time it reaches
 *              endAt, counting backwards so every route ends
 *              in the same column
 *   answer     one row per (step, node, next node) with the
 *              visits that took it, next = '' meaning the visit
 *              ended there; or, with drillNode, the people who
 *              were at that node on that step
 * ───────────────────────────────────────────────────────── */

// events that are bookkeeping, never a step someone took
const notSteps = `('$pageleave', '$identify', '$groupidentify', '$set', '$create_alias', '$link_click', '$web_vitals')`

func pathsSQL(p *plan, spec Spec, s store.Scope) (string, error) {
	if spec.Range == nil {
		return "", bad("invalid_range", "Pick a date range.")
	}
	length := spec.Length
	if length == 0 {
		length = 5
	}
	if length < 3 || length > 10 {
		return "", bad("invalid_length", "Show between 3 and 10 steps.")
	}
	if spec.StartAt != "" && spec.EndAt != "" {
		return "", bad("invalid_anchor", "Start from a step or end at one, not both.")
	}
	if len(spec.Exclude) > 50 {
		return "", bad("invalid_exclude", "Leave out at most 50 steps.")
	}
	w, err := where(p, s, spec.Range, spec.Filters)
	if err != nil {
		return "", err
	}
	node, unit := "pathname", "event = '$pageview'"
	switch spec.PathUnit {
	case "", "page":
	case "event":
		node, unit = "CASE WHEN event = '$pageview' THEN pathname ELSE event END", "event NOT IN "+notSteps
	default:
		return "", bad("invalid_unit", "Paths are made of pages or events.")
	}
	ex := ""
	if len(spec.Exclude) > 0 {
		ex = " AND " + node + " NOT IN (SELECT unnest(" + p.add(spec.Exclude) + "::VARCHAR[]))"
	}
	L := p.add(length)
	var anchor, walk string
	switch {
	case spec.EndAt != "":
		anchor = "SELECT session_id, max(n) AS a FROM d WHERE node = " + p.add(spec.EndAt) + " GROUP BY 1"
		walk = "SELECT d.session_id, d.person, d.node, " + L + " - (x.a - d.n) AS step FROM d JOIN x USING (session_id) WHERE d.n <= x.a AND d.n > x.a - " + L
	case spec.StartAt != "":
		anchor = "SELECT session_id, min(n) AS a FROM d WHERE node = " + p.add(spec.StartAt) + " GROUP BY 1"
		walk = "SELECT d.session_id, d.person, d.node, d.n - x.a + 1 AS step FROM d JOIN x USING (session_id) WHERE d.n >= x.a AND d.n < x.a + " + L
	default:
		anchor = "SELECT DISTINCT session_id, 1 AS a FROM d"
		walk = "SELECT d.session_id, d.person, d.node, d.n AS step FROM d WHERE d.n <= " + L
	}
	base := `WITH ev AS (
			SELECT session_id, person, timestamp, ` + node + ` AS node FROM ` + pev(p, s) + `
			WHERE ` + w + ` AND session_id != '' AND ` + unit + ex + `
		), seq AS (
			SELECT *, lag(node) OVER (PARTITION BY session_id ORDER BY timestamp) AS prev FROM ev
		), d AS (
			SELECT session_id, any_value(person) OVER (PARTITION BY session_id) AS person, node,
			       row_number() OVER (PARTITION BY session_id ORDER BY timestamp) AS n
			FROM seq WHERE prev IS DISTINCT FROM node
		), x AS (` + anchor + `
		), w AS (` + walk + `
		), e AS (
			SELECT session_id, person, step, node, lead(node, 1, '') OVER (PARTITION BY session_id ORDER BY step) AS next FROM w
		)`
	if spec.DrillNode != "" {
		if spec.DrillStep < 1 || spec.DrillStep > length {
			return "", bad("invalid_step", "Pick a step between 1 and %d.", length)
		}
		return base + ` SELECT person, count(*) AS visits FROM e WHERE step = ` + p.add(spec.DrillStep) + ` AND node = ` + p.add(spec.DrillNode) + `
			GROUP BY 1 ORDER BY visits DESC, person LIMIT 200`, nil
	}
	return base + ` SELECT step, node, next, count(*) AS visits FROM e GROUP BY 1, 2, 3 ORDER BY visits DESC, step, node, next LIMIT 3000`, nil
}
