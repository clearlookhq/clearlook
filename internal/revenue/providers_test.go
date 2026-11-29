package revenue

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOtherProviders(t *testing.T) {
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
	hook := func(prov, secret string) string {
		c, out := call("PUT", "/api/projects/1/revenue/connections/"+prov+"/live", `{"signing_secret":"`+secret+`"}`, nil)
		if c != 200 {
			t.Fatalf("%s connect: %d %v", prov, c, out)
		}
		return strings.TrimPrefix(out["webhook_url"].(string), "https://app.example")
	}
	hm := func(key []byte, s string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(s))
		return m.Sum(nil)
	}

	// Lemon Squeezy: an order, a renewal invoice, a refund
	ls := hook("lemonsqueezy", "lemon_secret_1")
	lsSend := func(body string) int {
		c, _ := call("POST", ls, body, map[string]string{"X-Signature": hex.EncodeToString(hm([]byte("lemon_secret_1"), body))})
		return c
	}
	if c := lsSend(`{"meta":{"event_name":"order_created","custom_data":{"clearlook_vid":"v-ls"}},"data":{"id":"77","attributes":{"total":4900,"currency":"USD","customer_id":5}}}`); c != 200 {
		t.Fatalf("lemon order: %d", c)
	}
	lsSend(`{"meta":{"event_name":"subscription_payment_success"},"data":{"id":"9","attributes":{"total":4900,"currency":"USD","customer_id":5,"billing_reason":"initial","subscription_id":1}}}`)
	lsSend(`{"meta":{"event_name":"subscription_payment_success"},"data":{"id":"10","attributes":{"total":4900,"currency":"USD","customer_id":5,"billing_reason":"renewal","subscription_id":1}}}`)
	lsSend(`{"meta":{"event_name":"order_refunded"},"data":{"id":"77","attributes":{"refunded_amount":900}}}`)
	if c, _ := call("POST", ls, `{"meta":{"event_name":"order_created"},"data":{"id":"78","attributes":{"total":1,"currency":"USD"}}}`, map[string]string{"X-Signature": "00"}); c != 401 {
		t.Fatalf("lemon forged: %d", c)
	}

	// Paddle: a renewal transaction and an approved refund
	pd := hook("paddle", "pdl_ntfset_abc123")
	pdSend := func(body string) int {
		ts := fmt.Sprint(now.Unix())
		c, _ := call("POST", pd, body, map[string]string{"Paddle-Signature": "ts=" + ts + ";h1=" + hex.EncodeToString(hm([]byte("pdl_ntfset_abc123"), ts+":"+body))})
		return c
	}
	if c := pdSend(`{"event_type":"transaction.completed","data":{"id":"txn_1","origin":"subscription_recurring","subscription_id":"sub_1","customer_id":"ctm_1","currency_code":"EUR","details":{"totals":{"grand_total":"1999"}}}}`); c != 200 {
		t.Fatalf("paddle: %d", c)
	}
	pdSend(`{"event_type":"adjustment.updated","data":{"action":"refund","status":"approved","transaction_id":"txn_1","totals":{"total":"500"}}}`)
	if c, _ := call("PUT", "/api/projects/1/revenue/connections/paddle/test", `{"signing_secret":"pdl_live_apikey_123456"}`, nil); c != 400 {
		t.Fatalf("a Paddle API key was taken: %d", c)
	}

	// Polar (Standard Webhooks, whsec_ + base64 key)
	key := []byte("polar-key-bytes-123")
	sec := "whsec_" + base64.StdEncoding.EncodeToString(key)
	pl := hook("polar", sec)
	body := `{"type":"order.paid","data":{"id":"ord_1","total_amount":2500,"currency":"usd","customer_id":"c1","billing_reason":"subscription_create","subscription_id":"s1","metadata":{"clearlook_vid":"v-pl"}}}`
	ts := fmt.Sprint(now.Unix())
	sig := "v1," + base64.StdEncoding.EncodeToString(hm(key, "msg_1."+ts+"."+body))
	if c, _ := call("POST", pl, body, map[string]string{"webhook-id": "msg_1", "webhook-timestamp": ts, "webhook-signature": sig}); c != 200 {
		t.Fatalf("polar: %d", c)
	}

	// Flutterwave (amount in major units)
	fw := hook("flutterwave", "my-secret-hash")
	if c, _ := call("POST", fw, `{"event":"charge.completed","data":{"id":1,"tx_ref":"tx-9","amount":15000,"currency":"NGN","status":"successful","customer":{"email":"a@b.c"}}}`, map[string]string{"verif-hash": "my-secret-hash"}); c != 200 {
		t.Fatalf("flutterwave: %d", c)
	}

	// manual sale
	if c, _ := call("POST", "/api/projects/1/revenue/manual", `{"amount":25000,"currency":"ngn","source":"WhatsApp","date":"2026-11-20"}`, nil); c != 200 {
		t.Fatalf("manual: %d", c)
	}

	got := map[string]string{}
	rows, _ := d.Query(`SELECT provider, external_id, kind || '/' || status || '/' || amount_minor || '/' || refunded_minor || '/' || currency || '/' || visitor_id || '/' || first_source FROM payments`)
	for rows.Next() {
		var p, id, v string
		rows.Scan(&p, &id, &v)
		if p == "manual" {
			id = "manual"
		}
		got[p+":"+id] = v
	}
	rows.Close()
	want := map[string]string{
		"lemonsqueezy:order:77":   "one_time/partially_refunded/4900/900/USD/v-ls/Unknown",
		"lemonsqueezy:invoice:10": "renewal/paid/4900/0/USD//Unknown",
		"paddle:txn_1":            "renewal/partially_refunded/1999/500/EUR//Unknown",
		"polar:ord_1":             "first_payment/paid/2500/0/USD/v-pl/Unknown",
		"flutterwave:tx-9":        "one_time/paid/1500000/0/NGN//Unknown",
		"manual:manual":           "one_time/paid/2500000/0/NGN//WhatsApp",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("payments: %v", got)
	}
}
