package abuse

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestAbuseQueue(t *testing.T) {
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Scam Co', 'scam')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (5, 1, 'site')`,
		`INSERT INTO links (id, project_id, domain, slug, destination, created_at, updated_at) VALUES ('lnk_1', 5, 'go.scam.test', 'x', 'https://evil.test', '2026', '2026')`,
		`INSERT INTO status_pages (id, project_id, slug, name, created_at, updated_at) VALUES ('sp_1', 5, 'scam', 'Scam', '2026', '2026')`,
		`INSERT INTO abuse_reports (id, link_id, kind, short_url, reason, details, visitor, created_at) VALUES ('abr_1', 'lnk_1', 'link', 'https://go.scam.test/x', 'phishing', 'asks for bank login', 'v1', '2026-11-20')`,
		`INSERT INTO abuse_reports (id, link_id, kind, short_url, reason, visitor, created_at) VALUES ('abr_2', 'lnk_1', 'link', 'https://go.scam.test/x', 'phishing', 'v2', '2026-11-21')`,
		`INSERT INTO abuse_reports (id, status_page_id, kind, short_url, reason, visitor, created_at) VALUES ('abr_3', 'sp_1', 'status_page', 'https://stats.test/status/scam', 'illegal', 'v3', '2026-11-22')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	admin := true
	changed := map[string]int{}
	s := &Service{DB: db, Who: func(*http.Request) *auth.Who { return &auth.Who{UserID: 1, Admin: admin} },
		LinkChanged: func(context.Context, string) { changed["link"]++ },
		PageChanged: func(context.Context, int64) { changed["page"]++ },
		TeamChanged: func(context.Context, int64) { changed["team"]++ }}
	mux := http.NewServeMux()
	s.Mount(mux, func(h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(method, path, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		out := map[string]any{}
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	n, out := call("GET", "/api/instance/abuse", "")
	targets := out["targets"].([]any)
	if n != 200 || len(targets) != 2 {
		t.Fatalf("two targets: %d %v", n, out)
	}
	var link map[string]any
	for _, x := range targets {
		if m := x.(map[string]any); m["kind"] == "link" {
			link = m
		}
	}
	if link["reports"] != float64(2) || link["team"] != "Scam Co" || link["destination"] != "https://evil.test" || link["status"] != "live" {
		t.Fatalf("link target: %v", link)
	}

	// take the link down: both its reports settle, the page's report stays open
	if n, _ := call("POST", "/api/instance/abuse/abr_2", `{"action":"take_down"}`); n != 200 {
		t.Fatalf("take down %d", n)
	}
	var status, flag string
	db.QueryRow(`SELECT status, flag_reason FROM links WHERE id = 'lnk_1'`).Scan(&status, &flag)
	var open int
	db.QueryRow(`SELECT count(*) FROM abuse_reports WHERE state = 'open'`).Scan(&open)
	if status != "flagged" || flag != "taken_down" || open != 1 || changed["link"] != 1 {
		t.Fatalf("after take down: %s %s open=%d %v", status, flag, open, changed)
	}
	// the page: take down, then suspend the team
	call("POST", "/api/instance/abuse/abr_3", `{"action":"take_down"}`)
	var down string
	db.QueryRow(`SELECT coalesce(taken_down_at, '') FROM status_pages WHERE id = 'sp_1'`).Scan(&down)
	if down == "" || changed["page"] != 1 {
		t.Fatal("page not taken down")
	}
	call("POST", "/api/instance/abuse/abr_3", `{"action":"suspend","note":"phishing kit"}`)
	var susp, why string
	db.QueryRow(`SELECT coalesce(suspended_at, ''), coalesce(suspended_reason, '') FROM organisations WHERE id = 1`).Scan(&susp, &why)
	if susp == "" || why != "phishing kit" || changed["team"] != 1 {
		t.Fatalf("not suspended: %q %q", susp, why)
	}
	_, out = call("GET", "/api/instance/abuse?state=actioned", "")
	if got := out["targets"].([]any); len(got) != 2 || got[0].(map[string]any)["status"] != "suspended" {
		t.Fatalf("actioned list: %v", out)
	}
	// a mistake: restore brings the link, the page and the team back
	call("POST", "/api/instance/abuse/abr_1", `{"action":"restore"}`)
	call("POST", "/api/instance/abuse/abr_3", `{"action":"restore"}`)
	db.QueryRow(`SELECT status FROM links WHERE id = 'lnk_1'`).Scan(&status)
	db.QueryRow(`SELECT coalesce(taken_down_at, ''), (SELECT coalesce(suspended_at, '') FROM organisations WHERE id = 1) FROM status_pages WHERE id = 'sp_1'`).Scan(&down, &susp)
	if status != "active" || down != "" || susp != "" {
		t.Fatalf("restore: %s %q %q", status, down, susp)
	}
	if n, _ := call("POST", "/api/instance/abuse/abr_1", `{"action":"burn"}`); n != 400 {
		t.Fatal("unknown action")
	}
	admin = false
	if n, _ := call("GET", "/api/instance/abuse", ""); n != 403 {
		t.Fatal("only the operator")
	}
}
