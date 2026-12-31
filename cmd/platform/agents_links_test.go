package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clearlookhq/clearlook/internal/auth"
)

// Deep Links DL-14, DL-15 (P7): a coding agent tests the app's setup, makes a deep link after the
// person's yes, explains it, reads its stats and exports everything, with MCP tools alone.
func TestAgentDeepLinks(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	db := e.db()
	if _, err := db.DB().Exec(`INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES ('go.shop.test', ?, 'live', 'cname', 't', ?)`, e.shop, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	// adding an app takes a project admin: a key that may change settings, as the person would in the dashboard
	admin := "pat_agentslinksadmin0000000000000000"
	var org, uid int64
	db.DB().QueryRow(`SELECT organisation_id, created_by FROM api_keys WHERE key_hash = ?`, auth.Sha(e.key)).Scan(&org, &uid)
	if _, err := db.DB().Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'admin', ?, ?, '["settings:write"]', ?)`, org, admin[:12], auth.Sha(admin), uid); err != nil {
		t.Fatal(err)
	}
	api := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, e.base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	shop := fmt.Sprint(e.shop)

	// before any app: the tool says where to add one
	if r, _ := e.session.CallTool(t.Context(), toolCall("test_link_setup", map[string]any{"project": shop})); r == nil || !r.IsError || !strings.Contains(textOf(r), "Links › App links") {
		t.Fatalf("no app yet: %v", textOf(r))
	}
	if code, out := api("POST", "/api/projects/"+shop+"/link-apps", `{"name":"Shop","domain":"go.shop.test","android_package":"com.shop.app","android_sha256":["14:6D:E9:83:C5:73:06:50:D8:EE:B9:95:2F:34:FC:64:16:A0:83:42:E6:1D:BE:A8:8A:04:96:B2:3F:CF:44:E5"],"ios_bundle_id":"com.shop.app","ios_team_id":"A1B2C3D4E5","ios_app_store_id":"1234567890"}`); code != 201 {
		t.Fatalf("app: %d %v", code, out)
	}
	said, res := e.call(t, "test_link_setup", map[string]any{"project": shop})
	if !strings.Contains(said, "[FIX]") || !strings.Contains(said, "adb shell pm verify-app-links --re-verify com.shop.app") || !strings.Contains(said, "No live test yet") {
		t.Fatalf("test_link_setup: %s", said)
	}
	if b, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(b), `"failures"`) {
		t.Errorf("no machine-readable result: %s", b)
	}

	// a deep link: preview, nothing made; then the yes
	args := map[string]any{"project": shop, "deep_link": "https://shop.test/product/42", "android_min_version": "42", "social_title": "New shoes", "utm_source": "agent"}
	prev, pr := e.call(t, "create_deep_link", args)
	if !strings.Contains(prev, "Preview, nothing changed yet") || !strings.Contains(prev, "opens \"Shop\"") {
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
	made, _ := e.call(t, "create_deep_link", args)
	short := ""
	for _, w := range strings.Fields(made) {
		if strings.HasPrefix(w, "https://go.shop.test/") && !strings.Contains(w, "?d=1") {
			short = strings.TrimSuffix(w, ".")
			break
		}
	}
	if short == "" || !strings.Contains(made, "?d=1") {
		t.Fatalf("create_deep_link: %s", made)
	}
	if out, _ := e.call(t, "explain_link", map[string]any{"project": shop, "link": short}); !strings.Contains(out, "Android, no app") || !strings.Contains(out, "version 42") {
		t.Errorf("explain_link: %s", out)
	}
	if out, _ := e.call(t, "get_link_stats", map[string]any{"project": shop, "link": short}); !strings.Contains(out, "platform,clicks,store_redirects,installs,first_opens,reopens,previews") || !strings.Contains(out, "total,0,0,0,0,0,0") {
		t.Errorf("get_link_stats: %s", out)
	}
	if out, _ := e.call(t, "export_links", map[string]any{"project": shop}); !strings.Contains(out, "1 links, 1 apps, 1 domains") || !strings.Contains(out, short) {
		t.Errorf("export_links: %s", out)
	}
	// Google's export, through an agent: a preview, then the yes
	file := "Short link,link,apn,ibi,archived status,link name,creation timestamp\n" +
		"https://shopapp.page.link/AbCd,https://shop.test/product/7,com.shop.app,com.shop.app,,From Firebase,2023-01-01\n" +
		"https://shopapp.page.link/gone,https://shop.test/old,com.shop.app,com.shop.app,ARCHIVED,Old,2022-01-01\n"
	iargs := map[string]any{"project": shop, "file": file}
	prev, pr = e.call(t, "import_links", iargs)
	if !strings.Contains(prev, "Would import 2 links") || !strings.Contains(prev, "[MOVE] 2 links from shopapp.page.link to go.shop.test") {
		t.Fatalf("import preview: %s", prev)
	}
	b, _ = json.Marshal(pr.StructuredContent)
	json.Unmarshal(b, &pv)
	iargs["confirm"], iargs["confirm_token"] = true, pv.Result.Token
	if out, _ := e.call(t, "import_links", iargs); !strings.Contains(out, "Imported 2 links") {
		t.Errorf("import_links: %s", out)
	}
	if out, _ := e.call(t, "explain_link", map[string]any{"project": shop, "link": "https://go.shop.test/abcd"}); !strings.Contains(out, "Android, has the app") {
		t.Errorf("imported link: %s", out)
	}
	// a wrong link names the fix
	if r, _ := e.session.CallTool(t.Context(), toolCall("explain_link", map[string]any{"project": shop, "link": "https://go.shop.test/nope"})); r == nil || !r.IsError || !strings.Contains(textOf(r), "No link") {
		t.Errorf("unknown link: %v", textOf(r))
	}

	// DL-23: links in bulk from a CSV: the preview names the bad row, the yes makes the rest
	sheet := "deep_link,slug,campaign\nhttps://shop.test/product/1,bulk-one,spring\njavascript:alert(1),,spring\nhttps://shop.test/product/3,bulk-three,spring\n"
	bargs := map[string]any{"project": shop, "csv": sheet}
	prev, pr = e.call(t, "create_links_bulk", bargs)
	if !strings.Contains(prev, "Make 2 links") || !strings.Contains(prev, "Row 3 (destination)") {
		t.Fatalf("bulk preview: %s", prev)
	}
	b, _ = json.Marshal(pr.StructuredContent)
	json.Unmarshal(b, &pv)
	bargs["confirm"], bargs["confirm_token"] = true, pv.Result.Token
	if out, _ := e.call(t, "create_links_bulk", bargs); !strings.Contains(out, "Made 2 links") || !strings.Contains(out, "/bulk-three") {
		t.Errorf("create_links_bulk: %s", out)
	}
	if code, out := api("POST", "/api/v1/links/bulk?project="+shop, `[{"deep_link":"https://shop.test/a"},{"deep_link":"https://shop.test/b"}]`); code != 201 || out["created"] != 2.0 {
		t.Errorf("bulk with a key: %d %v", code, out)
	}
}

func toolCall(name string, args map[string]any) *sdk.CallToolParams {
	return &sdk.CallToolParams{Name: name, Arguments: args}
}

// textOf: a tool result's words, errors included
func textOf(r *sdk.CallToolResult) string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}
