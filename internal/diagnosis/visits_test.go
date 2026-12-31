package diagnosis

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestReadVisits(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 256, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	var rows []store.Event
	n := 0
	add := func(at time.Time, event, session, dev, path, ref string, bot bool, props map[string]any) {
		n++
		p := map[string]any{"$pathname": path}
		for k, v := range props {
			p[k] = v
		}
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", n), Event: event, Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(), DeviceID: "d" + session, SessionID: session,
			DeviceType: dev, ReferrerDomain: ref, Channel: map[string]string{"": "Direct", "chatgpt.com": "AI Assistants"}[ref], IsBot: bot, Properties: p, AccountIDs: map[string]string{}})
	}
	at := now.AddDate(0, 0, -3)
	for i := 0; i < 10; i++ { // phones: 6 leave in 2 s, 4 stay 40 s; all from WhatsApp, two reach out
		s := fmt.Sprint("m", i)
		add(at, "$pageview", s, "Mobile", "/menu/", "wa.me", false, nil)
		d := 2 * time.Second
		if i >= 6 {
			d = 40 * time.Second
		}
		add(at.Add(d), "$web_vitals", s, "Mobile", "/menu", "", false, map[string]any{"$lcp": 4200, "$inp": 90, "$cls": 0.02})
		if i >= 8 {
			add(at.Add(30*time.Second), "$contact", s, "Mobile", "/menu", "", false, map[string]any{"channel": "whatsapp"})
		}
	}
	add(at, "$pageview", "unknown", "Desktop", "/", "", false, nil) // no ending seen: never counted as a quick leave
	add(at, "$pageview", "ai", "Desktop", "/docs/a", "chatgpt.com", false, nil)
	add(at, "$pageview", "deep", "Desktop", "/docs/b", "", false, nil)
	add(at, "$pageview", "bot", "Desktop", "/", "", true, nil)
	add(at.Add(5*time.Second), "$pageview", "deep", "Desktop", "/thanks/x", "", false, nil)
	add(at.Add(time.Second), "signed_up", "ai", "Desktop", "", "", false, nil) // a goal sent with no page address still counts
	add(now.AddDate(0, 0, -100), "$pageview", "old", "Desktop", "/", "", false, nil)
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := ev.DB().Exec(`INSERT INTO error_events (id, project_id, environment, timestamp, received_at, issue_id, session_id, occurrences) VALUES ('0193a0b0-0000-7000-8000-000000009901', 1, 'production', ?, ?, 'i', 'm1', 3)`, at, at); err != nil {
		t.Fatal(err)
	}
	v, err := ReadVisits(ctx, ev.DB(), 1, "", []Goal{{"path", "/thanks/*"}, {"event", "signed_up"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	m := v.Page("/menu")
	if v.Visits != 13 || m == nil || m.Visits != 10 || m.Phone != 10 || m.Errors != 1 {
		t.Fatalf("visits %d, menu %+v", v.Visits, m)
	}
	if l := v.Devices["mobile"]; l.Measured != 10 || l.Quick != 6 {
		t.Fatalf("phones %+v", l)
	}
	if l := v.Devices["desktop"]; l.Quick != 0 || l.Measured != 0 {
		t.Fatalf("desktop %+v", l)
	}
	if v.Speed["mobile"].LCP.Float64 != 4200 || m.Speed["mobile"].Loads != 10 {
		t.Fatalf("speed %+v", v.Speed)
	}
	if v.Channels[0].Name != "WhatsApp" || v.Channels[0].Converted != 2 || v.Converted != 4 || v.Contacts != 2 {
		t.Fatalf("channels %+v converted %d", v.Channels, v.Converted)
	}
	if v.AI != 1 || v.DeepDirect != 1 || v.Week != 13 || v.WeekWas != 0 || v.First.Year() != 2026 || v.First.Month() != 9 {
		t.Fatalf("%+v", v)
	}
	if other, _ := ReadVisits(ctx, ev.DB(), 2, "", nil, now); !other.First.IsZero() || other.Visits != 0 {
		t.Fatal("another project's visits")
	}
}

// an app and docs counted in the same project are not pages of the site
func TestVisitsOnTheSiteOnly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 256, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	at := now.AddDate(0, 0, -3)
	var rows []store.Event
	add := func(after time.Duration, event, session, u, path string) {
		ms := at.Add(after).UnixMilli()
		p := map[string]any{"$pathname": path, "$lcp": 2000}
		if u != "" {
			p["$current_url"] = u + path
		}
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)+1), Event: event, Timestamp: ms, ReceivedAt: ms, DeviceID: "d" + session, SessionID: session, DeviceType: "Desktop", Properties: p, AccountIDs: map[string]string{}})
	}
	add(0, "$pageview", "a", "https://shop.dev", "/pricing")
	add(time.Second, "$pageview", "a", "https://app.shop.dev", "/welcome") // signing up on the app still counts for the site
	add(0, "$pageview", "b", "https://www.shop.dev", "/")
	add(0, "$pageview", "c", "https://app.shop.dev", "/p/7/web")
	add(time.Second, "$web_vitals", "c", "https://app.shop.dev", "/p/7/web")
	add(0, "$pageview", "d", "https://docs.shop.dev", "/quickstart")
	add(0, "$pageview", "e", "", "/about")
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	v, err := ReadVisits(ctx, ev.DB(), 1, "www.shop.dev:443", []Goal{{"path", "/welcome"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if v.Visits != 3 || v.Converted != 1 || v.Week != 3 || v.Page("/p/7/web") != nil || v.Page("/quickstart") != nil || len(v.Speed) != 0 {
		t.Fatalf("visits %d, converted %d, week %d, pages %+v, speed %v", v.Visits, v.Converted, v.Week, v.Pages, v.Speed)
	}
}
