package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/linkmigrate"
)

// DL-35 (A1): from the IDs it read in the app's files, a coding agent adds the app after the
// person's yes and gets every change to make, file by file, with the project's key and domain
func TestAgentSetupDeepLinks(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	if _, err := e.db().DB().Exec(`INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES ('go.tandem.test', ?, 'live', 'cname', 't', ?)`, e.shop, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	// adding an app takes a project admin: the agent connects with a key that may change settings
	admin := "pat_agentsetupadmin00000000000000000"
	var org, uid int64
	e.db().DB().QueryRow(`SELECT organisation_id, created_by FROM api_keys WHERE key_hash = ?`, auth.Sha(e.key)).Scan(&org, &uid)
	if _, err := e.db().DB().Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'admin', ?, ?, '["*","settings:write"]', ?)`, org, admin[:12], auth.Sha(admin), uid); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "setup-test", Version: "1"}, nil).Connect(t.Context(),
		&sdk.StreamableClientTransport{Endpoint: e.base + "/mcp", HTTPClient: &http.Client{Timeout: 60 * time.Second, Transport: bearer{admin, http.DefaultTransport}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	e.session = cs
	shop := fmt.Sprint(e.shop)
	confirmTool := func(tool string, args map[string]any) string {
		prev, pr := e.call(t, tool, args)
		if !strings.Contains(prev, "Preview, nothing changed yet") {
			t.Fatalf("preview: %s", prev)
		}
		var pv struct {
			Result struct {
				Token string `json:"confirm_token"`
			} `json:"result"`
		}
		b, _ := json.Marshal(pr.StructuredContent)
		json.Unmarshal(b, &pv)
		args["confirm"], args["confirm_token"] = true, pv.Result.Token
		said, _ := e.call(t, tool, args)
		delete(args, "confirm")
		delete(args, "confirm_token")
		return said
	}
	confirm := func(args map[string]any) string { return confirmTool("setup_deep_links", args) }

	// a framework it doesn't know, and no IDs: each error names the fix
	if r, _ := e.session.CallTool(t.Context(), toolCall("setup_deep_links", map[string]any{"project": shop, "framework": "cordova", "name": "Tandem", "ios_bundle_id": "com.tandem.app"})); r == nil || !r.IsError || !strings.Contains(textOf(r), "flutter, react-native, expo, android or ios") {
		t.Fatalf("framework: %v", textOf(r))
	}
	if r, _ := e.session.CallTool(t.Context(), toolCall("setup_deep_links", map[string]any{"project": shop, "framework": "flutter", "name": "Tandem"})); r == nil || !r.IsError || !strings.Contains(textOf(r), "PRODUCT_BUNDLE_IDENTIFIER") {
		t.Fatalf("ids: %v", textOf(r))
	}

	// Flutter: added, with the steps
	flutter := map[string]any{"project": shop, "framework": "flutter", "name": "Tandem", "domain": "go.tandem.test",
		"android_package": "com.tandem.app", "android_sha256": []string{"14:6D:E9:83:C5:73:06:50:D8:EE:B9:95:2F:34:FC:64:16:A0:83:42:E6:1D:BE:A8:8A:04:96:B2:3F:CF:44:E5"},
		"ios_bundle_id": "com.tandem.app", "ios_team_id": "A1B2C3D4E5"}
	said := confirm(flutter)
	for _, want := range []string{"Tandem on go.tandem.test (Flutter)", "flutter pub add clearlook", `android:host="go.tandem.test"`, "flutter_deeplinking_enabled",
		"applinks:go.tandem.test", "FlutterDeepLinkingEnabled", "linkDomains: ['go.tandem.test']", "pk_", "apple-app-site-association", "test_link_setup"} {
		if !strings.Contains(said, want) {
			t.Errorf("flutter steps miss %q:\n%s", want, said)
		}
	}
	var n int
	e.db().DB().QueryRow(`SELECT count(*) FROM link_apps WHERE project_id = ? AND deleted_at IS NULL`, e.shop).Scan(&n)
	if n != 1 {
		t.Fatalf("%d apps", n)
	}

	// the same app again, for React Native: used as it is, nothing new added
	rn := map[string]any{"project": shop, "framework": "react-native", "name": "Tandem", "android_package": "com.tandem.app"}
	said = confirm(rn)
	if !strings.Contains(said, "@clearlookhq/react-native") || !strings.Contains(said, "ClearlookLinks.onLink") {
		t.Fatalf("react native steps: %s", said)
	}
	e.db().DB().QueryRow(`SELECT count(*) FROM link_apps WHERE project_id = ? AND deleted_at IS NULL`, e.shop).Scan(&n)
	if n != 1 {
		t.Fatalf("added twice: %d apps", n)
	}

	// the steps again later, read-only; then the setup test sees the app
	said, _ = e.call(t, "get_deep_link_setup", map[string]any{"project": shop, "framework": "expo"})
	if !strings.Contains(said, "npx expo install @clearlookhq/react-native") || !strings.Contains(said, `"associatedDomains": ["applinks:go.tandem.test"]`) {
		t.Fatalf("expo steps: %s", said)
	}
	if said, _ = e.call(t, "test_link_setup", map[string]any{"project": shop}); !strings.Contains(said, "Tandem on go.tandem.test") {
		t.Fatalf("test_link_setup: %s", said)
	}

	// DL-36/37: save the screens, then make a link in plain words; a missing screen is a question
	if said = confirmTool("save_route_map", map[string]any{"project": shop, "source": "go_router", "paths": []string{"/", "/sale/:campaign", "/product/:id"}}); !strings.Contains(said, "Saved 3 screens") {
		t.Fatalf("save_route_map: %s", said)
	}
	said = confirmTool("create_deep_link", map[string]any{"project": shop, "request": "invite link for Black Friday to the sale screen on tandem.example, with a WhatsApp message"})
	for _, want := range []string{"Created https://go.tandem.test/", "https://tandem.example/sale/black-friday", "WhatsApp message:", "Black Friday invite", "https://wa.me/?text="} {
		if !strings.Contains(said, want) {
			t.Fatalf("create_deep_link from words: no %q in %s", want, said)
		}
	}
	if r, _ := e.session.CallTool(t.Context(), toolCall("create_deep_link", map[string]any{"project": shop, "request": "link to the checkout screen"})); r == nil || !r.IsError || !strings.Contains(textOf(r), "/sale/:campaign") {
		t.Fatalf("missing screen: %v", textOf(r))
	}

	// DL-38: a build that renames /sale/:campaign fails the release guard with counts; moving the
	// links (after saving the new screens) makes it pass
	next := []string{"/", "/promo/:campaign", "/product/:id"}
	if said, _ = e.call(t, "check_release_screens", map[string]any{"project": shop, "source": "go_router", "paths": next}); !strings.Contains(said, "Failed. This release removes /sale/:campaign, used by 1 live link with 0 taps last week") ||
		!strings.Contains(said, "platform links move /sale/:campaign /promo/:campaign") {
		t.Fatalf("check_release_screens: %s", said)
	}
	if said = confirmTool("save_route_map", map[string]any{"project": shop, "source": "go_router", "paths": next}); !strings.Contains(said, "Saved 3 screens") {
		t.Fatalf("save next: %s", said)
	}
	if said = confirmTool("move_links_to_screen", map[string]any{"project": shop, "from": "/sale/:campaign", "to": "/promo/:campaign"}); !strings.Contains(said, "Moved 1 link from /sale/:campaign to /promo/:campaign") {
		t.Fatalf("move_links_to_screen: %s", said)
	}
	if said, _ = e.call(t, "check_release_screens", map[string]any{"project": shop, "source": "go_router", "paths": next}); !strings.HasPrefix(said, "Passed.") {
		t.Fatalf("after move: %s", said)
	}

	// DL-40: the migration agent. Branch links come in on the app's domain with their short names,
	// then the sample Firebase app's code is rewritten with nothing left by hand
	said = confirmTool("import_links", map[string]any{"project": shop, "file": "url,$deeplink_path,$canonical_url,~channel\nhttps://tandem.app.link/AbC1,product/9,https://tandem.example/p,instagram\n"})
	if !strings.Contains(said, "Imported 1 links") || !strings.Contains(said, "from tandem.app.link to go.tandem.test") || !strings.Contains(said, "belongs to Branch") {
		t.Fatalf("import_links from Branch: %s", said)
	}
	var dest string
	e.db().DB().QueryRow(`SELECT destination FROM links WHERE project_id = ? AND domain = 'go.tandem.test' AND slug = 'abc1'`, e.shop).Scan(&dest)
	if dest != "https://tandem.example/product/9" {
		t.Fatalf("Branch link: %q", dest)
	}
	files, err := linkmigrate.Read(filepath.Join("..", "..", "internal", "linkmigrate", "testdata", "firebase_flutter"))
	if err != nil {
		t.Fatal(err)
	}
	said, r := e.call(t, "plan_link_migration", map[string]any{"project": shop, "framework": "flutter", "files": files})
	for _, want := range []string{"11 rewritten, 0 to change by hand", "--- lib/share.dart", "uriPrefix: 'https://go.tandem.test'", "linkDomains: ['go.tandem.test']", "Clearlook.init('pk_", "Never merge it"} {
		if !strings.Contains(said, want) {
			t.Errorf("plan_link_migration: no %q in\n%s", want, said)
		}
	}
	if r == nil || r.StructuredContent == nil {
		t.Error("plan_link_migration: no structured result")
	}
	// DL-42: the fixes the daily check proposes; none yet, and an unknown one is named
	if said, _ := e.call(t, "list_link_fixes", map[string]any{"project": shop}); !strings.Contains(said, "Nothing to fix") {
		t.Errorf("list_link_fixes: %s", said)
	}
	if res, err := e.session.CallTool(context.Background(), &sdk.CallToolParams{Name: "fix_link", Arguments: map[string]any{"project": shop, "fix": "rep_nope", "action": "apply"}}); err != nil || !res.IsError ||
		!strings.Contains(fmt.Sprint(res.Content[0].(*sdk.TextContent).Text), "Call list_link_fixes") {
		t.Errorf("fix_link unknown: %v %+v", err, res)
	}
	// DL-43: the week of links, and the Monday summary turned off and on (the person confirms)
	if said, _ := e.call(t, "links_week", map[string]any{"project": shop}); !strings.Contains(said, "Your links were tapped") || !strings.Contains(said, "every Monday") {
		t.Errorf("links_week: %s", said)
	}
	if said := confirmTool("set_links_weekly", map[string]any{"project": shop, "weekly": false}); !strings.Contains(said, "summary is off") {
		t.Errorf("set_links_weekly: %s", said)
	}
	if said, _ := e.call(t, "links_week", map[string]any{"project": shop}); !strings.Contains(said, "summary is off") {
		t.Errorf("links_week after off: %s", said)
	}
	// DL-44: no tests yet; an unknown one is named; a test is asked for, and starts once confirmed
	if said, _ := e.call(t, "list_link_tests", map[string]any{"project": shop}); !strings.Contains(said, "No tests yet") || !strings.Contains(said, "Android") {
		t.Errorf("list_link_tests: %s", said)
	}
	if res, err := e.session.CallTool(context.Background(), &sdk.CallToolParams{Name: "link_test", Arguments: map[string]any{"project": shop, "test": "abt_nope", "action": "start"}}); err != nil || !res.IsError ||
		!strings.Contains(fmt.Sprint(res.Content[0].(*sdk.TextContent).Text), "Call list_link_tests") {
		t.Errorf("link_test unknown: %v %+v", err, res)
	}
	// DL-45: the screens published for AI assistants come from the route map and pass their checks;
	// one is renamed and one hidden once the person confirms
	if said, _ := e.call(t, "link_actions", map[string]any{"project": shop}); !strings.Contains(said, "publishes 3 screens") || !strings.Contains(said, "passes its checks") ||
		!strings.Contains(said, "/.well-known/clearlook-links.json") || !strings.Contains(said, "Open product (id) · route /product/:id") {
		t.Errorf("link_actions: %s", said)
	}
	if said := confirmTool("set_link_actions", map[string]any{"project": shop, "actions": []map[string]any{{"route": "/product/:id", "title": "See a product"}, {"route": "/promo/:campaign", "hidden": true}}}); !strings.Contains(said, "now lists 2 screens") {
		t.Errorf("set_link_actions: %s", said)
	}
	if said, _ := e.call(t, "link_actions", map[string]any{"project": shop}); !strings.Contains(said, "See a product · route") || !strings.Contains(said, "(hidden)") {
		t.Errorf("link_actions after: %s", said)
	}
}
