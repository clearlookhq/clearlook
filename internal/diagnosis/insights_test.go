package diagnosis

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// every insight from a store filled with the visits that should show it
func TestInsights(t *testing.T) {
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
	n := 0
	add := func(s, event, path, dev string, after time.Duration, f func(*store.Event)) {
		n++
		e := store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", n), Event: event, Timestamp: at.Add(after).UnixMilli(), ReceivedAt: at.UnixMilli(), DeviceID: "d" + s, SessionID: s, DeviceType: dev, Channel: "Direct", Browser: "Chrome", Properties: map[string]any{"$pathname": path}, AccountIDs: map[string]string{}}
		if f != nil {
			f(&e)
		}
		rows = append(rows, e)
	}
	from := func(ch, ref string) func(*store.Event) {
		return func(e *store.Event) { e.Channel, e.ReferrerDomain = ch, ref }
	}
	for i := 0; i < 200; i++ { // phones land, 150 leave at once; 40 press a picture that does nothing; two act
		s := fmt.Sprint("m", i)
		add(s, "$pageview", "/", "Mobile", 0, nil)
		end := 2 * time.Second
		if i >= 150 {
			end = 40 * time.Second
		}
		if i < 40 {
			add(s, "dead_click", "/", "Mobile", time.Second, func(e *store.Event) { e.Properties["$el"] = "main>div>img" })
		}
		if i < 5 { // these opened another page after pressing it
			add(s, "$pageview", "/work", "Mobile", 20*time.Second, nil)
		}
		add(s, "$pageleave", "/", "Mobile", end, nil)
		add(s, "$web_vitals", "/", "Mobile", end, func(e *store.Event) { e.CountryCode, e.OS, e.Properties["$lcp"] = "NG", "Android", 6100 })
		if i >= 198 {
			add(s, "signed_up", "/", "Mobile", 30*time.Second, nil)
		}
	}
	for i := 0; i < 100; i++ { // computers: 30 from a newsletter, 20 of them act
		s := fmt.Sprint("c", i)
		src := from("Direct", "")
		if i < 30 {
			src = func(e *store.Event) { e.Channel, e.UTMSource = "Email", "newsletter" }
		}
		add(s, "$pageview", "/signup", "Desktop", 0, src)
		add(s, "$web_vitals", "/signup", "Desktop", time.Second, func(e *store.Event) { e.CountryCode, e.OS, e.Properties["$lcp"] = "GB", "macOS", 1200 })
		if i < 20 {
			add(s, "signed_up", "/signup", "Desktop", 30*time.Second, nil)
		}
	}
	for i := 0; i < 12; i++ { // looked hard and left
		for j, p := range []string{"/", "/work", "/pricing", "/about"} {
			add(fmt.Sprint("l", i), "$pageview", p, "Desktop", time.Duration(j*15)*time.Second, nil)
		}
	}
	for i := 0; i < 9; i++ {
		add(fmt.Sprint("g", i), "$pageview", "/old", "Desktop", 0, from("Referral", "news.ycombinator.com"))
	}
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		if _, err := ev.DB().Exec(`INSERT INTO error_events (id, project_id, environment, timestamp, received_at, issue_id, session_id) VALUES (?, 1, 'production', ?, ?, 'i', ?)`, fmt.Sprintf("0193a0b0-0000-7000-8000-9%011d", i), at.Add(2*time.Second), at, fmt.Sprint("c", i)); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"l1", "l2", "m30"} {
		if _, err := ev.DB().Exec(`INSERT INTO replay_chunks (project_id, session_id, window_id, seq, file, first_ts, last_ts, received_at, bytes, raw_bytes, events) VALUES (1, ?, 'w', 0, 'f', ?, ?, ?, 1, 1, 1)`, s, at, at, at); err != nil {
			t.Fatal(err)
		}
	}
	goals := []Goal{{"event", "signed_up"}}
	in := site()
	in.Now = now
	if in.Visits, err = ReadVisits(ctx, ev.DB(), 1, "", goals, now); err != nil {
		t.Fatal(err)
	}
	in.Lived = ReadLived(ctx, ev.DB(), nil, 1, "", goals, []string{"/old"}, now)
	t.Logf("%+v", in.Lived)
	in.Lived.Reads, in.Lived.Read = 412, "/"
	in.Outages = []Outage{{Start: at, End: at.Add(40 * time.Minute)}}
	in.Google = &GoogleData{State: "ok", At: now, Since: now.AddDate(0, -3, 0), Inspections: map[string]gsc.Inspection{"/": {CoverageState: "Submitted and indexed"}, "/work": {CoverageState: "Crawled - currently not indexed"}},
		Now:     gsc.Numbers{Pages: map[string]gsc.Row{"/": {Impressions: 1900, Clicks: 11, Position: 6.2}}},
		Queries: []Asking{{strings.SplitN(bare(hostOnly(in.Host)), ".", 2)[0], 900}, {"brand designer lagos", 12}}}
	r := Diagnose(in)
	got := map[string]Insight{}
	for _, i := range r.Insights {
		t.Logf("%s %s | %s | %v/%v %v", i.ID, i.Title, i.Text, i.A, i.B, i.Replays)
		got[i.ID] = i
		if strings.ContainsAny(i.Title+i.Text, "—–{}") || strings.Contains(i.Title+i.Text, "%!") {
			t.Errorf("%s: copy %q %q", i.ID, i.Title, i.Text)
		}
	}
	for k := 1; k <= 13; k++ {
		if _, ok := got[fmt.Sprint("P", k)]; !ok {
			t.Errorf("P%d says nothing", k)
		}
	}
	if p := got["P1"]; p.A != 35 || p.B != 40 || len(p.Replays) != 1 {
		t.Errorf("P1 %+v", p)
	}
	if p := got["P7"]; p.A != 25 || p.B != 100 {
		t.Errorf("P7 %+v", p)
	}
	if p := got["P10"]; p.A != 9 || p.B != 9 {
		t.Errorf("P10 %+v", p)
	}
	if p := got["P13"]; p.A != 12 || len(p.Replays) != 2 {
		t.Errorf("P13 %+v", p)
	}
	// a quiet site, and a site that isn't ours, are told nothing
	in.Visits.Visits = 49
	if len(Diagnose(in).Insights) != 0 {
		t.Error("49 visits are too few")
	}
	in.Visits.Visits, in.Outside = 321, true
	if len(Diagnose(in).Insights) != 0 {
		t.Error("a public check has no visitors")
	}
}

func TestPressedName(t *testing.T) {
	for sel, want := range map[string]string{"#pay-now": "“pay now”", "main>div:nth-child(2)>img": "a picture", `[data-testid="open_menu"]`: "“open menu”", "section>div": "a part of the page", "#root>div>button:nth-child(3)": "a button", "": "a part of the page"} {
		if got := pressedName(sel); got != want {
			t.Errorf("%q: %s, want %s", sel, got, want)
		}
	}
}
