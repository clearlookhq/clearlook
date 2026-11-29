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

// The flow end to end against a stand-in model: a setup naming an unknown event goes back once,
// the corrected one runs, and the sentence is written from the totals, which never carry a
// person's rows.
func TestAsk(t *testing.T) {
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
	db.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'Site', 'Africa/Lagos')`)
	db.Exec(`INSERT INTO event_definitions (project_id, event, description, updated_at) VALUES (1, 'signed_up', 'Someone makes an account.', 'x')`)
	now := time.Now()
	var rows []store.Event
	for i := 0; i < 40; i++ {
		name := "$pageview"
		if i%4 == 0 {
			name = "signed_up"
		}
		at := now.Add(-time.Duration(i) * 6 * time.Hour).UnixMilli()
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", i), Event: name, Timestamp: at, ReceivedAt: at, DeviceID: fmt.Sprint("d", i%9),
			Properties: map[string]any{"email": "secret@example.com"}, AccountIDs: map[string]string{}})
	}
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}

	var calls []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, string(b))
		var reply string
		switch len(calls) {
		case 1:
			reply = `{"kind":"trends","title":"Sign ups","def":{"series":[{"event":"signup_completed","math":"total"}],"preset":"30d","interval":"day","breakdown":"none"}}`
		case 2:
			reply = "```json\n" + `{"kind":"trends","title":"Sign ups each day","def":{"series":[{"event":"signed_up","math":"total"}],"preset":"7d","interval":"hour","breakdown":"none"}}` + "\n```"
		default:
			reply = "You had 3 sign ups in the last 7 days."
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": reply}}}})
	}))
	defer model.Close()
	os.Setenv("AI_BASE_URL", model.URL)
	os.Setenv("AI_MODEL", "stand-in")
	defer os.Unsetenv("AI_BASE_URL")
	defer os.Unsetenv("AI_MODEL")

	var ranSpec map[string]any
	s := &Service{Meta: db, Events: ev.DB(), Admin: func(*http.Request) bool { return true }, UserID: func(*http.Request) int64 { return 1 },
		Run: func(ctx context.Context, pid int64, raw json.RawMessage) (any, error) {
			json.Unmarshal(raw, &ranSpec)
			return [][]map[string]any{{{"t": "2026-11-20", "value": 2}, {"t": "2026-11-21", "value": 1}}}, nil
		}}
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }, func(h http.HandlerFunc) http.HandlerFunc { return h })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/projects/1/ask", strings.NewReader(`{"question":"how many sign ups this week?"}`)))
	if rec.Code != 200 {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	var a Answer
	json.Unmarshal(rec.Body.Bytes(), &a)
	if a.Kind != "trends" || a.Answer != "You had 3 sign ups in the last 7 days." {
		t.Fatalf("answer: %+v", a)
	}
	if len(calls) != 3 || !strings.Contains(calls[1], "is not one this project has received") {
		t.Fatalf("expected one correction round: %d calls", len(calls))
	}
	if !strings.Contains(calls[0], "Someone makes an account.") || !strings.Contains(calls[0], "Africa/Lagos") {
		t.Fatal("the schema prompt lacks descriptions or the time zone")
	}
	for _, c := range calls {
		if strings.Contains(c, "secret@example.com") {
			t.Fatal("a person's property reached the model")
		}
	}
	if ranSpec["kind"] != "trends" || ranSpec["interval"] != "hour" {
		t.Fatalf("spec that ran: %+v", ranSpec)
	}
	if rg, _ := ranSpec["range"].(map[string]any); rg["timezone"] != "Africa/Lagos" {
		t.Fatalf("range: %+v", ranSpec["range"])
	}
}
