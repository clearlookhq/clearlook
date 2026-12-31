package experiments

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/flags"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type env struct {
	s     *Service
	ev    *tiny.Events
	flag  *flags.Row
	start time.Time
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	ev, _, err := tiny.OpenEvents(ctx, dir, 256, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	fs := &flags.Store{DB: meta.DB()}
	f, err := fs.Create(ctx, 1, 1, flags.Row{Key: "new-checkout", Name: "New checkout", Kind: "multivariate", Enabled: true,
		Variants: []flags.Variant{{Key: "control", Weight: 5000}, {Key: "test", Weight: 5000}}, Default: "control", BucketBy: "device",
		Rules: []flags.Rule{{ID: "r1", Rollout: 10000}}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-10 * 24 * time.Hour).UTC().Truncate(time.Second)
	s := &Service{DB: meta.DB(), Events: ev.DB(), Flags: fs, Now: func() time.Time { return start.Add(10 * 24 * time.Hour) }}
	return &env{s: s, ev: ev, flag: f, start: start}
}

func (e *env) add(t *testing.T, rows []store.Event) {
	t.Helper()
	for i := range rows {
		rows[i].ID = fmt.Sprintf("00000000-0000-7000-8000-%012d", seq)
		seq++
		rows[i].ReceivedAt, rows[i].ClientTimestamp, rows[i].TsStatus = rows[i].Timestamp, rows[i].Timestamp, "ok"
		if rows[i].Properties == nil {
			rows[i].Properties = map[string]any{}
		}
		rows[i].AccountIDs = map[string]string{}
	}
	if _, err := e.ev.Append(context.Background(), fmt.Sprint(seq), store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
}

var seq int

// 4,000 people see the flag; control signs up 10% of the time, test 14%; one person sees both
func (e *env) traffic(t *testing.T, testRate float64, guardWorse bool) {
	var rows []store.Event
	for i := 0; i < 4000; i++ {
		dev := fmt.Sprintf("d%05d", i)
		v, rate := "control", 10
		if i%2 == 1 {
			v, rate = "test", int(testRate*100+0.5)
		}
		at := e.start.Add(time.Duration(i) * time.Minute)
		rows = append(rows, store.Event{Event: "$flag_exposure", DeviceID: dev, Timestamp: at.UnixMilli(), Properties: map[string]any{"$flag": "new-checkout", "$variant": v}})
		// converts: a fixed pattern per 100 people, so the rates are exact
		if (i/2)%100 < rate {
			rows = append(rows, store.Event{Event: "signed_up", DeviceID: dev, Timestamp: at.Add(time.Minute).UnixMilli()})
		}
		// a sign-up before exposure doesn't count
		if i%2 == 0 && (i/2)%100 == 99 {
			rows = append(rows, store.Event{Event: "signed_up", DeviceID: dev, Timestamp: at.Add(-time.Hour).UnixMilli()})
		}
		// guardrail: refunds requested, worse for test when asked
		if guardWorse && v == "test" && (i/2)%100 < 20 {
			rows = append(rows, store.Event{Event: "refund_requested", DeviceID: dev, Timestamp: at.Add(2 * time.Minute).UnixMilli()})
		}
	}
	// someone seen in both variants is left out
	rows = append(rows, store.Event{Event: "$flag_exposure", DeviceID: "d00000", Timestamp: e.start.Add(time.Hour).UnixMilli(), Properties: map[string]any{"$flag": "new-checkout", "$variant": "test"}})
	e.add(t, rows)
}

func TestShipWhenTestWins(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	x, err := e.s.Create(ctx, 1, 1, Experiment{FlagID: e.flag.ID, Name: "New checkout", Control: "control", Primary: Metric{Kind: "event", Event: "signed_up"}, MinEffect: 0.2})
	if err != nil {
		t.Fatal(err)
	}
	e.s.Now = func() time.Time { return e.start }
	if x, err = e.s.Start(ctx, 1, 1, x.ID); err != nil || x.Status != "running" {
		t.Fatalf("start %v %+v", err, x)
	}
	f, _ := e.s.Flags.Get(ctx, 1, e.flag.ID)
	if f.SampleRate != 1 || !f.Enabled {
		t.Fatalf("flag not set up for the experiment: %+v", f)
	}
	e.traffic(t, 0.14, false)
	e.s.Now = func() time.Time { return e.start.Add(10 * 24 * time.Hour) }
	res, err := e.s.Refresh(ctx, 1, x.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Exposed["control"] != 1999 || res.Exposed["test"] != 2000 || res.BothSeen != 1 {
		t.Fatalf("exposed %v both %d", res.Exposed, res.BothSeen)
	}
	p := res.Metrics[0]
	if p.Variants[0].Value < 0.099 || p.Variants[0].Value > 0.101 || p.Variants[1].Value != 0.14 {
		t.Fatalf("rates %+v", p.Variants)
	}
	if res.Verdict != "ship" || res.Winner != "test" {
		t.Fatalf("verdict %s %q: %s %+v", res.Verdict, res.Winner, res.Sentence, res.Checks)
	}
	// a second Refresh now within 10 minutes waits
	if _, err := e.s.Refresh(ctx, 1, x.ID, true); err == nil {
		t.Fatal("refresh now twice in a row")
	}
	if got, _ := e.s.Latest(ctx, x.ID); got == nil || got.Verdict != "ship" {
		t.Fatalf("snapshot %+v", got)
	}
	// end: ship test rolls it out; archive with the flag stops evaluation
	if _, err := e.s.End(ctx, 1, 1, x.ID, "ship:test", "Clear win", "2027-01-15"); err != nil {
		t.Fatal(err)
	}
	f, _ = e.s.Flags.Get(ctx, 1, e.flag.ID)
	if f.Default != "test" || f.Rules[0].Variant != "test" {
		t.Fatalf("winner not rolled out: %+v", f)
	}
	if _, err := e.s.Archive(ctx, 1, 1, x.ID, true); err != nil {
		t.Fatal(err)
	}
	pub, _ := e.s.Flags.Ruleset(ctx, 1)
	if _, ok := pub.Ruleset.Flags["new-checkout"]; ok {
		t.Fatal("archived flag still in the ruleset")
	}
}

func TestGuardrailStops(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	x, err := e.s.Create(ctx, 1, 1, Experiment{FlagID: e.flag.ID, Name: "Pushier checkout", Primary: Metric{Kind: "event", Event: "signed_up"},
		Guardrails: []Metric{{Kind: "event", Event: "refund_requested", Name: "Refunds", LowerIsBetter: true}}})
	if err != nil {
		t.Fatal(err)
	}
	e.s.Now = func() time.Time { return e.start }
	e.s.Start(ctx, 1, 1, x.ID)
	e.traffic(t, 0.14, true)
	e.s.Now = func() time.Time { return e.start.Add(10 * 24 * time.Hour) }
	res, err := e.s.Refresh(ctx, 1, x.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	// refunds went up from 0 to 20% for test: the guardrail stops it, though sign-ups rose
	if res.Verdict != "stop" || res.Sentence != "Stop: test made refunds worse." {
		t.Fatalf("verdict %s: %s", res.Verdict, res.Sentence)
	}
}
