package links

// What a link led to (Deep Links PRD DL-16): the people it reached, who signed in for the first time
// after it, and what they paid. Everything joins on ids Clearlook already has, never on guesses:
//
//	reached    people who tapped it (web clickers) or whose app opened it ($install, $deep_link),
//	           previews, bots and AI assistants left out, a replayed install counted once
//	signed in  of those, devices that had no user id before the link and got one within the window
//	           (identify() after a sign-up or a first log-in on that device)
//	paid       payments (Stripe, Paystack, Lemon Squeezy…) whose checkout carried one of those
//	           devices, or one of the user ids they signed in as, within the window
//
// The window is 30 days after each person's first tap, unless asked for another.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Outcomes struct {
	Days       int              `json:"days"`
	WindowDays int              `json:"window_days"`
	Reached    int64            `json:"reached"`
	SignedIn   int64            `json:"signed_in"`
	Paying     int64            `json:"paying"`
	Revenue    []RevenueLine    `json:"revenue"`
	Visitors   map[string]int64 `json:"visitors"` // human, preview, ai_agent, bot: every tap, by who made it
	// AIReferred: people (counted in human) an AI assistant sent, by assistant (DL-45)
	AIReferred map[string]int64 `json:"ai_referred"`
	Note       string           `json:"note"`
}

type RevenueLine struct {
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amount_minor"` // paid less refunds, in the currency's smallest unit
	Payments    int64  `json:"payments"`
}

const maxJoin = 20000

func (a *API) outcomes(r *http.Request, project int64, l *Link, days, window int) Outcomes {
	since := now().AddDate(0, 0, -days)
	out := Outcomes{Days: days, WindowDays: window, Revenue: []RevenueLine{}, Visitors: map[string]int64{"human": 0, "preview": 0, "ai_agent": 0, "bot": 0}, AIReferred: map[string]int64{},
		Note: fmt.Sprintf("Counted %d days after each person's first tap. Signed in means the device got a user id after the link and had none before.", window)}
	if a.Events == nil {
		return out
	}
	for _, row := range a.q(r, `SELECT coalesce(nullif(json_extract_string(properties, '$."$visitor_class"'), ''), CASE WHEN is_bot THEN 'bot' ELSE 'human' END) AS class, count(*) AS n
		FROM events WHERE project_id = ? AND event = '$link_click' AND timestamp >= ? AND `+linkIDExpr+` = ? GROUP BY 1`, uint64(project), since, l.ID) {
		out.Visitors[fmt.Sprint(row["class"])] += num(row["n"])
	}
	for _, row := range a.q(r, `SELECT json_extract_string(properties, '$."$ai_referrer"') AS who, count(*) AS n FROM events
		WHERE project_id = ? AND event = '$link_click' AND timestamp >= ? AND `+linkIDExpr+` = ? AND NOT is_bot
		AND coalesce(json_extract_string(properties, '$."$ai_referrer"'), '') <> '' GROUP BY 1`, uint64(project), since, l.ID) {
		out.AIReferred[fmt.Sprint(row["who"])] += num(row["n"])
	}
	arrivals := `arr AS (SELECT device_id, min(timestamp) AS first_at FROM events WHERE project_id = ? AND timestamp >= ? AND ` + linkIDExpr + ` = ?
		AND NOT is_bot AND event IN ('$link_click', '$install', '$deep_link') AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') <> 'true' GROUP BY device_id)`
	w := strconv.Itoa(window)
	known := `known AS (SELECT DISTINCT e.device_id FROM events e JOIN arr ON e.device_id = arr.device_id WHERE e.project_id = ? AND coalesce(e.user_id, '') <> '' AND e.timestamp < arr.first_at)`
	after := `aft AS (SELECT e.device_id, e.user_id, e.timestamp FROM events e JOIN arr ON e.device_id = arr.device_id WHERE e.project_id = ? AND coalesce(e.user_id, '') <> ''
		AND e.timestamp >= arr.first_at AND e.timestamp < arr.first_at + INTERVAL ` + w + ` DAY)`
	args := []any{uint64(project), since, l.ID, uint64(project), uint64(project)}
	with := `WITH ` + arrivals + `, ` + known + `, ` + after + ` `
	if rows := a.q(r, with+`SELECT (SELECT count(*) FROM arr) AS reached, (SELECT count(DISTINCT device_id) FROM aft WHERE device_id NOT IN (SELECT device_id FROM known)) AS signed_in`, args...); len(rows) > 0 {
		out.Reached, out.SignedIn = num(rows[0]["reached"]), num(rows[0]["signed_in"])
	}
	if out.Reached == 0 {
		return out
	}
	// who to look for in payments, and from when
	devAt, userAt := map[string]time.Time{}, map[string]time.Time{}
	for _, row := range a.q(r, `WITH `+arrivals+` SELECT device_id, first_at FROM arr LIMIT `+strconv.Itoa(maxJoin), uint64(project), since, l.ID) {
		if t, ok := rowTime(row["first_at"]); ok {
			devAt[fmt.Sprint(row["device_id"])] = t
		}
	}
	for _, row := range a.q(r, with+`SELECT user_id, min(timestamp) AS first_at FROM aft GROUP BY 1 LIMIT `+strconv.Itoa(maxJoin), args...) {
		if t, ok := rowTime(row["first_at"]); ok {
			userAt[fmt.Sprint(row["user_id"])] = t
		}
	}
	out.Revenue, out.Paying = a.paymentsAfter(r.Context(), project, since, devAt, userAt, time.Duration(window)*24*time.Hour)
	return out
}

// paymentsAfter sums payments made by these devices or users within the window after they arrived
func (a *API) paymentsAfter(ctx context.Context, project int64, since time.Time, devAt, userAt map[string]time.Time, window time.Duration) ([]RevenueLine, int64) {
	type pay struct {
		visitor, user, currency, at string
		net                         int64
	}
	seen := map[string]bool{} // a payment found through its device and its user counts once
	var pays []pay
	look := func(col string, ids []string) {
		for len(ids) > 0 {
			n := min(len(ids), 500)
			chunk := ids[:n]
			ids = ids[n:]
			q := `SELECT external_id, provider, visitor_id, user_id, currency, amount_minor - refunded_minor, paid_at FROM payments
				WHERE project_id = ? AND status <> 'failed' AND paid_at >= ? AND ` + col + ` IN (?` + strings.Repeat(",?", len(chunk)-1) + `)`
			args := []any{project, iso(since)}
			for _, id := range chunk {
				args = append(args, id)
			}
			rows, err := a.db().QueryContext(ctx, q, args...)
			if err != nil {
				return
			}
			for rows.Next() {
				var ext, prov string
				var p pay
				if rows.Scan(&ext, &prov, &p.visitor, &p.user, &p.currency, &p.net, &p.at) == nil && !seen[prov+"/"+ext] {
					seen[prov+"/"+ext] = true
					pays = append(pays, p)
				}
			}
			rows.Close()
		}
	}
	keys := func(m map[string]time.Time) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			if k != "" {
				out = append(out, k)
			}
		}
		return out
	}
	look("visitor_id", keys(devAt))
	look("user_id", keys(userAt))
	by := map[string]*RevenueLine{}
	payers := map[string]bool{}
	for _, p := range pays {
		at, err := time.Parse(time.RFC3339Nano, p.at)
		if err != nil {
			continue
		}
		from, ok := devAt[p.visitor]
		if t, ok2 := userAt[p.user]; ok2 && (!ok || t.Before(from)) {
			from, ok = t, true
		}
		if !ok || at.Before(from) || !at.Before(from.Add(window)) {
			continue
		}
		c := strings.ToUpper(p.currency)
		if by[c] == nil {
			by[c] = &RevenueLine{Currency: c}
		}
		by[c].AmountMinor += p.net
		by[c].Payments++
		payers[first(p.user, p.visitor)] = true
	}
	lines := []RevenueLine{}
	for _, v := range by {
		lines = append(lines, *v)
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].AmountMinor > lines[j].AmountMinor })
	return lines, int64(len(payers))
}

func outcomeParams(r *http.Request) (days, window int) {
	days, _ = strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	window, _ = strconv.Atoi(r.URL.Query().Get("window"))
	if window <= 0 || window > 90 {
		window = 30
	}
	return days, window
}

func (a *API) linkOutcomes(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	days, window := outcomeParams(r)
	send(w, 200, a.outcomes(r, pid(r), l, days, window))
}

// rowTime reads a timestamp the event store hands back (a time, or UTC text)
func rowTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x.UTC(), true
	case string:
		for _, f := range []string{"2006-01-02 15:04:05.999999", time.RFC3339Nano, "2006-01-02T15:04:05.999999"} {
			if t, err := time.Parse(f, x); err == nil {
				return t.UTC(), true
			}
		}
	}
	return time.Time{}, false
}
