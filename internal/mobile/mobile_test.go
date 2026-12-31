package mobile

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
	"github.com/google/uuid"
)

type fakeCapture struct{ rows []store.Event }

func (f *fakeCapture) ProjectForKey(r *http.Request, key string) (int64, error) {
	if key == "pk_live_good" {
		return 7, nil
	}
	return 0, nil
}
func (f *fakeCapture) Store(ctx context.Context, pid int64, rows []store.Event) error {
	f.rows = append(f.rows, rows...)
	return nil
}
func (f *fakeCapture) Place(r *http.Request) (string, string, string) { return "NG", "LA", "Lagos" }

func setup(t *testing.T) (*Handler, *fakeCapture, *[]errtrack.Event, *http.ServeMux) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug, created_at) VALUES (1, 'Acme', 'acme', '2026-01-01')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name, created_at) VALUES (7, 1, 'Shop', '2026-01-01')`)
	fc := &fakeCapture{}
	var crashes []errtrack.Event
	h := &Handler{DB: db, Capture: fc, Dir: t.TempDir(), Crash: func(ctx context.Context, pid int64, e errtrack.Event) error {
		crashes = append(crashes, e)
		return nil
	}}
	mux := http.NewServeMux()
	h.Register(mux)
	return h, fc, &crashes, mux
}

func post(mux *http.ServeMux, path, app string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(b)
	zw.Close()
	r := httptest.NewRequest("POST", path, &gz)
	r.Header.Set("Content-Encoding", "gzip")
	r.Header.Set("X-Clearlook-Key", "pk_live_good")
	r.Header.Set("X-Clearlook-App", app)
	r.Header.Set("X-Clearlook-Sdk", "flutter/1.0.0+android/1.0.0")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func ev(name string, props map[string]any) map[string]any {
	return map[string]any{"event": name, "ts": time.Now().UTC().Format(time.RFC3339Nano), "event_id": uuid.Must(uuid.NewV7()).String(),
		"session_id": uuid.Must(uuid.NewV7()).String(), "install_id": uuid.Must(uuid.NewV7()).String(), "install_day": "2026-12-01", "days_since_install": 0,
		"platform": "android", "app_version": "2.3.0", "app_build": "230", "os": "android", "os_version": "11", "device_class": "phone",
		"ram_bucket": "≤2GB", "model": "TECNO KI5k", "locale": "en-NG", "tz": "Africa/Lagos", "network": "cellular", "screen": "Checkout", "props": props}
}

func TestBatch(t *testing.T) {
	_, fc, _, mux := setup(t)
	many := map[string]any{}
	for i := 0; i < 21; i++ {
		many[fmt.Sprintf("p%02d", i)] = float64(i)
	}
	events := []any{
		ev("order_placed", many),
		ev("$screen", map[string]any{"name": "Checkout"}),
		ev("$contact", map[string]any{"channel": "whatsapp", "number": "+2348012345678", "text": "hi"}),
		ev("$contact", map[string]any{"channel": "fax"}),
		ev("$made_up", nil),
		ev("note", map[string]any{"text": "call +234 801 234 5678 or ada@example.com", "password": "x"}),
	}
	w := post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"sent_at": time.Now().UTC().Format(time.RFC3339Nano), "events": events})
	if w.Code != 202 {
		t.Fatalf("batch: %d %s", w.Code, w.Body)
	}
	if len(fc.rows) != 4 {
		t.Fatalf("want 4 stored (fax and $made_up refused), got %d: %s", len(fc.rows), w.Body)
	}
	byName := map[string]store.Event{}
	for _, r := range fc.rows {
		byName[r.Event] = r
	}
	user := 0
	for k := range byName["order_placed"].Properties {
		if !strings.HasPrefix(k, "$") {
			user++
		}
	}
	if user != 20 {
		t.Fatalf("want 20 custom properties, got %d", user)
	}
	c := byName["$contact"].Properties
	if c["channel"] != "whatsapp" || c["number"] != nil || c["text"] != nil {
		t.Fatalf("contact kept more than the channel: %v", c)
	}
	note := byName["note"].Properties
	if s := note["text"].(string); strings.Contains(s, "801") || strings.Contains(s, "ada@") {
		t.Fatalf("phone or email kept: %q", s)
	}
	if note["password"] != "[Filtered]" {
		t.Fatalf("secret kept: %v", note["password"])
	}
	if byName["$screen"].Properties["$screen_name"] != "Checkout" || byName["$screen"].CountryCode != "NG" || !strings.HasPrefix(byName["$screen"].DeviceID, "m:") {
		t.Fatalf("screen row: %+v", byName["$screen"])
	}
	// the same batch again: nothing new
	before := len(fc.rows)
	post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"events": events})
	if len(fc.rows) != before {
		t.Fatalf("a resent batch was counted again")
	}
	// another app with the same key is refused
	if w := post(mux, "/api/mobile/v1/batch", "com.evil.clone", map[string]any{"events": []any{ev("x", nil)}}); w.Code != 403 {
		t.Fatalf("other app: %d", w.Code)
	}
	// a phone clock an hour fast is corrected
	e := ev("late", nil)
	e["ts"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"sent_at": time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano), "events": []any{e}})
	last := fc.rows[len(fc.rows)-1]
	if d := time.Since(time.UnixMilli(last.Timestamp)); d > time.Minute || d < -time.Minute {
		t.Fatalf("skew not corrected: %v", d)
	}
	// over 100 events
	var big []any
	for i := 0; i < 101; i++ {
		big = append(big, ev("x", nil))
	}
	if w := post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"events": big}); w.Code != 413 {
		t.Fatalf("101 events: %d", w.Code)
	}
}

func TestCrashAndSymbols(t *testing.T) {
	h, fc, crashes, mux := setup(t)
	crash := ev("", nil)
	delete(crash, "event")
	crash["type"] = "jvm"
	crash["test"] = true
	crash["exceptions"] = []any{map[string]any{"type": "a.e", "value": "card 4242 4242 4242 4242 declined", "frames": []any{
		map[string]any{"module": "a.b", "function": "c", "file": "SourceFile", "line": 3, "in_app": true},
		map[string]any{"module": "android.app.Activity", "function": "performCreate", "line": 8000},
	}}}
	crash["breadcrumbs"] = []any{map[string]any{"category": "screen", "message": "Checkout"}}
	if w := post(mux, "/api/mobile/v1/crash", "com.acme.shop", crash); w.Code != 202 {
		t.Fatalf("crash: %d %s", w.Code, w.Body)
	}
	if len(*crashes) != 1 || len(fc.rows) != 1 || fc.rows[0].Event != "$crash" {
		t.Fatalf("crash not stored: %d errors, rows %+v", len(*crashes), fc.rows)
	}
	e := (*crashes)[0]
	if e.Release != "2.3.0 (230)" || e.Exceptions[0].Frames[1].Module != "a.b" || strings.Contains(e.Message, "4242") {
		t.Fatalf("crash event: %+v", e)
	}
	// resent after a retry: once only
	post(mux, "/api/mobile/v1/crash", "com.acme.shop", crash)
	if len(*crashes) != 1 {
		t.Fatal("crash counted twice")
	}
	// missing mapping is named, then an upload with the token fixes it
	if miss := h.Native(context.Background(), 7, &e); len(miss) != 1 {
		t.Fatalf("want a missing-mapping note: %v", miss)
	}
	tok, _ := h.NewUploadToken(context.Background(), 7)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range map[string]string{"kind": "proguard", "app": "com.acme.shop", "version": "2.3.0", "build": "230"} {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "mapping.txt")
	fw.Write([]byte(mapping))
	mw.Close()
	for _, auth := range []string{"pk_live_good", tok} {
		r := httptest.NewRequest("POST", "/api/mobile/v1/symbols", bytes.NewReader(body.Bytes()))
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Authorization", "Bearer "+auth)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		want := map[bool]int{true: 401, false: 201}[auth == "pk_live_good"]
		if w.Code != want {
			t.Fatalf("symbols with %s: %d %s", auth[:6], w.Code, w.Body)
		}
	}
	if miss := h.Native(context.Background(), 7, &e); len(miss) != 0 {
		t.Fatalf("still missing: %v", miss)
	}
	top := e.Exceptions[0].Frames[len(e.Exceptions[0].Frames)-1]
	if top.Module != "com.shop.Checkout" || top.Function != "pay" || top.Line != 42 || e.Exceptions[0].Type != "com.shop.PaymentError" {
		t.Fatalf("not retraced: %+v", e.Exceptions[0])
	}
}

func TestSourceMapUpload(t *testing.T) {
	h, _, _, mux := setup(t)
	var got []string
	h.SaveMap = func(ctx context.Context, pid int64, body []byte, release, bundle string) error {
		got = append(got, fmt.Sprint(pid, " ", release, " ", bundle, " ", len(body)))
		return nil
	}
	tok, _ := h.NewUploadToken(context.Background(), 7)
	send := func(bundle string) int {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		for k, v := range map[string]string{"kind": "sourcemap", "app": "com.acme.shop", "version": "2.3.0", "build": "230", "bundle": bundle} {
			mw.WriteField(k, v)
		}
		fw, _ := mw.CreateFormFile("file", "index.android.bundle.map")
		fw.Write([]byte(`{"version":3,"sources":["App.tsx"],"names":[],"mappings":"AAAA"}`))
		mw.Close()
		r := httptest.NewRequest("POST", "/api/mobile/v1/symbols", &body)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if c := send("index.android.bundle"); c != 201 || len(got) != 1 || !strings.HasPrefix(got[0], "7 2.3.0 (230) index.android.bundle") {
		t.Fatalf("upload: %d %v", c, got)
	}
	if c := send("../../etc/passwd"); c != 400 {
		t.Fatalf("a path as the bundle name: %d", c)
	}
}

// an install from a Clearlook link carries the link, and the signing key the setup check compares
func TestLinkInstallKeys(t *testing.T) {
	_, fc, _, mux := setup(t)
	fp := "14:6D:E9:83:C5:73:06:50:D8:EE:B9:95:2F:34:FC:64:16:A0:83:42:E6:1D:BE:A8:8A:04:96:B2:3F:CF:44:E5"
	events := []any{
		ev("$install", map[string]any{"store": "play", "link_id": "lnk_abc", "click_id": "xyz", "signing_sha256": fp}),
		ev("$deep_link", map[string]any{"link_id": "lnk_abc", "click_id": "<script>", "deferred": true, "signing_sha256": "nope"}),
	}
	w := post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"sent_at": time.Now().UTC().Format(time.RFC3339Nano), "events": events})
	if w.Code != 202 || len(fc.rows) != 2 {
		t.Fatalf("batch: %d %s", w.Code, w.Body)
	}
	in, dl := fc.rows[0].Properties, fc.rows[1].Properties
	if in["$link_id"] != "lnk_abc" || in["$click_id"] != "xyz" || in["$app_signing_sha256"] != fp || in["$app_package"] != "com.acme.shop" || in["link_id"] != nil {
		t.Fatalf("install: %v", in)
	}
	if dl["$link_id"] != "lnk_abc" || dl["$click_id"] != nil || dl["$app_signing_sha256"] != nil || dl["deferred"] != true {
		t.Fatalf("deep link: %v", dl)
	}
}

// DL-45: an open an AI assistant handed over keeps its assistant, how, and the action, from the list only
func TestAssistantOpen(t *testing.T) {
	_, fc, _, mux := setup(t)
	events := []any{
		ev("$deep_link", map[string]any{"path": "/orders/7", "assistant": "siri", "assistant_via": "app_intent", "assistant_action": "OpenOrderIntent"}),
		ev("$deep_link", map[string]any{"link_id": "lnk_abc", "assistant": "gemini", "assistant_via": "handoff"}),
		ev("$deep_link", map[string]any{"assistant": "my friend Bob", "assistant_via": "telepathy", "assistant_action": "<b>"}),
		ev("$deep_link", map[string]any{"assistant": "chatgpt", "assistant_via": "telepathy", "assistant_action": "drop table"}),
	}
	w := post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"sent_at": time.Now().UTC().Format(time.RFC3339Nano), "events": events})
	if w.Code != 202 || len(fc.rows) != 4 {
		t.Fatalf("batch: %d %s", w.Code, w.Body)
	}
	a, b, c, d := fc.rows[0].Properties, fc.rows[1].Properties, fc.rows[2].Properties, fc.rows[3].Properties
	if a["$assistant"] != "siri" || a["$assistant_via"] != "app_intent" || a["$assistant_action"] != "OpenOrderIntent" || a["assistant"] != nil {
		t.Fatalf("siri: %v", a)
	}
	if b["$assistant"] != "gemini" || b["$assistant_via"] != "handoff" || b["$link_id"] != "lnk_abc" {
		t.Fatalf("gemini: %v", b)
	}
	if c["$assistant"] != nil || c["assistant"] != nil || c["$assistant_via"] != nil {
		t.Fatalf("unknown names are dropped: %v", c)
	}
	if d["$assistant"] != "chatgpt" || d["$assistant_via"] != nil || d["$assistant_action"] != nil {
		t.Fatalf("only listed hows and plain action names: %v", d)
	}
}
