package capture

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPostHogFlags(t *testing.T) {
	var asked FlagAsk
	h := &Handler{Flags: func(_ context.Context, project int64, a FlagAsk) []FlagAnswer {
		asked = a
		return []FlagAnswer{
			{Key: "beta", Kind: "boolean", Variant: "true", Reason: "TARGETING_MATCH", On: true, Version: 7},
			{Key: "checkout", Kind: "multivariate", Variant: "test", Reason: "SPLIT", On: true, Payload: json.RawMessage(`{"color":"orange"}`), Version: 7},
			{Key: "pricing", Kind: "multivariate", Variant: "control", Reason: "DEFAULT", On: false, Version: 7},
		}
	}}
	sum := sha256.Sum256([]byte("pk_test"))
	h.keys.Store(string(sum[:]), cachedKey{info: &keyInfo{ProjectID: 1}, at: time.Now()})
	nope := sha256.Sum256([]byte("pk_nope"))
	h.keys.Store(string(nope[:]), cachedKey{info: nil, at: time.Now()}) // looked up once: unknown
	mux := http.NewServeMux()
	h.RegisterCompat(mux)

	post := func(path string, body []byte, gz bool) map[string]any {
		if gz {
			var b bytes.Buffer
			z := gzip.NewWriter(&b)
			z.Write(body)
			z.Close()
			body = b.Bytes()
		}
		r := httptest.NewRequest("POST", path, bytes.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	body := []byte(`{"token":"pk_test","distinct_id":"ada@shop.example","person_properties":{"$device_id":"dev-1","plan":"pro"},"groups":{"company":"acme"},"group_properties":{"company":{"seats":12}}}`)
	for _, gz := range []bool{false, true} {
		out := post("/flags/?v=2", body, gz)
		ff := out["featureFlags"].(map[string]any)
		if ff["beta"] != true || ff["checkout"] != "test" || ff["pricing"] != false {
			t.Fatalf("featureFlags (gzip %v): %v", gz, ff)
		}
		if out["featureFlagPayloads"].(map[string]any)["checkout"] != `{"color":"orange"}` {
			t.Fatalf("payloads: %v", out["featureFlagPayloads"])
		}
		v4 := out["flags"].(map[string]any)["checkout"].(map[string]any)
		if v4["enabled"] != true || v4["variant"] != "test" || v4["reason"].(map[string]any)["code"] != "split" {
			t.Fatalf("v4: %v", v4)
		}
	}
	// the device id buckets, the distinct id is the person, groups become the account
	if asked.DeviceID != "dev-1" || asked.UserID != "ada@shop.example" || asked.AccountID != "acme" || asked.Properties["person"]["plan"] != "pro" || asked.Properties["account"]["seats"] != float64(12) {
		t.Fatalf("ask: %+v", asked)
	}
	// an unknown key gets no flags, never an error
	out := post("/decide/?v=3", []byte(`{"token":"pk_nope","distinct_id":"x"}`), false)
	if len(out["featureFlags"].(map[string]any)) != 0 {
		t.Fatalf("unknown key got flags: %v", out)
	}
}
