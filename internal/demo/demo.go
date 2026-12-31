// Package demo makes a sample project: "Demo", a made-up product called Tandem, with ten weeks of
// visitors, sign-ups, people and companies, errors, heatmaps and session recordings. Everything is
// sent through the real ingest endpoints in-process (capture, replay, heatmaps, error capture), so
// what you see is what a connected site would produce. Countries and past times reach the
// handlers through package trusted, which nothing outside this process can set.
//
//	POST /api/orgs/{oid}/demo   owner or admin: make it (once per organisation) and start filling
//	GET  /api/orgs/{oid}/demo   {project_id, status: none | filling | ready}
package demo

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/calm"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/trusted"
)

const Site = "https://tandem.example"

type Service struct {
	// Off: no sample projects are made, resumed or topped up (the hosted server, since 2026-12-08:
	// each one cost the small machine minutes of work, then more every half hour)
	Off     bool
	DB      *sql.DB      // SQLite meta
	Handler http.Handler // the mux with the ingest routes
	Outer   http.Handler // the whole app, short links included (set once it is built)
	Events  any          // the event store, for a week of uptime checks
	BaseURL string       // this install's address: the sample watches it
	// Clean makes a calm sample for product pictures (press images, docs): no planted problems,
	// no launch spike, releases named by short commit SHA, two goals and a funnel. Off by default;
	// the press script turns it on with PLATFORM_SAMPLE_CLEAN=1.
	Clean bool
	Who   func(*http.Request) *auth.Who

	mu      sync.Mutex
	running map[int64]bool   // project → filling now
	keys    map[int64]string // project → this process's write key for top-ups
}

func (s *Service) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/orgs/{oid}/demo", person(s.status))
	mux.HandleFunc("POST /api/orgs/{oid}/demo", person(s.make))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Service) find(ctx context.Context, oid int64) (pid int64, status string) {
	s.DB.QueryRowContext(ctx, `SELECT id, coalesce(json_extract(settings, '$.demo.status'), '') FROM projects
		WHERE organisation_id = ? AND json_extract(settings, '$.demo') IS NOT NULL ORDER BY id LIMIT 1`, oid).Scan(&pid, &status)
	if pid != 0 && status == "filling" {
		s.mu.Lock()
		if !s.running[pid] {
			status = "ready" // resumed at start-up; this only shows if that failed
		}
		s.mu.Unlock()
	}
	return
}

func (s *Service) status(w http.ResponseWriter, r *http.Request) {
	var oid int64
	fmt.Sscan(r.PathValue("oid"), &oid)
	if auth.OrgRole(r.Context(), s.DB, s.Who(r), oid) == "" {
		send(w, 404, map[string]string{"code": "not_found", "message": "No such organisation."})
		return
	}
	pid, st := s.find(r.Context(), oid)
	if pid == 0 {
		st = "none"
	} else if st == "ready" {
		s.mu.Lock()
		if s.running[pid] {
			st = "finishing" // the data is in; its dashboard, monitor and links are being made
		}
		s.mu.Unlock()
	}
	send(w, 200, map[string]any{"project_id": pid, "status": st})
}

func (s *Service) make(w http.ResponseWriter, r *http.Request) {
	if s.Off {
		send(w, 404, map[string]string{"code": "sample_off", "message": "Sample data is turned off on this server."})
		return
	}
	var oid int64
	fmt.Sscan(r.PathValue("oid"), &oid)
	who := s.Who(r)
	if role := auth.OrgRole(r.Context(), s.DB, who, oid); role != "owner" && role != "admin" {
		send(w, 403, map[string]string{"code": "forbidden", "message": "Only an owner or admin can add the sample project."})
		return
	}
	if pid, st := s.find(r.Context(), oid); pid != 0 {
		// a ready sample whose dashboard, monitor or links were never made (the asker left before
		// they could be): make them now, as this person
		var done int
		s.DB.QueryRowContext(r.Context(), `SELECT coalesce(json_extract(settings, '$.demo.extras'), 0) FROM projects WHERE id = ?`, pid).Scan(&done)
		if st == "ready" && done == 0 && s.claim(pid) {
			uid := who.UserID
			go func() {
				defer s.release(pid)
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				cookie, done := s.asPerson(ctx, uid)
				defer done()
				if s.extras(ctx, pid, cookie, time.Now()) {
					s.DB.ExecContext(context.Background(), `UPDATE projects SET settings = json_set(settings, '$.demo.extras', json('true')) WHERE id = ?`, pid)
				}
			}()
			send(w, 202, map[string]any{"project_id": pid, "status": "finishing"})
			return
		}
		send(w, 200, map[string]any{"project_id": pid, "status": st})
		return
	}
	pid, key, err := s.create(r.Context(), oid, who.UserID)
	if err != nil {
		slog.Error("demo: create", "err", err)
		send(w, 500, map[string]string{"code": "internal", "message": "The sample project could not be made."})
		return
	}
	s.start(pid, key, who.UserID)
	send(w, 201, map[string]any{"project_id": pid, "status": "filling"})
}

// start fills the project in the background; the status turns "ready" when it is done.
// uid is the person who asked (0 for a fill resumed after a restart: nobody to act as, so the
// dashboard, monitor and links wait until someone opens the sample again)
func (s *Service) start(pid int64, key string, uid int64) {
	s.mu.Lock()
	if s.running == nil {
		s.running = map[int64]bool{}
	}
	if s.running[pid] {
		s.mu.Unlock()
		return
	}
	s.running[pid] = true
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
		defer cancel()
		start := time.Now()
		slog.Info("demo: filling", "project", pid)
		now := time.Now()
		fillWith := Fill
		if s.Clean {
			fillWith = FillClean
			// maps first: errors are made readable as they arrive, never after
			cookie, done := s.asPerson(ctx, uid)
			if err := s.uploadMaps(ctx, pid, cookie, now); err != nil {
				slog.Warn("demo: source maps", "err", err)
			}
			done()
		}
		n, err := fillWith(ctx, s.Handler, pid, key, now)
		s.plantReleases(ctx, pid, now)
		if err != nil {
			slog.Error("demo: fill", "project", pid, "err", err)
		}
		// as the person, through a sign-in made for this and revoked after: theirs may have ended
		// in the minutes the fill took (signed out, or signed in again elsewhere)
		cookie, done := s.asPerson(ctx, uid)
		if s.extras(ctx, pid, cookie, now) {
			s.DB.ExecContext(context.Background(), `UPDATE projects SET settings = json_set(settings, '$.demo.extras', json('true')) WHERE id = ?`, pid)
		}
		done()
		slog.Info("demo: filled", "project", pid, "requests", n, "took", time.Since(start).Round(time.Second))
		if err == nil {
			s.DB.ExecContext(context.Background(), `UPDATE projects SET settings = json_set(settings, '$.demo.status', 'ready', '$.demo.filled_to', ?, '$.demo.returns', 1) WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), pid)
			if s.Clean { // top-ups keep the calm sample's releases, dated from now
				s.DB.ExecContext(context.Background(), `UPDATE projects SET settings = json_set(settings, '$.demo.clean_at', ?) WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), pid)
			}
			s.mu.Lock()
			if s.keys == nil {
				s.keys = map[int64]string{}
			}
			s.keys[pid] = key
			s.mu.Unlock()
		}
		s.mu.Lock()
		delete(s.running, pid)
		s.mu.Unlock()
	}()
}

// asPerson makes a short sign-in for the person, for the server's own calls on their behalf (the
// sample's dashboard, monitor, links and source maps go through the same APIs and rules as the
// app). It carries the second step only if the person's own latest sign-in did, lasts 15 minutes
// at most, and the returned done revokes it. No person (uid 0): no cookie, and the calls are skipped.
func (s *Service) asPerson(ctx context.Context, uid int64) (cookie string, done func()) {
	if uid == 0 {
		return "", func() {}
	}
	var mfa int
	s.DB.QueryRowContext(ctx, `SELECT coalesce(max(mfa), 0) FROM sessions WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?`, uid, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&mfa)
	tok := auth.Token(32)
	at := time.Now().UTC()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (id, user_id, ip, user_agent, method, last_seen_at, expires_at, mfa) VALUES (?, ?, '', 'Clearlook sample data', 'sample', ?, ?, ?)`,
		auth.Sha(tok), uid, at.Format(time.RFC3339Nano), at.Add(15*time.Minute).Format(time.RFC3339Nano), mfa); err != nil {
		slog.Warn("demo: sign-in for the sample", "err", err)
		return "", func() {}
	}
	return auth.Cookie + "=" + tok, func() {
		s.DB.ExecContext(context.Background(), `UPDATE sessions SET revoked_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339Nano), auth.Sha(tok))
	}
}

// QueueDepth reports how many batches wait to be stored (the server sets it); the sample sends its
// next batch only when at most 16 are waiting
var QueueDepth func() int

// Filling says the server is making this sample now: its batches are the server's own work
func (s *Service) Filling(pid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[pid]
}

func (s *Service) claim(pid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		s.running = map[int64]bool{}
	}
	if s.running[pid] {
		return false
	}
	s.running[pid] = true
	return true
}

func (s *Service) release(pid int64) {
	s.mu.Lock()
	delete(s.running, pid)
	s.mu.Unlock()
}

// Resume finishes sample projects a restart cut short. Fill is deterministic per project, so the
// events sent again carry the same ids and ingest drops the copies; it needs a fresh write key
// because only the old one's hash is kept.
func (s *Service) Resume(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, organisation_id FROM projects WHERE json_extract(settings, '$.demo.status') = 'filling'`)
	if err != nil {
		return
	}
	type p struct{ id, org int64 }
	var todo []p
	for rows.Next() {
		var x p
		rows.Scan(&x.id, &x.org)
		todo = append(todo, x)
	}
	rows.Close()
	for _, x := range todo {
		s.mu.Lock()
		busy := s.running[x.id]
		s.mu.Unlock()
		if busy {
			continue // made a moment ago and filling already
		}
		key := auth.NewWriteKey()
		s.DB.ExecContext(ctx, `UPDATE api_keys SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE project_id = ? AND name = 'Sample data' AND revoked_at IS NULL`, x.id)
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, name) VALUES (?, ?, 'write', ?, ?, 'Sample data')`, x.id, x.org, key[:12], auth.Sha(key)); err != nil {
			slog.Error("demo: resume key", "project", x.id, "err", err)
			continue
		}
		s.start(x.id, key, 0)
	}
}

func (s *Service) create(ctx context.Context, oid, uid int64) (int64, string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	tz := "UTC"
	tx.QueryRowContext(ctx, `SELECT timezone FROM projects WHERE organisation_id = ? ORDER BY id LIMIT 1`, oid).Scan(&tz)
	settings := fmt.Sprintf(`{"demo":{"status":"filling"},"site_url":%q,"replay":{"enabled":true,"sample_rate":1,"min_duration_ms":0,"retention_days":90,"url_block_list":[],"url_triggers":[],"heatmaps":true}}`, Site)
	res, err := tx.ExecContext(ctx, `INSERT INTO projects (id, organisation_id, name, timezone, tracking_mode_default, settings) VALUES (`+store.NextSite+`, ?, 'Demo', ?, 'identified', ?)`, oid, tz, settings)
	if err != nil {
		return 0, "", err
	}
	pid, _ := res.LastInsertId()
	for _, env := range []string{"production", "staging", "development"} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO environments (project_id, name) VALUES (?, ?)`, pid, env); err != nil {
			return 0, "", err
		}
	}
	key := auth.NewWriteKey()
	var by any
	if uid != 0 {
		by = uid
	}
	// a goal, so conversion, funnels and the skills have something to measure
	if _, err := tx.ExecContext(ctx, `INSERT INTO web_goals (id, project_id, name, kind, match, created_by) VALUES (?, ?, 'Sign up', 'event', 'signed_up', ?)`,
		fmt.Sprintf("gol_demo%d", pid), pid, by); err != nil {
		return 0, "", err
	}
	if s.Clean {
		up := fmt.Sprintf("gol_demo%d_up", pid)
		if _, err := tx.ExecContext(ctx, `INSERT INTO web_goals (id, project_id, name, kind, match, created_by) VALUES (?, ?, 'Upgraded', 'event', 'plan_upgraded', ?)`, up, pid, by); err != nil {
			return 0, "", err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO web_funnels (id, project_id, name, goal_ids, created_by) VALUES (?, ?, 'Sign up to paid', ?, ?)`,
			fmt.Sprintf("fun_demo%d", pid), pid, fmt.Sprintf(`["gol_demo%d","%s"]`, pid, up), by); err != nil {
			return 0, "", err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, created_by, name) VALUES (?, ?, 'write', ?, ?, ?, 'Sample data')`,
		pid, oid, key[:12], auth.Sha(key), by); err != nil {
		return 0, "", err
	}
	return pid, key, tx.Commit()
}

/* ── the made-up world ─────────────────────────────────── */

type agent struct {
	ua     string
	w, h   int
	mobile bool
	weight int
	name   string // for error contexts
	os     string
}

var agents = []agent{
	{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", 1440, 900, false, 26, "Chrome", "macOS"},
	{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", 1536, 864, false, 14, "Chrome", "Windows"},
	{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15", 1440, 900, false, 12, "Safari", "macOS"},
	{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", 390, 844, true, 20, "Mobile Safari", "iOS"},
	{"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36", 412, 915, true, 10, "Mobile Chrome", "Android"},
	{"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0", 1920, 1080, false, 6, "Firefox", "Windows"},
	{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0", 1536, 864, false, 6, "Edge", "Windows"},
	{"Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", 1024, 1366, false, 6, "Mobile Safari", "iPadOS"},
	// links opened inside apps: their in-app browsers
	{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Instagram 357.0.0.25.101 (iPhone15,2; iOS 18_1; en_US; en; scale=3.00; 1179x2556; 0)", 390, 844, true, 6, "Instagram app", "iOS"},
	{"Mozilla/5.0 (Linux; Android 14; SM-S918B Build/UP1A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.0.0 Mobile Safari/537.36 [FB_IAB/FB4A;FBAV/490.0.0.50.100;]", 412, 915, true, 3, "Facebook app", "Android"},
	{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Twitter for iPhone/10.70", 390, 844, true, 3, "X app", "iOS"},
}

type country struct {
	cc     string
	weight int
	tz     int // hours from UTC, roughly
}

var countries = []country{
	{"US", 30, -6}, {"GB", 10, 0}, {"NG", 9, 1}, {"DE", 8, 1}, {"IN", 8, 5}, {"CA", 6, -5}, {"FR", 5, 1}, {"BR", 5, -3},
	{"NL", 4, 1}, {"AU", 4, 10}, {"KE", 3, 3}, {"JP", 3, 9}, {"ES", 3, 1}, {"SE", 2, 1}, {"GH", 2, 0}, {"ZA", 2, 2},
}

type source struct {
	ref, query string
	landing    []string
	weight     int
}

var sources = []source{
	{"https://www.google.com/", "", []string{"/", "/blog/how-we-plan-sprints", "/blog/remote-standups-that-work", "/pricing", "/features/timeline"}, 34},
	{"", "", []string{"/", "/", "/login", "/pricing"}, 22},
	{"https://t.co/", "", []string{"/", "/blog/tandem-1-5"}, 7},
	{"https://www.linkedin.com/", "", []string{"/", "/blog/remote-standups-that-work", "/customers"}, 6},
	{"https://news.ycombinator.com/", "", []string{"/", "/blog/how-we-plan-sprints"}, 5},
	{"https://github.com/", "", []string{"/docs", "/docs/getting-started"}, 4},
	{"https://chatgpt.com/", "", []string{"/", "/pricing", "/features"}, 3},
	{"https://www.bing.com/", "", []string{"/", "/pricing"}, 3},
	{"https://duckduckgo.com/", "", []string{"/"}, 2},
	{"", "?utm_source=newsletter&utm_medium=email&utm_campaign=november-update", []string{"/blog/tandem-1-5"}, 5},
	{"https://www.google.com/", "?utm_source=google&utm_medium=cpc&utm_campaign=brand", []string{"/", "/pricing"}, 4},
}

var producthunt = source{"https://www.producthunt.com/", "?ref=producthunt", []string{"/"}, 0}

var titles = map[string]string{
	"/": "Tandem: plan work together", "/features": "Features | Tandem", "/features/timeline": "Timeline | Tandem",
	"/features/automations": "Automations | Tandem", "/pricing": "Pricing | Tandem", "/customers": "Customers | Tandem",
	"/blog": "Blog | Tandem", "/blog/how-we-plan-sprints": "How we plan sprints | Tandem", "/blog/remote-standups-that-work": "Remote standups that work | Tandem",
	"/blog/tandem-1-5": "Tandem 1.5 | Tandem", "/changelog": "Changelog | Tandem", "/docs": "Docs | Tandem", "/docs/getting-started": "Getting started | Tandem",
	"/about": "About | Tandem", "/signup": "Create your account | Tandem", "/login": "Sign in | Tandem",
	"/onboarding": "Welcome | Tandem", "/app": "Home | Tandem", "/app/projects": "Projects | Tandem", "/app/projects/website-relaunch": "Website relaunch | Tandem",
	"/app/projects/q1-roadmap": "Q1 roadmap | Tandem", "/app/inbox": "Inbox | Tandem", "/app/settings": "Settings | Tandem", "/app/settings/billing": "Billing | Tandem",
}

// where people go next from a page
var next = map[string][]string{
	"/":                               {"/pricing", "/pricing", "/features", "/signup", "/signup", "/customers", "/blog", "/features/timeline"},
	"/features":                       {"/features/timeline", "/features/automations", "/pricing", "/signup"},
	"/features/timeline":              {"/features/automations", "/pricing", "/signup"},
	"/features/automations":           {"/pricing", "/signup", "/docs"},
	"/pricing":                        {"/signup", "/signup", "/signup", "/customers", "/features", "/"},
	"/customers":                      {"/pricing", "/signup", "/"},
	"/blog":                           {"/blog/how-we-plan-sprints", "/blog/remote-standups-that-work", "/blog/tandem-1-5"},
	"/blog/how-we-plan-sprints":       {"/", "/pricing", "/blog", "/signup"},
	"/blog/remote-standups-that-work": {"/", "/blog", "/features"},
	"/blog/tandem-1-5":                {"/changelog", "/features/automations", "/login", "/pricing"},
	"/changelog":                      {"/", "/login"},
	"/docs":                           {"/docs/getting-started", "/signup", "/"},
	"/docs/getting-started":           {"/signup", "/docs"},
	"/about":                          {"/", "/customers"},
	"/login":                          {"/app"},
}

var appPages = []string{"/app", "/app/projects", "/app/projects/website-relaunch", "/app/projects/q1-roadmap", "/app/inbox", "/app/projects", "/app/settings"}

var firstNames = []string{"Ada", "Tunde", "Maya", "Liam", "Chioma", "Noah", "Sofia", "Kwame", "Hannah", "Arjun", "Elena", "Yuki", "Grace", "Omar", "Lucas", "Amara", "Ines", "Felix", "Zara", "Daniel", "Priya", "Jonas", "Leah", "Mateo", "Nia", "Oscar", "Freya", "Kofi", "Aisha", "Ben"}
var lastNames = []string{"Okafor", "Bello", "Chen", "Walsh", "Eze", "Fischer", "Rossi", "Mensah", "Becker", "Patel", "Garcia", "Tanaka", "Adeyemi", "Haddad", "Silva", "Nwosu", "Moreau", "Larsen", "Khan", "Novak", "Iyer", "Berg", "Cohen", "Diaz", "Owusu", "Smith", "Dubois", "Kim", "Lindqvist", "Hughes"}

type company struct {
	id, name, industry string
	employees          int
}

var companies = []company{
	{"northwind", "Northwind", "Retail", 240}, {"lumen", "Lumen Labs", "Software", 85}, {"brightpath", "Brightpath", "Education", 40},
	{"kola", "Kola Health", "Healthcare", 310}, {"orbit", "Orbit Freight", "Logistics", 520}, {"pixelfox", "Pixelfox", "Agency", 18},
	{"meridian", "Meridian Bank", "Finance", 1200}, {"sable", "Sable Studio", "Design", 12}, {"tinycart", "Tinycart", "E-commerce", 34},
	{"greenleaf", "Greenleaf Energy", "Energy", 410}, {"hivemind", "Hivemind", "Software", 60}, {"atlas", "Atlas Travel", "Travel", 150},
	{"quill", "Quill Media", "Media", 75}, {"zenith", "Zenith Robotics", "Hardware", 230}, {"paperplane", "Paperplane", "Software", 22},
	{"coral", "Coral Insurance", "Insurance", 640}, {"fable", "Fable Games", "Games", 95}, {"terra", "Terra Foods", "Food", 380},
}

/* ── the run ───────────────────────────────────────────── */

type user struct {
	id, name, email string
	co              company
	plan            string
	since           time.Time
}

type gen struct {
	r     *rand.Rand
	h     http.Handler
	pid   int64
	key   string
	now   time.Time
	from  time.Time // a top-up only makes visitors who arrive after this
	sent  int
	users []*user
	// sessions picked for a recording, and their pages
	recs   []*recSession
	taken  map[string]bool
	warned bool
	// planted problems (AI agents PRD 2.7): only in a fresh fill, anchored to when it was made,
	// so the skills have known causes to find
	plant     bool
	clean     bool      // the calm sample (Service.Clean)
	anchor    time.Time // when the calm sample was made: its releases are dated from it
	extraRecs int       // recordings past the usual 60, of release errors (calm sample)
	release2  time.Time // tandem-web@1.6.0: breaks sign-up on Safari
	campaign  time.Time // the paid brand campaign ends
	bots      time.Time // a burst of bots the filter doesn't know
}

// Planted describes the problems a fresh sample holds, for the skill evaluations.
type Planted struct {
	Release, CampaignEnd, BotSpike time.Time
}

// PlantedFor gives the planted problems of a sample filled at now.
func PlantedFor(now time.Time) Planted {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return Planted{Release: day.AddDate(0, 0, -2).Add(14 * time.Hour), CampaignEnd: day.AddDate(0, 0, -4), BotSpike: day.AddDate(0, 0, -3).Add(3 * time.Hour)}
}

type visit struct {
	at   time.Time
	path string
}

type recSession struct {
	sid   string
	ag    agent
	cc    string
	ip    string
	pages []visit
	err   *issue // the error that happened in it, if any
	errAt time.Time
}

// Fill sends ten weeks of a made-up product's data to h for project pid, ending at now.
func Fill(ctx context.Context, h http.Handler, pid int64, key string, now time.Time) (int, error) {
	return fill(ctx, h, pid, key, now, false)
}

// FillClean is Fill without the planted problems or the launch day (Service.Clean).
func FillClean(ctx context.Context, h http.Handler, pid int64, key string, now time.Time) (int, error) {
	return fill(ctx, h, pid, key, now, true)
}

func fill(ctx context.Context, h http.Handler, pid int64, key string, now time.Time, clean bool) (int, error) {
	g := &gen{r: rand.New(rand.NewPCG(uint64(pid), 32016)), h: h, pid: pid, key: key, now: now, taken: map[string]bool{}, clean: clean, anchor: now}
	pl := PlantedFor(now)
	g.plant, g.release2, g.campaign, g.bots = !clean, pl.Release, pl.CampaignEnd, pl.BotSpike
	const days = 70
	launch := now.AddDate(0, 0, -12) // a Product Hunt day
	release := now.AddDate(0, 0, -6) // 1.5.0 ships, and brings a bug with it
	if clean {
		launch = time.Time{}
		release = cleanReleases(now)[3].at
	}
	for d := days; d >= 0; d-- {
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -d)
		n := 58 + float64(days-d)*1.6
		if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
			n *= 0.55
		}
		ph := day.Year() == launch.Year() && day.YearDay() == launch.YearDay()
		if ph {
			n *= 3.2
		}
		n *= 0.85 + g.r.Float64()*0.3
		for i := 0; i < int(n); i++ {
			if err := ctx.Err(); err != nil {
				return g.sent, err
			}
			src := g.pickSource()
			if ph && g.r.Float64() < 0.65 {
				src = producthunt
			}
			if err := g.visitor(ctx, day, src, release); err != nil {
				return g.sent, err
			}
		}
	}
	if err := g.botSpike(ctx); err != nil {
		return g.sent, err
	}
	if err := g.recordings(ctx); err != nil {
		return g.sent, err
	}
	return g.sent, nil
}

// botSpike: 300 one-page visits in one hour from one network, on a browser string no bot list
// knows, so they count as people (planted for the skills to find).
func (g *gen) botSpike(ctx context.Context) error {
	if !g.plant || g.bots.After(g.now) {
		return nil
	}
	ag := agent{ua: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.6099.0 Safari/537.36", w: 1280, h: 720, name: "Chrome", os: "Linux"}
	for i := 0; i < 300; i++ {
		t := g.bots.Add(time.Duration(g.r.IntN(3600)) * time.Second)
		device := uuid7(g.r, t.UnixMilli())
		sid := uuid7(g.r, t.UnixMilli())
		ev := g.event("$pageview", t, device, sid, nil, map[string]any{"$current_url": Site + "/pricing", "$pathname": "/pricing", "$referrer": "", "$title": titles["/pricing"], "$viewport_width": ag.w, "$viewport_height": ag.h})
		ip := fmt.Sprintf("103.21.%d.%d", 40+g.r.IntN(4), 1+g.r.IntN(254))
		if err := g.capture(ctx, []map[string]any{ev}, ag, "SG", ip); err != nil {
			return err
		}
	}
	return nil
}

func (g *gen) pickSource() source {
	t := 0
	for _, s := range sources {
		t += s.weight
	}
	n := g.r.IntN(t)
	for _, s := range sources {
		if n -= s.weight; n < 0 {
			return s
		}
	}
	return sources[0]
}

func (g *gen) pickAgent() agent {
	// draw against the real total, so agents added later (in-app browsers) are reachable
	total := 0
	for _, a := range agents {
		total += a.weight
	}
	n := g.r.IntN(total)
	for _, a := range agents {
		if n -= a.weight; n < 0 {
			return a
		}
	}
	return agents[0]
}

func (g *gen) pickCountry() country {
	n := g.r.IntN(102)
	for _, c := range countries {
		if n -= c.weight; n < 0 {
			return c
		}
	}
	return countries[0]
}

func newRand(seed int64) *rand.Rand { return rand.New(rand.NewPCG(uint64(seed), 7)) }

func pick[T any](r *rand.Rand, xs []T) T { return xs[r.IntN(len(xs))] }

// a visitor: one to four sessions over the following days; some sign up and come back to the app
func (g *gen) visitor(ctx context.Context, day time.Time, src source, release time.Time) error {
	if g.plant && strings.Contains(src.query, "utm_campaign=brand") && !day.Before(g.campaign) {
		return nil // the paid campaign ended (planted)
	}
	ag, co := g.pickAgent(), g.pickCountry()
	device := uuid7(g.r, day.UnixMilli())
	ip := fmt.Sprintf("%d.%d.%d.%d", 23+g.r.IntN(180), g.r.IntN(255), g.r.IntN(255), 1+g.r.IntN(254))
	// local office hours, mostly
	hour := 8 + int(math.Abs(g.r.NormFloat64()*3.2)) + g.r.IntN(4) - co.tz
	at := day.Add(time.Duration(hour)*time.Hour + time.Duration(g.r.IntN(3600))*time.Second)
	if at.After(g.now) {
		if g.clean {
			return nil // later today: a calm sample doesn't crowd them into the last hour
		}
		at = g.now.Add(-time.Duration(1+g.r.IntN(3600)) * time.Second)
	}
	if at.Before(g.from) {
		return nil
	}
	var evs []map[string]any
	var u *user
	sessions := 1
	if g.r.Float64() < 0.28 {
		sessions += 1 + g.r.IntN(3)
	}
	for s := 0; s < sessions && at.Before(g.now); s++ {
		sid := uuid7(g.r, at.UnixMilli())
		rec := &recSession{sid: sid, ag: ag, cc: co.cc, ip: ip}
		var path, ref string
		if s == 0 {
			path, ref = pick(g.r, src.landing), src.ref
		} else if u != nil {
			path = "/login"
		} else {
			path = pick(g.r, []string{"/", "/pricing", "/blog"})
		}
		query := ""
		if s == 0 {
			query = src.query
		}
		pages := 1 + int(g.r.ExpFloat64()*2.2)
		if pages > 9 {
			pages = 9
		}
		t := at
		inApp := false
		for p := 0; p < pages || (inApp && p < pages+3); p++ {
			if t.After(g.now) {
				break
			}
			ev := g.event("$pageview", t, device, sid, u, map[string]any{"$current_url": Site + path + query, "$pathname": path, "$referrer": ref, "$title": titles[path],
				"$viewport_width": ag.w, "$viewport_height": ag.h})
			evs = append(evs, ev)
			rec.pages = append(rec.pages, visit{t, path})
			ref, query = Site+path, ""
			dwell := time.Duration(8+g.r.IntN(70)) * time.Second
			// what happens on the page
			switch {
			case path == "/" && g.r.Float64() < 0.3:
				evs = append(evs, g.event("cta_clicked", t.Add(dwell/2), device, sid, u, map[string]any{"location": pick(g.r, []string{"hero", "hero", "nav", "footer"})}))
			case path == "/pricing" && g.r.Float64() < 0.35:
				evs = append(evs, g.event("pricing_period_changed", t.Add(dwell/3), device, sid, u, map[string]any{"period": pick(g.r, []string{"yearly", "monthly"})}))
			case g.plant && path == "/signup" && u == nil && strings.Contains(ag.name, "Safari") && t.After(g.release2):
				// 1.6.0 broke the sign-up form on Safari (planted): most hit the error and leave
				g.sendError(ctx, signupBug, t.Add(dwell/2), sid, &user{}, ag, co.cc, ip, path)
				if rec.err == nil {
					rec.err, rec.errAt = signupBug, t.Add(dwell/2)
				}
				if g.r.Float64() < 0.04 {
					u = g.signup(t.Add(dwell), &evs, device, sid, co)
					inApp = true
					t = t.Add(dwell + 4*time.Second)
					path = "/onboarding"
					continue
				}
			case path == "/signup" && u == nil && g.r.Float64() < 0.48:
				u = g.signup(t.Add(dwell), &evs, device, sid, co)
				inApp = true
				t = t.Add(dwell + 4*time.Second)
				path = "/onboarding"
				continue
			case path == "/onboarding" && u != nil:
				if g.r.Float64() < 0.74 {
					evs = append(evs, g.event("onboarding_completed", t.Add(dwell), device, sid, u, map[string]any{"steps": 3, "team_size": pick(g.r, []string{"1", "2-5", "6-20", "21-100"})}))
					path = "/app"
				} else {
					path = "/app"
				}
				t = t.Add(dwell)
				continue
			case path == "/login" && u != nil:
				inApp = true
				t = t.Add(12 * time.Second)
				path = "/app"
				continue
			}
			if inApp && u != nil {
				g.appActions(t, dwell, &evs, device, sid, u)
				if strings.HasPrefix(path, "/app") && g.r.Float64() < 0.06 {
					iss := g.pickIssue(t, release, ag)
					g.sendError(ctx, iss, t.Add(dwell/2), sid, u, ag, co.cc, ip, path)
					if rec.err == nil {
						rec.err, rec.errAt = iss, t.Add(dwell/2)
					}
				}
				path = pick(g.r, appPages)
			} else if nx, ok := next[path]; ok && p < pages-1 {
				path = pick(g.r, nx)
			} else if p < pages-1 {
				path = "/"
			}
			// heatmap clicks from a share of marketing pages
			if hp := rec.pages[len(rec.pages)-1].path; heatPage(hp) && g.r.Float64() < 0.45 {
				g.heat(ctx, hp, ag, t)
			}
			t = t.Add(dwell)
		}
		// a recording for some recent sessions with a few pages
		if t.After(g.now.AddDate(0, 0, -14)) && len(rec.pages) >= 2 && (g.r.Float64() < 0.06 || (rec.err != nil && g.r.Float64() < 0.5)) && len(g.recs) < 60 {
			g.recs = append(g.recs, rec)
		} else if g.clean && rec.err != nil && rec.err.onlyAfter && len(rec.pages) >= 2 && g.extraRecs < 12 {
			// the calm sample: the error a release brought always has recordings to watch
			g.recs = append(g.recs, rec)
			g.extraRecs++
		}
		// come back a few days later
		at = at.Add(time.Duration(20+g.r.IntN(24*6)) * time.Hour)
		if u != nil && g.r.Float64() < 0.35 {
			at = at.Add(-time.Duration(g.r.IntN(15)) * time.Hour)
		}
	}
	// people who signed up keep coming back for weeks, fewer each week
	if u != nil {
		for w := 1; ; w++ {
			t := u.since.Add(time.Duration(w)*7*24*time.Hour + time.Duration(g.r.IntN(96)-48)*time.Hour)
			if !t.Before(g.now) {
				break
			}
			if g.r.Float64() < stayRate(w) {
				g.appSession(t, u, device, ag, &evs)
			}
		}
	}
	return g.capture(ctx, evs, ag, co.cc, ip)
}

// stayRate: the share of sign-ups who use the app in their w-th week; a slow decay like a healthy
// B2B tool (about 46% in week 1, still about a quarter by week 8)
func stayRate(w int) float64 { return 0.2 + 0.26*math.Pow(0.82, float64(w-1)) }

// appSession: a signed-in visit to the app, from the sign-in page.
func (g *gen) appSession(t time.Time, u *user, device string, ag agent, evs *[]map[string]any) {
	sid := uuid7(g.r, t.UnixMilli())
	*evs = append(*evs, g.event("$pageview", t, device, sid, u, map[string]any{"$current_url": Site + "/login", "$pathname": "/login", "$title": titles["/login"], "$viewport_width": ag.w, "$viewport_height": ag.h}))
	t = t.Add(12 * time.Second)
	for i, n := 0, 2+g.r.IntN(4); i < n && t.Before(g.now); i++ {
		path := pick(g.r, appPages)
		*evs = append(*evs, g.event("$pageview", t, device, sid, u, map[string]any{"$current_url": Site + path, "$pathname": path, "$title": titles[path], "$viewport_width": ag.w, "$viewport_height": ag.h}))
		dwell := time.Duration(15+g.r.IntN(90)) * time.Second
		g.appActions(t, dwell, evs, device, sid, u)
		t = t.Add(dwell)
	}
}

func (g *gen) event(name string, t time.Time, device, sid string, u *user, props map[string]any) map[string]any {
	e := map[string]any{"id": uuid7(g.r, t.UnixMilli()), "event": name, "timestamp": t.UTC().Format(time.RFC3339Nano), "device_id": device, "session_id": sid, "properties": props}
	if u != nil {
		e["user_id"] = u.id
		e["groups"] = map[string]string{"company": u.co.id}
	}
	return e
}

func (g *gen) signup(t time.Time, evs *[]map[string]any, device, sid string, c country) *user {
	fn, ln := pick(g.r, firstNames), pick(g.r, lastNames)
	co := pick(g.r, companies)
	email := strings.ToLower(fn+"."+ln) + "@" + co.id + ".example"
	if g.taken[email] {
		email = strings.ToLower(fn+"."+ln) + fmt.Sprint(len(g.users)) + "@" + co.id + ".example"
	}
	g.taken[email] = true
	u := &user{id: email, name: fn + " " + ln, email: email, co: co, plan: "Free", since: t}
	g.users = append(g.users, u)
	*evs = append(*evs,
		g.event("signed_up", t, device, sid, nil, map[string]any{"method": pick(g.r, []string{"google", "google", "email", "github"})}),
		g.event("$identify", t.Add(200*time.Millisecond), device, sid, u, map[string]any{"$set": map[string]any{"name": u.name, "email": u.email, "company": co.name, "plan": "Free",
			"role": pick(g.r, []string{"Founder", "Engineering", "Product", "Design", "Operations"})}, "$set_once": map[string]any{"first_country": c.cc}}),
		g.event("$groupidentify", t.Add(300*time.Millisecond), device, sid, u, map[string]any{"$group_type": "company", "$group_key": co.id,
			"$group_set": map[string]any{"name": co.name, "industry": co.industry, "employees": co.employees}}),
	)
	return u
}

func (g *gen) appActions(t time.Time, dwell time.Duration, evs *[]map[string]any, device, sid string, u *user) {
	at := func(f float64) time.Time { return t.Add(time.Duration(float64(dwell) * f)) }
	if g.r.Float64() < 0.55 {
		*evs = append(*evs, g.event("task_created", at(0.3), device, sid, u, map[string]any{"project": pick(g.r, []string{"Website relaunch", "Q1 roadmap", "Hiring", "Onboarding"}), "has_due_date": g.r.Float64() < 0.6}))
	}
	if g.r.Float64() < 0.2 {
		*evs = append(*evs, g.event("project_created", at(0.5), device, sid, u, map[string]any{"template": pick(g.r, []string{"blank", "sprint", "roadmap", "launch"})}))
	}
	if g.r.Float64() < 0.25 {
		*evs = append(*evs, g.event("comment_added", at(0.6), device, sid, u, map[string]any{"mentions": g.r.IntN(3)}))
	}
	if g.r.Float64() < 0.09 {
		*evs = append(*evs, g.event("teammate_invited", at(0.7), device, sid, u, map[string]any{"count": 1 + g.r.IntN(4)}))
	}
	if g.r.Float64() < 0.06 {
		*evs = append(*evs, g.event("automation_enabled", at(0.8), device, sid, u, map[string]any{"kind": pick(g.r, []string{"move_when_done", "remind_due", "assign_on_create"})}))
	}
	if u.plan == "Free" && g.r.Float64() < 0.035 {
		u.plan = pick(g.r, []string{"Pro", "Pro", "Team"})
		price := map[string]int{"Pro": 12, "Team": 24}[u.plan]
		seats := 1 + g.r.IntN(12)
		*evs = append(*evs,
			g.event("plan_upgraded", at(0.9), device, sid, u, map[string]any{"plan": u.plan, "seats": seats, "amount": price * seats, "currency": "USD", "$set": map[string]any{"plan": u.plan}}),
			g.event("$groupidentify", at(0.93), device, sid, u, map[string]any{"$group_type": "company", "$group_key": u.co.id, "$group_set": map[string]any{"plan": u.plan, "seats": seats}}))
	}
}

func heatPage(p string) bool {
	return p == "/" || p == "/pricing" || p == "/signup" || p == "/features" || strings.HasPrefix(p, "/blog/")
}

/* ── sending, through the real endpoints ───────────────── */

func (g *gen) post(ctx context.Context, path string, hdr map[string]string, body []byte, ag agent, cc, ip string, at time.Time) error {
	ctx = trusted.WithNow(trusted.WithCountry(ctx, cc), at)
	req := httptest.NewRequestWithContext(ctx, "POST", path, bytes.NewReader(body))
	req.RemoteAddr = ip + ":443"
	req.Header.Set("User-Agent", ag.ua)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	// people first, and keep the queue short: visitors' events then never meet a full queue or
	// wait long behind the sample
	calm.Yield(ctx, 500*time.Millisecond)
	if QueueDepth != nil {
		for i := 0; QueueDepth() > 16 && i < 600; i++ {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	for try := 0; ; try++ {
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		g.sent++
		if rec.Code < 300 {
			return nil
		}
		if (rec.Code == 429 || rec.Code == 503) && try < 20 {
			time.Sleep(time.Duration(250*(try+1)) * time.Millisecond) // the queue is full: let the worker catch up
			req.Body = httpNoBody(body)
			continue
		}
		return fmt.Errorf("%s answered %d: %s", path, rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}

func (g *gen) capture(ctx context.Context, evs []map[string]any, ag agent, cc, ip string) error {
	for len(evs) > 0 {
		n := min(len(evs), 500)
		body, _ := json.Marshal(map[string]any{"historical": true, "events": evs[:n], "lib": map[string]string{"name": "web", "version": "0.1.0"}})
		if err := g.post(ctx, "/v1/b", map[string]string{"Authorization": "Bearer " + g.key}, body, ag, cc, ip, g.now); err != nil {
			return err
		}
		evs = evs[n:]
	}
	return nil
}

/* ── heatmaps ──────────────────────────────────────────── */

// the clickable things on each page, at desktop and phone positions (x as a share of the width, y in px)
type spot struct {
	sel    string
	dx, dy float64 // desktop
	mx, my float64 // phone
	w      int     // how often
}

var spots = map[string][]spot{
	"/": {
		{"a.btn.primary", 0.44, 352, 0.5, 430, 30}, {"a.btn.secondary", 0.56, 352, 0.5, 486, 9}, {"nav a[href='/pricing']", 0.47, 32, 0.9, 30, 12},
		{"nav a.btn.small", 0.93, 32, 0.9, 30, 10}, {"nav a[href='/features']", 0.40, 32, 0.9, 30, 6}, {".card:nth-child(1)", 0.25, 640, 0.5, 700, 4},
		{".card:nth-child(2)", 0.5, 640, 0.5, 900, 4}, {".card:nth-child(3)", 0.75, 640, 0.5, 1100, 3}, {"footer a", 0.3, 1040, 0.4, 1500, 2},
	},
	"/pricing": {
		{".plan:nth-child(2) .btn", 0.5, 640, 0.5, 1010, 26}, {".plan:nth-child(1) .btn", 0.23, 640, 0.5, 640, 14}, {".plan:nth-child(3) .btn", 0.77, 640, 0.5, 1380, 8},
		{".toggle button", 0.53, 200, 0.5, 220, 12}, {"nav a.btn.small", 0.93, 32, 0.9, 30, 6}, {"details summary", 0.5, 860, 0.5, 1660, 5},
	},
	"/signup": {
		{"button.google", 0.5, 250, 0.5, 250, 22}, {"input[name=email]", 0.5, 380, 0.5, 380, 18}, {"input[name=password]", 0.5, 450, 0.5, 450, 14},
		{"button[type=submit]", 0.5, 520, 0.5, 520, 20}, {"a[href='/login']", 0.55, 590, 0.6, 590, 4},
	},
	"/features": {{"a.btn.primary", 0.44, 352, 0.5, 430, 10}, {".card:nth-child(1)", 0.25, 640, 0.5, 700, 7}, {".card:nth-child(2)", 0.5, 640, 0.5, 900, 6}},
	"/blog/":    {{"article a", 0.42, 560, 0.4, 700, 8}, {"aside a.btn", 0.5, 980, 0.5, 1600, 6}, {"nav a.btn.small", 0.93, 32, 0.9, 30, 4}},
}

// what each clickable thing says, as the SDK reads it (never form fields)
var labels = map[string]string{
	"/ a.btn.primary": "Start free", "/ a.btn.secondary": "See how teams use it", "/ nav a[href='/pricing']": "Pricing",
	"/ nav a.btn.small": "Start free", "/ nav a[href='/features']": "Features", "/ .card:nth-child(1)": "Timeline",
	"/ .card:nth-child(2)": "Automations", "/ .card:nth-child(3)": "Inbox", "/ footer a": "About",
	"/pricing .plan:nth-child(1) .btn": "Choose Free", "/pricing .plan:nth-child(2) .btn": "Choose Pro", "/pricing .plan:nth-child(3) .btn": "Choose Team",
	"/pricing .toggle button": "Yearly, save 20%", "/pricing nav a.btn.small": "Start free", "/pricing details summary": "Can I change plans later?",
	"/signup button.google": "Continue with Google", "/signup button[type=submit]": "Create account", "/signup a[href='/login']": "Sign in",
	"/features a.btn.primary": "Start free", "/blog/ article a": "See plans", "/blog/ aside a.btn": "Start free", "/blog/ nav a.btn.small": "Start free", "/features .card:nth-child(1)": "Timeline", "/features .card:nth-child(2)": "Automations",
}

func (g *gen) heat(ctx context.Context, path string, ag agent, at time.Time) {
	key := path
	if strings.HasPrefix(path, "/blog/") {
		key = "/blog/"
	}
	list := spots[key]
	total := 0
	for _, s := range list {
		total += s.w
	}
	var clicks []map[string]any
	for c := 0; c < 1+g.r.IntN(3); c++ {
		n := g.r.IntN(total)
		var s spot
		for _, x := range list {
			if n -= x.w; n < 0 {
				s = x
				break
			}
		}
		if key == "/blog/" {
			s.sel = map[string]string{"article a": "article a", "aside a.btn": "aside a.btn", "nav a.btn.small": "nav a.btn.small"}[s.sel]
		}
		x, y := s.dx, s.dy
		if ag.mobile {
			x, y = s.mx, s.my
		}
		if g.r.Float64() < 0.12 { // a stray click anywhere
			x, y = g.r.Float64(), float64(g.r.IntN(1200))
			s.sel = "main"
		}
		clicks = append(clicks, map[string]any{"x": clamp01(x + g.r.NormFloat64()*0.018), "y": int(math.Max(0, y+g.r.NormFloat64()*9)), "s": s.sel, "t": labels[key+" "+s.sel]})
	}
	dh := 1300
	if ag.mobile {
		dh = 2100
	}
	body, _ := json.Marshal(map[string]any{"path": path, "vw": ag.w, "dw": ag.w, "dh": dh, "clicks": clicks, "depth": clamp01(0.25 + g.r.Float64()*0.85)})
	g.soft(g.post(ctx, "/v1/h?key="+g.key, nil, body, ag, "", "", at))
}

func clamp01(f float64) float64 { return math.Max(0, math.Min(1, f)) }

/* ── errors ────────────────────────────────────────────── */

type issue struct {
	typ, value, fn, file string
	line, col            int
	level                string
	handled              bool
	onlyAfter            bool // came with 1.5.0
	mobile               bool // mostly on phones
	weight               int
}

// signupBug came with 1.6.0 and breaks the sign-up form on Safari (planted)
var signupBug = &issue{"TypeError", "Cannot read properties of undefined (reading 'plan')", "SignupForm", "https://tandem.example/assets/app-7d2e90.js", 1, 15532, "error", false, false, false, 0}

var issues = []*issue{
	{"TypeError", "Cannot read properties of undefined (reading 'map')", "ProjectList", "https://tandem.example/assets/app-3f9c1a.js", 1, 48213, "error", false, true, false, 34},
	{"ChunkLoadError", "Loading chunk 412 failed.", "__webpack_require__.f.j", "https://tandem.example/assets/runtime-8a21.js", 1, 2201, "error", false, false, true, 18},
	{"Error", "Request failed with status code 500", "saveTask", "https://tandem.example/assets/app-3f9c1a.js", 1, 91120, "error", true, false, false, 16},
	{"RangeError", "Invalid time value", "formatDue", "https://tandem.example/assets/app-3f9c1a.js", 1, 30451, "error", false, false, false, 8},
	{"Error", "ResizeObserver loop completed with undelivered notifications.", "", "", 0, 0, "warning", true, false, false, 10},
}

func (g *gen) pickIssue(t time.Time, release time.Time, ag agent) *issue {
	for {
		total := 0
		for _, i := range issues {
			total += i.weight
		}
		n := g.r.IntN(total)
		for _, i := range issues {
			if n -= i.weight; n < 0 {
				if i.onlyAfter && t.Before(release) {
					break
				}
				if i.mobile && !ag.mobile && g.r.Float64() < 0.7 {
					break
				}
				return i
			}
		}
	}
}

func (g *gen) sendError(ctx context.Context, i *issue, t time.Time, sid string, u *user, ag agent, cc, ip, path string) {
	rel := "tandem-web@1.4.2"
	if t.After(g.now.AddDate(0, 0, -6)) {
		rel = "tandem-web@1.5.0"
	}
	if g.plant && t.After(g.release2) {
		rel = "tandem-web@1.6.0"
	}
	if g.clean {
		rel = releaseAt(g.anchor, t)
	}
	frames := []map[string]any{
		{"filename": "https://tandem.example/assets/vendor-c0ffee.js", "function": "commitRoot", "lineno": 1, "colno": 120441, "in_app": false},
		{"filename": "https://tandem.example/assets/vendor-c0ffee.js", "function": "renderWithHooks", "lineno": 1, "colno": 88213, "in_app": false},
	}
	if i.fn != "" {
		frames = append(frames, map[string]any{"filename": i.file, "function": i.fn, "lineno": i.line, "colno": i.col, "in_app": true})
	}
	ev := map[string]any{
		"event_id": strings.ReplaceAll(uuid7(g.r, t.UnixMilli()), "-", ""), "timestamp": float64(t.UnixMilli()) / 1000, "platform": "javascript", "level": i.level,
		"release": rel, "environment": "production",
		"exception": map[string]any{"values": []map[string]any{{"type": i.typ, "value": i.value, "stacktrace": map[string]any{"frames": frames},
			"mechanism": map[string]any{"type": "onerror", "handled": i.handled}}}},
		"tags":     map[string]string{"session_id": sid, "url": Site + path},
		"user":     map[string]any{"id": u.id},
		"request":  map[string]any{"url": Site + path, "headers": map[string]string{"User-Agent": ag.ua}},
		"contexts": map[string]any{"browser": map[string]any{"name": ag.name}, "os": map[string]any{"name": ag.os}},
		"sdk":      map[string]any{"name": "sentry.javascript.browser", "version": "8.40.0"},
		"breadcrumbs": map[string]any{"values": []map[string]any{
			{"timestamp": float64(t.Add(-4*time.Second).UnixMilli()) / 1000, "category": "navigation", "data": map[string]string{"to": path}},
			{"timestamp": float64(t.Add(-1*time.Second).UnixMilli()) / 1000, "category": "ui.click", "message": "button.save"},
		}},
	}
	body, _ := json.Marshal(ev)
	g.soft(g.post(ctx, fmt.Sprintf("/api/%d/store/?sentry_key=%s", g.pid, g.key), nil, body, ag, cc, ip, t))
}

/* ── helpers ───────────────────────────────────────────── */

// soft: heatmaps and errors are extras; a refused one is logged once and the run goes on
func (g *gen) soft(err error) {
	if err != nil && !g.warned {
		g.warned = true
		slog.Warn("demo: a request was refused", "err", err)
	}
}

func uuid7(r *rand.Rand, ms int64) string {
	var b [16]byte
	binary.BigEndian.PutUint64(b[0:8], uint64(ms)<<16)
	binary.BigEndian.PutUint64(b[8:16], r.Uint64())
	x := r.Uint32()
	b[6], b[7] = 0x70|byte(x>>8)&0x0f, byte(x)
	b[8] = 0x80 | b[8]&0x3f
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

func httpNoBody(b []byte) nopCloser { return nopCloser{bytes.NewReader(b)} }

// plantReleases records the sample's deploys at the moments they shipped (go-to-market PRD 4), the
// way a host or CI would: errors only say a release exists from when they're processed.
type sampleRelease struct {
	v, msg string
	at     time.Time
}

// cleanReleases: the calm sample's deploys, named by commit as Vercel names them. a3f91c2
// brings the ProjectList error (the one that comes "with" a release).
func cleanReleases(now time.Time) []sampleRelease {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return []sampleRelease{
		{"c90a1f4", "Billing settings", day.AddDate(0, 0, -41).Add(13 * time.Hour)},
		{"e81c4a2", "Faster dashboard loading", day.AddDate(0, 0, -20).Add(11 * time.Hour)},
		{"5b07d93", "Onboarding checklist", day.AddDate(0, 0, -5).Add(10*time.Hour + 12*time.Minute)},
		{"a3f91c2", "New project list", day.AddDate(0, 0, -3).Add(15*time.Hour + 40*time.Minute)},
		{"7d0e5b8", "Pricing page copy", day.AddDate(0, 0, -1).Add(9*time.Hour + 5*time.Minute)},
	}
}

// releaseAt: the clean sample's release live at t
func releaseAt(now, t time.Time) string {
	rs := cleanReleases(now)
	v := rs[0].v
	for _, r := range rs {
		if !t.Before(r.at) {
			v = r.v
		}
	}
	return v
}

func (s *Service) plantReleases(ctx context.Context, pid int64, now time.Time) {
	pl := PlantedFor(now)
	rs := []sampleRelease{
		{"tandem-web@1.4.0", "Faster dashboard loading", now.AddDate(0, 0, -20)},
		{"tandem-web@1.5.0", "New onboarding checklist", now.AddDate(0, 0, -6)},
		{"tandem-web@1.6.0", "New sign-up form", pl.Release},
	}
	provider, author := "github", "Sample team"
	if s.Clean {
		rs, provider, author = cleanReleases(now), "vercel", "Tandem team"
	}
	for i, r := range rs {
		at := r.at.UTC().Format(time.RFC3339)
		s.DB.ExecContext(ctx, `INSERT INTO releases (project_id, version, first_seen, seq, commit_message, branch, environment, provider, status, ready_at, author)
			VALUES (?, ?, ?, ?, ?, 'main', 'production', '`+provider+`', 'ready', ?, '`+author+`')
			ON CONFLICT (project_id, version) DO UPDATE SET ready_at = excluded.ready_at, commit_message = excluded.commit_message, provider = excluded.provider, branch = 'main', author = excluded.author`,
			pid, r.v, at, i+1, r.msg, at)
	}
}
