package links

// After the click (the top ask in the CRO research): what the people who clicked a link did next
// on your own site, from your own events. A click and the landing page view share a visitor id on
// the same day (30.8), so the clickers are followed by that id for a day after each click; sites
// that track signed-in ids instead are matched by the link's campaign tags on the landing page.

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type afterGoal struct {
	Name    string  `json:"name"`
	People  int64   `json:"people"`
	Revenue float64 `json:"revenue,omitempty"`
	Cur     string  `json:"currency,omitempty"`
}

func (a *API) after(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	since := now().AddDate(0, 0, -days)
	p := uint64(pid(r))
	// who: clickers by visitor id, plus campaign-tagged landings on the link's site
	who := `SELECT device_id, min(timestamp) AS first_at FROM events WHERE project_id = ? AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND ` + linkIDExpr + ` = ? GROUP BY device_id`
	args := []any{p, since, l.ID}
	if src := l.UTM["source"]; src != "" {
		host := ""
		if u, err := url.Parse(l.Destination); err == nil {
			host = strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		}
		who += ` UNION ALL SELECT device_id, min(timestamp) FROM events WHERE project_id = ? AND event = '$pageview' AND timestamp >= ? AND utm_source = ? AND utm_medium = ? AND utm_campaign = ? AND regexp_replace(lower(host), '^www\.', '') = ? GROUP BY device_id`
		args = append(args, p, since, src, l.UTM["medium"], l.UTM["campaign"], host)
	}
	// what they did within a day of arriving, the click itself left out
	base := `WITH c AS (SELECT device_id, min(first_at) AS first_at FROM (` + who + `) GROUP BY device_id),
		e AS (SELECT ev.* FROM events ev JOIN c ON ev.device_id = c.device_id AND ev.timestamp >= c.first_at AND ev.timestamp < c.first_at + INTERVAL 1 DAY
			WHERE ev.project_id = ? AND ev.event <> '$link_click' AND NOT ev.is_bot) `
	args = append(args, p)
	out := map[string]any{"tagged": l.UTM["source"] != ""}
	if rows := a.q(r, base+`SELECT count(DISTINCT device_id) FILTER (WHERE event = '$pageview') AS visited, count(*) FILTER (WHERE event = '$pageview') AS pageviews, (SELECT count(*) FROM c) AS clickers FROM e`, args...); len(rows) > 0 {
		for k, v := range rows[0] {
			out[k] = num(v)
		}
	}
	// the project's goals
	goals := []afterGoal{}
	gr, err := a.db().QueryContext(r.Context(), `SELECT name, kind, match, coalesce(prop_key,''), coalesce(prop_value,''), coalesce(revenue_prop,''), coalesce(currency,'') FROM web_goals WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at LIMIT 12`, pid(r))
	if err == nil {
		type g struct{ name, kind, match, pk, pv, rev, cur string }
		var list []g
		for gr.Next() {
			var x g
			gr.Scan(&x.name, &x.kind, &x.match, &x.pk, &x.pv, &x.rev, &x.cur)
			list = append(list, x)
		}
		gr.Close()
		for _, x := range list {
			cond, gargs := "", []any{}
			if x.kind == "path" {
				cond = `event = '$pageview' AND pathname LIKE ?`
				gargs = append(gargs, strings.ReplaceAll(x.match, "*", "%"))
			} else {
				cond = `event = ?`
				gargs = append(gargs, x.match)
				if x.pk != "" {
					cond += ` AND json_extract_string(properties, ?) = ?`
					gargs = append(gargs, fmt.Sprintf(`$."%s"`, x.pk), x.pv)
				}
			}
			rev := `0`
			if x.rev != "" {
				rev = `coalesce(sum(TRY_CAST(json_extract_string(properties, ?) AS DOUBLE)), 0)`
				gargs = append([]any{fmt.Sprintf(`$."%s"`, x.rev)}, gargs...)
			}
			rows := a.q(r, base+`SELECT count(DISTINCT device_id) AS people, `+rev+` AS revenue FROM e WHERE `+cond, append(append([]any{}, args...), gargs...)...)
			if len(rows) == 0 {
				continue
			}
			ag := afterGoal{Name: x.name, People: num(rows[0]["people"]), Cur: x.cur}
			if f, ok := rows[0]["revenue"].(float64); ok {
				ag.Revenue = f
			}
			goals = append(goals, ag)
		}
	}
	out["goals"] = goals
	// their most common actions (custom events)
	top := a.q(r, base+`SELECT event AS key, count(DISTINCT device_id) AS n FROM e WHERE event NOT LIKE '$%' GROUP BY 1 ORDER BY n DESC LIMIT 6`, args...)
	if top == nil {
		out["actions"] = []any{}
	} else {
		out["actions"] = top
	}
	send(w, 200, out)
}
