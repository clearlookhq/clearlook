// Package replay: session recordings (PRD 11). In tiny mode a chunk is a zstd file on disk, one
// folder per session (deleting a recording is deleting its folder), and DuckDB holds one row per
// chunk with the counts search and the list need. Chunks are never read to answer a filter.
//
//	POST /v1/r?k=&s=&w=&q=&t=&z=   one chunk: a JSON array of rrweb events (gzip when z=1)
//	GET  /v1/c?key=               the project's recording rules, for the SDK (SR-39)
package replay

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/revenue"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	maxCompressed = 10 << 20 // one chunk, as sent (11.5)
	maxRaw        = 64 << 20
	sessionBudget = 30 << 20 // compressed bytes per session (SR-20), tunable later
)

// Rules are the project's recording rules (11.11); unmasking is never here (SR-09).
type Rules struct {
	Enabled       bool     `json:"enabled"`
	SampleRate    float64  `json:"sample_rate"`
	MinDurationMs int      `json:"min_duration_ms"`
	RetentionDays int      `json:"retention_days"`
	URLBlockList  []string `json:"url_block_list"`
	URLTriggers   []string `json:"url_triggers"`
	Heatmaps      bool     `json:"heatmaps"` // clicks and scroll depth, no identifier (11.10)
}

func DefaultRules() Rules {
	return Rules{Enabled: false, SampleRate: 1, MinDurationMs: 5000, RetentionDays: 30, URLBlockList: []string{}, URLTriggers: []string{}, Heatmaps: true}
}

// Service holds what both the ingest path and the API need.
type Service struct {
	Meta    *sql.DB // SQLite: projects.settings.replay
	Events  *sql.DB // DuckDB: replay_chunks
	Dir     string  // <data-dir>/replays
	Project func(r *http.Request, key string) (int64, error)
	// the shared free instance (0 = no limit, as on a self-hosted server): new recordings a
	// project may start each calendar month (UTC), and the most days any recording is kept
	MonthlyCap       int
	MaxRetentionDays int
	// Quota is the per-site meter ("Your own Cloudflare" PRD 7.2); when set it counts new
	// recordings and replaces MonthlyCap: over the cap, totals for 7 days, then paused
	Quota *quota.Meter
	// Archive packs finished recordings into the server's own bucket (PRD 7.6); nil = disk only
	Archive *Archive

	mu     sync.Mutex
	budget map[string]int64 // session → compressed bytes so far
	enc    *zstd.Encoder
	dec    *zstd.Decoder
}

func (s *Service) init() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.budget == nil {
		s.budget = map[string]int64{}
		s.enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault)) // zstd level 3
		s.dec, _ = zstd.NewReader(nil)
	}
}

// RulesFor reads a project's rules, with defaults for anything unset.
func (s *Service) RulesFor(ctx context.Context, projectID int64) (Rules, error) {
	r := DefaultRules()
	var raw sql.NullString
	err := s.Meta.QueryRowContext(ctx, `SELECT json_extract(settings, '$.replay') FROM projects WHERE id = ?`, projectID).Scan(&raw)
	if err != nil {
		return r, err
	}
	if raw.Valid && raw.String != "" {
		json.Unmarshal([]byte(raw.String), &r)
	}
	if r.URLBlockList == nil {
		r.URLBlockList = []string{}
	}
	if r.URLTriggers == nil {
		r.URLTriggers = []string{}
	}
	if s.MaxRetentionDays > 0 && r.RetentionDays > s.MaxRetentionDays {
		r.RetentionDays = s.MaxRetentionDays // the free server keeps recordings at most this long
	}
	return r, nil
}

func cors(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
	}
	w.Header().Add("Vary", "Origin")
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

// Register mounts the two SDK-facing routes.
func (s *Service) Register(mux *http.ServeMux) {
	s.init()
	mux.HandleFunc("POST /v1/r", s.chunk)
	mux.HandleFunc("GET /v1/c", s.config)
	mux.HandleFunc("POST /v1/h", s.heatIn)
}

func (s *Service) config(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	pid, err := s.Project(r, r.URL.Query().Get("key"))
	if err != nil {
		w.Header().Set("Retry-After", "5")
		send(w, 503, problem("unavailable", "Try again shortly."))
		return
	}
	if pid == 0 {
		send(w, 401, problem("invalid_key", "This write key is not valid."))
		return
	}
	rules, _ := s.RulesFor(r.Context(), pid)
	// the security module's script inventory (PRD 31.6.7), off unless the project turns it on
	var inventory bool
	s.Meta.QueryRowContext(r.Context(), `SELECT coalesce(json_extract(settings, '$.script_inventory.on'), 0) = 1 FROM projects WHERE id = ?`, pid).Scan(&inventory)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=60") // a rule change reaches browsers within a minute
	// the after-payment question, only when the team turned it on (revenue PRD 6)
	var survey any
	if sv := revenue.SurveyFor(r.Context(), s.Meta, pid); sv.On {
		survey = map[string]any{"question": revenue.SurveyQuestion, "options": sv.Options}
	}
	json.NewEncoder(w).Encode(map[string]any{"heatmaps": rules.Heatmaps, "inventory": inventory, "survey": survey, "replay": map[string]any{
		"enabled": rules.Enabled, "sample_rate": rules.SampleRate, "min_duration_ms": rules.MinDurationMs,
		"url_block_list": rules.URLBlockList, "url_triggers": rules.URLTriggers,
	}})
}

var (
	uuidRe   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	windowRe = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
)

// rrweb's event, with the payload kept as it came
type rrEvent struct {
	Type      int             `json:"type"`
	Data      json.RawMessage `json:"data"`
	Timestamp int64           `json:"timestamp"`
}

func (s *Service) chunk(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	q := r.URL.Query()
	pid, err := s.Project(r, q.Get("k"))
	if err != nil {
		w.Header().Set("Retry-After", "5")
		send(w, 503, problem("unavailable", "Try again shortly."))
		return
	}
	if pid == 0 {
		send(w, 401, problem("invalid_key", "This write key is not valid."))
		return
	}
	sid, win := q.Get("s"), q.Get("w")
	seq, serr := strconv.Atoi(q.Get("q"))
	if !uuidRe.MatchString(sid) || !windowRe.MatchString(win) || serr != nil || seq < 0 || seq > 1_000_000 {
		send(w, 400, problem("invalid_chunk", "The session id, window id or sequence number is not valid."))
		return
	}
	rules, err := s.RulesFor(r.Context(), pid)
	if err != nil {
		w.Header().Set("Retry-After", "5")
		send(w, 503, problem("unavailable", "Try again shortly."))
		return
	}
	if !rules.Enabled {
		send(w, 403, problem("replay_off", "Session replay is off for this project."))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCompressed))
	if err != nil {
		send(w, 413, problem("payload_too_large", "A chunk may be at most 10 MB as sent."))
		return
	}
	if q.Get("z") == "1" {
		gz, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			send(w, 400, problem("invalid_body", "The body is not valid gzip."))
			return
		}
		body, err = io.ReadAll(io.LimitReader(gz, maxRaw))
		if err != nil {
			send(w, 400, problem("invalid_body", "The body is not valid gzip."))
			return
		}
	}
	var evs []rrEvent
	if err := json.Unmarshal(body, &evs); err != nil || len(evs) == 0 {
		send(w, 400, problem("invalid_body", "A chunk is a JSON array of recorder events."))
		return
	}

	// the session's byte budget, charged once per chunk (SR-20)
	key := fmt.Sprintf("%d/%s", pid, sid)
	s.mu.Lock()
	used, seen := s.budget[key]
	s.mu.Unlock()
	if !seen {
		s.Events.QueryRowContext(r.Context(), `SELECT coalesce(sum(bytes), 0) FROM replay_chunks WHERE project_id = ? AND session_id = ?`, pid, sid).Scan(&used)
	}
	if used >= sessionBudget {
		send(w, 200, map[string]any{"ok": false, "stop": "budget_exceeded"})
		return
	}
	// a new recording past the month's cap: the recorder stops (the visit itself is still counted)
	if !seen && used == 0 {
		if s.Quota != nil {
			switch s.Quota.Mode(r.Context(), pid, quota.Replays) {
			case quota.Totals:
				s.Quota.Count(r.Context(), pid, quota.Replays, "", 1)
				fallthrough
			case quota.Paused:
				send(w, 200, map[string]any{"ok": false, "stop": "monthly_cap"})
				return
			}
			s.Quota.Add(r.Context(), pid, quota.Replays, 1)
		} else if s.MonthlyCap > 0 && s.monthFull(r.Context(), pid) {
			send(w, 200, map[string]any{"ok": false, "stop": "monthly_cap"})
			return
		}
	}

	// clock skew (SR-24): the browser says when it sent; the server's clock wins
	var skew int64
	if t, err := time.Parse(time.RFC3339Nano, q.Get("t")); err == nil {
		if d := time.Since(t).Milliseconds(); d > 5000 || d < -5000 {
			skew = d
		}
	}
	for i := range evs {
		evs[i].Timestamp += skew
	}
	m := measure(evs)
	raw, _ := json.Marshal(evs)
	packed := s.enc.EncodeAll(raw, nil)

	file := fmt.Sprintf("%d-%s-%06d.json.zst", m.first, win, seq)
	dir := filepath.Join(s.Dir, strconv.FormatInt(pid, 10), sid)
	if err := writeDurable(dir, file, packed); err != nil {
		slog.Error("replay chunk write failed", "err", err)
		w.Header().Set("Retry-After", "10")
		send(w, 503, problem("unavailable", "The recording could not be stored. Try again shortly."))
		return
	}
	_, err = s.Events.ExecContext(r.Context(), `INSERT OR IGNORE INTO replay_chunks
		(project_id, session_id, window_id, seq, file, first_ts, last_ts, received_at, bytes, raw_bytes, events,
		 clicks, keypresses, console_errors, console_warns, rage_clicks, dead_clicks, active_ms, full_snapshot, first_url, urls, stop_reason)
		VALUES (?, ?, ?, ?, ?, make_timestamp(? * 1000), make_timestamp(? * 1000), now(), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, from_json(?, '["VARCHAR"]'), ?)`,
		pid, sid, win, seq, file, m.first, m.last, len(packed), len(raw), len(evs),
		m.clicks, m.keys, m.errors, m.warns, m.rage, m.dead, m.active, m.full, m.firstURL, urlList(m.urls), m.stop)
	if err != nil {
		slog.Error("replay chunk row failed", "err", err)
		os.Remove(filepath.Join(dir, file))
		w.Header().Set("Retry-After", "10")
		send(w, 503, problem("unavailable", "The recording could not be stored. Try again shortly."))
		return
	}
	s.mu.Lock()
	s.budget[key] = used + int64(len(packed))
	s.mu.Unlock()
	send(w, 200, map[string]any{"ok": true})
}

// writeDurable writes the file under a temporary name, syncs it, then renames it into place, so a
// 200 means the chunk is on disk (SR-23).
func writeDurable(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".chunk-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

/* ── what a chunk holds, counted once at ingest (11.6) ── */

type counts struct {
	first, last, active         int64
	clicks, keys, errors, warns int
	rage, dead                  int
	full                        bool
	firstURL, stop              string
	urls                        []string
}

func measure(evs []rrEvent) counts {
	c := counts{first: evs[0].Timestamp, last: evs[0].Timestamp}
	seenURL := map[string]bool{}
	var prevActive int64
	for _, e := range evs {
		if e.Timestamp < c.first {
			c.first = e.Timestamp
		}
		if e.Timestamp > c.last {
			c.last = e.Timestamp
		}
		active := false
		switch e.Type {
		case 2:
			c.full = true
		case 4: // Meta: the page
			var d struct {
				Href string `json:"href"`
			}
			if json.Unmarshal(e.Data, &d) == nil && d.Href != "" && !seenURL[d.Href] && len(c.urls) < 50 {
				seenURL[d.Href] = true
				c.urls = append(c.urls, d.Href)
				if c.firstURL == "" {
					c.firstURL = d.Href
				}
			}
		case 3: // incremental
			var d struct {
				Source int `json:"source"`
				Type   int `json:"type"`
			}
			if json.Unmarshal(e.Data, &d) == nil {
				switch d.Source {
				case 2: // mouse interaction; type 2 is a click
					active = true
					if d.Type == 2 {
						c.clicks++
					}
				case 5: // input
					active = true
					c.keys++
				case 1, 3, 6: // mouse move, scroll, touch move
					active = true
				}
			}
		case 5: // our custom markers
			var d struct {
				Tag     string `json:"tag"`
				Payload struct {
					Kind   string `json:"kind"`
					Reason string `json:"reason"`
				} `json:"payload"`
			}
			if json.Unmarshal(e.Data, &d) == nil {
				switch {
				case d.Tag == "frustration" && d.Payload.Kind == "rage":
					c.rage++
				case d.Tag == "frustration" && d.Payload.Kind == "dead":
					c.dead++
				case d.Tag == "stop":
					c.stop = d.Payload.Reason
				}
			}
		case 6: // plugins: console and network
			var d struct {
				Plugin  string `json:"plugin"`
				Payload struct {
					Level string `json:"level"`
				} `json:"payload"`
			}
			if json.Unmarshal(e.Data, &d) == nil && d.Plugin == "console" {
				switch d.Payload.Level {
				case "error":
					c.errors++
				case "warn":
					c.warns++
				}
			}
		}
		// active time: input events less than 5 s apart count the time between them
		if active {
			if prevActive > 0 && e.Timestamp-prevActive < 5000 && e.Timestamp > prevActive {
				c.active += e.Timestamp - prevActive
			}
			prevActive = e.Timestamp
		}
	}
	return c
}

func urlList(us []string) string {
	if us == nil {
		return "[]"
	}
	b, _ := json.Marshal(us)
	return string(b)
}

// monthFull: the project has started MonthlyCap recordings this calendar month (UTC)
func (s *Service) monthFull(ctx context.Context, pid int64) bool {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	var n int
	if s.Events.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT session_id FROM replay_chunks WHERE project_id = ? GROUP BY session_id HAVING min(received_at) >= ?)`, pid, start).Scan(&n) != nil {
		return false
	}
	return n >= s.MonthlyCap
}
