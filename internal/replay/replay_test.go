package replay

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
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

	_ "modernc.org/sqlite"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

const sid = "019a8f2e-1c2b-7d3e-8f40-123456789abc"

func setup(t *testing.T) (*Service, *http.ServeMux) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	es, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { es.Close() })
	meta, err := sql.Open("sqlite", filepath.Join(dir, "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	if _, err := meta.Exec(`CREATE TABLE projects (id INTEGER PRIMARY KEY, settings TEXT NOT NULL DEFAULT '{}', updated_at TEXT, timezone TEXT NOT NULL DEFAULT 'UTC'); INSERT INTO projects (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	s := &Service{Meta: meta, Events: es.DB(), Dir: filepath.Join(dir, "replays"), Project: func(r *http.Request, key string) (int64, error) {
		if key == "pk_test" {
			return 1, nil
		}
		return 0, nil
	}}
	mux := http.NewServeMux()
	s.Register(mux)
	open := func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }
	s.Mount(mux, open, func(*http.Request) int64 { return 7 }, func(*http.Request) string { return "admin" })
	return s, mux
}

func do(t *testing.T, mux *http.ServeMux, method, url string, body io.Reader) (int, []byte) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, url, body))
	return w.Code, w.Body.Bytes()
}

func gz(b []byte) []byte {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	z.Write(b)
	z.Close()
	return out.Bytes()
}

func TestReplayEndToEnd(t *testing.T) {
	s, mux := setup(t)
	now := time.Now().UnixMilli()
	chunk := []map[string]any{
		{"type": 4, "timestamp": now, "data": map[string]any{"href": "https://shop.test/pricing?plan=*", "width": 1200, "height": 800}},
		{"type": 2, "timestamp": now + 10, "data": map[string]any{"node": map[string]any{"type": 0, "childNodes": []any{}}}},
		{"type": 3, "timestamp": now + 1000, "data": map[string]any{"source": 2, "type": 2, "id": 5, "x": 10, "y": 20}},
		{"type": 3, "timestamp": now + 2000, "data": map[string]any{"source": 5, "text": "****", "id": 9}},
		{"type": 6, "timestamp": now + 2500, "data": map[string]any{"plugin": "console", "payload": map[string]any{"level": "error", "args": []string{"boom"}}}},
		{"type": 5, "timestamp": now + 3000, "data": map[string]any{"tag": "frustration", "payload": map[string]any{"kind": "rage"}}},
	}
	raw, _ := json.Marshal(chunk)
	url := "/v1/r?k=pk_test&s=" + sid + "&w=abc123&q=0&t=" + time.Now().UTC().Format(time.RFC3339Nano)

	// replay off: refused, so a browser stops sending
	if code, _ := do(t, mux, "POST", url+"&z=1", bytes.NewReader(gz(raw))); code != 403 {
		t.Fatalf("off: %d", code)
	}
	// the SDK reads the rules
	if code, b := do(t, mux, "GET", "/v1/c?key=pk_test", nil); code != 200 || !strings.Contains(string(b), `"enabled":false`) {
		t.Fatalf("config: %d %s", code, b)
	}
	// turn it on; an unknown setting and an out-of-range value are refused
	if code, _ := do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabeld":true}`)); code != 400 {
		t.Fatalf("typo accepted: %d", code)
	}
	if code, _ := do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"retention_days":0}`)); code != 400 {
		t.Fatalf("0 days accepted: %d", code)
	}
	if code, b := do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true,"sample_rate":0.5}`)); code != 200 {
		t.Fatalf("enable: %d %s", code, b)
	}
	if code, b := do(t, mux, "GET", "/v1/c?key=pk_test", nil); code != 200 || !strings.Contains(string(b), `"sample_rate":0.5`) {
		t.Fatalf("config after: %d %s", code, b)
	}
	// bad key, bad session id
	if code, _ := do(t, mux, "POST", strings.Replace(url, "pk_test", "pk_nope", 1), bytes.NewReader(raw)); code != 401 {
		t.Fatalf("bad key: %d", code)
	}
	if code, _ := do(t, mux, "POST", strings.Replace(url, sid, "not-a-uuid", 1), bytes.NewReader(raw)); code != 400 {
		t.Fatalf("bad sid: %d", code)
	}
	// a gzipped chunk is stored; the same chunk again is idempotent
	for i := 0; i < 2; i++ {
		if code, b := do(t, mux, "POST", url+"&z=1", bytes.NewReader(gz(raw))); code != 200 || !strings.Contains(string(b), `"ok":true`) {
			t.Fatalf("store %d: %d %s", i, code, b)
		}
	}
	// a second chunk, plain JSON, in the same window
	raw2, _ := json.Marshal([]map[string]any{{"type": 3, "timestamp": now + 9000, "data": map[string]any{"source": 2, "type": 2}}})
	if code, _ := do(t, mux, "POST", strings.Replace(url, "q=0", "q=1", 1), bytes.NewReader(raw2)); code != 200 {
		t.Fatalf("chunk 2: %d", code)
	}

	// the list, from rows only
	code, b := do(t, mux, "GET", "/api/projects/1/replays", nil)
	if code != 200 {
		t.Fatalf("list: %d %s", code, b)
	}
	var list struct {
		Recordings []session `json:"recordings"`
	}
	json.Unmarshal(b, &list)
	if len(list.Recordings) != 1 {
		t.Fatalf("recordings: %s", b)
	}
	x := list.Recordings[0]
	if x.Clicks != 2 || x.Keys != 1 || x.Errors != 1 || x.Rage != 1 || !x.Snapshot || x.Chunks != 2 || x.FirstURL != "https://shop.test/pricing?plan=*" || x.Duration != 9000 {
		t.Fatalf("counts: %+v", x)
	}
	// filters
	for q, want := range map[string]int{"errors=1": 1, "frustrated=1": 1, "url=pricing": 1, "url=checkout": 0, "min_duration=60000": 0} {
		_, b := do(t, mux, "GET", "/api/projects/1/replays?"+q, nil)
		var l struct{ Recordings []session }
		json.Unmarshal(b, &l)
		if len(l.Recordings) != want {
			t.Fatalf("%s: got %d want %d (%s)", q, len(l.Recordings), want, b)
		}
	}

	// the detail names the chunks; each reads back as the events that were sent
	code, b = do(t, mux, "GET", "/api/projects/1/replays/"+sid, nil)
	if code != 200 {
		t.Fatalf("detail: %d %s", code, b)
	}
	var d struct {
		Chunks []struct{ File string } `json:"chunks"`
	}
	json.Unmarshal(b, &d)
	if len(d.Chunks) != 2 {
		t.Fatalf("chunks: %s", b)
	}
	code, b = do(t, mux, "GET", "/api/projects/1/replays/"+sid+"/chunks/"+d.Chunks[0].File, nil)
	var back []map[string]any
	if code != 200 || json.Unmarshal(b, &back) != nil || len(back) != len(chunk) {
		t.Fatalf("chunk read: %d %s", code, b)
	}
	// a path that no row names is never served
	if code, _ := do(t, mux, "GET", "/api/projects/1/replays/"+sid+"/chunks/..%2F..%2Fmeta.db", nil); code != 404 {
		t.Fatalf("traversal: %d", code)
	}

	// the byte budget stops a runaway session
	s.mu.Lock()
	s.budget["1/"+sid] = sessionBudget
	s.mu.Unlock()
	if code, b := do(t, mux, "POST", strings.Replace(url, "q=0", "q=2", 1), bytes.NewReader(raw2)); code != 200 || !strings.Contains(string(b), "budget_exceeded") {
		t.Fatalf("budget: %d %s", code, b)
	}

	// delete: folder and rows go
	if code, _ := do(t, mux, "DELETE", "/api/projects/1/replays/"+sid, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "1", sid)); !os.IsNotExist(err) {
		t.Fatalf("folder left: %v", err)
	}
	_, b = do(t, mux, "GET", "/api/projects/1/replays", nil)
	if !strings.Contains(string(b), `"recordings":[]`) {
		t.Fatalf("after delete: %s", b)
	}
}

func TestClockSkew(t *testing.T) {
	_, mux := setup(t)
	do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true}`))
	// the browser's clock is three days behind; the server's wins
	behind := time.Now().Add(-72 * time.Hour)
	raw, _ := json.Marshal([]map[string]any{{"type": 4, "timestamp": behind.UnixMilli(), "data": map[string]any{"href": "https://a.test/"}}})
	url := "/v1/r?k=pk_test&s=" + sid + "&w=w1&q=0&t=" + behind.UTC().Format(time.RFC3339Nano)
	if code, b := do(t, mux, "POST", url, bytes.NewReader(raw)); code != 200 {
		t.Fatalf("store: %d %s", code, b)
	}
	_, b := do(t, mux, "GET", "/api/projects/1/replays", nil)
	var l struct{ Recordings []session }
	json.Unmarshal(b, &l)
	if len(l.Recordings) != 1 || time.Since(l.Recordings[0].Start) > time.Minute {
		t.Fatalf("not corrected: %s", b)
	}
}

func TestHeatmaps(t *testing.T) {
	svc, mux := setup(t)
	svc.Meta.Exec(`UPDATE projects SET timezone = 'Africa/Lagos' WHERE id = 1`)
	post := func(body string) int {
		code, _ := do(t, mux, "POST", "/v1/h?key=pk_test", strings.NewReader(body))
		return code
	}
	// two desktop visits and one phone visit to /pricing; one click inside a dialog
	if c := post(`{"path":"/pricing","vw":1440,"dw":1440,"dh":3000,"depth":0.5,"layout":[{"k":"heading","x":40,"y":20,"w":600,"h":48},{"k":"secret","x":1,"y":1,"w":1,"h":1}],"clicks":[{"x":0.5,"y":400,"s":"#buy","a":"  Buy\n now  "},{"x":0.5,"y":402,"s":"#buy","t":"Payslip Amina"},{"x":0.5,"y":403,"s":"#buy"},{"x":0.2,"y":1200,"s":"a:nth-of-type(2)"}]}`); c != 200 {
		t.Fatalf("post: %d", c)
	}
	post(`{"path":"/pricing","vw":1500,"dw":1500,"dh":3000,"depth":1,"clicks":[{"x":0.5,"y":405,"s":"#buy"},{"x":0.6,"y":300,"s":"#ok","l":"#signup"}]}`)
	post(`{"path":"/pricing","vw":390,"dw":390,"dh":6000,"depth":0.2,"clicks":[{"x":0.5,"y":900,"s":"#buy"}]}`)
	post(`{"path":"/","vw":1440,"dh":2000,"depth":0.9,"clicks":[]}`)
	// junk is refused
	if c := post(`{"path":"pricing","vw":1440}`); c != 400 {
		t.Fatalf("junk: %d", c)
	}
	code, b := do(t, mux, "GET", "/api/projects/1/heatmaps?bucket=desktop&path=/pricing", nil)
	if code != 200 {
		t.Fatalf("get: %d %s", code, b)
	}
	var h struct {
		Pages []struct {
			Path          string
			Clicks, Views int64
		}
		Points []struct {
			X float64
			Y int
			N int64
		}
		Elements []struct {
			Selector string
			N        int64
			Text     string
		}
		Layout *struct {
			Boxes []struct{ K string }
		}
		Layers []struct {
			Selector string
			N        int64
		}
		Reach    []float64
		Views    int64
		Clicks   int64
		When     [][]int64
		Timezone string
	}
	json.Unmarshal(b, &h)
	if h.Timezone != "Africa/Lagos" {
		t.Fatalf("timezone %q", h.Timezone)
	}
	// the week grid holds the same 4 clicks
	week := int64(0)
	for _, d := range h.When {
		for _, n := range d {
			week += n
		}
	}
	if len(h.When) != 7 || len(h.When[0]) != 24 || week != 5 {
		t.Fatalf("when %v", h.When)
	}
	// the dialog click is in its own layer, so the page layer has 5 clicks, 4 on #buy, in one 8 px row
	if h.Clicks != 5 || h.Views != 2 || len(h.Elements) == 0 || h.Elements[0].Selector != "#buy" || h.Elements[0].N != 4 || h.Elements[0].Text != "Buy now" || strings.Contains(fmt.Sprint(h), "Amina") || h.Layout == nil || len(h.Layout.Boxes) != 1 {
		t.Fatalf("clicks %d views %d elements %+v", h.Clicks, h.Views, h.Elements)
	}
	if h.Points[0].N != 4 || h.Points[0].Y != 400 {
		t.Fatalf("grid: %+v", h.Points)
	}
	if len(h.Layers) != 1 || h.Layers[0].Selector != "#signup" {
		t.Fatalf("layers: %+v", h.Layers)
	}
	// both desktop views reached the top and half way; one reached the bottom
	if h.Reach[0] != 1 || h.Reach[10] != 1 || h.Reach[20] != 0.5 {
		t.Fatalf("reach: %v", h.Reach)
	}
	if len(h.Pages) != 2 || h.Pages[0].Path != "/pricing" {
		t.Fatalf("pages: %+v", h.Pages)
	}
	// the dialog layer on its own
	_, b = do(t, mux, "GET", "/api/projects/1/heatmaps?bucket=desktop&path=/pricing&layer=%23signup", nil)
	json.Unmarshal(b, &h)
	if h.Clicks != 1 {
		t.Fatalf("layer clicks: %d", h.Clicks)
	}
	// phones are their own map
	_, b = do(t, mux, "GET", "/api/projects/1/heatmaps?bucket=mobile&path=/pricing", nil)
	json.Unmarshal(b, &h)
	if h.Clicks != 1 || h.Views != 1 {
		t.Fatalf("mobile: %d %d", h.Clicks, h.Views)
	}
	// turned off: nothing is taken
	do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"heatmaps":false}`))
	if c := post(`{"path":"/pricing","vw":1440,"depth":0.5,"clicks":[]}`); c != 403 {
		t.Fatalf("off: %d", c)
	}
}

func TestHeatmapBackdrop(t *testing.T) {
	_, mux := setup(t)
	do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true}`))
	now := time.Now().UnixMilli()
	raw, _ := json.Marshal([]map[string]any{
		{"type": 4, "timestamp": now, "data": map[string]any{"href": "https://shop.test/pricing#*", "width": 1440, "height": 900}},
		{"type": 2, "timestamp": now + 5, "data": map[string]any{"node": map[string]any{"type": 0, "childNodes": []any{}}}},
	})
	do(t, mux, "POST", "/v1/r?k=pk_test&s="+sid+"&w=w1&q=0&t="+time.Now().UTC().Format(time.RFC3339Nano), bytes.NewReader(raw))
	do(t, mux, "POST", "/v1/h?key=pk_test", strings.NewReader(`{"path":"/pricing","vw":1440,"dh":2000,"depth":0.5,"clicks":[{"x":0.5,"y":100,"s":"#a"}]}`))
	_, b := do(t, mux, "GET", "/api/projects/1/heatmaps?path=/pricing", nil)
	if !strings.Contains(string(b), `"backdrop":{"file"`) || !strings.Contains(string(b), sid) {
		t.Fatalf("no backdrop: %s", b)
	}
}

// the free server's limits: new recordings past the month's cap are told to stop (a recording
// already started keeps going), and recordings are kept at most MaxRetentionDays
func TestFreeServerLimits(t *testing.T) {
	s, mux := setup(t)
	s.MonthlyCap, s.MaxRetentionDays = 2, 14
	if code, b := do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true,"retention_days":30}`)); code != 400 || !strings.Contains(string(b), "up to 14 days") {
		t.Fatalf("30 days on the free server: %d %s", code, b)
	}
	if code, b := do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true,"retention_days":14}`)); code != 200 {
		t.Fatalf("enable: %d %s", code, b)
	}
	if r, _ := s.RulesFor(context.Background(), 1); r.RetentionDays != 14 {
		t.Fatalf("retention %d", r.RetentionDays)
	}
	now := time.Now().UnixMilli()
	raw, _ := json.Marshal([]map[string]any{
		{"type": 4, "timestamp": now, "data": map[string]any{"href": "https://shop.test/", "width": 1200, "height": 800}},
		{"type": 3, "timestamp": now + 1000, "data": map[string]any{"source": 2, "type": 2, "id": 5, "x": 10, "y": 20}},
	})
	send := func(session string, seq int) string {
		_, b := do(t, mux, "POST", fmt.Sprintf("/v1/r?k=pk_test&s=%s&w=abc123&q=%d&t=%s", session, seq, time.Now().UTC().Format(time.RFC3339Nano)), bytes.NewReader(raw))
		return string(b)
	}
	ids := []string{"0190b5c2-7f3e-7c1a-9b2d-3e4f5a6b7c01", "0190b5c2-7f3e-7c1a-9b2d-3e4f5a6b7c02", "0190b5c2-7f3e-7c1a-9b2d-3e4f5a6b7c03"}
	for _, id := range ids[:2] {
		if b := send(id, 0); strings.Contains(b, "stop") {
			t.Fatalf("within the cap: %s", b)
		}
	}
	if b := send(ids[2], 0); !strings.Contains(b, "monthly_cap") {
		t.Fatalf("a third recording with a cap of 2: %s", b)
	}
	if b := send(ids[0], 1); strings.Contains(b, "stop") {
		t.Fatalf("a recording already started was cut off: %s", b)
	}
}

func TestHeatmapAttention(t *testing.T) {
	_, mux := setup(t)
	post := func(body string) {
		if code, _ := do(t, mux, "POST", "/v1/h?key=pk_test", strings.NewReader(body)); code != 200 {
			t.Fatalf("post: %d", code)
		}
	}
	// two views: the top twentieth on screen 10 s and 20 s; the last one only in the second view
	a := `[10,8,6,4,2,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]`
	b := `[20,8,6,4,2,0,0,0,0,0,0,0,0,0,0,0,0,0,0,9000]`
	post(`{"path":"/guide","vw":1440,"dh":3000,"depth":0.3,"clicks":[],"att":` + a + `}`)
	post(`{"path":"/guide","vw":1440,"dh":3000,"depth":1,"clicks":[],"att":` + b + `}`)
	post(`{"path":"/guide","vw":1440,"dh":3000,"depth":0.5,"clicks":[],"att":[1,2]}`) // not 20 numbers: no attention
	_, body := do(t, mux, "GET", "/api/projects/1/heatmaps?bucket=desktop&path=/guide", nil)
	var h struct {
		Attention      []float64
		AttentionViews int64 `json:"attention_views"`
		Views          int64
	}
	json.Unmarshal(body, &h)
	if h.AttentionViews != 2 || len(h.Attention) != 20 || h.Attention[0] != 15 || h.Attention[1] != 8 || h.Attention[19] != 1800 {
		t.Fatalf("attention: %+v", h)
	}
	if h.Views != 3 {
		t.Fatalf("views: %d (attention rows must not count as views)", h.Views)
	}
}
