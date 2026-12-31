package selftrack

import (
	"context"
	"regexp"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestSelfTrack(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	exec := func(qs ...string) {
		for _, q := range qs {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(q, err)
			}
		}
	}
	var sent []Event
	s := &Service{DB: db, Send: func(_ context.Context, evs []Event) error {
		for _, e := range evs {
			if e.ID == "" {
				t.Fatalf("sent without an id: %+v", e)
			}
		}
		sent = append(sent, evs...)
		return nil
	}}

	// already there before the first run: noted, never sent
	exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Old', 'old'), (2, 'New', 'new'), (3, 'Us', 'us')`,
		`INSERT INTO users (id, email, name, email_verified_at) VALUES (1, 'old@site.io', 'Old', '2026-11-01T00:00:00Z')`,
		`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (1, 1, 1)`)
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 0 {
		t.Fatalf("the first run sent %v", sent)
	}

	// new: a real person signs up and adds a site that gets events; the owner and our own project don't count
	exec(`INSERT INTO users (id, email, name, email_verified_at, is_instance_admin) VALUES (2, 'ada@shop.io', 'Ada', '2026-12-01T00:00:00Z', 0), (3, 'me@clearlook.dev', 'Me', '2026-12-01T00:00:00Z', 1)`,
		`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (2, 2, 1), (3, 3, 1)`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (20, 2, 'shop.io')`,
		`INSERT INTO projects (id, organisation_id, name, settings) VALUES (30, 3, 'Clearlook (internal)', '{"internal":1}')`,
		`INSERT INTO site_usage (project_id, feature, month, used) VALUES (20, 'events', '2026-12', 5), (30, 'events', '2026-12', 9)`)
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, e := range sent {
		names[e.Name] = e.Person
	}
	if len(sent) != 3 || names["signup_completed"] != "u2" || names["site_added"] != "u2" || names["first_event_received"] != "u2" {
		t.Fatalf("sent %+v", sent)
	}
	// once only
	if err := s.Tick(ctx); err != nil || len(sent) != 3 {
		t.Fatalf("sent again: %v %d", err, len(sent))
	}

	// an app added under App links, then Test my setup run on it: one event each, once
	exec(`INSERT INTO link_apps (id, project_id, name, domain, created_at, updated_at) VALUES ('app_1', 20, 'Shop', 'go.shop.io', '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z')`)
	if err := s.Tick(ctx); err != nil || len(sent) != 4 || sent[3].Name != "link_app_added" || sent[3].Person != "u2" {
		t.Fatalf("app added: %v %+v", err, sent)
	}
	exec(`UPDATE link_apps SET tested_at = '2026-12-02T00:05:00Z' WHERE id = 'app_1'`)
	if err := s.Tick(ctx); err != nil || len(sent) != 5 || sent[4].Name != "link_setup_tested" {
		t.Fatalf("setup tested: %v %+v", err, sent)
	}
	if err := s.Tick(ctx); err != nil || len(sent) != 5 {
		t.Fatalf("sent again: %v %d", err, len(sent))
	}
}

// TestFactID: every fact gets a UUID capture accepts, the same one each time, and different facts differ
func TestFactID(t *testing.T) {
	re := regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	a, b := factID("signup", "12"), factID("site", "12")
	if !re.MatchString(a) || !re.MatchString(b) || a == b || a != factID("signup", "12") {
		t.Fatalf("ids: %s %s", a, b)
	}
}
