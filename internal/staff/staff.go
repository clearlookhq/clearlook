// Package staff is the gate to /admin, the install owner's private pages (admin spec AD-1).
//
//	who      only the emails in PLATFORM_ADMIN_EMAILS, a list in the server's own settings, never a
//	         flag anyone can set from the app; with no list, nobody: /admin does not exist
//	how      a passkey sign-in no older than 12 hours; anything else is asked to confirm with a
//	         passkey again (a password or code session never becomes an admin session)
//	where    optionally only from PLATFORM_ADMIN_NETS (CIDRs, e.g. Tailscale's 100.64.0.0/10)
//	strangers everyone else, signed in or not, gets a plain 404: nothing says /admin is here
//	written  every admin request goes to the audit log (who, when, IP, page, target, reason), which
//	         is append-only and copied off the server every hour
//	told     the first admin request of each session emails every admin, so a stolen session shows
package staff

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/clientip"
)

// Fresh is how long a passkey sign-in counts for admin work.
const Fresh = 12 * time.Hour

type Gate struct {
	DB     *sql.DB
	Emails map[string]bool
	// MailTo is where admin emails go (PLATFORM_ADMIN_MAIL_TO); empty = every address in Emails
	MailTo []string
	Nets   []netip.Prefix
	// Mail tells every admin about a new admin session; nil = nobody is told
	Mail func(ctx context.Context, to []string, subject, body string) error
	Now  func() time.Time
}

// FromEnv reads PLATFORM_ADMIN_EMAILS, PLATFORM_ADMIN_MAIL_TO and PLATFORM_ADMIN_NETS.
func FromEnv(db *sql.DB) *Gate {
	g := &Gate{DB: db, Emails: map[string]bool{}}
	for _, e := range strings.Split(os.Getenv("PLATFORM_ADMIN_EMAILS"), ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			g.Emails[e] = true
		}
	}
	for _, e := range strings.Split(os.Getenv("PLATFORM_ADMIN_MAIL_TO"), ",") {
		if e = strings.TrimSpace(e); strings.Contains(e, "@") {
			g.MailTo = append(g.MailTo, e)
		}
	}
	for _, n := range strings.Split(os.Getenv("PLATFORM_ADMIN_NETS"), ",") {
		if p, err := netip.ParsePrefix(strings.TrimSpace(n)); err == nil {
			g.Nets = append(g.Nets, p.Masked())
		}
	}
	return g
}

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now().UTC()
	}
	return time.Now().UTC()
}

// Verdict is what the gate decided about one request.
type Verdict int

const (
	Hidden  Verdict = iota // not an admin (or not from an allowed network): 404
	Confirm                // an admin, but not on a fresh passkey sign-in: ask for one
	Open                   // an admin on a fresh passkey sign-in
)

// Check decides one request, and returns who it is when it is an admin.
func (g *Gate) Check(r *http.Request) (Verdict, *auth.Who, time.Time) {
	if g == nil || len(g.Emails) == 0 {
		return Hidden, nil, time.Time{}
	}
	if len(g.Nets) > 0 {
		addr, err := netip.ParseAddr(clientip.Of(r))
		in := false
		for _, p := range g.Nets {
			in = in || (err == nil && p.Contains(addr.Unmap()))
		}
		if !in {
			return Hidden, nil, time.Time{}
		}
	}
	who, err := auth.FromRequest(r.Context(), g.DB, r)
	// only a browser session: API keys, personal keys and AI app tokens never reach admin
	if err != nil || who == nil || len(who.SessionID) == 0 || !g.Emails[strings.ToLower(who.Email)] {
		return Hidden, nil, time.Time{}
	}
	if who.Via != "passkey" {
		return Confirm, who, time.Time{}
	}
	var created string
	g.DB.QueryRowContext(r.Context(), `SELECT created_at FROM sessions WHERE id = ?`, who.SessionID).Scan(&created)
	t, err := time.Parse(time.RFC3339Nano, created)
	if err != nil || g.now().Sub(t) > Fresh {
		return Confirm, who, time.Time{}
	}
	return Open, who, t.Add(Fresh)
}

// Hidden404 is the plain answer to anyone who is not an admin.
func Hidden404(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(404)
	w.Write([]byte(`{"code":"not_found","message":"Not found."}`))
}

// Guard wraps an admin API route: 404 for strangers, 401 passkey_required for an admin who must
// confirm, and the request written to the audit log either way an admin reaches it.
func (g *Gate) Guard(action string, h func(w http.ResponseWriter, r *http.Request, who *auth.Who)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, who, _ := g.Check(r)
		switch v {
		case Hidden:
			Hidden404(w)
			return
		case Confirm:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			w.Write([]byte(`{"code":"passkey_required","message":"Confirm it's you with your passkey to open admin."}`))
			return
		}
		reason := strings.TrimSpace(r.Header.Get("X-Admin-Reason"))
		slog.Info("audit", "action", action, "user_id", who.UserID, "ip", clientip.Of(r), "page", r.URL.Path, "target", r.URL.Query().Get("target"), "reason", reason)
		g.announce(r, who)
		h(w, r, who)
	}
}

// announce emails every admin once per admin sign-in (one passkey session), remembered in the
// database so restarts and refreshes never send it twice
func (g *Gate) announce(r *http.Request, who *auth.Who) {
	res, err := g.DB.ExecContext(r.Context(), `INSERT OR IGNORE INTO staff_sessions (session_id, user_id, at) VALUES (?, ?, ?)`, who.SessionID, who.UserID, g.now().Format(time.RFC3339Nano))
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return // already announced
	}
	slog.Info("audit", "action", "admin_session_started", "user_id", who.UserID, "ip", clientip.Of(r))
	if g.Mail == nil {
		return
	}
	to := g.Recipients()
	body := "Someone signed in to admin as " + who.Email + " at " + g.now().Format("15:04 UTC, 2 Jan 2006") + ", from " + clientip.Of(r) + ".\n\nIf this was you, there is nothing to do.\n\nIf it was not, sign that account out everywhere in Settings, remove its passkeys, and remove it from PLATFORM_ADMIN_EMAILS on the server."
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := g.Mail(ctx, to, "Admin sign-in on Clearlook", body); err != nil {
			slog.Warn("staff: sign-in email", "err", err)
		}
	}()
}

// Mount adds the admin API. AD-1: who you are, and the admin entries of the audit log.
func (g *Gate) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/me", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, who *auth.Who) {
		_, _, until := g.Check(r)
		send(w, map[string]any{"email": who.Email, "fresh_until": until.Format(time.RFC3339), "nets": len(g.Nets) > 0})
	}))
	mux.HandleFunc("GET /api/staff/audit", g.Guard("admin_audit_viewed", func(w http.ResponseWriter, r *http.Request, who *auth.Who) {
		rows, err := g.DB.QueryContext(r.Context(), `SELECT a.at, a.action, coalesce(u.email, ''), a.detail FROM audit_log a LEFT JOIN users u ON u.id = a.user_id
			WHERE a.action LIKE 'admin%' ORDER BY a.id DESC LIMIT 100`)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		defer rows.Close()
		out := []map[string]string{}
		for rows.Next() {
			var at, action, email, detail string
			if rows.Scan(&at, &action, &email, &detail) == nil {
				out = append(out, map[string]string{"at": at, "action": action, "email": email, "detail": detail})
			}
		}
		send(w, map[string]any{"entries": out})
	}))
}

// MountStats adds the reads of the roll-ups (AD-2): daily metrics for up to 400 days, and the minute
// samples for up to 7 days. The admin pages (AD-3 on) build on these.
func (g *Gate) MountStats(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/daily", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, who *auth.Who) {
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		if days <= 0 || days > 400 {
			days = 90
		}
		metrics := strings.Split(r.URL.Query().Get("metrics"), ",")
		from := g.now().AddDate(0, 0, -days+1).Format("2006-01-02")
		out := map[string][]map[string]any{}
		for _, m := range metrics {
			if m = strings.TrimSpace(m); m == "" {
				continue
			}
			rows, err := g.DB.QueryContext(r.Context(), `SELECT date, dimension, value FROM admin_daily WHERE metric = ? AND date >= ? ORDER BY date`, m, from)
			if err != nil {
				continue
			}
			list := []map[string]any{}
			for rows.Next() {
				var d, dim string
				var v float64
				if rows.Scan(&d, &dim, &v) == nil {
					list = append(list, map[string]any{"date": d, "dimension": dim, "value": v})
				}
			}
			rows.Close()
			out[m] = list
		}
		send(w, map[string]any{"from": from, "metrics": out})
	}))
	mux.HandleFunc("GET /api/staff/minute", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, who *auth.Who) {
		hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
		if hours <= 0 || hours > 168 {
			hours = 24
		}
		from := g.now().Add(-time.Duration(hours) * time.Hour).Format(time.RFC3339)
		out := map[string][][2]any{}
		for _, m := range strings.Split(r.URL.Query().Get("metrics"), ",") {
			if m = strings.TrimSpace(m); m == "" {
				continue
			}
			rows, err := g.DB.QueryContext(r.Context(), `SELECT time, value FROM admin_minute WHERE metric = ? AND time >= ? ORDER BY time`, m, from)
			if err != nil {
				continue
			}
			list := [][2]any{}
			for rows.Next() {
				var t string
				var v float64
				if rows.Scan(&t, &v) == nil {
					list = append(list, [2]any{t, v})
				}
			}
			rows.Close()
			out[m] = list
		}
		send(w, map[string]any{"from": from, "metrics": out})
	}))
}

func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// Recipients is who admin emails go to: PLATFORM_ADMIN_MAIL_TO when set, else every admin.
func (g *Gate) Recipients() []string {
	if len(g.MailTo) > 0 {
		return g.MailTo
	}
	var to []string
	for e := range g.Emails {
		to = append(to, e)
	}
	sort.Strings(to)
	return to
}
