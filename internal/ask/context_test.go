package ask

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

func TestBusinessContext(t *testing.T) {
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
	db.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'Site', 'UTC')`)
	now := time.Now()
	var rows []store.Event
	for i, name := range []string{"$pageview", "project_created", "task_created", "task_created"} {
		at := now.Add(-time.Duration(i) * time.Hour).UnixMilli()
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", i), Event: name, Timestamp: at, ReceivedAt: at, DeviceID: "d1", Properties: map[string]any{}, AccountIDs: map[string]string{}})
	}
	ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows)

	var calls []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, string(b))
		reply := `{"kind":"none","reply":"no"}`
		if strings.Contains(string(b), "business brief") {
			reply = `{"brief":"**What it is**: a project tool.","activation":"project_created","return":"made_up_event"}`
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": reply}}}})
	}))
	defer model.Close()
	os.Setenv("AI_BASE_URL", model.URL)
	os.Setenv("AI_MODEL", "stand-in")
	defer os.Unsetenv("AI_BASE_URL")
	defer os.Unsetenv("AI_MODEL")

	s := &Service{Meta: db, Events: ev.DB(), Admin: func(*http.Request) bool { return true }, UserID: func(*http.Request) int64 { return 1 },
		Run: func(context.Context, int64, json.RawMessage) (any, error) { return nil, nil }}
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }, func(h http.HandlerFunc) http.HandlerFunc { return h })
	do := func(method, path, body string) (int, string) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}

	// a draft: the model's brief, and only events the project really has
	c, body := do("POST", "/api/projects/1/context/draft", "")
	if c != 200 || !strings.Contains(body, `"activation":"project_created"`) || !strings.Contains(body, `"return":""`) {
		t.Fatalf("draft: %d %s", c, body)
	}
	// nothing saved by a draft
	if c, body := do("GET", "/api/projects/1/context", ""); c != 200 || strings.Contains(body, "a project tool") {
		t.Fatalf("a draft was saved: %s", body)
	}
	if c, _ := do("PUT", "/api/projects/1/context", `{"brief":"x","activation":"nope"}`); c != 400 {
		t.Fatalf("an unknown event was accepted: %d", c)
	}
	if c, _ := do("PUT", "/api/projects/1/context", `{"brief":"`+strings.Repeat("a", 4001)+`"}`); c != 400 {
		t.Fatal("an over-long brief was accepted")
	}
	if c, body := do("PUT", "/api/projects/1/context", `{"brief":"**What it is**: Tandem, a project tool for small teams.","activation":"project_created","return":"task_created"}`); c != 200 {
		t.Fatalf("save: %d %s", c, body)
	}
	// every question now carries the brief and the key moments
	calls = nil
	do("POST", "/api/projects/1/ask", `{"question":"do people come back?"}`)
	if len(calls) == 0 || !strings.Contains(calls[0], "Tandem, a project tool") || !strings.Contains(calls[0], "Activation event: project_created") || !strings.Contains(calls[0], "Return event: task_created") {
		t.Fatalf("the prompt lacks the context: %v", calls)
	}
}
