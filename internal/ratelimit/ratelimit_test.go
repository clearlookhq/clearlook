package ratelimit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSignInLimit(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	codes := map[int]int{}
	for i := 0; i < 25; i++ {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = "198.51.100.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		codes[w.Code]++
	}
	if codes[200] != 20 || codes[429] != 5 {
		t.Fatalf("got %v", codes)
	}
	// another address is not affected, and a page of the app is never counted
	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "198.51.100.2:1"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("other address: %d", w.Code)
	}
	for i := 0; i < 50; i++ {
		r := httptest.NewRequest("GET", "/p/1/web", nil)
		r.RemoteAddr = "198.51.100.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("an app page was limited")
		}
	}
}

// A caller can't get round the limit by sending a different X-Forwarded-For each time.
func TestForgedForwardingIgnored(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	limited := 0
	for i := 0; i < 25; i++ {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = "198.51.100.50:1"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i))
		r.Header.Set("CF-Connecting-IP", fmt.Sprintf("192.0.2.%d", i))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 429 {
			limited++
		}
	}
	if limited != 5 {
		t.Fatalf("forged headers got round the limit: %d limited of 25", limited)
	}
}

// S9: the files Apple and Google fetch, and every link click, are never limited
func TestLinksAreNeverLimited(t *testing.T) {
	for _, p := range []string{"/.well-known/apple-app-site-association", "/.well-known/assetlinks.json", "/drop", "/l/drop", "/?link=https://a.example/"} {
		if _, ok := classify(httptest.NewRequest("GET", p, nil)); ok {
			t.Fatalf("%s is rate limited", p)
		}
	}
}
