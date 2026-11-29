package revenue

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * PAYSTACK, WITHOUT THE SECRET KEY (DB-3, RV-2)
 *
 *   connect   per site and mode (test, live): Clearlook gives a webhook address, the seller pastes
 *             Paystack's webhook signing secret (whsec_…, Developers > API configuration). It
 *             checks signatures only; it can't read balances or move money. The API secret key
 *             is never asked for.
 *   verify    Paystack-Signature: t=<unix>,v1=<whk_ key id>:<hex HMAC-SHA512 of "t." + raw body,
 *             keyed with the whole whsec_ secret>; any v1 may match (rotation sends two); older
 *             or newer than 300 s is refused (replays)
 *   events    charge.success → a payment (reference is its id, amount in the smallest unit);
 *             refund.processed → its refund; everything else is acknowledged and ignored
 *   visitor   metadata.clearlook_vid if the checkout carried it, else the reference the script
 *             saw succeed in the browser (payment_refs); the amount only ever comes from here
 * ───────────────────────────────────────────────────────── */

// Guard checks a project role before a handler runs
type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// API is the payment-provider side of revenue by source
type API struct {
	DB      *sql.DB
	BaseURL string
	Seal    func(string) []byte
	Open    func([]byte) (string, error)
	Salt    func(projectID int64) string // per-project salt for customer hashes
	Now     func() time.Time             // tests
	// Visitors: each paying visitor's value for an event dimension (country, device, browser…),
	// read from the event store; nil leaves those panels Unattributed
	Visitors func(ctx context.Context, project int64, deviceIDs []string, dimension string) (map[string]string, error)
}

const tolerance = 300 * time.Second

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func token() string {
	b := make([]byte, 18)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Mount: the connect API for the project's admins, and the provider's webhook address
func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/revenue/connections"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("GET /api/projects/{id}/revenue/report", guard("viewer", a.report))
	mux.HandleFunc("POST /api/projects/{id}/revenue/ltv", guard("viewer", a.ltv))
	mux.HandleFunc("GET /api/projects/{id}/revenue/payments.csv", guard("viewer", a.exportCSV))
	mux.HandleFunc("GET /api/projects/{id}/revenue/campaigns", guard("viewer", a.byCampaign))
	mux.HandleFunc("GET /api/projects/{id}/revenue/survey", guard("viewer", a.getSurvey))
	mux.HandleFunc("PUT /api/projects/{id}/revenue/survey", guard("admin", a.putSurvey))
	mux.HandleFunc("GET /api/projects/{id}/revenue/drill", guard("viewer", a.drill))
	mux.HandleFunc("GET /api/projects/{id}/revenue/by", guard("viewer", a.byDimension))
	mux.HandleFunc("POST /api/projects/{id}/revenue/import/paystack", guard("admin", a.importPaystack))
	mux.HandleFunc("PUT "+p+"/paystack/{mode}", guard("admin", a.connectPaystack))
	mux.HandleFunc("DELETE "+p+"/paystack/{mode}", guard("admin", a.disconnect))
	mux.HandleFunc("POST /v1/revenue/paystack/{token}", a.paystackWebhook)
	mux.HandleFunc("POST "+p+"/paystack/{mode}/forward-key", guard("admin", a.forwardKey))
	mux.HandleFunc("POST /v1/revenue/paystack/{token}/forward", a.paystackForward)
	mux.HandleFunc("POST /v1/revenue", a.recordAPI)
	mux.HandleFunc("PUT "+p+"/stripe/{mode}", guard("admin", a.connectStripe))
	mux.HandleFunc("DELETE "+p+"/stripe/{mode}", guard("admin", a.disconnect))
	mux.HandleFunc("POST /v1/revenue/stripe/{token}", a.stripeWebhook)
	mux.HandleFunc("PUT "+p+"/{provider}/{mode}", guard("admin", a.connectOther))
	mux.HandleFunc("DELETE "+p+"/{provider}/{mode}", guard("admin", a.disconnectOther))
	mux.HandleFunc("POST /v1/revenue/{provider}/{token}", a.otherWebhook)
	mux.HandleFunc("POST /api/projects/{id}/revenue/manual", guard("editor", a.manualSale))
}

func (a *API) hookURL(tok string) string {
	return strings.TrimSuffix(a.BaseURL, "/") + "/v1/revenue/paystack/" + tok
}

// list: each connection with its address and when it last heard from the provider (never the secret)
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT provider, mode, token, secret_sealed IS NOT NULL, forward_hash IS NOT NULL, coalesce(last_event_at, ''), coalesce(last_error, '') FROM revenue_connections WHERE project_id = ? ORDER BY provider, mode`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Connections could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var prov, mode, tok, last, lastErr string
		var hasSecret, hasForward bool
		rows.Scan(&prov, &mode, &tok, &hasSecret, &hasForward, &last, &lastErr)
		hook := a.hookURL(tok)
		if prov == "stripe" {
			hook = a.stripeURL(tok)
		} else if _, ok := others[prov]; ok {
			hook = a.otherURL(prov, tok)
		}
		out = append(out, map[string]any{"provider": prov, "mode": mode, "webhook_url": hook, "forward_url": a.hookURL(tok) + "/forward", "secret_set": hasSecret, "forward_set": hasForward, "last_event_at": last, "last_error": lastErr})
	}
	send(w, 200, map[string]any{"connections": out})
}

// connectPaystack makes (or keeps) the site's webhook address for a mode, and sets its signing
// secret when one is sent. Without a secret it just gives the address, for the first step.
func (a *API) connectPaystack(w http.ResponseWriter, r *http.Request) {
	mode := r.PathValue("mode")
	if mode != "test" && mode != "live" {
		send(w, 404, problem("not_found", "The mode is test or live."))
		return
	}
	var in struct {
		SigningSecret string `json:"signing_secret"`
	}
	if r.ContentLength > 0 && json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	sec := strings.TrimSpace(in.SigningSecret)
	if sec != "" {
		if strings.HasPrefix(sec, "sk_") {
			send(w, 400, map[string]any{"code": "secret_key", "field": "signing_secret", "message": "That's your Paystack secret key. Clearlook never needs it: paste the webhook signing secret instead, which starts with whsec_ (Developers › API configuration)."})
			return
		}
		if !strings.HasPrefix(sec, "whsec_") || len(sec) < 16 || len(sec) > 200 {
			send(w, 400, map[string]any{"code": "invalid_secret", "field": "signing_secret", "message": "The signing secret starts with whsec_. Find it in Paystack under Developers › API configuration."})
			return
		}
	}
	ctx := r.Context()
	tok := token()
	var sealed any
	if sec != "" {
		sealed = a.Seal(sec)
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO revenue_connections (project_id, provider, mode, token, secret_sealed) VALUES (?, 'paystack', ?, ?, ?)
		ON CONFLICT (project_id, provider, mode) DO UPDATE SET secret_sealed = coalesce(excluded.secret_sealed, secret_sealed), last_error = NULL`,
		pid(r), mode, tok, sealed); err != nil {
		send(w, 500, problem("internal", "The connection could not be saved."))
		return
	}
	a.DB.QueryRowContext(ctx, `SELECT token FROM revenue_connections WHERE project_id = ? AND provider = 'paystack' AND mode = ?`, pid(r), mode).Scan(&tok)
	slog.Info("audit", "action", "revenue_connected", "provider", "paystack", "mode", mode, "project_id", pid(r), "secret_set", sec != "")
	send(w, 200, map[string]any{"provider": "paystack", "mode": mode, "webhook_url": a.hookURL(tok), "secret_set": sec != ""})
}

func (a *API) disconnect(w http.ResponseWriter, r *http.Request) {
	prov := "paystack"
	if strings.Contains(r.URL.Path, "/stripe/") {
		prov = "stripe"
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM revenue_connections WHERE project_id = ? AND provider = ? AND mode = ?`, pid(r), prov, r.PathValue("mode"))
	slog.Info("audit", "action", "revenue_disconnected", "provider", prov, "mode", r.PathValue("mode"), "project_id", pid(r))
	send(w, 200, map[string]any{"ok": true})
}

// VerifyPaystack checks a Paystack-Signature header against a signing secret, as Paystack's docs
// describe; it gives the key id that matched
func VerifyPaystack(secret string, body []byte, header string, now time.Time) (string, bool) {
	var t int64 = -1
	type sig struct{ kid, hex string }
	var sigs []sig
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			n, err := strconv.ParseInt(v, 10, 64)
			if t != -1 || err != nil || n < 0 {
				return "", false
			}
			t = n
		case "v1":
			if kid, h, ok := strings.Cut(v, ":"); ok {
				sigs = append(sigs, sig{kid, h})
			}
		}
	}
	if t < 0 || len(sigs) == 0 {
		return "", false
	}
	if d := now.Sub(time.Unix(t, 0)); d > tolerance || d < -tolerance {
		return "", false
	}
	m := hmac.New(sha512.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(t, 10) + "."))
	m.Write(body)
	want := m.Sum(nil)
	for _, s := range sigs {
		got, err := hex.DecodeString(s.hex)
		if err != nil || len(got) != sha512.Size {
			continue
		}
		if hmac.Equal(want, got) {
			return s.kid, true
		}
	}
	return "", false
}

type paystackEvent struct {
	Event string `json:"event"`
	Data  struct {
		ID                   json.Number     `json:"id"`
		Domain               string          `json:"domain"` // test | live
		Status               string          `json:"status"`
		Reference            string          `json:"reference"`
		TransactionReference string          `json:"transaction_reference"` // refunds
		Amount               json.Number     `json:"amount"`
		Currency             string          `json:"currency"`
		PaidAt               string          `json:"paid_at"`
		Metadata             json.RawMessage `json:"metadata"`
		Plan                 json.RawMessage `json:"plan"`
		Customer             struct {
			Email        string `json:"email"`
			CustomerCode string `json:"customer_code"`
		} `json:"customer"`
		SubscriptionCode string `json:"subscription_code"` // subscription.* events
		Subscription     struct {
			SubscriptionCode string `json:"subscription_code"`
		} `json:"subscription"` // invoice.* events
		CreatedAt string `json:"createdAt"`
	} `json:"data"`
}

// forwardKey makes (or replaces) the site's forward key for a mode and shows it once
func (a *API) forwardKey(w http.ResponseWriter, r *http.Request) {
	mode := r.PathValue("mode")
	if mode != "test" && mode != "live" {
		send(w, 404, problem("not_found", "The mode is test or live."))
		return
	}
	ctx := r.Context()
	a.DB.ExecContext(ctx, `INSERT INTO revenue_connections (project_id, provider, mode, token) VALUES (?, 'paystack', ?, ?) ON CONFLICT (project_id, provider, mode) DO NOTHING`, pid(r), mode, token())
	key := "rv_" + mode + "_" + token()
	sum := sha512.Sum512([]byte(key))
	if _, err := a.DB.ExecContext(ctx, `UPDATE revenue_connections SET forward_hash = ? WHERE project_id = ? AND provider = 'paystack' AND mode = ?`, hex.EncodeToString(sum[:]), pid(r), mode); err != nil {
		send(w, 500, problem("internal", "The key could not be made."))
		return
	}
	var tok string
	a.DB.QueryRowContext(ctx, `SELECT token FROM revenue_connections WHERE project_id = ? AND provider = 'paystack' AND mode = ?`, pid(r), mode).Scan(&tok)
	slog.Info("audit", "action", "revenue_forward_key", "provider", "paystack", "mode", mode, "project_id", pid(r))
	send(w, 200, map[string]any{"key": key, "forward_url": a.hookURL(tok) + "/forward", "note": "Shown once. It can only send this site's Paystack events to Clearlook."})
}

// paystackForward takes a Paystack event the seller's own server already received and checked,
// sent on as is with the site's forward key
func (a *API) paystackForward(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !strings.HasPrefix(key, "rv_") {
		send(w, 401, problem("bad_key", "Send the forward key as Authorization: Bearer rv_…"))
		return
	}
	var ev paystackEvent
	if json.Unmarshal(body, &ev) != nil || ev.Event == "" {
		send(w, 400, problem("invalid_body", "Send Paystack's event body as it came."))
		return
	}
	mode := map[bool]string{true: "test", false: "live"}[ev.Data.Domain == "test"]
	sum := sha512.Sum512([]byte(key))
	var project int64
	var want sql.NullString
	if a.DB.QueryRowContext(ctx, `SELECT project_id, forward_hash FROM revenue_connections WHERE token = ? AND provider = 'paystack' AND mode = ?`, r.PathValue("token"), mode).Scan(&project, &want) != nil ||
		!want.Valid || !hmac.Equal([]byte(want.String), []byte(hex.EncodeToString(sum[:]))) {
		send(w, 401, problem("bad_key", "That forward key isn't this site's, for this mode."))
		return
	}
	a.DB.ExecContext(ctx, `UPDATE revenue_connections SET last_event_at = ?, last_error = NULL WHERE token = ? AND mode = ?`, a.now().UTC().Format(time.RFC3339), r.PathValue("token"), mode)
	if err := a.apply(ctx, project, ev); err != nil {
		slog.Warn("revenue: forwarded paystack event not recorded", "project_id", project, "err", err)
		send(w, 500, problem("internal", "Try again."))
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

// apply records what a genuine Paystack event says
func (a *API) apply(ctx context.Context, project int64, ev paystackEvent) error {
	switch ev.Event {
	case "charge.success":
		return a.chargeSuccess(ctx, project, ev)
	case "subscription.disable", "subscription.not_renew", "invoice.payment_failed":
		return a.churn(ctx, project, ev)
	case "refund.processed":
		amt, _ := ev.Data.Amount.Int64()
		if ev.Data.TransactionReference != "" && amt > 0 {
			_, err := a.DB.ExecContext(ctx, `UPDATE payments SET refunded_minor = min(amount_minor, refunded_minor + ?),
				status = CASE WHEN refunded_minor + ? >= amount_minor THEN 'refunded' ELSE 'partially_refunded' END
				WHERE project_id = ? AND provider = 'paystack' AND external_id = ?`, amt, amt, project, ev.Data.TransactionReference)
			return err
		}
	}
	return nil
}

// paystackWebhook takes Paystack's events for one site. It answers 200 to anything genuine,
// including events it doesn't use, so Paystack doesn't retry them for 72 hours.
func (a *API) paystackWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		send(w, 400, problem("invalid_body", "Unreadable."))
		return
	}
	var ev paystackEvent
	json.Unmarshal(body, &ev)
	mode := "live"
	if ev.Data.Domain == "test" {
		mode = "test"
	}
	var project int64
	var sealed []byte
	if a.DB.QueryRowContext(ctx, `SELECT project_id, secret_sealed FROM revenue_connections WHERE token = ? AND provider = 'paystack' AND mode = ?`, r.PathValue("token"), mode).Scan(&project, &sealed) != nil {
		send(w, 404, problem("not_found", "No Paystack connection for this address and mode."))
		return
	}
	if len(sealed) == 0 {
		a.note(ctx, project, mode, "An event arrived before the signing secret was set.")
		send(w, 401, problem("no_secret", "Set the signing secret in Clearlook first."))
		return
	}
	secret, err := a.Open(sealed)
	if err != nil {
		send(w, 500, problem("internal", "The secret could not be read."))
		return
	}
	if _, ok := VerifyPaystack(secret, body, r.Header.Get("Paystack-Signature"), a.now()); !ok {
		msg := "An event's signature didn't match the signing secret."
		if r.Header.Get("Paystack-Signature") == "" {
			msg = "Paystack sent an event without its new signature: generate a webhook signing secret for this mode in Paystack (Developers › API configuration)."
		}
		a.note(ctx, project, mode, msg)
		send(w, 401, problem("bad_signature", "The signature doesn't match."))
		return
	}
	a.DB.ExecContext(ctx, `UPDATE revenue_connections SET last_event_at = ?, last_error = NULL WHERE token = ? AND mode = ?`, a.now().UTC().Format(time.RFC3339), r.PathValue("token"), mode)
	if err := a.apply(ctx, project, ev); err != nil {
		slog.Warn("revenue: paystack payment not recorded", "project_id", project, "err", err)
		send(w, 500, problem("internal", "Try again."))
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

func (a *API) note(ctx context.Context, project int64, mode, msg string) {
	a.DB.ExecContext(ctx, `UPDATE revenue_connections SET last_error = ? WHERE project_id = ? AND provider = 'paystack' AND mode = ?`, msg, project, mode)
}

func (a *API) chargeSuccess(ctx context.Context, project int64, ev paystackEvent) error {
	d := ev.Data
	if d.Reference == "" {
		return errors.New("no reference")
	}
	amt, err := d.Amount.Int64()
	if err != nil {
		return fmt.Errorf("amount: %w", err)
	}
	paid, err := time.Parse(time.RFC3339, d.PaidAt)
	if err != nil {
		paid = a.now()
	}
	// the visitor the checkout carried, when the site added it
	var meta struct {
		VID    string `json:"clearlook_vid"`
		UserID string `json:"clearlook_uid"`
	}
	json.Unmarshal(d.Metadata, &meta)
	cust := d.Customer.CustomerCode
	if cust == "" {
		cust = d.Customer.Email
	}
	salt := ""
	if a.Salt != nil {
		salt = a.Salt(project)
	}
	hash := CustomerHash(salt, cust)
	kind := "one_time"
	if plan := strings.TrimSpace(string(d.Plan)); plan != "" && plan != "{}" && plan != "null" {
		// a plan's first payment from this customer is a new customer; later ones are renewals
		var before int
		a.DB.QueryRowContext(ctx, `SELECT count(*) FROM payments WHERE project_id = ? AND customer_hash = ? AND kind IN ('first_payment', 'renewal') AND external_id <> ?`, project, hash, d.Reference).Scan(&before)
		kind = map[bool]string{true: "renewal", false: "first_payment"}[before > 0]
	}
	if meta.VID == "" {
		// the browser saw this payment succeed first: its visitor
		a.DB.QueryRowContext(ctx, `SELECT device_id, user_id FROM payment_refs WHERE project_id = ? AND provider = 'paystack' AND reference = ?`, project, d.Reference).Scan(&meta.VID, &meta.UserID)
	}
	env := "production"
	if d.Domain == "test" {
		env = "test"
	}
	if err := Record(ctx, a.DB, Payment{ProjectID: project, Environment: env, Provider: "paystack", ExternalID: d.Reference, AmountMinor: amt, Currency: d.Currency,
		Kind: kind, CustomerHash: hash, VisitorID: meta.VID, UserID: meta.UserID, PaidAt: paid}); err != nil {
		return err
	}
	return Credit(ctx, a.DB, project, "paystack", d.Reference)
}

// recordAPI (revenue PRD 8.2, path C and manual tools): one payment sent with a site's
// revenue-only key. It can record, never read.
//
//	POST /v1/revenue  Authorization: Bearer rv_…
//	{"provider":"stripe","reference":"pi_1","amount":4500,"currency":"USD","customer":"cus_1","visitor_id":"…","paid_at":"…","renewal":false,"refunded":0}
func (a *API) recordAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !strings.HasPrefix(key, "rv_") {
		send(w, 401, problem("bad_key", "Send the revenue key as Authorization: Bearer rv_…"))
		return
	}
	sum := sha512.Sum512([]byte(key))
	var project int64
	var mode string
	if a.DB.QueryRowContext(ctx, `SELECT project_id, mode FROM revenue_connections WHERE forward_hash = ?`, hex.EncodeToString(sum[:])).Scan(&project, &mode) != nil {
		send(w, 401, problem("bad_key", "That revenue key isn't known."))
		return
	}
	var in struct {
		Provider  string `json:"provider"`
		Reference string `json:"reference"`
		Amount    int64  `json:"amount"`
		Currency  string `json:"currency"`
		Customer  string `json:"customer"`
		VisitorID string `json:"visitor_id"`
		UserID    string `json:"user_id"`
		PaidAt    string `json:"paid_at"`
		Renewal   bool   `json:"renewal"`
		Refunded  int64  `json:"refunded"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || in.Reference == "" || in.Amount <= 0 || len(in.Currency) != 3 {
		send(w, 400, problem("invalid_body", "Send reference, amount (in the smallest unit, like kobo or cents) and a three-letter currency."))
		return
	}
	prov := strings.ToLower(in.Provider)
	if prov == "" {
		prov = "manual"
	}
	if len(prov) > 32 || len(in.Reference) > 200 {
		send(w, 400, problem("invalid_body", "provider or reference is too long."))
		return
	}
	paid := a.now()
	if t, err := time.Parse(time.RFC3339, in.PaidAt); err == nil && t.Before(paid.Add(time.Hour)) {
		paid = t
	}
	if in.VisitorID == "" && in.UserID == "" {
		a.DB.QueryRowContext(ctx, `SELECT device_id, user_id FROM payment_refs WHERE project_id = ? AND provider = ? AND reference = ?`, project, prov, in.Reference).Scan(&in.VisitorID, &in.UserID)
	}
	kind, hash := "one_time", ""
	if in.Customer != "" {
		hash = CustomerHash(a.Salt(project), in.Customer)
		kind = "first_payment"
	}
	if in.Renewal {
		kind = "renewal"
	}
	env := "production"
	if mode == "test" {
		env = "test"
	}
	p := Payment{ProjectID: project, Environment: env, Provider: prov, ExternalID: in.Reference, AmountMinor: in.Amount, Currency: in.Currency, Kind: kind,
		CustomerHash: hash, VisitorID: clip(in.VisitorID, 128), UserID: clip(in.UserID, 200), PaidAt: paid}
	if in.Refunded > 0 {
		p.RefundedMinor = min(in.Refunded, in.Amount)
		p.Status = "partially_refunded"
		if p.RefundedMinor >= in.Amount {
			p.Status = "refunded"
		}
	}
	if err := Record(ctx, a.DB, p); err != nil {
		send(w, 500, problem("internal", "Try again."))
		return
	}
	Credit(ctx, a.DB, project, prov, in.Reference)
	send(w, 200, map[string]any{"ok": true})
}

// churn records a customer who stopped paying: a cancelled subscription, or a renewal that failed
func (a *API) churn(ctx context.Context, project int64, ev paystackEvent) error {
	d := ev.Data
	cust := d.Customer.CustomerCode
	if cust == "" {
		cust = d.Customer.Email
	}
	sub := d.SubscriptionCode
	if sub == "" {
		sub = d.Subscription.SubscriptionCode
	}
	if sub == "" {
		sub = cust
	}
	if sub == "" {
		return nil
	}
	kind := "cancelled"
	if ev.Event == "invoice.payment_failed" {
		kind = "failed"
	}
	hash := ""
	if cust != "" && a.Salt != nil {
		hash = CustomerHash(a.Salt(project), cust)
	}
	env := "production"
	if d.Domain == "test" {
		env = "test"
	}
	_, err := a.DB.ExecContext(ctx, `INSERT INTO revenue_churn (project_id, environment, provider, subscription, customer_hash, kind, at) VALUES (?, ?, 'paystack', ?, ?, ?, ?)
		ON CONFLICT (project_id, provider, subscription, kind) DO NOTHING`, project, env, sub, hash, kind, a.now().UTC().Format(time.RFC3339Nano))
	return err
}

func (a *API) disconnectOther(w http.ResponseWriter, r *http.Request) {
	prov := r.PathValue("provider")
	if _, ok := others[prov]; !ok {
		send(w, 404, problem("not_found", "Unknown provider."))
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM revenue_connections WHERE project_id = ? AND provider = ? AND mode = ?`, pid(r), prov, r.PathValue("mode"))
	slog.Info("audit", "action", "revenue_disconnected", "provider", prov, "mode", r.PathValue("mode"), "project_id", pid(r))
	send(w, 200, map[string]any{"ok": true})
}
