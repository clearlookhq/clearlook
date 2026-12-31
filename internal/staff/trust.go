package staff

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* Money and Trust (admin spec AD-6, AD-7).
 *
 *   /api/staff/money    the cost of running Clearlook by month (entered here; credits on their own
 *                       line), what the server counted (events, replays, R2 use, emails), and the unit
 *                       economics: cost per million events, per active site, cash spent after credits.
 *                       Revenue waits for payments to be connected.
 *   POST /api/staff/costs one month's line; it is an admin action, so it needs a reason, which the
 *                       audit log keeps
 *   /api/staff/trust    backups and the last restore test, the audit log's last copy off the server,
 *                       email health (main provider, fallback, failures), sign-in security, keys,
 *                       and the data requests (deletions and exports) with their due dates */

// CostLines are the lines of the monthly costs, in the order shown.
var CostLines = []string{"server", "storage", "email", "domain", "payment_fees", "credits"}

type MoneyHooks struct {
	// Counted: what the server itself counted per month (events stored, replays, R2 use, emails), newest first
	Counted func(ctx context.Context) any
}

func (g *Gate) MountMoney(mux *http.ServeMux, h MoneyHooks) {
	mux.HandleFunc("GET /api/staff/money", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
		ctx := r.Context()
		type month struct {
			Month   string             `json:"month"`
			Lines   map[string]float64 `json:"lines"`
			Notes   map[string]string  `json:"notes"`
			Total   float64            `json:"total"`  // every cost, credits included
			Cash    float64            `json:"cash"`   // what was paid after credits
			Events  float64            `json:"events"` // events stored that month, every site
			Sites   float64            `json:"active_sites"`
			PerM    *float64           `json:"cost_per_million_events"`
			PerSite *float64           `json:"cost_per_active_site"`
		}
		var months []month
		for i := 0; i < 6; i++ {
			m := month{Month: g.now().AddDate(0, -i, 0).Format("2006-01"), Lines: map[string]float64{}, Notes: map[string]string{}}
			rows, err := g.DB.QueryContext(ctx, `SELECT line, amount_usd, note FROM admin_costs WHERE month = ?`, m.Month)
			if err == nil {
				for rows.Next() {
					var line, note string
					var v float64
					if rows.Scan(&line, &v, &note) == nil {
						m.Lines[line], m.Notes[line] = v, note
					}
				}
				rows.Close()
			}
			for k, v := range m.Lines {
				if k != "credits" {
					m.Total += v
				}
			}
			m.Cash = math.Max(0, m.Total-m.Lines["credits"])
			g.DB.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = 'events' AND substr(date, 1, 7) = ?`, m.Month).Scan(&m.Events)
			g.DB.QueryRowContext(ctx, `SELECT coalesce(max(value), 0) FROM admin_daily WHERE metric = 'active_sites' AND substr(date, 1, 7) = ?`, m.Month).Scan(&m.Sites)
			if m.Total > 0 && m.Events > 0 {
				v := m.Total / (m.Events / 1e6)
				m.PerM = &v
			}
			if m.Total > 0 && m.Sites > 0 {
				v := m.Total / m.Sites
				m.PerSite = &v
			}
			months = append(months, m)
		}
		var counted any
		if h.Counted != nil {
			counted = h.Counted(ctx)
		}
		send(w, map[string]any{"months": months, "lines": CostLines, "counted": counted, "revenue": nil})
	}))
	mux.HandleFunc("POST /api/staff/costs", g.Guard("admin_cost_changed", func(w http.ResponseWriter, r *http.Request, who *auth.Who) {
		var in struct {
			Month  string  `json:"month"`
			Line   string  `json:"line"`
			Amount float64 `json:"amount_usd"`
			Note   string  `json:"note"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
			w.WriteHeader(400)
			return
		}
		ok := false
		for _, l := range CostLines {
			ok = ok || l == in.Line
		}
		if _, err := time.Parse("2006-01", in.Month); err != nil || !ok || in.Amount < 0 || in.Amount > 1e7 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			w.Write([]byte(`{"code":"invalid","message":"Pick a month, a cost line and an amount of 0 or more."}`))
			return
		}
		if _, err := g.DB.ExecContext(r.Context(), `INSERT INTO admin_costs (month, line, amount_usd, note, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (month, line) DO UPDATE SET amount_usd = excluded.amount_usd, note = excluded.note, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
			in.Month, in.Line, in.Amount, strings.TrimSpace(in.Note), who.UserID, g.now().Format(time.RFC3339Nano)); err != nil {
			w.WriteHeader(500)
			return
		}
		send(w, map[string]any{"ok": true})
	}))
}

func (g *Gate) MountTrust(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/trust", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
		ctx := r.Context()
		now := g.now()
		state := func(key string) (json.RawMessage, string) {
			var v, at string
			if g.DB.QueryRowContext(ctx, `SELECT value, updated_at FROM instance_state WHERE key = ?`, key).Scan(&v, &at) != nil {
				return nil, ""
			}
			if !json.Valid([]byte(v)) {
				b, _ := json.Marshal(v)
				return b, at
			}
			return json.RawMessage(v), at
		}
		daily, _ := state("backup_last")
		hourly, _ := state("backup_last_hourly")
		restore, _ := state("backup_restore_test")
		failures, _ := state("backup_hourly_failures")
		_, shipped := state("audit_shipped")
		var cert float64
		g.DB.QueryRowContext(ctx, `SELECT value FROM admin_minute WHERE metric = 'cert_days_left' ORDER BY time DESC LIMIT 1`).Scan(&cert)

		// email: outcomes over 30 days (from the minute samples), and what was sent today by kind
		mail := map[string]float64{}
		if rows, err := g.DB.QueryContext(ctx, `SELECT dimension, sum(value) FROM admin_daily WHERE metric = 'mail' AND dimension <> '' AND date >= ? GROUP BY 1`, now.AddDate(0, 0, -30).Format("2006-01-02")); err == nil {
			for rows.Next() {
				var k string
				var v float64
				if rows.Scan(&k, &v) == nil {
					mail[k] = v
				}
			}
			rows.Close()
		}
		kinds := map[string]float64{}
		if rows, err := g.DB.QueryContext(ctx, `SELECT kind, sum(sent) FROM email_budget WHERE day >= ? GROUP BY 1`, now.AddDate(0, 0, -30).Format("2006-01-02")); err == nil {
			for rows.Next() {
				var k string
				var v float64
				if rows.Scan(&k, &v) == nil {
					kinds[k] = v
				}
			}
			rows.Close()
		}

		// sign-in security
		since := now.Add(-24 * time.Hour).Format(time.RFC3339Nano)
		var failed24 int
		g.DB.QueryRowContext(ctx, `SELECT count(*) FROM login_attempts WHERE ok = 0 AND at >= ?`, since).Scan(&failed24)
		type pair struct {
			Key string `json:"key"`
			N   int    `json:"n"`
		}
		topIPs := []pair{}
		if rows, err := g.DB.QueryContext(ctx, `SELECT coalesce(ip, ''), count(*) FROM login_attempts WHERE ok = 0 AND at >= ? GROUP BY 1 ORDER BY 2 DESC LIMIT 5`, since); err == nil {
			for rows.Next() {
				var p pair
				if rows.Scan(&p.Key, &p.N) == nil {
					topIPs = append(topIPs, p)
				}
			}
			rows.Close()
		}
		var users, strong int
		g.DB.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE email_verified_at IS NOT NULL`).Scan(&users)
		g.DB.QueryRowContext(ctx, `SELECT count(*) FROM users u WHERE u.email_verified_at IS NOT NULL AND (EXISTS (SELECT 1 FROM passkeys p WHERE p.user_id = u.id) OR u.totp_secret IS NOT NULL)`).Scan(&strong)
		var keysNew, keysIdle int
		g.DB.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE kind IN ('personal','service') AND created_at >= ?`, now.AddDate(0, 0, -30).Format(time.RFC3339Nano)).Scan(&keysNew)
		g.DB.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE kind IN ('personal','service') AND revoked_at IS NULL AND coalesce(last_used_at, created_at) < ?`, now.AddDate(0, 0, -90).Format(time.RFC3339Nano)).Scan(&keysIdle)

		// data requests: deletions (due 30 days after they arrive) and exports
		type request struct {
			Kind     string `json:"kind"`
			Status   string `json:"status"`
			Received string `json:"received"`
			Due      string `json:"due,omitempty"`
			Done     string `json:"done,omitempty"`
		}
		requests := []request{}
		for _, q := range []string{
			`SELECT 'erasure', status, created_at, coalesce(verified_at, purged_at, '') FROM deletion_requests ORDER BY created_at DESC LIMIT 20`,
			`SELECT 'bulk deletion', status, created_at, coalesce(finished_at, '') FROM data_deletions WHERE kind = 'bulk' ORDER BY created_at DESC LIMIT 20`,
			`SELECT 'export', status, created_at, coalesce(finished_at, '') FROM data_exports ORDER BY created_at DESC LIMIT 20`,
		} {
			rows, err := g.DB.QueryContext(ctx, q)
			if err != nil {
				continue
			}
			for rows.Next() {
				var x request
				if rows.Scan(&x.Kind, &x.Status, &x.Received, &x.Done) == nil {
					if x.Kind != "export" {
						if t := parse(x.Received); !t.IsZero() {
							x.Due = t.AddDate(0, 0, 30).Format(time.RFC3339)
						}
					}
					requests = append(requests, x)
				}
			}
			rows.Close()
		}
		send(w, map[string]any{
			"backup":        map[string]any{"daily": daily, "hourly": hourly, "restore_test": restore, "hourly_failures": failures},
			"audit_shipped": shipped, "cert_days": cert,
			"mail": mail, "mail_kinds": kinds,
			"signins":  map[string]any{"failed_24h": failed24, "top_addresses": topIPs, "accounts": users, "strong": strong, "keys_new_30d": keysNew, "keys_idle_90d": keysIdle},
			"requests": requests,
		})
	}))
}
