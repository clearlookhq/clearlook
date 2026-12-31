package staff

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestGate(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	if _, err := db.Exec(`INSERT INTO users (id, email, name) VALUES (1, 'boss@clearlook.dev', 'Boss'), (2, 'user@shop.io', 'User')`); err != nil {
		t.Fatal(err)
	}
	// a session cookie for a person, signed in a given way
	session := func(uid int64, method string) *http.Cookie {
		w := httptest.NewRecorder()
		if err := auth.StartSession(ctx, db, w, httptest.NewRequest("POST", "/", nil), uid, method, false); err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0]
	}
	mails := 0
	g := &Gate{DB: db, Emails: map[string]bool{"boss@clearlook.dev": true}, Mail: func(context.Context, []string, string, string) error { mails++; return nil }}
	mux := http.NewServeMux()
	g.Mount(mux)
	g.MountStats(mux)
	g.MountPages(mux)
	g.MountUsage(mux, UsageHooks{})
	g.MountMoney(mux, MoneyHooks{})
	g.MountTrust(mux)
	g.MountInstalls(mux)
	g.MountReview(mux)
	call := func(c *http.Cookie) int {
		r := httptest.NewRequest("GET", "/api/staff/me", nil)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}

	if got := call(nil); got != 404 {
		t.Fatalf("signed out: %d, want 404", got)
	}
	if got := call(session(2, "passkey")); got != 404 {
		t.Fatalf("a customer on a passkey: %d, want 404", got)
	}
	if got := call(session(1, "password")); got != 401 {
		t.Fatalf("the admin on a password: %d, want 401 (confirm with a passkey)", got)
	}
	fresh := session(1, "passkey")
	if got := call(fresh); got != 200 {
		t.Fatalf("the admin on a fresh passkey: %d, want 200", got)
	}
	call(fresh)
	// the roll-up reads: the admin gets them, a customer gets a 404 like everywhere else
	for _, path := range []string{"/api/staff/daily?metrics=signups&days=30", "/api/staff/minute?metrics=go_memory_bytes&hours=24", "/api/staff/audit", "/api/staff/today", "/api/staff/activation?days=30", "/api/staff/usage", "/api/staff/money", "/api/staff/trust", "/api/staff/installs", "/api/staff/retention", "/api/staff/review"} {
		for _, c := range []struct {
			cookie *http.Cookie
			want   int
		}{{fresh, 200}, {session(2, "passkey"), 404}} {
			r := httptest.NewRequest("GET", path, nil)
			r.AddCookie(c.cookie)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != c.want {
				t.Fatalf("%s: %d, want %d", path, w.Code, c.want)
			}
		}
	}
	time.Sleep(50 * time.Millisecond)
	if mails != 1 {
		t.Fatalf("%d sign-in emails, want 1 per session", mails)
	}
	// a month's cost line: saved when it makes sense, refused when it doesn't
	for _, c := range []struct {
		body string
		want int
	}{
		{`{"month":"2026-11","line":"server","amount_usd":7.5,"note":"e2-micro"}`, 200},
		{`{"month":"2026-11","line":"yacht","amount_usd":7.5}`, 400},
		{`{"month":"2026-11","line":"server","amount_usd":-3}`, 400},
	} {
		r := httptest.NewRequest("POST", "/api/staff/costs", strings.NewReader(c.body))
		r.AddCookie(fresh)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("cost %s: %d, want %d", c.body, w.Code, c.want)
		}
	}
	var server float64
	db.QueryRow(`SELECT amount_usd FROM admin_costs WHERE month = '2026-11' AND line = 'server'`).Scan(&server)
	if server != 7.5 {
		t.Fatalf("cost not saved: %v", server)
	}
	// a restart (a new gate on the same database) and more refreshes: still one email for this sign-in
	restarted := &Gate{DB: db, Emails: g.Emails, Mail: g.Mail}
	mux2 := http.NewServeMux()
	restarted.Mount(mux2)
	for i := 0; i < 3; i++ {
		r := httptest.NewRequest("GET", "/api/staff/me", nil)
		r.AddCookie(fresh)
		mux2.ServeHTTP(httptest.NewRecorder(), r)
	}
	time.Sleep(50 * time.Millisecond)
	if mails != 1 {
		t.Fatalf("%d sign-in emails after a restart and refreshes, want 1", mails)
	}
	// 12 hours later the same session must confirm again
	g.Now = func() time.Time { return time.Now().Add(Fresh + time.Minute) }
	if got := call(fresh); got != 401 {
		t.Fatalf("an old passkey sign-in: %d, want 401", got)
	}
	g.Now = nil
	// a network lock: from anywhere else, admin does not exist
	g.Nets = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10")}
	if got := call(fresh); got != 404 {
		t.Fatalf("outside the allowed network: %d, want 404", got)
	}
	// no list at all: nobody
	g.Nets, g.Emails = nil, map[string]bool{}
	if got := call(fresh); got != 404 {
		t.Fatalf("no admin list: %d, want 404", got)
	}
}

func TestActivation(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	ago := func(h int) string {
		return time.Now().UTC().Add(-time.Duration(h) * time.Hour).Format(time.RFC3339Nano)
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, name, email_verified_at, is_instance_admin) VALUES (1, 'boss@clearlook.dev', 'Boss', '` + ago(500) + `', 1)`,
		`INSERT INTO users (id, email, name, email_verified_at) VALUES (2, 'quick@shop.io', 'Q', '` + ago(50) + `'), (3, 'stuck@shop.io', 'S', '` + ago(48) + `')`,
		`INSERT INTO organisations (id, name, slug) VALUES (2, 'Q', 'q'), (3, 'S', 's')`,
		`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (2, 2, 1), (3, 3, 1)`,
		`INSERT INTO projects (id, organisation_id, name, created_at) VALUES (20, 2, 'quick.shop', '` + ago(49) + `'), (30, 3, 'stuck.shop', '` + ago(47) + `')`,
		`INSERT INTO selftrack_seen (kind, ref, at) VALUES ('installed', '20', '` + ago(49) + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/staff/activation?days=30", nil)
	g := &Gate{DB: db}
	g.activation(w, r, nil)
	body := w.Body.String()
	for _, want := range []string{`"signed_up":2`, `"site_added":2`, `"installed":1`, `"within_24h":1`, `"rate":0.5`, `stuck@shop.io`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	if strings.Contains(body, "quick@shop.io") && strings.Count(body, "@shop.io") > 1 {
		t.Fatalf("an installed account is listed as stuck: %s", body)
	}
}

func TestUsageSpike(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	day := func(i int) string { return time.Now().UTC().AddDate(0, 0, -i).Format("2006-01-02") }
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (5, 1, 'shop.io'), (6, 1, 'calm.io')`)
	for i := 2; i <= 8; i++ {
		db.Exec(`INSERT INTO admin_daily (date, metric, dimension, value) VALUES (?, 'site_events', '5', 200), (?, 'site_events', '6', 200)`, day(i), day(i))
	}
	db.Exec(`INSERT INTO admin_daily (date, metric, dimension, value) VALUES (?, 'site_events', '5', 5000), (?, 'site_events', '6', 210)`, day(0), day(0))
	db.Exec(`INSERT INTO admin_daily (date, metric, dimension, value) VALUES (?, 'rejected', 'invalid_key', 40)`, day(0))
	g := &Gate{DB: db}
	w := httptest.NewRecorder()
	g.usage(UsageHooks{Caps: func(context.Context) []Cap {
		return []Cap{{ProjectID: 6, Feature: "events", Used: 9000, Cap: 10000, State: "warn"}}
	}})(w, httptest.NewRequest("GET", "/api/staff/usage", nil), nil)
	body := w.Body.String()
	// shop.io jumped from 200 a day to 5,000: a spike; calm.io is at 90% of its cap: near it
	for _, want := range []string{`"spikes":[{"id":5`, `"near_cap":[{"id":6`, `"invalid_key":[40,40]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
}
