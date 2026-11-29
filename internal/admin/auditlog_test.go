package admin

import (
	"testing"
)

func TestOrganisationAuditLog(t *testing.T) {
	e := setup(t)
	db := e.api.Meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (2, 'Other', 'other')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (2, 2, 'Their site')`)
	db.Exec(`INSERT INTO users (id, email) VALUES (9, 'stranger@example.test')`)
	add := func(action string, uid any, detail string) {
		db.Exec(`INSERT INTO audit_log (at, action, user_id, detail, prev_hash, hash) VALUES ('2026-11-27T10:00:00Z', ?, ?, ?, '', '')`, action, uid, detail)
	}
	add("revenue_connected", 1, `{"project_id":1,"provider":"stripe"}`)
	add("revenue_connected", 9, `{"project_id":2}`)                           // another organisation's project
	add("signed_in", 2, `{"method":"password"}`)                              // a member's own sign-in
	add("signed_in", 9, `{"method":"password"}`)                              // someone else's
	add("project_transferred", 9, `{"project_id":2,"from_org":2,"to_org":1}`) // into this organisation
	add("search_console_connected", 1, `{"project_id":"1"}`)                  // an id written as text still counts

	code, out := e.do("GET", "/api/orgs/1/audit", 1, "", nil)
	if code != 200 {
		t.Fatalf("owner: %d %v", code, out)
	}
	got := map[string]int{}
	for _, x := range out["entries"].([]any) {
		got[x.(map[string]any)["action"].(string)]++
	}
	if got["revenue_connected"] != 1 || got["signed_in"] != 1 || got["project_transferred"] != 1 || got["search_console_connected"] != 1 || len(out["entries"].([]any)) != 4 {
		t.Fatalf("entries: %v", got)
	}
	if code, _ := e.do("GET", "/api/orgs/1/audit", 3, "", nil); code != 403 {
		t.Fatalf("a member read the log: %d", code)
	}
	if code, _ := e.do("GET", "/api/orgs/2/audit", 1, "", nil); code != 404 {
		t.Fatalf("another organisation's log: %d", code)
	}
}
