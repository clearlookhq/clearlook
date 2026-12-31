package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// small things go to General and no channel; important ones to Inbox and email; read, archive,
// and a reopened alert comes back unread; someone outside the team sees nothing
func TestInbox(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme'), (2, 'Other', 'other')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (5, 1, 'Site')`,
		`INSERT INTO users (id, email, name) VALUES (7, 'a@example.test', 'A'), (8, 'b@example.test', 'B')`,
		`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (7, 1, (SELECT id FROM roles WHERE name = 'owner' AND organisation_id IS NULL)), (8, 2, (SELECT id FROM roles WHERE name = 'owner' AND organisation_id IS NULL))`,
		`INSERT INTO notify_channels (id, project_id, kind, name, config_json, min_severity, created_at, updated_at) VALUES ('ch_1', 5, 'email', 'Team', '{}', 'warning', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	h := &Hub{Meta: meta}
	mux := http.NewServeMux()
	uid := int64(7)
	h.MountInbox(mux, func(f http.HandlerFunc) http.HandlerFunc { return f }, func(*http.Request) int64 { return uid })
	call := func(method, path, body string) map[string]any {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return out
	}
	items := func(tab string) []any { return call("GET", "/api/inbox?tab="+tab, "")["items"].([]any) }

	h.Emit(ctx, Signal{ProjectID: 5, Source: "errors", DedupKey: "small", Severity: "info", Firing: true, Title: "TypeError in test"})
	h.Emit(ctx, Signal{ProjectID: 5, Source: "errors", DedupKey: "big", Severity: "warning", Firing: true, Title: "Crash on checkout", Link: "/p/5/errors/x"})
	var queued int
	db.QueryRow(`SELECT count(*) FROM notifications`).Scan(&queued)
	if queued != 1 {
		t.Fatalf("%d deliveries queued, want only the important one", queued)
	}
	in, gen := items("inbox"), items("general")
	if len(in) != 1 || len(gen) != 1 || in[0].(map[string]any)["title"] != "Crash on checkout" || in[0].(map[string]any)["link"] != "/p/5/errors/x" {
		t.Fatalf("inbox %v general %v", in, gen)
	}
	unread := call("GET", "/api/inbox", "")["unread"].(map[string]any)
	if unread["inbox"] != 1.0 || unread["general"] != 1.0 {
		t.Fatalf("unread %v", unread)
	}

	// mark all read in General; archive the crash
	call("POST", "/api/inbox/read", `{"all":true,"tab":"general"}`)
	id := in[0].(map[string]any)["id"].(string)
	call("POST", "/api/inbox/archive", `{"ids":["`+id+`"],"archived":true}`)
	if len(items("inbox")) != 0 || len(items("archived")) != 1 || items("general")[0].(map[string]any)["unread"] != false {
		t.Fatal("read or archive did not stick")
	}

	// fixed, then back: it returns to Inbox, unread
	h.Emit(ctx, Signal{ProjectID: 5, DedupKey: "big", Firing: false})
	h.Emit(ctx, Signal{ProjectID: 5, Source: "errors", DedupKey: "big", Severity: "warning", Firing: true, Title: "Crash on checkout"})
	if back := items("inbox"); len(back) != 1 || back[0].(map[string]any)["unread"] != true {
		t.Fatalf("reopened alert not back unread: %v", back)
	}

	// someone from another team sees none of it, and cannot mark it
	uid = 8
	if len(items("inbox"))+len(items("general"))+len(items("archived")) != 0 {
		t.Fatal("another team sees this project's notifications")
	}
	call("POST", "/api/inbox/archive", `{"ids":["`+id+`"],"archived":true}`)
	var stray int
	db.QueryRow(`SELECT count(*) FROM inbox_state WHERE user_id = 8`).Scan(&stray)
	if stray != 0 {
		t.Fatal("an outsider marked another team's alert")
	}
}
