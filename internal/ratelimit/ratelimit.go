// Package ratelimit caps requests per address (security PRD 3.2 and 6.3, B12). Counts live in
// memory, in one-minute windows, so a flood is cut off by the app even with no edge in front;
// Cloudflare's rules sit before it when there is one.
//
//	ingest   page views and heatmap clicks   600 a minute per address
//	replay   recording chunks                600 a minute per address
//	errors   error reports                   300 a minute per address
//	lead     form answers sent as leads   20 a minute per address
//	sign in  passwords, passkeys, codes      20 a minute per address
//	api      everything else under /api/     1,200 a minute per address
//
// The tracking script and the app's own pages are files and are not counted.
package ratelimit

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/clientip"
)

// Window counts hits per key in fixed one-minute windows.
type Window struct {
	mu    sync.Mutex
	start time.Time
	n     map[string]int
	now   func() time.Time
}

func NewWindow() *Window { return &Window{n: map[string]int{}, now: time.Now} }

// Allow counts one hit for key and says whether it is within max for this minute.
func (w *Window) Allow(key string, max int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.now()
	if t.Sub(w.start) >= time.Minute {
		w.start, w.n = t.Truncate(time.Minute), map[string]int{}
	}
	w.n[key]++
	return w.n[key] <= max
}

type rule struct {
	class string
	max   int
}

var signIn = []string{"/api/auth/login", "/api/auth/passkey/login", "/api/auth/passkey/options", "/api/auth/signup",
	"/api/signup/v1/start", "/api/signup/v1/verify", "/api/auth/phone", "/oauth/token", "/api/setup", "/api/auth/mfa/verify", "/lock"}

func classify(r *http.Request) (rule, bool) {
	p := r.URL.Path
	if r.Method == http.MethodOptions {
		return rule{}, false
	}
	switch {
	case r.Method == http.MethodPost && (p == "/v1/b" || p == "/v1/h"):
		return rule{"ingest", 600}, true
	case r.Method == http.MethodPost && p == "/v1/lead":
		return rule{"lead", 20}, true
	case r.Method == http.MethodPost && p == "/v1/r":
		return rule{"replay", 600}, true
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/api/") && (strings.HasSuffix(p, "/envelope/") || strings.HasSuffix(p, "/store/")):
		return rule{"errors", 300}, true
	}
	for _, s := range signIn {
		if p == s && r.Method == http.MethodPost {
			return rule{"signin", 20}, true
		}
	}
	if strings.HasPrefix(p, "/api/") {
		return rule{"api", 1200}, true
	}
	return rule{}, false
}

// Middleware refuses requests over their class's limit with 429 and a Retry-After.
func Middleware(next http.Handler) http.Handler {
	// the whole-app tests make hundreds of calls from one address; nothing else turns this off
	if os.Getenv("PLATFORM_RATE_LIMITS") == "off" {
		return next
	}
	w := NewWindow()
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if ru, ok := classify(r); ok && !w.Allow(ru.class+"|"+clientip.Of(r), ru.max) {
			left := 60 - time.Now().Second()
			rw.Header().Set("Retry-After", strconv.Itoa(left))
			rw.Header().Set("Content-Type", "application/json")
			rw.Header().Set("Cache-Control", "no-store")
			rw.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(rw).Encode(map[string]string{"code": "rate_limited", "message": "Too many requests from your network. Wait a minute and try again."})
			return
		}
		next.ServeHTTP(rw, r)
	})
}
