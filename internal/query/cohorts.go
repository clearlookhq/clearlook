package query

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * COHORTS (PRD 10.8)
 *
 *   members    cohort_members holds person keys (the merged
 *              user id, or the device of someone never
 *              identified), the same key insights count by
 *   in use     a cohort filters or breaks down any insight; an
 *              event belongs when its user, its device, or the
 *              user who owns its device is a member
 *   rules      a dynamic cohort's rules, combined with all
 *              (AND) or any (OR):
 *                did      an event at least / at most / exactly
 *                         N times, or not at all, in the last D
 *                         days (0 = ever)
 *                has      a person property is, is not,
 *                         contains, is set, is not set
 *                first    first seen within or before D days
 *                cohort   in, or not in, another cohort
 * ───────────────────────────────────────────────────────── */

type CohortDef struct {
	Match string       `json:"match"` // all | any
	Rules []CohortRule `json:"rules"`
}

type CohortRule struct {
	Type   string `json:"type"` // did | has | first | cohort
	Event  string `json:"event,omitempty"`
	Op     string `json:"op,omitempty"`
	Count  int    `json:"count,omitempty"`
	Days   int    `json:"days,omitempty"`
	Key    string `json:"key,omitempty"`
	Value  string `json:"value,omitempty"`
	Cohort int64  `json:"cohort,omitempty"`
}

// members of one cohort, as a subquery of person keys (ids are integers, so they are written in)
func membersOf(pid, cid int64) string {
	return fmt.Sprintf("(SELECT person FROM cohort_members WHERE project_id = %d AND cohort_id = %d)", pid, cid)
}

// inCohort: whether the event on this row belongs to someone in the cohort (raw events columns)
func inCohort(pid, cid int64) string {
	m := membersOf(pid, cid)
	return fmt.Sprintf("(user_id IN %s OR device_id IN %s OR device_id IN (SELECT device_id FROM device_owner WHERE project_id = %d AND user_id IN %s))", m, m, pid, m)
}

var cohortDim = regexp.MustCompile(`^cohort:([0-9]{1,18})$`)

// cohortBreakdown: "cohort:12" splits every insight into members and everyone else
func cohortBreakdown(name string, s store.Scope) (string, bool) {
	m := cohortDim.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	cid, _ := strconv.ParseInt(m[1], 10, 64)
	return "CASE WHEN " + inCohort(s.ProjectID, cid) + " THEN 'In the cohort' ELSE 'Everyone else' END", true
}

// cohortFilter: {dimension: "cohort", op: "in" | "not_in", value: "<id>"}
func cohortFilter(f Filter, s store.Scope) (string, error) {
	cid, err := strconv.ParseInt(f.Value, 10, 64)
	if err != nil || cid <= 0 {
		return "", bad("invalid_filter", "Pick a cohort.")
	}
	switch f.Op {
	case "in", "is":
		return inCohort(s.ProjectID, cid), nil
	case "not_in", "is_not":
		return "NOT " + inCohort(s.ProjectID, cid), nil
	}
	return "", bad("invalid_filter", "A cohort filter is in or not in.")
}

var propKey = regexp.MustCompile(`^[A-Za-z0-9_$.:\- ]{1,120}$`)

// CohortSQL is the query whose rows are a dynamic cohort's members (one column, person).
func CohortSQL(def CohortDef, s store.Scope, now time.Time) (string, []any, error) {
	if len(def.Rules) == 0 || len(def.Rules) > 20 {
		return "", nil, bad("invalid_cohort", "Add between 1 and 20 rules.")
	}
	join := " AND "
	if def.Match == "any" {
		join = " OR "
	}
	p := &plan{}
	src := pev(p, s)
	since := func(days int) string {
		if days <= 0 {
			return ""
		}
		return " AND timestamp >= " + p.add(now.Add(-time.Duration(days)*24*time.Hour).UTC())
	}
	var conds []string
	for i, r := range def.Rules {
		if r.Days < 0 || r.Days > 3650 {
			return "", nil, bad("invalid_cohort", "Rule %d: pick up to 3,650 days.", i+1)
		}
		switch r.Type {
		case "did":
			if strings.TrimSpace(r.Event) == "" {
				return "", nil, bad("invalid_cohort", "Rule %d: pick an event.", i+1)
			}
			base := "SELECT person FROM " + src + " WHERE NOT is_bot AND event = " + p.add(r.Event) + since(r.Days) + " GROUP BY person"
			n := p.add(r.Count)
			switch r.Op {
			case "at_least", "":
				if r.Count < 1 {
					return "", nil, bad("invalid_cohort", "Rule %d: at least once or more.", i+1)
				}
				conds = append(conds, "person IN ("+base+" HAVING count(*) >= "+n+")")
			case "exactly":
				if r.Count < 1 {
					return "", nil, bad("invalid_cohort", "Rule %d: exactly once or more; use \"did not\" for none.", i+1)
				}
				conds = append(conds, "person IN ("+base+" HAVING count(*) = "+n+")")
			case "at_most":
				conds = append(conds, "person NOT IN ("+base+" HAVING count(*) > "+n+")")
			case "none":
				conds = append(conds, "person NOT IN ("+base+")")
			default:
				return "", nil, bad("invalid_cohort", "Rule %d: '%s' is not a count.", i+1, r.Op)
			}
		case "has":
			if !propKey.MatchString(r.Key) {
				return "", nil, bad("invalid_cohort", "Rule %d: pick a property.", i+1)
			}
			val := "json_extract_string(props, " + p.add(`$."`+r.Key+`"`) + ")"
			pp := "(" + personPropsWhere(p, s, "") + ")"
			sub := func(cond string) string { return "SELECT user_id FROM " + pp + " WHERE " + cond }
			switch r.Op {
			case "is", "":
				conds = append(conds, "person IN ("+sub(val+" = "+p.add(r.Value))+")")
			case "is_not":
				conds = append(conds, "person NOT IN ("+sub(val+" = "+p.add(r.Value))+")")
			case "contains":
				conds = append(conds, "person IN ("+sub("contains(lower("+val+"), lower("+p.add(r.Value)+"))")+")")
			case "set":
				conds = append(conds, "person IN ("+sub(val+" IS NOT NULL")+")")
			case "not_set":
				conds = append(conds, "person NOT IN ("+sub(val+" IS NOT NULL")+")")
			default:
				return "", nil, bad("invalid_cohort", "Rule %d: '%s' is not a property test.", i+1, r.Op)
			}
		case "first":
			if r.Days < 1 {
				return "", nil, bad("invalid_cohort", "Rule %d: pick a number of days.", i+1)
			}
			cut := p.add(now.Add(-time.Duration(r.Days) * 24 * time.Hour).UTC())
			cmp := ">="
			if r.Op == "before" {
				cmp = "<"
			}
			conds = append(conds, "person IN (SELECT person FROM "+src+" WHERE NOT is_bot GROUP BY person HAVING min(timestamp) "+cmp+" "+cut+")")
		case "cohort":
			if r.Cohort <= 0 {
				return "", nil, bad("invalid_cohort", "Rule %d: pick a cohort.", i+1)
			}
			not := ""
			if r.Op == "not_in" {
				not = "NOT "
			}
			conds = append(conds, "person "+not+"IN "+membersOf(s.ProjectID, r.Cohort))
		default:
			return "", nil, bad("invalid_cohort", "Rule %d: '%s' is not a kind of rule.", i+1, r.Type)
		}
	}
	sql := "SELECT DISTINCT person FROM " + src + " WHERE NOT is_bot AND (" + strings.Join(conds, join) + ")"
	return sql, p.args, nil
}

// ParseCohortDef reads and checks a definition's shape (the rules are checked when compiled).
func ParseCohortDef(raw json.RawMessage) (CohortDef, error) {
	var d CohortDef
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, bad("invalid_cohort", "The rules could not be read.")
	}
	if d.Match != "any" {
		d.Match = "all"
	}
	return d, nil
}
