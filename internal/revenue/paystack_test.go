package revenue

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

func paystackSign(secret string, t int64, body string) string {
	m := hmac.New(sha512.New, []byte(secret))
	m.Write([]byte(fmt.Sprintf("%d.%s", t, body)))
	return fmt.Sprintf("t=%d,v1=whk_test:%s", t, hex.EncodeToString(m.Sum(nil)))
}

func TestVerifyPaystack(t *testing.T) {
	now := time.Unix(1760270400, 0)
	body := []byte(`{"event":"charge.success"}`)
	h := paystackSign("whsec_abc", now.Unix(), string(body))
	if kid, ok := VerifyPaystack("whsec_abc", body, h, now); !ok || kid != "whk_test" {
		t.Fatal("a good signature failed")
	}
	if _, ok := VerifyPaystack("whsec_other", body, h, now); ok {
		t.Fatal("the wrong secret passed")
	}
	if _, ok := VerifyPaystack("whsec_abc", []byte(`{"event":"charge.success" }`), h, now); ok {
		t.Fatal("a changed body passed")
	}
	if _, ok := VerifyPaystack("whsec_abc", body, h, now.Add(301*time.Second)); ok {
		t.Fatal("a replay after 300 s passed")
	}
	// during a rotation two v1 values come: either may match
	two := h + ",v1=whk_old:" + strings.Repeat("ab", 64)
	if _, ok := VerifyPaystack("whsec_abc", body, two, now); !ok {
		t.Fatal("rotation: the matching second signature was missed")
	}
	if _, ok := VerifyPaystack("whsec_abc", body, "", now); ok {
		t.Fatal("no header passed")
	}
}

func TestPaystackWebhook(t *testing.T) {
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

	// the secret key is refused, with what to paste instead
	if c, out := call("PUT", "/api/projects/1/revenue/connections/paystack/test", `{"signing_secret":"sk_test_abc123456789"}`, nil); c != 400 || out["code"] != "secret_key" {
		t.Fatalf("a secret key was taken: %d %v", c, out)
	}
	c, out := call("PUT", "/api/projects/1/revenue/connections/paystack/test", `{"signing_secret":"whsec_testsecret123"}`, nil)
	hook, _ := out["webhook_url"].(string)
	if c != 200 || !strings.HasPrefix(hook, "https://app.example/v1/revenue/paystack/") {
		t.Fatalf("connect: %d %v", c, out)
	}
	path := strings.TrimPrefix(hook, "https://app.example")

	// the browser saw order A succeed before Paystack's webhook arrives
	RecordPaymentRefs(ctx, d, 1, "production", []store.Event{{Event: "$payment", DeviceID: "dev-a", Timestamp: now.UnixMilli(), Properties: map[string]any{"provider": "paystack", "reference": "ref-A"}}})
	charge := func(ref string, amount int, plan string) string {
		return fmt.Sprintf(`{"event":"charge.success","data":{"id":1,"domain":"test","status":"success","reference":%q,"amount":%d,"currency":"NGN","paid_at":"2026-11-26T10:00:00.000Z","metadata":0,"plan":%s,"customer":{"email":"buyer@example.com","customer_code":"CUS_1"}}}`, ref, amount, plan)
	}
	send := func(body string) int {
		c, _ := call("POST", path, body, map[string]string{"Paystack-Signature": paystackSign("whsec_testsecret123", now.Unix(), body)})
		return c
	}
	if c := send(charge("ref-A", 4200000, "{}")); c != 200 {
		t.Fatalf("charge A: %d", c)
	}
	// a forged event is refused and records nothing
	forged := charge("ref-X", 99999999, "{}")
	if c, _ := call("POST", path, forged, map[string]string{"Paystack-Signature": paystackSign("whsec_guess", now.Unix(), forged)}); c != 401 {
		t.Fatalf("forged: %d", c)
	}
	// order B: webhook first, the browser's reference afterwards
	if c := send(charge("ref-B", 1500000, `{"plan_code":"PLN_1"}`)); c != 200 {
		t.Fatalf("charge B: %d", c)
	}
	RecordPaymentRefs(ctx, d, 1, "production", []store.Event{{Event: "$payment", DeviceID: "dev-b", Timestamp: now.UnixMilli(), Properties: map[string]any{"provider": "paystack", "reference": "ref-B"}}})
	// the same plan again: a renewal; then a refund of part of A; then the same webhook twice
	send(charge("ref-C", 1500000, `{"plan_code":"PLN_1"}`))
	refund := `{"event":"refund.processed","data":{"status":"processed","transaction_reference":"ref-A","amount":"1000000","currency":"NGN","domain":"test"}}`
	send(refund)
	send(charge("ref-A", 4200000, "{}"))

	type row struct {
		visitor, kind, status string
		amount, refunded      int64
	}
	got := map[string]row{}
	rows, _ := d.Query(`SELECT external_id, visitor_id, kind, status, amount_minor, refunded_minor FROM payments ORDER BY external_id`)
	for rows.Next() {
		var id string
		var r row
		rows.Scan(&id, &r.visitor, &r.kind, &r.status, &r.amount, &r.refunded)
		got[id] = r
	}
	rows.Close()
	if len(got) != 3 || got["ref-A"].visitor != "dev-a" || got["ref-A"].refunded != 1000000 || got["ref-A"].status != "partially_refunded" || got["ref-A"].amount != 4200000 {
		t.Fatalf("A: %+v (all %v)", got["ref-A"], got)
	}
	if got["ref-B"].visitor != "dev-b" || got["ref-B"].kind != "first_payment" || got["ref-C"].kind != "renewal" {
		t.Fatalf("B, C: %+v %+v", got["ref-B"], got["ref-C"])
	}
	// a seller whose webhook already goes to their own server forwards the same body with the
	// site's forward key; a wrong key, or the key for another mode, is refused
	_, fk := call("POST", "/api/projects/1/revenue/connections/paystack/test/forward-key", "", nil)
	key, _ := fk["key"].(string)
	fwd := strings.TrimPrefix(fk["forward_url"].(string), "https://app.example")
	if !strings.HasPrefix(key, "rv_test_") || fwd != path+"/forward" {
		t.Fatalf("forward key: %v", fk)
	}
	body := charge("ref-F", 700000, "{}")
	if c, _ := call("POST", fwd, body, map[string]string{"Authorization": "Bearer rv_test_wrong"}); c != 401 {
		t.Fatalf("a wrong forward key: %d", c)
	}
	if c, _ := call("POST", fwd, body, map[string]string{"Authorization": "Bearer " + key}); c != 200 {
		t.Fatalf("forward: %d", c)
	}
	var fn int
	d.QueryRow(`SELECT count(*) FROM payments WHERE external_id = 'ref-F' AND amount_minor = 700000`).Scan(&fn)
	if fn != 1 {
		t.Fatal("the forwarded payment was not recorded")
	}
	// the same key records any payment through POST /v1/revenue; it can't read anything
	stripe := `{"provider":"stripe","reference":"pi_9","amount":4500,"currency":"usd","customer":"cus_1"}`
	if c, _ := call("POST", "/v1/revenue", stripe, map[string]string{"Authorization": "Bearer rv_live_nope"}); c != 401 {
		t.Fatalf("an unknown key: %d", c)
	}
	if c, _ := call("POST", "/v1/revenue", `{"reference":"x","amount":0,"currency":"USD"}`, map[string]string{"Authorization": "Bearer " + key}); c != 400 {
		t.Fatalf("no amount: %d", c)
	}
	for i := 0; i < 2; i++ {
		if c, out := call("POST", "/v1/revenue", stripe, map[string]string{"Authorization": "Bearer " + key}); c != 200 {
			t.Fatalf("record: %d %v", c, out)
		}
	}
	var sn int
	var senv string
	d.QueryRow(`SELECT count(*), max(environment) FROM payments WHERE provider = 'stripe' AND external_id = 'pi_9' AND currency = 'USD'`).Scan(&sn, &senv)
	if sn != 1 || senv != "test" {
		t.Fatalf("recorded: %d %s", sn, senv)
	}
	// the list shows the address and that a secret is set, never the secret
	_, out = call("GET", "/api/projects/1/revenue/connections", "", nil)
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), `"secret_set":true`) || strings.Contains(string(b), "whsec_") {
		t.Fatalf("list: %s", b)
	}
}

// a cancelled subscription and a failed renewal count once each, under the first payment's source
func TestPaystackChurn(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	now := time.Now()
	a := &API{DB: d, Salt: func(int64) string { return "s" }, Now: func() time.Time { return now }}
	paid := now.Add(-48 * time.Hour)
	RecordTouches(ctx, d, 1, "production", []store.Event{pv("buyer", paid.Add(-time.Hour), "Organic Social", "t.co", "/")})
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "P1", AmountMinor: 500000, Currency: "NGN", Kind: "first_payment", CustomerHash: CustomerHash("s", "CUS_1"), VisitorID: "buyer", PaidAt: paid})
	Credit(ctx, d, 1, "paystack", "P1")
	ev := func(kind, body string) {
		var e paystackEvent
		if err := json.Unmarshal([]byte(`{"event":"`+kind+`","data":`+body+`}`), &e); err != nil {
			t.Fatal(err)
		}
		if err := a.apply(ctx, 1, e); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		ev("subscription.disable", `{"subscription_code":"SUB_1","customer":{"customer_code":"CUS_1"}}`)
		ev("invoice.payment_failed", `{"subscription":{"subscription_code":"SUB_2"},"customer":{"customer_code":"CUS_1"}}`)
	}
	rep, err := BuildReport(ctx, a, 1, ReportQuery{From: now.AddDate(0, 0, -7), To: now.Add(time.Hour), Net: true})
	if err != nil || rep.Churned != 2 || len(rep.Sources) != 1 || rep.Sources[0].Source != "X" || rep.Sources[0].Churned != 2 {
		t.Fatalf("churn: %+v %v", rep, err)
	}
}
