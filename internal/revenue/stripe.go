package revenue

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* Stripe (revenue PRD 4.2, RS-12), by webhook: Clearlook gives each site its own address, the
 * seller pastes it into Stripe (Developers › Webhooks) and pastes back the endpoint's signing
 * secret (whsec_…), which can only check that an event came from Stripe. A secret or restricted
 * API key is refused, as with Paystack.
 *
 *   checkout.session.completed (mode payment)   a one-off payment
 *   invoice.paid                                a subscription's first payment or a renewal
 *   charge.refunded                             the refund, by payment intent or invoice
 *   customer.subscription.deleted               cancelled (churn)
 *   invoice.payment_failed                      a failed renewal (churn)
 *
 * The visitor comes from client_reference_id (Clearlook's script adds it to Payment Links) or
 * metadata.clearlook_vid; else from the reference the page saw; else Unknown. */

// VerifyStripe checks Stripe-Signature (t=…,v1=…): HMAC-SHA256 of "t.body" with the endpoint secret,
// at most 300 seconds old; any of several v1 values may match (during a secret roll)
func VerifyStripe(secret string, body []byte, header string, now time.Time) bool {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return false
	}
	if d := now.Sub(time.Unix(t, 0)); d > 300*time.Second || d < -300*time.Second {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	want := hex.EncodeToString(m.Sum(nil))
	for _, s := range sigs {
		if hmac.Equal([]byte(s), []byte(want)) {
			return true
		}
	}
	return false
}

type stripeEvent struct {
	Type     string `json:"type"`
	Livemode bool   `json:"livemode"`
	Data     struct {
		Object struct {
			ID                string            `json:"id"`
			Object            string            `json:"object"`
			Mode              string            `json:"mode"` // checkout session: payment | subscription
			PaymentStatus     string            `json:"payment_status"`
			AmountTotal       int64             `json:"amount_total"`
			AmountPaid        int64             `json:"amount_paid"`
			AmountRefunded    int64             `json:"amount_refunded"`
			Amount            int64             `json:"amount"`
			Currency          string            `json:"currency"`
			Customer          string            `json:"customer"`
			CustomerEmail     string            `json:"customer_email"`
			ClientReferenceID string            `json:"client_reference_id"`
			Metadata          map[string]string `json:"metadata"`
			PaymentIntent     string            `json:"payment_intent"`
			Invoice           string            `json:"invoice"`
			Subscription      string            `json:"subscription"`
			BillingReason     string            `json:"billing_reason"`
			Created           int64             `json:"created"`
			CustomerDetails   struct {
				Email string `json:"email"`
			} `json:"customer_details"`
			// an invoice carries its subscription's metadata here (renewals)
			SubscriptionDetails struct {
				Metadata map[string]string `json:"metadata"`
			} `json:"subscription_details"`
		} `json:"object"`
	} `json:"data"`
}

func (a *API) stripeURL(tok string) string {
	return strings.TrimSuffix(a.BaseURL, "/") + "/v1/revenue/stripe/" + tok
}

func (a *API) connectStripe(w http.ResponseWriter, r *http.Request) {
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
		if strings.HasPrefix(sec, "sk_") || strings.HasPrefix(sec, "rk_") {
			send(w, 400, map[string]any{"code": "secret_key", "field": "signing_secret", "message": "That's a Stripe API key. Clearlook never needs it: paste the webhook endpoint's signing secret instead, which starts with whsec_ (Developers › Webhooks › your endpoint)."})
			return
		}
		if !strings.HasPrefix(sec, "whsec_") || len(sec) < 16 || len(sec) > 200 {
			send(w, 400, map[string]any{"code": "invalid_secret", "field": "signing_secret", "message": "The signing secret starts with whsec_. Find it in Stripe under Developers › Webhooks, on the endpoint."})
			return
		}
	}
	ctx := r.Context()
	var sealed any
	if sec != "" {
		sealed = a.Seal(sec)
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO revenue_connections (project_id, provider, mode, token, secret_sealed) VALUES (?, 'stripe', ?, ?, ?)
		ON CONFLICT (project_id, provider, mode) DO UPDATE SET secret_sealed = coalesce(excluded.secret_sealed, secret_sealed), last_error = NULL`,
		pid(r), mode, token(), sealed); err != nil {
		send(w, 500, problem("internal", "The connection could not be saved."))
		return
	}
	var tok string
	a.DB.QueryRowContext(ctx, `SELECT token FROM revenue_connections WHERE project_id = ? AND provider = 'stripe' AND mode = ?`, pid(r), mode).Scan(&tok)
	slog.Info("audit", "action", "revenue_connected", "provider", "stripe", "mode", mode, "project_id", pid(r), "secret_set", sec != "")
	send(w, 200, map[string]any{"provider": "stripe", "mode": mode, "webhook_url": a.stripeURL(tok), "secret_set": sec != "",
		"events": []string{"checkout.session.completed", "invoice.paid", "charge.refunded", "customer.subscription.deleted", "invoice.payment_failed"}})
}

func (a *API) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		send(w, 400, problem("invalid_body", "Unreadable."))
		return
	}
	var ev stripeEvent
	json.Unmarshal(body, &ev)
	mode := map[bool]string{true: "live", false: "test"}[ev.Livemode]
	var project int64
	var sealed []byte
	if a.DB.QueryRowContext(ctx, `SELECT project_id, secret_sealed FROM revenue_connections WHERE token = ? AND provider = 'stripe' AND mode = ?`, r.PathValue("token"), mode).Scan(&project, &sealed) != nil {
		send(w, 404, problem("not_found", "No Stripe connection for this address and mode."))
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
	if !VerifyStripe(secret, body, r.Header.Get("Stripe-Signature"), a.now()) {
		a.note(ctx, project, mode, "An event's signature didn't match the signing secret.")
		send(w, 401, problem("bad_signature", "The signature doesn't match."))
		return
	}
	a.DB.ExecContext(ctx, `UPDATE revenue_connections SET last_event_at = ?, last_error = NULL WHERE token = ? AND mode = ? AND provider = 'stripe'`, a.now().UTC().Format(time.RFC3339), r.PathValue("token"), mode)
	if err := a.applyStripe(ctx, project, ev); err != nil {
		slog.Warn("revenue: stripe event not recorded", "project_id", project, "type", ev.Type, "err", err)
		send(w, 500, problem("internal", "Try again."))
		return
	}
	send(w, 200, map[string]any{"received": true})
}

func (a *API) applyStripe(ctx context.Context, project int64, ev stripeEvent) error {
	o := ev.Data.Object
	env := map[bool]string{true: "production", false: "test"}[ev.Livemode]
	paidAt := a.now()
	if o.Created > 0 {
		paidAt = time.Unix(o.Created, 0)
	}
	customer := o.Customer
	if customer == "" {
		customer = o.CustomerEmail
	}
	if customer == "" {
		customer = o.CustomerDetails.Email
	}
	hash := ""
	if customer != "" && a.Salt != nil {
		hash = CustomerHash(a.Salt(project), customer)
	}
	visitor := o.ClientReferenceID
	if visitor == "" {
		visitor = o.Metadata["clearlook_vid"]
	}
	if visitor == "" {
		visitor = o.SubscriptionDetails.Metadata["clearlook_vid"]
	}
	record := func(id string, amount int64, kind string) error {
		if id == "" || amount <= 0 {
			return nil
		}
		v, u := clip(visitor, 128), clip(o.Metadata["clearlook_uid"], 200)
		if v == "" && u == "" {
			a.DB.QueryRowContext(ctx, `SELECT device_id, user_id FROM payment_refs WHERE project_id = ? AND provider = 'stripe' AND reference IN (?, ?)`, project, id, o.ID).Scan(&v, &u)
		}
		if err := Record(ctx, a.DB, Payment{ProjectID: project, Environment: env, Provider: "stripe", ExternalID: id, AmountMinor: amount, Currency: o.Currency,
			Kind: kind, CustomerHash: hash, VisitorID: v, UserID: u, PaidAt: paidAt}); err != nil {
			return err
		}
		return Credit(ctx, a.DB, project, "stripe", id)
	}
	switch ev.Type {
	case "checkout.session.completed":
		// subscriptions are counted from their invoices, so a sale never counts twice
		if o.Mode != "payment" || o.PaymentStatus != "paid" {
			return nil
		}
		id := o.PaymentIntent
		if id == "" {
			id = o.ID
		}
		return record(id, o.AmountTotal, "one_time")
	case "invoice.paid":
		kind := "renewal"
		if o.BillingReason == "subscription_create" || o.BillingReason == "manual" {
			kind = "first_payment"
		}
		return record(o.ID, o.AmountPaid, kind)
	case "charge.refunded":
		for _, id := range []string{o.PaymentIntent, o.Invoice} {
			if id == "" {
				continue
			}
			if _, err := a.DB.ExecContext(ctx, `UPDATE payments SET refunded_minor = min(amount_minor, max(refunded_minor, ?)),
				status = CASE WHEN max(refunded_minor, ?) >= amount_minor THEN 'refunded' ELSE 'partially_refunded' END
				WHERE project_id = ? AND provider = 'stripe' AND external_id = ?`, o.AmountRefunded, o.AmountRefunded, project, id); err != nil {
				return err
			}
		}
	case "customer.subscription.deleted", "invoice.payment_failed":
		sub := o.Subscription
		if ev.Type == "customer.subscription.deleted" {
			sub = o.ID
		}
		if sub == "" {
			return nil
		}
		kind := map[bool]string{true: "cancelled", false: "failed"}[ev.Type == "customer.subscription.deleted"]
		_, err := a.DB.ExecContext(ctx, `INSERT INTO revenue_churn (project_id, environment, provider, subscription, customer_hash, kind, at) VALUES (?, ?, 'stripe', ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, project, env, sub, hash, kind, a.now().UTC().Format(time.RFC3339Nano))
		return err
	}
	return nil
}
