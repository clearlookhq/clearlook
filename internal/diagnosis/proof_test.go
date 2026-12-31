package diagnosis

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func draws(r *rand.Rand, n int, mean, stay float64) (out []tally) {
	for i := 0; i < n; i++ {
		v := math.Max(0, math.Round(mean+r.NormFloat64()*math.Sqrt(mean)*1.3))
		q := 0.0
		for k := 0; k < int(v); k++ {
			if r.Float64() > stay {
				q++
			}
		}
		out = append(out, tally{visits: v, search: v, measured: v, quick: q})
	}
	return
}

// chance alone is hardly ever called a result, and never credited when the whole site moved
func TestCompare(t *testing.T) {
	const n = 400
	calls := func(metric string, was, now, restWas, restNow, s0, s1, r0, r1 float64) (better, worse, few int) {
		for s := int64(0); s < n; s++ {
			r := rand.New(rand.NewSource(s))
			_, dir, ok := compare(metric, side{draws(r, 28, was, s0), draws(r, 28, now, s1)}, side{draws(r, 28, restWas, r0), draws(r, 28, restNow, r1)}, 1)
			switch {
			case !ok:
				few++
			case dir > 0:
				better++
			case dir < 0:
				worse++
			}
		}
		return
	}
	for _, x := range []struct {
		name           string
		metric         string
		a, b, c, d     float64
		p, q, r, s     float64
		better, atMost int
	}{
		{"nothing happened", "search", 20, 20, 60, 60, .5, .5, .5, .5, 0, n * 4 / 100},
		{"nothing happened to who stays", "stayed", 20, 20, 60, 60, .4, .4, .4, .4, 0, n * 4 / 100},
		{"the whole site rose: no credit", "search", 20, 32, 60, 96, .5, .5, .5, .5, 0, n * 4 / 100},
		{"everyone stays longer: no credit", "stayed", 40, 40, 80, 80, .4, .55, .4, .55, 0, n * 4 / 100},
		{"half as many again", "search", 20, 30, 60, 60, .5, .5, .5, .5, n * 95 / 100, n},
		{"more people stay", "stayed", 20, 20, 60, 60, .38, .58, .4, .4, n * 95 / 100, n},
		{"held while the rest fell", "search", 30, 30, 90, 55, .5, .5, .5, .5, n * 90 / 100, n},
	} {
		b, w, few := calls(x.metric, x.a, x.b, x.c, x.d, x.p, x.q, x.r, x.s)
		t.Logf("%-34s better %d worse %d too few %d of %d", x.name, b, w, few, n)
		if b < x.better || b > x.atMost || few > 0 || w > n*4/100 {
			t.Errorf("%s: better %d worse %d too few %d", x.name, b, w, few)
		}
	}
	// 200 visits a month to the site, a few of them here: too early
	if _, _, few := calls("stayed", 1, 1, 6, 6, .4, .9, .4, .4); few != n {
		t.Fatalf("a small site got an answer: %d of %d", n-few, n)
	}
}

// visitsFor fills the store: each day a number of visits to a page, a share of them staying
type visitsFor struct {
	page       string
	day        float64
	stay       float64
	dev, refer string
}

func fillDays(t *testing.T, ev *tiny.Events, from, to time.Time, seed int64, kinds func(day time.Time) []visitsFor) {
	r := rand.New(rand.NewSource(seed))
	var rows []store.Event
	n := int(seed) * 1_000_000
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		for _, k := range kinds(d) {
			c := int(math.Max(0, math.Round(k.day+r.NormFloat64()*math.Sqrt(k.day))))
			for i := 0; i < c; i++ {
				n++
				id := fmt.Sprint("s", n)
				at := d.Add(time.Duration(r.Intn(80000)) * time.Second)
				ch := map[string]string{"": "Direct", "www.google.com": "Organic Search"}[k.refer]
				add := func(event string, at time.Time, p map[string]any) {
					n++
					p["$pathname"] = k.page
					rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", n), Event: event, Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(), DeviceID: "d" + id, SessionID: id, DeviceType: k.dev, ReferrerDomain: k.refer, Channel: ch, Properties: p, AccountIDs: map[string]string{}})
				}
				add("$pageview", at, map[string]any{})
				end := 3 * time.Second
				if r.Float64() < k.stay {
					end = 50 * time.Second
				}
				add("$pageleave", at.Add(end), map[string]any{})
			}
		}
	}
	for i := 0; i < len(rows); i += 5000 {
		if _, err := ev.Append(context.Background(), fmt.Sprint(seed, "-", i), store.Scope{ProjectID: 1, Environment: "production"}, rows[i:min(i+5000, len(rows))]); err != nil {
			t.Fatal(err)
		}
	}
}

type seer struct {
	fakeSearch
	crawled time.Time
	index   string
}

func (f *seer) Inspect(context.Context, int64, string) (gsc.Inspection, error) {
	return gsc.Inspection{Verdict: "PASS", CoverageState: "Submitted and indexed", LastCrawlTime: f.crawled.Format(time.RFC3339), IndexingState: f.index}, nil
}

func proving(t *testing.T) (*Service, *shop, *tiny.Events, *time.Time) {
	s, x, _ := newService(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(context.Background(), dir, 256, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	s.Events = ev.DB()
	clock := at
	s.Now = func() time.Time { return clock }
	return s, x, ev, &clock
}

func proofOf(a Answer, id string) *Proof {
	for i := range a.Proofs {
		if a.Proofs[i].ID == id {
			return &a.Proofs[i]
		}
	}
	return nil
}

func steps(p *Proof) string {
	var out []string
	for _, x := range p.Steps {
		out = append(out, x.ID+":"+x.State)
	}
	return strings.Join(out, " ")
}

// the whole way: noindex taken off, seen at the next check, read by Google, more people, proven, undone
func TestProofFromFixToProven(t *testing.T) {
	ctx := context.Background()
	s, x, ev, clock := proving(t)
	var told []Alert
	s.Tell = func(_ context.Context, a Alert) { told = append(told, a) }
	g := &seer{fakeSearch: fakeSearch{site: "sc-domain:127.0.0.1"}, crawled: at.AddDate(0, 0, -3)}
	g.site = x.srv.URL + "/"
	s.Search = g
	fixed := at.Truncate(24 * time.Hour)
	fillDays(t, ev, fixed.AddDate(0, 0, -40), fixed.AddDate(0, 0, 45), 1, func(d time.Time) []visitsFor {
		home := 4.0
		if d.After(fixed.AddDate(0, 0, 3)) {
			home = 14
		}
		return []visitsFor{{"/", home, 0.6, "Mobile", "www.google.com"}, {"/menu", 18, 0.6, "Desktop", "www.google.com"}}
	})
	x.home = doc("Ada's Bakery", `<meta name="robots" content="noindex">`, long)
	if err := s.Check(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if a := s.Latest(ctx, 1); a.Report.Verdict.Cause != "A2" || len(a.Proofs) != 0 {
		t.Fatalf("%+v %+v", a.Report.Verdict, a.Proofs)
	}
	// taken off: the next check says so at once
	*clock = at.Add(time.Hour)
	x.set(func() { x.home = doc("Ada's Bakery", "", long) })
	s.Check(ctx, 1)
	p := proofOf(s.Latest(ctx, 1), "A2")
	if p == nil || p.State != "proving" || steps(p) != "fixed:done google:now visitors:waiting outcome:waiting" || p.Pages[0] != "/" {
		t.Fatalf("%+v", p)
	}
	// Google reads it two days later
	g.crawled = at.AddDate(0, 0, 2)
	*clock = at.AddDate(0, 0, 4)
	s.Check(ctx, 1)
	if p = proofOf(s.Latest(ctx, 1), "A2"); !strings.HasPrefix(steps(p), "fixed:done google:done visitors:") || p.Outcome != nil {
		t.Fatalf("%s %+v", steps(p), p)
	}
	if !strings.Contains(p.Text, "Too early") {
		t.Fatal(p.Text)
	}
	// two whole weeks on
	*clock = at.AddDate(0, 0, 20)
	s.Check(ctx, 1)
	p = proofOf(s.Latest(ctx, 1), "A2")
	if p.State != "proven" || p.Outcome == nil || p.Outcome.Low <= p.Outcome.Was || p.Outcome.Alone || steps(p) != "fixed:done google:done visitors:done outcome:done" {
		t.Fatalf("%s %+v %+v", steps(p), p, p.Outcome)
	}
	if !strings.Contains(p.Text, "visits from search rose from") || !strings.Contains(p.Text, "between") || !strings.Contains(p.Outcome.Compared, "pages you didn't touch") {
		t.Fatalf("%s / %s", p.Text, p.Outcome.Compared)
	}
	t.Log(p.Text)
	t.Log(p.Outcome.Compared)
	// four weeks settle it, and it stays settled
	*clock = at.AddDate(0, 0, 33)
	s.Check(ctx, 1)
	var closed int
	s.DB.QueryRow(`SELECT count(*) FROM diagnosis_proofs WHERE closed_at IS NOT NULL AND state = 'proven'`).Scan(&closed)
	if closed != 1 {
		t.Fatal("not closed")
	}
	// a Google update in those weeks: the same numbers, but it isn't called proof
	s.DB.Exec(`INSERT INTO google_updates (id, title, kind, started_at, ended_at, url) VALUES ('u', 'December 2026 core update', 'Ranking', ?, NULL, 'x')`, at.AddDate(0, 0, 5).Format(time.RFC3339))
	s.DB.Exec(`UPDATE diagnosis_proofs SET closed_at = NULL`)
	s.Check(ctx, 1)
	if p = proofOf(s.Latest(ctx, 1), "A2"); p.State != "mixed" || p.Outcome.Update == "" {
		t.Fatalf("%+v", p)
	}
	// undone: reopened, told once, and no longer claimed
	x.set(func() { x.home = doc("Ada's Bakery", `<meta name="robots" content="noindex">`, long) })
	*clock = at.AddDate(0, 0, 34)
	s.Check(ctx, 1)
	a := s.Latest(ctx, 1)
	if proofOf(a, "A2") != nil || a.Report.Verdict.Cause != "A2" || len(told) != 1 || !strings.HasPrefix(told[0].Title, "Back after it was fixed") {
		t.Fatalf("%+v %+v", a.Proofs, told)
	}
	s.Check(ctx, 1)
	if len(told) != 1 {
		t.Fatal("told twice")
	}
}

// speed on a site with 200 visits: too early, and after two months it says it never could
func TestProofTooEarly(t *testing.T) {
	ctx := context.Background()
	s, _, ev, clock := proving(t)
	fixed := at.Truncate(24 * time.Hour)
	fillDays(t, ev, fixed.AddDate(0, 0, -30), fixed.AddDate(0, 0, 70), 2, func(time.Time) []visitsFor {
		return []visitsFor{{"/", 1, 0.5, "Mobile", ""}, {"/menu", 5, 0.5, "Mobile", ""}}
	})
	s.DB.Exec(`INSERT INTO diagnosis_issues (project_id, id, first_seen, last_seen, pages) VALUES (1, 'B1', 'x', 'x', '["/"]')`)
	if err := fixedNow(ctx, s.DB, 1, "B1", at.Format(time.RFC3339), nil); err != nil {
		t.Fatal(err)
	}
	*clock = at.AddDate(0, 0, 25)
	s.prove(ctx, 1, &Input{Now: *clock})
	p := s.proofs(ctx, 1, false, false)[0]
	if p.State != "proving" || !strings.HasPrefix(p.Text, "Too early to tell") || steps(&p) != "fixed:done visitors:now outcome:waiting" || p.Steps[1].N == 0 {
		t.Fatalf("%s %+v", steps(&p), p)
	}
	t.Log(p.Text)
	*clock = at.AddDate(0, 0, 60)
	s.prove(ctx, 1, &Input{Now: *clock})
	if p = s.proofs(ctx, 1, false, false)[0]; p.State != "too_few" || !strings.Contains(p.Text, "Too few people") {
		t.Fatalf("%+v", p)
	}
	t.Log(p.Text)
}

// two fixes on one page in the same week are one result; nothing to compare with is said; a harm is told
func TestProofTogetherAndAlone(t *testing.T) {
	ctx := context.Background()
	s, _, ev, clock := proving(t)
	fixed := at.Truncate(24 * time.Hour)
	fillDays(t, ev, fixed.AddDate(0, 0, -35), fixed.AddDate(0, 0, 40), 3, func(d time.Time) []visitsFor {
		n, stay := 20.0, 0.7
		if d.After(fixed) {
			n, stay = 45, 0.45
		}
		return []visitsFor{{"/", n, stay, "Mobile", "www.google.com"}}
	})
	for i, id := range []string{"C1", "A4"} {
		s.DB.Exec(`INSERT INTO diagnosis_issues (project_id, id, first_seen, last_seen, pages, marked_at, marked_by) VALUES (1, ?, 'x', 'x', '["/"]', 'x', 'agent')`, id)
		if err := fixedNow(ctx, s.DB, 1, id, at.AddDate(0, 0, 3*i).Format(time.RFC3339), nil); err != nil {
			t.Fatal(err)
		}
	}
	*clock = at.AddDate(0, 0, 33)
	s.prove(ctx, 1, &Input{Now: *clock})
	for _, p := range s.proofs(ctx, 1, false, false) {
		if p.State != "changed" || len(p.With) != 1 || p.MarkedBy != "agent" || !p.Outcome.Alone || len(p.Outcome.Worse) != 1 || !strings.Contains(p.Text, "these 2 fixes") {
			t.Fatalf("%+v %+v", p, p.Outcome)
		}
		if steps(&p) != "fixed:done google:skipped visitors:done outcome:done" {
			t.Fatal(steps(&p))
		}
		t.Log(p.Text, p.Outcome.Compared, p.Outcome.Worse)
	}
}

func TestProofPageRemoved(t *testing.T) {
	ctx := context.Background()
	s, x, _, clock := proving(t)
	_ = x
	s.DB.Exec(`INSERT INTO diagnosis_issues (project_id, id, first_seen, last_seen, pages) VALUES (1, 'C1', 'x', 'x', '["/old"]')`)
	s.Check(ctx, 1)
	*clock = at.Add(time.Hour)
	a := s.Latest(ctx, 1)
	p := proofOf(a, "C1")
	if p == nil || p.State != "removed" || !strings.Contains(p.Text, "Page removed") {
		t.Fatalf("%+v", p)
	}
	for _, i := range a.Report.Issues {
		if i.ID == "A3" {
			t.Fatalf("a page taken away became one more problem: %+v", i)
		}
	}
}
