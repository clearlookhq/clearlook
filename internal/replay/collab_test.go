package replay

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// SR-30: a link opens the recording without sign-in and hides who it was; a revoked or lapsed
// link is a 404 at once; comments, collections and the export all work.
func TestShareCommentsCollections(t *testing.T) {
	s, mux := setup(t)
	mig, err := os.ReadFile("../migrate/sqlite/0021_replay_collab.sql")
	mig2, _ := os.ReadFile("../migrate/sqlite/0022_replay_threads.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Meta.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT, name TEXT); INSERT INTO users (id, email, name) VALUES (7, 'a@b.test', 'Ada')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Meta.Exec(string(mig) + string(mig2)); err != nil {
		t.Fatal(err)
	}
	do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true,"sample_rate":1}`))
	now := time.Now().UnixMilli()
	raw, _ := json.Marshal([]map[string]any{
		{"type": 4, "timestamp": now, "data": map[string]any{"href": "https://shop.test/", "width": 1200, "height": 800}},
		{"type": 2, "timestamp": now + 10, "data": map[string]any{"node": map[string]any{"type": 0, "childNodes": []any{}}}},
		{"type": 3, "timestamp": now + 4000, "data": map[string]any{"source": 2, "type": 2}},
	})
	if code, b := do(t, mux, "POST", "/v1/r?k=pk_test&s="+sid+"&w=w1&q=0&t="+time.Now().UTC().Format(time.RFC3339Nano), bytes.NewReader(raw)); code != 200 {
		t.Fatalf("store: %d %s", code, b)
	}

	// a link that lasts a week
	code, b := do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/shares", strings.NewReader(`{"days":7}`))
	if code != 201 {
		t.Fatalf("share: %d %s", code, b)
	}
	var link struct{ ID, Token string }
	json.Unmarshal(b, &link)
	code, b = do(t, mux, "GET", "/api/r/"+link.Token, nil)
	if code != 200 || !strings.Contains(string(b), `"user_id":""`) || !strings.Contains(string(b), `"chunks":[{`) {
		t.Fatalf("open link: %d %s", code, b)
	}
	var d struct{ Chunks []struct{ File string } }
	json.Unmarshal(b, &d)
	if code, _ := do(t, mux, "GET", "/api/r/"+link.Token+"/chunks/"+d.Chunks[0].File, nil); code != 200 {
		t.Fatalf("chunk through link: %d", code)
	}
	if !s.LiveLink(t.Context(), link.Token) || s.LiveLink(t.Context(), "nope-nope-nope-nope") {
		t.Fatal("LiveLink")
	}
	// revoked: 404 straight away, for the data and the page
	if code, _ := do(t, mux, "DELETE", "/api/projects/1/replays/"+sid+"/shares/"+link.ID, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code, _ := do(t, mux, "GET", "/api/r/"+link.Token, nil); code != 404 {
		t.Fatalf("revoked link: %d", code)
	}
	if s.LiveLink(t.Context(), link.Token) {
		t.Fatal("revoked link still live")
	}
	// lapsed: 404 too
	_, b = do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/shares", strings.NewReader(`{"days":1}`))
	json.Unmarshal(b, &link)
	s.Meta.Exec(`UPDATE replay_shares SET expires_at = '2020-01-01T00:00:00.000Z' WHERE id = ?`, link.ID)
	if code, _ := do(t, mux, "GET", "/api/r/"+link.Token, nil); code != 404 {
		t.Fatalf("lapsed link: %d", code)
	}
	if code, _ := do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/shares", strings.NewReader(`{"days":-1}`)); code != 400 {
		t.Fatalf("bad expiry: %d", code)
	}

	// comments, in time order
	do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/comments", strings.NewReader(`{"at_ms":3000,"body":"Second"}`))
	do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/comments", strings.NewReader(`{"at_ms":1000,"body":"First"}`))
	if code, _ := do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/comments", strings.NewReader(`{"at_ms":1000,"body":"  "}`)); code != 400 {
		t.Fatalf("empty comment: %d", code)
	}
	_, b = do(t, mux, "GET", "/api/projects/1/replays/"+sid+"/comments", nil)
	var cs struct{ Comments []comment }
	json.Unmarshal(b, &cs)
	if len(cs.Comments) != 2 || cs.Comments[0].Body != "First" || cs.Comments[0].Author != "Ada" || !cs.Comments[0].Mine {
		t.Fatalf("comments: %s", b)
	}
	// a reply joins its comment's thread and moment; reactions count and know whose they are
	first := cs.Comments[0].ID
	_, b = do(t, mux, "POST", "/api/projects/1/replays/"+sid+"/comments", strings.NewReader(`{"at_ms":9999,"body":"Seen it","parent_id":"`+first+`"}`))
	var reply struct{ ID string }
	json.Unmarshal(b, &reply)
	if code, _ := do(t, mux, "PUT", "/api/projects/1/replays/"+sid+"/comments/"+first+"/reactions/👍", nil); code != 200 {
		t.Fatalf("react: %d", code)
	}
	if code, _ := do(t, mux, "PUT", "/api/projects/1/replays/"+sid+"/comments/"+first+"/reactions/💩", nil); code != 400 {
		t.Fatalf("odd reaction: %d", code)
	}
	_, b = do(t, mux, "GET", "/api/projects/1/replays/"+sid+"/comments", nil)
	json.Unmarshal(b, &cs)
	var got *comment
	for i := range cs.Comments {
		if cs.Comments[i].ID == reply.ID {
			got = &cs.Comments[i]
		}
	}
	if got == nil || got.Parent != first || got.At != 1000 || len(cs.Comments[0].Reactions) != 1 || !cs.Comments[0].Reactions[0].Mine {
		t.Fatalf("thread: %s", b)
	}
	// deleting a comment takes its replies
	do(t, mux, "DELETE", "/api/projects/1/replays/"+sid+"/comments/"+first, nil)
	_, b = do(t, mux, "GET", "/api/projects/1/replays/"+sid+"/comments", nil)
	json.Unmarshal(b, &cs)
	if len(cs.Comments) != 1 {
		t.Fatalf("after delete: %s", b)
	}
	cs.Comments = append([]comment{{}}, cs.Comments...)
	if code, _ := do(t, mux, "DELETE", "/api/projects/1/replays/"+sid+"/comments/"+cs.Comments[1].ID, nil); code != 200 {
		t.Fatalf("delete comment: %d", code)
	}

	// a collection, and the list filtered by it
	_, b = do(t, mux, "POST", "/api/projects/1/replay-collections", strings.NewReader(`{"name":"Checkout bugs"}`))
	var col struct{ ID string }
	json.Unmarshal(b, &col)
	if code, _ := do(t, mux, "POST", "/api/projects/1/replay-collections", strings.NewReader(`{"name":"checkout BUGS"}`)); code != 409 {
		t.Fatalf("duplicate name: %d", code)
	}
	_, b = do(t, mux, "GET", "/api/projects/1/replays?collection="+col.ID, nil)
	if strings.Contains(string(b), sid) {
		t.Fatalf("empty collection lists it: %s", b)
	}
	if code, _ := do(t, mux, "PUT", "/api/projects/1/replay-collections/"+col.ID+"/items/"+sid, nil); code != 200 {
		t.Fatalf("add: %d", code)
	}
	_, b = do(t, mux, "GET", "/api/projects/1/replays?collection="+col.ID, nil)
	if !strings.Contains(string(b), sid) {
		t.Fatalf("collection misses it: %s", b)
	}
	_, b = do(t, mux, "GET", "/api/projects/1/replay-collections?session="+sid, nil)
	if !strings.Contains(string(b), `"count":1`) || !strings.Contains(string(b), col.ID) {
		t.Fatalf("collections: %s", b)
	}

	// the export: one JSON file with every event and the comment
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/projects/1/replays/"+sid+"/export", nil))
	var ex struct {
		Format   string
		Events   []map[string]any
		Comments []comment
	}
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") || json.Unmarshal(w.Body.Bytes(), &ex) != nil {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	if ex.Format != "rrweb" || len(ex.Events) != 3 || len(ex.Comments) != 0 {
		t.Fatalf("export content: %+v", ex)
	}

	// deleting the recording takes its comments and collection places with it
	do(t, mux, "DELETE", "/api/projects/1/replays/"+sid, nil)
	var n int
	s.Meta.QueryRow(`SELECT (SELECT count(*) FROM replay_comments) + (SELECT count(*) FROM replay_collection_items) + (SELECT count(*) FROM replay_shares)`).Scan(&n)
	if n != 0 {
		t.Fatalf("left behind: %d", n)
	}
	_ = http.StatusOK
}
