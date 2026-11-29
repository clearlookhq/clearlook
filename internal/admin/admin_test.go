package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type ctxKey struct{}

type env_ struct {
	t   *testing.T
	api *API
	mux *http.ServeMux
	ev  *tiny.Events
	tok map[int64]string // session cookie per user
}

// setup: organisation 1 with project 1; users 1 owner, 2 admin, 3 member (viewer by default).
func setup(t *testing.T) *env_ {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close(); meta.Close() })
	db := meta.DB()
	must := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	must(`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Site')`)
	e := &env_{t: t, ev: ev, tok: map[int64]string{}}
	for id, role := range map[int64]string{1: "owner", 2: "admin", 3: "member"} {
		must(`INSERT INTO users (id, email, name, password_hash) VALUES (?, ?, ?, ?)`, id, fmt.Sprintf("u%d@example.test", id), fmt.Sprintf("User %d", id), auth.HashPassword("a long password 123"))
		must(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, 1, (SELECT id FROM roles WHERE organisation_id IS NULL AND name = ?))`, id, role)
		tok := auth.Token(32)
		must(`INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (?, ?, 'password', ?, ?)`, auth.Sha(tok), id, now(), ts(time.Now().Add(24*time.Hour)))
		e.tok[id] = tok
	}
	person := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			who, err := auth.FromRequest(r.Context(), db, r)
			if err != nil {
				send(w, 401, bad("signed_out", "Sign in to continue."))
				return
			}
			h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, who)))
		}
	}
	guard := func(need string, h http.HandlerFunc) http.HandlerFunc {
		return person(func(w http.ResponseWriter, r *http.Request) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
			role := auth.ProjectRole(r.Context(), db, r.Context().Value(ctxKey{}).(*auth.Who), id)
			if role == "" {
				send(w, 404, bad("not_found", "That project does not exist."))
				return
			}
			if auth.Rank(role) < auth.Rank(need) {
				send(w, 403, bad("forbidden", "no"))
				return
			}
			h(w, r)
		})
	}
	e.api = &API{Meta: meta, Events: ev, BaseURL: "https://stats.example.test", Person: person,
		Who:      func(r *http.Request) *auth.Who { w, _ := r.Context().Value(ctxKey{}).(*auth.Who); return w },
		Discover: func(context.Context, string) error { return nil }}
	e.mux = http.NewServeMux()
	e.api.Mount(e.mux, guard)
	return e
}

// do sends a request as a user (uid > 0), with a bearer key (key != ""), or as nobody.
func (e *env_) do(method, path string, uid int64, key string, body any) (int, map[string]any) {
	e.t.Helper()
	var b bytes.Buffer
	if body != nil {
		json.NewEncoder(&b).Encode(body)
	}
	r := httptest.NewRequest(method, path, &b)
	if uid > 0 {
		r.AddCookie(&http.Cookie{Name: auth.Cookie, Value: e.tok[uid]})
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestMembersRolesAndInvites(t *testing.T) {
	e := setup(t)
	code, out := e.do("GET", "/api/orgs/1/members", 3, "", nil)
	if code != 200 || out["you"] != "member" || len(out["members"].([]any)) != 3 || len(out["invites"].([]any)) != 0 {
		t.Fatalf("member view: %d %v", code, out)
	}
	if code, _ := e.do("GET", "/api/orgs/2/members", 1, "", nil); code != 404 {
		t.Fatalf("unknown org: %d", code)
	}
	// the last owner can never be demoted or removed
	if code, out := e.do("PATCH", "/api/orgs/1/members/1", 1, "", map[string]any{"role": "admin"}); code != 409 || out["code"] != "last_owner" {
		t.Fatalf("demote last owner: %d %v", code, out)
	}
	if code, out := e.do("DELETE", "/api/orgs/1/members/1", 1, "", nil); code != 409 || out["code"] != "last_owner" {
		t.Fatalf("remove last owner: %d %v", code, out)
	}
	// admins cannot touch owners; members cannot manage anyone
	if code, _ := e.do("DELETE", "/api/orgs/1/members/1", 2, "", nil); code != 403 {
		t.Fatalf("admin removes owner: %d", code)
	}
	if code, _ := e.do("PATCH", "/api/orgs/1/members/2", 3, "", map[string]any{"role": "member"}); code != 403 {
		t.Fatalf("member changes admin: %d", code)
	}
	// a second owner, then the first may step down
	if code, _ := e.do("PATCH", "/api/orgs/1/members/2", 1, "", map[string]any{"role": "owner"}); code != 200 {
		t.Fatal("promote")
	}
	if code, _ := e.do("PATCH", "/api/orgs/1/members/1", 1, "", map[string]any{"role": "admin"}); code != 200 {
		t.Fatal("step down with another owner")
	}
	// project roles: member 3 becomes editor on project 1, then back to the default
	e.do("PATCH", "/api/orgs/1/members/3", 2, "", map[string]any{"project_roles": map[string]any{"1": "editor"}})
	if role := auth.ProjectRole(context.Background(), e.api.db(), &auth.Who{UserID: 3}, 1); role != "editor" {
		t.Fatalf("project role: %q", role)
	}
	// invite, read it, join with it once
	if code, out := e.do("POST", "/api/orgs/1/invites", 3, "", map[string]any{"email": "new@example.test"}); code != 403 {
		t.Fatalf("member invites: %d %v", code, out)
	}
	if code, out := e.do("POST", "/api/orgs/1/invites", 2, "", map[string]any{"email": "u3@example.test"}); code != 409 || out["code"] != "already_member" {
		t.Fatalf("invite member: %d %v", code, out)
	}
	code, out = e.do("POST", "/api/orgs/1/invites", 2, "", map[string]any{"email": "New@Example.test", "role": "member", "project_roles": map[string]string{"1": "editor", "x": "admin"}})
	if code != 200 || out["emailed"] != false || !strings.HasPrefix(out["link"].(string), "https://stats.example.test/join?token=") {
		t.Fatalf("invite: %d %v", code, out)
	}
	tok := strings.TrimPrefix(out["link"].(string), "https://stats.example.test/join?token=")
	_, list := e.do("GET", "/api/orgs/1/members", 2, "", nil)
	if inv := list["invites"].([]any); len(inv) != 1 || inv[0].(map[string]any)["email"] != "new@example.test" || len(inv[0].(map[string]any)["id"].(string)) != 64 {
		t.Fatalf("invites: %v", list["invites"])
	}
	if code, out := e.do("GET", "/api/auth/invite-info?token="+tok, 0, "", nil); code != 200 || out["org"] != "Acme" || out["has_account"] != false {
		t.Fatalf("invite info: %d %v", code, out)
	}
	if code, _ := e.do("POST", "/api/auth/signup", 0, "", map[string]any{"invite": tok, "password": "short"}); code != 400 {
		t.Fatal("weak password accepted")
	}
	if code, out := e.do("POST", "/api/auth/signup", 0, "", map[string]any{"invite": tok, "name": "New", "password": "another long password"}); code != 200 {
		t.Fatalf("signup: %d %v", code, out)
	}
	if code, _ := e.do("POST", "/api/auth/signup", 0, "", map[string]any{"invite": tok, "password": "another long password"}); code != 400 {
		t.Fatal("invitation used twice")
	}
	var nid int64
	e.api.db().QueryRow(`SELECT id FROM users WHERE email = 'new@example.test'`).Scan(&nid)
	if role := auth.ProjectRole(context.Background(), e.api.db(), &auth.Who{UserID: nid}, 1); role != "editor" {
		t.Fatalf("joined with project role %q", role)
	}
	// cancel an invitation
	_, out = e.do("POST", "/api/orgs/1/invites", 2, "", map[string]any{"email": "later@example.test"})
	_, list = e.do("GET", "/api/orgs/1/members", 2, "", nil)
	id := list["invites"].([]any)[0].(map[string]any)["id"].(string)
	if code, _ := e.do("DELETE", "/api/orgs/1/invites/"+id, 2, "", nil); code != 200 {
		t.Fatal("cancel invite")
	}
	if _, list = e.do("GET", "/api/orgs/1/members", 2, "", nil); len(list["invites"].([]any)) != 0 {
		t.Fatal("cancelled invite still listed")
	}
	// removing someone ends their personal keys and sessions
	_, k := e.do("POST", "/api/keys", 3, "", map[string]any{"kind": "personal", "name": "ci", "scopes": []string{"query:read"}})
	if code, _ := e.do("DELETE", "/api/orgs/1/members/3", 2, "", nil); code != 200 {
		t.Fatal("remove member")
	}
	if code, _ := e.do("GET", "/api/auth/sessions", 3, "", nil); code != 401 {
		t.Fatal("removed member still signed in")
	}
	if k["key"] != nil {
		if code, _ := e.do("GET", "/api/projects/1/keys", 0, k["key"].(string), nil); code != 401 {
			t.Fatal("removed member's key still works")
		}
	}
}

func TestKeys(t *testing.T) {
	e := setup(t)
	// a viewer cannot make secret keys
	if code, out := e.do("POST", "/api/keys", 3, "", map[string]any{"kind": "personal", "name": "ci", "scopes": []string{"query:read"}}); code != 403 {
		t.Fatalf("viewer key: %d %v", code, out)
	}
	if code, out := e.do("POST", "/api/keys", 1, "", map[string]any{"kind": "personal", "name": " ", "scopes": []string{"query:read"}}); code != 400 || out["field"] != "name" {
		t.Fatalf("no name: %d %v", code, out)
	}
	if code, out := e.do("POST", "/api/keys", 1, "", map[string]any{"kind": "personal", "name": "ci", "scopes": []string{"nope"}}); code != 400 || out["field"] != "scopes" {
		t.Fatalf("no scopes: %d %v", code, out)
	}
	code, out := e.do("POST", "/api/keys", 1, "", map[string]any{"kind": "personal", "name": "uploads", "scopes": []string{"query:read"}, "project_ids": []int{1}, "expires_days": 30})
	if code != 200 || !strings.HasPrefix(out["key"].(string), "pat_") || len(out["key"].(string)) != 36 {
		t.Fatalf("make: %d %v", code, out)
	}
	read := out["key"].(string)
	_, out = e.do("POST", "/api/keys", 1, "", map[string]any{"kind": "personal", "name": "deploys", "scopes": []string{"insights:write"}})
	write := out["key"].(string)
	// the secret is never stored, only its hash
	var n int
	e.api.db().QueryRow(`SELECT count(*) FROM api_keys WHERE prefix = ? AND key_hash = ?`, read[:12], auth.Sha(read)).Scan(&n)
	if n != 1 {
		t.Fatal("key not stored as a hash")
	}
	// keys cannot make keys
	if code, _ := e.do("POST", "/api/keys", 0, write, map[string]any{"kind": "personal", "name": "x", "scopes": []string{"query:read"}}); code != 403 {
		t.Fatal("key made a key")
	}
	// Bearer: a read scope reads but cannot change; a write scope is capped at editor
	if code, _ := e.do("GET", "/api/projects/1/keys", 0, read, nil); code != 200 {
		t.Fatalf("bearer read: %d", code)
	}
	if code, _ := e.do("POST", "/api/projects/1/persons/link", 0, read, map[string]any{"from_user_id": "a", "to_user_id": "b"}); code != 403 {
		t.Fatalf("read key changed something: %d", code)
	}
	if code, _ := e.do("POST", "/api/projects/1/persons/link", 0, write, map[string]any{"from_user_id": "a", "to_user_id": "b"}); code != 200 {
		t.Fatalf("write key: %d", code)
	}
	if code, _ := e.do("PATCH", "/api/projects/1/settings", 0, write, map[string]any{"name": "x"}); code != 403 {
		t.Fatal("editor-capped key changed settings")
	}
	var used any
	e.api.db().QueryRow(`SELECT last_used_at FROM api_keys WHERE prefix = ?`, read[:12]).Scan(&used)
	if used == nil {
		t.Fatal("last_used_at not set")
	}
	// listed for their maker only; revoking is immediate
	_, list := e.do("GET", "/api/keys", 1, "", nil)
	if len(list["keys"].([]any)) != 2 || len(list["scopes"].([]any)) != len(Scopes) {
		t.Fatalf("list: %v", list)
	}
	if _, l2 := e.do("GET", "/api/keys", 2, "", nil); len(l2["keys"].([]any)) != 0 {
		t.Fatal("someone else's personal keys listed")
	}
	id := int64(list["keys"].([]any)[1].(map[string]any)["id"].(float64))
	if code, _ := e.do("DELETE", fmt.Sprintf("/api/keys/%d", id), 2, "", nil); code != 404 {
		t.Fatal("revoked someone else's key")
	}
	if code, _ := e.do("DELETE", fmt.Sprintf("/api/keys/%d", id), 1, "", nil); code != 200 {
		t.Fatal("revoke")
	}
	if code, _ := e.do("GET", "/api/projects/1/keys", 0, read, nil); code != 401 {
		t.Fatalf("revoked key works: %d", code)
	}
	// service keys: admins only, scoped to their organisation
	if code, _ := e.do("POST", "/api/keys", 3, "", map[string]any{"kind": "service", "org_id": 1, "name": "bot", "scopes": []string{"query:read"}}); code != 403 {
		t.Fatal("member made a service key")
	}
	_, out = e.do("POST", "/api/keys", 2, "", map[string]any{"kind": "service", "org_id": 1, "name": "bot", "scopes": []string{"query:read"}})
	svc := out["key"].(string)
	if code, _ := e.do("GET", "/api/projects/1/keys", 0, svc, nil); code != 200 {
		t.Fatal("service key read")
	}
	if code, _ := e.do("GET", "/api/orgs/1/members", 0, svc, nil); code != 404 {
		t.Fatal("service key without members:write saw members")
	}
}

func TestWriteKeyRotation(t *testing.T) {
	e := setup(t)
	db := e.api.db()
	db.Exec(`INSERT INTO api_keys (id, project_id, organisation_id, kind, name, prefix, key_hash) VALUES (10, 1, 1, 'write', 'Default write key', 'pk_live_abcd', x'00')`)
	if code, _ := e.do("POST", "/api/projects/1/keys/10/rotate", 3, "", map[string]any{}); code != 403 {
		t.Fatal("viewer rotated")
	}
	code, out := e.do("POST", "/api/projects/1/keys/10/rotate", 1, "", map[string]any{"overlap_days": 99})
	if code != 200 || out["overlap_days"].(float64) != 30 || !strings.HasPrefix(out["key"].(string), "pk_live_") {
		t.Fatalf("rotate: %d %v", code, out)
	}
	_, list := e.do("GET", "/api/projects/1/keys", 3, "", nil)
	keys := list["keys"].([]any)
	if len(keys) != 2 || keys[0].(map[string]any)["expires_at"] == nil || keys[1].(map[string]any)["name"] != "Default write key" {
		t.Fatalf("both keys during the overlap: %v", keys)
	}
	newID := int64(keys[1].(map[string]any)["id"].(float64))
	// no overlap: the old one stops at once
	e.do("POST", fmt.Sprintf("/api/projects/1/keys/%d/rotate", newID), 1, "", map[string]any{"overlap_days": 0})
	if _, list = e.do("GET", "/api/projects/1/keys", 3, "", nil); len(list["keys"].([]any)) != 2 {
		t.Fatalf("after a 0-day rotation: %v", list["keys"])
	}
	if code, _ := e.do("DELETE", "/api/projects/1/keys/10", 1, "", nil); code != 200 {
		t.Fatal("revoke write key")
	}
	if code, _ := e.do("DELETE", "/api/projects/1/keys/10", 1, "", nil); code != 404 {
		t.Fatal("revoked twice")
	}
}

func TestSessionsAndPassword(t *testing.T) {
	e := setup(t)
	// a second session for user 1
	other := auth.Token(32)
	e.api.db().Exec(`INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (?, 1, 'password', ?, ?)`, auth.Sha(other), now(), ts(time.Now().Add(time.Hour)))
	_, out := e.do("GET", "/api/auth/sessions", 1, "", nil)
	list := out["sessions"].([]any)
	cur := 0
	for _, s := range list {
		if s.(map[string]any)["current"] == true {
			cur++
		}
	}
	if len(list) != 2 || cur != 1 {
		t.Fatalf("sessions: %v", list)
	}
	if code, out := e.do("PATCH", "/api/auth/me", 1, "", map[string]any{"password": "a brand new password", "current": "wrong"}); code != 400 || out["field"] != "current" {
		t.Fatalf("wrong current: %d %v", code, out)
	}
	if code, _ := e.do("PATCH", "/api/auth/me", 1, "", map[string]any{"password": "a brand new password", "current": "a long password 123", "name": "Owner"}); code != 200 {
		t.Fatal("change password")
	}
	_, out = e.do("GET", "/api/auth/sessions", 1, "", nil)
	if len(out["sessions"].([]any)) != 1 {
		t.Fatal("other sessions not signed out")
	}
	id := out["sessions"].([]any)[0].(map[string]any)["id"].(string)
	if code, _ := e.do("DELETE", "/api/auth/sessions/"+id, 2, "", nil); code != 404 {
		t.Fatal("ended someone else's session")
	}
	if code, _ := e.do("DELETE", "/api/auth/sessions/"+id, 1, "", nil); code != 200 {
		t.Fatal("end session")
	}
	if code, _ := e.do("GET", "/api/auth/sessions", 1, "", nil); code != 401 {
		t.Fatal("ended session still works")
	}
}

func TestSettingsAndSSO(t *testing.T) {
	e := setup(t)
	if code, _ := e.do("PATCH", "/api/projects/1/settings", 1, "", map[string]any{"timezone": "Mars/Base"}); code != 400 {
		t.Fatal("bad timezone")
	}
	if code, _ := e.do("PATCH", "/api/projects/1/settings", 1, "", map[string]any{"timezone": "Africa/Lagos", "default_member_role": "none", "name": "Shop"}); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	if role := auth.ProjectRole(context.Background(), e.api.db(), &auth.Who{UserID: 3}, 1); role != "" {
		t.Fatalf("default none still lets a member in: %q", role)
	}
	e.api.Sealer = sealFunc(func(s string) []byte { return []byte("sealed:" + s) })
	if code, _ := e.do("GET", "/api/orgs/1/sso", 3, "", nil); code != 404 {
		t.Fatal("member sees sso")
	}
	if code, out := e.do("POST", "/api/orgs/1/sso", 2, "", map[string]any{"name": "Okta", "issuer": "http://idp.example.test", "client_id": "x"}); code != 400 || out["field"] != "issuer" {
		t.Fatalf("http issuer: %d %v", code, out)
	}
	code, out := e.do("POST", "/api/orgs/1/sso", 2, "", map[string]any{"name": "Okta", "issuer": "https://idp.example.test/", "client_id": "abc", "client_secret": "s3cret",
		"domains": []string{"@Example.test", "bad"}, "role_rules": []map[string]any{{"value": "eng", "role": "admin"}, {"value": ""}}})
	if code != 200 || out["has_secret"] != true || out["issuer"] != "https://idp.example.test" || len(out["domains"].([]any)) != 1 || len(out["role_rules"].([]any)) != 1 {
		t.Fatalf("add provider: %d %v", code, out)
	}
	var sealed []byte
	e.api.db().QueryRow(`SELECT client_secret_enc FROM oidc_providers`).Scan(&sealed)
	if string(sealed) != "sealed:s3cret" {
		t.Fatal("secret not sealed")
	}
	if code, _ := e.do("PATCH", "/api/orgs/1/sso", 2, "", map[string]any{"enforce": true}); code != 403 {
		t.Fatal("admin enforced sso")
	}
	if code, out := e.do("PATCH", "/api/orgs/1/sso", 1, "", map[string]any{"enforce": true}); code != 409 || out["code"] != "owner_without_sso" {
		t.Fatalf("enforce without an SSO owner: %d %v", code, out)
	}
	e.api.db().Exec(`INSERT INTO user_identities (provider_id, subject, user_id) VALUES (1, 'sub-1', 1)`)
	if code, _ := e.do("PATCH", "/api/orgs/1/sso", 1, "", map[string]any{"enforce": true}); code != 200 {
		t.Fatal("enforce")
	}
	if code, out := e.do("DELETE", "/api/orgs/1/sso/1", 1, "", nil); code != 409 || out["code"] != "sso_enforced" {
		t.Fatalf("remove last enforced provider: %d %v", code, out)
	}
	_, out = e.do("GET", "/api/orgs/1/sso", 1, "", nil)
	if out["enforce"] != true || out["callback"] != "https://stats.example.test/api/auth/sso/callback" {
		t.Fatalf("list: %v", out)
	}
	_, m := e.do("GET", "/api/orgs/1/members", 1, "", nil)
	if m["members"].([]any)[0].(map[string]any)["login"] != "password and SSO" {
		t.Fatalf("login kind: %v", m["members"].([]any)[0])
	}
}

type sealFunc func(string) []byte

func (f sealFunc) Seal(s string) []byte { return f(s) }

func TestErasureCertificate(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour).UnixMilli()
	ev := func(id, user, device string) store.Event {
		return store.Event{ID: id, Event: "$pageview", Timestamp: at, ReceivedAt: at, DeviceID: device, UserID: user, TsStatus: "ok", TrackingMode: "identified",
			Properties: map[string]any{"email": "ada@example.test"}}
	}
	rows := []store.Event{ev("00000000-0000-0000-0000-000000000001", "ada", "d1"), ev("00000000-0000-0000-0000-000000000002", "", "d1"),
		ev("00000000-0000-0000-0000-000000000003", "ada-old", "d2"), ev("00000000-0000-0000-0000-000000000004", "bob", "d3")}
	rows[3].Properties = map[string]any{"email": "bob@example.test"}
	rows[0].SessionID, rows[3].SessionID = "0190b5c2-0000-7000-8000-00000000a0da", "0190b5c2-0000-7000-8000-000000000b0b"
	var replaysGone []string
	e.api.ReplayDelete = func(ctx context.Context, p int64, sessions []string) (int, error) {
		replaysGone = append(replaysGone, sessions...)
		return len(sessions), nil
	}
	if _, err := e.ev.Append(ctx, "b1", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	db := e.api.db()
	db.Exec(`INSERT INTO device_user_links (project_id, environment, device_id, user_id, linked_at) VALUES (1, 'production', 'd1', 'ada', ?)`, now())
	db.Exec(`INSERT INTO user_aliases (project_id, environment, from_user_id, to_user_id) VALUES (1, 'production', 'ada-old', 'ada')`)

	if code, _ := e.do("POST", "/api/projects/1/erasures", 3, "", map[string]any{"subject": "ada"}); code != 403 {
		t.Fatal("viewer erased")
	}
	code, out := e.do("POST", "/api/projects/1/erasures", 1, "", map[string]any{"kind": "email", "subjects": []string{"ADA@example.test"}, "block_future": true})
	if code != 200 {
		t.Fatalf("erase: %d %v", code, out)
	}
	req := out["requests"].([]any)[0].(map[string]any)
	if req["ids"].(float64) != 4 { // ada, ada-old, d1, d2
		t.Fatalf("resolved ids: %v", req)
	}
	_, list := e.do("GET", "/api/projects/1/erasures", 1, "", nil)
	if s := list["requests"].([]any)[0].(map[string]any)["status"]; s != "verified" {
		t.Fatalf("status: %v", list["requests"])
	}
	code, cert := e.do("GET", fmt.Sprintf("/api/projects/1/erasures/%d/certificate", int(req["id"].(float64))), 1, "", nil)
	if code != 200 || cert["certificate"] != "erasure" || cert["blocked_for_days"].(float64) != 30 || cert["verified_at"] == nil {
		t.Fatalf("certificate: %d %v", code, cert)
	}
	// her recordings go too, and only hers
	if len(replaysGone) != 1 || replaysGone[0] != "0190b5c2-0000-7000-8000-00000000a0da" {
		t.Fatalf("recordings erased: %v", replaysGone)
	}
	found := cert["rows_found"].(map[string]any)
	if found["events"].(float64) != 3 || found["meta.device_user_links"].(float64) != 1 || found["meta.user_aliases"].(float64) != 1 {
		t.Fatalf("found: %v", found)
	}
	for k, v := range cert["rows_remaining"].(map[string]any) {
		if v.(float64) != 0 {
			t.Fatalf("%s still has %v rows", k, v)
		}
	}
	// bob is untouched; the erased ids are blocked
	res, _ := e.ev.Query(ctx, []store.Plan{{SQL: `SELECT count(*) AS n FROM events WHERE project_id = 1`}}, store.Limits{})
	if num(res[0][0]["n"]) != 1 {
		t.Fatalf("events left: %v", res)
	}
	if b := Blocked(ctx, db, 1, []string{"ada", "d2", "bob"}); !b["ada"] || !b["d2"] || b["bob"] {
		t.Fatalf("blocked: %v", b)
	}
	if code, _ := e.do("GET", "/api/projects/1/erasures/999/certificate", 1, "", nil); code != 404 {
		t.Fatal("missing certificate")
	}
	// a restore brings ada back; the ledger replay removes her again
	e.ev.Append(ctx, "b2", store.Scope{ProjectID: 1, Environment: "production"}, []store.Event{ev("00000000-0000-0000-0000-000000000005", "ada", "d1")})
	if err := e.api.ReplayLedger(ctx); err != nil {
		t.Fatal(err)
	}
	res, _ = e.ev.Query(ctx, []store.Plan{{SQL: `SELECT count(*) AS n FROM events WHERE user_id = 'ada'`}}, store.Limits{})
	if num(res[0][0]["n"]) != 0 {
		t.Fatal("replay left ada's events")
	}
}

func TestLinksAndExport(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour).UnixMilli()
	e.ev.Append(ctx, "b1", store.Scope{ProjectID: 1, Environment: "production"}, []store.Event{
		{ID: "00000000-0000-0000-0000-000000000011", Event: "signup", Timestamp: at, ReceivedAt: at, DeviceID: "d1", UserID: "a", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{}},
		{ID: "00000000-0000-0000-0000-000000000012", Event: "buy", Timestamp: at, ReceivedAt: at, DeviceID: "d2", UserID: "b", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{}},
	})
	if code, out := e.do("POST", "/api/projects/1/persons/link", 2, "", map[string]any{"from_user_id": "null", "to_user_id": "b"}); code != 400 || out["code"] != "blocked_user_id" {
		t.Fatalf("placeholder: %d %v", code, out)
	}
	_, prev := e.do("GET", "/api/projects/1/persons/link-preview?from=a&to=b", 3, "", nil)
	if prev["combined"].(float64) != 2 {
		t.Fatalf("preview: %v", prev)
	}
	if code, _ := e.do("POST", "/api/projects/1/persons/link", 2, "", map[string]any{"from_user_id": "a", "to_user_id": "b"}); code != 200 {
		t.Fatal("link")
	}
	if code, out := e.do("POST", "/api/projects/1/persons/link", 2, "", map[string]any{"from_user_id": "b", "to_user_id": "a"}); code != 409 || out["code"] != "link_cycle" {
		t.Fatalf("cycle: %d %v", code, out)
	}
	// c into a lands on b (no chains)
	_, out := e.do("POST", "/api/projects/1/persons/link", 2, "", map[string]any{"from_user_id": "c", "to_user_id": "a"})
	if out["to_user_id"] != "b" {
		t.Fatalf("chain: %v", out)
	}
	_, list := e.do("GET", "/api/projects/1/persons/links?user=b", 3, "", nil)
	links := list["links"].([]any)
	if len(links) != 2 {
		t.Fatalf("links: %v", links)
	}
	id := int(links[0].(map[string]any)["id"].(float64))
	if code, _ := e.do("DELETE", fmt.Sprintf("/api/projects/1/persons/links/%d", id), 2, "", nil); code != 200 {
		t.Fatal("unlink")
	}
	if code, _ := e.do("DELETE", fmt.Sprintf("/api/projects/1/persons/links/%d", id), 2, "", nil); code != 404 {
		t.Fatal("unlinked twice")
	}
	// export: admin only, JSON Lines with the subject first
	if code, _ := e.do("GET", "/api/projects/1/persons/b/export", 3, "", nil); code != 403 {
		t.Fatal("viewer exported")
	}
	r := httptest.NewRequest("GET", "/api/projects/1/persons/b/export", nil)
	r.AddCookie(&http.Cookie{Name: auth.Cookie, Value: e.tok[1]})
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	types := map[string]int{}
	for _, l := range lines {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) != nil {
			t.Fatalf("not JSON: %s", l)
		}
		types[m["type"].(string)]++
	}
	if w.Header().Get("Content-Type") != "application/x-ndjson" || types["subject"] != 1 || types["event"] != 2 || types["link"] < 1 {
		t.Fatalf("export: %v %s", types, w.Body.String())
	}
}
