package errors

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/ua"
	"github.com/google/uuid"
	"github.com/klauspost/compress/zstd"
)

const (
	maxCompressed   = 20 << 20
	maxDecompressed = 100 << 20
	maxEvent        = 1 << 20
)

// Capture serves the Sentry-compatible endpoints (PRD 14.2) on the capture listener.
type Capture struct {
	Meta  store.MetaStore
	Log   store.BatchLog
	Queue store.Queue
	Quota *quota.Meter // the shared instance's monthly limit (nil = none)
	// Visitor is the cookieless visitor hash analytics capture gives the same browser on the same
	// page that day (same salt, address and browser), so an error sent without a session tag still
	// links to its visit. nil = no link.
	Visitor func(ctx context.Context, pid int64, pageURL string, r *http.Request, at time.Time) string
	enc     *zstd.Encoder
}

func (c *Capture) Register(mux *http.ServeMux) {
	c.enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(2), zstd.WithWindowSize(1<<20), zstd.WithLowerEncoderMem(true))
	for _, p := range []string{"/api/{pid}/envelope/{$}", "/api/{pid}/store/{$}"} {
		mux.HandleFunc("POST "+p, c.handle)
		mux.HandleFunc("OPTIONS "+p, cors(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	}
}

func cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Add("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Encoding, X-Sentry-Auth, sentry-trace, baggage")
		w.Header().Set("Access-Control-Max-Age", "86400")
		h(w, r)
	}
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

var authKey = regexp.MustCompile(`sentry_key\s*=\s*([^,\s]+)`)

// key finds the public key: X-Sentry-Auth, then the query string, then the envelope's dsn (14.2).
func key(r *http.Request, envDSN string) string {
	if m := authKey.FindStringSubmatch(r.Header.Get("X-Sentry-Auth")); m != nil {
		return m[1]
	}
	if m := authKey.FindStringSubmatch(r.Header.Get("Authorization")); m != nil {
		return m[1]
	}
	if k := r.URL.Query().Get("sentry_key"); k != "" {
		return k
	}
	if envDSN != "" {
		if i := strings.Index(envDSN, "://"); i >= 0 {
			rest := envDSN[i+3:]
			if at := strings.IndexByte(rest, '@'); at > 0 {
				return strings.SplitN(rest[:at], ":", 2)[0] // a secret after ":" is accepted and ignored
			}
		}
	}
	return ""
}

func (c *Capture) handle(w http.ResponseWriter, r *http.Request) {
	cors(func(http.ResponseWriter, *http.Request) {})(w, r)
	received := time.Now().UnixMilli()
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		reply(w, 404, map[string]string{"detail": "unknown project"})
		return
	}
	if c.Queue.Depth() > 9000 {
		w.Header().Set("Retry-After", "5")
		reply(w, 429, map[string]string{"detail": "slow down"})
		return
	}
	body, err := readBody(w, r)
	if err != nil {
		reply(w, 413, map[string]string{"detail": err.Error()})
		return
	}

	var items [][]byte
	var envDSN, envID string
	skipped := map[string]int{}
	if strings.HasSuffix(r.URL.Path, "/store/") {
		items = [][]byte{body}
	} else {
		envDSN, envID, items, skipped, err = envelope(body)
		if err != nil {
			reply(w, 400, map[string]string{"detail": err.Error()})
			return
		}
	}
	if !c.allowed(r.Context(), pid, key(r, envDSN)) {
		reply(w, 401, map[string]string{"detail": "unknown or revoked key"})
		return
	}
	c.count(r.Context(), pid, skipped)
	if !c.Quota.Allow(r.Context(), pid, quota.Errors) {
		w.Header().Set("Retry-After", "3600")
		reply(w, 429, map[string]string{"detail": "quota_exceeded: this site's free error cap is reached for this month"})
		return
	}

	var evs []Event
	for _, it := range items {
		if len(it) > maxEvent {
			skipped["oversized"]++
			continue
		}
		e, err := Parse(it, received)
		if err != nil {
			skipped["unreadable"]++
			continue
		}
		if e.ID == "" {
			e.ID = first(envID, uuid.Must(uuid.NewV7()).String())
		}
		fillAgent(&e, r)
		if c.Visitor != nil && e.Tags["session_id"] == "" {
			if u, _ := e.Request["url"].(string); u != "" {
				e.DeviceID = c.Visitor(r.Context(), pid, u, r, time.UnixMilli(e.Timestamp))
			}
		}
		e.Scrub()
		evs = append(evs, e)
	}
	c.count(r.Context(), pid, map[string]int{"oversized": skipped["oversized"], "unreadable": skipped["unreadable"]})
	if len(evs) == 0 {
		reply(w, 200, map[string]string{"id": strings.ReplaceAll(envID, "-", "")})
		return
	}
	// over the cap: daily totals for 7 days, not stored
	if c.Quota.Mode(r.Context(), pid, quota.Errors) == quota.Totals {
		c.Quota.Count(r.Context(), pid, quota.Errors, "", len(evs))
		reply(w, 200, map[string]string{"id": strings.ReplaceAll(evs[0].ID, "-", "")})
		return
	}
	c.Quota.Add(r.Context(), pid, quota.Errors, len(evs))
	if err := c.store(r.Context(), pid, evs, received); err != nil {
		slog.Error("errors: store failed", "err", err)
		w.Header().Set("Retry-After", "5")
		reply(w, 503, map[string]string{"detail": "try again shortly"})
		return
	}
	reply(w, 200, map[string]string{"id": strings.ReplaceAll(evs[0].ID, "-", "")})
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	var rd io.Reader = http.MaxBytesReader(w, r.Body, maxCompressed)
	switch strings.ToLower(r.Header.Get("Content-Encoding")) {
	case "gzip", "x-gzip":
		gz, err := gzip.NewReader(rd)
		if err != nil {
			return nil, errBody("the body is not valid gzip")
		}
		rd = gz
	case "deflate":
		rd = flate.NewReader(rd)
	case "", "identity":
	default:
		return nil, errBody("send the body plain, gzip or deflate")
	}
	b, err := io.ReadAll(io.LimitReader(rd, maxDecompressed+1))
	if err != nil {
		return nil, errBody("the body could not be read or is over 20 MB")
	}
	if len(b) > maxDecompressed {
		return nil, errBody("the envelope is over 100 MB")
	}
	return b, nil
}

type errBody string

func (e errBody) Error() string { return string(e) }

// envelope reads the Sentry envelope format: a header line, then items of header line + payload.
// Payload length comes from the item header, else it runs to the next newline. Unknown item types
// are skipped and counted, never an error (14.2).
func envelope(b []byte) (dsn, eventID string, events [][]byte, skipped map[string]int, err error) {
	skipped = map[string]int{}
	br := bufio.NewReader(bytes.NewReader(b))
	line, e := br.ReadBytes('\n')
	if e != nil && len(line) == 0 {
		return "", "", nil, skipped, errBody("the envelope is empty")
	}
	var h struct {
		DSN     string `json:"dsn"`
		EventID string `json:"event_id"`
	}
	if json.Unmarshal(bytes.TrimSpace(line), &h) != nil {
		return "", "", nil, skipped, errBody("the envelope header is not JSON")
	}
	dsn, eventID = h.DSN, normaliseID(h.EventID)
	for {
		line, e := br.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			if e != nil {
				break
			}
			continue
		}
		var ih struct {
			Type   string `json:"type"`
			Length *int   `json:"length"`
		}
		if json.Unmarshal(line, &ih) != nil {
			return dsn, eventID, events, skipped, errBody("an item header is not JSON")
		}
		var payload []byte
		if ih.Length != nil {
			payload = make([]byte, *ih.Length)
			if _, err := io.ReadFull(br, payload); err != nil {
				return dsn, eventID, events, skipped, errBody("an item is shorter than its length")
			}
			br.ReadByte() // the newline after a payload is optional
		} else {
			payload, _ = br.ReadBytes('\n')
			payload = bytes.TrimRight(payload, "\n")
		}
		if ih.Type == "event" {
			events = append(events, payload)
		} else {
			skipped[ih.Type]++
		}
		if e != nil {
			break
		}
	}
	return dsn, eventID, events, skipped, nil
}

// allowed: the DSN key is one of the project's write keys (rotatable, several per project).
func (c *Capture) allowed(ctx context.Context, pid int64, k string) bool {
	if k == "" {
		return false
	}
	sum := sha256.Sum256([]byte(k))
	var one int
	err := c.Meta.DB().QueryRowContext(ctx, `SELECT 1 FROM api_keys WHERE key_hash = ? AND project_id = ? AND kind IN ('write','sentry_dsn') AND revoked_at IS NULL
		AND (expires_at IS NULL OR expires_at > strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		AND NOT EXISTS (SELECT 1 FROM projects pr JOIN organisations o ON o.id = pr.organisation_id WHERE pr.id = api_keys.project_id AND o.suspended_at IS NOT NULL)`, sum[:], pid).Scan(&one)
	return err == nil
}

func (c *Capture) count(ctx context.Context, pid int64, skipped map[string]int) {
	day := time.Now().UTC().Format("2006-01-02")
	for k, n := range skipped {
		if n == 0 {
			continue
		}
		c.Meta.DB().ExecContext(ctx, `INSERT INTO ingest_counters (project_id, kind, day, n) VALUES (?, ?, ?, ?) ON CONFLICT (project_id, kind, day) DO UPDATE SET n = n + excluded.n`, pid, k, day, n)
	}
}

// Ingest stores error events that arrived another way (app crashes), with the same caps.
func (c *Capture) Ingest(ctx context.Context, pid int64, evs []Event) error {
	if len(evs) == 0 || !c.Quota.Allow(ctx, pid, quota.Errors) {
		return nil
	}
	if c.Quota.Mode(ctx, pid, quota.Errors) == quota.Totals {
		c.Quota.Count(ctx, pid, quota.Errors, "", len(evs))
		return nil
	}
	if c.enc == nil {
		return errBody("errors capture is not registered")
	}
	c.Quota.Add(ctx, pid, quota.Errors, len(evs))
	return c.store(ctx, pid, evs, time.Now().UnixMilli())
}

func (c *Capture) store(ctx context.Context, pid int64, evs []Event, received int64) error {
	var nd bytes.Buffer
	enc := json.NewEncoder(&nd)
	for _, e := range evs {
		enc.Encode(e)
	}
	batchID := uuid.Must(uuid.NewV7()).String()
	at := time.UnixMilli(received).UTC().Format(time.RFC3339Nano)
	h := store.BatchHeader{BatchID: batchID, ProjectID: pid, Environment: "production", Kind: "errors", ReceivedAt: at, ItemCount: len(evs), Encoding: "ndjson+zstd", Endpoint: "/api/envelope"}
	loc, err := c.Log.Append(ctx, h, c.enc.EncodeAll(nd.Bytes(), nil))
	if err != nil {
		return err
	}
	if _, err := c.Meta.DB().ExecContext(ctx, `INSERT INTO batch_log_index (batch_id, project_id, environment, kind, location, item_count, received_at) VALUES (?, ?, 'production', 'errors', ?, ?, ?)`, batchID, pid, loc, len(evs), at); err != nil {
		return err
	}
	return c.Queue.Push(ctx, store.QueueMessage{BatchID: batchID, ProjectID: pid, Environment: "production", Kind: "errors", Location: loc, Count: len(evs)})
}

// fillAgent: browser SDKs leave the browser and system for the server to read from the user agent
// (Sentry does it on its side); so does Clearlook, from the event's own request headers or, failing
// that, the request that carried it. What an SDK sent itself is kept.
func fillAgent(e *Event, r *http.Request) {
	if e.Contexts == nil {
		e.Contexts = map[string]any{}
	}
	has := func(k string) bool {
		m, ok := e.Contexts[k].(map[string]any)
		return ok && fmt.Sprint(m["name"]) != "" && m["name"] != nil
	}
	if has("browser") && has("os") {
		return
	}
	agent := ""
	if h, ok := e.Request["headers"].(map[string]any); ok {
		for k, v := range h {
			if strings.EqualFold(k, "User-Agent") {
				agent, _ = v.(string)
			}
		}
	}
	if agent == "" && e.Platform == "javascript" {
		agent = r.UserAgent()
	}
	if agent == "" {
		return
	}
	a := ua.Parse(agent)
	if !has("browser") && a.Browser != "" {
		e.Contexts["browser"] = map[string]any{"name": a.Browser, "version": a.BrowserVersion}
	}
	if !has("os") && a.OS != "" {
		e.Contexts["os"] = map[string]any{"name": a.OS, "version": a.OSVersion}
	}
	if _, ok := e.Contexts["device"]; !ok && a.DeviceType != "" {
		e.Contexts["device"] = map[string]any{"family": a.DeviceType}
	}
}
