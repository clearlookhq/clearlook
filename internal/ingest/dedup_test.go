package ingest

import (
	"fmt"
	"testing"
	"time"
)

func TestDedup(t *testing.T) {
	d := newDedup()
	at := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	d.clock = func() time.Time { return at }

	dup, maybe := d.check([]string{"a", "b", "a"})
	if dup[0] || dup[1] || !dup[2] || maybe[0] {
		t.Fatalf("same call: dup=%v maybe=%v", dup, maybe)
	}
	if dup, _ := d.check([]string{"b"}); !dup[0] {
		t.Fatal("same hour must be an exact duplicate")
	}
	// a failed batch is forgotten, so its retry is not a duplicate
	d.check([]string{"c"})
	d.forget([]string{"c"})
	if dup, _ := d.check([]string{"c"}); dup[0] {
		t.Fatal("forgotten id came back as a duplicate")
	}

	// next hour: earlier ids are "maybe" (to confirm), new ones are new
	at = at.Add(time.Hour)
	dup, maybe = d.check([]string{"a", "z"})
	if dup[0] || !maybe[0] || maybe[1] || dup[1] {
		t.Fatalf("after roll: dup=%v maybe=%v", dup, maybe)
	}
	// 25 hours on: forgotten entirely
	at = at.Add(25 * time.Hour)
	d.check(nil)
	if _, maybe := d.check([]string{"b"}); maybe[0] {
		t.Fatal("ids older than 24 h must be forgotten")
	}
}

func TestDedupFalsePositives(t *testing.T) {
	d := newDedup()
	at := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	d.clock = func() time.Time { return at }
	ids := make([]string, 200000)
	for i := range ids {
		ids[i] = fmt.Sprintf("id-%d", i)
	}
	d.check(ids)
	at = at.Add(time.Hour)
	fresh := make([]string, 200000)
	for i := range fresh {
		fresh[i] = fmt.Sprintf("new-%d", i)
	}
	_, maybe := d.check(fresh)
	n := 0
	for _, m := range maybe {
		if m {
			n++
		}
	}
	if rate := float64(n) / float64(len(fresh)); rate > 0.003 {
		t.Fatalf("false positive rate %.4f, want about 0.001", rate)
	}
	exact, bytes := d.size()
	t.Logf("200k ids: %d bytes of filter (%.1f bits each); %d exact this hour", bytes, float64(bytes*8)/200000, exact)
}

// After a restart the ids of the last 24 h come back as a filter: a batch sent again is a "maybe"
// (the store confirms it), never silently new.
func TestDedupWarmAfterRestart(t *testing.T) {
	d := newDedup()
	d.warm([]string{"a", "b"})
	dup, maybe := d.check([]string{"a", "c"})
	if dup[0] || !maybe[0] {
		t.Fatalf("a: dup=%v maybe=%v, want a filter hit", dup[0], maybe[0])
	}
	if dup[1] || maybe[1] {
		t.Fatalf("c is new: dup=%v maybe=%v", dup[1], maybe[1])
	}
}
