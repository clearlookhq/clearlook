package notes

import (
	"context"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestAnnotationsMergeEveryKind(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	d := meta.DB()
	d.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop')`)
	d.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'Shop', 'UTC')`)
	d.Exec(`INSERT INTO chart_notes (id, project_id, at, text, source, created_at) VALUES ('n1', 1, '2026-11-21T08:00:00Z', 'Newsletter went out', 'app', '2026-11-21T08:00:00Z')`)
	d.Exec(`INSERT INTO releases (project_id, version, first_seen, seq, environment, provider, status, ready_at, commit_message) VALUES
		(1, 'a1b2c3d', '2026-11-22T10:00:00Z', 1, 'production', 'github', 'ready', '2026-11-22T10:05:00Z', 'Faster checkout'),
		(1, 'p0p0p0p', '2026-11-22T11:00:00Z', 2, 'preview', 'github', 'ready', '2026-11-22T11:00:00Z', 'a preview')`)
	d.Exec(`INSERT INTO monitors (id, project_id, name, type, target, created_at, updated_at) VALUES ('mon_1', 1, 'Checkout', 'http', 'https://shop.example', '', '')`)
	d.Exec(`INSERT INTO uptime_outages (id, monitor_id, started_at, confirmed_at, cause, summary) VALUES
		('o1', 'mon_1', '2026-11-23T03:00:00Z', '2026-11-23T03:01:00Z', 'http_5xx', '502 for 14 minutes')`)
	d.Exec(`INSERT INTO uptime_outages (id, monitor_id, started_at, confirmed_at, cause, summary, false_alarm) VALUES
		('o2', 'mon_1', '2026-11-23T05:00:00Z', '2026-11-23T05:01:00Z', 'timeout', 'blip', 1)`)
	d.Exec(`INSERT INTO links (id, project_id, slug, destination, campaign, created_at, updated_at) VALUES
		('l1', 1, 'bf', 'https://shop.example/sale', 'black-friday', '2026-11-20T09:00:00Z', ''),
		('l2', 1, 'bf2', 'https://shop.example/sale', 'black-friday', '2026-11-24T09:00:00Z', '')`)
	got := Annotations(ctx, d, 1, "2026-11-19T00:00:00Z", "2026-11-26T00:00:00Z")
	kinds := []string{}
	for _, a := range got {
		kinds = append(kinds, a.Kind)
	}
	want := []string{"campaign", "note", "deploy", "outage"}
	if len(kinds) != len(want) {
		t.Fatalf("kinds %v, want %v (%+v)", kinds, want, got)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds %v, want %v", kinds, want)
		}
	}
	if got[0].Detail != "Campaign started, 2 links" || got[2].Label != "Deploy a1b2c3d" || got[3].Label != "Checkout was down" {
		t.Fatalf("details: %+v", got)
	}
}
