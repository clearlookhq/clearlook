package diagnosis

import (
	"context"
	"errors"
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

type weekSearch struct {
	fakeSearch
	asked []string
	down  bool
}

func (f *weekSearch) Split(_ context.Context, _ int64, _, dim string, from, to time.Time) ([]gsc.Row, error) {
	if f.down {
		return nil, errors.New("down")
	}
	f.asked = append(f.asked, from.Format("2006-01-02")+" "+to.Format("2006-01-02"))
	return []gsc.Row{{Key: "north light", Impressions: 60, Clicks: 30, Position: 1}, {Key: "northlight studio lagos", Impressions: 40, Clicks: 10, Position: 2}, {Key: "brand designer lagos", Impressions: 200, Clicks: 2, Position: 10 + float64(len(f.asked))}, {Key: "ada@example.com", Impressions: 5, Position: 50}}, nil
}

func TestWeekByWeek(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newService(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 256, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	s.Events = ev.DB()
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC) // a Wednesday
	n := 0
	visit := func(day time.Time, channel, from string) store.Event {
		n++
		return store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", n), Event: "$pageview", Timestamp: day.UnixMilli(), DeviceID: fmt.Sprint(n), SessionID: fmt.Sprint(n), Channel: channel, ReferrerDomain: from, Properties: map[string]any{"$pathname": "/"}, AccountIDs: map[string]string{}}
	}
	old, late, today := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC), now.Add(-time.Hour)
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, []store.Event{
		visit(old, "Referral", "blog.example.org"), visit(late, "Referral", "blog.example.org"), visit(late, "Referral", "new.example.net"), visit(late, "Referral", "new.example.net"),
		visit(late, "Referral", "www.northlight.com"), visit(late, "Referral", "localhost"), visit(late, "Organic search", "google.com"), visit(today, "Referral", "notyet.example.com"),
	}); err != nil {
		t.Fatal(err)
	}
	f := &weekSearch{}
	s.Search = f
	in := &Input{Now: now, Host: "northlight.com", Google: &GoogleData{State: "ok"}}
	w := s.weeks(ctx, 1, in)
	if len(f.asked) != 8 || f.asked[7] != "2026-11-30 2026-12-06" && f.asked[7] != "2026-12-07 2026-12-13" {
		t.Fatal(f.asked)
	}
	x := w.Names[7]
	if x.Own != (Tally{100, 40, 1.4}) || x.Rest.Shown != 205 || x.Top[0].Q != "brand designer lagos" || x.Top[0].Was != x.Top[0].Place-1 || strings.Contains(fmt.Sprint(x.Top), "ada@") {
		t.Errorf("%+v", x)
	}
	if len(w.New) != 1 || w.New[0] != (NewLink{"new.example.net", 2, "2026-12-07"}) {
		t.Errorf("%+v", w.New)
	}
	// kept: nothing is asked twice, and the visits can be gone
	if s.weeks(ctx, 1, in); len(f.asked) != 8 {
		t.Error("asked again", len(f.asked))
	}
	ev.DB().Exec(`DELETE FROM events`)
	f.down = true
	if w = s.weeks(ctx, 1, in); len(w.New) != 1 || len(w.Names) != 8 {
		t.Errorf("%+v", w)
	}
	if l := w.news("2026-12-14T00:00:00Z"); len(l) != 1 || l[0] != "A new site sent you visitors: new.example.net." {
		t.Error(l)
	}
	w.Names[6].Own.Shown = 50
	if l := w.news("2026-12-21T00:00:00Z"); len(l) != 1 || !strings.Contains(l[0], "up from 50") {
		t.Error(l)
	}
	if (*Weeks)(nil).news("x") != nil {
		t.Error("nothing is no news")
	}
	for host, want := range map[string]string{"www.clearlook.dev": "clearlook", "shop.example-co.com": "exampleco", "a.co.uk": "a", "x.com": "x"} {
		if got := siteName(host); got != want {
			t.Errorf("%s: %s", host, got)
		}
	}
}
