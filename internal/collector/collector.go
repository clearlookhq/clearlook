// Package collector is the app's side of "Your own Cloudflare" (PRD 3, 6): connecting a site's
// collector with its pairing code, keeping the key sealed, asking it signed questions, and
// disconnecting. The collector runs in the team's account; this server never holds a Cloudflare
// token and keeps no page views of a connected site.
package collector

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

// Service connects collectors and asks them questions.
type Service struct {
	DB      *sql.DB
	BaseURL string // this server's address, which the collector passes events on to
	Seal    func(string) []byte
	Open    func([]byte) (string, error)
	// WriteKey is the project's live snippet key, made when there is none
	WriteKey func(ctx context.Context, project, user int64) (string, error)
	UserID   func(*http.Request) int64
	// Local lets a collector on this machine connect (development: wrangler dev on localhost)
	Local  bool
	Client *http.Client

	mu   sync.Mutex
	keys map[int64]string // project → key, opened once
}

func (s *Service) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	if s.Local {
		return &http.Client{Timeout: 15 * time.Second}
	}
	return safehttp.Client(safehttp.Options{Timeout: 15 * time.Second, MaxRedirects: -1})
}

// KeyFor is a project's pairing key, hex ("" when it has no collector). Capture uses it to check
// events the collector passes on.
func (s *Service) KeyFor(ctx context.Context, project int64) string {
	s.mu.Lock()
	k, ok := s.keys[project]
	s.mu.Unlock()
	if ok {
		return k
	}
	var sealed []byte
	if s.DB.QueryRowContext(ctx, `SELECT key_sealed FROM project_collectors WHERE project_id = ?`, project).Scan(&sealed) == nil {
		k, _ = s.Open(sealed)
	}
	s.mu.Lock()
	if s.keys == nil {
		s.keys = map[int64]string{}
	}
	s.keys[project] = k
	s.mu.Unlock()
	return k
}

func (s *Service) forget(project int64) {
	s.mu.Lock()
	delete(s.keys, project)
	s.mu.Unlock()
}

// URLOf is a project's collector address ("" when none).
func (s *Service) URLOf(ctx context.Context, project int64) string {
	var u string
	s.DB.QueryRowContext(ctx, `SELECT url FROM project_collectors WHERE project_id = ?`, project).Scan(&u)
	return u
}

// collectorURL: an https address with no path (a workers.dev name or the team's own subdomain);
// plain http only on this machine in development
func (s *Service) collectorURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return "", errors.New("Paste the collector's address, like clearlook-collector.you.workers.dev.")
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"
	if u.Scheme != "https" && !(s.Local && local && u.Scheme == "http") {
		return "", errors.New("The collector's address must start with https://.")
	}
	return u.Scheme + "://" + u.Host, nil
}

// ErrCollector is a refusal from the collector itself, said in its words.
type ErrCollector struct {
	Status        int
	Code, Message string
}

func (e ErrCollector) Error() string { return e.Message }

// Connect trades the pairing code for the key and keeps it sealed; the site becomes a Cloudflare site.
func (s *Service) Connect(ctx context.Context, project, user int64, rawURL, code string) (map[string]any, error) {
	base, err := s.collectorURL(rawURL)
	if err != nil {
		return nil, ErrCollector{400, "invalid_url", err.Error()}
	}
	wk, err := s.WriteKey(ctx, project, user)
	if err != nil {
		return nil, err
	}
	var site string
	s.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), '') FROM projects WHERE id = ?`, project).Scan(&site)
	origins := []string{}
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		origins = append(origins, u.Scheme+"://"+u.Host)
	}
	body, _ := json.Marshal(map[string]any{"code": strings.TrimSpace(strings.ToLower(code)), "app_url": strings.TrimSuffix(s.BaseURL, "/"), "project_id": project, "write_key": wk, "origins": origins})
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/pair", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client().Do(req)
	if err != nil {
		return nil, ErrCollector{502, "unreachable", "Clearlook couldn't reach the collector at " + base + ". Check the address and that the deploy finished."}
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var out struct {
		Key, Version, Code, Message string
	}
	json.Unmarshal(raw, &out)
	if res.StatusCode != 200 || len(out.Key) != 64 {
		msg := out.Message
		if msg == "" {
			msg = fmt.Sprintf("The collector answered %d.", res.StatusCode)
		}
		return nil, ErrCollector{422, or(out.Code, "pair_failed"), msg}
	}
	if _, err := hex.DecodeString(out.Key); err != nil {
		return nil, ErrCollector{422, "pair_failed", "The collector sent back a key that isn't valid."}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_collectors (project_id, url, key_sealed, version, connected_by, connected_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET url = excluded.url, key_sealed = excluded.key_sealed, version = excluded.version, connected_by = excluded.connected_by, connected_at = excluded.connected_at`,
		project, base, s.Seal(out.Key), out.Version, user, now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET data_mode = 'cloudflare' WHERE id = ?`, project); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.forget(project)
	slog.Info("audit", "action", "collector_connected", "project_id", project, "user_id", user, "url", base)
	return map[string]any{"connected": true, "url": base, "version": out.Version}, nil
}

// Ask sends one signed question to a project's collector and returns its answer as JSON.
func (s *Service) Ask(ctx context.Context, project int64, question any) (json.RawMessage, int, error) {
	base, key := s.URLOf(ctx, project), s.KeyFor(ctx, project)
	if base == "" || key == "" {
		return nil, 0, ErrCollector{409, "no_collector", "This site has no Cloudflare collector connected."}
	}
	body, _ := json.Marshal(question)
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	nb := make([]byte, 16)
	rand.Read(nb)
	nonce := hex.EncodeToString(nb)
	sum := sha256.Sum256(body)
	msg := "POST\n/q\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])
	k, _ := hex.DecodeString(key)
	m := hmac.New(sha256.New, k)
	m.Write([]byte(msg))
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/q", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Clearlook-Ts", ts)
	req.Header.Set("X-Clearlook-Nonce", nonce)
	req.Header.Set("X-Clearlook-Sig", hex.EncodeToString(m.Sum(nil)))
	res, err := s.client().Do(req)
	if err != nil {
		return nil, 0, ErrCollector{502, "unreachable", "Clearlook couldn't reach your collector."}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return raw, res.StatusCode, err
}

// Disconnect tells the collector to forget the key (best effort), then forgets it here.
func (s *Service) Disconnect(ctx context.Context, project, user int64) error {
	s.Ask(ctx, project, map[string]string{"kind": "unpair"})
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM project_collectors WHERE project_id = ?`, project); err != nil {
		return err
	}
	s.DB.ExecContext(ctx, `UPDATE projects SET data_mode = 'hosted' WHERE id = ?`, project)
	s.forget(project)
	slog.Info("audit", "action", "collector_disconnected", "project_id", project, "user_id", user)
	return nil
}

/* ── the app's routes ── */

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	var c ErrCollector
	if errors.As(err, &c) {
		send(w, c.Status, map[string]string{"code": c.Code, "message": c.Message})
		return
	}
	slog.Error("collector", "err", err)
	send(w, 500, map[string]string{"code": "internal", "message": "Something went wrong connecting the collector."})
}

// Mount: GET (any member) the collector's state; POST connect and DELETE disconnect (admins).
func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/collector"
	mux.HandleFunc("GET "+p, guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		base := s.URLOf(r.Context(), pid(r))
		if base == "" {
			send(w, 200, map[string]any{"connected": false})
			return
		}
		out := map[string]any{"connected": true, "url": base}
		raw, status, err := s.Ask(r.Context(), pid(r), map[string]string{"kind": "health"})
		if err != nil || status != 200 {
			out["reachable"] = false
		} else {
			out["reachable"] = true
			out["health"] = json.RawMessage(raw)
		}
		send(w, 200, out)
	}))
	mux.HandleFunc("POST "+p, guard("admin", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ URL, Code string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b) != nil || b.URL == "" || b.Code == "" {
			send(w, 400, map[string]string{"code": "invalid_body", "message": "Paste the collector's address and its pairing code."})
			return
		}
		out, err := s.Connect(r.Context(), pid(r), s.UserID(r), b.URL, b.Code)
		if err != nil {
			fail(w, err)
			return
		}
		send(w, 200, out)
	}))
	mux.HandleFunc("DELETE "+p, guard("admin", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Disconnect(r.Context(), pid(r), s.UserID(r)); err != nil {
			fail(w, err)
			return
		}
		send(w, 200, map[string]any{"connected": false})
	}))
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
