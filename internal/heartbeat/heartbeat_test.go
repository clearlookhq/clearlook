package heartbeat

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestHeartbeat(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	var got [][]byte
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, b)
		w.WriteHeader(204)
	}))
	defer recv.Close()
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s := &Sender{DB: db, Version: "0.1.2", BaseURL: "https://a.example", URL: recv.URL, Started: clock, Now: func() time.Time { return clock }}
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("CLEARLOOK_TELEMETRY", "")

	// the first day: nothing yet, so the owner sees the notice first
	if s.Tick(ctx) || len(got) != 0 {
		t.Fatal("sent within the first 24 hours")
	}
	clock = clock.Add(25 * time.Hour)
	if !s.Tick(ctx) || len(got) != 1 {
		t.Fatal("not sent after a day")
	}
	if s.Tick(ctx) || len(got) != 1 {
		t.Fatal("sent twice in a day")
	}
	var b Beat
	json.Unmarshal(got[0], &b)
	if !b.Valid() || b.Setup != "no_owner" || b.Version != "0.1.2" {
		t.Fatalf("bad beat: %s", got[0])
	}
	for _, k := range []string{"ip", "domain", "email", "base_url"} {
		if bytes.Contains(got[0], []byte(`"`+k+`"`)) {
			t.Fatalf("beat carries %s: %s", k, got[0])
		}
	}
	// every off switch, and the hosted service
	clock = clock.Add(24 * time.Hour)
	for _, c := range []struct{ k, v string }{{"DO_NOT_TRACK", "1"}, {"CLEARLOOK_TELEMETRY", "off"}} {
		t.Setenv(c.k, c.v)
		if s.Tick(ctx) {
			t.Fatalf("sent with %s=%s", c.k, c.v)
		}
		t.Setenv(c.k, "")
	}
	db.Exec(`INSERT INTO instance_state (key, value, updated_at) VALUES ('telemetry_off', '1', '')`)
	if s.Tick(ctx) {
		t.Fatal("sent with the switch off")
	}
	db.Exec(`DELETE FROM instance_state WHERE key = 'telemetry_off'`)
	hosted := *s
	hosted.Hosted = true
	if hosted.Tick(ctx) {
		t.Fatal("the hosted service sent one")
	}

	// receiving: valid kept once a day, anything extra refused
	h := Receive(db, func() time.Time { return clock })
	for i, c := range []struct {
		body string
		want int
	}{
		{string(got[0]), 204},
		{string(got[0]), 204},
		{`{"install":"not-a-uuid","version":"1","host":"vps","sites":"1","events_per_day":"0","users":"1","setup":"ok"}`, 400},
		{`{"install":"` + b.Install + `","version":"1","host":"my-house.example.com","sites":"1","events_per_day":"0","users":"1","setup":"ok"}`, 400},
		{`{"install":"` + b.Install + `","version":"1","host":"vps","sites":"1","events_per_day":"0","users":"1","setup":"ok","email":"a@b.c"}`, 204},
	} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/v1/heartbeat", bytes.NewReader([]byte(c.body))))
		if w.Code != c.want {
			t.Fatalf("case %d: %d, want %d", i, w.Code, c.want)
		}
	}
	var rows int
	db.QueryRow(`SELECT count(*) FROM install_heartbeats`).Scan(&rows)
	if rows != 1 {
		t.Fatalf("want 1 row, got %d", rows)
	}
}
