package push

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type plain struct{}

func (plain) Seal(s string) []byte          { return []byte("x" + s) }
func (plain) Open(b []byte) (string, error) { return strings.TrimPrefix(string(b), "x"), nil }

func TestPush(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	db.Exec(`INSERT INTO users (id, email, name) VALUES (1, 'ada@example.test', 'Ada')`)

	var got []string // endpoints a notification was sent to
	status := map[string]int{}
	s := &Service{DB: db, Sealer: plain{}, BaseURL: "https://stats.example.test"}
	s.send = func(_ context.Context, payload []byte, sub *webpush.Subscription, o *webpush.Options) (*http.Response, error) {
		if o.VAPIDPublicKey == "" || o.VAPIDPrivateKey == "" || o.Subscriber != "https://stats.example.test" {
			t.Fatalf("options: %+v", o)
		}
		got = append(got, sub.Endpoint+" "+string(payload))
		code := status[sub.Endpoint]
		if code == 0 {
			code = 201
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	who := int64(1)
	s.Who = func(*http.Request) int64 { return who }
	mux := http.NewServeMux()
	s.Mount(mux, func(h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(method, path string, body any) (int, map[string]any, http.Header) {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out, w.Header()
	}

	// keys are made once and kept
	_, k1, _ := call("GET", "/api/push/key", nil)
	s.public = ""
	_, k2, _ := call("GET", "/api/push/key", nil)
	if k1["public_key"] == "" || k1["public_key"] != k2["public_key"] {
		t.Fatalf("keys: %v %v", k1, k2)
	}

	// pairing: the link signs the phone in once
	_, p, _ := call("POST", "/api/push/pair", nil)
	tok := strings.SplitN(p["url"].(string), "t=", 2)[1]
	if code, _, h := call("POST", "/api/auth/phone", map[string]string{"t": tok}); code != 200 || !strings.Contains(h.Get("Set-Cookie"), auth.Cookie+"=") {
		t.Fatalf("phone sign-in: %d %v", code, h)
	}
	if code, _, _ := call("POST", "/api/auth/phone", map[string]string{"t": tok}); code != 400 {
		t.Fatal("a pairing link must work once")
	}

	// subscribing saves the phone and sends the test
	sub := map[string]any{"subscription": map[string]any{"endpoint": "https://push.example/a", "keys": map[string]string{"p256dh": "k", "auth": "a"}}, "device": "iPhone"}
	if code, out, _ := call("POST", "/api/push/subscribe", sub); code != 201 {
		t.Fatalf("subscribe: %d %v", code, out)
	}
	if len(got) != 1 || !strings.Contains(got[0], "Phone connected") {
		t.Fatalf("test push: %v", got)
	}
	call("POST", "/api/push/subscribe", map[string]any{"subscription": map[string]any{"endpoint": "https://push.example/b", "keys": map[string]string{"p256dh": "k", "auth": "a"}}})

	// an alert reaches both phones; one the service says is gone is forgotten
	got = nil
	status["https://push.example/b"] = 410
	n, err := s.Send(ctx, []int64{1}, Message{Title: "kit.orevbajohn.me is down", Body: "No answer for 2 minutes", Tag: "uptime:kit", Critical: true})
	if err != nil || n != 1 || len(got) != 2 {
		t.Fatalf("send: n=%d err=%v got=%v", n, err, got)
	}
	var left int
	db.QueryRow(`SELECT count(*) FROM push_subscriptions`).Scan(&left)
	if left != 1 {
		t.Fatalf("the gone phone should be forgotten: %d left", left)
	}
	// nobody connected: a clear error
	if _, err := s.Send(ctx, []int64{99}, Message{Title: "x"}); err == nil || !strings.Contains(err.Error(), "no phone") {
		t.Fatalf("no phones: %v", err)
	}
	if topic("uptime:kit.orevbajohn.me/http") != "uptimekitorevbajohnmehttp" {
		t.Fatal(topic("uptime:kit.orevbajohn.me/http"))
	}
}
