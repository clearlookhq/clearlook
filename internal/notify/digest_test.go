package notify

import (
	"context"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// DL-43: a summary goes once per period to chat and email Places whatever their lowest severity,
// never to pagers, and is closed so it never waits to be acknowledged
func TestDigest(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (5, 1, 'Site')`,
		`INSERT INTO notify_channels (id, project_id, kind, name, config_json, min_severity, created_at, updated_at) VALUES
			('ch_mail', 5, 'email', 'Team', '{}', 'critical', '2026-01-01', '2026-01-01'),
			('ch_hook', 5, 'webhook', 'Hook', '{}', 'warning', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	h := &Hub{Meta: meta, BaseURL: "https://app.example"}
	s := Signal{ProjectID: 5, Source: "links", DedupKey: "links.week:2026-51", Title: "Your links this week", Summary: "1,204 taps.", Link: "/p/5/links", Digest: true}
	h.Emit(ctx, s)
	h.Emit(ctx, s) // the same week again: nothing more
	var status, sev string
	var n int
	db.QueryRow(`SELECT status, severity, count(*) FROM alerts WHERE dedup_key = 'links.week:2026-51'`).Scan(&status, &sev, &n)
	if n != 1 || status != "resolved" || sev != "info" {
		t.Fatalf("alert: %d %s %s", n, status, sev)
	}
	var sent int
	db.QueryRow(`SELECT count(*) FROM notifications WHERE event = 'digest'`).Scan(&sent)
	if sent != 2 {
		t.Fatalf("both Places get it whatever their lowest severity: %d", sent)
	}
	var id string
	db.QueryRow(`SELECT id FROM alerts WHERE dedup_key = 'links.week:2026-51'`).Scan(&id)
	m, skip, err := h.message(ctx, id, "digest")
	if err != nil || skip != "" || m.AckURL != "" || m.Link != "https://app.example/p/5/links" || m.headline() != "Your links this week" {
		t.Fatalf("message: %+v %q %v", m, skip, err)
	}
	// a pager never gets a summary
	db.Exec(`UPDATE notify_channels SET kind = 'pagerduty' WHERE id = 'ch_hook'`)
	h.Emit(ctx, Signal{ProjectID: 5, Source: "links", DedupKey: "links.week:2026-52", Title: "Next week", Digest: true})
	db.QueryRow(`SELECT count(*) FROM notifications n JOIN alerts a ON a.id = n.alert_id WHERE a.dedup_key = 'links.week:2026-52'`).Scan(&sent)
	if sent != 1 {
		t.Errorf("pager left out: %d", sent)
	}
}
