// Package revenue is revenue by source (Databuddy PRD, section 2): which source, campaign and page
// brought paying customers, and how much money.
//
//	touches   as events arrive, each visitor's first touch and last non-direct touch are kept
//	          (visitor_touches), so attribution outlives the 30 days of raw events
//	person    a person's touch is read across every device linked to them (device_user_links):
//	          sign up on Monday from Hacker News, pay three weeks later on a phone, still Hacker News
//	payments  one row per provider payment, idempotent on its own id; refunds subtract from it
//	model     first touch by default (the founder's call, 26 Nov 2026), last non-direct touch on
//	          request; a payment with no visitor or person is Unattributed, shown, never guessed
//	rates     daily exchange rates per US dollar, so every payment shows in one currency, with
//	          the day the rates are from
package revenue

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

func iso(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano) }

/* ── touches ── */

// RecordTouches keeps the first touch and the last non-direct touch of each visitor in events.
// Bots are skipped; only page views carry a touch. One statement per visitor per batch.
func RecordTouches(ctx context.Context, db *sql.DB, projectID int64, env string, events []store.Event) error {
	type touch struct {
		at                                                int64
		channel, referrer, source, medium, campaign, page string
	}
	first := map[string]touch{}
	last := map[string]touch{}
	for _, e := range events {
		if e.IsBot || e.Event != "$pageview" || e.DeviceID == "" || e.Timestamp == 0 {
			continue
		}
		page, _ := e.Properties["$pathname"].(string)
		camp := e.UTMCampaign
		// an X post (RS-9): t.co keeps a code per post when the browser sends the full referrer;
		// with no campaign of its own, that code stands for the post
		if camp == "" {
			if ref, _ := e.Properties["$referrer"].(string); ref != "" {
				if m := tcoRe.FindStringSubmatch(ref); m != nil {
					camp = "t.co/" + m[1]
				}
			}
		}
		t := touch{e.Timestamp, e.Channel, e.ReferrerDomain, e.UTMSource, e.UTMMedium, camp, clip(page, 500)}
		if f, ok := first[e.DeviceID]; !ok || t.at < f.at {
			first[e.DeviceID] = t
		}
		if e.Channel != "" && !strings.EqualFold(e.Channel, "Direct") {
			if l, ok := last[e.DeviceID]; !ok || t.at > l.at {
				last[e.DeviceID] = t
			}
		}
	}
	if len(first) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for d, f := range first {
		// the earliest page view wins the first touch, whichever batch it arrives in
		if _, err := tx.ExecContext(ctx, `INSERT INTO visitor_touches (project_id, environment, device_id, first_at, first_channel, first_referrer, first_source, first_medium, first_campaign, first_page)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, environment, device_id) DO UPDATE SET
				first_channel = CASE WHEN excluded.first_at < first_at THEN excluded.first_channel ELSE first_channel END,
				first_referrer = CASE WHEN excluded.first_at < first_at THEN excluded.first_referrer ELSE first_referrer END,
				first_source = CASE WHEN excluded.first_at < first_at THEN excluded.first_source ELSE first_source END,
				first_medium = CASE WHEN excluded.first_at < first_at THEN excluded.first_medium ELSE first_medium END,
				first_campaign = CASE WHEN excluded.first_at < first_at THEN excluded.first_campaign ELSE first_campaign END,
				first_page = CASE WHEN excluded.first_at < first_at THEN excluded.first_page ELSE first_page END,
				first_at = min(first_at, excluded.first_at)`,
			projectID, env, d, iso(f.at), f.channel, f.referrer, f.source, f.medium, f.campaign, f.page); err != nil {
			return err
		}
		if l, ok := last[d]; ok {
			if _, err := tx.ExecContext(ctx, `UPDATE visitor_touches SET last_at = ?, last_channel = ?, last_referrer = ?, last_source = ?, last_medium = ?, last_campaign = ?, last_page = ?
				WHERE project_id = ? AND environment = ? AND device_id = ? AND (last_at IS NULL OR last_at < ?)`,
				iso(l.at), l.channel, l.referrer, l.source, l.medium, l.campaign, l.page, projectID, env, d, iso(l.at)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Touch is where someone came from
type Touch struct {
	At       string `json:"at"`
	Channel  string `json:"channel"`
	Referrer string `json:"referrer"`
	Source   string `json:"source"`
	Medium   string `json:"medium"`
	Campaign string `json:"campaign"`
	Page     string `json:"page"`
}

// Model names the attribution model
type Model string

const (
	FirstTouch Model = "first_touch"
	LastTouch  Model = "last_touch" // last non-direct touch
)

// ErrUnattributed: no visitor or person to credit
var ErrUnattributed = errors.New("unattributed")

// TouchFor is the touch the model credits for a visitor (device) or a person (user id, across
// every device linked to them). A visitor id is tried first, then the person.
func TouchFor(ctx context.Context, db *sql.DB, projectID int64, env, deviceID, userID string, m Model) (Touch, error) {
	devices := []string{}
	if deviceID != "" {
		devices = append(devices, deviceID)
	}
	if userID != "" {
		rows, err := db.QueryContext(ctx, `SELECT device_id FROM device_user_links WHERE project_id = ? AND environment = ? AND user_id = ?`, projectID, env, userID)
		if err != nil {
			return Touch{}, err
		}
		for rows.Next() {
			var d string
			rows.Scan(&d)
			devices = append(devices, d)
		}
		rows.Close()
	}
	if len(devices) == 0 {
		return Touch{}, ErrUnattributed
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(devices)), ",")
	args := []any{projectID, env}
	for _, d := range devices {
		args = append(args, d)
	}
	var t Touch
	var err error
	if m == LastTouch {
		err = db.QueryRowContext(ctx, `SELECT last_at, last_channel, last_referrer, last_source, last_medium, last_campaign, last_page FROM visitor_touches
			WHERE project_id = ? AND environment = ? AND device_id IN (`+ph+`) AND last_at IS NOT NULL ORDER BY last_at DESC LIMIT 1`, args...).
			Scan(&t.At, &t.Channel, &t.Referrer, &t.Source, &t.Medium, &t.Campaign, &t.Page)
		if err == nil {
			return t, nil
		}
		// only direct visits: the last non-direct touch is the first touch
	}
	err = db.QueryRowContext(ctx, `SELECT first_at, first_channel, first_referrer, first_source, first_medium, first_campaign, first_page FROM visitor_touches
		WHERE project_id = ? AND environment = ? AND device_id IN (`+ph+`) ORDER BY first_at LIMIT 1`, args...).
		Scan(&t.At, &t.Channel, &t.Referrer, &t.Source, &t.Medium, &t.Campaign, &t.Page)
	if errors.Is(err, sql.ErrNoRows) {
		return Touch{}, ErrUnattributed
	}
	return t, err
}

/* ── payments ── */

// Payment is one payment as a provider reports it
type Payment struct {
	ProjectID     int64
	Environment   string
	Provider      string
	ExternalID    string
	AmountMinor   int64
	Currency      string
	RefundedMinor int64
	Status        string
	Kind          string
	CustomerHash  string
	VisitorID     string
	UserID        string
	PaidAt        time.Time
}

// Record saves a payment once, however often the provider sends it. A later report of the same
// payment updates its refund and status (and fills a visitor or person learned since), never its
// amount.
// resolveToken turns a cookieless page's checkout token (ct_…) into the visit it was handed out on
func resolveToken(ctx context.Context, db *sql.DB, p *Payment) {
	if !strings.HasPrefix(p.VisitorID, "ct_") {
		return
	}
	var dev, uid string
	if db.QueryRowContext(ctx, `SELECT device_id, user_id FROM payment_refs WHERE project_id = ? AND provider = 'checkout' AND reference = ?`, p.ProjectID, p.VisitorID).Scan(&dev, &uid) == nil {
		p.VisitorID = dev
		if p.UserID == "" {
			p.UserID = uid
		}
		return
	}
	p.VisitorID = ""
}

func Record(ctx context.Context, db *sql.DB, p Payment) error {
	resolveToken(ctx, db, &p)
	if p.ProjectID == 0 || p.Provider == "" || p.ExternalID == "" || p.AmountMinor < 0 || len(p.Currency) != 3 {
		return fmt.Errorf("revenue: a payment needs a project, provider, id, amount and currency")
	}
	if p.Environment == "" {
		p.Environment = "production"
	}
	if p.Status == "" {
		p.Status = "paid"
	}
	if p.Kind == "" {
		p.Kind = "one_time"
	}
	_, err := db.ExecContext(ctx, `INSERT INTO payments (project_id, environment, provider, external_id, amount_minor, currency, refunded_minor, status, kind, customer_hash, visitor_id, user_id, paid_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id, provider, external_id) DO UPDATE SET
			-- a payment only seen on the page takes the provider's own amount once confirmed
			amount_minor = CASE WHEN status = 'seen' AND excluded.status <> 'seen' THEN excluded.amount_minor ELSE amount_minor END,
			currency = CASE WHEN status = 'seen' AND excluded.status <> 'seen' THEN excluded.currency ELSE currency END,
			kind = CASE WHEN status = 'seen' AND excluded.status <> 'seen' THEN excluded.kind ELSE kind END,
			paid_at = CASE WHEN status = 'seen' AND excluded.status <> 'seen' THEN excluded.paid_at ELSE paid_at END,
			refunded_minor = max(refunded_minor, excluded.refunded_minor),
			-- a refund is never undone by the same payment reported again
			status = CASE WHEN max(refunded_minor, excluded.refunded_minor) >= amount_minor AND amount_minor > 0 THEN 'refunded'
				WHEN max(refunded_minor, excluded.refunded_minor) > 0 THEN 'partially_refunded'
				WHEN excluded.status = 'seen' THEN status ELSE excluded.status END,
			customer_hash = CASE WHEN customer_hash = '' THEN excluded.customer_hash ELSE customer_hash END,
			visitor_id = CASE WHEN visitor_id = '' THEN excluded.visitor_id ELSE visitor_id END,
			user_id = CASE WHEN user_id = '' THEN excluded.user_id ELSE user_id END`,
		p.ProjectID, p.Environment, p.Provider, p.ExternalID, p.AmountMinor, strings.ToUpper(p.Currency), p.RefundedMinor, p.Status, p.Kind,
		p.CustomerHash, p.VisitorID, p.UserID, p.PaidAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	emitPaid(ctx, db, p.ProjectID, p.Provider, p.ExternalID)
	return nil
}

// OnPaid, when set, writes a confirmed payment's $payment event (set at start-up; nil in tests
// that don't need it). Called once per payment, the first time it is confirmed and has a visitor.
var OnPaid func(ctx context.Context, e PaidEvent)

type PaidEvent struct {
	ProjectID              int64
	Environment            string
	VisitorID, UserID      string
	AmountMinor            int64
	Currency, Provider, ID string
	PaidAt                 time.Time
}

func emitPaid(ctx context.Context, db *sql.DB, project int64, provider, id string) {
	if OnPaid == nil {
		return
	}
	var e PaidEvent
	var at string
	err := db.QueryRowContext(ctx, `UPDATE payments SET event_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE project_id = ? AND provider = ? AND external_id = ? AND event_at IS NULL AND status NOT IN ('seen', 'failed') AND (visitor_id <> '' OR user_id <> '')
		RETURNING environment, visitor_id, user_id, amount_minor, currency, paid_at`, project, provider, id).Scan(&e.Environment, &e.VisitorID, &e.UserID, &e.AmountMinor, &e.Currency, &at)
	if err != nil {
		return // not yet confirmed, no visitor yet, or written already
	}
	e.ProjectID, e.Provider, e.ID = project, provider, id
	e.PaidAt, _ = time.Parse(time.RFC3339Nano, at)
	OnPaid(ctx, e)
}

// CustomerHash is a customer id or email, salted per project and hashed: enough to match a
// payment to a person, never enough to read who they are
func CustomerHash(salt, customer string) string {
	c := strings.ToLower(strings.TrimSpace(customer))
	if c == "" {
		return ""
	}
	h := sha256.Sum256([]byte(salt + "\x00" + c))
	return hex.EncodeToString(h[:16])
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// RecordPaymentRefs keeps the payment references the script saw succeed in the browser ($payment
// events: provider and reference only, never an amount) with the visitor who paid, and fills the
// visitor of a payment the provider reported first. The amount always comes from the provider.
func RecordPaymentRefs(ctx context.Context, db *sql.DB, projectID int64, env string, events []store.Event) error {
	for _, e := range events {
		if (e.Event != "$payment" && e.Event != "$checkout") || e.IsBot || e.DeviceID == "" {
			continue
		}
		prov, _ := e.Properties["provider"].(string)
		ref, _ := e.Properties["reference"].(string)
		prov, ref = strings.ToLower(strings.TrimSpace(prov)), strings.TrimSpace(ref)
		if prov == "" || ref == "" || len(ref) > 200 {
			continue
		}
		// a checkout token is only ever a token, never another provider's reference
		if (e.Event == "$checkout") != (prov == "checkout" && strings.HasPrefix(ref, "ct_")) {
			continue
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO payment_refs (project_id, environment, provider, reference, device_id, user_id, seen_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, projectID, env, prov, ref, e.DeviceID, e.UserID, iso(e.Timestamp)); err != nil {
			return err
		}
		if e.Event == "$checkout" {
			continue // a cookieless page's checkout token: kept to be swapped for the visit later
		}
		// a payment the provider reported first gets its visitor now, and its credit
		if res, err := db.ExecContext(ctx, `UPDATE payments SET visitor_id = ?, user_id = CASE WHEN user_id = '' THEN ? ELSE user_id END
			WHERE project_id = ? AND provider = ? AND external_id = ? AND visitor_id = ''`, e.DeviceID, e.UserID, projectID, prov, ref); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				Credit(ctx, db, projectID, prov, ref)
			}
		}
		// the page saw the amount too: a "seen on page" payment until the provider confirms it
		if minor, ok := pageAmount(e.Properties); ok {
			cur, _ := e.Properties["currency"].(string)
			if len(cur) == 3 {
				if Record(ctx, db, Payment{ProjectID: projectID, Environment: env, Provider: prov, ExternalID: ref, AmountMinor: minor, Currency: cur, Status: "seen",
					VisitorID: e.DeviceID, UserID: e.UserID, PaidAt: time.UnixMilli(e.Timestamp)}) == nil {
					Credit(ctx, db, projectID, prov, ref)
				}
			}
		}
	}
	return nil
}

// ProjectSalt is the project's own salt for customer hashes, made once and kept in its settings
func ProjectSalt(ctx context.Context, db *sql.DB, projectID int64) string {
	var salt sql.NullString
	db.QueryRowContext(ctx, `SELECT json_extract(settings, '$.revenue_salt') FROM projects WHERE id = ?`, projectID).Scan(&salt)
	if salt.String != "" {
		return salt.String
	}
	s := token()
	db.ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.revenue_salt', ?) WHERE id = ? AND json_extract(settings, '$.revenue_salt') IS NULL`, s, projectID)
	db.QueryRowContext(ctx, `SELECT json_extract(settings, '$.revenue_salt') FROM projects WHERE id = ?`, projectID).Scan(&salt)
	return salt.String
}

// tcoRe finds the post code in a full t.co referrer
var tcoRe = regexp.MustCompile(`^https?://t\.co/([A-Za-z0-9]{6,16})(?:[/?#]|$)`)

// Window is how far back before a payment a touch can take the credit (revenue PRD 5.2)
var Window = 90 * 24 * time.Hour

// touchIn is TouchFor within [from, to]: the first touch whose first visit falls in the window, or
// (last touch) the latest non-direct touch in it, falling back to the first
func touchIn(ctx context.Context, db *sql.DB, projectID int64, env, deviceID, userID string, m Model, from, to time.Time) (Touch, error) {
	devices := []string{}
	if deviceID != "" {
		devices = append(devices, deviceID)
	}
	if userID != "" {
		rows, err := db.QueryContext(ctx, `SELECT device_id FROM device_user_links WHERE project_id = ? AND user_id = ?`, projectID, userID)
		if err != nil {
			return Touch{}, err
		}
		for rows.Next() {
			var d string
			rows.Scan(&d)
			devices = append(devices, d)
		}
		rows.Close()
	}
	if len(devices) == 0 {
		return Touch{}, ErrUnattributed
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(devices)), ",")
	args := []any{projectID}
	for _, d := range devices {
		args = append(args, d)
	}
	f, t := from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano)
	var out Touch
	if m == LastTouch {
		err := db.QueryRowContext(ctx, `SELECT last_at, last_channel, last_referrer, last_source, last_medium, last_campaign, last_page FROM visitor_touches
			WHERE project_id = ? AND device_id IN (`+ph+`) AND last_at IS NOT NULL AND last_at >= ? AND last_at <= ? ORDER BY last_at DESC LIMIT 1`, append(args, f, t)...).
			Scan(&out.At, &out.Channel, &out.Referrer, &out.Source, &out.Medium, &out.Campaign, &out.Page)
		if err == nil {
			return out, nil
		}
	}
	err := db.QueryRowContext(ctx, `SELECT first_at, first_channel, first_referrer, first_source, first_medium, first_campaign, first_page FROM visitor_touches
		WHERE project_id = ? AND device_id IN (`+ph+`) AND first_at >= ? AND first_at <= ? ORDER BY first_at LIMIT 1`, append(args, f, t)...).
		Scan(&out.At, &out.Channel, &out.Referrer, &out.Source, &out.Medium, &out.Campaign, &out.Page)
	if errors.Is(err, sql.ErrNoRows) {
		return Touch{}, ErrUnattributed
	}
	return out, err
}

// Credit saves both credit answers on a payment: its customer's first payment's for a renewal,
// else the touches of its visitor or person in the 90 days before it. No touch: Unknown.
func Credit(ctx context.Context, db *sql.DB, projectID int64, provider, externalID string) error {
	var env, kind, visitor, user, hash, paidAt string
	if err := db.QueryRowContext(ctx, `SELECT environment, kind, visitor_id, user_id, customer_hash, paid_at FROM payments WHERE project_id = ? AND provider = ? AND external_id = ?`,
		projectID, provider, externalID).Scan(&env, &kind, &visitor, &user, &hash, &paidAt); err != nil {
		return err
	}
	set := func(fs, fc, fp, fa, ls, lc, lp, la string) error {
		_, err := db.ExecContext(ctx, `UPDATE payments SET first_source = ?, first_campaign = ?, first_page = ?, first_at = ?, last_source = ?, last_campaign = ?, last_page = ?, last_at = ?, credited_at = ?
			WHERE project_id = ? AND provider = ? AND external_id = ?`, fs, fc, fp, fa, ls, lc, lp, la, time.Now().UTC().Format(time.RFC3339), projectID, provider, externalID)
		return err
	}
	if kind == "renewal" && hash != "" {
		// a renewal keeps the credit of the customer's first payment
		var fs, fc, fp, fa, ls, lc, lp, la string
		if db.QueryRowContext(ctx, `SELECT first_source, first_campaign, first_page, first_at, last_source, last_campaign, last_page, last_at FROM payments
			WHERE project_id = ? AND customer_hash = ? AND kind = 'first_payment' ORDER BY paid_at LIMIT 1`, projectID, hash).Scan(&fs, &fc, &fp, &fa, &ls, &lc, &lp, &la) == nil {
			return set(fs, fc, fp, fa, ls, lc, lp, la)
		}
	}
	paid, err := time.Parse(time.RFC3339Nano, paidAt)
	if err != nil {
		paid = time.Now()
	}
	from := paid.Add(-Window)
	first, errF := touchIn(ctx, db, projectID, env, visitor, user, FirstTouch, from, paid)
	last, errL := touchIn(ctx, db, projectID, env, visitor, user, LastTouch, from, paid)
	name := func(t Touch, err error) string {
		if err != nil {
			return Unknown
		}
		return SourceName(t)
	}
	return set(name(first, errF), first.Campaign, first.Page, first.At, name(last, errL), last.Campaign, last.Page, last.At)
}

// pageAmount reads an amount the page saw, in the currency's smallest unit (as Paystack gives it)
func pageAmount(p map[string]any) (int64, bool) {
	switch v := p["amount"].(type) {
	case float64:
		if v > 0 && v < 1e13 {
			return int64(v), true
		}
	case string:
		var n int64
		if _, err := fmt.Sscan(v, &n); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

// BackfillPaidEvents writes the $payment event of every confirmed payment with a visitor that has
// none yet (payments from before these events existed), so goals and funnels count past sales too.
func BackfillPaidEvents(ctx context.Context, db *sql.DB) (int, error) {
	if OnPaid == nil {
		return 0, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT project_id, provider, external_id FROM payments
		WHERE event_at IS NULL AND status NOT IN ('seen', 'failed') AND (visitor_id <> '' OR user_id <> '') LIMIT 50000`)
	if err != nil {
		return 0, err
	}
	type key struct {
		project      int64
		provider, id string
	}
	var keys []key
	for rows.Next() {
		var k key
		rows.Scan(&k.project, &k.provider, &k.id)
		keys = append(keys, k)
	}
	rows.Close()
	for _, k := range keys {
		emitPaid(ctx, db, k.project, k.provider, k.id)
	}
	return len(keys), nil
}
