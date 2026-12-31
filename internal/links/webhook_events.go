package links

/* ─────────────────────────────────────────────────────────
 * THE SIX LINK EVENTS (Deep Links PRD DL-22)
 *   link.click          a person tapped a link (previews, bots and AI assistants left out)
 *   link.install        an app install the store credited to a link: Android's install
 *                       referrer, or an iPhone that opted in (P1), once per tap
 *   link.first_open     the app's first open came from a link (its $install carried one);
 *                       a replayed install link is not sent again
 *   link.conversion     someone who came from a link signed in for the first time, or paid,
 *                       within 30 days of their first tap: joined on ids, never guessed
 *   referral.qualified  an invitee did the rewarded thing (referrals.go)
 *   link.health_failed  a link's daily check failed (DL-26 sends it)
 *
 * clicks and first opens are read off each stored batch (capture's Stored hook): a cached
 * list says which projects want which events, so a redirect never waits on a query.
 * Conversions come from a sweep every 5 minutes, only for projects that asked for them;
 * each one is sent once (link_conversions_sent).
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
	"github.com/clearlookhq/clearlook/internal/store"
)

const subsTTL = 30 * time.Second

// testPrefix marks a Send test delivery: its webhook-id starts msg_test_, and it is tried once
const testPrefix = "msg_test_"

type hookSubs struct {
	mu   sync.RWMutex
	at   time.Time
	m    map[int64]map[string]bool // project → events it wants
	busy atomic.Bool
	once sync.Once
	q    chan queuedEmit
}

type queuedEmit struct {
	project int64
	event   string
	data    map[string]any
}

func (h *hookSubs) queue() chan queuedEmit {
	h.once.Do(func() { h.q = make(chan queuedEmit, 4096) })
	return h.q
}

// loadSubs reads which projects want which events
func (s *Service) loadSubs(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT project_id, events FROM link_webhooks WHERE deleted_at IS NULL`)
	if err != nil {
		return
	}
	m := map[int64]map[string]bool{}
	for rows.Next() {
		var p int64
		var evs string
		if rows.Scan(&p, &evs) != nil {
			continue
		}
		var list []string
		json.Unmarshal([]byte(evs), &list)
		if m[p] == nil {
			m[p] = map[string]bool{}
		}
		for _, e := range list {
			m[p][e] = true
		}
	}
	rows.Close()
	s.subs.mu.Lock()
	s.subs.m, s.subs.at = m, time.Now()
	s.subs.mu.Unlock()
}

// wants answers from the cache at once; a stale cache is refreshed in the background
func (s *Service) wants(project int64, event string) bool {
	h := &s.subs
	h.mu.RLock()
	m, at := h.m, h.at
	h.mu.RUnlock()
	if time.Since(at) > subsTTL && h.busy.CompareAndSwap(false, true) {
		go func() {
			defer h.busy.Store(false)
			s.loadSubs(context.Background())
		}()
	}
	ev := m[project]
	return ev != nil && (ev[event] || ev["*"])
}

// projectsWanting lists the projects with a webhook for this event
func (s *Service) projectsWanting(event string) []int64 {
	s.subs.mu.RLock()
	defer s.subs.mu.RUnlock()
	var out []int64
	for p, ev := range s.subs.m {
		if ev[event] || ev["*"] {
			out = append(out, p)
		}
	}
	return out
}

// queueEmit hands an event to the writer without waiting; when the queue is full it is dropped
// and logged, so a burst of clicks never slows capture
func (s *Service) queueEmit(project int64, event string, data map[string]any) {
	select {
	case s.subs.queue() <- queuedEmit{project, event, data}:
	default:
		slog.Warn("link webhooks: queue full, event not sent", "project", project, "event", event)
	}
}

func (s *Service) drainEmits(ctx context.Context) {
	q := s.subs.queue()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-q:
			s.Emit(ctx, e.project, e.event, e.data)
		}
	}
}

// Observe is capture's Stored hook: it picks link clicks and first opens out of a stored batch
func (s *Service) Observe(project int64, rows []store.Event) {
	for i := range rows {
		ev := &rows[i]
		var name string
		switch ev.Event {
		case "$link_click":
			if ev.IsBot || str(ev.Properties["$link_to"]) == "preview" {
				continue
			}
			if c := str(ev.Properties["$visitor_class"]); c != "" && c != "human" {
				continue
			}
			name = "link.click"
		case "$install":
			if str(ev.Properties["$link_id"]) == "" || ev.Properties["$link_replay"] == true {
				continue
			}
			name = "link.first_open"
		default:
			continue
		}
		if !s.wants(project, name) {
			continue
		}
		s.queueEmit(project, name, eventData(ev))
	}
}

// eventData: what a click or first open tells the receiver; never an address or a raw user agent
func eventData(ev *store.Event) map[string]any {
	d := map[string]any{
		"link_id":  str(ev.Properties["$link_id"]),
		"click_id": str(ev.Properties["$click_id"]),
		"at":       iso(time.UnixMilli(ev.Timestamp)),
		"os":       ev.OS,
		"device":   ev.DeviceType,
		"country":  ev.CountryCode,
	}
	if ev.Event == "$link_click" {
		d["slug"] = str(ev.Properties["$link_slug"])
		d["domain"] = str(ev.Properties["$link_domain"])
		d["via"] = str(ev.Properties["$link_via"])
		if to := str(ev.Properties["$link_to"]); to != "" {
			d["to"] = to
		}
		if ev.ReferrerDomain != "" {
			d["referrer"] = ev.ReferrerDomain
		}
	} else {
		d["device_id"] = ev.DeviceID
		if ev.UserID != "" {
			d["user_id"] = ev.UserID
		}
	}
	return d
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// installed: resolve-install credited a store install to a link, the first time for this tap
func (s *Service) installed(project int64, l *Link, click, sdk, at string) {
	if !s.wants(project, "link.install") {
		return
	}
	platform := "android"
	if strings.Contains(sdk, "ios/") {
		platform = "ios"
	}
	s.queueEmit(project, "link.install", map[string]any{"link_id": l.ID, "slug": l.Slug, "domain": l.Domain, "click_id": click, "platform": platform, "at": at})
}

// HealthFailed is how link health checks (DL-26) tell webhooks a link stopped working.
// checks names each failed part (destination, store, aasa, assetlinks) and what was wrong.
func (s *Service) HealthFailed(ctx context.Context, project int64, l *Link, checks map[string]string) {
	if !s.wants(project, "link.health_failed") {
		return
	}
	s.Emit(ctx, project, "link.health_failed", map[string]any{"link_id": l.ID, "slug": l.Slug, "domain": l.Domain, "failed": checks, "at": iso(now())})
}

/* ── conversions: a sweep every 5 minutes ── */

const (
	conversionEvery  = 5 * time.Minute
	conversionLook   = 2 * time.Hour       // how far back each sweep looks; repeats are dropped
	conversionWindow = 30 * 24 * time.Hour // after the first tap
)

// RunConversions sends link.conversion for projects that asked for it.
func (a *API) RunConversions(ctx context.Context) {
	if a.Events == nil {
		return
	}
	t := time.NewTicker(conversionEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, p := range a.S.projectsWanting("link.conversion") {
			a.SweepConversions(ctx, p)
		}
	}
}

func (a *API) qc(ctx context.Context, sqlText string, args ...any) []store.Row {
	res, err := a.Events.Query(ctx, []store.Plan{{SQL: sqlText, Args: args}}, store.Limits{Timeout: 20 * time.Second, MaxRows: maxJoin})
	if err != nil {
		slog.Warn("link conversions: query", "err", err)
		return nil
	}
	if len(res) == 0 {
		return nil
	}
	return res[0]
}

// arrivalsCTE: each device's first link arrival (a tap, a first open or a link open), and the link
const arrivalsCTE = `arr AS (SELECT device_id, arg_min(` + linkIDExpr + `, timestamp) AS link_id, min(timestamp) AS first_at FROM events
	WHERE project_id = ? AND timestamp >= ? AND NOT is_bot AND event IN ('$link_click', '$install', '$deep_link')
	AND coalesce(` + linkIDExpr + `, '') <> '' AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') <> 'true' GROUP BY device_id)`

// SweepConversions finds first sign-ins and payments since the last few hours by people who came
// from a link, and sends each once.
func (a *API) SweepConversions(ctx context.Context, project int64) int {
	since := now().Add(-conversionLook)
	from := since.Add(-conversionWindow)
	sent := 0
	// first sign-in: the device's first user id after its arrival, when it had none before
	for _, row := range a.qc(ctx, `WITH `+arrivalsCTE+`,
		fresh AS (SELECT e.device_id, arg_min(e.user_id, e.timestamp) AS user_id, min(e.timestamp) AS at FROM events e JOIN arr ON e.device_id = arr.device_id
			WHERE e.project_id = ? AND e.timestamp >= arr.first_at AND e.timestamp < arr.first_at + INTERVAL 30 DAY AND coalesce(e.user_id, '') <> '' GROUP BY 1),
		known AS (SELECT DISTINCT e.device_id FROM events e JOIN arr ON e.device_id = arr.device_id WHERE e.project_id = ? AND coalesce(e.user_id, '') <> '' AND e.timestamp < arr.first_at)
		SELECT f.device_id, arr.link_id, f.user_id, f.at FROM fresh f JOIN arr ON f.device_id = arr.device_id
		WHERE f.at >= ? AND f.device_id NOT IN (SELECT device_id FROM known) LIMIT 1000`,
		uint64(project), from, uint64(project), uint64(project), since) {
		at, _ := rowTime(row["at"])
		dev, link := fmt.Sprint(row["device_id"]), fmt.Sprint(row["link_id"])
		if a.S.firstConversion(ctx, project, link, "signed_in:"+dev) {
			a.S.Emit(ctx, project, "link.conversion", map[string]any{"link_id": link, "kind": "signed_in", "device_id": dev, "user_id": fmt.Sprint(row["user_id"]), "at": iso(at)})
			sent++
		}
	}
	// payments: matched on the paying device, or on a user id one of those devices signed in as
	rows, err := a.db().QueryContext(ctx, `SELECT external_id, provider, coalesce(visitor_id, ''), coalesce(user_id, ''), currency, amount_minor - refunded_minor, paid_at FROM payments
		WHERE project_id = ? AND status <> 'failed' AND paid_at >= ? ORDER BY paid_at LIMIT 500`, project, iso(since))
	if err != nil {
		return sent
	}
	type pay struct {
		ext, prov, visitor, user, currency, at string
		net                                    int64
	}
	var pays []pay
	for rows.Next() {
		var p pay
		if rows.Scan(&p.ext, &p.prov, &p.visitor, &p.user, &p.currency, &p.net, &p.at) == nil {
			pays = append(pays, p)
		}
	}
	rows.Close()
	for _, p := range pays {
		paidAt, err := time.Parse(time.RFC3339Nano, p.at)
		if err != nil {
			continue
		}
		var hit []store.Row
		if p.visitor != "" {
			hit = a.qc(ctx, `WITH `+arrivalsCTE+` SELECT link_id, device_id FROM arr WHERE device_id = ? AND first_at <= ? AND first_at > ? LIMIT 1`,
				uint64(project), from, p.visitor, paidAt, paidAt.Add(-conversionWindow))
		}
		if len(hit) == 0 && p.user != "" {
			hit = a.qc(ctx, `WITH `+arrivalsCTE+` SELECT arr.link_id, arr.device_id FROM arr JOIN events e ON e.device_id = arr.device_id
				WHERE e.project_id = ? AND e.user_id = ? AND e.timestamp >= arr.first_at AND arr.first_at <= ? AND arr.first_at > ? LIMIT 1`,
				uint64(project), from, uint64(project), p.user, paidAt, paidAt.Add(-conversionWindow))
		}
		if len(hit) == 0 {
			continue
		}
		link := fmt.Sprint(hit[0]["link_id"])
		if a.S.firstConversion(ctx, project, link, "paid:"+p.prov+"/"+p.ext) {
			d := map[string]any{"link_id": link, "kind": "paid", "device_id": fmt.Sprint(hit[0]["device_id"]), "amount_minor": p.net, "currency": p.currency,
				"provider": p.prov, "payment_id": p.ext, "at": p.at}
			if p.user != "" {
				d["user_id"] = p.user
			}
			a.S.Emit(ctx, project, "link.conversion", d)
			sent++
		}
	}
	return sent
}

// firstConversion records a conversion; false when it was sent before
func (s *Service) firstConversion(ctx context.Context, project int64, link, key string) bool {
	res, err := s.db().ExecContext(ctx, `INSERT OR IGNORE INTO link_conversions_sent (project_id, link_id, key, created_at) VALUES (?, ?, ?, ?)`, project, link, key, iso(now()))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

/* ── change, test and send again ── */

func unknownEvent(evs []string) string {
	for _, e := range evs {
		ok := false
		for _, k := range WebhookEvents {
			if e == k {
				ok = true
			}
		}
		if !ok {
			return e
		}
	}
	return ""
}

func dedupe(evs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, e := range evs {
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

func (a *API) changeWebhook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL    *string   `json:"url"`
		Events *[]string `json:"events"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in)
	if in.URL == nil && in.Events == nil {
		send(w, 400, problem("nothing_to_change", "Send url, events or both."))
		return
	}
	sets, args := []string{}, []any{}
	if in.URL != nil {
		u, err := url.Parse(strings.TrimSpace(*in.URL))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			send(w, 400, problem("invalid_url", "Send url: an https address on your server that accepts POST, like https://api.yourapp.com/clearlook.", "url"))
			return
		}
		if err := safehttp.CheckURL(u, false); err != nil {
			send(w, 400, problem("invalid_url", err.Error(), "url"))
			return
		}
		sets, args = append(sets, "url = ?"), append(args, u.String())
	}
	if in.Events != nil {
		if len(*in.Events) == 0 {
			send(w, 400, problem("invalid_event", "Send events: one or more of "+strings.Join(WebhookEvents, ", ")+". To stop every event, remove the webhook.", "events"))
			return
		}
		if bad := unknownEvent(*in.Events); bad != "" {
			send(w, 400, problem("invalid_event", bad+" isn't an event. Pick from: "+strings.Join(WebhookEvents, ", ")+".", "events"))
			return
		}
		b, _ := json.Marshal(dedupe(*in.Events))
		sets, args = append(sets, "events = ?"), append(args, string(b))
	}
	args = append(args, r.PathValue("wid"), pid(r))
	res, err := a.db().ExecContext(r.Context(), `UPDATE link_webhooks SET `+strings.Join(sets, ", ")+` WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, args...)
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't change the webhook right now."))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "No webhook with that id in this project."))
		return
	}
	a.S.loadSubs(r.Context())
	var u, evs string
	a.db().QueryRowContext(r.Context(), `SELECT url, events FROM link_webhooks WHERE id = ?`, r.PathValue("wid")).Scan(&u, &evs)
	var e []string
	json.Unmarshal([]byte(evs), &e)
	send(w, 200, map[string]any{"id": r.PathValue("wid"), "url": u, "events": e})
}

// sampleData: a believable body for each event, so a receiver can be built before real traffic
func sampleData(event string) map[string]any {
	at := iso(now())
	switch event {
	case "link.click":
		return map[string]any{"link_id": "lnk_test", "click_id": "testclick", "slug": "spring", "domain": "go.yourapp.com", "via": "app_or_store", "to": "app", "os": "iOS", "device": "Mobile", "country": "GB", "at": at}
	case "link.install":
		return map[string]any{"link_id": "lnk_test", "slug": "spring", "domain": "go.yourapp.com", "click_id": "testclick", "platform": "android", "at": at}
	case "link.first_open":
		return map[string]any{"link_id": "lnk_test", "click_id": "testclick", "device_id": "dev_test", "os": "Android", "device": "Mobile", "country": "GB", "at": at}
	case "link.conversion":
		return map[string]any{"link_id": "lnk_test", "kind": "paid", "device_id": "dev_test", "user_id": "user_42", "amount_minor": 999, "currency": "usd", "provider": "stripe", "payment_id": "pi_test", "at": at}
	case "referral.qualified":
		return map[string]any{"referral_id": "ref_test", "referrer_user_id": "user_1", "invitee_user_id": "user_42", "event": "signup", "source": "server", "link_id": "lnk_test", "joined_at": at, "qualified_at": at}
	case "link.health_failed":
		return map[string]any{"link_id": "lnk_test", "slug": "spring", "domain": "go.yourapp.com", "failed": map[string]string{"store": "The App Store page answered 404."}, "at": at}
	}
	return map[string]any{}
}

func (a *API) testWebhook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Event string `json:"event"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	var evs string
	if a.db().QueryRowContext(r.Context(), `SELECT events FROM link_webhooks WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, r.PathValue("wid"), pid(r)).Scan(&evs) != nil {
		send(w, 404, problem("not_found", "No webhook with that id in this project."))
		return
	}
	if in.Event == "" {
		var list []string
		json.Unmarshal([]byte(evs), &list)
		if len(list) > 0 {
			in.Event = list[0]
		}
	}
	if unknownEvent([]string{in.Event}) != "" {
		send(w, 400, problem("invalid_event", "Send event: one of "+strings.Join(WebhookEvents, ", ")+".", "event"))
		return
	}
	t := now()
	id := testPrefix + randHex(12)
	body, _ := json.Marshal(map[string]any{"type": in.Event, "id": id, "project_id": pid(r), "created_at": iso(t), "test": true, "data": sampleData(in.Event)})
	if _, err := a.db().ExecContext(r.Context(), `INSERT INTO link_webhook_deliveries (id, webhook_id, project_id, event, body, next_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, r.PathValue("wid"), pid(r), in.Event, string(body), iso(t), iso(t)); err != nil {
		send(w, 503, problem("unavailable", "Couldn't queue the test right now."))
		return
	}
	// sent now, so the answer can say how it went
	a.S.DeliverDue(r.Context())
	d := a.delivery(r.Context(), id)
	send(w, 200, d)
}

func (a *API) retryDelivery(w http.ResponseWriter, r *http.Request) {
	res, err := a.db().ExecContext(r.Context(), `UPDATE link_webhook_deliveries SET status = 'pending', attempts = 0, next_at = ?, last_error = NULL
		WHERE id = ? AND webhook_id = ? AND project_id = ? AND status = 'failed'
		AND EXISTS (SELECT 1 FROM link_webhooks h WHERE h.id = webhook_id AND h.deleted_at IS NULL)`, iso(now()), r.PathValue("did"), r.PathValue("wid"), pid(r))
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't send it again right now."))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "No failed delivery with that id on this webhook. Only failed deliveries can be sent again."))
		return
	}
	a.S.DeliverDue(r.Context())
	send(w, 200, a.delivery(r.Context(), r.PathValue("did")))
}

func (a *API) delivery(ctx context.Context, id string) map[string]any {
	var ev, st, le, at, next, done, body string
	var att, code int
	a.db().QueryRowContext(ctx, `SELECT event, status, attempts, coalesce(last_code, 0), coalesce(last_error, ''), created_at, next_at, coalesce(delivered_at, ''), body
		FROM link_webhook_deliveries WHERE id = ?`, id).Scan(&ev, &st, &att, &code, &le, &at, &next, &done, &body)
	d := map[string]any{"id": id, "event": ev, "status": st, "attempts": att, "last_code": code, "last_error": le, "created_at": at, "delivered_at": done, "body": json.RawMessage(body)}
	if st == "pending" {
		d["next_try_at"] = next
	}
	return d
}
