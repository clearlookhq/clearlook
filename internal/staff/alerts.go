package staff

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* ─────────────────────────────────────────────────────────
 * ADMIN ALERTS (admin spec AD-8)
 *   when      every 5 minutes, from the numbers /admin already keeps
 *   red       sent at once to every admin (email, and Slack when
 *             PLATFORM_ADMIN_SLACK_WEBHOOK is set); again every 12
 *             hours while it lasts; "back to normal" when it clears
 *   amber     one morning email at 08:00 Lagos time (07:00 UTC) with
 *             everything amber, never one email per thing
 *   each      says what happened, the number, and the first thing to do
 *   remembered admin_alerts, so restarts never send twice
 *   not here  "server down": a server can't report its own outage; the
 *             uptime checks from Cloudflare's edge do that
 * ───────────────────────────────────────────────────────── */

type Finding struct {
	Key    string `json:"key"`
	Level  string `json:"level"` // red | amber
	Title  string `json:"title"`
	Number string `json:"number"`
	Action string `json:"action"`
}

// Alerts runs the checks and sends what they find.
type Alerts struct {
	Gate  *Gate
	Slack string // an incoming webhook for a private channel; "" = email only
	Base  string
	Now   func() time.Time
	// Post sends to Slack; nil uses http.Post
	Post func(url string, body []byte) error
}

func (a *Alerts) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

// Run checks every 5 minutes until ctx ends.
func (a *Alerts) Run(ctx context.Context) {
	if a.Slack == "" {
		a.Slack = os.Getenv("PLATFORM_ADMIN_SLACK_WEBHOOK")
	}
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := a.Tick(ctx); err != nil {
				slog.Warn("admin alerts", "err", err)
			}
		}
	}
}

// Check works out what is wrong right now.
func (a *Alerts) Check(ctx context.Context) []Finding {
	db := a.Gate.DB
	now := a.now()
	var out []Finding
	add := func(key, level, title, number, action string) {
		out = append(out, Finding{key, level, title, number, action})
	}
	latest := func(metric string) (float64, bool) {
		var v float64
		err := db.QueryRowContext(ctx, `SELECT value FROM admin_minute WHERE metric = ? AND time > ? ORDER BY time DESC LIMIT 1`, metric, now.Add(-15*time.Minute).Format(time.RFC3339)).Scan(&v)
		return v, err == nil
	}
	stateAt := func(key string) (map[string]any, bool) {
		var v string
		if db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = ?`, key).Scan(&v) != nil {
			return nil, false
		}
		m := map[string]any{}
		return m, json.Unmarshal([]byte(v), &m) == nil
	}
	age := func(m map[string]any) time.Duration {
		at, _ := m["at"].(string)
		t := parse(at)
		if t.IsZero() {
			return 1 << 62
		}
		return now.Sub(t)
	}

	// backups and the restore test (only where backups are set up)
	if b, ok := stateAt("backup_last"); ok {
		if d := age(b); d > 26*time.Hour {
			add("backup_daily", "red", "The nightly backup was missed", fmt.Sprintf("last one %.0f hours ago", d.Hours()), "Run the backup by hand and find the cause the same day.")
		}
		if r, ok := stateAt("backup_restore_test"); ok {
			if passed, _ := r["ok"].(bool); !passed {
				add("restore_test", "red", "The restore test failed", "", "Run the restore test by hand from Server settings and read why it failed.")
			}
		}
	}
	// memory, restarts
	if mem, ok := latest("go_memory_bytes"); ok {
		if lim, ok := latest("go_memory_limit"); ok && lim > 0 && lim < 1<<62 && mem > 0.85*lim {
			add("memory", "red", "Server memory is over 85% of its limit", fmt.Sprintf("%.0f MB of %.0f MB", mem/1048576, lim/1048576), "Restart the service, then follow the upgrade rule on the Server tab.")
		}
	}
	// the machine running short: memory left for everything under 150 MB, or swap over 200 MB, in
	// every reading of the last 5 minutes (at least two), so one passing spike doesn't page anyone
	held5 := func(metric string, bad func(float64) bool) (float64, bool) {
		rows, err := db.QueryContext(ctx, `SELECT value FROM admin_minute WHERE metric = ? AND time > ? ORDER BY time DESC`, metric, now.Add(-5*time.Minute).Format(time.RFC3339))
		if err != nil {
			return 0, false
		}
		defer rows.Close()
		n, last := 0, 0.0
		for rows.Next() {
			var v float64
			if rows.Scan(&v) != nil || !bad(v) {
				return 0, false
			}
			if n == 0 {
				last = v
			}
			n++
		}
		return last, n >= 2
	}
	avail, short := held5("mem_available_bytes", func(v float64) bool { return v < 150*1048576 })
	swap, swapping := held5("swap_used_bytes", func(v float64) bool { return v > 200*1048576 })
	if short || swapping {
		var parts []string
		if short {
			parts = append(parts, fmt.Sprintf("%.0f MB available", avail/1048576))
		}
		if swapping {
			parts = append(parts, fmt.Sprintf("%.0f MB of swap in use", swap/1048576))
		}
		add("machine_memory", "red", "The server is running short of memory", strings.Join(parts, ", "), "Open the Server tab; if it lasts, restart the service tonight and move to the 2 GB server.")
	}
	// restarts the server didn't ask for: an uptime drop with no clean stop (a deploy, systemctl stop)
	// between that reading and the one before; a quick restart can land in the same minute as the stop
	restarts := 0
	if rows, err := db.QueryContext(ctx, `SELECT time, metric, value FROM admin_minute WHERE metric IN ('uptime_seconds', 'clean_stop') AND time > ? ORDER BY time`, now.Add(-24*time.Hour).Format(time.RFC3339)); err == nil {
		type reading struct {
			at string
			v  float64
		}
		var ups []reading
		var stops []string
		for rows.Next() {
			var at, m string
			var v float64
			if rows.Scan(&at, &m, &v) != nil {
				continue
			}
			if m == "clean_stop" {
				stops = append(stops, at)
			} else {
				ups = append(ups, reading{at, v})
			}
		}
		rows.Close()
		for i := 1; i < len(ups); i++ {
			if ups[i].v >= ups[i-1].v {
				continue
			}
			clean := false
			for _, s := range stops {
				if s >= ups[i-1].at && s <= ups[i].at {
					clean = true
				}
			}
			if !clean {
				restarts++
			}
		}
	}
	if restarts >= 2 {
		add("restarts", "red", "The server restarted more than once today", fmt.Sprintf("%d restarts in 24 hours", restarts), "Read the service log for the cause (an out-of-memory kill shows in the kernel log).")
	}
	// disk, ingest, certificate
	if disk, ok := latest("disk_free_pct"); ok && disk < 10 {
		add("disk", "red", "The disk is nearly full", fmt.Sprintf("%.0f%% free", disk), "Clear old raw data or make the disk bigger.")
	}
	if delay, ok := latest("ingest_delay_p95_s"); ok && delay > 300 {
		add("ingest", "red", "Events are taking over 5 minutes to be stored", fmt.Sprintf("p95 %.0f s", delay), "Check the queue and CPU on the Server tab; shed bot traffic.")
	}
	if cert, ok := latest("cert_days_left"); ok && cert > 0 && cert < 7 {
		add("certificate", "red", "The certificate runs out within a week", fmt.Sprintf("%.0f days left", cert), "Renew it now.")
	}

	// amber: email health
	var fallback, failed float64
	db.QueryRowContext(ctx, `SELECT coalesce(sum(CASE WHEN dimension = 'sent_fallback' THEN value END), 0), coalesce(sum(CASE WHEN dimension IN ('failed_main','failed_fallback','undelivered') THEN value END), 0)
		FROM admin_daily WHERE metric = 'mail' AND date >= ?`, now.AddDate(0, 0, -1).Format("2006-01-02")).Scan(&fallback, &failed)
	if fallback > 0 || failed > 0 {
		add("email", "amber", "Email needed its fallback, or failed", fmt.Sprintf("%.0f by the fallback, %.0f failures since yesterday", fallback, failed), "Check Resend's status and the domain's email records.")
	}
	// amber: the upgrade rule (any condition on each of the last 3 days)
	held := func(metric string, over float64) bool {
		days := 0
		for i := 1; i <= 3; i++ {
			d := now.AddDate(0, 0, -i).Format("2006-01-02")
			var n int
			db.QueryRowContext(ctx, `SELECT count(*) FROM admin_minute WHERE metric = ? AND substr(time, 1, 10) = ? AND value > ?`, metric, d, over).Scan(&n)
			if n > 0 {
				days++
			}
		}
		return days == 3
	}
	if held("swap_used_bytes", 256*1048576) || held("ingest_delay_p95_s", 30) || held("gc_cpu_pct", 10) {
		add("upgrade", "amber", "Time to move to a bigger server", "the upgrade rule held 3 days in a row", "Schedule the resize for tonight, Lagos time, and post it on the status page.")
	}
	// amber: traffic spikes and sites over their cap month after month
	if rows, err := db.QueryContext(ctx, `SELECT p.name, t.value, (SELECT value FROM admin_daily x WHERE x.metric = 'site_events' AND x.dimension = t.dimension AND x.date < ? ORDER BY x.date DESC LIMIT 1 OFFSET 3)
		FROM admin_daily t JOIN projects p ON CAST(p.id AS TEXT) = t.dimension WHERE t.metric = 'site_events' AND t.date = ?`, now.AddDate(0, 0, -1).Format("2006-01-02"), now.Format("2006-01-02")); err == nil {
		for rows.Next() {
			var name string
			var today float64
			var normal *float64
			if rows.Scan(&name, &today, &normal) == nil && today >= 1000 && today > 10*max(1, valueOr(normal)) {
				add("spike:"+name, "amber", name+" is at 10 times its normal traffic", fmt.Sprintf("%.0f events today", today), "Look for abuse or a launch on the Usage tab; rate-limit if it is abuse.")
			}
		}
		rows.Close()
	}
	if rows, err := db.QueryContext(ctx, `SELECT p.name, count(DISTINCT su.month) FROM site_usage su JOIN projects p ON p.id = su.project_id WHERE su.over_at IS NOT NULL AND su.month >= ? GROUP BY 1 HAVING count(DISTINCT su.month) >= 2`, now.AddDate(0, -2, 0).Format("2006-01")); err == nil {
		for rows.Next() {
			var name string
			var n int
			if rows.Scan(&name, &n) == nil {
				add("overcap:"+name, "amber", name+" keeps going over its free cap", fmt.Sprintf("%d of the last 3 months", n), "Send the upgrade email, then cap it hard.")
			}
		}
		rows.Close()
	}
	// amber: activation under 30% for the last week (with at least 5 sign-ups to judge by)
	var signed, installed int
	db.QueryRowContext(ctx, `SELECT coalesce(sum(CASE WHEN metric = 'signups' THEN value END), 0), coalesce(sum(CASE WHEN metric = 'installed' THEN value END), 0) FROM admin_daily WHERE date >= ?`, now.AddDate(0, 0, -7).Format("2006-01-02")).Scan(&signed, &installed)
	if signed >= 5 && float64(installed)/float64(signed) < 0.3 {
		add("activation", "amber", "Activation is under 30% this week", fmt.Sprintf("%d installs from %d sign-ups", installed, signed), "Read the stuck accounts and write to them; check setup failures.")
	}
	// amber: cost per million events above the price list's figure (PLATFORM_COST_PER_MILLION_LIMIT, USD)
	if limit, _ := strconv.ParseFloat(os.Getenv("PLATFORM_COST_PER_MILLION_LIMIT"), 64); limit > 0 {
		month := now.Format("2006-01")
		var cost, events float64
		db.QueryRowContext(ctx, `SELECT coalesce(sum(amount_usd), 0) FROM admin_costs WHERE month = ? AND line <> 'credits'`, month).Scan(&cost)
		db.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = 'events' AND substr(date, 1, 7) = ?`, month).Scan(&events)
		if cost > 0 && events > 0 && cost/(events/1e6) > limit {
			add("cost", "amber", "Each million events costs more than the price list allows", fmt.Sprintf("$%.2f against $%.2f", cost/(events/1e6), limit), "Review the caps and prices.")
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Level == "red" && out[j].Level != "red" })
	return out
}

func valueOr(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// Tick checks, sends red at once (and every 12 hours while it lasts), notes when things clear, and
// sends the morning digest once a day after 07:00 UTC.
func (a *Alerts) Tick(ctx context.Context) error {
	db := a.Gate.DB
	now := a.now()
	stamp := now.Format(time.RFC3339Nano)
	found := a.Check(ctx)
	live := map[string]bool{}
	for _, f := range found {
		live[f.Key] = true
		var lastSent string
		var open bool
		err := db.QueryRowContext(ctx, `SELECT coalesce(last_sent_at, ''), cleared_at IS NULL FROM admin_alerts WHERE key = ?`, f.Key).Scan(&lastSent, &open)
		if err != nil || !open {
			db.ExecContext(ctx, `INSERT INTO admin_alerts (key, level, title, number, action, first_at, last_sent_at, cleared_at) VALUES (?, ?, ?, ?, ?, ?, NULL, NULL)
				ON CONFLICT (key) DO UPDATE SET level = excluded.level, title = excluded.title, number = excluded.number, action = excluded.action, first_at = excluded.first_at, last_sent_at = NULL, cleared_at = NULL`,
				f.Key, f.Level, f.Title, f.Number, f.Action, stamp)
			lastSent = ""
		} else {
			db.ExecContext(ctx, `UPDATE admin_alerts SET level = ?, number = ? WHERE key = ?`, f.Level, f.Number, f.Key)
		}
		if f.Level == "red" && (lastSent == "" || now.Sub(parse(lastSent)) >= 12*time.Hour) {
			a.send(ctx, "Red: "+f.Title, fmt.Sprintf("%s%s\n\nFirst thing to do: %s", f.Title, map[bool]string{true: " (" + f.Number + ")", false: ""}[f.Number != ""], f.Action))
			db.ExecContext(ctx, `UPDATE admin_alerts SET last_sent_at = ? WHERE key = ?`, stamp, f.Key)
		}
	}
	// things that cleared: a red one gets a "back to normal"
	rows, err := db.QueryContext(ctx, `SELECT key, level, title, coalesce(last_sent_at, '') FROM admin_alerts WHERE cleared_at IS NULL`)
	if err != nil {
		return err
	}
	type gone struct{ key, level, title, sent string }
	var cleared []gone
	for rows.Next() {
		var g gone
		if rows.Scan(&g.key, &g.level, &g.title, &g.sent) == nil && !live[g.key] {
			cleared = append(cleared, g)
		}
	}
	rows.Close()
	for _, g := range cleared {
		db.ExecContext(ctx, `UPDATE admin_alerts SET cleared_at = ? WHERE key = ?`, stamp, g.key)
		if g.level == "red" && g.sent != "" {
			a.send(ctx, "Back to normal: "+g.title, g.title+": back to normal.")
		}
	}
	// the morning digest: amber things, once a day from 08:00 Lagos (07:00 UTC)
	if now.Hour() >= 7 {
		day := now.Format("2006-01-02")
		var last string
		db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'admin_digest_last'`).Scan(&last)
		if last != day {
			var amber []Finding
			for _, f := range found {
				if f.Level == "amber" {
					amber = append(amber, f)
				}
			}
			if len(amber) > 0 {
				var b strings.Builder
				b.WriteString("Worth a look this morning:")
				for _, f := range amber {
					b.WriteString("\n\n" + f.Title)
					if f.Number != "" {
						b.WriteString(" (" + f.Number + ")")
					}
					b.WriteString(". " + f.Action)
				}
				b.WriteString("\n\nAll of it is on the Today tab in admin.")
				a.send(ctx, fmt.Sprintf("Clearlook this morning: %d to look at", len(amber)), b.String())
			}
			db.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES ('admin_digest_last', ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, day, stamp)
		}
	}
	return nil
}

func (a *Alerts) send(ctx context.Context, subject, body string) {
	slog.Info("audit", "action", "admin_alert_sent", "subject", subject)
	if a.Gate.Mail != nil {
		if to := a.Gate.Recipients(); len(to) > 0 {
			if err := a.Gate.Mail(ctx, to, subject, body); err != nil {
				slog.Warn("admin alerts: email", "err", err)
			}
		}
	}
	if a.Slack != "" {
		msg, _ := json.Marshal(map[string]string{"text": "*" + subject + "*\n" + body})
		post := a.Post
		if post == nil {
			post = func(url string, b []byte) error {
				resp, err := http.Post(url, "application/json", bytes.NewReader(b))
				if err == nil {
					resp.Body.Close()
				}
				return err
			}
		}
		if err := post(a.Slack, msg); err != nil {
			slog.Warn("admin alerts: slack", "err", err)
		}
	}
}

// MountAlerts: what is open right now, for the Today tab.
func (g *Gate) MountAlerts(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/alerts", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
		rows, err := g.DB.QueryContext(r.Context(), `SELECT key, level, title, number, action, first_at FROM admin_alerts WHERE cleared_at IS NULL ORDER BY level = 'red' DESC, first_at`)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		defer rows.Close()
		type open struct {
			Finding
			Since string `json:"since"`
		}
		list := []open{}
		for rows.Next() {
			var o open
			if rows.Scan(&o.Key, &o.Level, &o.Title, &o.Number, &o.Action, &o.Since) == nil {
				list = append(list, o)
			}
		}
		send(w, map[string]any{"alerts": list})
	}))
}
