package orgs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// a few lines in iptoasn.com's format
const sample = "1.0.0.0\t1.0.0.255\t13335\tUS\tCLOUDFLARENET - Cloudflare, Inc.\n" +
	"3.0.0.0\t3.0.255.255\t0\tNone\tNot routed\n" +
	"18.0.0.0\t18.255.255.255\t3\tUS\tMIT-GATEWAYS - Massachusetts Institute of Technology\n" +
	"41.58.0.0\t41.58.255.255\t29465\tNG\tVCG-AS MTN NIGERIA Communication limited\n" +
	"73.0.0.0\t73.255.255.255\t7922\tUS\tCOMCAST-7922 - Comcast Cable Communications, LLC\n" +
	"81.2.69.0\t81.2.69.255\t5555\tGB\tACME-AS Acme Widgets Ltd\n" +
	"129.33.0.0\t129.33.255.255\t1234\tUS\tSMITH - Jakob Riepler\n" +
	"140.82.112.0\t140.82.127.255\t36459\tUS\tGITHUB - GitHub, Inc.\n" +
	"2a0a:4cc0::\t2a0a:4cc0:ffff:ffff:ffff:ffff:ffff:ffff\t4242\tUS\tGEICO01 - GEICO\n"

func table(t *testing.T) *Table {
	tb, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"SHELL-AS - Shell Information Technology International B.V.": "Shell Information Technology International B.V.",
		"UNI2-AS Orange Espagne SA":                                  "Orange Espagne SA",
		"navicosoft Navicosoft Pty Ltd":                              "Navicosoft Pty Ltd",
		"Central University College - Central University College":    "Central University College",
		"Acme Ltd, GB":                    "Acme Ltd",
		"Not routed":                      "",
		"DG-FASTCHANNEL - DG":             "",
		"SMITH - Jakob Riepler":           "",
		"GEICO01 - GEICO":                 "GEICO",
		"ISU - Illinois State University": "Illinois State University",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExcluded(t *testing.T) {
	for _, d := range []string{"COMCAST-7922 - Comcast Cable Communications, LLC", "VCG-AS MTN NIGERIA Communication limited",
		"AMAZON-02 - Amazon.com, Inc.", "CLOUDFLARENET - Cloudflare, Inc.", "IDNIC-PALEMNET-AS-ID - PT Palemnet Multimedia Data Perkasa",
		"APPLE-ENGINEERING - Apple Inc.", "AS272460 - Ms Fibra Ltda", "M247 M247 Europe SRL"} {
		if !Excluded(d) {
			t.Errorf("%q should be left out", d)
		}
	}
	for _, d := range []string{"BOSCH-NET-AP - Robert Bosch GmbH", "GITHUB - GitHub, Inc.", "SCCGOV - Santa Clara County",
		"DISPATCH - Dispatch Logistics Inc", "CO-STATE - Colorado State University", "OHIOHEALTH - OhioHealth Corporation"} {
		if Excluded(d) {
			t.Errorf("%q should be named", d)
		}
	}
}

func TestLookup(t *testing.T) {
	tb := table(t)
	for ip, want := range map[string]string{
		"18.9.22.169":     "Massachusetts Institute of Technology",
		"140.82.112.3":    "GitHub, Inc.",
		"::ffff:18.1.1.1": "Massachusetts Institute of Technology",
		"2a0a:4cc0::1":    "GEICO",
		"1.0.0.1":         "", // a cloud
		"73.12.1.1":       "", // home broadband
		"41.58.1.1":       "", // a mobile carrier
		"129.33.1.1":      "", // a person holds it
		"3.0.0.1":         "", // not routed
		"10.0.0.1":        "", // private
		"200.1.1.1":       "", // nobody
		"not an ip":       "",
	} {
		if got := tb.Name(ip); got != want {
			t.Errorf("Name(%s) = %q, want %q", ip, got, want)
		}
	}
	if tb.Len() != 4 {
		t.Errorf("kept %d ranges, want 4 (MIT, Acme, GitHub, GEICO)", tb.Len())
	}
}

type env struct {
	svc *Service
	ev  *tiny.Events
	mux *http.ServeMux
}

func setup(t *testing.T) *env {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Shop'), (2, 1, 'Other')`,
	} {
		if _, err := meta.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	f := &File{Dir: filepath.Join(dir, "orgs")}
	f.Set(table(t))
	s := &Service{DB: meta.DB(), Events: ev, File: f}
	mux := http.NewServeMux()
	rank := map[string]int{"viewer": 1, "editor": 2, "admin": 3}
	s.Mount(mux, func(need string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if rank[r.Header.Get("X-Role")] < rank[need] {
				w.WriteHeader(403)
				return
			}
			h(w, r)
		}
	})
	return &env{s, ev, mux}
}

func (e *env) call(t *testing.T, role, method, path, body string) (int, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestOffByDefaultAndEurope(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if n := e.svc.Name(ctx, 1, "18.9.22.169", "US"); n != "" {
		t.Fatalf("off by default, got %q", n)
	}
	if e.svc.Wanted(ctx) {
		t.Fatal("nobody has it on: the file must not be fetched")
	}
	if code, _ := e.call(t, "editor", "PUT", "/api/projects/1/companies/settings", `{"on":true}`); code != 403 {
		t.Fatalf("an editor turned it on: %d", code)
	}
	code, out := e.call(t, "admin", "PUT", "/api/projects/1/companies/settings", `{"on":true}`)
	if code != 200 || out["on"] != true || out["eu"] != false || out["ready"] != true {
		t.Fatalf("turn on: %d %v", code, out)
	}
	if !e.svc.Wanted(ctx) {
		t.Fatal("a site has it on")
	}
	if n := e.svc.Name(ctx, 1, "18.9.22.169", "US"); n != "Massachusetts Institute of Technology" {
		t.Fatalf("US visitor: %q", n)
	}
	if n := e.svc.Name(ctx, 2, "18.9.22.169", "US"); n != "" {
		t.Fatalf("the other site never turned it on: %q", n)
	}
	// Europe stays out until the site turns that on too; an unknown country counts as Europe
	for _, cc := range []string{"GB", "DE", "CH", "NO", ""} {
		if n := e.svc.Name(ctx, 1, "81.2.69.1", cc); n != "" {
			t.Fatalf("%q visitor named while Europe is off: %q", cc, n)
		}
	}
	e.call(t, "admin", "PUT", "/api/projects/1/companies/settings", `{"eu":true}`)
	if n := e.svc.Name(ctx, 1, "81.2.69.1", "GB"); n != "Acme Widgets Ltd" {
		t.Fatalf("Europe on: %q", n)
	}
	e.call(t, "admin", "PUT", "/api/projects/1/companies/settings", `{"on":false}`)
	if n := e.svc.Name(ctx, 1, "18.9.22.169", "US"); n != "" {
		t.Fatalf("turned off: %q", n)
	}
}

func TestOrganisationsThatVisited(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	evs := []store.Event{
		{ID: "0193a0b0-0000-7000-8000-000000000011", Event: "$pageview", Timestamp: ms(-3 * time.Hour), DeviceID: "d1", SessionID: "s1", CountryCode: "US", ReferrerDomain: "google.com", Properties: map[string]any{"$pathname": "/", Prop: "GitHub, Inc."}},
		{ID: "0193a0b0-0000-7000-8000-000000000012", Event: "$pageview", Timestamp: ms(-2 * time.Hour), DeviceID: "d1", SessionID: "s1", CountryCode: "US", Properties: map[string]any{"$pathname": "/pricing", Prop: "GitHub, Inc."}},
		{ID: "0193a0b0-0000-7000-8000-000000000013", Event: "$pageview", Timestamp: ms(-time.Hour), DeviceID: "d2", SessionID: "s2", CountryCode: "US", Properties: map[string]any{"$pathname": "/pricing", Prop: "GitHub, Inc."}},
		{ID: "0193a0b0-0000-7000-8000-000000000014", Event: "$pageview", Timestamp: ms(-time.Hour), DeviceID: "d3", SessionID: "s3", CountryCode: "US", Properties: map[string]any{"$pathname": "/", Prop: "GEICO"}},
		{ID: "0193a0b0-0000-7000-8000-000000000015", Event: "$pageview", Timestamp: ms(-time.Hour), DeviceID: "d4", SessionID: "s4", CountryCode: "US", Properties: map[string]any{"$pathname": "/"}},
		{ID: "0193a0b0-0000-7000-8000-000000000016", Event: "$pageview", Timestamp: ms(-time.Hour), DeviceID: "d5", SessionID: "s5", CountryCode: "US", IsBot: true, Properties: map[string]any{"$pathname": "/", Prop: "Bot Corp"}},
		{ID: "0193a0b0-0000-7000-8000-000000000017", Event: "$pageview", Timestamp: ms(-40 * 24 * time.Hour), DeviceID: "d6", SessionID: "s6", CountryCode: "US", Properties: map[string]any{"$pathname": "/", Prop: "Old Visitor Inc"}},
	}
	for i := range evs {
		evs[i].ReceivedAt = evs[i].Timestamp
		evs[i].AccountIDs = map[string]string{}
	}
	if _, err := e.ev.Append(ctx, "b1", store.Scope{ProjectID: 1, Environment: "production"}, evs); err != nil {
		t.Fatal(err)
	}
	code, out := e.call(t, "viewer", "GET", "/api/projects/1/companies", "")
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	list, _ := out["organisations"].([]any)
	if len(list) != 2 {
		t.Fatalf("want GitHub and GEICO only (no bots, nothing older than 30 days), got %v", list)
	}
	gh := list[0].(map[string]any)
	if gh["name"] != "GitHub, Inc." || gh["visitors"] != float64(2) || gh["pages"] != float64(3) || gh["visits"] != float64(2) || gh["source"] != "google.com" {
		t.Fatalf("GitHub row: %v", gh)
	}
	if top := gh["top"].([]any); len(top) != 2 || top[0] != "/pricing" {
		t.Fatalf("GitHub's pages: %v", top)
	}
	if out["credit"] != Credit {
		t.Fatal("the source is credited")
	}
	// another site sees nothing
	_, other := e.call(t, "viewer", "GET", "/api/projects/2/companies", "")
	if l, _ := other["organisations"].([]any); len(l) != 0 {
		t.Fatalf("another site's list: %v", l)
	}
}

func TestEurope(t *testing.T) {
	for cc, want := range map[string]bool{"DE": true, "gb": true, "CH": true, "IS": true, "US": false, "NG": false, "": true} {
		if Europe(cc) != want {
			t.Errorf("Europe(%q) = %v", cc, !want)
		}
	}
}

func TestFileOnlyFetchedWhenWanted(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.WriteHeader(500) }))
	defer srv.Close()
	old := FileURL
	FileURL = srv.URL
	defer func() { FileURL = old }()
	wanted := false
	f := &File{Dir: t.TempDir(), Client: srv.Client(), Wanted: func(context.Context) bool { return wanted }}
	f.refresh(context.Background(), time.Now())
	if hits != 0 {
		t.Fatal("fetched while no site wanted it")
	}
	wanted = true
	if err := f.refresh(context.Background(), time.Now()); err == nil || hits != 1 {
		t.Fatalf("a wanted fetch that fails says so: err=%v hits=%d", err, hits)
	}
}
