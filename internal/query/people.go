package query

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * PRODUCT ANALYTICS AND PEOPLE (PRD 10, 7.4), DuckDB dialect
 *   trends · funnel (+ people, correlation) · retention (+ people)
 *   person · persons · people_overview · person_countries · duplicates
 *   account_types · accounts · account
 * Same plans and row shapes as packages/query (ClickHouse), so the
 * UI reads both. Who an event belongs to is decided at query time:
 * its user id, else the user its device was first signed in as,
 * else the device (device_owner: the device_links table, migration 0007).
 * ───────────────────────────────────────────────────────── */

// now is replaceable in tests.
var now = func() time.Time { return time.Now().UTC() }

var accountTypeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// pev: the project's events with a `person` column, named events so where() reads the same.
func pev(p *plan, s store.Scope) string {
	pid, env := p.add(uint64(s.ProjectID)), p.add(s.Environment)
	// a merged user id (user_aliases, kept in step with meta.db) counts as the person it was merged into
	return `(SELECT e.*, CASE WHEN e.user_id != '' THEN coalesce(a.to_user_id, e.user_id) ELSE coalesce(o.user_id, e.device_id) END AS person
		FROM events e LEFT JOIN (SELECT device_id, user_id FROM device_owner WHERE project_id = ` + pid + ` AND environment = ` + env + `) o
		ON o.device_id = e.device_id
		LEFT JOIN (SELECT from_user_id, to_user_id FROM user_aliases WHERE project_id = ` + pid + ` AND environment = ` + env + `) a
		ON a.from_user_id = e.user_id
		WHERE e.project_id = ` + pid + ` AND e.environment = ` + env + `) AS events`
}

const known = "(user_id != '' OR tracking_mode = 'identified')"

func isoMS(col string) string { return "strftime(" + col + ", '%Y-%m-%d %H:%M:%S.%g')" }

func tstamp(p *plan, t time.Time) string { return "CAST(" + p.add(t) + " AS TIMESTAMP)" }

// acct: the id of an event's account of one type, ” when it has none.
func acct(p *plan, typ string) string {
	return "coalesce(json_extract_string(account_ids, " + p.add(`$."`+typ+`"`) + "), '')"
}

// unitSQL: what a funnel or retention counts.
func unitSQL(p *plan, unit, accountType string) (string, error) {
	switch unit {
	case "session":
		return "session_id", nil
	case "account":
		if !accountTypeRe.MatchString(accountType) {
			return "", bad("invalid_account_type", "Pick an account type to count by.")
		}
		return acct(p, accountType), nil
	}
	return "person", nil
}

// personProps: each person's current properties as one JSON object ($set beats $set_once).
func personProps(p *plan, s store.Scope) string { return personPropsWhere(p, s, "") }

// personPropsWhere: the same, for some people only (extra is an AND condition on user_id)
func personPropsWhere(p *plan, s store.Scope, extra string) string {
	return `SELECT user_id, CAST(json_group_object(key, json(v)) AS VARCHAR) AS props FROM (
		SELECT user_id, key, coalesce(arg_max(value, set_at) FILTER (WHERE mode = 'set'), arg_min(value, set_at) FILTER (WHERE mode = 'once')) AS v
		FROM person_properties WHERE project_id = ` + p.add(uint64(s.ProjectID)) + ` AND environment = ` + p.add(s.Environment) + extra + `
		GROUP BY user_id, key) GROUP BY user_id`
}

// accountProps: each account's current properties and its name.
func accountProps(p *plan, s store.Scope, typ string) string {
	return `SELECT account_id, json_extract_string(props, '$.name') AS name, props FROM (
		SELECT account_id, CAST(json_group_object(key, json(v)) AS VARCHAR) AS props FROM (
			SELECT account_id, key, arg_max(value, set_at) AS v FROM account_properties
			WHERE project_id = ` + p.add(uint64(s.ProjectID)) + ` AND environment = ` + p.add(s.Environment) + ` AND account_type = ` + p.add(typ) + `
			GROUP BY account_id, key) GROUP BY account_id)`
}

func clean(evs []string) []string {
	out := []string{}
	for _, e := range evs {
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

func offset(n int) int { return max(0, n) }

func dim(name string, s store.Scope) (string, error) {
	if name == "" {
		return "''", nil
	}
	if c, ok := cohortBreakdown(name, s); ok {
		return c, nil
	}
	d, ok := dimensions[name]
	if !ok {
		return "", bad("invalid_breakdown", "There is no breakdown called '%s'.", name)
	}
	return d, nil
}

func span(r *Range) (time.Time, time.Time, error) {
	from, err := when(r.From, "start")
	if err != nil {
		return from, from, err
	}
	to, err := when(r.To, "end")
	return from, to, err
}

func compileMore(spec Spec, s store.Scope) ([]store.Plan, error) {
	var out []store.Plan
	one := func(build func(p *plan) (string, error)) error {
		p := &plan{}
		sql, err := build(p)
		if err != nil {
			return err
		}
		out = append(out, store.Plan{SQL: sql, Args: p.args, ProjectID: s.ProjectID, From: p.from, To: p.to})
		return nil
	}
	n := now()

	switch spec.Kind {
	case "trends":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		if len(spec.Series) == 0 || len(spec.Series) > 10 {
			return nil, bad("invalid_series", "Add between 1 and 10 series.")
		}
		if _, ok := intervals[spec.Interval]; !ok {
			return nil, bad("invalid_interval", "'%s' is not an interval.", spec.Interval)
		}
		z, err := zone(spec.Range)
		if err != nil {
			return nil, err
		}
		maths := map[string]string{"total": "count(*)", "unique_users": "count(DISTINCT person)", "unique_sessions": "count(DISTINCT session_id)"}
		for _, sr := range spec.Series {
			if _, ok := maths[sr.Math]; !ok {
				return nil, bad("invalid_math", "'%s' is not a supported calculation.", sr.Math)
			}
		}
		for _, sr := range spec.Series {
			if err := one(func(p *plan) (string, error) {
				w, err := where(p, s, spec.Range, spec.Filters)
				if err != nil {
					return "", err
				}
				src := pev(p, s)
				w += " AND event = " + p.add(sr.Event)
				b := "strftime(" + bucket(spec.Interval, z, "timestamp") + ", '%Y-%m-%d %H:%M:%S')"
				if spec.Breakdown != "" {
					d, err := dim(spec.Breakdown, s)
					if err != nil {
						return "", err
					}
					return fmt.Sprintf(`SELECT %s AS t, %s AS key, %s AS value FROM %s WHERE %s
						AND %s IN (SELECT %s FROM %s WHERE %s GROUP BY 1 ORDER BY count(*) DESC LIMIT 25)
						GROUP BY 1, 2 ORDER BY key, t`, b, d, maths[sr.Math], src, w, d, d, src, w), nil
				}
				inner := "SELECT " + bucket(spec.Interval, z, "timestamp") + " AS t, " + maths[sr.Math] + " AS value FROM " + src + " WHERE " + w + " GROUP BY 1"
				return filled(p, inner, spec.Interval, z, spec.Range, []string{"value"})
			}); err != nil {
				return nil, err
			}
		}
		// one true total per series over the whole range (summing daily uniques would count people twice)
		for _, sr := range spec.Series {
			if err := one(func(p *plan) (string, error) {
				w, err := where(p, s, spec.Range, spec.Filters)
				return "SELECT " + maths[sr.Math] + " AS value FROM " + pev(p, s) + " WHERE " + w + " AND event = " + p.add(sr.Event), err
			}); err != nil {
				return nil, err
			}
		}

	case "funnel":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		k := len(spec.Steps)
		if err := one(func(p *plan) (string, error) {
			f, err := funnelPeople(p, s, spec, spec.Conversions)
			return "SELECT " + funnelAgg(k) + " FROM (" + f + ")", err
		}); err != nil {
			return nil, err
		}
		z, err := zone(spec.Range)
		if err != nil {
			return nil, err
		}
		from, to, err := span(spec.Range)
		if err != nil {
			return nil, err
		}
		interval := "day"
		if to.Sub(from) > 92*24*time.Hour {
			interval = "week"
		}
		if err := one(func(p *plan) (string, error) {
			f, err := funnelPeople(p, s, spec, spec.Conversions)
			if err != nil {
				return "", err
			}
			inner := fmt.Sprintf("SELECT %s AS t, sum(reached[1]) AS entered, sum(reached[%d]) AS converted FROM (%s) GROUP BY 1", bucket(interval, z, "make_timestamp(t1 * 1000000)"), k, f)
			return filled(p, inner, interval, z, spec.Range, []string{"entered", "converted"})
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			f, err := funnelPeople(p, s, spec, spec.Conversions)
			return fmt.Sprintf(`SELECT b, count(*) AS people FROM (
				SELECT CASE WHEN d < 10 THEN 0 WHEN d < 30 THEN 1 WHEN d < 60 THEN 2 WHEN d < 120 THEN 3 WHEN d < 300 THEN 4 WHEN d < 900 THEN 5
					WHEN d < 3600 THEN 6 WHEN d < 21600 THEN 7 WHEN d < 86400 THEN 8 WHEN d < 259200 THEN 9 WHEN d < 604800 THEN 10 ELSE 11 END AS b
				FROM (SELECT t%d - t1 AS d FROM (%s) WHERE level >= %d AND t%d >= t1)) GROUP BY b ORDER BY b`, k, f, k, k), err
		}); err != nil {
			return nil, err
		}
		if spec.Breakdown != "" {
			if err := one(func(p *plan) (string, error) {
				f, err := funnelPeople(p, s, spec, spec.Conversions)
				return "SELECT * FROM (SELECT key, " + funnelAgg(k) + " FROM (" + f + ") GROUP BY key) ORDER BY steps[1] DESC, key LIMIT 10", err
			}); err != nil {
				return nil, err
			}
		}

	case "funnel_people":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		k := len(spec.Steps)
		if spec.Step < 1 || spec.Step > k {
			return nil, bad("invalid_step", "Pick a step between 1 and %d.", k)
		}
		if spec.Outcome == "dropped" && spec.Step == 1 {
			return nil, bad("invalid_step", "Nobody drops off before the first step.")
		}
		cond := fmt.Sprintf("level >= %d", spec.Step)
		if spec.Outcome != "converted" {
			cond = fmt.Sprintf("level = %d", spec.Step-1)
		}
		if err := one(func(p *plan) (string, error) {
			f, err := funnelPeople(p, s, spec, spec.Conversions)
			return fmt.Sprintf("SELECT pk AS id, identified, country, last_at, level FROM (%s) WHERE %s ORDER BY last_at DESC, pk LIMIT 101 OFFSET %d", f, cond, offset(spec.Offset)), err
		}); err != nil {
			return nil, err
		}

	case "funnel_correlation":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		k := len(spec.Steps)
		W := int64(spec.Window)
		people := func(p *plan) (string, error) {
			f, err := funnelPeople(p, s, spec, "first")
			return fmt.Sprintf("SELECT pk, t1, level >= %d AS conv, CASE WHEN level >= %d THEN t%d ELSE t1 + %d END AS until FROM (%s)", k, k, k, W, f), err
		}
		scan := func(p *plan) (string, error) {
			from, to, err := span(spec.Range)
			if err != nil {
				return "", err
			}
			w, err := where(p, s, nil, spec.Filters)
			return fmt.Sprintf("%s AND timestamp >= %s AND timestamp < %s + INTERVAL (%d) SECOND", w, p.add(from), tstamp(p, to), W), err
		}
		if err := one(func(p *plan) (string, error) {
			pp, err := people(p)
			return "SELECT count(*) FILTER (WHERE conv) AS finished, count(*) FILTER (WHERE NOT conv) AS others FROM (" + pp + ")", err
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			unit, err := unitSQL(p, spec.Unit, spec.AccountType)
			if err != nil {
				return "", err
			}
			sc, err := scan(p)
			if err != nil {
				return "", err
			}
			pp, err := people(p)
			if err != nil {
				return "", err
			}
			// page views always count per page ("$pageview /pricing"), even when page views are a step
			seen := map[string]bool{}
			var stepEvents []string
			for _, st := range spec.Steps {
				for _, e := range st.Events {
					if e != "" && e != "$pageview" && !seen[e] {
						seen[e] = true
						stepEvents = append(stepEvents, e)
					}
				}
			}
			notStep := ""
			if len(stepEvents) > 0 {
				notStep = " AND NOT list_contains(" + p.add(stepEvents) + ", event)"
			}
			return fmt.Sprintf(`SELECT event, count(*) FILTER (WHERE conv) AS s, count(*) FILTER (WHERE NOT conv) AS f FROM (
				SELECT DISTINCT pp.pk AS pk, ev.event AS event, pp.conv AS conv
				FROM (SELECT %s AS pk, CASE WHEN event = '$pageview' THEN '$pageview ' || pathname ELSE event END AS event, CAST(epoch(timestamp) AS BIGINT) AS sec
					FROM %s WHERE %s%s AND event NOT IN ('$heartbeat', '$pageleave', '$identify', 'replay_health', '$web_vitals')) AS ev
				JOIN (%s) AS pp ON ev.pk = pp.pk
				WHERE ev.sec >= pp.t1 AND ev.sec < pp.until)
				GROUP BY event HAVING count(*) >= 3 ORDER BY count(*) DESC, event LIMIT 200`, unit, pev(p, s), sc, notStep, pp), nil
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			unit, err := unitSQL(p, spec.Unit, spec.AccountType)
			if err != nil {
				return "", err
			}
			sc, err := scan(p)
			if err != nil {
				return "", err
			}
			pp, err := people(p)
			if err != nil {
				return "", err
			}
			var kv []string
			for _, d := range []string{"channel", "referrer_domain", "utm_campaign", "country_code", "device_type", "browser", "os"} {
				kv = append(kv, fmt.Sprintf("['%s', CAST(%s AS VARCHAR)]", d, dimensions[d]))
			}
			return fmt.Sprintf(`SELECT kv[1] AS dimension, kv[2] AS value, count(*) FILTER (WHERE conv) AS s, count(*) FILTER (WHERE NOT conv) AS f FROM (
				SELECT pk, conv, unnest(kvs) AS kv FROM (
					SELECT pp.pk AS pk, any_value(pp.conv) AS conv, arg_min(ev.kvl, ev.sec) AS kvs
					FROM (SELECT %s AS pk, CAST(epoch(timestamp) AS BIGINT) AS sec, [%s] AS kvl FROM %s WHERE %s) AS ev
					JOIN (%s) AS pp ON ev.pk = pp.pk
					WHERE ev.sec >= pp.t1 AND ev.sec <= pp.until
					GROUP BY pp.pk))
				WHERE coalesce(kv[2], '') != '' GROUP BY 1, 2 HAVING count(*) >= 3 ORDER BY count(*) DESC, 1, 2 LIMIT 300`,
				unit, strings.Join(kv, ", "), pev(p, s), sc, pp), nil
		}); err != nil {
			return nil, err
		}

	case "retention":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		if err := one(func(p *plan) (string, error) {
			body, k, err := retentionRows(p, s, spec)
			return "SELECT strftime(c, '%Y-%m-%d %H:%M:%S') AS cohort, count(*) AS size, " + sumEach(k) + " AS kept FROM (" + body + ") GROUP BY c ORDER BY c LIMIT 52", err
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			w, err := where(p, s, spec.Range, spec.Filters)
			return "SELECT count(DISTINCT device_id) AS anonymous FROM events WHERE " + w + " AND list_contains(" + p.add(clean(spec.Start.Events)) + ", event) AND user_id = '' AND tracking_mode = 'consent_free'", err
		}); err != nil {
			return nil, err
		}
		if spec.Breakdown != "" {
			if err := one(func(p *plan) (string, error) {
				body, k, err := retentionRows(p, s, spec)
				return "SELECT key, strftime(c, '%Y-%m-%d %H:%M:%S') AS cohort, count(*) AS size, " + sumEach(k) + ` AS kept FROM (` + body + `)
					WHERE key IN (SELECT key FROM (` + body + `) GROUP BY key ORDER BY count(*) DESC, key LIMIT 10)
					GROUP BY key, c ORDER BY key, c`, err
			}); err != nil {
				return nil, err
			}
		}

	case "retention_people":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		if spec.Index < 0 || spec.Index > spec.Periods {
			return nil, bad("invalid_period", "Pick a period between 0 and %d.", spec.Periods)
		}
		cohort, err := when(spec.Cohort, "cohort")
		if err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			body, _, err := retentionRows(p, s, spec)
			cond := ""
			if spec.Index > 0 {
				cond = fmt.Sprintf(" AND r[%d] = 1", spec.Index)
			}
			return fmt.Sprintf("SELECT pk AS id, identified, country, last_at FROM (%s) WHERE c = %s%s ORDER BY last_at DESC NULLS LAST, pk LIMIT 101 OFFSET %d",
				body, tstamp(p, cohort), cond, offset(spec.Offset)), err
		}); err != nil {
			return nil, err
		}

	case "person":
		if spec.ID == "" || len(spec.ID) > 200 {
			return nil, bad("invalid_person", "That person could not be found.")
		}
		who := func(p *plan) string {
			if spec.Unit == "session" {
				return "session_id = " + p.add(spec.ID)
			}
			return "person = " + p.add(spec.ID)
		}
		base := func(p *plan) (string, error) {
			src := pev(p, s)
			w, err := where(p, s, nil, nil)
			return src + " WHERE " + w + " AND " + who(p), err
		}
		steps := []func(p *plan) (string, error){
			func(p *plan) (string, error) {
				b, err := base(p)
				return `SELECT min(timestamp) AS first_seen, max(timestamp) AS last_seen, count(*) AS events, count(DISTINCT session_id) AS visits,
					max(user_id) AS uid, arg_max(country_code, timestamp) AS country, arg_max(city, timestamp) AS city_now,
					arg_max(device_type, timestamp) AS device, arg_max(browser, timestamp) AS browser_now, arg_max(os, timestamp) AS os_now,
					arg_min(channel, timestamp) FILTER (WHERE channel != '') AS first_channel,
					arg_min(referrer_domain, timestamp) FILTER (WHERE referrer_domain != '') AS referrer,
					arg_min(pathname, timestamp) AS first_page FROM ` + b, err
			},
			func(p *plan) (string, error) {
				b, err := base(p)
				if err != nil {
					return "", err
				}
				evs := clean(spec.Events)
				if len(evs) > 20 {
					evs = evs[:20]
				}
				only := ""
				if len(evs) > 0 {
					only = " AND list_contains(" + p.add(evs) + ", event)"
				}
				return fmt.Sprintf(`SELECT %s AS timestamp, event, pathname, session_id, device_id, user_id, properties AS props FROM %s
					AND event NOT IN ('$heartbeat', 'replay_health')%s ORDER BY events.timestamp DESC LIMIT 201 OFFSET %d`, isoMS("timestamp"), b, only, offset(spec.Offset)), nil
			},
			func(p *plan) (string, error) {
				id := p.add(spec.ID)
				return `SELECT user_id, key, cur.value AS value, ` + isoMS("cur.set_at") + ` AS set_at, cur.source_event AS source_event, cur.mode AS mode FROM (
					SELECT user_id, key, coalesce(
						arg_max({'value': value, 'set_at': set_at, 'source_event': source_event, 'mode': mode}, set_at) FILTER (WHERE mode = 'set'),
						arg_min({'value': value, 'set_at': set_at, 'source_event': source_event, 'mode': mode}, set_at) FILTER (WHERE mode = 'once')) AS cur
					FROM person_properties WHERE project_id = ` + p.add(uint64(s.ProjectID)) + ` AND environment = ` + p.add(s.Environment) + ` AND user_id = ` + id + `
					GROUP BY user_id, key)
					ORDER BY user_id = ` + id + ` DESC, user_id, starts_with(key, '$'), key`, nil
			},
			func(p *plan) (string, error) {
				pid, env := p.add(uint64(s.ProjectID)), p.add(s.Environment)
				return `SELECT d.device_id AS device_id, d.linked_user AS linked_user, d.first_linked AS first_linked, d.last_linked AS last_linked,
					coalesce(st.users, 1) AS users, coalesce(o.user_id, '') AS owner FROM (
						SELECT device_id, any_value(user_id) AS linked_user, min(timestamp) AS first_linked, max(timestamp) AS last_linked
						FROM events WHERE project_id = ` + pid + ` AND environment = ` + env + ` AND user_id = ` + p.add(spec.ID) + ` AND device_id != '' AND NOT is_bot
						GROUP BY device_id) d
					LEFT JOIN (SELECT * FROM device_owner WHERE project_id = ` + pid + ` AND environment = ` + env + `) o ON o.device_id = d.device_id
					LEFT JOIN (SELECT device_id, count(DISTINCT user_id) AS users FROM events WHERE project_id = ` + pid + ` AND environment = ` + env + ` AND user_id != '' AND NOT is_bot
						AND device_id IN (SELECT device_id FROM events WHERE project_id = ` + pid + ` AND environment = ` + env + ` AND user_id = ` + p.add(spec.ID) + `) GROUP BY device_id) st ON st.device_id = d.device_id
					ORDER BY last_linked DESC LIMIT 50`, nil
			},
			func(p *plan) (string, error) {
				b, err := base(p)
				if err != nil {
					return "", err
				}
				return `SELECT ev.type AS type, ev.id AS id, any_value(a.name) AS name, max(ev.timestamp) AS last_seen, count(*) AS events FROM (
						SELECT k AS type, json_extract_string(account_ids, '$."' || k || '"') AS id, timestamp FROM (
							SELECT account_ids, timestamp, unnest(json_keys(account_ids)) AS k FROM ` + b + ` AND account_ids LIKE '{"%')) AS ev
					LEFT JOIN (SELECT account_type, account_id, json_extract_string(arg_max(value, set_at) FILTER (WHERE key = 'name'), '$') AS name
						FROM account_properties WHERE project_id = ` + p.add(uint64(s.ProjectID)) + ` AND environment = ` + p.add(s.Environment) + ` GROUP BY 1, 2) AS a
					ON a.account_type = ev.type AND a.account_id = ev.id
					GROUP BY 1, 2 ORDER BY last_seen DESC LIMIT 50`, nil
			},
			func(p *plan) (string, error) {
				b, err := base(p)
				return "SELECT event, count(*) AS n FROM " + b + " AND event NOT IN ('$heartbeat', 'replay_health') GROUP BY event ORDER BY n DESC, event LIMIT 50", err
			},
		}
		for _, st := range steps {
			if err := one(st); err != nil {
				return nil, err
			}
		}

	case "persons":
		q := strings.TrimSpace(spec.Search)
		if len(q) > 200 {
			q = q[:200]
		}
		f := PersonFilter{}
		if spec.Filter != nil {
			f = *spec.Filter
		}
		seen := map[string]string{"active_7d": "pp.last_seen >= %s - INTERVAL 7 DAY", "active_30d": "pp.last_seen >= %s - INTERVAL 30 DAY", "quiet_30d": "pp.last_seen < %s - INTERVAL 30 DAY", "new_7d": "pp.first_seen >= %s - INTERVAL 7 DAY"}
		if f.Seen != "" && seen[f.Seen] == "" {
			return nil, bad("invalid_filter", "That filter is not supported.")
		}
		if (f.Identified != "" && f.Identified != "yes" && f.Identified != "no") || (f.Sessions != "" && f.Sessions != "1" && f.Sessions != "2+" && f.Sessions != "3+") {
			return nil, bad("invalid_filter", "That filter is not supported.")
		}
		// identified and session filters, the same in both paths below
		more := func(conds []string) []string {
			switch f.Identified {
			case "yes":
				conds = append(conds, "pp.identified = 1")
			case "no":
				conds = append(conds, "pp.identified = 0")
			}
			switch f.Sessions {
			case "1":
				conds = append(conds, "pp.sessions <= 1")
			case "2+":
				conds = append(conds, "pp.sessions >= 2")
			case "3+":
				conds = append(conds, "pp.sessions >= 3")
			}
			return conds
		}
		if len(f.Countries) > 50 {
			return nil, bad("invalid_filter", "That country is not supported.")
		}
		for _, c := range f.Countries {
			if !countryRe.MatchString(c) {
				return nil, bad("invalid_filter", "That country is not supported.")
			}
		}
		body := func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			if err != nil {
				return "", err
			}
			people := `SELECT person AS pk, min(timestamp) AS first_seen, max(timestamp) AS last_seen, count(*) AS events,
				count(DISTINCT nullif(session_id, '')) AS sessions,
				arg_max(country_code, timestamp) AS country, CAST(bool_or(user_id != '') AS INTEGER) AS identified,
				list_slice(list_distinct(flatten(list(coalesce(CAST(json_extract_string(account_ids, '$.*') AS VARCHAR[]), CAST([] AS VARCHAR[]))))), 1, 5) AS accounts
				FROM ` + pev(p, s) + ` WHERE ` + w + ` AND ` + known + ` GROUP BY pk`
			names := `SELECT account_id, json_extract_string(arg_max(value, set_at) FILTER (WHERE key = 'name'), '$') AS nm FROM account_properties
				WHERE project_id = ` + p.add(uint64(s.ProjectID)) + ` AND environment = ` + p.add(s.Environment) + ` GROUP BY account_id`
			var conds []string
			if q != "" {
				v := p.add(strings.ToLower(q))
				conds = append(conds, "(contains(lower(pp.pk), "+v+") OR contains(lower(coalesce(u.props, '')), "+v+"))")
			}
			if f.Seen != "" {
				conds = append(conds, fmt.Sprintf(seen[f.Seen], tstamp(p, n)))
			}
			switch f.Account {
			case "any":
				conds = append(conds, "len(pp.accounts) > 0")
			case "none":
				conds = append(conds, "len(pp.accounts) = 0")
			}
			if len(f.Countries) > 0 {
				conds = append(conds, "list_contains("+p.add(f.Countries)+", pp.country)")
			}
			conds = more(conds)
			match := ""
			if len(conds) > 0 {
				match = " WHERE " + strings.Join(conds, " AND ")
			}
			return `WITH pp AS (` + people + `),
				acc AS (SELECT a.pk AS pk, list(coalesce(nullif(nm.nm, ''), a.aid) ORDER BY a.aid) AS accounts
					FROM (SELECT pk, unnest(accounts) AS aid FROM pp) a LEFT JOIN (` + names + `) nm ON nm.account_id = a.aid GROUP BY a.pk)
				SELECT pp.pk AS id, pp.first_seen AS first_seen, pp.last_seen AS last_seen, pp.events AS events, pp.sessions AS sessions, pp.country AS country,
					pp.identified AS identified, coalesce(acc.accounts, CAST([] AS VARCHAR[])) AS accounts, u.props AS props
				FROM pp LEFT JOIN (` + personProps(p, s) + `) AS u ON u.user_id = pp.pk LEFT JOIN acc ON acc.pk = pp.pk` + match, nil
		}
		// Light path (no search, no account filter): a cheap pass per person (dates, count, country),
		// sorted and cut to the page first; accounts and properties are then read for those 51 only.
		// Search and the account filter need every person's properties or accounts, so they keep the
		// full body above.
		if q == "" && f.Account == "" {
			light := func(p *plan) (string, error) {
				w, err := where(p, s, nil, nil)
				if err != nil {
					return "", err
				}
				var conds []string
				if f.Seen != "" {
					conds = append(conds, fmt.Sprintf(seen[f.Seen], tstamp(p, n)))
				}
				if len(f.Countries) > 0 {
					conds = append(conds, "list_contains("+p.add(f.Countries)+", pp.country)")
				}
				conds = more(conds)
				match := ""
				if len(conds) > 0 {
					match = " WHERE " + strings.Join(conds, " AND ")
				}
				return `WITH pp AS (SELECT person AS pk, min(timestamp) AS first_seen, max(timestamp) AS last_seen, count(*) AS events,
					count(DISTINCT nullif(session_id, '')) AS sessions,
					arg_max(country_code, timestamp) AS country, CAST(bool_or(user_id != '') AS INTEGER) AS identified
					FROM ` + pev(p, s) + ` WHERE ` + w + ` AND ` + known + ` GROUP BY pk)
					SELECT * FROM pp` + match, nil
			}
			if err := one(func(p *plan) (string, error) {
				l, err := light(p)
				if err != nil {
					return "", err
				}
				w, _ := where(p, s, nil, nil)
				names := `SELECT account_id, json_extract_string(arg_max(value, set_at) FILTER (WHERE key = 'name'), '$') AS nm FROM account_properties
					WHERE project_id = ` + p.add(uint64(s.ProjectID)) + ` AND environment = ` + p.add(s.Environment) + ` GROUP BY account_id`
				return fmt.Sprintf(`WITH page AS (SELECT * FROM (%s) ORDER BY last_seen DESC, pk LIMIT 51 OFFSET %d),
					ids AS (SELECT DISTINCT person AS pk, unnest(CAST(json_extract_string(account_ids, '$.*') AS VARCHAR[])) AS aid
						FROM `+pev(p, s)+` WHERE `+w+` AND person IN (SELECT pk FROM page) AND coalesce(account_ids, '') NOT IN ('', '{}')),
					acc AS (SELECT i.pk AS pk, list(coalesce(nullif(nm.nm, ''), i.aid) ORDER BY i.aid)[1:5] AS accounts
						FROM ids i LEFT JOIN (`+names+`) nm ON nm.account_id = i.aid GROUP BY i.pk)
					SELECT page.pk AS id, page.first_seen AS first_seen, page.last_seen AS last_seen, page.events AS events, page.sessions AS sessions, page.country AS country,
						page.identified AS identified, coalesce(acc.accounts, CAST([] AS VARCHAR[])) AS accounts, u.props AS props
					FROM page LEFT JOIN (`+personPropsWhere(p, s, " AND user_id IN (SELECT pk FROM page)")+`) AS u ON u.user_id = page.pk
					LEFT JOIN acc ON acc.pk = page.pk
					ORDER BY page.last_seen DESC, page.pk`, l, offset(spec.Offset)), nil
			}); err != nil {
				return nil, err
			}
			if err := one(func(p *plan) (string, error) {
				l, err := light(p)
				return "SELECT count(*) AS total FROM (" + l + ")", err
			}); err != nil {
				return nil, err
			}
			break
		}
		if err := one(func(p *plan) (string, error) {
			b, err := body(p)
			return fmt.Sprintf("SELECT * FROM (%s) ORDER BY last_seen DESC, id LIMIT 51 OFFSET %d", b, offset(spec.Offset)), err
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			b, err := body(p)
			return "SELECT count(*) AS total FROM (" + b + ")", err
		}); err != nil {
			return nil, err
		}

	case "people_overview":
		if spec.Range == nil {
			return nil, bad("invalid_range", "Pick a date range.")
		}
		z, err := zone(spec.Range)
		if err != nil {
			return nil, err
		}
		// when each person was first seen: grouped by person alone (not event and person)
		firsts := func(p *plan) string {
			return `SELECT person AS pk, min(timestamp) AS f FROM ` + pev(p, s) + ` WHERE NOT is_bot AND ` + known + ` GROUP BY 1`
		}
		if err := one(func(p *plan) (string, error) {
			t := tstamp(p, n)
			return `SELECT count(*) AS total, count(*) FILTER (WHERE f >= ` + t + ` - INTERVAL 7 DAY) AS new_7d,
				count(*) FILTER (WHERE f >= ` + t + ` - INTERVAL 14 DAY AND f < ` + t + ` - INTERVAL 7 DAY) AS new_prev FROM (` + firsts(p) + `)`, nil
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			t := tstamp(p, n)
			return `SELECT count(DISTINCT person) FILTER (WHERE timestamp >= ` + t + ` - INTERVAL 7 DAY) AS active_7d,
				count(DISTINCT person) FILTER (WHERE timestamp >= ` + t + ` - INTERVAL 14 DAY AND timestamp < ` + t + ` - INTERVAL 7 DAY) AS active_prev,
				count(DISTINCT person) AS active_30d
				FROM ` + pev(p, s) + ` WHERE ` + w + ` AND ` + known + ` AND timestamp >= ` + t + ` - INTERVAL 30 DAY`, err
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			w, err := where(p, s, spec.Range, nil)
			if err != nil {
				return "", err
			}
			inner := "SELECT " + bucket("day", z, "timestamp") + " AS t, count(DISTINCT person) AS value FROM " + pev(p, s) + " WHERE " + w + " AND " + known + " GROUP BY 1"
			return filled(p, inner, "day", z, spec.Range, []string{"value"})
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			from, to, err := span(spec.Range)
			if err != nil {
				return "", err
			}
			inner := "SELECT " + bucket("day", z, "f") + " AS t, count(*) AS value FROM (" + firsts(p) + ") WHERE f >= " + tstamp(p, from) + " AND f < " + tstamp(p, to) + " GROUP BY 1"
			return filled(p, inner, "day", z, spec.Range, []string{"value"})
		}); err != nil {
			return nil, err
		}

	case "person_countries":
		if err := one(func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			return `SELECT c AS country, count(*) AS n FROM (
				SELECT person AS pk, arg_max(country_code, timestamp) AS c FROM ` + pev(p, s) + ` WHERE ` + w + ` AND ` + known + ` GROUP BY pk)
				WHERE c != '' GROUP BY c ORDER BY n DESC, c LIMIT 12`, err
		}); err != nil {
			return nil, err
		}

	case "duplicates":
		// profiles sharing an email (no merged identities in tiny mode yet, so each id is its own person)
		if err := one(func(p *plan) (string, error) {
			return `SELECT em AS email, list(user_id ORDER BY user_id) AS ids, list(coalesce(json_extract_string(props, '$.name'), '') ORDER BY user_id) AS names
				FROM (SELECT user_id, props, lower(coalesce(json_extract_string(props, '$.email'), '')) AS em FROM (` + personProps(p, s) + `))
				WHERE em != '' GROUP BY em HAVING count(*) > 1 ORDER BY em LIMIT 200`, nil
		}); err != nil {
			return nil, err
		}

	case "account_types":
		if err := one(func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			return `SELECT type, count(DISTINCT id) AS accounts FROM (
				SELECT k AS type, json_extract_string(account_ids, '$."' || k || '"') AS id FROM (
					SELECT account_ids, unnest(json_keys(account_ids)) AS k FROM events
					WHERE ` + w + ` AND account_ids LIKE '{"%' AND timestamp >= ` + tstamp(p, n) + ` - INTERVAL 365 DAY))
				GROUP BY type ORDER BY accounts DESC, type`, err
		}); err != nil {
			return nil, err
		}

	case "accounts":
		if !accountTypeRe.MatchString(spec.Type) {
			return nil, bad("invalid_account_type", "Pick an account type.")
		}
		sorts := map[string]string{"last_seen": "last_seen", "members": "members", "active_7d": "active_7d", "events_30d": "events_30d", "days_since_key": "days_since_key", "first_seen": "first_seen", "name": "lower(name)"}
		sortBy := spec.Sort
		if sortBy == "" {
			sortBy = "last_seen"
		}
		sort, ok := sorts[sortBy]
		if !ok {
			return nil, bad("invalid_sort", "That column cannot be sorted.")
		}
		dir := "DESC"
		if spec.Desc != nil && !*spec.Desc {
			dir = "ASC"
		}
		q := strings.TrimSpace(spec.Search)
		if len(q) > 200 {
			q = q[:200]
		}
		body := func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			if err != nil {
				return "", err
			}
			key := acct(p, spec.Type)
			keyEv := "event NOT IN ('$pageview', '$pageleave', '$heartbeat', '$identify', '$groupidentify', '$web_vitals')"
			if spec.KeyEvent != "" {
				keyEv = "event = " + p.add(spec.KeyEvent)
			}
			t := tstamp(p, n)
			acts := `SELECT ` + key + ` AS aid, count(DISTINCT person) AS m, count(DISTINCT person) FILTER (WHERE timestamp >= ` + t + ` - INTERVAL 7 DAY) AS a7,
				count(*) FILTER (WHERE timestamp >= ` + t + ` - INTERVAL 30 DAY) AS e30, min(timestamp) AS fs, max(timestamp) AS ls,
				date_diff('day', max(timestamp) FILTER (WHERE ` + keyEv + `), ` + t + `) AS dk
				FROM ` + pev(p, s) + ` WHERE ` + w + ` AND ` + key + ` != '' GROUP BY aid`
			match := ""
			if q != "" {
				v := p.add(strings.ToLower(q))
				match = " WHERE contains(lower(a.aid), " + v + ") OR contains(lower(coalesce(pr.props, '')), " + v + ")"
			}
			return `SELECT a.aid AS id, pr.name AS name, pr.props AS props, a.m AS members, a.a7 AS active_7d, a.e30 AS events_30d,
				a.fs AS first_seen, a.ls AS last_seen, a.dk AS days_since_key
				FROM (` + acts + `) AS a LEFT JOIN (` + accountProps(p, s, spec.Type) + `) AS pr ON pr.account_id = a.aid` + match, nil
		}
		if err := one(func(p *plan) (string, error) {
			b, err := body(p)
			return fmt.Sprintf("SELECT * FROM (%s) ORDER BY %s %s NULLS LAST, id LIMIT 51 OFFSET %d", b, sort, dir, offset(spec.Offset)), err
		}); err != nil {
			return nil, err
		}
		if err := one(func(p *plan) (string, error) {
			b, err := body(p)
			return "SELECT count(*) AS total FROM (" + b + ")", err
		}); err != nil {
			return nil, err
		}

	case "account":
		if !accountTypeRe.MatchString(spec.Type) || spec.ID == "" || len(spec.ID) > 200 {
			return nil, bad("invalid_account", "That account could not be found.")
		}
		mine := func(p *plan) (string, error) {
			w, err := where(p, s, nil, nil)
			return pev(p, s) + " WHERE " + w + " AND " + acct(p, spec.Type) + " = " + p.add(spec.ID), err
		}
		steps := []func(p *plan) (string, error){
			func(p *plan) (string, error) {
				m, err := mine(p)
				return `SELECT a.name AS name, a.props AS props, s.fs AS first_seen, s.ls AS last_seen, s.m AS members, s.n AS events
					FROM (SELECT min(timestamp) AS fs, max(timestamp) AS ls, count(DISTINCT person) AS m, count(*) AS n FROM ` + m + `) AS s
					LEFT JOIN (SELECT name, props FROM (` + accountProps(p, s, spec.Type) + `) WHERE account_id = ` + p.add(spec.ID) + `) AS a ON true`, err
			},
			func(p *plan) (string, error) {
				m, err := mine(p)
				return `SELECT m.id AS id, m.events AS events, m.last_seen AS last_seen, m.identified AS identified, u.props AS props
					FROM (SELECT person AS id, count(*) AS events, max(timestamp) AS last_seen, CAST(bool_or(user_id != '') AS INTEGER) AS identified
						FROM ` + m + ` GROUP BY 1) AS m
					LEFT JOIN (` + personProps(p, s) + `) AS u ON u.user_id = m.id
					ORDER BY last_seen DESC, id LIMIT 200`, err
			},
			func(p *plan) (string, error) {
				m, err := mine(p)
				return fmt.Sprintf(`SELECT %s AS timestamp, event, pathname, session_id, person FROM %s AND event NOT IN ('$heartbeat', 'replay_health')
					ORDER BY events.timestamp DESC LIMIT 201 OFFSET %d`, isoMS("timestamp"), m, offset(spec.Offset)), err
			},
			func(p *plan) (string, error) {
				m, err := mine(p)
				if err != nil {
					return "", err
				}
				t := tstamp(p, n)
				return `WITH d AS (SELECT date_trunc('week', timestamp) AS t, count(DISTINCT person) AS value FROM ` + m + ` AND timestamp >= ` + t + ` - INTERVAL 12 WEEK GROUP BY 1),
					g AS (SELECT unnest(range(date_trunc('week', ` + t + ` - INTERVAL 12 WEEK), date_trunc('week', ` + t + `) + INTERVAL 1 WEEK, INTERVAL 1 WEEK)) AS t)
					SELECT strftime(g.t, '%Y-%m-%d %H:%M:%S') AS t, coalesce(d.value, 0) AS value FROM g LEFT JOIN d ON d.t = g.t ORDER BY g.t`, nil
			},
		}
		for _, st := range steps {
			if err := one(st); err != nil {
				return nil, err
			}
		}

	default:
		return nil, bad("invalid_query", "This kind of question is not supported.")
	}
	return out, nil
}

func sumEach(k int) string {
	parts := make([]string, k)
	for i := range parts {
		parts[i] = fmt.Sprintf("CAST(coalesce(sum(r[%d]), 0) AS BIGINT)", i+1)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
