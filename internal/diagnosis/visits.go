package diagnosis

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/sources"
)

/* What real visitors did in the last 28 days (F6: the figures no checklist tool can see). Bots are
 * left out of every number; a visit is a session with a page in it. */

// Leave is how many measured visits left within the first seconds without doing anything
type Leave struct {
	Measured int `json:"measured"` // visits whose length is known
	Quick    int `json:"quick"`
}

func (l Leave) Share() float64 {
	if l.Measured == 0 {
		return 0
	}
	return float64(l.Quick) / float64(l.Measured)
}

// Speed is one device type's figures at the 75th percentile
type Speed struct {
	Loads         int
	LCP, INP, CLS sql.NullFloat64
}

// PageVisits is what happened to visits that started on one page
type PageVisits struct {
	Path   string
	Visits int
	Phone  int
	Leave  map[string]Leave // by device type
	Speed  map[string]Speed
	Errors int // visits that hit an error
}

// Channel is where visits came from, and how many of them reached out, paid or met a goal
type Channel struct {
	Name      string `json:"name"`
	Visits    int    `json:"visits"`
	Converted int    `json:"converted"`
}

// Visits is everything Diagnosis reads about real visitors
type Visits struct {
	First          time.Time // the first visit ever seen; zero = never installed
	Visits         int
	Before         int // the 28 days before, for "against the period before"
	Week, WeekWas  int // visitors in the last 7 full days and the 7 before
	Devices        map[string]Leave
	WasDevices     map[string]Leave
	Speed          map[string]Speed
	Pages          []PageVisits // most visits first
	Channels       []Channel
	AI, AIWas      int // visits AI assistants sent (a floor: some hide where visits come from)
	DeepDirect     int // Direct visits that start deep in the site, a likely sign of hidden AI visits
	Converted      int
	ConvertedWas   int
	Contacts, Paid int
	Hosts          map[string]int
	Days           []Day // the last 13 weeks, whole days only
}

func (v *Visits) Page(path string) *PageVisits {
	for i := range v.Pages {
		if v.Pages[i].Path == path {
			return &v.Pages[i]
		}
	}
	return nil
}

// Goal is a goal's definition, as the Web page keeps it
type Goal struct{ Kind, Match string }

const pathSQL = `CASE WHEN rtrim(split_part(pathname, '?', 1), '/') = '' THEN '/' ELSE rtrim(split_part(pathname, '?', 1), '/') END`

// onHost keeps what happened on the site itself. One project can also count an app or docs on an
// address beside it, whose paths mean nothing here. Events sent without an address are kept, and
// no host at all keeps everything
func onHost(col, host string) string {
	if host = bare(strings.ToLower(hostOnly(host))); host == "" {
		return "TRUE"
	}
	return `regexp_replace(lower(coalesce(` + col + `, '')), '^www\.', '') IN ('', '` + strings.ReplaceAll(host, "'", "''") + `')`
}

// sessions is one row a visit that began on the host: where it landed and came from, whether it stayed, whether it converted.
// Its arguments are the goals', then the project, from and to
func sessions(goals []Goal, host string) (string, []any) {
	// converted: reached out, paid, or met one of the site's goals
	conv := `event IN ('$contact', '$payment')`
	var goalArgs []any
	for _, g := range goals {
		if g.Kind == "event" {
			conv += ` OR event = ?`
			goalArgs = append(goalArgs, g.Match)
		} else {
			conv += ` OR (event = '$pageview' AND pathname LIKE ? ESCAPE '\')`
			goalArgs = append(goalArgs, strings.ReplaceAll(strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(g.Match), "*", "%"))
		}
	}
	return `SELECT session_id, lower(any_value(device_type)) AS dev, arg_min(` + pathSQL + `, timestamp) FILTER (WHERE event = '$pageview') AS landing,
		arg_min(` + sources.SQL() + `, timestamp) FILTER (WHERE event = '$pageview') AS src, arg_min(channel, timestamp) FILTER (WHERE event = '$pageview') AS chan,
		arg_min(host, timestamp) FILTER (WHERE event = '$pageview') AS began_on,
		count(*) FILTER (WHERE event = '$pageview') AS pv, min(timestamp) AS began,
		count(*) FILTER (WHERE event NOT IN ('$pageview', '$pageleave', '$heartbeat', '$web_vitals', '$script_inventory')) AS did,
		date_diff('millisecond', min(timestamp), max(timestamp)) AS ms,
		bool_or(event IN ('$pageleave', '$web_vitals', '$heartbeat')) AS ended,
		bool_or(` + conv + `) AS conv
		FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND session_id <> '' AND (event <> '$pageview' OR pathname <> '') AND timestamp >= ? AND timestamp < ?
		GROUP BY session_id HAVING pv > 0 AND ` + onHost("began_on", host), goalArgs
}

// quickSQL counts the visits whose length is known, and those that left within seconds. Without any
// ending to go by, only the visits that stayed would be counted, and nobody would seem to leave
func quickSQL() string {
	return fmt.Sprintf(`CASE WHEN bool_or(ended) THEN count(*) FILTER (WHERE (ended OR pv > 1 OR did > 0)) ELSE 0 END AS measured, count(*) FILTER (WHERE ended AND pv < 2 AND did = 0 AND ms < %d) AS quick`, R.LeaveSeconds*1000)
}

// ReadVisits reads the last 28 full days up to now
func ReadVisits(ctx context.Context, db *sql.DB, project int64, host string, goals []Goal, now time.Time) (*Visits, error) {
	v := &Visits{Devices: map[string]Leave{}, WasDevices: map[string]Leave{}, Speed: map[string]Speed{}, Hosts: map[string]int{}}
	if db == nil {
		return v, nil
	}
	pid := uint64(project)
	to := now.UTC()
	from := to.AddDate(0, 0, -28)
	var first, imported sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$pageview'`, pid).Scan(&first); err != nil {
		return nil, err
	}
	db.QueryRowContext(ctx, `SELECT CAST(min(date) AS TIMESTAMP) FROM imported_daily WHERE project_id = ? AND environment = 'production' AND visits > 0`, pid).Scan(&imported)
	v.First = first.Time
	if imported.Valid && (!first.Valid || imported.Time.Before(first.Time)) {
		v.First = imported.Time
	}
	if v.First.IsZero() {
		return v, nil
	}
	sess, goalArgs := sessions(goals, host)
	args := func(a, b time.Time) []any { return append(append([]any{}, goalArgs...), pid, a, b) }
	quick := quickSQL()
	each := func(q string, a []any, f func(*sql.Rows) error) error {
		rows, err := db.QueryContext(ctx, q, a...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := f(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	pages := map[string]*PageVisits{}
	page := func(p string) *PageVisits {
		if pages[p] == nil {
			pages[p] = &PageVisits{Path: p, Leave: map[string]Leave{}, Speed: map[string]Speed{}}
		}
		return pages[p]
	}
	if err := each(`WITH s AS (`+sess+`) SELECT landing, dev, count(*), `+quick+`, count(*) FILTER (WHERE conv) FROM s GROUP BY 1, 2`, args(from, to), func(r *sql.Rows) error {
		var p, dev string
		var n, m, q, c int
		if err := r.Scan(&p, &dev, &n, &m, &q, &c); err != nil {
			return err
		}
		x := page(p)
		x.Visits += n
		if dev == "mobile" {
			x.Phone += n
		}
		x.Leave[dev] = Leave{m, q}
		d := v.Devices[dev]
		v.Devices[dev] = Leave{d.Measured + m, d.Quick + q}
		v.Visits += n
		v.Converted += c
		return nil
	}); err != nil {
		return nil, err
	}
	if v.First.Before(from.AddDate(0, 0, -14)) { // half the period before at least, or there is nothing to compare
		if err := each(`WITH s AS (`+sess+`) SELECT dev, count(*), `+quick+`, count(*) FILTER (WHERE conv), count(*) FILTER (WHERE chan = 'AI Assistants') FROM s GROUP BY 1`, args(from.AddDate(0, 0, -28), from), func(r *sql.Rows) error {
			var dev string
			var n, m, q, c, ai int
			if err := r.Scan(&dev, &n, &m, &q, &c, &ai); err != nil {
				return err
			}
			v.Before += n
			v.ConvertedWas += c
			v.AIWas += ai
			v.WasDevices[dev] = Leave{m, q}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if err := each(`WITH s AS (`+sess+`) SELECT src, count(*), count(*) FILTER (WHERE conv), count(*) FILTER (WHERE chan = 'AI Assistants'), count(*) FILTER (WHERE chan = 'Direct' AND landing <> '/') FROM s GROUP BY 1 ORDER BY 2 DESC`, args(from, to), func(r *sql.Rows) error {
		var c Channel
		var ai, deep int
		if err := r.Scan(&c.Name, &c.Visits, &c.Converted, &ai, &deep); err != nil {
			return err
		}
		v.AI += ai
		v.DeepDirect += deep
		if len(v.Channels) < 12 && c.Name != "" {
			v.Channels = append(v.Channels, c)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// seven full days against the seven before, so a half-finished today never reads as a fall
	day := to.Truncate(24 * time.Hour)
	if err := db.QueryRowContext(ctx, `SELECT count(DISTINCT device_id || CAST(timestamp AS DATE)) FILTER (WHERE timestamp >= ?), count(DISTINCT device_id || CAST(timestamp AS DATE)) FILTER (WHERE timestamp < ?)
		FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$pageview' AND pathname <> '' AND timestamp >= ? AND timestamp < ? AND `+onHost("host", host),
		day.AddDate(0, 0, -7), day.AddDate(0, 0, -7), pid, day.AddDate(0, 0, -14), day).Scan(&v.Week, &v.WeekWas); err != nil {
		return nil, err
	}
	// day by day and by where they came from, to see a fall and when it began
	if err := each(`WITH s AS (`+sess+`) SELECT strftime(CAST(began AS DATE), '%Y-%m-%d'), src, count(*) FROM s GROUP BY 1, 2 ORDER BY 1`, args(day.AddDate(0, 0, -91), day), func(r *sql.Rows) error {
		var k, src string
		var n int
		if err := r.Scan(&k, &src, &n); err != nil {
			return err
		}
		if l := len(v.Days); l == 0 || v.Days[l-1].Day != k {
			v.Days = append(v.Days, Day{Day: k, By: map[string]int{}})
		}
		x := &v.Days[len(v.Days)-1]
		x.N += float64(n)
		x.By[src] += n
		return nil
	}); err != nil {
		return nil, err
	}
	v.Days = whole(v.Days, day.AddDate(0, 0, -1))
	val := func(k string) string {
		return `quantile_cont(TRY_CAST(json_extract_string(properties, '$."$` + k + `"') AS DOUBLE), 0.75)`
	}
	for _, by := range []string{`''`, pathSQL} {
		if err := each(`SELECT `+by+` AS p, lower(device_type), count(*), `+val("lcp")+`, `+val("inp")+`, `+val("cls")+` FROM events
			WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$web_vitals' AND pathname <> '' AND `+onHost("host", host)+` AND timestamp >= ? AND timestamp < ? GROUP BY 1, 2`, []any{pid, from, to}, func(r *sql.Rows) error {
			var p, dev string
			var s Speed
			if err := r.Scan(&p, &dev, &s.Loads, &s.LCP, &s.INP, &s.CLS); err != nil {
				return err
			}
			if p == "" {
				v.Speed[dev] = s
			} else if pages[p] != nil {
				pages[p].Speed[dev] = s
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if err := each(`WITH s AS (`+sess+`) SELECT s.landing, count(DISTINCT s.session_id) FROM s JOIN error_events x ON x.session_id = s.session_id
		WHERE x.project_id = ? AND x.environment = 'production' AND x.timestamp >= ? AND x.timestamp < ? GROUP BY 1`, append(args(from, to), pid, from, to), func(r *sql.Rows) error {
		var p string
		var n int
		if err := r.Scan(&p, &n); err != nil {
			return err
		}
		if pages[p] != nil {
			pages[p].Errors = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := each(`SELECT host, count(*), count(*) FILTER (WHERE event = '$contact'), count(*) FILTER (WHERE event = '$payment') FROM events
		WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event IN ('$pageview', '$contact', '$payment') AND timestamp >= ? AND timestamp < ? GROUP BY 1`, []any{pid, from, to}, func(r *sql.Rows) error {
		var h string
		var n, c, p int
		if err := r.Scan(&h, &n, &c, &p); err != nil {
			return err
		}
		if h != "" {
			v.Hosts[h] += n
		}
		v.Contacts += c
		v.Paid += p
		return nil
	}); err != nil {
		return nil, err
	}
	for _, p := range pages {
		v.Pages = append(v.Pages, *p)
	}
	sort.Slice(v.Pages, func(i, j int) bool {
		if v.Pages[i].Visits != v.Pages[j].Visits {
			return v.Pages[i].Visits > v.Pages[j].Visits
		}
		return v.Pages[i].Path < v.Pages[j].Path
	})
	return v, nil
}
