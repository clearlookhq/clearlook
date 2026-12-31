package mobile

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* The App area's data (mobile PRD, dashboard screens; M1 covers Overview, Users, Screens, Crashes
 * summary, Contacts and Setup). Totals per day, per screen, per version: never a person.
 *
 *   GET    /api/projects/{id}/app/overview   ?days=30&platform=android&version=2.3.0&debug=1
 *   GET    /api/projects/{id}/app/setup      the apps, the upload token's hint, the checklist
 *   GET    /api/projects/{id}/app/live       the newest 25 events (the first-event wait, the Debug view)
 *   POST   /api/projects/{id}/app/apps       add or confirm an app {platform, bundle_id}
 *   DELETE /api/projects/{id}/app/apps/{aid}
 *   POST   /api/projects/{id}/app/upload-token   a new symbols-only token, shown once */

type API struct {
	H      *Handler
	Events *sql.DB // DuckDB
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pidOf(r *http.Request) int64 {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return n
}

func (a *API) Mount(mux *http.ServeMux, guard func(need string, h http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/projects/{id}/app/overview", guard("viewer", a.overview))
	mux.HandleFunc("GET /api/projects/{id}/app/setup", guard("viewer", a.setup))
	mux.HandleFunc("GET /api/projects/{id}/app/live", guard("viewer", a.live))
	mux.HandleFunc("POST /api/projects/{id}/app/apps", guard("editor", a.addApp))
	mux.HandleFunc("DELETE /api/projects/{id}/app/apps/{aid}", guard("editor", a.removeApp))
	mux.HandleFunc("POST /api/projects/{id}/app/upload-token", guard("editor", a.token))
}

// prop is a JSON property of an event, as text
func prop(k string) string { return `coalesce(json_extract_string(properties, '$."` + k + `"'), '')` }

type filter struct {
	where string
	args  []any
}

func (a *API) filterOf(r *http.Request, days int) filter {
	from := time.Now().UTC().AddDate(0, 0, -days+1).Format("2006-01-02")
	return a.filterBetween(r, from, "")
}

// filterBetween is filterOf for [from, to) (to "" = open): the period before uses it
func (a *API) filterBetween(r *http.Request, from, to string) filter {
	q := r.URL.Query()
	f := filter{where: `project_id = ? AND timestamp >= CAST(? AS TIMESTAMP) AND ` + prop("$app_id") + ` <> ''`, args: []any{pidOf(r), from}}
	if to != "" {
		f.where += ` AND timestamp < CAST(? AS TIMESTAMP)`
		f.args = append(f.args, to)
	}
	if q.Get("debug") == "1" {
		f.where += ` AND is_bot AND ` + prop("$debug") + ` = 'true'`
	} else {
		f.where += ` AND NOT is_bot`
	}
	if p := q.Get("platform"); p == "android" || p == "ios" {
		f.where += ` AND ` + prop("$platform") + ` = ?`
		f.args = append(f.args, p)
	}
	if v := q.Get("version"); v != "" && versionRe.MatchString(v) {
		f.where += ` AND ` + prop("$app_version") + ` = ?`
		f.args = append(f.args, v)
	}
	return f
}

type row struct {
	Key   string  `json:"key"`
	N     float64 `json:"n"`
	Users float64 `json:"users,omitempty"`
}

func (a *API) rows(ctx context.Context, q string, args ...any) []row {
	out := []row{}
	rs, err := a.Events.QueryContext(ctx, q, args...)
	if err != nil {
		return out
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	for rs.Next() {
		var x row
		if len(cols) == 3 {
			rs.Scan(&x.Key, &x.N, &x.Users)
		} else {
			rs.Scan(&x.Key, &x.N)
		}
		out = append(out, x)
	}
	return out
}

func (a *API) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 400 {
		days = 30
	}
	f := a.filterOf(r, days)
	scalar := func(q string) float64 {
		var v sql.NullFloat64
		a.Events.QueryRowContext(ctx, q, f.args...).Scan(&v)
		return v.Float64
	}
	day := `strftime(timestamp, '%Y-%m-%d')`
	// people: the install id rotates daily, so a person is one device id on one day
	userDays := `count(DISTINCT ` + day + ` || device_id)`
	today := time.Now().UTC().Format("2006-01-02")
	out := map[string]any{
		"days":         days,
		"active_today": scalar(`SELECT count(DISTINCT device_id) FROM events WHERE ` + f.where + ` AND ` + day + ` = '` + today + `'`),
		"user_days":    scalar(`SELECT ` + userDays + ` FROM events WHERE ` + f.where),
		"installs":     scalar(`SELECT count(*) FROM events WHERE ` + f.where + ` AND event = '$install'`),
		"sessions":     scalar(`SELECT count(DISTINCT session_id) FROM events WHERE ` + f.where + ` AND session_id <> ''`),
		"session_ms":   scalar(`SELECT median(TRY_CAST(` + prop("duration_ms") + ` AS DOUBLE)) FROM events WHERE ` + f.where + ` AND event = '$session_end'`),
		"crashes":      scalar(`SELECT count(*) FROM events WHERE ` + f.where + ` AND event IN ('$crash')`),
		"anrs":         scalar(`SELECT count(*) FROM events WHERE ` + f.where + ` AND event IN ('$anr','$hang')`),
	}
	crashUserDays := scalar(`SELECT ` + userDays + ` FROM events WHERE ` + f.where + ` AND event = '$crash' AND ` + prop("test") + ` <> 'true'`)
	if ud := out["user_days"].(float64); ud > 0 {
		out["crash_free"] = 1 - crashUserDays/ud
	}
	// a day each for the cards' charts: people, installs, sessions, crash-free people, freezes
	type dayRow struct {
		Date      string   `json:"date"`
		Active    float64  `json:"active"`
		Installs  float64  `json:"installs"`
		Sessions  float64  `json:"sessions"`
		CrashFree *float64 `json:"crash_free"`
		Freezes   float64  `json:"freezes"`
		Crashes   float64  `json:"crashes"`
		SessionMS float64  `json:"session_ms"`
	}
	perDay := []dayRow{}
	if rs, err := a.Events.QueryContext(ctx, `SELECT `+day+`, count(DISTINCT device_id), count(*) FILTER (WHERE event = '$install'),
		count(DISTINCT session_id) FILTER (WHERE session_id <> ''),
		count(DISTINCT device_id) FILTER (WHERE event = '$crash' AND `+prop("test")+` <> 'true'),
		count(*) FILTER (WHERE event IN ('$anr','$hang')),
		count(*) FILTER (WHERE event = '$crash'),
		coalesce(median(TRY_CAST(`+prop("duration_ms")+` AS DOUBLE)) FILTER (WHERE event = '$session_end'), 0)
		FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 1`, f.args...); err == nil {
		for rs.Next() {
			var d dayRow
			var crashed float64
			if rs.Scan(&d.Date, &d.Active, &d.Installs, &d.Sessions, &crashed, &d.Freezes, &d.Crashes, &d.SessionMS) == nil {
				if d.Active > 0 {
					c := 1 - crashed/d.Active
					d.CrashFree = &c
				}
				perDay = append(perDay, d)
			}
		}
		rs.Close()
	}
	out["per_day"] = perDay
	// the same length of time just before, for the cards' changes
	now := time.Now().UTC()
	pf := a.filterBetween(r, now.AddDate(0, 0, -2*days+1).Format("2006-01-02"), now.AddDate(0, 0, -days+1).Format("2006-01-02"))
	pscalar := func(q string) float64 {
		var v sql.NullFloat64
		a.Events.QueryRowContext(ctx, q, pf.args...).Scan(&v)
		return v.Float64
	}
	prev := map[string]any{
		"user_days":  pscalar(`SELECT ` + userDays + ` FROM events WHERE ` + pf.where),
		"installs":   pscalar(`SELECT count(*) FROM events WHERE ` + pf.where + ` AND event = '$install'`),
		"sessions":   pscalar(`SELECT count(DISTINCT session_id) FROM events WHERE ` + pf.where + ` AND session_id <> ''`),
		"crashes":    pscalar(`SELECT count(*) FROM events WHERE ` + pf.where + ` AND event = '$crash'`),
		"session_ms": pscalar(`SELECT median(TRY_CAST(` + prop("duration_ms") + ` AS DOUBLE)) FROM events WHERE ` + pf.where + ` AND event = '$session_end'`),
		"anrs":       pscalar(`SELECT count(*) FROM events WHERE ` + pf.where + ` AND event IN ('$anr','$hang')`),
	}
	if ud := prev["user_days"].(float64); ud > 0 {
		prev["crash_free"] = 1 - pscalar(`SELECT `+userDays+` FROM events WHERE `+pf.where+` AND event = '$crash' AND `+prop("test")+` <> 'true'`)/ud
	}
	out["prev"] = prev
	out["daily"] = a.rows(ctx, `SELECT `+day+`, count(DISTINCT device_id), count(*) FILTER (WHERE event = '$install') FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 1`, f.args...)
	out["screens"] = a.rows(ctx, `SELECT `+prop("$screen_name")+`, count(*), `+userDays+` FROM events WHERE `+f.where+` AND event = '$screen' GROUP BY 1 ORDER BY 2 DESC LIMIT 20`, f.args...)
	out["events"] = a.rows(ctx, `SELECT event, count(*), `+userDays+` FROM events WHERE `+f.where+` AND event NOT LIKE '$%' GROUP BY 1 ORDER BY 2 DESC LIMIT 20`, f.args...)
	// versions: users, and crash-free users, per version
	type version struct {
		Version   string   `json:"version"`
		Users     float64  `json:"users"`
		CrashFree *float64 `json:"crash_free"`
		First     string   `json:"first_seen"`
	}
	versions := []version{}
	if rs, err := a.Events.QueryContext(ctx, `SELECT `+prop("$app_version")+` v, `+userDays+`, count(DISTINCT CASE WHEN event = '$crash' AND `+prop("test")+` <> 'true' THEN `+day+` || device_id END), min(`+day+`)
		FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 4 DESC LIMIT 12`, f.args...); err == nil {
		for rs.Next() {
			var v version
			var crashed float64
			if rs.Scan(&v.Version, &v.Users, &crashed, &v.First) == nil {
				if v.Users > 0 {
					c := 1 - crashed/v.Users
					v.CrashFree = &c
				}
				versions = append(versions, v)
			}
		}
		rs.Close()
	}
	out["versions"] = versions
	out["models"] = a.rows(ctx, `SELECT `+prop("$device_model")+`, `+userDays+` FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 2 DESC LIMIT 15`, f.args...)
	out["os"] = a.rows(ctx, `SELECT os || ' ' || os_version, `+userDays+` FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 2 DESC LIMIT 12`, f.args...)
	out["ram"] = a.rows(ctx, `SELECT `+prop("$ram_bucket")+`, `+userDays+` FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 2 DESC`, f.args...)
	out["countries"] = a.rows(ctx, `SELECT country_code, `+userDays+` FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 2 DESC LIMIT 15`, f.args...)
	out["network"] = a.rows(ctx, `SELECT `+prop("$network")+`, count(*) FROM events WHERE `+f.where+` GROUP BY 1 ORDER BY 2 DESC`, f.args...)
	out["contacts"] = a.rows(ctx, `SELECT `+prop("channel")+`, count(*), `+userDays+` FROM events WHERE `+f.where+` AND event = '$contact' GROUP BY 1 ORDER BY 2 DESC`, f.args...)
	out["contact_screens"] = a.rows(ctx, `SELECT `+prop("channel")+` || ' · ' || coalesce(nullif(`+prop("screen")+`, ''), `+prop("$screen")+`), count(*) FROM events WHERE `+f.where+` AND event = '$contact' GROUP BY 1 ORDER BY 2 DESC LIMIT 15`, f.args...)
	out["retention"] = a.retention(ctx, f)
	send(w, 200, out)
}

// retention: of the people who installed on day X, the share who sent anything on day X+1, X+7, X+30
func (a *API) retention(ctx context.Context, f filter) []map[string]any {
	type cell struct{ installs, d1, d7, d30 float64 }
	q := `WITH d AS (SELECT DISTINCT ` + prop("$install_day") + ` AS iday, strftime(timestamp, '%Y-%m-%d') AS day, device_id FROM events WHERE ` + f.where + ` AND ` + prop("$install_day") + ` <> '')
		SELECT iday,
			count(DISTINCT device_id) FILTER (WHERE day = iday),
			count(DISTINCT device_id) FILTER (WHERE TRY_CAST(day AS DATE) = TRY_CAST(iday AS DATE) + 1),
			count(DISTINCT device_id) FILTER (WHERE TRY_CAST(day AS DATE) = TRY_CAST(iday AS DATE) + 7),
			count(DISTINCT device_id) FILTER (WHERE TRY_CAST(day AS DATE) = TRY_CAST(iday AS DATE) + 30)
		FROM d GROUP BY 1 ORDER BY 1 DESC LIMIT 30`
	out := []map[string]any{}
	rs, err := a.Events.QueryContext(ctx, q, f.args...)
	if err != nil {
		return out
	}
	defer rs.Close()
	now := time.Now().UTC()
	for rs.Next() {
		var day string
		var c cell
		if rs.Scan(&day, &c.installs, &c.d1, &c.d7, &c.d30) != nil || c.installs == 0 {
			continue
		}
		t, _ := time.Parse("2006-01-02", day)
		m := map[string]any{"day": day, "installs": c.installs}
		for _, x := range []struct {
			k string
			n int
			v float64
		}{{"d1", 1, c.d1}, {"d7", 7, c.d7}, {"d30", 30, c.d30}} {
			if now.Sub(t) >= time.Duration(x.n+1)*24*time.Hour {
				m[x.k] = x.v / c.installs
			}
		}
		out = append(out, m)
	}
	return out
}

func (a *API) live(w http.ResponseWriter, r *http.Request) {
	f := a.filterOf(r, 2)
	if r.URL.Query().Get("debug") != "1" {
		// the first-event wait shows debug and real events alike
		f.where = strings.Replace(f.where, ` AND NOT is_bot`, ``, 1)
	}
	type ev struct {
		Event   string `json:"event"`
		Screen  string `json:"screen"`
		Version string `json:"version"`
		OS      string `json:"os"`
		Debug   bool   `json:"debug"`
		At      string `json:"at"`
	}
	list := []ev{}
	rs, err := a.Events.QueryContext(r.Context(), `SELECT event, `+prop("$screen")+`, `+prop("$app_version")+`, os || ' ' || os_version, `+prop("$debug")+` = 'true', strftime(timestamp, '%Y-%m-%dT%H:%M:%SZ')
		FROM events WHERE `+f.where+` ORDER BY timestamp DESC LIMIT 25`, f.args...)
	if err == nil {
		for rs.Next() {
			var e ev
			if rs.Scan(&e.Event, &e.Screen, &e.Version, &e.OS, &e.Debug, &e.At) == nil {
				list = append(list, e)
			}
		}
		rs.Close()
	}
	send(w, 200, map[string]any{"events": list})
}

func (a *API) setup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := pidOf(r)
	type app struct {
		ID       int64  `json:"id"`
		Platform string `json:"platform"`
		BundleID string `json:"bundle_id"`
		Status   string `json:"status"`
		LastSeen string `json:"last_seen"`
	}
	apps := []app{}
	if rs, err := a.H.DB.QueryContext(ctx, `SELECT id, platform, bundle_id, status, coalesce(last_seen, '') FROM mobile_apps WHERE project_id = ? ORDER BY id`, pid); err == nil {
		for rs.Next() {
			var x app
			if rs.Scan(&x.ID, &x.Platform, &x.BundleID, &x.Status, &x.LastSeen) == nil {
				apps = append(apps, x)
			}
		}
		rs.Close()
	}
	var hint string
	a.H.DB.QueryRowContext(ctx, `SELECT hint FROM mobile_upload_tokens WHERE project_id = ?`, pid).Scan(&hint)
	var symbols int
	a.H.DB.QueryRowContext(ctx, `SELECT count(*) FROM mobile_symbols WHERE project_id = ?`, pid).Scan(&symbols)
	has := func(cond string) bool {
		var n int64
		a.Events.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM events WHERE project_id = ? AND `+prop("$app_id")+` <> '' AND `+cond+` LIMIT 1)`, pid).Scan(&n)
		return n > 0
	}
	checks := map[string]bool{
		"first_event":   has(`true`),
		"screens":       has(`event = '$screen'`),
		"crash_test":    has(`event = '$crash' AND ` + prop("test") + ` = 'true'`),
		"symbols":       symbols > 0,
		"release_build": has(`NOT is_bot`),
	}
	send(w, 200, map[string]any{"apps": apps, "upload_token_hint": hint, "symbols": symbols, "checks": checks})
}

func (a *API) addApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Platform string `json:"platform"`
		BundleID string `json:"bundle_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || (in.Platform != "android" && in.Platform != "ios") || !appRe.MatchString(in.BundleID) {
		send(w, 400, map[string]string{"code": "invalid", "message": "Pick Android or iOS and enter the package name (com.example.shop)."})
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	a.H.DB.ExecContext(r.Context(), `INSERT INTO mobile_apps (project_id, platform, bundle_id, name, status, created_at) VALUES (?, ?, ?, ?, 'confirmed', ?)
		ON CONFLICT (project_id, platform, bundle_id) DO UPDATE SET status = 'confirmed'`, pidOf(r), in.Platform, in.BundleID, in.BundleID, now)
	a.setup(w, r)
}

func (a *API) removeApp(w http.ResponseWriter, r *http.Request) {
	a.H.DB.ExecContext(r.Context(), `DELETE FROM mobile_apps WHERE id = ? AND project_id = ?`, r.PathValue("aid"), pidOf(r))
	a.setup(w, r)
}

func (a *API) token(w http.ResponseWriter, r *http.Request) {
	tok, err := a.H.NewUploadToken(r.Context(), pidOf(r))
	if err != nil {
		send(w, 500, map[string]string{"code": "unavailable", "message": "Could not make a token."})
		return
	}
	send(w, 200, map[string]string{"token": tok})
}
