// Package push: alerts on your phone through the installed web app (PRD 28, IN-08).
//
//	keys      VAPID keys made on first use; the private key sealed in instance_settings
//	pairing   the desktop shows a QR code with a one-time link (10 minutes); the phone opens it,
//	          is signed in, taps "Allow notifications", and a test arrives; the desktop ticks
//	          "Phone connected" when the subscription lands
//	sending   a "push" channel names people; every phone they connected gets the alert. A phone
//	          that the push service says is gone (404/410) is forgotten
package push

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/links"
)

type Sealer interface {
	Seal(string) []byte
	Open([]byte) (string, error)
}

type Service struct {
	DB      *sql.DB
	Sealer  Sealer
	BaseURL string
	Secure  bool
	Who     func(*http.Request) int64

	mu              sync.Mutex
	public, private string
	// send replaces the network in tests
	send func(ctx context.Context, payload []byte, s *webpush.Subscription, o *webpush.Options) (*http.Response, error)
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// keys loads the VAPID pair, making it on first use.
func (s *Service) keys(ctx context.Context) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.public != "" {
		return s.public, s.private, nil
	}
	var pub string
	var sealed []byte
	err := s.DB.QueryRowContext(ctx, `SELECT (SELECT value FROM instance_settings WHERE key = 'vapid_public'), (SELECT value FROM instance_settings WHERE key = 'vapid_private')`).Scan(&pub, &sealed)
	if err == nil && pub != "" && len(sealed) > 0 {
		priv, err := s.Sealer.Open(sealed)
		if err != nil {
			return "", "", err
		}
		s.public, s.private = pub, priv
		return pub, priv, nil
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return "", "", err
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO instance_settings (key, value) VALUES ('vapid_public', ?), ('vapid_private', ?)`, pub, s.Sealer.Seal(priv)); err != nil {
		return "", "", err
	}
	s.public, s.private = pub, priv
	return pub, priv, nil
}

// Message is what a phone shows.
type Message struct {
	Title, Body, URL, Tag, AckURL string
	Critical                      bool
}

// Send delivers to every phone of these people; it reports how many took it.
func (s *Service) Send(ctx context.Context, userIDs []int64, m Message) (sent int, err error) {
	if len(userIDs) == 0 {
		return 0, errors.New("nobody to send to")
	}
	pub, priv, err := s.keys(ctx)
	if err != nil {
		return 0, err
	}
	ids, _ := json.Marshal(userIDs)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, endpoint, p256dh, auth FROM push_subscriptions WHERE user_id IN (SELECT value FROM json_each(?))`, string(ids))
	if err != nil {
		return 0, err
	}
	type sub struct {
		id int64
		s  webpush.Subscription
	}
	var subs []sub
	for rows.Next() {
		var x sub
		rows.Scan(&x.id, &x.s.Endpoint, &x.s.Keys.P256dh, &x.s.Keys.Auth)
		subs = append(subs, x)
	}
	rows.Close()
	if len(subs) == 0 {
		return 0, errors.New("no phone is connected yet; scan the QR code on the channel to connect one")
	}
	payload, _ := json.Marshal(map[string]any{"title": m.Title, "body": m.Body, "url": m.URL, "tag": m.Tag, "ack": m.AckURL, "critical": m.Critical})
	urgency := webpush.UrgencyNormal
	if m.Critical {
		urgency = webpush.UrgencyHigh
	}
	subject := "mailto:alerts@" + hostOf(s.BaseURL)
	if strings.HasPrefix(s.BaseURL, "https://") {
		subject = s.BaseURL
	}
	opts := &webpush.Options{Subscriber: subject, VAPIDPublicKey: pub, VAPIDPrivateKey: priv, TTL: 3600, Urgency: urgency, Topic: topic(m.Tag)}
	send := s.send
	if send == nil {
		send = webpush.SendNotificationWithContext
	}
	var last error
	for _, x := range subs {
		res, err := send(ctx, payload, &x.s, opts)
		if err != nil {
			last = err
			s.DB.ExecContext(ctx, `UPDATE push_subscriptions SET failures = failures + 1 WHERE id = ?`, x.id)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		res.Body.Close()
		switch {
		case res.StatusCode == 404 || res.StatusCode == 410: // the phone unsubscribed or the app was removed
			s.DB.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE id = ?`, x.id)
			last = fmt.Errorf("a phone was disconnected (%d)", res.StatusCode)
		case res.StatusCode >= 300:
			s.DB.ExecContext(ctx, `UPDATE push_subscriptions SET failures = failures + 1 WHERE id = ?`, x.id)
			last = fmt.Errorf("the push service answered %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
		default:
			sent++
			s.DB.ExecContext(ctx, `UPDATE push_subscriptions SET failures = 0, last_ok_at = ? WHERE id = ?`, now(), x.id)
		}
	}
	if sent == 0 {
		return 0, last
	}
	return sent, nil
}

// topic: push services collapse waiting messages with the same topic (max 32 URL-safe chars)
func topic(tag string) string {
	var b strings.Builder
	for _, r := range tag {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() == 32 {
			break
		}
	}
	return b.String()
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexAny(u, ":/"); i >= 0 {
		u = u[:i]
	}
	if !strings.Contains(u, ".") {
		return "localhost.invalid"
	}
	return u
}

/* ── HTTP ── */

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func (s *Service) Mount(mux *http.ServeMux, signedIn func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/push/key", signedIn(s.key))
	mux.HandleFunc("POST /api/push/subscribe", signedIn(s.subscribe))
	mux.HandleFunc("GET /api/push/devices", signedIn(s.devices))
	mux.HandleFunc("DELETE /api/push/devices/{id}", signedIn(s.forget))
	mux.HandleFunc("POST /api/push/pair", signedIn(s.pair))
	mux.HandleFunc("POST /api/auth/phone", s.phone) // the QR code's one-time link, from the phone
	mux.HandleFunc("GET /manifest.webmanifest", s.manifest)
}

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// manifest makes the app installable. On iPhone the Home Screen app keeps its own cookies, so the
// phone page asks for a manifest whose start address carries the pairing token: the token is then
// spent inside the installed app, which is where notifications are allowed.
func (s *Service) manifest(w http.ResponseWriter, r *http.Request) {
	start := "/"
	if t := r.URL.Query().Get("pair"); tokenRe.MatchString(t) {
		start = "/phone?t=" + t
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(map[string]any{
		"name": "Analytics", "short_name": "Analytics", "id": "/", "start_url": start, "scope": "/",
		"display": "standalone", "background_color": "#ffffff", "theme_color": "#ffffff",
		"icons": []map[string]string{
			{"src": "/icon-192.png", "sizes": "192x192", "type": "image/png"},
			{"src": "/icon-512.png", "sizes": "512x512", "type": "image/png"},
			{"src": "/icon-maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
			{"src": "/icon.svg", "sizes": "any", "type": "image/svg+xml"},
		},
	})
}

func (s *Service) key(w http.ResponseWriter, r *http.Request) {
	pub, _, err := s.keys(r.Context())
	if err != nil {
		reply(w, 500, problem("internal", "Push is not ready on this server."))
		return
	}
	reply(w, 200, map[string]string{"public_key": pub})
}

func (s *Service) subscribe(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Subscription webpush.Subscription `json:"subscription"`
		Device       string               `json:"device"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b) != nil || !strings.HasPrefix(b.Subscription.Endpoint, "https://") || b.Subscription.Keys.P256dh == "" || b.Subscription.Keys.Auth == "" {
		reply(w, 400, problem("invalid_subscription", "The browser's push details could not be read."))
		return
	}
	device := strings.TrimSpace(b.Device)
	if device == "" || len(device) > 60 {
		device = "Phone"
	}
	uid := s.Who(r)
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, device) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth, device = excluded.device, failures = 0`,
		uid, b.Subscription.Endpoint, b.Subscription.Keys.P256dh, b.Subscription.Keys.Auth, device); err != nil {
		reply(w, 500, problem("internal", "The phone could not be saved."))
		return
	}
	// the test the setup screen promises
	_, err := s.Send(r.Context(), []int64{uid}, Message{Title: "Phone connected", Body: "Alerts will arrive here.", URL: strings.TrimSuffix(s.BaseURL, "/") + "/", Tag: "connected"})
	if err != nil {
		reply(w, 502, problem("push_failed", "Saved, but the test did not arrive: "+err.Error()))
		return
	}
	reply(w, 201, map[string]bool{"ok": true})
}

func (s *Service) devices(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT id, device, created_at, coalesce(last_ok_at, ''), failures FROM push_subscriptions WHERE user_id = ? ORDER BY id`, s.Who(r))
	if err != nil {
		reply(w, 500, problem("internal", "Phones could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, fails int64
		var d, c, l string
		rows.Scan(&id, &d, &c, &l, &fails)
		out = append(out, map[string]any{"id": id, "device": d, "created_at": c, "last_ok_at": l, "failures": fails})
	}
	reply(w, 200, map[string]any{"devices": out})
}

func (s *Service) forget(w http.ResponseWriter, r *http.Request) {
	res, err := s.DB.ExecContext(r.Context(), `DELETE FROM push_subscriptions WHERE id = ? AND user_id = ?`, r.PathValue("id"), s.Who(r))
	if n, _ := rowsOf(res, err); n == 0 {
		reply(w, 404, problem("not_found", "That phone isn't connected."))
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// pair makes the QR code's link: it signs the phone in as you, once, within 10 minutes.
func (s *Service) pair(w http.ResponseWriter, r *http.Request) {
	tok := auth.Token(24)
	exp := time.Now().UTC().Add(10 * time.Minute)
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO push_pairings (token_hash, user_id, expires_at) VALUES (?, ?, ?)`, auth.Sha(tok), s.Who(r), exp.Format(time.RFC3339Nano)); err != nil {
		reply(w, 500, problem("internal", "The link could not be made."))
		return
	}
	link := strings.TrimSuffix(s.BaseURL, "/") + "/phone?t=" + tok
	qr, _ := links.SVG(link, links.QROptions{FG: "#18181b", BG: "#ffffff", Shape: "round", Level: "M"})
	reply(w, 200, map[string]any{"url": link, "qr_svg": string(qr), "expires_at": exp.Format(time.RFC3339)})
}

func (s *Service) phone(w http.ResponseWriter, r *http.Request) {
	var b struct{ T string }
	json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b)
	var uid int64
	err := s.DB.QueryRowContext(r.Context(), `UPDATE push_pairings SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ? RETURNING user_id`,
		now(), auth.Sha(b.T), now()).Scan(&uid)
	if err != nil {
		reply(w, 400, problem("pairing_expired", "This code was used or has expired. Show a new one on your computer."))
		return
	}
	if err := auth.StartSession(r.Context(), s.DB, w, r, uid, "phone", s.Secure); err != nil {
		reply(w, 500, problem("internal", "Signing in failed."))
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func rowsOf(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
