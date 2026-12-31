// Package mobile takes events, crashes and symbol files from Clearlook's app SDKs (mobile PRD, M1).
//
//	POST /api/mobile/v1/batch    gzip JSON events; X-Clearlook-Key, X-Clearlook-App, X-Clearlook-Sdk
//	POST /api/mobile/v1/crash    one crash or error report
//	POST /api/mobile/v1/symbols  a build's mapping file, with the secret upload token (never the key)
//	GET  /api/mobile/v1/config   the tiny remote config: sampling, replay, flush interval
//
// The project key ships inside every app, so it is bound to the app's package name or bundle id:
// the first app to send registers itself (pending until the owner confirms), any other is refused.
// No device or advertising IDs: install_id rotates every 24 hours on the phone. The sender's address
// gives the country and is then dropped. Values that look like emails, phone numbers, cards, JWTs or
// API keys are masked before anything is stored.
package mobile

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
	"github.com/clearlookhq/clearlook/internal/scrub"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/google/uuid"
)

const (
	maxEvents     = 100
	maxCompressed = 500 << 10
	maxProps      = 20
	maxKey        = 64
	maxString     = 512
)

// Capture is what the mobile path needs from analytics capture.
type Capture interface {
	ProjectForKey(r *http.Request, key string) (int64, error)
	Store(ctx context.Context, projectID int64, rows []store.Event) error
	Place(r *http.Request) (country, region, city string)
}

type Handler struct {
	DB      *sql.DB
	Capture Capture
	// Crash stores app crashes as error events (the errors pipeline groups and alerts them)
	Crash func(ctx context.Context, pid int64, e errtrack.Event) error
	Dir   string // where symbol files live (under the data folder, so backups carry them)
	// SaveMap keeps a React Native bundle's source map for a release (the errors pipeline's maps)
	SaveMap func(ctx context.Context, pid int64, body []byte, release, bundle string) error
	Now     func() time.Time

	mu      sync.Mutex
	buckets map[int64]*bucket
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/mobile/v1/batch", h.batch)
	mux.HandleFunc("POST /api/mobile/batch", h.batch) // the PRD's first spelling
	mux.HandleFunc("POST /api/mobile/v1/crash", h.crash)
	mux.HandleFunc("POST /api/mobile/v1/symbols", h.symbols)
	mux.HandleFunc("GET /api/mobile/v1/config", h.config)
}

func problem(w http.ResponseWriter, status int, code, msg string, retry int) {
	w.Header().Set("Content-Type", "application/json")
	if retry > 0 {
		w.Header().Set("Retry-After", fmt.Sprint(retry))
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"code": code, "message": msg})
}

/* ── who is sending ── */

type sender struct {
	pid      int64
	app      string
	platform string
	sdk      string
}

var appRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{1,149}$`)
var sdkRe = regexp.MustCompile(`^[a-z-]+/[0-9A-Za-z.+-]{1,32}(\+[a-z-]+/[0-9A-Za-z.+-]{1,32})?$`)

// platformOf reads the platform from the SDK header: "android/1.2.0", "flutter/1.2.0+android/1.2.0"
func platformOf(sdk string) string {
	switch {
	case strings.Contains(sdk, "android/"):
		return "android"
	case strings.Contains(sdk, "ios/"):
		return "ios"
	}
	return ""
}

// who checks the key and the app; it writes the refusal itself and returns nil
func (h *Handler) who(w http.ResponseWriter, r *http.Request) *sender {
	key := r.Header.Get("X-Clearlook-Key")
	if key == "" {
		if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
			key = strings.TrimSpace(a[7:])
		}
	}
	app, sdk := r.Header.Get("X-Clearlook-App"), r.Header.Get("X-Clearlook-Sdk")
	if key == "" {
		problem(w, 401, "invalid_key", "Send the project key in X-Clearlook-Key.", 0)
		return nil
	}
	pid, err := h.Capture.ProjectForKey(r, key)
	if err != nil {
		problem(w, 503, "unavailable", "Try again shortly.", 30)
		return nil
	}
	if pid == 0 {
		problem(w, 401, "invalid_key", "This project key is unknown or revoked.", 0)
		return nil
	}
	plat := platformOf(sdk)
	if !appRe.MatchString(app) || !sdkRe.MatchString(sdk) || plat == "" {
		problem(w, 400, "invalid_app", "Send the app's package name in X-Clearlook-App and the SDK in X-Clearlook-Sdk (android/1.0.0).", 0)
		return nil
	}
	if !h.allowApp(r.Context(), pid, plat, app) {
		problem(w, 403, "app_not_allowed", "This key is bound to another app. Add "+app+" in the project's App settings.", 0)
		return nil
	}
	return &sender{pid: pid, app: app, platform: plat, sdk: sdk}
}

// allowApp: a project's first app registers itself as pending; after that only listed apps send
func (h *Handler) allowApp(ctx context.Context, pid int64, platform, app string) bool {
	now := h.now().Format(time.RFC3339)
	var id int64
	err := h.DB.QueryRowContext(ctx, `SELECT id FROM mobile_apps WHERE project_id = ? AND platform = ? AND bundle_id = ?`, pid, platform, app).Scan(&id)
	if err == nil {
		h.DB.ExecContext(ctx, `UPDATE mobile_apps SET last_seen = ? WHERE id = ? AND (last_seen IS NULL OR last_seen < ?)`, now, id, h.now().Add(-time.Minute).Format(time.RFC3339))
		return true
	}
	var any int
	h.DB.QueryRowContext(ctx, `SELECT count(*) FROM mobile_apps WHERE project_id = ? AND platform = ?`, pid, platform).Scan(&any)
	if any > 0 {
		return false
	}
	h.DB.ExecContext(ctx, `INSERT OR IGNORE INTO mobile_apps (project_id, platform, bundle_id, name, status, first_seen, last_seen, created_at) VALUES (?, ?, ?, ?, 'pending', ?, ?, ?)`,
		pid, platform, app, app, now, now, now)
	return true
}

// killed: an SDK version the operator switched off (X-Clearlook-Disable), for SDK bugs only
func (h *Handler) killed(ctx context.Context, sdk string) bool {
	var v string
	if h.DB.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'mobile_disabled_sdks'`).Scan(&v) != nil {
		return false
	}
	var list []string
	json.Unmarshal([]byte(v), &list)
	for _, x := range list {
		if x != "" && strings.Contains(sdk, x) {
			return true
		}
	}
	return false
}

/* ── per-project burst limit: 100 events a second, refilled continuously ── */

type bucket struct {
	tokens float64
	at     time.Time
}

func (h *Handler) take(pid int64, n int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.buckets == nil {
		h.buckets = map[int64]*bucket{}
	}
	b := h.buckets[pid]
	now := h.now()
	if b == nil {
		b = &bucket{tokens: 500, at: now}
		h.buckets[pid] = b
	}
	b.tokens = math.Min(500, b.tokens+now.Sub(b.at).Seconds()*100)
	b.at = now
	if b.tokens < float64(n) {
		return false
	}
	b.tokens -= float64(n)
	return true
}

/* ── reading bodies ── */

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	var body io.Reader = http.MaxBytesReader(w, r.Body, limit)
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(body)
		if err != nil {
			return nil, err
		}
		body = io.LimitReader(gz, limit*8)
	}
	return io.ReadAll(body)
}

/* ── the event schema ── */

type Incoming struct {
	Event       string         `json:"event"`
	TS          string         `json:"ts"`
	EventID     string         `json:"event_id"`
	SessionID   string         `json:"session_id"`
	InstallID   string         `json:"install_id"`
	InstallDay  string         `json:"install_day"`
	DaysSince   *int           `json:"days_since_install"`
	Platform    string         `json:"platform"`
	SDK         string         `json:"sdk"`
	AppVersion  string         `json:"app_version"`
	AppBuild    string         `json:"app_build"`
	OS          string         `json:"os"`
	OSVersion   string         `json:"os_version"`
	DeviceClass string         `json:"device_class"`
	RAMBucket   string         `json:"ram_bucket"`
	Model       string         `json:"model"`
	Locale      string         `json:"locale"`
	TZ          string         `json:"tz"`
	Network     string         `json:"network"`
	Screen      string         `json:"screen"`
	Debug       bool           `json:"debug"`
	UserID      string         `json:"user_id"`
	Props       map[string]any `json:"props"`
}

var nameRe = regexp.MustCompile(`^[a-zA-Z0-9_$.:-]{1,64}$`)

// Reserved are the $ events the SDKs send; any other $ name is refused.
var (
	linkRe        = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	fingerprintRe = regexp.MustCompile(`^([0-9A-F]{2}:){31}[0-9A-F]{2}$`)
)

var Reserved = map[string]bool{"$install": true, "$app_open": true, "$app_background": true, "$app_update": true, "$session_start": true,
	"$session_end": true, "$screen": true, "$contact": true, "$deep_link": true, "$crash": true, "$error": true, "$anr": true, "$hang": true,
	"$network": true, "$purchase": true, "$replay_chunk": true, "$identify": true}

// contact taps keep the channel and the screen, never the number, address or text
var contactKeep = map[string]bool{"channel": true, "screen": true, "source": true}
var channels = map[string]bool{"whatsapp": true, "phone": true, "sms": true, "email": true, "telegram": true, "messenger": true, "link": true}

// phone numbers in free text (emails and the rest are masked by scrub.Value)
var phoneRe = regexp.MustCompile(`\+?\d[\d ()-]{7,}\d`)
var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

func clean(s string) string {
	s = scrub.Value(s)
	s = emailRe.ReplaceAllString(s, "[email]")
	s = phoneRe.ReplaceAllStringFunc(s, func(m string) string {
		digits := 0
		for _, c := range m {
			if c >= '0' && c <= '9' {
				digits++
			}
		}
		if digits >= 9 {
			return "[phone]"
		}
		return m
	})
	if len(s) > maxString {
		s = s[:maxString]
	}
	return s
}

func cleanValue(v any, depth int) (any, bool) {
	switch t := v.(type) {
	case string:
		return clean(t), true
	case float64, bool, nil:
		return t, true
	case []any:
		if depth > 0 {
			return nil, false
		}
		out := make([]any, 0, len(t))
		for _, x := range t {
			if c, ok := cleanValue(x, depth+1); ok {
				out = append(out, c)
			}
		}
		return out, true
	case map[string]any:
		if depth > 0 {
			return nil, false // one level of nesting at most
		}
		out := map[string]any{}
		for k, x := range t {
			if len(k) > maxKey {
				continue
			}
			if scrub.SecretKey(k) {
				out[k] = scrub.Filtered
				continue
			}
			if c, ok := cleanValue(x, depth+1); ok {
				out[k] = c
			}
		}
		return out, true
	}
	return nil, false
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// event turns one incoming event into a stored row. reason is set when it is refused.
func (h *Handler) event(e Incoming, s *sender, country, region, city string, skew time.Duration, received time.Time) (ev store.Event, reason string) {
	if !nameRe.MatchString(e.Event) {
		return ev, "invalid_event_name"
	}
	if strings.HasPrefix(e.Event, "$") && !Reserved[e.Event] {
		return ev, "reserved_name_misuse"
	}
	id, err := uuid.Parse(e.EventID)
	if err != nil {
		return ev, "invalid_event_id"
	}
	ts, err := time.Parse(time.RFC3339Nano, e.TS)
	if err != nil {
		return ev, "invalid_timestamp"
	}
	client := ts
	ts = ts.Add(skew)
	if ts.After(received.Add(time.Minute)) {
		ts = received
	}
	if ts.Before(received.AddDate(0, 0, -30)) { // a queue offline for a month: older than that is kept out
		return ev, "timestamp_out_of_range"
	}
	props := map[string]any{}
	n := 0
	for k, v := range e.Props {
		if len(k) > maxKey || strings.HasPrefix(k, "$") {
			continue
		}
		if n >= maxProps {
			break // the 21st and later are dropped (the SDK warns in debug)
		}
		if scrub.SecretKey(k) {
			props[k] = scrub.Filtered
			n++
			continue
		}
		if c, ok := cleanValue(v, 0); ok {
			props[k] = c
			n++
		}
	}
	switch e.Event {
	case "$contact":
		for k := range props {
			if !contactKeep[k] {
				delete(props, k)
			}
		}
		if ch, _ := props["channel"].(string); !channels[ch] {
			return ev, "invalid_contact_channel"
		}
	case "$install", "$deep_link":
		// a Clearlook link the app opened or was installed from (Master Plan MP-4): the same keys a
		// click carries, so the link, the install and what the person did next join up
		for k, to := range map[string]string{"link_id": "$link_id", "click_id": "$click_id"} {
			if v, _ := props[k].(string); linkRe.MatchString(v) {
				props[to] = v
			}
			delete(props, k)
		}
		if v, _ := props["signing_sha256"].(string); fingerprintRe.MatchString(v) {
			props["$app_signing_sha256"] = v
			props["$app_package"] = s.app
		}
		delete(props, "signing_sha256")
		// DL-45: an AI assistant handed the app this open (Siri, App Intents, an Android hand-off);
		// only names from the list, so nothing free-form about the person gets in
		if v, _ := props["assistant"].(string); assistantNames[v] {
			props["$assistant"] = v
			if via, _ := props["assistant_via"].(string); assistantVias[via] {
				props["$assistant_via"] = via
			}
			if act, _ := props["assistant_action"].(string); actionRe.MatchString(act) {
				props["$assistant_action"] = act
			}
		}
		delete(props, "assistant")
		delete(props, "assistant_via")
		delete(props, "assistant_action")
		// the same install link used again (DL-8): still opened, counted once
		if v, _ := props["link_replay"].(bool); v {
			props["$link_replay"] = true
		}
		delete(props, "link_replay")
		// Play's install referrer wasn't there to read (side-loaded, Huawei, no Play)
		if v, _ := props["referrer"].(string); v == "unavailable" || v == "not_supported" || v == "timeout" || v == "error" {
			props["$link_referrer"] = "deferred_unavailable"
		}
		delete(props, "referrer")
	case "$screen":
		if name, _ := props["name"].(string); name != "" {
			props["$screen_name"] = name
		} else if e.Screen != "" {
			props["$screen_name"] = short(clean(e.Screen), 128)
		}
	}
	set := func(k, v string, max int) {
		if v != "" {
			props[k] = short(clean(v), max)
		}
	}
	set("$app_id", s.app, 150)
	set("$platform", s.platform, 16)
	set("$app_version", e.AppVersion, 32)
	set("$app_build", e.AppBuild, 32)
	set("$screen", e.Screen, 128)
	set("$device_model", e.Model, 64)
	set("$ram_bucket", e.RAMBucket, 8)
	set("$locale", e.Locale, 16)
	set("$timezone", e.TZ, 48)
	set("$network", e.Network, 16)
	set("$install_day", e.InstallDay, 10)
	set("$sdk", s.sdk, 80)
	if e.DaysSince != nil && *e.DaysSince >= 0 && *e.DaysSince < 100000 {
		props["$days_since_install"] = float64(*e.DaysSince)
	}
	if e.Debug {
		props["$debug"] = true
	}
	os := map[string]string{"android": "Android", "ios": "iOS"}[s.platform]
	device := map[string]string{"tablet": "Tablet"}[e.DeviceClass]
	if device == "" {
		device = "Mobile"
	}
	install := e.InstallID
	if _, err := uuid.Parse(install); err != nil {
		install = id.String() // no install id: count the event, not a person
	}
	lib, libv := s.sdk, ""
	if i := strings.Index(lib, "/"); i > 0 {
		lib, libv = lib[:i], short(lib[i+1:], 32)
	}
	ev = store.Event{
		ID: id.String(), Event: e.Event, Timestamp: ts.UnixMilli(), ClientTimestamp: client.UnixMilli(), ReceivedAt: received.UnixMilli(),
		TsStatus: map[bool]string{true: "corrected", false: "ok"}[skew != 0], DeviceID: "m:" + install, SessionID: short(e.SessionID, 64),
		TrackingMode: "consent_free", AccountIDs: map[string]string{}, Properties: props, CountryCode: country, RegionCode: region, City: city,
		OS: os, OSVersion: short(clean(e.OSVersion), 16), DeviceType: device, Lib: lib, LibVersion: libv,
		IsBot: e.Debug, // debug builds stay out of every count; the Debug view reads them
	}
	if e.UserID != "" {
		ev.UserID = short(clean(e.UserID), 128)
	}
	return ev, ""
}

func (h *Handler) batch(w http.ResponseWriter, r *http.Request) {
	received := h.now()
	s := h.who(w, r)
	if s == nil {
		return
	}
	if h.killed(r.Context(), s.sdk) {
		w.Header().Set("X-Clearlook-Disable", "true")
		w.WriteHeader(202)
		return
	}
	raw, err := readBody(w, r, maxCompressed)
	if err != nil {
		problem(w, 413, "payload_too_large", "Send at most 500 KB compressed and 100 events a batch.", 0)
		return
	}
	var b struct {
		SentAt string     `json:"sent_at"`
		Events []Incoming `json:"events"`
	}
	if json.Unmarshal(raw, &b) != nil || b.Events == nil {
		problem(w, 400, "invalid_body", `The body needs {"sent_at", "events": [...]}.`, 0)
		return
	}
	if len(b.Events) > maxEvents {
		problem(w, 413, "payload_too_large", "Send at most 100 events a batch.", 0)
		return
	}
	if !h.take(s.pid, len(b.Events)) {
		problem(w, 429, "rate_limited", "Too many events at once. Retry shortly.", 10)
		return
	}
	// a phone clock more than 5 minutes off is corrected by the gap between its sent_at and now
	var skew time.Duration
	if sent, err := time.Parse(time.RFC3339Nano, b.SentAt); err == nil {
		if d := received.Sub(sent); d > 5*time.Minute || d < -5*time.Minute {
			skew = d
		}
	}
	country, region, city := h.Capture.Place(r)
	var rows []store.Event
	rejected := map[string]int{}
	for _, e := range b.Events {
		ev, why := h.event(e, s, country, region, city, skew, received)
		if why != "" {
			rejected[why]++
			continue
		}
		rows = append(rows, ev)
	}
	rows = h.fresh(r.Context(), rows)
	if err := h.Capture.Store(r.Context(), s.pid, rows); err != nil {
		if errors.Is(err, store.ErrFull) {
			problem(w, 429, "rate_limited", "The ingest queue is full.", 10)
			return
		}
		slog.Error("mobile: store", "err", err)
		problem(w, 503, "unavailable", "Try again shortly.", 30)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(202)
	json.NewEncoder(w).Encode(map[string]any{"accepted": len(rows), "rejected": rejected})
}

// fresh drops events already seen in the last 7 days (a resent batch counts once)
func (h *Handler) fresh(ctx context.Context, rows []store.Event) []store.Event {
	if len(rows) == 0 {
		return rows
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return rows
	}
	day := h.now().Format("2006-01-02")
	out := rows[:0]
	for _, ev := range rows {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO mobile_event_ids (id, day) VALUES (?, ?)`, ev.ID, day)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n == 1 {
			out = append(out, ev)
		}
	}
	tx.Commit()
	return out
}

// Sweep forgets event ids older than 7 days; run it daily.
func (h *Handler) Sweep(ctx context.Context) {
	h.DB.ExecContext(ctx, `DELETE FROM mobile_event_ids WHERE day < ?`, h.now().AddDate(0, 0, -7).Format("2006-01-02"))
}

func (h *Handler) Run(ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		h.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

/* ── remote config ── */

func (h *Handler) config(w http.ResponseWriter, r *http.Request) {
	s := h.who(w, r)
	if s == nil {
		return
	}
	cfg := map[string]any{"flush_interval_sec": 30, "network_sample": 0.1, "replay": map[string]any{"enabled": false, "sample": 0.1, "on_crash": true, "wifi_only": true}}
	var raw string
	if h.DB.QueryRowContext(r.Context(), `SELECT coalesce(json_extract(settings, '$.mobile'), '') FROM projects WHERE id = ?`, s.pid).Scan(&raw) == nil && raw != "" {
		var own map[string]any
		if json.Unmarshal([]byte(raw), &own) == nil {
			for k, v := range own {
				cfg[k] = v
			}
		}
	}
	if h.killed(r.Context(), s.sdk) {
		w.Header().Set("X-Clearlook-Disable", "true")
		cfg["disabled"] = true
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "max-age=86400")
	json.NewEncoder(w).Encode(cfg)
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return fmt.Sprintf("%x", s[:])
}

// assistantNames: the AI assistants an SDK may name as the source of an app open (Deep Links DL-45)
var assistantNames = map[string]bool{"siri": true, "chatgpt": true, "claude": true, "gemini": true, "perplexity": true, "copilot": true,
	"google_assistant": true, "alexa": true, "meta_ai": true, "other": true}

// assistantVias: how the platform passed it: an App Intent or Siri Shortcut (iOS), an App Action or
// another app's hand-off (Android), or the referrer of a Universal Link
var assistantVias = map[string]bool{"app_intent": true, "siri_shortcut": true, "app_action": true, "handoff": true, "referrer": true}

// actionRe: an App Intent or action's type name, OpenOrderIntent
var actionRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]{0,79}$`)
