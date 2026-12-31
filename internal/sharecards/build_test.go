package sharecards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/revenue"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* The PRD's edge cases about numbers, on a site whose every day is made up here */

type world struct {
	*Service
	db     *sql.DB
	perDay func(day time.Time) float64 // visitors a day
	sales  func(day time.Time) float64
	box    *memory
}

type memory struct {
	mu   sync.Mutex
	m    map[string][]byte
	down bool
}

func (b *memory) Put(_ context.Context, k string, v []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down {
		return errors.New("away")
	}
	b.m[k] = v
	return nil
}

func (b *memory) Get(_ context.Context, k string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if v, ok := b.m[k]; ok && !b.down {
		return v, nil
	}
	return nil, errors.New("none")
}

func (b *memory) DeletePrefix(_ context.Context, p string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.m {
		if strings.HasPrefix(k, p) {
			delete(b.m, k)
		}
	}
	return nil
}

func (b *memory) count() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.m) }

var today = time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)

func newWorld(t *testing.T, since int, perDay func(time.Time) float64) *world {
	t.Helper()
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'O', 'o')`)
	if _, err := db.Exec(`INSERT INTO projects (id, organisation_id, name, timezone, settings) VALUES (1, 1, 'Shop', 'UTC', json_object('site_url', 'https://www.shop.example'))`); err != nil {
		t.Fatal(err)
	}
	w := &world{db: db, perDay: perDay, sales: func(time.Time) float64 { return 0 }, box: &memory{m: map[string][]byte{}}}
	began0 := today.AddDate(0, 0, -since)
	days := func(from, to time.Time, f func(time.Time) float64) (sum float64) {
		for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
			if !d.Before(midnight(began0, time.UTC, 0)) && !d.After(today) {
				sum += f(d)
			}
		}
		return
	}
	w.Service = &Service{DB: db, Now: func() time.Time { return today }, Hosted: true, PublicURL: "https://clearlook.dev", Bucket: w.box}
	w.ready()
	for _, k := range []string{"web", "raw", "money"} {
		w.firsts.Store("1 "+k, began{at: began0, ok: true, until: today.AddDate(1, 0, 0)})
	}
	w.Ask = func(_ context.Context, _ int64, raw []byte) (int, any) {
		var q struct {
			Kind, Interval string
			Range          struct{ From, To time.Time }
			Filters        []any
		}
		json.Unmarshal(raw, &q)
		row := func(m map[string]any) [][]map[string]any { return [][]map[string]any{{m}} }
		v := days(q.Range.From, q.Range.To, w.perDay)
		switch q.Kind {
		case "web_overview":
			if len(q.Filters) > 0 { // nobody came from an AI assistant
				v = 0
			}
			return 200, map[string]any{"results": row(map[string]any{"visitors": v, "visits": v, "pageviews": v * 3})}
		case "web_series":
			step := map[string]int{"day": 1, "week": 7}[q.Interval]
			var out []map[string]any
			if step == 0 { // an hour at a time: all of a day comes at noon
				for d := q.Range.From; d.Before(q.Range.To); d = d.Add(time.Hour) {
					out = append(out, map[string]any{"t": d.Format("2006-01-02T15:04:05Z"), "value": map[bool]float64{true: w.perDay(d)}[d.Hour() == 12]})
				}
				return 200, map[string]any{"results": [][]map[string]any{out}}
			}
			for d := q.Range.From; d.Before(q.Range.To); d = d.AddDate(0, 0, step) {
				out = append(out, map[string]any{"t": d.Format("2006-01-02T15:04:05Z"), "value": days(d, d.AddDate(0, 0, step), w.perDay)})
			}
			return 200, map[string]any{"results": [][]map[string]any{out}}
		case "web_breakdown":
			return 200, map[string]any{"results": [][]map[string]any{{{"key": "NG"}, {"key": "GH"}, {"key": "KE"}}}}
		case "web_contacts":
			return 200, map[string]any{"results": [][]map[string]any{{{"contacts": math.Floor(v / 10)}}, {{"key": "whatsapp", "contacts": math.Floor(v / 20)}}}}
		}
		return 200, map[string]any{"results": [][]map[string]any{{}}}
	}
	w.Service.Revenue = func(_ context.Context, _ int64, by, cur string, from, to time.Time, _ *time.Location) (revenue.DimReport, error) {
		v := days(midnight(from, time.UTC, 0), to, w.sales)
		return revenue.DimReport{Any: true, Currency: first(cur, "NGN"), Revenue: v, Payments: int(v / 1000), Customers: int(v / 2000)}, nil
	}
	return w
}

func flat(n float64) func(time.Time) float64 { return func(time.Time) float64 { return n } }

func (w *world) note(s *Snapshot, code string) bool {
	for _, n := range s.Notes {
		if n.Code == code {
			return true
		}
	}
	return false
}

func build(t *testing.T, w *world, a Ask) *Snapshot {
	t.Helper()
	s, err := w.Build(context.Background(), 1, a)
	if err != nil {
		t.Fatalf("%+v: %v", a, err)
	}
	return s
}

func TestEarlierTooSmall(t *testing.T) {
	// 4 a day, then 100 a day: 28 the week before, so "+2,400%" is never said
	w := newWorld(t, 60, func(d time.Time) float64 {
		if d.Before(midnight(today, time.UTC, -6)) {
			return 4
		}
		return 100
	})
	s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "7d"})
	if s.Change != nil || !w.note(s, "change_hidden") || s.Value != 700 {
		t.Errorf("%v %+v", s.Value, s.Notes)
	}
	if _, err := w.Build(context.Background(), 1, Ask{Type: "growth", Metric: "nothing"}); err == nil {
		t.Error("a number that isn't there")
	}
}

func TestTinyAndZero(t *testing.T) {
	w := newWorld(t, 60, func(d time.Time) float64 {
		if d.Day() == 12 && d.Month() == 12 {
			return 3
		}
		return 0
	})
	s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "7d"})
	if s.Value != 3 || !w.note(s, "small") || s.Change != nil {
		t.Errorf("3 visitors: %+v", s)
	}
	_, err := w.Build(context.Background(), 1, Ask{Type: "weekly", Metric: "visitors", Period: "last_week", Lang: "en"})
	if err != nil {
		t.Errorf("last week had 3: %v", err)
	}
	var r *Refusal
	if _, err = w.Build(context.Background(), 1, Ask{Type: "single", Metric: "visitors", Period: "today"}); !errors.As(err, &r) || r.Code != "zero" {
		t.Errorf("nothing today: %v", err)
	}
}

func TestFallAndGap(t *testing.T) {
	w := newWorld(t, 60, func(d time.Time) float64 {
		if d.Before(midnight(today, time.UTC, -6)) {
			return 100
		}
		if d.Day() == 10 {
			return 0
		}
		return 80
	})
	s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "7d"})
	if s.Change == nil || math.Round(*s.Change) != -31 || !w.note(s, "down") {
		t.Errorf("a fall: %v %+v", s.Change, s.Notes)
	}
	if !s.Gap || !w.note(s, "gap") {
		t.Error("a day with nothing at all isn't mentioned")
	}
}

func TestStartedPartWay(t *testing.T) {
	w := newWorld(t, 3, flat(50))
	s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "7d"})
	if !s.Period.Trimmed || !s.Period.From.Equal(time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)) || s.Change != nil || s.Value != 200 || len(s.Points) != 4 {
		t.Errorf("%+v, %d bars, %v", s.Period, len(s.Points), s.Value)
	}
	if strings.Contains(s.Period.Label, "7") {
		t.Errorf("the label still says seven days: %q", s.Period.Label)
	}
}

func TestBestWeekOnlyWhenItIs(t *testing.T) {
	up := func(d time.Time) float64 { return 100 + float64(d.YearDay())/10 }
	w := newWorld(t, 100, up)
	if s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "last_week"}); s.Line == "" {
		t.Error("the best week of the year, unsaid")
	}
	w = newWorld(t, 100, func(d time.Time) float64 {
		if d.Month() == 11 {
			return 500
		}
		return up(d)
	})
	if s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "last_week"}); s.Line != "" {
		t.Errorf("November was busier: %q", s.Line)
	}
	w = newWorld(t, 20, up)
	if s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "last_week"}); s.Line != "" {
		t.Errorf("two weeks to compare with: %q", s.Line)
	}
}

func TestMilestone(t *testing.T) {
	w := newWorld(t, 99, flat(110)) // 11,000 by today
	s := build(t, w, Ask{Type: "milestone", Metric: "visitors"})
	if s.Value != 10_000 || s.Days != 91 || s.face(Exact).Main != "10,000" { // 91 × 110 = 10,010
		t.Errorf("%v in %d days, %q", s.Value, s.Days, s.face(Exact).Main)
	}
	if got := s.Points[len(s.Points)-1].V; got != 10_000 {
		t.Errorf("the last bar is %v", got)
	}
	w.sales = flat(30_000) // 3 million
	if s := build(t, w, Ask{Type: "milestone", Metric: "revenue"}); s.Value != 1_000_000 || s.face(Exact).Main != "₦1M" {
		t.Errorf("first million: %v %q", s.Value, s.face(Exact).Main)
	}
	w = newWorld(t, 10, flat(2))
	var r *Refusal
	if _, err := w.Build(context.Background(), 1, Ask{Type: "milestone", Metric: "visitors"}); !errors.As(err, &r) || r.Code != "no_milestone" {
		t.Errorf("22 visitors: %v", err)
	}
}

func TestMoneyDefaults(t *testing.T) {
	w := newWorld(t, 100, flat(50))
	w.sales = func(d time.Time) float64 {
		if d.Month() == 11 {
			return 40_000
		}
		return 20_000
	}
	s := build(t, w, Ask{Type: "revenue", Period: "last_month"})
	if s.DefaultMode() != Hidden || s.Change == nil || s.Currency != "NGN" {
		t.Errorf("%v %v", s.DefaultMode(), s.Change)
	}
	// payments in another currency in those days: the page says converted
	for i, c := range []string{"NGN", "USD"} {
		w.db.Exec(`INSERT INTO payments (project_id, provider, external_id, amount_minor, currency, paid_at) VALUES (1, 'paystack', ?, 100, ?, '2026-11-10T10:00:00Z')`, fmt.Sprint(i), c)
	}
	if s = build(t, w, Ask{Type: "revenue", Period: "last_month"}); !s.Converted {
		t.Error("two currencies, and not said")
	}
	// two sales the month before are not a month to compare with
	w.sales = func(d time.Time) float64 {
		if d.Month() == 11 {
			return 40_000
		}
		if d.Month() == 10 && d.Day() < 3 {
			return 1000
		}
		return 0
	}
	if s = build(t, w, Ask{Type: "revenue", Period: "last_month"}); s.Change != nil || s.DefaultMode() == Hidden {
		t.Errorf("%v %v", s.Change, s.DefaultMode())
	}
}

func TestSpikeIsFlagged(t *testing.T) {
	w := newWorld(t, 60, flat(100))
	w.db.Exec(`PRAGMA foreign_keys = OFF`)
	cols := map[string]any{"project_id": 1, "metric": "visitors", "direction": "up", "window_from": "2026-12-12T00:00:00Z", "window_to": "2026-12-12T03:00:00Z"}
	insertAny(t, w.db, "anomalies", cols)
	if s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "7d"}); !w.note(s, "spike") {
		t.Errorf("%+v", s.Notes)
	}
}

// insertAny fills a table's other required columns with something, so a test names only what it means
func insertAny(t *testing.T, db *sql.DB, table string, cols map[string]any) {
	t.Helper()
	rows, err := db.Query(`SELECT name, type, "notnull", dflt_value IS NOT NULL, pk FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, typ string
		var must, has bool
		var pk int
		rows.Scan(&name, &typ, &must, &has, &pk)
		if _, ok := cols[name]; !ok && must && !has {
			if cols[name] = any("x"); strings.Contains(typ, "INT") || strings.Contains(typ, "REAL") {
				cols[name] = 1
			}
		}
	}
	rows.Close()
	var names, marks []string
	var vals []any
	for k, v := range cols {
		names, marks, vals = append(names, k), append(marks, "?"), append(vals, v)
	}
	if _, err := db.Exec(`INSERT INTO `+table+` (`+strings.Join(names, ",")+`) VALUES (`+strings.Join(marks, ",")+`)`, vals...); err != nil {
		t.Fatal(err)
	}
}

func TestPicturesKeptAndForgotten(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, 60, flat(100))
	s := build(t, w, Ask{Type: "weekly", Metric: "visitors", Period: "7d"})
	o := Options{ShowSite: true, Link: true}
	if err := o.check(s); err != nil {
		t.Fatal(err)
	}
	c, err := w.save(ctx, 1, 0, "", s, o)
	if err != nil {
		t.Fatal(err)
	}
	wait := func(n int) bool {
		for i := 0; i < 200; i++ {
			if w.box.count() == n {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	a, err := w.Image(ctx, c, "wide", 0)
	if err != nil || !wait(1) {
		t.Fatalf("%v, %d kept", err, w.box.count())
	}
	w.recent.drop("")
	if b, err := w.Image(ctx, c, "wide", 0); err != nil || string(a) != string(b) {
		t.Error("the kept picture isn't the one drawn")
	}
	// the bucket is away: drawn all the same
	w.box.down = true
	w.recent.drop("")
	if b, err := w.Image(ctx, c, "square", 0); err != nil || len(b) == 0 {
		t.Errorf("with the bucket away: %v", err)
	}
	w.box.down = false
	// a card read back later draws the same letters in the same places
	again, _ := scan(w.db.QueryRow(`SELECT `+cardCols+` FROM share_cards WHERE code = ?`, c.Code))
	w.recent.drop("")
	w.box.DeletePrefix(ctx, "")
	if b, _ := w.Image(ctx, again, "wide", 0); string(a) != string(b) {
		t.Error("a card from the database is another picture")
	}
	wait(1)
	if err := w.Forget(ctx, 1); err != nil || !wait(0) {
		t.Errorf("the site went and %d pictures stayed", w.box.count())
	}
}
