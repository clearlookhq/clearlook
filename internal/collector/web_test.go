package collector

import (
	"testing"

	"github.com/clearlookhq/clearlook/internal/query"
)

func TestDays(t *testing.T) {
	from, to, w, err := days(query.Range{From: "2026-11-22T00:00:00Z", To: "2026-11-29T00:00:00Z"})
	if err != nil || from != "2026-11-22" || to != "2026-11-28" || w.end.Sub(w.start).Hours() != 168 {
		t.Fatalf("got %s %s %v %v", from, to, w, err)
	}
	// a range ending mid-day keeps that day
	_, to, _, _ = days(query.Range{From: "2026-11-29T00:00:00Z", To: "2026-11-29T13:30:00Z"})
	if to != "2026-11-29" {
		t.Fatalf("to %s", to)
	}
	if _, _, _, err := days(query.Range{From: "2026-11-29", To: "2026-11-28"}); err == nil {
		t.Fatal("a backwards range passed")
	}
}

func TestFilters(t *testing.T) {
	out, err := collectorFilters([]query.Filter{{Dimension: "country_code", Op: "is", Value: "NG"}})
	if err != nil || len(out) != 1 || out[0]["value"] != "NG" {
		t.Fatalf("%v %v", out, err)
	}
	if _, err := collectorFilters([]query.Filter{{Dimension: "country_code", Op: "contains", Value: "N"}}); err == nil {
		t.Fatal("contains should be refused")
	}
	if _, err := collectorFilters([]query.Filter{{Dimension: "city", Op: "is", Value: "Lagos"}}); err == nil {
		t.Fatal("city is not kept by the collector")
	}
}

func TestRowShape(t *testing.T) {
	r := totals{Visitors: 3, Visits: 4, Pageviews: 6, Bounce: 0.5, AvgMS: 61_400}.row()
	if r["bounce_rate"] != 50.0 || r["visit_duration"] != 61.0 || r["views_per_visit"] != 1.5 {
		t.Fatalf("row %v", r)
	}
	// buckets add visits and keep rates weighted by visits
	a := &acc{}
	a.add(totals{Visitors: 2, Visits: 2, Pageviews: 2, Bounce: 1, AvgMS: 0})
	a.add(totals{Visitors: 1, Visits: 2, Pageviews: 6, Bounce: 0, AvgMS: 10_000})
	got := a.totals()
	if got.Visits != 4 || got.Bounce != 0.5 || got.AvgMS != 5_000 || got.Visitors != 3 {
		t.Fatalf("acc %+v", got)
	}
}
