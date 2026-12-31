package query

import (
	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * WHERE PEOPLE GOT STUCK (web_stuck): pages ranked by frustration
 *
 *   rage       rage_click events (the replay recorder sends them
 *              as analytics events, with the element's selector)
 *   dead       dead_click events: a click nothing answered
 *   quick_back in one visit: page A, then B, then A again within
 *              10 seconds of reaching B (reloads collapse first);
 *              needs nothing but $pageview, so it works without
 *              replays and with every script version
 *   errors     a JS error (error_events, same session) within 5 s
 *              of a rage or dead click counts against that row
 *
 *   one row per (page, kind, target): target is the element's
 *   selector for clicks and page A for quick backs; "what" says it
 *   in plain words; replays are up to 3 recorded visits, newest first
 * ───────────────────────────────────────────────────────── */

const quickBackMs = 10000

func stuckSQL(p *plan, spec Spec, s store.Scope) (string, error) {
	if spec.Range == nil {
		return "", bad("invalid_range", "Pick a date range.")
	}
	w, err := scoped(p, s, spec.Range, spec.Filters)
	if err != nil {
		return "", err
	}
	from, _ := when(spec.Range.From, "start")
	to, _ := when(spec.Range.To, "end")
	pid, env := p.add(uint64(s.ProjectID)), p.add(s.Environment)
	limit := spec.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	el := `coalesce(json_extract_string(properties, '$."$el"'), '')`
	// a name for the element: its test id or id, made readable ("pay-now" → "Pay now"); else its tag
	name := `trim(regexp_replace(coalesce(nullif(regexp_extract(target, '^\[data-testid="(.+)"\]$', 1), ''), nullif(regexp_extract(target, '^#([^ >:.\[]+)$', 1), ''), ''), '[-_]+', ' ', 'g'))`
	tag := `regexp_extract(target, '([a-z][a-z0-9-]*)(:nth-child\(\d+\))?$', 1)`
	label := `CASE WHEN nm != '' THEN '"' || upper(left(nm, 1)) || lower(substr(nm, 2)) || '"' ELSE CASE tg
		WHEN 'button' THEN 'a button' WHEN 'a' THEN 'a link' WHEN 'img' THEN 'an image' WHEN 'svg' THEN 'an icon' WHEN 'path' THEN 'an icon'
		WHEN 'label' THEN 'a label' WHEN 'li' THEN 'a list item' WHEN 'td' THEN 'a table cell' WHEN 'h1' THEN 'a heading' WHEN 'h2' THEN 'a heading' WHEN 'h3' THEN 'a heading'
		WHEN 'p' THEN 'some text' WHEN 'span' THEN 'some text' ELSE 'part of the page' END END`
	return `WITH ev AS (
			SELECT session_id, device_id, timestamp, event, pathname, ` + el + ` AS el FROM events
			WHERE ` + w + ` AND session_id != '' AND event IN ('$pageview', 'rage_click', 'dead_click')
		), st AS (
			SELECT session_id, device_id, timestamp, pathname FROM (
				SELECT *, lag(pathname) OVER (PARTITION BY session_id ORDER BY timestamp) AS prev FROM ev WHERE event = '$pageview'
			) WHERE prev IS DISTINCT FROM pathname
		), nx AS (
			SELECT session_id, device_id, pathname AS a,
			       lead(pathname) OVER x AS b, lead(timestamp) OVER x AS b_at,
			       lead(pathname, 2) OVER x AS back, lead(timestamp, 2) OVER x AS back_at
			FROM st WINDOW x AS (PARTITION BY session_id ORDER BY timestamp)
		), er AS (
			SELECT session_id, timestamp FROM error_events
			WHERE project_id = ` + pid + ` AND environment = ` + env + ` AND session_id != ''
			  AND timestamp >= CAST(` + p.add(from) + ` AS TIMESTAMP) - INTERVAL 5 SECOND AND timestamp < CAST(` + p.add(to) + ` AS TIMESTAMP) + INTERVAL 5 SECOND
		), hit AS (
			SELECT b AS page, 'quick_back' AS kind, a AS target, session_id, device_id, back_at AS ts, false AS err
			FROM nx WHERE back = a AND b != '' AND date_diff('millisecond', b_at, back_at) <= ` + p.add(quickBackMs) + `
			UNION ALL
			SELECT c.pathname, CASE c.event WHEN 'rage_click' THEN 'rage' ELSE 'dead' END, c.el, c.session_id, c.device_id, c.timestamp,
			       EXISTS (SELECT 1 FROM er WHERE er.session_id = c.session_id AND er.timestamp BETWEEN c.timestamp - INTERVAL 5 SECOND AND c.timestamp + INTERVAL 5 SECOND)
			FROM ev c WHERE c.event IN ('rage_click', 'dead_click') AND c.pathname != ''
		), rp AS (
			SELECT DISTINCT session_id FROM replay_chunks WHERE project_id = ` + pid + ` AND session_id IN (SELECT session_id FROM hit)
		), per AS (
			SELECT page, kind, target, session_id, any_value(device_id) AS device_id, count(*) AS n,
			       count(*) FILTER (WHERE err) AS errs, max(ts) AS last
			FROM hit GROUP BY 1, 2, 3, 4
		), g AS (
			SELECT page, kind, target, CAST(sum(n) AS BIGINT) AS times, count(DISTINCT device_id) AS visitors,
			       CAST(sum(errs) AS BIGINT) AS errors,
			       coalesce(list(session_id ORDER BY last DESC) FILTER (WHERE session_id IN (SELECT session_id FROM rp)), []) AS recorded,
			       ` + name + ` AS nm, ` + tag + ` AS tg
			FROM per GROUP BY 1, 2, 3
		)
		SELECT page, kind, target,
		       CASE kind WHEN 'quick_back' THEN 'Went back to ' || target || ' within 10 seconds'
		            WHEN 'rage' THEN 'Rage clicks on ' || ` + label + `
		            ELSE 'Clicks that did nothing on ' || ` + label + ` END
		       || CASE WHEN errors > 0 THEN ', with an error' ELSE '' END AS what,
		       visitors, times, errors, list_slice(recorded, 1, 3) AS replays
		FROM g
		ORDER BY visitors DESC, CASE kind WHEN 'rage' THEN 0 WHEN 'dead' THEN 1 ELSE 2 END, times DESC, page, target
		LIMIT ` + p.add(limit), nil
}
