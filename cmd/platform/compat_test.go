package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// switch by changing one URL (go-to-market PRD 7.2): posthog-js and Plausible's script post to
// Clearlook as they would to the old tool, in each body format they use, and the events arrive.
func TestCompat(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	post := func(path, ct string, body []byte, hdr ...string) (int, string) {
		req, _ := http.NewRequest("POST", e.base+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	ev := func(name, extra string) string {
		return fmt.Sprintf(`{"event":%q,"properties":{"token":%q,"distinct_id":"0193a1b2-dev","$device_id":"0193a1b2-dev","$session_id":"0193a1b2-sess","$current_url":"https://shop.test/pricing","$pathname":"/pricing","$referrer":"$direct","$browser":"Safari","$lib":"web","$lib_version":"1.200.0","$insert_id":"x"%s},"timestamp":%q}`, name, e.write, extra, now)
	}

	// 1. posthog-js today: gzip-js to /e/, an array
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte("[" + ev("$pageview", "") + "," + ev("Signed up", `,"plan":"pro"`) + "," + ev("$feature_flag_called", "") + "]"))
	zw.Close()
	if code, body := post("/e/?compression=gzip-js&ver=1.200.0", "text/plain", gz.Bytes()); code != 200 || !strings.Contains(body, `"status":1`) {
		t.Fatalf("gzip-js: %d %s", code, body)
	}
	// 2. older posthog-js: data=<base64> form
	form := "data=" + url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(ev("$pageview", ""))))
	if code, body := post("/e/", "application/x-www-form-urlencoded", []byte(form)); code != 200 {
		t.Fatalf("base64 form: %d %s", code, body)
	}
	// 3. server libraries: /batch/ with api_key and an identify
	idf := fmt.Sprintf(`{"api_key":%q,"batch":[{"event":"$identify","distinct_id":"user_42","properties":{"$anon_distinct_id":"0193a1b2-dev","$set":{"plan":"pro"}},"timestamp":%q}]}`, e.write, now)
	if code, body := post("/batch/", "application/json", []byte(idf)); code != 200 {
		t.Fatalf("batch: %d %s", code, body)
	}
	// 4. a wrong token is a clear 401, never a silent 200
	if code, body := post("/e/", "application/json", []byte(strings.Replace(ev("$pageview", ""), e.write, "phc_notours", 1))); code != 401 || !strings.Contains(body, "project token") {
		t.Errorf("wrong token: %d %s", code, body)
	}
	// 5. flags: none, so the app carries on
	if code, body := post("/flags/?v=2", "application/json", []byte(`{"token":"x","distinct_id":"y"}`)); code != 200 || !strings.Contains(body, `"featureFlags":{}`) {
		t.Errorf("flags: %d %s", code, body)
	}
	if code, body := post("/decide/?v=3", "application/json", []byte(`{}`)); code != 200 || !strings.Contains(body, `"sessionRecording":false`) {
		t.Errorf("decide: %d %s", code, body)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(e.base + "/static/array.js")
	if err != nil || res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "https://us-assets.i.posthog.com/") {
		t.Errorf("snippet library redirect: %v %v", err, res)
	}

	// 6. Plausible's script: by domain, props as a JSON string, revenue
	pl := `{"n":"pageview","u":"https://shop.test/blog/brewing?utm_source=newsletter","d":"shop.test","r":"https://news.example/"}`
	if code, body := post("/api/event", "text/plain", []byte(pl), "X-Forwarded-For", "203.0.113.9"); code != 202 || body != "ok" {
		t.Fatalf("plausible pageview: %d %q", code, body)
	}
	pe := `{"name":"Purchase","url":"https://www.shop.test/checkout","domain":"www.shop.test","props":"{\"plan\":\"pro\"}","revenue":{"amount":"29.50","currency":"usd"}}`
	if code, body := post("/api/event", "text/plain", []byte(pe)); code != 202 {
		t.Fatalf("plausible event: %d %q", code, body)
	}
	// by key, for a domain Clearlook doesn't know
	if code, _ := post("/api/event?key="+e.write, "text/plain", []byte(`{"n":"pageview","u":"https://elsewhere.test/","d":"elsewhere.test"}`)); code != 202 {
		t.Errorf("plausible by key: %d", code)
	}
	if code, body := post("/api/event", "text/plain", []byte(`{"n":"pageview","u":"https://unknown.test/","d":"unknown.test"}`)); code != 404 || !strings.Contains(body, "?key=") {
		t.Errorf("unknown domain: %d %q", code, body)
	}

	// they arrive, with what the old tool sent mapped across
	var out string
	for i := 0; i < 30; i++ {
		out, _ = e.call(t, "query", map[string]any{"project": "shop", "sql": "SELECT event, pathname, user_id <> '' AS known, properties FROM events ORDER BY event, pathname"})
		if strings.Contains(out, "Purchase") && strings.Count(out, "$pageview") >= 4 && strings.Contains(out, "$identify") {
			break
		}
		time.Sleep(time.Second)
	}
	t.Logf("events:\n%s", out)
	for _, want := range []string{"Signed up", "Purchase", "$identify", "/blog/brewing", "/checkout", "true", "plan", "29.5"} {
		if !strings.Contains(out, want) {
			t.Errorf("events lack %q", want)
		}
	}
	if strings.Contains(out, "feature_flag") || strings.Contains(out, "$direct") {
		t.Errorf("PostHog bookkeeping was stored")
	}
}
