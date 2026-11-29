package revenue

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func stripeSign(secret string, t int64, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "%d.%s", t, body)
	return fmt.Sprintf("t=%d,v1=%s", t, hex.EncodeToString(m.Sum(nil)))
}

func TestStripeWebhook(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	d.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'T', 't')`)
	d.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Shop')`)
	now := time.Now()
	a := &API{DB: d, BaseURL: "https://app.example", Seal: func(s string) []byte { return []byte(s) }, Open: func(b []byte) (string, error) { return string(b), nil },
		Salt: func(p int64) string { return ProjectSalt(ctx, d, p) }, Now: func() time.Time { return now }}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(method, path, body string, hdr map[string]string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if c, out := call("PUT", "/api/projects/1/revenue/connections/stripe/test", `{"signing_secret":"sk_test_123456789012"}`, nil); c != 400 || out["code"] != "secret_key" {
		t.Fatalf("an API key was taken: %d %v", c, out)
	}
	_, out := call("PUT", "/api/projects/1/revenue/connections/stripe/test", `{"signing_secret":"whsec_stripetest12345"}`, nil)
	path := strings.TrimPrefix(out["webhook_url"].(string), "https://app.example")
	if !strings.HasPrefix(path, "/v1/revenue/stripe/") {
		t.Fatalf("connect: %v", out)
	}
	send := func(typ, obj string) int {
		body := fmt.Sprintf(`{"type":%q,"livemode":false,"data":{"object":%s}}`, typ, obj)
		c, _ := call("POST", path, body, map[string]string{"Stripe-Signature": stripeSign("whsec_stripetest12345", now.Unix(), body)})
		return c
	}
	if c := send("checkout.session.completed", `{"id":"cs_1","mode":"payment","payment_status":"paid","amount_total":4500,"currency":"usd","customer":"cus_1","client_reference_id":"dev-1","payment_intent":"pi_1"}`); c != 200 {
		t.Fatalf("checkout: %d", c)
	}
	// a subscription's checkout is left to its invoices; first invoice and a renewal
	send("checkout.session.completed", `{"id":"cs_2","mode":"subscription","payment_status":"paid","amount_total":900,"currency":"usd","customer":"cus_2"}`)
	send("invoice.paid", `{"id":"in_1","amount_paid":900,"currency":"usd","customer":"cus_2","billing_reason":"subscription_create","subscription":"sub_1"}`)
	send("invoice.paid", `{"id":"in_2","amount_paid":900,"currency":"usd","customer":"cus_2","billing_reason":"subscription_cycle","subscription":"sub_1"}`)
	send("charge.refunded", `{"id":"ch_1","amount_refunded":1500,"payment_intent":"pi_1","currency":"usd"}`)
	send("customer.subscription.deleted", `{"id":"sub_1","customer":"cus_2"}`)
	// forged
	body := `{"type":"invoice.paid","livemode":false,"data":{"object":{"id":"in_x","amount_paid":99999,"currency":"usd"}}}`
	if c, _ := call("POST", path, body, map[string]string{"Stripe-Signature": stripeSign("whsec_guess", now.Unix(), body)}); c != 401 {
		t.Fatalf("forged: %d", c)
	}
	got := map[string]string{}
	rows, _ := d.Query(`SELECT external_id, kind || '/' || status || '/' || amount_minor || '/' || refunded_minor || '/' || visitor_id FROM payments ORDER BY external_id`)
	for rows.Next() {
		var id, v string
		rows.Scan(&id, &v)
		got[id] = v
	}
	rows.Close()
	if len(got) != 3 || got["pi_1"] != "one_time/partially_refunded/4500/1500/dev-1" || got["in_1"] != "first_payment/paid/900/0/" || got["in_2"] != "renewal/paid/900/0/" {
		t.Fatalf("payments: %v", got)
	}
	var churn int
	d.QueryRow(`SELECT count(*) FROM revenue_churn WHERE provider = 'stripe' AND kind = 'cancelled'`).Scan(&churn)
	if churn != 1 {
		t.Fatal("churn not recorded")
	}
	if VerifyStripe("whsec_a", []byte("{}"), stripeSign("whsec_a", now.Add(-10*time.Minute).Unix(), "{}"), now) {
		t.Fatal("an old signature passed")
	}
}

func TestExportAndCampaigns(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	now := time.Now()
	a := &API{DB: d, Now: func() time.Time { return now }}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "=HYPERLINK(1)", AmountMinor: 750000, Currency: "NGN", PaidAt: now})
	d.Exec(`UPDATE payments SET first_campaign = 'Nov20-thread', first_source = 'X'`)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/projects/1/revenue/payments.csv", nil))
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "'=HYPERLINK(1)") || !strings.Contains(body, ",7500.00,") || !strings.Contains(body, "Nov20-thread") {
		t.Fatalf("csv: %d %s", rec.Code, body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/projects/1/revenue/campaigns", nil))
	if !strings.Contains(rec.Body.String(), `"nov20-thread":7500`) {
		t.Fatalf("campaigns: %s", rec.Body.String())
	}
}
