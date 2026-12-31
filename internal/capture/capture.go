// Package capture is the write path (PRD 6.3, 8.13, 32.3):
//
//	1 key → 2 limits → 3 validate → 4 enrich, drop IP and raw UA → 5 batch log (fsync) →
//	6 queue pointer → 7 answer 200
//
// Nothing is acknowledged before it is stored. 429 and 503 mean nothing was stored, so the SDK
// retries with the same ids.
package capture

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"github.com/clearlookhq/clearlook/internal/releases"
	"github.com/clearlookhq/clearlook/internal/scrub"
	"github.com/clearlookhq/clearlook/internal/trusted"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/geo"
	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/shields"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/ua"
	"github.com/google/uuid"
	"github.com/klauspost/compress/zstd"
)

// Handler serves the capture endpoints.
type Handler struct {
	Meta       store.MetaStore
	Log        store.BatchLog
	Queue      store.Queue
	Salts      *Salts
	GeoHeader  string // trust a proxy's country header, e.g. CF-IPCountry
	QueueBound int
	Quota      *quota.Meter     // the shared instance's monthly limit (nil = none)
	Shields    *shields.Service // the project's own exclusion rules (PRD 9.9 layer 5); nil = none
	Geo        *geo.DB          // the IP's country when no proxy says (PRD 9.7); nil = none
	// Refused hears of an event refused for its origin (tracking health, DD-7); nil = nobody
	Refused func(project int64, origin string)
	// CollectorKey is a project's Cloudflare collector pairing key, hex (nil or "" = none), so
	// events it passes on keep the visitor's address, browser and country
	CollectorKey func(ctx context.Context, project int64) string
	// Flags answers PostHog SDKs' /decide/ and /flags/ (feature flags PRD FX-5); nil = no flags
	Flags func(ctx context.Context, project int64, ask FlagAsk) []FlagAnswer
	// Org names the organisation behind the visitor's network for a site with the company view on
	// ("" = none); only the name is kept, as $org, never the IP. nil = no company view
	Org func(ctx context.Context, project int64, ip, country string) string
	// Stored hears of every batch once it is safely queued (link webhooks, DL-22); it must return
	// at once and not keep rows. nil = nobody
	Stored func(project int64, rows []store.Event)

	keys   sync.Map // key hash → cachedKey
	enc    *zstd.Encoder
	encErr error
	once   sync.Once
}

type keyInfo struct {
	ProjectID      int64
	Mode           string
	AllowedOrigins []string
	// AllowedIPs: when set, only these senders (server-side keys)
	AllowedIPs []netip.Prefix
}

type cachedKey struct {
	info *keyInfo
	at   time.Time
}

type incoming struct {
	ID         string            `json:"id"`
	Event      string            `json:"event"`
	Timestamp  string            `json:"timestamp"`
	DeviceID   string            `json:"device_id"`
	SessionID  string            `json:"session_id"`
	UserID     *string           `json:"user_id"`
	Groups     map[string]string `json:"groups"`
	Properties json.RawMessage   `json:"properties"`
}

type batch struct {
	SentAt     string                          `json:"sent_at"`
	Historical bool                            `json:"historical"`
	WriteKey   string                          `json:"writeKey"`
	Lib        *struct{ Name, Version string } `json:"lib"`
	Events     []incoming                      `json:"events"`
}

// Register mounts the capture routes on mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("OPTIONS /v1/", h.preflight)
	mux.HandleFunc("POST /v1/b", h.batch)
	mux.HandleFunc("POST /v1/lead", h.lead)
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
}

func cors(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
	}
	w.Header().Add("Vary", "Origin")
}

func (h *Handler) preflight(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Content-Encoding, X-Sentry-Auth")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(204)
}

func problem(w http.ResponseWriter, status int, code, msg string, retryAfter int) {
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	countRejected(code, 1)
	writeJSON(w, status, map[string]any{"status": "error", "code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (h *Handler) batch(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	received := time.Now().UnixMilli()

	// 2. limits that need no body
	if h.QueueBound > 0 && h.Queue.Depth() >= h.QueueBound {
		problem(w, 429, "rate_limited", "The ingest queue is full.", 5)
		return
	}
	var body io.Reader = http.MaxBytesReader(w, r.Body, bodyBytes)
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(body)
		if err != nil {
			problem(w, 400, "invalid_body", "The body is not valid gzip.", 0)
			return
		}
		body = io.LimitReader(gz, bodyBytes*4)
	}
	raw, err := io.ReadAll(body)
	if err != nil {
		problem(w, 413, "payload_too_large", "The body is over 5 MB. Send smaller batches.", 0)
		return
	}
	var b batch
	if err := json.Unmarshal(raw, &b); err != nil {
		problem(w, 400, "invalid_body", "The body is not valid JSON.", 0)
		return
	}
	if b.Events == nil {
		problem(w, 400, "invalid_body", `The body needs an "events" array.`, 0)
		return
	}
	if len(b.Events) > eventsPerBatch {
		problem(w, 413, "payload_too_large", "Send at most 1000 events per batch.", 0)
		return
	}

	// 1. key: an unknown key is 401, never a silent 200
	key := keyFrom(r, b.WriteKey)
	if key == "" {
		noteBadKey(clientIP(r))
		problem(w, 401, "invalid_key", "Send your write key as a Bearer token or ?key=.", 0)
		return
	}
	info, err := h.lookup(r.Context(), key)
	if err != nil {
		slog.Error("capture: key lookup", "err", err)
		problem(w, 503, "unavailable", "Key lookup is unavailable. Retry shortly.", 5)
		return
	}
	if info == nil {
		noteBadKey(clientIP(r))
		problem(w, 401, "invalid_key", "This write key is unknown or revoked.", 0)
		return
	}
	r = h.fromCollector(r, info.ProjectID, raw)
	if code, msg := h.gate(r, info); code != "" {
		problem(w, 403, code, msg, 0)
		return
	}

	h.ingest(w, r, b, info, received)
}

// ingest validates, enriches, stores and queues a parsed batch for a known project, and writes the
// reply. The compatibility endpoints (PostHog, Plausible) translate into a batch and come here too.
func (h *Handler) ingest(w http.ResponseWriter, r *http.Request, b batch, info *keyInfo, received int64) {
	var err error
	// 3 + 4. validate and enrich; the IP and raw user agent stop here
	ip, country := h.where(r)
	// the state or province and city, when the server has a city file and it agrees on the country;
	// the city's position goes to geo_places once, for the Map
	var place geo.Place
	if h.Geo != nil {
		if p := h.Geo.Place(ip); p.Country == country {
			place = p
			h.rememberPlace(r.Context(), p)
		}
	}
	agentStr := agentOf(r)
	agent := ua.Parse(agentStr)
	org := ""
	if h.Org != nil && !agent.IsBot {
		org = h.Org(r.Context(), info.ProjectID, ip, country)
	}
	var rejected []rejection
	excluded := 0
	staged := make([]store.Event, 0, len(b.Events))
	for i, e := range b.Events {
		props, bad := validate(e, i, info.Mode)
		if bad != nil {
			rejected = append(rejected, *bad)
			continue
		}
		ts, client, status, ok := correctTimestamp(e.Timestamp, b.SentAt, received, b.Historical)
		if !ok {
			rejected = append(rejected, rejection{Index: i, ID: e.ID, Code: "timestamp_out_of_range", Message: "timestamp is before 2015-01-01 or unreadable"})
			continue
		}
		// secrets out before anything is stored (security PRD 3.3): page addresses lose secret
		// parameters and emails or tokens in their path, and any property named like a secret
		// (password, token, card…) is filtered whatever the sender is
		for _, k := range []string{"$current_url", "$referrer", "$pathname", "$initial_referrer"} {
			if s, ok := props[k].(string); ok {
				props[k] = scrub.URL(s)
			}
		}
		for k, v := range props {
			if !strings.HasPrefix(k, "$") && scrub.SecretKey(k) && v != nil && v != "" {
				props[k] = scrub.Filtered
			}
		}
		// the organisation is ours to say, never the sender's
		delete(props, "$org")
		if org != "" {
			props["$org"] = org
		}
		pageURL, _ := props["$current_url"].(string)
		host := ""
		if u, err := url.Parse(pageURL); err == nil && pageURL != "" {
			host = u.Hostname()
			if _, set := props["$pathname"]; !set {
				props["$pathname"] = u.Path
			}
		}
		// the project's shields: its office, a country, a staging path (WA-14); left out, only tallied
		if path, _ := props["$pathname"].(string); h.Shields.Match(r.Context(), info.ProjectID, shields.Hit{IP: ip, Country: country, Path: path, Host: host}) != 0 {
			excluded++
			countRejected("shielded", 1)
			continue
		}
		refStr, _ := props["$referrer"].(string)
		ref := referrerDomain(refStr, host)
		u := readUTM(pageURL)
		// an app's in-app browser with no referrer and no tags: credit the app, not "Direct"
		if ref == "" && u.source == "" && e.Event == "$pageview" {
			if d := inAppReferrer(agentStr); d != "" {
				ref = d
				props["$referrer_hint"] = "in-app"
			}
		}
		device := e.DeviceID
		mode := "identified"
		if device == "" {
			mode = "consent_free"
			if device, err = h.Salts.VisitorHash(r.Context(), info.ProjectID, pageURL, ip, agentStr, time.UnixMilli(ts)); err != nil {
				problem(w, 503, "unavailable", "Could not store events right now. Retry shortly.", 5)
				return
			}
		}
		ev := store.Event{
			ID: e.ID, Event: e.Event, Timestamp: ts, ClientTimestamp: client, ReceivedAt: received, TsStatus: status,
			DeviceID: device, SessionID: e.SessionID, TrackingMode: mode, AccountIDs: e.Groups, Properties: props,
			CountryCode: country, RegionCode: place.Region, City: place.City, Browser: agent.Browser, BrowserVersion: agent.BrowserVersion, OS: agent.OS,
			OSVersion: agent.OSVersion, DeviceType: agent.DeviceType, IsBot: agent.IsBot, ReferrerDomain: ref,
			UTMSource: u.source, UTMMedium: u.medium, UTMCampaign: u.campaign,
		}
		if e.Event == "$verify" || e.Event == "$script_inventory" {
			// a setup test (platform verify, PRD 34.5.5) or a page's script list (31.6.7): stored for
			// their own readers, left out of every count like bots
			ev.IsBot = true
		}
		if agent.IsBot {
			countRejected("bot", 1) // stored, marked, left out of every count
		}
		if e.UserID != nil {
			ev.UserID = *e.UserID
		}
		if e.Event == "$pageview" {
			ev.Channel = channel(ref, u)
		}
		if ev.AccountIDs == nil {
			ev.AccountIDs = map[string]string{}
		}
		if b.Lib != nil {
			ev.Lib, ev.LibVersion = b.Lib.Name, b.Lib.Version
		}
		staged = append(staged, ev)
	}
	for _, x := range rejected {
		countRejected(x.Code, 1)
	}
	if len(staged) == 0 && len(rejected) > 0 {
		writeJSON(w, 400, map[string]any{"status": "error", "code": "all_events_invalid", "rejected": rejected})
		return
	}

	// the site's free event cap ("Your own Cloudflare" PRD 7.2): over it, daily totals for 7 days, then paused
	switch h.Quota.Mode(r.Context(), info.ProjectID, quota.Events) {
	case quota.Paused:
		if len(staged) > 0 {
			problem(w, 429, "quota_exceeded", "This site's free event cap is reached for this month. "+quota.Upsell, 3600)
			return
		}
	case quota.Totals:
		for _, ev := range staged {
			h.Quota.Count(r.Context(), info.ProjectID, quota.Events, ev.Event, 1)
		}
		writeJSON(w, 200, map[string]any{"status": "ok", "accepted": len(staged) + excluded, "detail": "totals_only"})
		return
	}
	// a release the script names, recorded the first time it's seen (go-to-market PRD 4, R-2)
	for _, ev := range staged {
		if v, ok := ev.Properties["$release"].(string); ok && v != "" {
			releases.FirstSeen(r.Context(), h.Meta.DB(), info.ProjectID, v, "script")
		}
	}
	// 5 + 6. store, then queue; only then 200
	if len(staged) > 0 {
		batchID := uuid.Must(uuid.NewV7()).String()
		if err := h.store(r.Context(), batchID, info.ProjectID, staged, received); err != nil {
			slog.Error("capture: store or enqueue failed", "err", err)
			if errors.Is(err, store.ErrFull) {
				problem(w, 429, "rate_limited", "The ingest queue is full.", 5)
				return
			}
			problem(w, 503, "unavailable", "Could not store events right now. Retry shortly.", 5)
			return
		}
	}
	h.Quota.Add(r.Context(), info.ProjectID, quota.Events, len(staged))
	// left-out hits count as accepted: the sender did nothing wrong and must not retry
	resp := map[string]any{"status": "ok", "accepted": len(staged) + excluded}
	if len(rejected) > 0 {
		resp["rejected"] = rejected
	}
	writeJSON(w, 200, resp)
}

func (h *Handler) store(ctx context.Context, batchID string, projectID int64, rows []store.Event, received int64) error {
	var nd bytes.Buffer
	enc := json.NewEncoder(&nd)
	for _, e := range rows {
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	h.once.Do(func() {
		h.enc, h.encErr = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(2), zstd.WithWindowSize(1<<20), zstd.WithLowerEncoderMem(true))
	})
	if h.encErr != nil {
		return h.encErr
	}
	payload := h.enc.EncodeAll(nd.Bytes(), nil)
	at := time.UnixMilli(received).UTC().Format(time.RFC3339Nano)
	hdr := store.BatchHeader{BatchID: batchID, ProjectID: projectID, Environment: "production", Kind: "events", ReceivedAt: at, ItemCount: len(rows), Encoding: "ndjson+zstd", Endpoint: "/v1/b"}
	loc, err := h.Log.Append(ctx, hdr, payload)
	if err != nil {
		return err
	}
	if _, err := h.Meta.DB().ExecContext(ctx, `INSERT INTO batch_log_index (batch_id, project_id, environment, kind, location, item_count, received_at) VALUES (?, ?, ?, 'events', ?, ?, ?)`,
		batchID, projectID, "production", loc, len(rows), at); err != nil {
		return err
	}
	if err := h.Queue.Push(ctx, store.QueueMessage{BatchID: batchID, ProjectID: projectID, Environment: "production", Kind: "events", Location: loc, Count: len(rows)}); err != nil {
		return err
	}
	if h.Stored != nil {
		h.Stored(projectID, rows)
	}
	return nil
}

func (h *Handler) lookup(ctx context.Context, key string) (*keyInfo, error) {
	sum := sha256.Sum256([]byte(key))
	hk := string(sum[:])
	if c, ok := h.keys.Load(hk); ok && time.Since(c.(cachedKey).at) < time.Minute {
		return c.(cachedKey).info, nil
	}
	var pid int64
	var mode string
	var origins, ips sql.NullString
	err := h.Meta.DB().QueryRowContext(ctx, `
		SELECT k.project_id, p.tracking_mode_default, k.allowed_origins, k.allowed_ips FROM api_keys k JOIN projects p ON p.id = k.project_id
		JOIN organisations o ON o.id = p.organisation_id
		WHERE k.key_hash = ? AND k.kind = 'write' AND k.revoked_at IS NULL AND o.suspended_at IS NULL
		  AND (k.expires_at IS NULL OR k.expires_at > strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, sum[:]).Scan(&pid, &mode, &origins, &ips)
	if errors.Is(err, sql.ErrNoRows) {
		h.keys.Store(hk, cachedKey{info: nil, at: time.Now()})
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	info := &keyInfo{ProjectID: pid, Mode: mode}
	if origins.Valid {
		json.Unmarshal([]byte(origins.String), &info.AllowedOrigins)
	}
	if ips.Valid {
		var list []string
		json.Unmarshal([]byte(ips.String), &list)
		for _, x := range list {
			if p, err := ParseIPRule(x); err == nil {
				info.AllowedIPs = append(info.AllowedIPs, p)
			}
		}
	}
	h.keys.Store(hk, cachedKey{info: info, at: time.Now()})
	return info, nil
}

// Forget drops cached keys after a key is revoked or rotated.
func (h *Handler) Forget() { h.keys.Range(func(k, _ any) bool { h.keys.Delete(k); return true }) }

func keyFrom(r *http.Request, bodyKey string) string {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(a[7:])
	}
	if k := r.URL.Query().Get("key"); k != "" {
		return k
	}
	return bodyKey
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Store writes events made inside the binary (link clicks) through the same path as capture:
// batch log, index, queue. Nothing is counted twice: the worker's append is idempotent per batch.
func (h *Handler) Store(ctx context.Context, projectID int64, rows []store.Event) error {
	if len(rows) == 0 {
		return nil
	}
	switch h.Quota.Mode(ctx, projectID, quota.Events) {
	case quota.Paused:
		return nil // past the cap a link still redirects; the click is not kept
	case quota.Totals:
		for _, ev := range rows {
			h.Quota.Count(ctx, projectID, quota.Events, ev.Event, 1)
		}
		return nil
	}
	h.Quota.Add(ctx, projectID, quota.Events, len(rows))
	return h.store(ctx, uuid.Must(uuid.NewV7()).String(), projectID, rows, time.Now().UnixMilli())
}

// ProjectForKey checks a write key for another ingest path (replay chunks, SDK config) and its
// allowed origins; 0 means the key is unknown, revoked or not allowed from this origin.
func (h *Handler) ProjectForKey(r *http.Request, key string) (int64, error) {
	info, err := h.lookup(r.Context(), key)
	if err != nil || info == nil {
		return 0, err
	}
	if code, _ := h.gate(r, info); code != "" {
		return 0, nil
	}
	return info.ProjectID, nil
}

// where is the visitor's address and country. Forwarding headers and a proxy's country header count
// only from a proxy the operator trusts (clientip), so a visitor can't choose their own country.
func (h *Handler) where(r *http.Request) (ip, country string) {
	if f, ok := forwardedOf(r); ok {
		if f.country == "" {
			f.country = h.Geo.Country(f.ip)
		}
		return f.ip, f.country
	}
	ip = clientIP(r)
	if h.GeoHeader != "" && clientip.FromTrustedProxy(r) {
		country = strings.ToUpper(firstN(r.Header.Get(h.GeoHeader), 2))
	}
	if country == "" {
		country = trusted.Country(r.Context())
	}
	if country == "" {
		country = h.Geo.Country(ip)
	}
	return ip, country
}

var knownPlaces sync.Map

// rememberPlace keeps where a city is (first sighting only; a few bytes per city)
func (h *Handler) rememberPlace(ctx context.Context, p geo.Place) {
	if p.City == "" || (p.Lat == 0 && p.Lon == 0) || h.Meta == nil {
		return
	}
	key := p.Country + "|" + p.Region + "|" + p.City
	if _, seen := knownPlaces.LoadOrStore(key, true); seen {
		return
	}
	h.Meta.DB().ExecContext(ctx, `INSERT OR IGNORE INTO geo_places (country, region, city, lat, lon) VALUES (?, ?, ?, ?, ?)`, p.Country, p.Region, p.City, p.Lat, p.Lon)
}

func (h *Handler) refused(project int64, origin string) {
	if h.Refused != nil {
		h.Refused(project, origin)
	}
}

// gate applies a key's allowed origins (wildcards like https://*.example.com or *.example.com) and
// allowed sender addresses; a refusal is counted for tracking health (an address never is: only
// that one was outside the list)
func (h *Handler) gate(r *http.Request, info *keyInfo) (code, msg string) {
	if origin := r.Header.Get("Origin"); len(info.AllowedOrigins) > 0 && origin != "" && !OriginAllowed(info.AllowedOrigins, origin) {
		h.refused(info.ProjectID, origin)
		return "origin_not_allowed", "Origin " + origin + " is not allowed for this key."
	}
	if len(info.AllowedIPs) > 0 {
		ip, err := netip.ParseAddr(clientIP(r))
		ok := false
		if err == nil {
			ip = ip.Unmap()
			for _, p := range info.AllowedIPs {
				ok = ok || p.Contains(ip)
			}
		}
		if !ok {
			h.refused(info.ProjectID, "(a sender outside the key's IP allowlist)")
			return "ip_not_allowed", "This address is not on the key's IP allowlist."
		}
	}
	return "", ""
}

// OriginAllowed matches an Origin header against a key's list: exact, or a wildcard subdomain
// (https://*.example.com for that scheme, *.example.com for any); the wildcard never matches the
// bare domain or a lookalike (evilexample.com)
func OriginAllowed(list []string, origin string) bool {
	scheme, host, _ := strings.Cut(origin, "://")
	host = strings.ToLower(host)
	for _, a := range list {
		a = strings.TrimSuffix(strings.TrimSpace(a), "/")
		if a == origin {
			return true
		}
		ws, wh, hasScheme := strings.Cut(a, "://")
		if !hasScheme {
			ws, wh = "", a
		}
		suf, ok := strings.CutPrefix(strings.ToLower(wh), "*.")
		if !ok || (ws != "" && ws != scheme) {
			continue
		}
		h, _, _ := strings.Cut(host, ":")
		if strings.HasSuffix(h, "."+suf) {
			return true
		}
	}
	return false
}

// ParseIPRule reads one allowlist entry: an address (1.2.3.4, 2001:db8::1) or a CIDR range
func ParseIPRule(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}
