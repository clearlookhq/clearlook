package revenue

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* More providers (revenue PRD 4.3, RS-16), each by webhook and its own signing secret, never an
 * API key: Lemon Squeezy, Paddle Billing, Polar and Flutterwave. The address is per site and per
 * mode (test or live), so the mode comes from the connection, not the payload. Plus manual sales
 * for bank transfers and cash.
 *
 *   lemonsqueezy  X-Signature: hex HMAC-SHA256(body)
 *   paddle        Paddle-Signature: ts=…;h1=hex HMAC-SHA256("ts:body")
 *   polar         Standard Webhooks: webhook-signature v1,base64 HMAC-SHA256("id.ts.body")
 *   flutterwave   verif-hash: the secret hash set in the dashboard, compared as is */

var others = map[string]string{"lemonsqueezy": "Lemon Squeezy", "paddle": "Paddle", "polar": "Polar", "flutterwave": "Flutterwave"}

func (a *API) otherURL(provider, tok string) string {
	return strings.TrimSuffix(a.BaseURL, "/") + "/v1/revenue/" + provider + "/" + tok
}

// apiKeyLike: the provider's API keys, which Clearlook never takes
func apiKeyLike(provider, v string) bool {
	switch provider {
	case "paddle":
		return strings.Contains(v, "_apikey_")
	case "polar":
		return strings.HasPrefix(v, "polar_oat_") || strings.HasPrefix(v, "polar_pat_") || strings.HasPrefix(v, "polar_at_")
	case "flutterwave":
		return strings.HasPrefix(v, "FLWSECK") || strings.HasPrefix(v, "FLWPUBK")
	case "lemonsqueezy":
		return strings.HasPrefix(v, "eyJ") // API keys are JWTs
	}
	return false
}

func (a *API) connectOther(w http.ResponseWriter, r *http.Request) {
	prov, mode := r.PathValue("provider"), r.PathValue("mode")
	name, ok := others[prov]
	if !ok || (mode != "test" && mode != "live") {
		send(w, 404, problem("not_found", "Unknown provider or mode."))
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
		if apiKeyLike(prov, sec) {
			send(w, 400, map[string]any{"code": "secret_key", "field": "signing_secret", "message": "That's a " + name + " API key. Clearlook never needs it: paste the webhook signing secret instead."})
			return
		}
		if len(sec) < 8 || len(sec) > 300 {
			send(w, 400, map[string]any{"code": "invalid_secret", "field": "signing_secret", "message": "That doesn't look like a webhook signing secret."})
			return
		}
	}
	ctx := r.Context()
	var sealed any
	if sec != "" {
		sealed = a.Seal(sec)
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO revenue_connections (project_id, provider, mode, token, secret_sealed) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id, provider, mode) DO UPDATE SET secret_sealed = coalesce(excluded.secret_sealed, secret_sealed), last_error = NULL`,
		pid(r), prov, mode, token(), sealed); err != nil {
		send(w, 500, problem("internal", "The connection could not be saved."))
		return
	}
	var tok string
	a.DB.QueryRowContext(ctx, `SELECT token FROM revenue_connections WHERE project_id = ? AND provider = ? AND mode = ?`, pid(r), prov, mode).Scan(&tok)
	slog.Info("audit", "action", "revenue_connected", "provider", prov, "mode", mode, "project_id", pid(r), "secret_set", sec != "")
	send(w, 200, map[string]any{"provider": prov, "mode": mode, "webhook_url": a.otherURL(prov, tok), "secret_set": sec != ""})
}

// verifyOther checks the provider's signature on the raw body
func verifyOther(provider, secret string, body []byte, h http.Header, now time.Time) bool {
	mac := func(key []byte, parts ...[]byte) []byte {
		m := hmac.New(sha256.New, key)
		for _, p := range parts {
			m.Write(p)
		}
		return m.Sum(nil)
	}
	switch provider {
	case "lemonsqueezy":
		got, err := hex.DecodeString(h.Get("X-Signature"))
		return err == nil && hmac.Equal(got, mac([]byte(secret), body))
	case "paddle":
		var ts, h1 string
		for _, part := range strings.Split(h.Get("Paddle-Signature"), ";") {
			k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch k {
			case "ts":
				ts = v
			case "h1":
				if h1 == "" {
					h1 = v
				}
			}
		}
		t, err := strconv.ParseInt(ts, 10, 64)
		if err != nil || math.Abs(now.Sub(time.Unix(t, 0)).Seconds()) > 300 {
			return false
		}
		got, err := hex.DecodeString(h1)
		return err == nil && hmac.Equal(got, mac([]byte(secret), []byte(ts+":"), body))
	case "polar":
		id, ts := h.Get("webhook-id"), h.Get("webhook-timestamp")
		t, err := strconv.ParseInt(ts, 10, 64)
		if id == "" || err != nil || math.Abs(now.Sub(time.Unix(t, 0)).Seconds()) > 300 {
			return false
		}
		// Standard Webhooks: whsec_ + base64 key; Polar's older secrets are used as their bytes
		keys := [][]byte{[]byte(secret)}
		if k, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_")); err == nil && strings.HasPrefix(secret, "whsec_") {
			keys = append([][]byte{k}, keys...)
		}
		for _, sig := range strings.Fields(h.Get("webhook-signature")) {
			v, b64, ok := strings.Cut(sig, ",")
			if !ok || v != "v1" {
				continue
			}
			got, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				continue
			}
			for _, k := range keys {
				if hmac.Equal(got, mac(k, []byte(id+"."+ts+"."), body)) {
					return true
				}
			}
		}
		return false
	case "flutterwave":
		v := h.Get("verif-hash")
		return v != "" && hmac.Equal([]byte(v), []byte(secret))
	}
	return false
}

func (a *API) otherWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	prov := r.PathValue("provider")
	if _, ok := others[prov]; !ok {
		send(w, 404, problem("not_found", "Unknown provider."))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		send(w, 400, problem("invalid_body", "Unreadable."))
		return
	}
	var project int64
	var mode string
	var sealed []byte
	if a.DB.QueryRowContext(ctx, `SELECT project_id, mode, secret_sealed FROM revenue_connections WHERE token = ? AND provider = ?`, r.PathValue("token"), prov).Scan(&project, &mode, &sealed) != nil {
		send(w, 404, problem("not_found", "No connection for this address."))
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
	if !verifyOther(prov, secret, body, r.Header, a.now()) {
		a.note(ctx, project, mode, "An event's signature didn't match the signing secret.")
		send(w, 401, problem("bad_signature", "The signature doesn't match."))
		return
	}
	a.DB.ExecContext(ctx, `UPDATE revenue_connections SET last_event_at = ?, last_error = NULL WHERE token = ? AND provider = ?`, a.now().UTC().Format(time.RFC3339), r.PathValue("token"), prov)
	env := map[bool]string{true: "test", false: "production"}[mode == "test"]
	if err := a.applyOther(ctx, project, env, prov, body); err != nil {
		slog.Warn("revenue: event not recorded", "provider", prov, "project_id", project, "err", err)
		send(w, 500, problem("internal", "Try again."))
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

// one normalised event from any of the four
type sale struct {
	kind       string // payment | refund | churn_cancelled | churn_failed
	id         string // the payment's id (for a refund: the payment refunded)
	amount     int64  // smallest unit; for a refund the amount refunded so far
	currency   string
	customer   string
	visitor    string
	userID     string
	paymentKnd string // one_time | first_payment | renewal
	sub        string
	at         time.Time
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}
func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}
func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// parseOther reads each provider's payload into sales
func parseOther(prov string, body []byte, now time.Time) []sale {
	var root map[string]any
	if json.Unmarshal(body, &root) != nil {
		return nil
	}
	data := obj(root["data"])
	at := func(fields ...string) time.Time {
		for _, f := range fields {
			if t, err := time.Parse(time.RFC3339Nano, str(data[f])); err == nil {
				return t
			}
			if t, err := time.Parse(time.RFC3339Nano, str(obj(data["attributes"])[f])); err == nil {
				return t
			}
		}
		return now
	}
	switch prov {
	case "lemonsqueezy":
		meta := obj(root["meta"])
		ev := str(meta["event_name"])
		attr := obj(data["attributes"])
		custom := obj(meta["custom_data"])
		s := sale{currency: str(attr["currency"]), customer: str(attr["customer_id"]), visitor: str(custom["clearlook_vid"]), userID: str(custom["clearlook_uid"]), at: at("created_at")}
		if s.customer == "" {
			s.customer = str(attr["user_email"])
		}
		total, _ := num(attr["total"])
		switch ev {
		case "order_created":
			// every first payment is an order (a subscription's too); renewals come as invoices
			s.kind, s.id, s.amount, s.paymentKnd = "payment", "order:"+str(data["id"]), int64(math.Round(total)), "one_time"
		case "subscription_payment_success":
			if str(attr["billing_reason"]) == "initial" {
				return nil // its order already counted it
			}
			s.kind, s.id, s.amount, s.paymentKnd = "payment", "invoice:"+str(data["id"]), int64(math.Round(total)), "renewal"
			s.sub = str(attr["subscription_id"])
		case "order_refunded", "subscription_payment_refunded":
			ref, _ := num(attr["refunded_amount"])
			pre := map[bool]string{true: "order:", false: "invoice:"}[ev == "order_refunded"]
			s.kind, s.id, s.amount = "refund", pre+str(data["id"]), int64(math.Round(ref))
		case "subscription_cancelled":
			s.kind, s.sub = "churn_cancelled", str(data["id"])
		case "subscription_payment_failed":
			s.kind, s.sub = "churn_failed", str(attr["subscription_id"])
		default:
			return nil
		}
		return []sale{s}
	case "paddle":
		ev := str(root["event_type"])
		custom := obj(data["custom_data"])
		s := sale{customer: str(data["customer_id"]), visitor: str(custom["clearlook_vid"]), userID: str(custom["clearlook_uid"]), currency: str(data["currency_code"]), at: at("billed_at", "updated_at", "created_at")}
		switch ev {
		case "transaction.completed":
			totals := obj(obj(data["details"])["totals"])
			total, _ := num(totals["grand_total"])
			if total == 0 {
				total, _ = num(totals["total"])
			}
			s.kind, s.id, s.amount, s.sub = "payment", str(data["id"]), int64(math.Round(total)), str(data["subscription_id"])
			switch str(data["origin"]) {
			case "subscription_recurring":
				s.paymentKnd = "renewal"
			default:
				s.paymentKnd = map[bool]string{true: "first_payment", false: "one_time"}[s.sub != ""]
			}
		case "adjustment.created", "adjustment.updated":
			if str(data["action"]) != "refund" || (str(data["status"]) != "approved" && str(data["status"]) != "") {
				return nil
			}
			total, _ := num(obj(data["totals"])["total"])
			s.kind, s.id, s.amount = "refund", str(data["transaction_id"]), int64(math.Round(total))
		case "subscription.canceled":
			s.kind, s.sub = "churn_cancelled", str(data["id"])
		case "transaction.payment_failed":
			s.kind, s.sub = "churn_failed", str(data["subscription_id"])
		default:
			return nil
		}
		return []sale{s}
	case "polar":
		ev := str(root["type"])
		meta := obj(data["metadata"])
		s := sale{customer: str(data["customer_id"]), currency: str(data["currency"]), visitor: str(meta["clearlook_vid"]), userID: str(meta["clearlook_uid"]), at: at("created_at")}
		if c := obj(data["customer"]); c != nil && s.customer == "" {
			s.customer = str(c["email"])
		}
		switch ev {
		case "order.paid":
			total, _ := num(data["total_amount"])
			if total == 0 {
				total, _ = num(data["amount"])
			}
			s.kind, s.id, s.amount, s.sub = "payment", str(data["id"]), int64(math.Round(total)), str(data["subscription_id"])
			switch str(data["billing_reason"]) {
			case "subscription_cycle":
				s.paymentKnd = "renewal"
			case "subscription_create":
				s.paymentKnd = "first_payment"
			default:
				s.paymentKnd = "one_time"
			}
		case "order.refunded":
			ref, _ := num(data["refunded_amount"])
			s.kind, s.id, s.amount = "refund", str(data["id"]), int64(math.Round(ref))
		case "subscription.canceled", "subscription.revoked":
			s.kind, s.sub = "churn_cancelled", str(data["id"])
		case "subscription.past_due":
			s.kind, s.sub = "churn_failed", str(data["id"])
		default:
			return nil
		}
		return []sale{s}
	case "flutterwave":
		ev := str(root["event"])
		if ev != "charge.completed" || !strings.EqualFold(str(data["status"]), "successful") {
			return nil
		}
		meta := obj(data["meta"])
		amount, _ := num(data["amount"]) // major units in v3
		cur := strings.ToUpper(str(data["currency"]))
		minor := int64(math.Round(amount * 100))
		if noMinor[cur] {
			minor = int64(math.Round(amount))
		}
		s := sale{kind: "payment", id: str(data["tx_ref"]), amount: minor, currency: cur, visitor: str(meta["clearlook_vid"]), userID: str(meta["clearlook_uid"]), paymentKnd: "one_time", at: at("created_at")}
		if s.id == "" {
			s.id = str(data["id"])
		}
		if c := obj(data["customer"]); c != nil {
			s.customer = str(c["email"])
		}
		return []sale{s}
	}
	return nil
}

func (a *API) applyOther(ctx context.Context, project int64, env, prov string, body []byte) error {
	for _, s := range parseOther(prov, body, a.now()) {
		hash := ""
		if s.customer != "" && a.Salt != nil {
			hash = CustomerHash(a.Salt(project), s.customer)
		}
		switch s.kind {
		case "payment":
			if s.id == "" || s.amount <= 0 || len(s.currency) != 3 {
				continue
			}
			v, u := clip(s.visitor, 128), clip(s.userID, 200)
			if v == "" && u == "" {
				a.DB.QueryRowContext(ctx, `SELECT device_id, user_id FROM payment_refs WHERE project_id = ? AND provider = ? AND reference = ?`, project, prov, s.id).Scan(&v, &u)
			}
			if err := Record(ctx, a.DB, Payment{ProjectID: project, Environment: env, Provider: prov, ExternalID: s.id, AmountMinor: s.amount, Currency: s.currency, Kind: s.paymentKnd,
				CustomerHash: hash, VisitorID: v, UserID: u, PaidAt: s.at}); err != nil {
				return err
			}
			if err := Credit(ctx, a.DB, project, prov, s.id); err != nil {
				return err
			}
		case "refund":
			if s.id == "" || s.amount <= 0 {
				continue
			}
			if _, err := a.DB.ExecContext(ctx, `UPDATE payments SET refunded_minor = min(amount_minor, max(refunded_minor, ?)),
				status = CASE WHEN max(refunded_minor, ?) >= amount_minor THEN 'refunded' ELSE 'partially_refunded' END
				WHERE project_id = ? AND provider = ? AND external_id = ?`, s.amount, s.amount, project, prov, s.id); err != nil {
				return err
			}
		case "churn_cancelled", "churn_failed":
			if s.sub == "" {
				continue
			}
			kind := strings.TrimPrefix(s.kind, "churn_")
			if _, err := a.DB.ExecContext(ctx, `INSERT INTO revenue_churn (project_id, environment, provider, subscription, customer_hash, kind, at) VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT DO NOTHING`, project, env, prov, s.sub, hash, kind, a.now().UTC().Format(time.RFC3339Nano)); err != nil {
				return err
			}
		}
	}
	return nil
}

// manualSale: a bank transfer or cash sale, typed in, with the source if the seller knows it
func (a *API) manualSale(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Amount   float64 `json:"amount"` // major units, as people type them
		Currency string  `json:"currency"`
		Date     string  `json:"date"`
		Source   string  `json:"source"`
		Customer string  `json:"customer"`
		Note     string  `json:"note"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in) != nil || in.Amount <= 0 || in.Amount > 1e11 || len(strings.TrimSpace(in.Currency)) != 3 {
		send(w, 400, problem("invalid_body", "Send an amount and a three-letter currency."))
		return
	}
	cur := strings.ToUpper(strings.TrimSpace(in.Currency))
	paid := a.now()
	if d, err := time.Parse("2006-01-02", in.Date); err == nil {
		paid = d.Add(12 * time.Hour)
	}
	minor := int64(math.Round(in.Amount * 100))
	if noMinor[cur] {
		minor = int64(math.Round(in.Amount))
	}
	hash := ""
	if c := strings.TrimSpace(in.Customer); c != "" && a.Salt != nil {
		hash = CustomerHash(a.Salt(pid(r)), c)
	}
	id := "manual_" + token()[:16]
	ctx := r.Context()
	if err := Record(ctx, a.DB, Payment{ProjectID: pid(r), Provider: "manual", ExternalID: id, AmountMinor: minor, Currency: cur, CustomerHash: hash, PaidAt: paid}); err != nil {
		send(w, 500, problem("internal", "The sale could not be saved."))
		return
	}
	src := clip(strings.TrimSpace(in.Source), 60)
	if src == "" {
		src = Unknown
	}
	a.DB.ExecContext(ctx, `UPDATE payments SET first_source = ?, last_source = ?, first_campaign = ?, credited_at = ? WHERE project_id = ? AND provider = 'manual' AND external_id = ?`,
		src, src, clip(strings.TrimSpace(in.Note), 80), time.Now().UTC().Format(time.RFC3339), pid(r), id)
	slog.Info("audit", "action", "revenue_manual_sale", "project_id", pid(r), "amount", fmt.Sprintf("%.2f %s", in.Amount, cur))
	send(w, 200, map[string]any{"ok": true, "id": id})
}
