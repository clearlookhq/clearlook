package mobile

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/google/uuid"
)

/* Crashes (mobile PRD F2): a crash is written to disk on the phone when it happens and sent on the
 * next launch. It becomes an error event, so the errors pipeline groups it by its top in-app frames,
 * keeps the last 50 breadcrumbs, and alerts on a new issue; and a $crash (or $anr, $hang, $error)
 * analytics event, so crash-free users per release can be counted next to everyone else. */

type CrashFrame struct {
	Module   string `json:"module"`
	Function string `json:"function"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	InApp    bool   `json:"in_app"`
	Address  string `json:"address"`
	// iOS: the image the frame is in, for dSYM symbolication (dsym.go)
	ImageUUID string `json:"image_uuid"`
	ImageAddr string `json:"image_addr"`
}

type CrashIn struct {
	Incoming
	Type       string `json:"type"` // jvm, ndk, native, dart, js, oom, anr, hang, error
	Handled    bool   `json:"handled"`
	Test       bool   `json:"test"` // Clearlook.testCrash()
	DurationMS int    `json:"duration_ms"`
	Exceptions []struct {
		Type   string       `json:"type"`
		Value  string       `json:"value"`
		Frames []CrashFrame `json:"frames"` // innermost first, as Android prints them
	} `json:"exceptions"`
	Breadcrumbs []struct {
		TS       string         `json:"ts"`
		Category string         `json:"category"`
		Message  string         `json:"message"`
		Data     map[string]any `json:"data"`
	} `json:"breadcrumbs"`
	MemoryBucket string `json:"free_memory_bucket"`
}

var crashTypes = map[string]string{"jvm": "java", "anr": "java", "ndk": "native", "native": "native", "oom": "native", "hang": "cocoa", "dart": "dart", "js": "javascript", "error": "java"}

func (h *Handler) crash(w http.ResponseWriter, r *http.Request) {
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
	if !h.take(s.pid, 1) {
		problem(w, 429, "rate_limited", "Too many reports at once. Retry shortly.", 10)
		return
	}
	raw, err := readBody(w, r, 1<<20)
	if err != nil {
		problem(w, 413, "payload_too_large", "A crash report is at most 1 MB.", 0)
		return
	}
	var c CrashIn
	if json.Unmarshal(raw, &c) != nil || len(c.Exceptions) == 0 {
		problem(w, 400, "invalid_body", "A crash report needs at least one exception.", 0)
		return
	}
	platform, ok := crashTypes[c.Type]
	if !ok {
		problem(w, 400, "invalid_body", "type is one of jvm, ndk, native, dart, js, oom, anr, hang, error.", 0)
		return
	}
	if c.Event == "" {
		c.Event = map[string]string{"anr": "$anr", "hang": "$hang", "error": "$error"}[c.Type]
		if c.Event == "" {
			c.Event = "$crash"
		}
		if c.Handled && c.Event == "$crash" {
			c.Event = "$error"
		}
	}
	country, region, city := h.Capture.Place(r)
	// the analytics side: one $crash/$anr/$hang/$error event
	c.Props = map[string]any{"type": c.Type}
	if c.Test {
		c.Props["test"] = true
	}
	if c.DurationMS > 0 {
		c.Props["duration_ms"] = float64(c.DurationMS)
	}
	ev, why := h.event(c.Incoming, s, country, region, city, 0, received)
	if why != "" {
		problem(w, 400, "invalid_body", "The report's event fields are wrong: "+why, 0)
		return
	}
	fresh := h.fresh(r.Context(), []store.Event{ev})
	if len(fresh) == 0 {
		w.WriteHeader(202) // sent before
		return
	}
	// the errors side
	release := c.AppVersion
	if c.AppBuild != "" {
		release += " (" + c.AppBuild + ")"
	}
	level := "fatal"
	if c.Handled {
		level = "error"
	}
	handled := c.Handled
	e := errtrack.Event{
		ID: ev.ID, Timestamp: ev.Timestamp, ReceivedAt: received.UnixMilli(), Level: level, Platform: platform,
		Release: release, Environment: map[bool]string{true: "debug", false: "production"}[c.Debug], Handled: &handled,
		Tags: map[string]string{"app_version": short(c.AppVersion, 32), "app_build": short(c.AppBuild, 32), "os": ev.OS, "os_version": ev.OSVersion,
			"device_model": short(clean(c.Model), 64), "crash_type": c.Type, "app_id": s.app, "screen": short(clean(c.Screen), 128), "session_id": short(c.SessionID, 64),
			"ram_bucket": short(c.RAMBucket, 8), "free_memory_bucket": short(c.MemoryBucket, 8), "country": country},
		Contexts: map[string]any{
			"device": map[string]any{"model": short(clean(c.Model), 64), "class": c.DeviceClass, "ram": c.RAMBucket},
			"os":     map[string]any{"name": ev.OS, "version": ev.OSVersion},
			"app":    map[string]any{"id": s.app, "version": c.AppVersion, "build": c.AppBuild},
		},
		SDK:      map[string]any{"name": s.sdk},
		DeviceID: ev.DeviceID,
	}
	if c.Test {
		e.Tags["test"] = "1"
	}
	for k, v := range e.Tags {
		if v == "" {
			delete(e.Tags, k)
		}
	}
	// Sentry's order is outermost first; Android sends innermost first, so turn each chain around
	for i := len(c.Exceptions) - 1; i >= 0; i-- {
		x := c.Exceptions[i]
		ex := errtrack.Exception{Type: short(x.Type, 200), Value: clean(x.Value)}
		for j := len(x.Frames) - 1; j >= 0; j-- {
			f := x.Frames[j]
			ex.Frames = append(ex.Frames, errtrack.Frame{Module: short(f.Module, 300), Function: short(f.Function, 200), File: short(f.File, 200), Line: f.Line, Column: f.Column, InApp: f.InApp,
				Generated: AppleRef(f.ImageUUID, f.ImageAddr, f.Address)})
		}
		if len(ex.Frames) > 200 {
			ex.Frames = ex.Frames[len(ex.Frames)-200:]
		}
		e.Exceptions = append(e.Exceptions, ex)
	}
	for i, b := range c.Breadcrumbs {
		if i >= 50 {
			break
		}
		data, _ := cleanValue(b.Data, 0)
		e.Breadcrumbs = append(e.Breadcrumbs, map[string]any{"timestamp": b.TS, "category": short(b.Category, 32), "message": clean(b.Message), "data": data})
	}
	if t := e.Exceptions; len(t) > 0 {
		e.Message = t[len(t)-1].Type + ": " + t[len(t)-1].Value
	}
	e.Scrub()
	if err := h.Capture.Store(r.Context(), s.pid, fresh); err != nil {
		slog.Error("mobile: store crash event", "err", err)
	}
	if h.Crash != nil {
		if err := h.Crash(r.Context(), s.pid, e); err != nil {
			slog.Error("mobile: store crash", "err", err)
			problem(w, 503, "unavailable", "Try again shortly.", 30)
			return
		}
	}
	w.WriteHeader(202)
}

/* ── symbol files: a build step sends them with the project's secret upload token ── */

// NewUploadToken makes (or replaces) a project's upload token and returns it once.
func (h *Handler) NewUploadToken(ctx context.Context, pid int64) (string, error) {
	b := make([]byte, 24)
	rand.Read(b)
	tok := "cl_up_" + hex.EncodeToString(b)
	s := sha256.Sum256([]byte(tok))
	_, err := h.DB.ExecContext(ctx, `INSERT INTO mobile_upload_tokens (project_id, token_hash, hint, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET token_hash = excluded.token_hash, hint = excluded.hint, created_at = excluded.created_at`,
		pid, s[:], tok[len(tok)-4:], h.now().Format(time.RFC3339))
	return tok, err
}

func (h *Handler) tokenProject(ctx context.Context, tok string) int64 {
	if !strings.HasPrefix(tok, "cl_up_") {
		return 0
	}
	s := sha256.Sum256([]byte(tok))
	rows, err := h.DB.QueryContext(ctx, `SELECT project_id, token_hash FROM mobile_upload_tokens`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var hash []byte
		if rows.Scan(&pid, &hash) == nil && subtle.ConstantTimeCompare(hash, s[:]) == 1 {
			return pid
		}
	}
	return 0
}

var versionRe = regexp.MustCompile(`^[0-9A-Za-z._+-]{1,32}$`)

func (h *Handler) symbolPath(pid int64, sha string) string {
	return filepath.Join(h.Dir, "mobile-symbols", fmt.Sprint(pid), sha+".gz")
}

func (h *Handler) symbols(w http.ResponseWriter, r *http.Request) {
	tok := ""
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		tok = strings.TrimSpace(a[7:])
	}
	pid := h.tokenProject(r.Context(), tok)
	if pid == 0 {
		problem(w, 401, "invalid_token", "Send the project's upload token (cl_up_...) as a Bearer token. It is in the project's App settings.", 0)
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		problem(w, 400, "invalid_upload", "Send multipart form data: file, kind, app, version, build.", 0)
		return
	}
	kind, app, version, build := r.FormValue("kind"), r.FormValue("app"), r.FormValue("version"), r.FormValue("build")
	if kind == "" {
		kind = "proguard"
	}
	if kind == "flutter" {
		kind = "dsym" // Flutter's symbol files go into the same tables as dSYMs (flutter.go)
	}
	if kind == "dsym" && appRe.MatchString(app) && versionRe.MatchString(version) && (build == "" || versionRe.MatchString(build)) {
		h.UploadDsym(w, r, pid, app, version, build) // dsym.go
		return
	}
	if (kind != "proguard" && kind != "sourcemap") || !appRe.MatchString(app) || !versionRe.MatchString(version) || (build != "" && !versionRe.MatchString(build)) {
		problem(w, 400, "invalid_upload", "kind is proguard or sourcemap; app, version and build must be set.", 0)
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		problem(w, 400, "invalid_upload", "Send the mapping file in a field called file.", 0)
		return
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, 200<<20))
	if err != nil || len(body) == 0 {
		problem(w, 400, "invalid_upload", "The file could not be read.", 0)
		return
	}
	if bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
		if gz, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			if plain, err := io.ReadAll(io.LimitReader(gz, 400<<20)); err == nil {
				body = plain
			}
		}
	}
	if kind == "sourcemap" {
		// a React Native (Hermes) bundle's map: the errors pipeline's source maps, under the build's release
		bundle := r.FormValue("bundle")
		if bundle == "" {
			bundle = "index.android.bundle"
		}
		release := version
		if build != "" {
			release += " (" + build + ")"
		}
		if h.SaveMap == nil || !regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}\.bundle$`).MatchString(bundle) {
			problem(w, 400, "invalid_upload", "bundle is the bundle's file name, like index.android.bundle or main.jsbundle.", 0)
			return
		}
		if err := h.SaveMap(r.Context(), pid, body, release, bundle); err != nil {
			problem(w, 400, "invalid_upload", err.Error(), 0)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(map[string]any{"release": release, "bundle": bundle})
		return
	}
	m, err := ParseMapping(bytes.NewReader(body))
	if err != nil || len(m) == 0 {
		problem(w, 400, "invalid_upload", "That is not a ProGuard or R8 mapping file (build/outputs/mapping/release/mapping.txt).", 0)
		return
	}
	sha := sum(body)
	path := h.symbolPath(pid, sha)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		problem(w, 500, "unavailable", "Could not store the file.", 0)
		return
	}
	var gzb bytes.Buffer
	zw := gzip.NewWriter(&gzb)
	zw.Write(body)
	zw.Close()
	if err := os.WriteFile(path, gzb.Bytes(), 0o600); err != nil {
		problem(w, 500, "unavailable", "Could not store the file.", 0)
		return
	}
	var appID *int64
	var id int64
	if h.DB.QueryRowContext(r.Context(), `SELECT id FROM mobile_apps WHERE project_id = ? AND platform = 'android' AND bundle_id = ?`, pid, app).Scan(&id) == nil {
		appID = &id
	}
	sid := "sym_" + strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "")[:20]
	h.DB.ExecContext(r.Context(), `DELETE FROM mobile_symbols WHERE project_id = ? AND kind = ? AND version = ? AND build = ?`, pid, kind, version, build)
	h.DB.ExecContext(r.Context(), `INSERT INTO mobile_symbols (id, project_id, app_id, kind, version, build, sha256, size, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sid, pid, appID, kind, version, build, sha, len(body), h.now().Format(time.RFC3339))
	h.prune(r.Context(), pid)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(201)
	json.NewEncoder(w).Encode(map[string]any{"id": sid, "classes": len(m)})
}

// prune keeps the newest 20 builds' files per project, and none older than 180 days
func (h *Handler) prune(ctx context.Context, pid int64) {
	rows, err := h.DB.QueryContext(ctx, `SELECT id, sha256 FROM mobile_symbols WHERE project_id = ? AND (id NOT IN (SELECT id FROM mobile_symbols WHERE project_id = ? ORDER BY created_at DESC LIMIT 20) OR created_at < ?)`,
		pid, pid, h.now().AddDate(0, 0, -180).Format(time.RFC3339))
	if err != nil {
		return
	}
	var gone [][2]string
	for rows.Next() {
		var id, sha string
		if rows.Scan(&id, &sha) == nil {
			gone = append(gone, [2]string{id, sha})
		}
	}
	rows.Close()
	for _, g := range gone {
		h.DB.ExecContext(ctx, `DELETE FROM mobile_symbols WHERE id = ?`, g[0])
		var still int
		h.DB.QueryRowContext(ctx, `SELECT count(*) FROM mobile_symbols WHERE sha256 = ? AND project_id = ?`, g[1], pid).Scan(&still)
		if still == 0 {
			os.Remove(h.symbolPath(pid, g[1]))
		}
	}
}

/* ── symbolication: the errors worker calls this for every app crash ── */

var mapCache = struct {
	sync.Mutex
	m    map[string]Mapping
	keys []string
}{m: map[string]Mapping{}}

func (h *Handler) mapping(pid int64, sha string) Mapping {
	k := fmt.Sprint(pid, "/", sha)
	mapCache.Lock()
	if m, ok := mapCache.m[k]; ok {
		mapCache.Unlock()
		return m
	}
	mapCache.Unlock()
	f, err := os.Open(h.symbolPath(pid, sha))
	if err != nil {
		return nil
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	m, err := ParseMapping(gz)
	if err != nil {
		return nil
	}
	mapCache.Lock()
	mapCache.m[k] = m
	mapCache.keys = append(mapCache.keys, k)
	if len(mapCache.keys) > 4 { // a few parsed maps at most: they are big
		delete(mapCache.m, mapCache.keys[0])
		mapCache.keys = mapCache.keys[1:]
	}
	mapCache.Unlock()
	return m
}

// Native retraces an Android crash with its build's mapping; it returns what was missing.
func (h *Handler) Native(ctx context.Context, pid int64, e *errtrack.Event) (missing []string) {
	if AppleEvent(e) {
		return h.Dsym(ctx, pid, e) // iOS frames: dsym.go
	}
	if e.Platform != "java" || e.Tags["app_version"] == "" {
		return nil
	}
	version, build := e.Tags["app_version"], e.Tags["app_build"]
	var sha string
	if h.DB.QueryRowContext(ctx, `SELECT sha256 FROM mobile_symbols WHERE project_id = ? AND kind = 'proguard' AND version = ? AND (build = ? OR build = '') ORDER BY build = ? DESC LIMIT 1`,
		pid, version, build, build).Scan(&sha) != nil {
		if obfuscated(e) {
			return []string{"mapping for " + e.Release}
		}
		return nil
	}
	m := h.mapping(pid, sha)
	if m == nil {
		return []string{"mapping for " + e.Release}
	}
	m.RetraceEvent(e)
	h.DB.ExecContext(ctx, `UPDATE mobile_symbols SET last_used_at = ? WHERE project_id = ? AND sha256 = ?`, h.now().Format(time.RFC3339), pid, sha)
	return nil
}

// obfuscated: frames whose class names look renamed (a.b, a.b.c)
func obfuscated(e *errtrack.Event) bool {
	short := regexp.MustCompile(`^([a-z]{1,2}\.)+[a-zA-Z]{1,3}$`)
	for _, x := range e.Exceptions {
		for _, f := range x.Frames {
			if f.InApp && short.MatchString(f.Module) {
				return true
			}
		}
	}
	return false
}
