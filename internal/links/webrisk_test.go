package links

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Link safety asks Google Web Risk (not Safe Browsing), says its answers as advice, and counts a
// page as unsafe only while the answer is under 30 minutes old
func TestWebRisk(t *testing.T) {
	e := v1Setup(t)
	ctx := context.Background()
	var mu sync.Mutex
	listed := map[string]string{"https://bad.example/page": "SOCIAL_ENGINEERING", "https://evil.example/": "MALWARE"}
	down := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-Api-Key") != "k" || strings.Contains(r.URL.RawQuery, "key=") {
			t.Errorf("the key must go in the header only: %q", r.URL.RawQuery)
		}
		if len(r.URL.Query()["threatTypes"]) != 3 {
			t.Errorf("ask about all three threat types: %v", r.URL.Query())
		}
		mu.Lock()
		defer mu.Unlock()
		if down {
			http.Error(w, "busy", 503)
			return
		}
		if tt, ok := listed[r.URL.Query().Get("uri")]; ok {
			w.Write([]byte(`{"threat":{"threatTypes":["` + tt + `"],"expireTime":"2027-01-01T00:00:00Z"}}`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	e.s.RiskKey, e.s.RiskURL = "k", srv.URL
	set := func(f func()) { mu.Lock(); f(); mu.Unlock() }
	h := e.s.Redirect(http.NotFoundHandler())

	w, out := e.do("POST", "/api/v1/links", `{"destination":"https://bad.example/page","slug":"bad"}`)
	if w.Code != 201 {
		t.Fatalf("create: %d %v", w.Code, out)
	}
	var id string
	e.s.db().QueryRow(`SELECT id FROM links WHERE slug = 'bad'`).Scan(&id)
	state := func() string {
		var s, r string
		e.s.db().QueryRow(`SELECT status, coalesce(flag_reason,'') FROM links WHERE id = ?`, id).Scan(&s, &r)
		return strings.Trim(s+"/"+r, "/")
	}
	age := func(d time.Duration) {
		e.s.db().Exec(`UPDATE links SET scanned_at = ? WHERE id = ?`, iso(now().Add(-d)), id)
		e.s.forget("", "bad")
	}
	if st := state(); st != "flagged/phishing" {
		t.Fatalf("a listed page stops the link: %s", st)
	}

	// fresh: the warning says it as advice, with Google's attribution
	if w := tap(h, "https://app.example/l/bad", android); w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "/_pl/warning/") {
		t.Fatalf("fresh answer warns: %d %s", w.Code, w.Header().Get("Location"))
	}
	page := tap(h, "https://app.example/_pl/warning/"+id, android).Body.String()
	if !strings.Contains(page, "suspected phishing") || !strings.Contains(page, "Advisory provided by Google") || strings.Contains(page, "reported as phishing") {
		t.Fatalf("warning words: %s", page)
	}

	// stale and still listed: asked again, warns, and the answer is fresh again
	age(31 * time.Minute)
	if w := tap(h, "https://app.example/l/bad", android); w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "/_pl/warning/") {
		t.Fatalf("stale but still listed warns: %d", w.Code)
	}
	if !e.s.threatFresh(ctx, id) {
		t.Fatal("the recheck should date the answer")
	}

	// stale and Web Risk doesn't answer: neither opens nor calls it unsafe
	age(31 * time.Minute)
	set(func() { down = true })
	if w := tap(h, "https://app.example/l/bad", android); w.Code != 503 || !strings.Contains(w.Body.String(), "being checked") {
		t.Fatalf("stale with no answer: %d %s", w.Code, w.Body.String())
	}
	if w := tap(h, "https://app.example/_pl/warning/"+id, android); w.Code != 503 {
		t.Fatalf("an old answer is never shown as a warning: %d", w.Code)
	}

	// stale and no longer listed: the link opens and is live again
	set(func() { down = false; delete(listed, "https://bad.example/page") })
	if w := tap(h, "https://app.example/l/bad", android); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://bad.example/page") {
		t.Fatalf("delisted opens: %d %s", w.Code, w.Header().Get("Location"))
	}
	if st := state(); st != "active" {
		t.Fatalf("delisted link is live: %s", st)
	}

	// the rescan keeps answers fresh before they pass 30 minutes, and lifts stops Web Risk dropped
	set(func() { listed["https://bad.example/page"] = "MALWARE" })
	e.s.markThreat(ctx, id, "malware")
	age(26 * time.Minute)
	e.s.refreshThreats(ctx)
	if st := state(); st != "flagged/malware" || !e.s.threatFresh(ctx, id) {
		t.Fatalf("rescan refreshes a listed link: %s", st)
	}
	if !strings.Contains(flagWords("malware"), "possible malware") {
		t.Fatalf("doctor words: %s", flagWords("malware"))
	}
	set(func() { delete(listed, "https://bad.example/page") })
	age(26 * time.Minute)
	e.s.refreshThreats(ctx)
	if st := state(); st != "active" {
		t.Fatalf("rescan lifts a delisted link: %s", st)
	}

	// a site Web Risk blocks refuses new links only while its answer is fresh
	e.s.Screen = &Screening{}
	e.s.blockByReputation(ctx, "https://evil.example/x", "malware")
	why := e.s.siteBlocked("evil.example")
	if !strings.Contains(why, "suspected") || strings.Contains(why, "is unsafe") {
		t.Fatalf("site block words: %q", why)
	}
	e.s.Screen.mu.Lock()
	e.s.Screen.repAt["evil.example"] = now().Add(-31 * time.Minute)
	e.s.Screen.mu.Unlock()
	if why := e.s.siteBlocked("evil.example"); why != "" {
		t.Fatalf("an old answer refuses nothing: %q", why)
	}
	e.s.refreshSiteBlocks(ctx)
	if e.s.siteBlocked("evil.example") == "" {
		t.Fatal("still listed: the rescan makes the block fresh again")
	}
	set(func() { delete(listed, "https://evil.example/") })
	e.s.Screen.mu.Lock()
	e.s.Screen.repAt["evil.example"] = now().Add(-26 * time.Minute)
	e.s.Screen.mu.Unlock()
	e.s.refreshSiteBlocks(ctx)
	var st string
	e.s.db().QueryRow(`SELECT state FROM destination_screens WHERE site = 'evil.example'`).Scan(&st)
	if e.s.siteBlocked("evil.example") != "" || st != "clean" {
		t.Fatalf("delisted site is unblocked: %s", st)
	}

	// a person's block always holds, whatever its age
	e.s.Screen.mu.Lock()
	e.s.Screen.blocked["manual.example"] = true
	e.s.Screen.mu.Unlock()
	if !strings.Contains(e.s.siteBlocked("manual.example"), "possibly unsafe") {
		t.Fatal("a person's block holds")
	}
}
