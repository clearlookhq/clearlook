package capture

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type httptestReq struct{ r *http.Request }

func TestFromCollector(t *testing.T) {
	key := strings.Repeat("ab", 32)
	h := &Handler{CollectorKey: func(_ context.Context, p int64) string {
		if p == 8 {
			return key
		}
		return ""
	}}
	body := []byte(`{"events":[]}`)
	sign := func(ts, ip, ua, country string, b []byte) string {
		k, _ := hex.DecodeString(key)
		m := hmac.New(sha256.New, k)
		sum := sha256.Sum256(b)
		m.Write([]byte(ts + "\n" + ip + "\n" + ua + "\n" + country + "\n" + hex.EncodeToString(sum[:])))
		return hex.EncodeToString(m.Sum(nil))
	}
	req := func(ts, sig string) *httptestReq {
		r := httptest.NewRequest("POST", "/v1/b", nil)
		r.Header.Set("User-Agent", "Cloudflare-Workers")
		r.Header.Set("X-Clearlook-Collector-Ts", ts)
		r.Header.Set("X-Clearlook-Client-IP", "102.89.1.1")
		r.Header.Set("X-Clearlook-Client-UA", "Mozilla/5.0 Chrome")
		r.Header.Set("X-Clearlook-Country", "ng")
		r.Header.Set("X-Clearlook-Collector-Sig", sig)
		return &httptestReq{r}
	}
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	good := req(now, sign(now, "102.89.1.1", "Mozilla/5.0 Chrome", "ng", body))
	r := h.fromCollector(good.r, 8, body)
	f, ok := forwardedOf(r)
	if !ok || f.ip != "102.89.1.1" || f.country != "NG" || agentOf(r) != "Mozilla/5.0 Chrome" {
		t.Fatalf("a good signature is believed: %+v %v", f, ok)
	}
	// another project's events, a changed body, a stale time, a forged value: all ignored
	for name, c := range map[string]struct {
		pid  int64
		r    *httptestReq
		body []byte
	}{
		"other project": {9, good, body},
		"body changed":  {8, good, []byte(`{"events":[1]}`)},
		"stale":         {8, req("1", sign("1", "102.89.1.1", "Mozilla/5.0 Chrome", "ng", body)), body},
		"forged ip":     {8, req(now, sign(now, "1.1.1.1", "Mozilla/5.0 Chrome", "ng", body)), body},
	} {
		if _, ok := forwardedOf(h.fromCollector(c.r.r, c.pid, c.body)); ok {
			t.Fatalf("%s: should not be believed", name)
		}
	}
	if agentOf(good.r) != "Cloudflare-Workers" {
		t.Fatal("an unverified request keeps its own agent")
	}
}
