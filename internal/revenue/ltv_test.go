package revenue

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLifetimeValue(t *testing.T) {
	d := db(t)
	d.Exec(`INSERT INTO payments (project_id, environment, provider, external_id, amount_minor, currency, refunded_minor, status, user_id, visitor_id, paid_at) VALUES
		(1, 'production', 'paystack', 'a', 500000, 'NGN', 0, 'paid', 'alice', 'dA', '2026-11-01T10:00:00Z'),
		(1, 'production', 'paystack', 'b', 300000, 'NGN', 100000, 'partially_refunded', 'alice', 'dA', '2026-11-10T10:00:00Z'),
		(1, 'production', 'paystack', 'c', 200000, 'NGN', 0, 'paid', '', 'dB', '2026-11-12T10:00:00Z'),
		(1, 'test', 'paystack', 'd', 999900, 'NGN', 0, 'paid', 'alice', '', '2026-11-12T10:00:00Z'),
		(1, 'production', 'paystack', 'e', 100000, 'NGN', 0, 'failed', 'alice', '', '2026-11-13T10:00:00Z')`)
	a := &API{DB: d}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/projects/1/revenue/ltv", strings.NewReader(`{"ids":["alice","dB","nobody"]}`)))
	var out struct {
		Currency string             `json:"currency"`
		Values   map[string]float64 `json:"values"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	// alice: 5,000 + (3,000 - 1,000) = 7,000; test and failed payments left out; dB: 2,000
	if rec.Code != 200 || out.Currency != "NGN" || out.Values["alice"] != 7000 || out.Values["dB"] != 2000 || out.Values["nobody"] != 0 {
		t.Fatalf("ltv: %d %s", rec.Code, rec.Body)
	}
}
