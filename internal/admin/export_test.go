package admin

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

func TestTeamExport(t *testing.T) {
	e := setup(t)
	e.api.DataDir = t.TempDir()
	db := e.api.db()
	db.Exec(`INSERT INTO monitors (id, project_id, name, type, target, interval_s, timeout_ms, created_at, updated_at) VALUES ('mon_1', 1, 'Site', 'http', 'https://acme.test', 60, 10000, '2026-01-01', '2026-01-01')`)
	db.Exec(`INSERT INTO notify_channels (id, project_id, kind, name, secret_enc, created_at, updated_at) VALUES ('nch_1', 1, 'webhook', 'Hook', x'736563726574', '2026-01-01', '2026-01-01')`)
	if _, err := e.ev.DB().Exec(`INSERT INTO events (id, project_id, event, timestamp, device_id) VALUES (uuid(), 1, '$pageview', now(), 'd1'), (uuid(), 1, 'signup', now(), 'd1'), (uuid(), 99, 'other team', now(), 'd2')`); err != nil {
		t.Fatal(err)
	}

	if code, _ := e.do("POST", "/api/orgs/1/exports", 3, "", nil); code != 403 {
		t.Fatalf("a member cannot export: %d", code)
	}
	code, out := e.do("POST", "/api/orgs/1/exports", 2, "", nil)
	if code != 202 {
		t.Fatalf("start: %d %v", code, out)
	}
	id := out["id"].(string)
	var status string
	for i := 0; i < 100 && status != "done"; i++ {
		time.Sleep(50 * time.Millisecond)
		_, list := e.do("GET", "/api/orgs/1/exports", 1, "", nil)
		status = list["exports"].([]any)[0].(map[string]any)["status"].(string)
		if status == "failed" {
			t.Fatalf("failed: %v", list)
		}
	}
	if status != "done" {
		t.Fatal("export never finished")
	}
	r := httptest.NewRequest("GET", "/api/orgs/1/exports/"+id+"/download", nil)
	r.AddCookie(&http.Cookie{Name: auth.Cookie, Value: e.tok[1]})
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("download %d", w.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
	}
	for _, want := range []string{"README.txt", "team/members.jsonl", "settings/projects.jsonl", "settings/monitors.jsonl", "settings/notify_channels.jsonl", "events/project-1/events.csv.gz"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %s (have %d files)", want, len(got))
		}
	}
	if !strings.Contains(got["team/members.jsonl"], "u1@example.test") || strings.Contains(got["team/members.jsonl"], "password") {
		t.Errorf("members: %s", got["team/members.jsonl"])
	}
	if strings.Contains(got["settings/notify_channels.jsonl"], "secret") || !strings.Contains(got["settings/monitors.jsonl"], "acme.test") {
		t.Errorf("secrets leaked or monitors missing: %s", got["settings/notify_channels.jsonl"])
	}
	for name, body := range got {
		if strings.Contains(body, "key_hash") || strings.Contains(body, "password_hash") {
			t.Errorf("%s holds a secret column", name)
		}
	}
	if _, ok := got["events/project-99/events.csv.gz"]; ok {
		t.Error("another team's events were exported")
	}
}
