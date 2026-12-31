package transfer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestMoveBetweenOrganisations(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	d := meta.DB()
	role := func(name string) (id int64) {
		d.QueryRow(`SELECT id FROM roles WHERE name = ? AND organisation_id IS NULL`, name).Scan(&id)
		return
	}
	d.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Agency', 'agency'), (2, 'Client', 'client')`)
	d.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (10, 1, 'Client site', 'UTC'), (11, 1, 'Agency site', 'UTC')`)
	d.Exec(`INSERT INTO users (id, email) VALUES (1, 'alice@agency.test'), (2, 'bob@client.test'), (3, 'carol@agency.test')`)
	d.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (1, 1, ?), (2, 2, ?), (3, 1, ?)`, role("owner"), role("owner"), role("member"))
	d.Exec(`INSERT INTO project_roles (project_id, user_id, role) VALUES (10, 3, 'editor')`)
	d.Exec(`INSERT INTO api_keys (id, project_id, organisation_id, kind, prefix, key_hash, project_ids) VALUES
		(1, 10, 1, 'write', 'pk_', x'01', NULL),
		(2, NULL, 1, 'service', 'sk_', x'02', '[10,11]')`)

	user := int64(1)
	a := &API{DB: d, BaseURL: "https://clearlook.test", UserID: func(*http.Request) int64 { return user }}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }, func(h http.HandlerFunc) http.HandlerFunc { return h })
	do := func(method, path, body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// carol (a member, editor of the site) can't give it away
	user = 3
	if c, _ := do("POST", "/api/projects/10/transfer", `{"confirm":"Client site"}`); c != 403 {
		t.Fatalf("a member started a move: %d", c)
	}
	user = 1
	if c, _ := do("POST", "/api/projects/10/transfer", `{"confirm":"wrong"}`); c != 400 {
		t.Fatalf("no name check: %d", c)
	}
	// alice doesn't run Client, so she can't move it there directly
	if c, _ := do("POST", "/api/projects/10/transfer", `{"confirm":"client site","to":2}`); c != 403 {
		t.Fatalf("moved straight to someone else's organisation: %d", c)
	}
	c, out := do("POST", "/api/projects/10/transfer", `{"confirm":"Client site"}`)
	if c != 200 {
		t.Fatalf("link: %d %v", c, out)
	}
	tok := strings.TrimPrefix(out["url"].(string), "https://clearlook.test/transfer/")

	// bob opens it and accepts into Client
	user = 2
	if c, out := do("GET", "/api/transfers/"+tok, ""); c != 200 || out["site"] != "Client site" || len(out["your_organisations"].([]any)) != 1 {
		t.Fatalf("look: %d %v", c, out)
	}
	if c, _ := do("POST", "/api/transfers/"+tok+"/accept", `{"to":1}`); c != 403 {
		t.Fatalf("accepted into an organisation bob doesn't run: %d", c)
	}
	if c, out := do("POST", "/api/transfers/"+tok+"/accept", `{"to":2}`); c != 200 {
		t.Fatalf("accept: %d %v", c, out)
	}
	var org int64
	d.QueryRow(`SELECT organisation_id FROM projects WHERE id = 10`).Scan(&org)
	if org != 2 {
		t.Fatalf("project is in %d", org)
	}
	var roles, writeKeys int
	var ids string
	d.QueryRow(`SELECT count(*) FROM project_roles WHERE project_id = 10`).Scan(&roles)
	d.QueryRow(`SELECT count(*) FROM api_keys WHERE project_id = 10`).Scan(&writeKeys)
	d.QueryRow(`SELECT project_ids FROM api_keys WHERE id = 2`).Scan(&ids)
	if roles != 0 || writeKeys != 1 || ids != "[11]" {
		t.Fatalf("roles %d, write keys %d, agency key projects %s", roles, writeKeys, ids)
	}
	// the link works once
	if c, _ := do("POST", "/api/transfers/"+tok+"/accept", `{"to":2}`); c != 404 {
		t.Fatalf("link reused: %d", c)
	}
	// and alice no longer runs the site
	user = 1
	if c, out := do("GET", "/api/projects/10/transfer", ""); c != 200 || out["can_move"] != false {
		t.Fatalf("alice still runs it: %v", out)
	}
	_ = strconv.Itoa
}
