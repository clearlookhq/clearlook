// Package heartbeat counts self-hosted installs (admin spec AD-9).
//
// A self-hosted Clearlook sends one anonymous heartbeat a day: a random install ID made on first
// start (tied to no account), the version and commit, the host type, uptime in days, a few bucketed
// counts (sites, events per day, users, which features are on) and whether setup finished or the step
// it stopped at. No domains, addresses, event data or emails. The first one goes 24 hours after the
// first start, so the owner sees the notice in Server settings before anything is sent.
//
// Off: CLEARLOOK_TELEMETRY=off, DO_NOT_TRACK=1, or the switch in Server settings. The hosted service
// (app.clearlook.dev) never sends; it is the one place that receives, and it keeps no address.
package heartbeat

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
)

const DefaultURL = "https://app.clearlook.dev/v1/heartbeat"

// Beat is everything a heartbeat carries, and nothing else.
type Beat struct {
	Install  string   `json:"install"`
	Version  string   `json:"version"`
	Commit   string   `json:"commit"`
	Host     string   `json:"host"`
	Uptime   int      `json:"uptime_days"`
	Sites    string   `json:"sites"`
	Events   string   `json:"events_per_day"`
	Users    string   `json:"users"`
	Features []string `json:"features"`
	Setup    string   `json:"setup"`
}

// Off says why heartbeats are off, or "" when they are on.
func Off(ctx context.Context, db *sql.DB, hosted bool) string {
	switch {
	case hosted:
		return "hosted"
	case strings.EqualFold(os.Getenv("CLEARLOOK_TELEMETRY"), "off") || os.Getenv("CLEARLOOK_TELEMETRY") == "0" || strings.EqualFold(os.Getenv("CLEARLOOK_TELEMETRY"), "false"):
		return "env"
	case os.Getenv("DO_NOT_TRACK") != "" && os.Getenv("DO_NOT_TRACK") != "0" && !strings.EqualFold(os.Getenv("DO_NOT_TRACK"), "false"):
		return "do_not_track"
	}
	var v string
	if db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'telemetry_off'`).Scan(&v) == nil && v == "1" {
		return "switch"
	}
	return ""
}

// Sender runs on a self-hosted install.
type Sender struct {
	DB      *sql.DB
	Version string
	Hosted  bool
	BaseURL string
	Mail    bool // email is set up
	URL     string
	Started time.Time
	Now     func() time.Time
	Client  *http.Client
}

func (s *Sender) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Sender) state(ctx context.Context, key string) string {
	var v string
	s.DB.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Sender) put(ctx context.Context, key, v string) {
	s.DB.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, v, s.now().Format(time.RFC3339Nano))
}

// InstallID is the random ID made on first start, and when it was made.
func (s *Sender) InstallID(ctx context.Context) (string, time.Time) {
	id, at := s.state(ctx, "install_id"), s.state(ctx, "install_id_at")
	if id == "" {
		b := make([]byte, 16)
		rand.Read(b)
		b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
		h := hex.EncodeToString(b)
		id = h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
		at = s.now().Format(time.RFC3339)
		s.put(ctx, "install_id", id)
		s.put(ctx, "install_id_at", at)
	}
	t, _ := time.Parse(time.RFC3339, at)
	return id, t
}

func bucket(n int64, edges []int64, names []string) string {
	for i, e := range edges {
		if n <= e {
			return names[i]
		}
	}
	return names[len(names)-1]
}

func Sites(n int64) string {
	return bucket(n, []int64{0, 1, 5, 20, 100}, []string{"0", "1", "2-5", "6-20", "21-100", "100+"})
}
func Users(n int64) string {
	return bucket(n, []int64{0, 1, 5, 20, 100}, []string{"0", "1", "2-5", "6-20", "21-100", "100+"})
}
func Events(n int64) string {
	return bucket(n, []int64{0, 999, 9999, 99999, 999999}, []string{"0", "1-1k", "1k-10k", "10k-100k", "100k-1m", "1m+"})
}

// HostType guesses where the install runs from what each host sets.
func HostType() string {
	env := func(k string) bool { return os.Getenv(k) != "" }
	switch {
	case env("RAILWAY_ENVIRONMENT") || env("RAILWAY_PROJECT_ID"):
		return "railway"
	case env("RENDER") || env("RENDER_SERVICE_ID"):
		return "render"
	case env("FLY_APP_NAME"):
		return "fly"
	case env("K_SERVICE"):
		return "cloud-run"
	case env("CLOUDFLARE_DEPLOYMENT_ID") || env("CF_PAGES"):
		return "cloudflare"
	case env("KUBERNETES_SERVICE_HOST"):
		return "kubernetes"
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "docker"
	}
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return "vps"
	}
	return "other"
}

func commit() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, x := range bi.Settings {
			if x.Key == "vcs.revision" && len(x.Value) >= 7 {
				return x.Value[:7]
			}
		}
	}
	return ""
}

// Build gathers today's heartbeat.
func (s *Sender) Build(ctx context.Context) Beat {
	id, _ := s.InstallID(ctx)
	count := func(q string) int64 {
		var n int64
		s.DB.QueryRowContext(ctx, q).Scan(&n)
		return n
	}
	sites := count(`SELECT count(*) FROM projects WHERE json_extract(settings, '$.demo') IS NULL`)
	users := count(`SELECT count(*) FROM users WHERE email_verified_at IS NOT NULL`)
	var events int64
	s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = 'events' AND date = ?`, s.now().AddDate(0, 0, -1).Format("2006-01-02")).Scan(&events)
	ever := count(`SELECT count(*) FROM admin_daily WHERE metric = 'events' AND value > 0`)
	features := []string{}
	for _, f := range []struct{ name, q string }{
		{"errors", `SELECT EXISTS (SELECT 1 FROM issues)`},
		{"uptime", `SELECT EXISTS (SELECT 1 FROM monitors)`},
		{"replays", `SELECT EXISTS (SELECT 1 FROM site_usage WHERE feature = 'replays' AND used > 0)`},
		{"status_pages", `SELECT EXISTS (SELECT 1 FROM status_pages)`},
		{"flags", `SELECT EXISTS (SELECT 1 FROM flags)`},
		{"experiments", `SELECT EXISTS (SELECT 1 FROM experiments)`},
		{"links", `SELECT EXISTS (SELECT 1 FROM links)`},
		{"backups", `SELECT EXISTS (SELECT 1 FROM instance_state WHERE key = 'backup_last')`},
	} {
		if count(f.q) > 0 {
			features = append(features, f.name)
		}
	}
	setup := "ok"
	switch {
	case users == 0:
		setup = "no_owner"
	case !strings.HasPrefix(s.BaseURL, "https://"):
		setup = "no_https"
	case sites == 0:
		setup = "no_site"
	case ever == 0:
		setup = "no_events"
	case !s.Mail:
		setup = "no_email"
	}
	return Beat{Install: id, Version: s.Version, Commit: commit(), Host: HostType(), Uptime: int(s.now().Sub(s.Started).Hours() / 24),
		Sites: Sites(sites), Events: Events(events), Users: Users(users), Features: features, Setup: setup}
}

// Tick sends today's heartbeat when it is due; it returns whether one went.
func (s *Sender) Tick(ctx context.Context) bool {
	if Off(ctx, s.DB, s.Hosted) != "" {
		return false
	}
	_, made := s.InstallID(ctx)
	now := s.now()
	if now.Sub(made) < 24*time.Hour || s.state(ctx, "heartbeat_last") == now.Format("2006-01-02") {
		return false
	}
	body, _ := json.Marshal(s.Build(ctx))
	url := s.URL
	if url == "" {
		url = DefaultURL
	}
	c := s.Client
	if c == nil {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		slog.Debug("heartbeat", "err", err)
		return false
	}
	resp.Body.Close()
	s.put(ctx, "heartbeat_last", now.Format("2006-01-02"))
	return true
}

func (s *Sender) Run(ctx context.Context) {
	if why := Off(ctx, s.DB, s.Hosted); why == "" {
		slog.Info("heartbeat: once a day this install sends an anonymous count (version, host type, rough size) to Clearlook. Turn it off with CLEARLOOK_TELEMETRY=off or in Server settings. Every field: https://docs.clearlook.dev/telemetry")
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

/* ── receiving (the hosted service only) ── */

var (
	uuidRe  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	shortRe = regexp.MustCompile(`^[0-9A-Za-z._+-]{0,40}$`)
	known   = map[string]bool{"railway": true, "render": true, "fly": true, "cloud-run": true, "cloudflare": true, "kubernetes": true, "docker": true, "vps": true, "other": true}
	setups  = map[string]bool{"ok": true, "no_owner": true, "no_https": true, "no_site": true, "no_events": true, "no_email": true}
	feats   = map[string]bool{"errors": true, "uptime": true, "replays": true, "status_pages": true, "flags": true, "experiments": true, "links": true, "backups": true}
	sizes   = map[string]bool{"0": true, "1": true, "2-5": true, "6-20": true, "21-100": true, "100+": true}
	volumes = map[string]bool{"0": true, "1-1k": true, "1k-10k": true, "10k-100k": true, "100k-1m": true, "1m+": true}
)

// Valid checks a heartbeat holds only what the docs list, in the shapes they list.
func (b *Beat) Valid() bool {
	if !uuidRe.MatchString(b.Install) || !shortRe.MatchString(b.Version) || !shortRe.MatchString(b.Commit) || !known[b.Host] ||
		!sizes[b.Sites] || !sizes[b.Users] || !volumes[b.Events] || !setups[b.Setup] || b.Uptime < 0 || b.Uptime > 100000 || len(b.Features) > len(feats) {
		return false
	}
	for _, f := range b.Features {
		if !feats[f] {
			return false
		}
	}
	return true
}

// Receive stores one heartbeat per install per day. The sender's address is never read or kept.
func Receive(db *sql.DB, now func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b Beat
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&b) != nil || !b.Valid() {
			w.WriteHeader(400)
			return
		}
		t := now().UTC()
		var today int
		db.QueryRowContext(r.Context(), `SELECT count(*) FROM install_heartbeats WHERE date = ?`, t.Format("2006-01-02")).Scan(&today)
		if today > 50000 { // a flood: stop counting for today rather than fill the disk
			w.WriteHeader(204)
			return
		}
		f, _ := json.Marshal(b.Features)
		db.ExecContext(r.Context(), `INSERT INTO install_heartbeats (install_id, date, version, commit_sha, host, uptime_days, sites, events_per_day, users, features, setup)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (install_id, date) DO UPDATE SET version = excluded.version, commit_sha = excluded.commit_sha, host = excluded.host, uptime_days = excluded.uptime_days,
			sites = excluded.sites, events_per_day = excluded.events_per_day, users = excluded.users, features = excluded.features, setup = excluded.setup`,
			b.Install, t.Format("2006-01-02"), b.Version, b.Commit, b.Host, b.Uptime, b.Sites, b.Events, b.Users, string(f), b.Setup)
		w.WriteHeader(204)
	}
}
