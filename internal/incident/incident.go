// Package incident is the set of switches for a bad day (security PRD 9.2 step 2, B14). Each is
// built and tested before it is needed, works from the app (Settings, Server) or from a shell on
// the server (`platform incident …`) when the app itself can't be trusted, and is logged.
//
//	script off    the tracking script becomes an empty file; sites keep loading, nothing runs
//	intake off    page views, replays, heatmaps and errors are refused with 503 (nothing stored)
//	read only     every change through the API is refused; reading and signing in still work
//	sessions      every session ends except the caller's; everyone signs in again
//	AI apps       every AI app connection loses its tokens
//
// Sign-ups have their own switch (shared.setPaused). The switches are rows in instance_state,
// read at most every 5 seconds, so a shell command takes effect without a restart.
package incident

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Switches struct {
	ScriptOff bool `json:"script_off"`
	IntakeOff bool `json:"intake_off"`
	ReadOnly  bool `json:"read_only"`
}

var keys = map[string]string{"script_off": "incident_script_off", "intake_off": "incident_intake_off", "read_only": "incident_read_only"}

type Service struct {
	DB *sql.DB

	mu   sync.Mutex
	at   time.Time
	last Switches
}

// Now reads the switches, at most every 5 seconds.
func (s *Service) Now(ctx context.Context) Switches {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.at) < 5*time.Second {
		return s.last
	}
	var v Switches
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM instance_state WHERE key LIKE 'incident_%'`)
	if err == nil {
		for rows.Next() {
			var k, val string
			rows.Scan(&k, &val)
			on := val == "1"
			switch k {
			case keys["script_off"]:
				v.ScriptOff = on
			case keys["intake_off"]:
				v.IntakeOff = on
			case keys["read_only"]:
				v.ReadOnly = on
			}
		}
		rows.Close()
	}
	s.last, s.at = v, time.Now()
	return v
}

// Set turns one switch on or off. who is written to the log ("app:7", "shell").
func Set(ctx context.Context, db *sql.DB, name string, on bool, who string) error {
	k, ok := keys[name]
	if !ok {
		return errUnknown
	}
	v := "0"
	if on {
		v = "1"
	}
	_, err := db.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		k, v, time.Now().UTC().Format(time.RFC3339Nano))
	slog.Warn("audit", "action", "incident_switch", "switch", name, "on", on, "by", who)
	return err
}

type errString string

func (e errString) Error() string { return string(e) }

const errUnknown = errString("unknown switch: use script_off, intake_off or read_only")

// EndSessions ends every session but keep (the caller's own, or nil for all).
func EndSessions(ctx context.Context, db *sql.DB, keep []byte, who string) (int64, error) {
	res, err := db.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE revoked_at IS NULL AND (? IS NULL OR id <> ?)`, time.Now().UTC().Format(time.RFC3339Nano), keep, keep)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	slog.Warn("audit", "action", "incident_end_sessions", "ended", n, "by", who)
	return n, nil
}

// EndAI drops every AI app token; connections stay listed so people can see what was cut.
func EndAI(ctx context.Context, db *sql.DB, who string) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM mcp_tokens`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	slog.Warn("audit", "action", "incident_end_ai", "tokens", n, "by", who)
	return n, nil
}

// Empty is what the script becomes while it is off: valid JavaScript that does nothing.
const Empty = "/* Clearlook is paused on this site for a moment. Nothing is collected. */\n"

// intake: what arrives from visitors' browsers and servers
func intake(r *http.Request) bool {
	p := r.URL.Path
	if r.Method != http.MethodPost {
		return false
	}
	return p == "/v1/b" || p == "/v1/r" || p == "/v1/h" ||
		(strings.HasPrefix(p, "/api/") && (strings.HasSuffix(p, "/envelope/") || strings.HasSuffix(p, "/store/")))
}

// changes that read-only mode still allows: signing in and out, and turning the switches back off
var stillAllowed = []string{"/api/auth/", "/api/signup/v1/", "/api/instance/incident", "/oauth/token", "/lock"}

// Middleware applies the switches to every request.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := s.Now(r.Context())
		if sw.ScriptOff && strings.HasPrefix(r.URL.Path, "/s/") && strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Write([]byte(Empty))
			return
		}
		// scripts from 0.2.0 ask /v1/c at start; while switched off they stop for the page
		if (sw.ScriptOff || sw.IntakeOff) && r.URL.Path == "/v1/c" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Write([]byte(`{"off":true}`))
			return
		}
		if sw.IntakeOff && intake(r) {
			busy(w, "intake_paused", "Collection is paused on this server for a moment. Nothing was stored.")
			return
		}
		if sw.ReadOnly && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && !intake(r) {
			allowed := false
			for _, p := range stillAllowed {
				if strings.HasPrefix(r.URL.Path, p) {
					allowed = true
					break
				}
			}
			if !allowed {
				busy(w, "read_only", "This server is read-only for a moment while something is checked. Nothing was changed.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func busy(w http.ResponseWriter, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "300")
	w.WriteHeader(http.StatusServiceUnavailable)
	json.NewEncoder(w).Encode(map[string]string{"code": code, "message": msg})
}
