package staff

import (
	"testing"
	"time"
)

func TestCohorts(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) // a Tuesday
	signed := time.Date(2026, 8, 18, 10, 0, 0, 0, time.UTC)
	days := func(ds ...time.Time) map[string]bool {
		m := map[string]bool{}
		for _, d := range ds {
			m[d.Format("2006-01-02")] = true
		}
		return m
	}
	list := []*account{
		{id: 1, signed: signed, days: days(signed, signed.AddDate(0, 0, 8), signed.AddDate(0, 0, 29), signed.AddDate(0, 0, 85))}, // stays
		{id: 2, signed: signed, days: days(signed, signed.AddDate(0, 0, 8))},                                                     // gone after week 1
		{id: 3, signed: signed, days: map[string]bool{}},                                                                         // never activated
		{id: 4, signed: now.AddDate(0, 0, -1), days: days(now)},                                                                  // too new for week 1
	}
	cs := cohorts(list, now, 16)
	var sep *cohort
	for i := range cs {
		if cs[i].Week == "2026-08-17" {
			sep = &cs[i]
		}
	}
	if sep == nil || sep.SignedUp != 3 || sep.Activated != 2 {
		t.Fatalf("cohort: %+v", sep)
	}
	if *sep.Weeks[0] != 1 || *sep.Weeks[1] != 0.5 || *sep.Weeks[2] != 0.5 {
		t.Fatalf("weeks 1, 4, 12: %v %v %v", *sep.Weeks[0], *sep.Weeks[1], *sep.Weeks[2])
	}
	last := cs[len(cs)-1]
	if last.SignedUp != 1 || last.Weeks[0] != nil {
		t.Fatalf("this week's cohort should have no week 1 yet: %+v", last)
	}
}
