package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// two teams: Acme (sites 1 and 2) and Globex (site 3). Ada owns Acme, Max is an Acme member who
// may only see site 1 (site 2 shows nothing to members), Gus owns Globex.
func sitesSetup(t *testing.T) (*http.ServeMux, map[string]string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close(); meta.Close() })
	db := meta.DB()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme'), (2, 'Globex', 'globex')`)
	must(`INSERT INTO projects (id, organisation_id, name, timezone, default_member_role) VALUES (1, 1, 'acme.dev', 'UTC', 'viewer'), (2, 1, 'acme.shop', 'UTC', 'none'), (3, 2, 'globex.com', 'UTC', 'viewer')`)
	toks := map[string]string{}
	for _, u := range []struct {
		id         int64
		name, role string
		org        int64
	}{{1, "ada", "owner", 1}, {2, "max", "member", 1}, {3, "gus", "owner", 2}} {
		must(`INSERT INTO users (id, email, name) VALUES (?, ?, ?)`, u.id, u.name+"@example.test", u.name)
		must(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, ?, (SELECT id FROM roles WHERE organisation_id IS NULL AND name = ?))`, u.id, u.org, u.role)
		tok := auth.Token(32)
		now := time.Now().UTC()
		must(`INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (?, ?, 'password', ?, ?)`, auth.Sha(tok), u.id,
			now.Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano))
		toks[u.name] = tok
	}

	// the clock: Sunday 15 November, noon. This week is 9 to 15 November, the one before 2 to 8.
	summaryNow = func() time.Time { return time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { summaryNow = func() time.Time { return time.Now().UTC() } })
	at := func(day, h int) int64 { return time.Date(2026, 11, day, h, 0, 0, 0, time.UTC).UnixMilli() }
	e := func(name string, ts int64, device, path string) store.Event {
		props := map[string]any{}
		if path != "" {
			props["$pathname"] = path
		}
		return store.Event{ID: uuid.NewString(), Event: name, Timestamp: ts, DeviceID: device, SessionID: device + "s", TrackingMode: "consent_free",
			Properties: props, AccountIDs: map[string]string{}, Browser: "Chrome", CountryCode: "GB", DeviceType: "Desktop"}
	}
	put := func(project int64, rows ...store.Event) {
		if _, err := ev.Append(ctx, uuid.NewString(), store.Scope{ProjectID: project, Environment: "production"}, rows); err != nil {
			t.Fatal(err)
		}
	}
	// site 1: three visitors this week (two taps on the site, one in the app), one the week before
	put(1,
		e("$pageview", at(10, 9), "a", "/"),
		e("$pageview", at(12, 9), "b", "/pricing"),
		e("$contact", at(12, 10), "b", "/pricing"),
		e("$pageview", at(15, 9), "c", "/"),
		e("$contact", at(15, 10), "c", "/"),
		e("$contact", at(15, 11), "c", ""), // an app tap: not a website contact
		e("$pageview", at(3, 9), "z", "/"),
		e("$contact", at(3, 10), "z", "/"),
		e("$pageview", at(1, 9), "old", "/"), // before both weeks
	)
	put(2, e("$pageview", at(11, 9), "s1", "/"))
	// Globex: busy, and none of it may reach Acme
	for i := range 5 {
		put(3, e("$pageview", at(11, 9), "g"+string(rune('a'+i)), "/"))
	}
	// site 1 took money this week and the week before; site 1 watches one address, which is down
	must(`INSERT INTO payments (project_id, provider, external_id, amount_minor, currency, paid_at) VALUES
		(1, 'stripe', 'p1', 5000, 'USD', '2026-11-12T10:00:00Z'), (1, 'stripe', 'p2', 2500, 'USD', '2026-11-14T10:00:00Z'), (1, 'stripe', 'p0', 1000, 'USD', '2026-11-04T10:00:00Z'),
		(3, 'stripe', 'g1', 99900, 'USD', '2026-11-12T10:00:00Z')`)
	must(`INSERT INTO monitors (id, project_id, name, type, target, created_at, updated_at) VALUES ('mon_a', 1, 'Home', 'http', 'https://acme.dev', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	must(`INSERT INTO monitor_state (monitor_id, status, since) VALUES ('mon_a', 'down', '2026-11-15T11:00:00Z')`)

	s := &Server{Meta: meta, Events: ev, UI: fstest.MapFS{}}
	mux := http.NewServeMux()
	s.Register(mux)
	return mux, toks
}

func summary(t *testing.T, mux *http.ServeMux, tok string) (int, map[int64]siteSummary) {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/sites/summary", nil)
	if tok != "" {
		req.AddCookie(&http.Cookie{Name: auth.Cookie, Value: tok})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var body struct{ Sites []siteSummary }
	json.Unmarshal(w.Body.Bytes(), &body)
	out := map[int64]siteSummary{}
	for _, s := range body.Sites {
		out[s.ID] = s
	}
	return w.Code, out
}

func val(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestSitesSummary(t *testing.T) {
	mux, toks := sitesSetup(t)

	if code, _ := summary(t, mux, ""); code != 401 {
		t.Fatalf("signed out: %d", code)
	}

	code, sites := summary(t, mux, toks["ada"])
	if code != 200 || len(sites) != 2 {
		t.Fatalf("ada sees her two sites only: %d %+v", code, sites)
	}
	if _, ok := sites[3]; ok {
		t.Fatal("ada sees Globex's site")
	}
	a := sites[1]
	if val(a.Visitors) != 3 || val(a.VisitorsBefore) != 1 {
		t.Errorf("visitors: %d before %d", val(a.Visitors), val(a.VisitorsBefore))
	}
	// a day each across the week, adding up to no less than the week's distinct visitors
	if len(a.Trend) != 7 {
		t.Errorf("trend: %d days, want 7", len(a.Trend))
	} else if sum := a.Trend[0] + a.Trend[1] + a.Trend[2] + a.Trend[3] + a.Trend[4] + a.Trend[5] + a.Trend[6]; sum < 3 {
		t.Errorf("trend adds to %d, want at least 3", sum)
	}
	if val(a.Contacts) != 2 || val(a.ContactsBefore) != 1 {
		t.Errorf("website contacts: %d before %d", val(a.Contacts), val(a.ContactsBefore))
	}
	if a.Revenue == nil || a.Revenue.Currency != "USD" || a.Revenue.Amount != 75 || a.Revenue.Before != 10 {
		t.Errorf("revenue: %+v", a.Revenue)
	}
	if a.Uptime == nil || a.Uptime.Status != "down" || a.Uptime.Down != 1 || a.Uptime.Monitors != 1 {
		t.Errorf("uptime: %+v", a.Uptime)
	}
	if a.From != "2026-11-09" || a.To != "2026-11-15" || a.Org != "Acme" {
		t.Errorf("range or org: %+v", a)
	}
	b := sites[2]
	if val(b.Visitors) != 1 || val(b.VisitorsBefore) != 0 || val(b.Contacts) != 0 || b.Revenue != nil || b.Uptime != nil {
		t.Errorf("quiet site: %+v", b)
	}

	// a member sees what the projects list shows them: site 1, not site 2
	_, sites = summary(t, mux, toks["max"])
	if len(sites) != 1 || sites[1].ID != 1 || sites[1].Role != "viewer" {
		t.Errorf("max: %+v", sites)
	}

	// Globex's owner sees only Globex, with Globex's numbers
	_, sites = summary(t, mux, toks["gus"])
	if len(sites) != 1 || val(sites[3].Visitors) != 5 || sites[3].Revenue == nil || sites[3].Revenue.Amount != 999 {
		t.Errorf("gus: %+v", sites)
	}
}
