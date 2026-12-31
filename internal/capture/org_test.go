package capture

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
	"github.com/klauspost/compress/zstd"
)

type memLog struct{ got [][]byte }

func (l *memLog) Append(_ context.Context, _ store.BatchHeader, p []byte) (string, error) {
	l.got = append(l.got, p)
	return "mem", nil
}
func (l *memLog) Read(context.Context, string) (store.BatchHeader, []byte, error) {
	return store.BatchHeader{}, nil, nil
}
func (l *memLog) Close() error { return nil }

type memQueue struct{}

func (memQueue) Push(context.Context, store.QueueMessage) error { return nil }
func (memQueue) Pop(ctx context.Context) (store.QueueMessage, error) {
	<-ctx.Done()
	return store.QueueMessage{}, ctx.Err()
}
func (memQueue) Depth() int { return 0 }

// the company view keeps the organisation's name and nothing else about the address; a sender
// can't name its own organisation; bots get none
func TestCompanyViewKeepsOnlyTheName(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	log := &memLog{}
	asked := 0
	h := &Handler{Meta: meta, Log: log, Queue: memQueue{}, Org: func(_ context.Context, p int64, ip, cc string) string {
		asked++
		if p == 7 && ip == "18.9.22.169" {
			return "Massachusetts Institute of Technology"
		}
		return ""
	}}
	info := &keyInfo{ProjectID: 7, Mode: "identified"}
	post := func(agent, body string) string {
		r := httptest.NewRequest("POST", "/v1/b", nil)
		r.RemoteAddr = "18.9.22.169:5555"
		r.Header.Set("User-Agent", agent)
		var b batch
		if err := json.Unmarshal([]byte(body), &b); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ingest(w, r, b, info, 1764000000000)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		dec, _ := zstd.NewReader(nil)
		out, err := dec.DecodeAll(log.got[len(log.got)-1], nil)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	browser := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	got := post(browser, `{"events":[{"id":"0193a0b0-0000-7000-8000-0000000000a1","event":"$pageview","device_id":"d1","session_id":"s1","properties":{"$current_url":"https://shop.example/pricing"}}]}`)
	if !strings.Contains(got, `"$org":"Massachusetts Institute of Technology"`) {
		t.Fatalf("the name wasn't kept: %s", got)
	}
	if strings.Contains(got, "18.9.22") {
		t.Fatalf("the address was stored: %s", got)
	}
	// a sender naming its own organisation is refused like any unknown $ property
	r := httptest.NewRequest("POST", "/v1/b", nil)
	r.RemoteAddr = "200.1.1.1:5555"
	r.Header.Set("User-Agent", browser)
	var b batch
	json.Unmarshal([]byte(`{"events":[{"id":"0193a0b0-0000-7000-8000-0000000000a2","event":"$pageview","device_id":"d1","properties":{"$current_url":"https://shop.example/","$org":"Fake Corp"}}]}`), &b)
	w := httptest.NewRecorder()
	h.ingest(w, r, b, info, 1764000000000)
	if w.Code == 200 && strings.Contains(w.Body.String(), `"accepted":1`) {
		t.Fatalf("a sent $org was taken: %s", w.Body)
	}
	// bots aren't looked up
	n := asked
	got = post("Googlebot/2.1 (+http://www.google.com/bot.html)", `{"events":[{"id":"0193a0b0-0000-7000-8000-0000000000a3","event":"$pageview","device_id":"d2","properties":{"$current_url":"https://shop.example/"}}]}`)
	if asked != n || strings.Contains(got, "$org") {
		t.Fatalf("a bot was named: %s", got)
	}
}
