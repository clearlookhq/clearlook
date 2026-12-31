package admin

import (
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

// TestOperatorScope: the server's operator reaches only their own teams; a live support grant opens
// one more, and an ended or expired one does not. PLATFORM_OPERATOR_ALL_TEAMS=on restores every team.
func TestOperatorScope(t *testing.T) {
	e := setup(t)
	db := e.api.Meta.DB()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`UPDATE users SET is_instance_admin = 1 WHERE id = 2`)
	must(`INSERT INTO organisations (id, name, slug) VALUES (7, 'Customer', 'customer')`)
	members := func() int {
		code, _ := e.do("GET", "/api/orgs/7/members", 2, "", nil)
		return code
	}
	if c := members(); c < 400 {
		t.Fatalf("operator reached a customer's team without a grant: %d", c)
	}
	if c, _ := e.do("GET", "/api/orgs/1/members", 2, "", nil); c != 200 {
		t.Fatalf("operator lost their own team: %d", c)
	}
	future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	must(`INSERT INTO support_access (organisation_id, user_id, reason, granted_at, expires_at) VALUES (7, 2, 'test', ?, ?)`, time.Now().UTC().Format(time.RFC3339Nano), future)
	if c := members(); c != 200 {
		t.Fatalf("a live grant did not open the team: %d", c)
	}
	must(`UPDATE support_access SET ended_at = ?`, time.Now().UTC().Format(time.RFC3339Nano))
	if c := members(); c < 400 {
		t.Fatalf("an ended grant still opens the team: %d", c)
	}
	must(`INSERT INTO support_access (organisation_id, user_id, reason, granted_at, expires_at) VALUES (7, 2, 'old', '2026-01-01T00:00:00Z', '2026-01-01T02:00:00Z')`)
	if c := members(); c < 400 {
		t.Fatalf("an expired grant opens the team: %d", c)
	}
	auth.OperatorAllTeams = true
	defer func() { auth.OperatorAllTeams = false }()
	if c := members(); c != 200 {
		t.Fatalf("all-teams mode did not open the team: %d", c)
	}
	// a person who is not the operator never gets in, whatever the mode
	if c, _ := e.do("GET", "/api/orgs/7/members", 3, "", nil); c < 400 {
		t.Fatalf("a member of another team got in: %d", c)
	}
}
