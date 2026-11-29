package export

import (
	"bytes"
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
	"sync"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type plainSealer struct{}

func (plainSealer) Seal(s string) []byte { return []byte("sealed:" + s) }
func (plainSealer) Open(b []byte) (string, error) {
	return strings.TrimPrefix(string(b), "sealed:"), nil
}

type env struct {
	t      *testing.T
	ctx    context.Context
	meta   *sql.DB
	events *tiny.Events
	e      *Engine
	api    *API
	mux    *http.ServeMux
	s3     *httptest.Server
	s3cl   *minio.Client
	now    time.Time
}

// setup: project 1 with 3 events received at 10:00 on 20 Nov 2026 and one error; a fake S3 with bucket "copy"
func setup(t *testing.T) *env {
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
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name, settings) VALUES (1, 1, 'Shop', '{"site_url":"https://shop.example.com"}')`)
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	var rows []store.Event
	for i, name := range []string{"$pageview", "Signed up", "$pageview"} {
		rows = append(rows, store.Event{ID: fmt.Sprintf("00000000-0000-0000-0000-00000000000%d", i+1), Event: name, Timestamp: at + int64(i)*1000, ReceivedAt: at + int64(i)*1000,
			DeviceID: "d1", UserID: "ada", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{"plan": "pro", "secret_looking": "x"}})
	}
	if _, err := ev.Append(ctx, "b1", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	if err := ev.AppendErrors(ctx, "e1", []store.ErrorRow{{ID: "00000000-0000-0000-0000-0000000000e1", ProjectID: 1, Environment: "production", Timestamp: time.UnixMilli(at).UTC(), ReceivedAt: time.UnixMilli(at).UTC(), IssueID: "i1", Message: "boom", Frames: "[]", Properties: "{}"}}); err != nil {
		t.Fatal(err)
	}

	s3 := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	t.Cleanup(s3.Close)
	cl, _ := minio.New(strings.TrimPrefix(s3.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("k", "s", ""), Region: "us-east-1"})
	cl.MakeBucket(ctx, "copy", minio.MakeBucketOptions{})

	en := &env{t: t, ctx: ctx, meta: db, events: ev, s3: s3, s3cl: cl, now: time.Date(2026, 11, 20, 13, 0, 0, 0, time.UTC)}
	en.e = &Engine{Meta: db, Events: ev.DB(), Sealer: plainSealer{}, DataDir: dir, AllowLocal: true, NoDelay: true, Now: func() time.Time { return en.now }}
	en.api = &API{E: en.e, BaseURL: "https://stats.example.test", Person: func(h http.HandlerFunc) http.HandlerFunc { return h }, UserID: func(*http.Request) int64 { return 7 }}
	en.mux = http.NewServeMux()
	en.api.Mount(en.mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	return en
}

func (en *env) tick() {
	en.e.Idle(en.ctx)
	en.e.Tick(en.ctx)
	en.e.Idle(en.ctx)
}

func (en *env) call(method, path string, body any) (int, map[string]any) {
	en.t.Helper()
	var b bytes.Buffer
	if body != nil {
		json.NewEncoder(&b).Encode(body)
	}
	w := httptest.NewRecorder()
	en.mux.ServeHTTP(w, httptest.NewRequest(method, path, &b))
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (en *env) object(key string) []byte {
	en.t.Helper()
	o, err := en.s3cl.GetObject(en.ctx, "copy", key, minio.GetObjectOptions{})
	if err != nil {
		return nil
	}
	defer o.Close()
	b, _ := io.ReadAll(o)
	return b
}

func (en *env) addBucket(secret string) (int, map[string]any) {
	defer en.e.Idle(en.ctx)
	return en.call("POST", "/api/projects/1/destinations/bucket", map[string]any{"provider": "r2", "endpoint": en.s3.URL, "bucket": "copy", "region": "us-east-1", "access_key_id": "k", "secret_access_key": secret})
}

func TestSecretBoundToRow(t *testing.T) {
	s, _ := sealSecret(plainSealer{}, 1, "s3_key", "hunter2")
	if strings.Contains(string(s), "hunter2") {
		t.Fatal("secret stored in the clear")
	}
	if p, err := openSecret(plainSealer{}, 1, "s3_key", s); err != nil || p != "hunter2" {
		t.Fatalf("open: %q %v", p, err)
	}
	if _, err := openSecret(plainSealer{}, 2, "s3_key", s); err == nil {
		t.Fatal("a secret opened for another destination")
	}
}

func TestBucketExport(t *testing.T) {
	en := setup(t)
	// gofakes3 accepts any key, so a wrong one is shown by a bucket that does not exist
	if code, out := en.call("POST", "/api/projects/1/destinations/bucket", map[string]any{"provider": "r2", "endpoint": en.s3.URL, "bucket": "nope", "access_key_id": "k", "secret_access_key": "s"}); code != 422 || out["code"] != "test_write_failed" {
		t.Fatalf("bad bucket accepted: %d %v", code, out)
	}
	if code, _ := en.call("POST", "/api/projects/1/destinations/bucket", map[string]any{"endpoint": en.s3.URL, "bucket": "copy", "access_key_id": "k", "secret_access_key": "-----BEGIN RSA PRIVATE KEY-----"}); code != 400 {
		t.Fatalf("private key accepted: %d", code)
	}
	code, out := en.addBucket("secret-1234")
	if code != 201 || out["secret_last4"] != "1234" {
		t.Fatalf("add: %d %v", code, out)
	}
	if en.object("platform/1/_platform_connection_check.txt") == nil {
		t.Fatal("no connection check written")
	}
	var sealed []byte
	en.meta.QueryRow(`SELECT secret_ciphertext FROM export_destinations`).Scan(&sealed)
	if bytes.Contains(sealed, []byte("secret-1234")) {
		t.Fatal("key secret stored in the clear")
	}

	// 13:00: the 06:00 to 12:00 window is due; it holds the three events and the error
	en.tick()
	var m manifest
	if err := json.Unmarshal(en.object("platform/1/v1/_manifests/events/date=2026-11-20/hour=06.json"), &m); err != nil {
		t.Fatalf("no events manifest: %v", err)
	}
	if m.Rows != 3 || len(m.Files) != 1 || m.Files[0].Key != "v1/events/date=2026-11-20/hour=06/part-0000.parquet" || m.Fidelity != "full" {
		t.Fatalf("manifest: %+v", m)
	}
	part := en.object("platform/1/" + m.Files[0].Key)
	if !bytes.HasPrefix(part, []byte("PAR1")) {
		t.Fatal("not a Parquet file")
	}
	// read the copy back the way an owner would, with DuckDB
	p := filepath.Join(t.TempDir(), "p.parquet")
	os.WriteFile(p, part, 0o600)
	var n int
	var events, props string
	if err := en.events.DB().QueryRow(fmt.Sprintf(`SELECT count(*), string_agg(event, ',' ORDER BY event), min(properties) FROM read_parquet('%s')`, p)).Scan(&n, &events, &props); err != nil {
		t.Fatal(err)
	}
	if n != 3 || events != "$pageview,$pageview,Signed up" || !strings.Contains(props, `"plan":"pro"`) {
		t.Fatalf("copy: %d %s %s", n, events, props)
	}
	var meta string
	en.events.DB().QueryRow(fmt.Sprintf(`SELECT decode(value) FROM parquet_kv_metadata('%s') WHERE decode(key) = 'platform.schema_version'`, p)).Scan(&meta)
	if meta != SchemaVersion {
		t.Fatalf("kv metadata: %q", meta)
	}
	if en.object("platform/1/v1/_manifests/error_events/date=2026-11-20/hour=06.json") == nil {
		t.Fatal("errors not copied")
	}
	var wm string
	en.meta.QueryRow(`SELECT watermark FROM export_destinations`).Scan(&wm)
	if wm != "2026-11-20T12:00:00Z" {
		t.Fatalf("watermark %s", wm)
	}
	// nothing more is due until 18:15
	en.tick()
	var runs int
	en.meta.QueryRow(`SELECT count(*) FROM export_runs`).Scan(&runs)
	if runs != 2 {
		t.Fatalf("%d runs", runs)
	}
	// at 19:00 the 12:00 window is due and empty: it still gets a manifest, with no files
	en.now = en.now.Add(6 * time.Hour)
	en.tick()
	var empty manifest
	json.Unmarshal(en.object("platform/1/v1/_manifests/events/date=2026-11-20/hour=12.json"), &empty)
	if empty.RunID == "" || len(empty.Files) != 0 {
		t.Fatalf("empty window: %+v", empty)
	}

	// the run history the screen shows
	_, h := en.call("GET", "/api/projects/1/exports/runs?limit=10", nil)
	if rs, _ := h["runs"].([]any); len(rs) != 4 || rs[0].(map[string]any)["status"] != "committed" || rs[0].(map[string]any)["window_start"] != "2026-11-20T12:00:00Z" {
		t.Fatalf("history: %v", h)
	}
}

func TestFailuresPauseOrWait(t *testing.T) {
	en := setup(t)
	en.now = en.now.Add(-2 * time.Hour) // 11:00: added before any window is due
	en.addBucket("secret-1234")
	en.now = en.now.Add(2 * time.Hour)

	// a network failure waits and retries; it does not pause
	en.s3.Close()
	en.tick()
	var status, class string
	en.meta.QueryRow(`SELECT status FROM export_destinations`).Scan(&status)
	en.meta.QueryRow(`SELECT error_class FROM export_runs WHERE status = 'failed'`).Scan(&class)
	if status != "active" || class != "transient" {
		t.Fatalf("after a network error: %s %s", status, class)
	}
	// 73 hours of failure pauses it and tells the admins
	var told []string
	en.e.Notice = func(_ context.Context, _ int64, _, sev, title, _ string) { told = append(told, sev+":"+title) }
	en.meta.Exec(`UPDATE export_destinations SET failing_since = ?`, ts(en.now.Add(-73*time.Hour)))
	en.meta.Exec(`UPDATE export_runs SET next_try_at = ?`, ts(en.now))
	en.tick()
	en.meta.QueryRow(`SELECT status FROM export_destinations`).Scan(&status)
	if status != "paused" || len(told) != 1 {
		t.Fatalf("after 72 hours: %s %v", status, told)
	}
	_, l := en.call("GET", "/api/projects/1/destinations", nil)
	d := l["destinations"].([]any)[0].(map[string]any)
	if d["status"] != "paused" || d["message"] == "" {
		t.Fatalf("list: %v", d)
	}
}

func TestBrokenKeyPausesAtOnce(t *testing.T) {
	en := setup(t)
	en.now = en.now.Add(-2 * time.Hour)
	en.addBucket("secret-1234")
	en.now = en.now.Add(2 * time.Hour)
	// the bucket is deleted by a colleague
	objs := en.s3cl.ListObjects(en.ctx, "copy", minio.ListObjectsOptions{Recursive: true})
	for o := range objs {
		en.s3cl.RemoveObject(en.ctx, "copy", o.Key, minio.RemoveObjectOptions{})
	}
	if err := en.s3cl.RemoveBucket(en.ctx, "copy"); err != nil {
		t.Fatal(err)
	}
	en.tick()
	var status, class string
	en.meta.QueryRow(`SELECT status, coalesce(pause_class, '') FROM export_destinations`).Scan(&status, &class)
	if status != "paused" || class != "not_found" {
		t.Fatalf("deleted bucket: %s %s", status, class)
	}
	// putting it back and pressing Test resumes it and copies what was missed
	en.s3cl.MakeBucket(en.ctx, "copy", minio.MakeBucketOptions{})
	if _, out := en.call("POST", "/api/projects/1/destinations/1/test", nil); out["ok"] != true {
		t.Fatalf("test: %v", out)
	}
	en.tick()
	if en.object("platform/1/v1/_manifests/events/date=2026-11-20/hour=06.json") == nil {
		t.Fatal("not caught up after resume")
	}
}

func TestRerunUsesSameKeys(t *testing.T) {
	en := setup(t)
	en.addBucket("secret-1234")
	en.tick()
	first := en.object("platform/1/v1/events/date=2026-11-20/hour=06/part-0000.parquet")
	// a crash after upload, before the commit: the window runs again and overwrites the same key
	en.meta.Exec(`UPDATE export_runs SET status = 'failed', next_try_at = ? WHERE data_kind = 'events' AND window_start = '2026-11-20T06:00:00Z'`, ts(en.now))
	en.meta.Exec(`UPDATE export_destinations SET watermark = '2026-11-20T06:00:00Z'`)
	en.tick()
	var files int
	en.meta.QueryRow(`SELECT count(*) FROM export_files WHERE key LIKE '%hour=06/part-%'`).Scan(&files)
	again := en.object("platform/1/v1/events/date=2026-11-20/hour=06/part-0000.parquet")
	if files != 2 || len(again) == 0 || len(first) == 0 { // events and error_events, one part each
		t.Fatalf("rerun: %d files", files)
	}
}

func TestDisconnectKeepsFiles(t *testing.T) {
	en := setup(t)
	en.addBucket("secret-1234")
	en.tick()
	code, out := en.call("DELETE", "/api/projects/1/destinations/1", nil)
	if code != 200 || !strings.Contains(out["next_step"].(string), "Delete the key") {
		t.Fatalf("disconnect: %d %v", code, out)
	}
	var n int
	en.meta.QueryRow(`SELECT count(*) FROM export_destinations`).Scan(&n)
	if n != 0 || en.object("platform/1/v1/_manifests/events/date=2026-11-20/hour=06.json") == nil {
		t.Fatal("the row stayed or the team's files were deleted")
	}
	// another project cannot touch this one's destinations
	en.addBucket("secret-1234")
	if code, _ := en.call("DELETE", "/api/projects/2/destinations/2", nil); code != 404 {
		t.Fatalf("cross-project delete: %d", code)
	}
}

/* ── Google Drive, against a small fake of its API ── */

type fakeDrive struct {
	mu      sync.Mutex
	files   map[string]map[string]any // id → {name, parents, mimeType, body}
	n       int
	creates int
	updates int
}

func (f *fakeDrive) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("refresh_token") == "revoked" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"access_token":"at","token_type":"Bearer","expires_in":3600,"refresh_token":"rt"}`))
	})
	mux.HandleFunc("GET /drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		f.mu.Lock()
		defer f.mu.Unlock()
		var hits []map[string]string
		for id, x := range f.files {
			if strings.Contains(q, "name = '"+x["name"].(string)+"'") && strings.Contains(q, "'"+x["parents"].([]any)[0].(string)+"' in parents") {
				hits = append(hits, map[string]string{"id": id})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"files": hits})
	})
	mux.HandleFunc("POST /drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		f.mu.Lock()
		f.n++
		id := fmt.Sprintf("f%d", f.n)
		f.files[id] = m
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]string{"id": id})
	})
	mux.HandleFunc("POST /upload/drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		_, params, _ := mimeParams(r.Header.Get("Content-Type"))
		body, _ := io.ReadAll(r.Body)
		parts := strings.Split(string(body), "--"+params)
		var m map[string]any
		json.Unmarshal([]byte(strings.SplitN(parts[1], "\r\n\r\n", 2)[1]), &m)
		m["body"] = strings.SplitN(parts[2], "\r\n\r\n", 2)[1]
		f.mu.Lock()
		f.n++
		f.creates++
		id := fmt.Sprintf("f%d", f.n)
		f.files[id] = m
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]string{"id": id})
	})
	mux.HandleFunc("PATCH /upload/drive/v3/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		x, ok := f.files[r.PathValue("id")]
		if !ok {
			w.WriteHeader(404)
			return
		}
		x["body"] = string(b)
		f.updates++
		json.NewEncoder(w).Encode(map[string]string{"id": r.PathValue("id")})
	})
	mux.HandleFunc("GET /drive/v3/about", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"user":{"emailAddress":"owner@example.test"},"storageQuota":{"limit":"16106127360","usage":"1000"}}`))
	})
	return mux
}

func mimeParams(ct string) (string, string, error) {
	_, after, _ := strings.Cut(ct, "boundary=")
	return "", after, nil
}

func TestGoogleDrive(t *testing.T) {
	en := setup(t)
	fd := &fakeDrive{files: map[string]map[string]any{}}
	g := httptest.NewServer(fd.handler())
	defer g.Close()
	en.e.Google = Google{ClientID: "cid", ClientSecret: "cs", RedirectURL: "https://stats.example.test/oauth/google/callback",
		AuthURL: g.URL + "/auth", TokenURL: g.URL + "/token", APIBase: g.URL + "/drive/v3", UploadBase: g.URL + "/upload/drive/v3"}

	_, start := en.call("POST", "/api/projects/1/destinations/google/start", nil)
	u := start["url"].(string)
	if !strings.Contains(u, "drive.file") || !strings.Contains(u, "code_challenge=") || !strings.Contains(u, "access_type=offline") {
		t.Fatalf("auth url: %s", u)
	}
	state := u[strings.Index(u, "state=")+6:]
	state = strings.SplitN(state, "&", 2)[0]
	w := httptest.NewRecorder()
	en.mux.ServeHTTP(w, httptest.NewRequest("GET", "/oauth/google/callback?code=c&state="+state, nil))
	if !strings.Contains(w.Body.String(), "Google Drive is connected") {
		t.Fatalf("callback: %s", w.Body.String())
	}
	// the same state cannot be used twice
	w = httptest.NewRecorder()
	en.mux.ServeHTTP(w, httptest.NewRequest("GET", "/oauth/google/callback?code=c&state="+state, nil))
	if !strings.Contains(w.Body.String(), "was not connected") {
		t.Fatal("state reused")
	}
	var cfg string
	en.meta.QueryRow(`SELECT config FROM export_destinations WHERE kind = 'gdrive'`).Scan(&cfg)
	if !strings.Contains(cfg, "owner@example.test") || !strings.Contains(cfg, "Clearlook data copy for shop.example.com") {
		t.Fatalf("config: %s", cfg)
	}

	en.tick()
	var committed int
	en.meta.QueryRow(`SELECT count(*) FROM export_runs WHERE status = 'committed'`).Scan(&committed)
	if committed != 2 {
		t.Fatalf("drive runs committed: %d", committed)
	}
	creates := fd.creates
	// a rerun updates the files in place instead of making copies (Drive does not overwrite by name)
	en.meta.Exec(`UPDATE export_runs SET status = 'failed', next_try_at = ? WHERE window_start = '2026-11-20T06:00:00Z'`, ts(en.now))
	en.meta.Exec(`UPDATE export_destinations SET watermark = '2026-11-20T06:00:00Z'`)
	en.tick()
	if fd.creates != creates || fd.updates < 3 {
		t.Fatalf("rerun made new files: creates %d→%d, updates %d", creates, fd.creates, fd.updates)
	}

	// the person removes the app's access: the next run pauses with the reconnect message
	var id int64
	en.meta.QueryRow(`SELECT id FROM export_destinations WHERE kind = 'gdrive'`).Scan(&id)
	sealed, _ := sealSecret(plainSealer{}, id, "gdrive", "revoked")
	en.meta.Exec(`UPDATE export_destinations SET secret_ciphertext = ?, watermark = '2026-11-20T06:00:00Z' WHERE id = ?`, sealed, id)
	en.meta.Exec(`DELETE FROM export_runs`)
	en.tick()
	var status, class string
	en.meta.QueryRow(`SELECT status, coalesce(pause_class, '') FROM export_destinations WHERE id = ?`, id).Scan(&status, &class)
	if status != "paused" || class != "auth_revoked" {
		t.Fatalf("revoked: %s %s", status, class)
	}
}
