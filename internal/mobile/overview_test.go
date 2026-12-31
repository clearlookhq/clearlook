package mobile

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// the App page's cards: a day each for people, installs, sessions, crash-free people, freezes,
// crashes and session length, and the same totals for the period before
func TestOverviewPerDayAndBefore(t *testing.T) {
	ctx := context.Background()
	_, fc, _, mux := setup(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev0, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev0.Close() })

	// today: two phones, one installs and crashes, one session ends after 90 s; a freeze
	events := []any{
		ev("$install", nil), ev("$screen", map[string]any{"name": "Home"}), ev("$crash", nil), ev("$anr", nil),
		ev("$session_end", map[string]any{"duration_ms": 90000}),
	}
	if w := post(mux, "/api/mobile/v1/batch", "com.acme.shop", map[string]any{"sent_at": time.Now().UTC().Format(time.RFC3339Nano), "events": events}); w.Code != 202 {
		t.Fatalf("batch: %d %s", w.Code, w.Body)
	}
	rows := fc.rows
	// the period before (40 days ago, inside a 30-day range's "before"): one install
	old := rows[0]
	old.ID = "019393a0-0000-7000-8000-000000000001"
	old.Timestamp = time.Now().UTC().AddDate(0, 0, -40).UnixMilli()
	rows = append(rows, old)
	if _, err := ev0.Append(ctx, "b1", store.Scope{ProjectID: 7, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}

	api := &API{Events: ev0.DB()}
	m := http.NewServeMux()
	api.Mount(m, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/api/projects/7/app/overview?days=30", nil))
	if w.Code != 200 {
		t.Fatalf("overview: %d %s", w.Code, w.Body)
	}
	var o struct {
		Installs float64 `json:"installs"`
		PerDay   []struct {
			Date      string   `json:"date"`
			Active    float64  `json:"active"`
			Installs  float64  `json:"installs"`
			Sessions  float64  `json:"sessions"`
			CrashFree *float64 `json:"crash_free"`
			Freezes   float64  `json:"freezes"`
			Crashes   float64  `json:"crashes"`
			SessionMS float64  `json:"session_ms"`
		} `json:"per_day"`
		Prev map[string]float64 `json:"prev"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if len(o.PerDay) != 1 {
		t.Fatalf("per_day: want today only (the old install is outside the range), got %+v", o.PerDay)
	}
	d := o.PerDay[0]
	if d.Installs != 1 || d.Crashes != 1 || d.Freezes != 1 || d.SessionMS != 90000 || d.Sessions < 1 || d.Active < 1 || d.CrashFree == nil || *d.CrashFree >= 1 {
		t.Fatalf("today: %+v", d)
	}
	if o.Installs != 1 || o.Prev["installs"] != 1 || o.Prev["crashes"] != 0 {
		t.Fatalf("installs %v, before %+v", o.Installs, o.Prev)
	}
}
