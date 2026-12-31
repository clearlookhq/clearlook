package links

/* ─────────────────────────────────────────────────────────
 * LINK WEBHOOKS (Deep Links PRD DL-21, DL-22)
 *   add       POST   /api/v1/webhooks {url, events}  → the signing secret, shown once
 *   list      GET    /api/v1/webhooks
 *   change    PATCH  /api/v1/webhooks/{wid} {url?, events?}
 *   remove    DELETE /api/v1/webhooks/{wid}
 *   test      POST   /api/v1/webhooks/{wid}/test {event} → a sample, marked "test": true
 *   log       GET    /api/v1/webhooks/{wid}/deliveries
 *   again     POST   /api/v1/webhooks/{wid}/deliveries/{did}/retry
 *   events    link.click, link.install, link.first_open, link.conversion, referral.qualified,
 *             link.health_failed (what each means: webhook_events.go)
 *   signed    Standard Webhooks: webhook-id, webhook-timestamp, webhook-signature (v1, HMAC
 *             SHA-256 of "id.timestamp.body" with the secret), the same as alert webhooks
 *   retried   5 more times after the first try: 1 min, 5 min, 30 min, 2 h, 6 h; a 404, 410
 *             or a refused address stops at once; the same webhook-id every time, so the
 *             receiver can drop repeats
 *   outbox    every delivery is a row first (link_webhook_deliveries), so a restart loses none
 * ───────────────────────────────────────────────────────── */

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

// WebhookEvents are the events a link webhook can ask for.
var WebhookEvents = []string{"link.click", "link.install", "link.first_open", "link.conversion", "referral.qualified", "link.health_failed"}

var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

const maxWebhooks = 10

// Emit queues an event for every webhook of the project that asked for it.
func (s *Service) Emit(ctx context.Context, project int64, event string, data map[string]any) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, events FROM link_webhooks WHERE project_id = ? AND deleted_at IS NULL`, project)
	if err != nil {
		return
	}
	var hooks []string
	for rows.Next() {
		var id, evs string
		if rows.Scan(&id, &evs) != nil {
			continue
		}
		var list []string
		json.Unmarshal([]byte(evs), &list)
		for _, e := range list {
			if e == event || e == "*" {
				hooks = append(hooks, id)
				break
			}
		}
	}
	rows.Close()
	t := now()
	for _, h := range hooks {
		id := "msg_" + randHex(12)
		body, _ := json.Marshal(map[string]any{"type": event, "id": id, "project_id": project, "created_at": iso(t), "data": data})
		s.db().ExecContext(ctx, `INSERT INTO link_webhook_deliveries (id, webhook_id, project_id, event, body, next_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, h, project, event, string(body), iso(t), iso(t))
	}
	if len(hooks) > 0 {
		select {
		case s.hookPoke <- struct{}{}:
		default:
		}
	}
}

// RunWebhooks delivers what is due, every 15 seconds and whenever something is queued.
func (s *Service) RunWebhooks(ctx context.Context) {
	if s.hookPoke == nil {
		s.hookPoke = make(chan struct{}, 1)
	}
	s.loadSubs(ctx)
	go s.drainEmits(ctx)
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		s.DeliverDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.hookPoke:
		}
	}
}

var hookClient = safehttp.Client(safehttp.Options{Timeout: 10 * time.Second, MaxRedirects: -1})

// DeliverDue sends every delivery whose time has come, oldest first.
func (s *Service) DeliverDue(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT d.id, d.webhook_id, d.event, d.body, d.attempts, h.url, h.secret, h.deleted_at IS NOT NULL
		FROM link_webhook_deliveries d JOIN link_webhooks h ON h.id = d.webhook_id
		WHERE d.status = 'pending' AND d.next_at <= ? ORDER BY d.next_at LIMIT 50`, iso(now()))
	if err != nil {
		return
	}
	type due struct {
		id, hook, event, body, url string
		secret                     []byte
		attempts                   int
		gone                       bool
	}
	var list []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.id, &d.hook, &d.event, &d.body, &d.attempts, &d.url, &d.secret, &d.gone) == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		if d.gone {
			s.db().ExecContext(ctx, `UPDATE link_webhook_deliveries SET status = 'failed', last_error = 'the webhook was removed' WHERE id = ?`, d.id)
			continue
		}
		secret, err := s.openSecret(d.secret)
		code, sendErr := 0, err
		if err == nil {
			code, sendErr = s.post(ctx, d.url, d.id, secret, d.body)
		}
		n := d.attempts + 1
		t := iso(now())
		if sendErr == nil {
			s.db().ExecContext(ctx, `UPDATE link_webhook_deliveries SET status = 'delivered', attempts = ?, last_code = ?, last_error = NULL, delivered_at = ? WHERE id = ?`, n, code, t, d.id)
			s.db().ExecContext(ctx, `UPDATE link_webhooks SET last_status = 'delivered', last_at = ? WHERE id = ?`, t, d.hook)
			continue
		}
		// a 404 or 410, a blocked address, or a test (Send test answers at once) is not tried again
		permanent := code == 404 || code == 410 || safehttp.Blocked(sendErr) || strings.HasPrefix(d.id, testPrefix)
		msg := sendErr.Error()
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if permanent || n > len(retryAfter) {
			s.db().ExecContext(ctx, `UPDATE link_webhook_deliveries SET status = 'failed', attempts = ?, last_code = ?, last_error = ? WHERE id = ?`, n, code, msg, d.id)
		} else {
			s.db().ExecContext(ctx, `UPDATE link_webhook_deliveries SET attempts = ?, last_code = ?, last_error = ?, next_at = ? WHERE id = ?`, n, code, msg, iso(now().Add(retryAfter[n-1])), d.id)
		}
		s.db().ExecContext(ctx, `UPDATE link_webhooks SET last_status = 'failed', last_at = ? WHERE id = ?`, t, d.hook)
		slog.Info("link webhook not delivered", "webhook", d.hook, "event", d.event, "attempt", n, "code", code)
	}
}

// post sends one delivery, signed (Standard Webhooks)
func (s *Service) post(ctx context.Context, to, id, secret, body string) (int, error) {
	ts := strconv.FormatInt(now().Unix(), 10)
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "." + body))
	req, err := http.NewRequestWithContext(ctx, "POST", to, bytes.NewReader([]byte(body)))
	if err != nil {
		return 0, errors.New("the address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Clearlook-Webhooks/1.0")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", ts)
	req.Header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	c := s.HookClient
	if c == nil {
		c = hookClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, plainSendErr(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	said := strings.Join(strings.Fields(string(raw)), " ")
	if len(said) > 160 {
		said = said[:160] + "…"
	}
	msg := fmt.Sprintf("Your server answered %d. Answer with any 2xx once the event is taken.", resp.StatusCode)
	if resp.StatusCode == 404 || resp.StatusCode == 410 {
		msg = fmt.Sprintf("Your server answered %d: nothing takes POST at that address. Check the path; this delivery is not tried again.", resp.StatusCode)
	}
	if said != "" {
		msg += " It said: " + said
	}
	return resp.StatusCode, errors.New(msg)
}

// plainSendErr says what went wrong sending, in words a person can act on (P7)
func plainSendErr(err error) error {
	if safehttp.Blocked(err) {
		return fmt.Errorf("That address is private or local, so it can't be reached from here: %w", err)
	}
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var op *net.OpError
	switch {
	case errors.As(err, &dns):
		return errors.New("Your server's name didn't resolve (" + dns.Name + "). Check the address is spelled right and its DNS is live.")
	case errors.As(err, &cert):
		return errors.New("Your server's https certificate isn't valid for that name. Renew it or fix the name it was issued for.")
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return errors.New("Your server didn't answer within 10 seconds. Take the event, answer 2xx, then do the work.")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("Nothing is listening at that address. Check your server is running and the port is open.")
	case errors.As(err, &op):
		return errors.New("Couldn't connect to your server: " + op.Err.Error() + ".")
	}
	return errors.New("Couldn't reach your server: " + err.Error())
}

func (s *Service) sealSecret(v string) []byte {
	if s.Seal != nil {
		return s.Seal(v)
	}
	return []byte(v)
}

func (s *Service) openSecret(b []byte) (string, error) {
	if s.Open != nil {
		return s.Open(b)
	}
	return string(b), nil
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return fmt.Sprintf("%x", b)
}

/* ── the API ── */

func (a *API) mountWebhooks(mux *http.ServeMux, guard Guard) {
	v := func(need string, h http.HandlerFunc) http.HandlerFunc { return a.v1Project(guard(need, h)) }
	mux.HandleFunc("POST /api/v1/webhooks", v("admin", a.addWebhook))
	mux.HandleFunc("GET /api/v1/webhooks", v("viewer", a.listWebhooks))
	mux.HandleFunc("PATCH /api/v1/webhooks/{wid}", v("admin", a.changeWebhook))
	mux.HandleFunc("DELETE /api/v1/webhooks/{wid}", v("admin", a.removeWebhook))
	mux.HandleFunc("POST /api/v1/webhooks/{wid}/test", v("admin", a.testWebhook))
	mux.HandleFunc("GET /api/v1/webhooks/{wid}/deliveries", v("viewer", a.webhookLog))
	mux.HandleFunc("POST /api/v1/webhooks/{wid}/deliveries/{did}/retry", v("admin", a.retryDelivery))
	p := "/api/projects/{id}/link-webhooks"
	mux.HandleFunc("POST "+p, guard("admin", a.addWebhook))
	mux.HandleFunc("GET "+p, guard("viewer", a.listWebhooks))
	mux.HandleFunc("PATCH "+p+"/{wid}", guard("admin", a.changeWebhook))
	mux.HandleFunc("DELETE "+p+"/{wid}", guard("admin", a.removeWebhook))
	mux.HandleFunc("POST "+p+"/{wid}/test", guard("admin", a.testWebhook))
	mux.HandleFunc("GET "+p+"/{wid}/deliveries", guard("viewer", a.webhookLog))
	mux.HandleFunc("POST "+p+"/{wid}/deliveries/{did}/retry", guard("admin", a.retryDelivery))
}

func (a *API) addWebhook(w http.ResponseWriter, r *http.Request) {
	p := pid(r)
	var in struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in)
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		send(w, 400, problem("invalid_url", "Send url: an https address on your server that accepts POST, like https://api.yourapp.com/clearlook.", "url"))
		return
	}
	if err := safehttp.CheckURL(u, false); err != nil {
		send(w, 400, problem("invalid_url", err.Error(), "url"))
		return
	}
	if len(in.Events) == 0 {
		send(w, 400, problem("invalid_event", "Send events: one or more of "+strings.Join(WebhookEvents, ", ")+".", "events"))
		return
	}
	if bad := unknownEvent(in.Events); bad != "" {
		send(w, 400, problem("invalid_event", bad+" isn't an event. Pick from: "+strings.Join(WebhookEvents, ", ")+".", "events"))
		return
	}
	in.Events = dedupe(in.Events)
	var n int
	a.db().QueryRowContext(r.Context(), `SELECT COUNT(*) FROM link_webhooks WHERE project_id = ? AND deleted_at IS NULL`, p).Scan(&n)
	if n >= maxWebhooks {
		send(w, 409, problem("too_many", "A project can have "+strconv.Itoa(maxWebhooks)+" link webhooks. Remove one first."))
		return
	}
	b := make([]byte, 24)
	rand.Read(b)
	secret := "whsec_" + base64.StdEncoding.EncodeToString(b)
	id := newID("wh_")
	evs, _ := json.Marshal(in.Events)
	t := iso(now())
	if _, err := a.db().ExecContext(r.Context(), `INSERT INTO link_webhooks (id, project_id, url, events, secret, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, p, u.String(), string(evs), a.S.sealSecret(secret), t); err != nil {
		send(w, 503, problem("unavailable", "Couldn't add the webhook right now. Try again in a moment."))
		return
	}
	a.S.loadSubs(r.Context())
	send(w, 201, map[string]any{"id": id, "url": u.String(), "events": in.Events, "created_at": t, "secret": secret,
		"note": "Keep the secret: it is shown once. Check each delivery's webhook-signature with it (Standard Webhooks)."})
}

func (a *API) listWebhooks(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, url, events, created_at, coalesce(last_status, ''), coalesce(last_at, '') FROM link_webhooks WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at`, pid(r))
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't read the webhooks right now."))
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, u, evs, at, st, last string
		if rows.Scan(&id, &u, &evs, &at, &st, &last) != nil {
			continue
		}
		var e []string
		json.Unmarshal([]byte(evs), &e)
		list = append(list, map[string]any{"id": id, "url": u, "events": e, "created_at": at, "last_status": st, "last_at": last})
	}
	send(w, 200, map[string]any{"webhooks": list, "events": WebhookEvents})
}

func (a *API) removeWebhook(w http.ResponseWriter, r *http.Request) {
	res, err := a.db().ExecContext(r.Context(), `UPDATE link_webhooks SET deleted_at = ? WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, iso(now()), r.PathValue("wid"), pid(r))
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't remove the webhook right now."))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "No webhook with that id in this project."))
		return
	}
	a.S.loadSubs(r.Context())
	w.WriteHeader(204)
}

func (a *API) webhookLog(w http.ResponseWriter, r *http.Request) {
	var one int
	if a.db().QueryRowContext(r.Context(), `SELECT 1 FROM link_webhooks WHERE id = ? AND project_id = ?`, r.PathValue("wid"), pid(r)).Scan(&one) != nil {
		send(w, 404, problem("not_found", "No webhook with that id in this project."))
		return
	}
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, event, status, attempts, coalesce(last_code, 0), coalesce(last_error, ''), created_at, next_at, coalesce(delivered_at, ''), body
		FROM link_webhook_deliveries WHERE webhook_id = ? ORDER BY created_at DESC LIMIT 100`, r.PathValue("wid"))
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't read the deliveries right now."))
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, ev, st, le, at, next, done, body string
		var att, code int
		if rows.Scan(&id, &ev, &st, &att, &code, &le, &at, &next, &done, &body) != nil {
			continue
		}
		d := map[string]any{"id": id, "event": ev, "status": st, "attempts": att, "last_code": code, "last_error": le, "created_at": at, "delivered_at": done, "body": json.RawMessage(body)}
		if st == "pending" {
			d["next_try_at"] = next
		}
		list = append(list, d)
	}
	send(w, 200, map[string]any{"deliveries": list})
}
