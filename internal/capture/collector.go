package capture

// Events passed on by a site's own Cloudflare collector ("Your own Cloudflare" PRD 3.2): the
// request comes from Cloudflare, so the visitor's address, browser and country travel in headers,
// signed with the pairing key over the time, those values and the body's hash. A signature that
// checks out is believed; anything else is ignored and the request is treated as any other.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type forwardedKey struct{}

type forwarded struct{ ip, ua, country string }

// collectorWindow: the collector retries for a few seconds; an older signature is refused
const collectorWindow = 10 * time.Minute

func (h *Handler) fromCollector(r *http.Request, projectID int64, raw []byte) *http.Request {
	sig := r.Header.Get("X-Clearlook-Collector-Sig")
	if sig == "" || h.CollectorKey == nil {
		return r
	}
	key := h.CollectorKey(r.Context(), projectID)
	ts := r.Header.Get("X-Clearlook-Collector-Ts")
	ms, err := strconv.ParseInt(ts, 10, 64)
	if key == "" || err != nil || time.Since(time.UnixMilli(ms)).Abs() > collectorWindow {
		slog.Warn("capture: collector signature refused", "project_id", projectID, "reason", "no key or stale")
		return r
	}
	ip, ua, country := r.Header.Get("X-Clearlook-Client-IP"), r.Header.Get("X-Clearlook-Client-UA"), r.Header.Get("X-Clearlook-Country")
	body := sha256.Sum256(raw)
	k, err := hex.DecodeString(key)
	if err != nil {
		return r
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte(ts + "\n" + ip + "\n" + ua + "\n" + country + "\n" + hex.EncodeToString(body[:])))
	got, err := hex.DecodeString(sig)
	if err != nil || !hmac.Equal(got, m.Sum(nil)) {
		slog.Warn("capture: collector signature refused", "project_id", projectID, "reason", "mismatch")
		return r
	}
	f := forwarded{ip: firstN(ip, 64), ua: firstN(ua, 512), country: strings.ToUpper(firstN(country, 2))}
	return r.WithContext(context.WithValue(r.Context(), forwardedKey{}, f))
}

func forwardedOf(r *http.Request) (forwarded, bool) {
	f, ok := r.Context().Value(forwardedKey{}).(forwarded)
	return f, ok
}

// agentOf: the visitor's browser, from the collector when it passed the event on
func agentOf(r *http.Request) string {
	if f, ok := forwardedOf(r); ok {
		return f.ua
	}
	return r.UserAgent()
}
