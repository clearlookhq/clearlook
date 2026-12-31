package links

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// hosted fair use: links never stop; above the per-second budget detailed stats are sampled, taps
// headed for an app or a store are always kept, and the owners hear once a month
func TestFairUse(t *testing.T) {
	e := v1Setup(t)
	var told atomic.Int64
	e.s.FairUse = FairUse{MonthTaps: 25, PerSecond: 3, Over: func(_ context.Context, p int64, taps int64) { told.Add(1) }}
	tapEv := func(to string) *store.Event {
		return &store.Event{Event: "$link_click", Properties: map[string]any{"$link_to": to}}
	}
	burst := func(to string) (kept, sampled int) {
		for try := 0; try < 3; try++ { // a burst that crosses a second boundary is tried again
			start := time.Now().Unix()
			kept, sampled = 0, 0
			for i := 0; i < 23; i++ {
				ev := tapEv(to)
				if e.s.keep(1, ev) {
					kept++
					if ev.Properties["$sample_rate"] == SampleRate {
						sampled++
					}
				}
			}
			if time.Now().Unix() == start {
				return
			}
			time.Sleep(time.Second)
		}
		return
	}
	// 23 taps in a second, budget 3: three in full, then 1 in 10 of the other 20
	if kept, sampled := burst("landing"); kept != 5 || sampled != 2 {
		t.Errorf("web taps: kept %d (sampled %d), want 5 (2)", kept, sampled)
	}
	time.Sleep(time.Until(time.Unix(time.Now().Unix()+1, 0)))
	if kept, _ := burst("app_or_store"); kept != 23 {
		t.Errorf("taps an install may come back for are always kept: %d", kept)
	}
	// other events are never counted or sampled
	if !e.s.keep(1, &store.Event{Event: "$link_store", Properties: map[string]any{}}) {
		t.Error("store visit dropped")
	}
	e.s.saveUsage(context.Background())
	var taps int64
	e.s.db().QueryRow(`SELECT taps FROM link_usage WHERE project_id = 1 AND month = ?`, monthOf(now())).Scan(&taps)
	if taps < 46 {
		t.Errorf("month taps saved: %d", taps)
	}
	time.Sleep(50 * time.Millisecond)
	e.s.keep(1, tapEv("landing"))
	e.s.saveUsage(context.Background())
	time.Sleep(50 * time.Millisecond)
	if told.Load() != 1 {
		t.Errorf("owners told %d times, want once a month", told.Load())
	}
	// off when self-hosted
	e.s.FairUse = FairUse{}
	for i := 0; i < 100; i++ {
		if !e.s.keep(1, tapEv("landing")) {
			t.Fatal("self-hosted servers never sample")
		}
	}
}

// a sampled tap stands for SampleRate taps, so totals stay right
func TestSampledTapsCountInFull(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	_, out := e.do("POST", "/api/v1/links", `{"deep_link":"https://shop.example/a","domain":"go.shop.example"}`)
	id := out["id"].(string)
	at := time.Now().Add(-time.Hour).UnixMilli()
	rows := []store.Event{
		{ID: "0193a0b0-0000-7000-8000-000000000001", Event: "$link_click", Timestamp: at, ReceivedAt: at, DeviceID: "d1", Properties: map[string]any{"$link_id": id}, AccountIDs: map[string]string{}},
		{ID: "0193a0b0-0000-7000-8000-000000000002", Event: "$link_click", Timestamp: at, ReceivedAt: at, DeviceID: "d2", Properties: map[string]any{"$link_id": id, "$sample_rate": SampleRate}, AccountIDs: map[string]string{}},
	}
	if _, err := e.ev.Append(context.Background(), "b1", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	if _, st := e.do("GET", "/api/v1/links/"+id+"/stats", ""); st["totals"].(map[string]any)["clicks"] != float64(1+SampleRate) {
		t.Errorf("v1 stats: %v", st["totals"])
	}
	if _, st := e.do("GET", "/api/projects/1/links/"+id+"/stats?days=30", ""); st["clicks"] != float64(1+SampleRate) {
		t.Errorf("dashboard stats: %v", st["clicks"])
	}
}
