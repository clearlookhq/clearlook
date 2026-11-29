package cohorts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestCohortLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'O', 'o')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Site')`)
	now := time.Now()
	var rows []store.Event
	add := func(user string, name string, at time.Time, props map[string]any) {
		if props == nil {
			props = map[string]any{}
		}
		rows = append(rows, store.Event{ID: uuid.NewString(), Event: name, Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(), DeviceID: "d-" + user, UserID: user,
			SessionID: "s-" + user, TrackingMode: "identified", Properties: props, AccountIDs: map[string]string{}})
	}
	add("ana", "$identify", now.Add(-time.Hour), map[string]any{"$set": map[string]any{"email": "Ana@Shop.test", "plan": "Pro"}})
	add("ana", "purchase", now.Add(-time.Hour), nil)
	add("ben", "$identify", now.Add(-time.Hour), map[string]any{"$set": map[string]any{"email": "ben@shop.test", "plan": "Free"}})
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	s := &Service{Meta: db, Events: ev.DB(), Who: func(*http.Request) int64 { return 0 }}
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(method, path, body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	code, c := call("POST", "/api/projects/1/cohorts", `{"name":"Pro buyers","kind":"dynamic","def":{"match":"all","rules":[{"type":"has","key":"plan","op":"is","value":"Pro"},{"type":"did","event":"purchase","op":"at_least","count":1}]}}`)
	if code != 201 {
		t.Fatalf("create: %d %v", code, c)
	}
	id := int64(c["id"].(float64))
	for i := 0; i < 50; i++ {
		_, c = call("GET", fmt.Sprintf("/api/projects/1/cohorts/%d", id), "")
		if c["status"] != "calculating" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if c["status"] != "ready" || c["members"].(float64) != 1 {
		t.Fatalf("dynamic: %v", c)
	}

	// a cohort cannot include itself
	if code, _ := call("PATCH", fmt.Sprintf("/api/projects/1/cohorts/%d", id), fmt.Sprintf(`{"def":{"rules":[{"type":"cohort","cohort":%d}]}}`, id)); code != 400 {
		t.Fatalf("self reference: %d", code)
	}

	// static from pasted emails: the email finds its person, case aside
	code, c = call("POST", "/api/projects/1/cohorts", `{"name":"Beta list","kind":"static","members":["ana@shop.test","ben@shop.test","stranger"]}`)
	if code != 201 || c["members"].(float64) != 3 {
		t.Fatalf("static: %d %v", code, c)
	}
	sid := int64(c["id"].(float64))
	_, m := call("GET", fmt.Sprintf("/api/projects/1/cohorts/%d/members", sid), "")
	got := fmt.Sprint(m["members"])
	if !strings.Contains(got, "ana") || !strings.Contains(got, "ben") {
		t.Fatalf("members: %v", got)
	}
	_, mine := call("GET", "/api/projects/1/cohorts?person=ana", "")
	if n := len(mine["cohorts"].([]any)); n != 2 {
		t.Fatalf("ana is in %d cohorts, want 2", n)
	}

	// a restart never leaves one calculating
	db.Exec(`UPDATE cohorts SET status = 'calculating' WHERE id = ?`, id)
	rctx, cancel := context.WithCancel(ctx)
	go s.Run(rctx)
	time.Sleep(150 * time.Millisecond)
	cancel()
	_, c = call("GET", fmt.Sprintf("/api/projects/1/cohorts/%d", id), "")
	if c["status"] != "error" {
		t.Fatalf("after restart: %v", c["status"])
	}
}
