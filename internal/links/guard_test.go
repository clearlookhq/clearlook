package links

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// DL-38: a release that drops a screen live links still open fails the check, with how many
// links and taps last week and the fix; moving the links repoints them and the check passes
func TestReleaseGuard(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	base := "/api/projects/1/link-apps/" + app + "/routes"
	mk := func(path string) string {
		w, out := e.do("POST", "/api/projects/1/links", `{"destination":"https://shop.example`+path+`","app":{"app_id":"`+app+`"}}`)
		if w.Code != 201 {
			t.Fatalf("link %s: %d %s", path, w.Code, w.Body)
		}
		return out["id"].(string)
	}
	// three links to products, one to the cart, one to a screen that never existed
	p1, p2, p3 := mk("/product/42"), mk("/product/7?size=9"), mk("/product/8")
	mk("/cart")
	odd := mk("/old/thing")
	// a paused link doesn't count
	paused := mk("/product/99")
	e.s.db().Exec(`UPDATE links SET status = 'paused' WHERE id = ?`, paused)

	// taps last week: 3 + 2 on products, 1 bot (not counted), 1 tap 10 days ago (not counted)
	now := time.Now()
	var rows []store.Event
	tap := func(id string, at time.Time, bot bool) {
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)), Event: "$link_click", Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(),
			DeviceID: fmt.Sprint("d", len(rows)), IsBot: bot, Properties: map[string]any{"$link_id": id}, AccountIDs: map[string]string{}})
	}
	for i := 0; i < 3; i++ {
		tap(p1, now.Add(-time.Hour), false)
	}
	tap(p2, now.Add(-2*time.Hour), false)
	tap(p2, now.Add(-3*time.Hour), false)
	tap(p3, now.Add(-time.Hour), true)
	tap(p3, now.Add(-10*24*time.Hour), false)
	tap(odd, now.Add(-time.Hour), false)
	if _, err := e.ev.Append(context.Background(), "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}

	// the saved map (today's build)
	if w, _ := e.do("PUT", base, `{"source":"go_router","routes":[{"path":"/"},{"path":"/product/:id","file":"lib/router.dart:12"},{"path":"/cart"}]}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}

	// the new build renames /product/:id to /item/:id
	next := `{"source":"go_router","routes":[{"path":"/"},{"path":"/item/:id"},{"path":"/cart"}]}`
	w, out := e.do("POST", base+"/check", next, "X-Role", "viewer")
	if w.Code != 200 || out["ok"] != false {
		t.Fatalf("check: %d %s", w.Code, w.Body)
	}
	rm := out["removed"].([]any)
	if len(rm) != 1 {
		t.Fatalf("removed: %v", rm)
	}
	g := rm[0].(map[string]any)
	if g["route"] != "/product/:id" || g["links"] != 3.0 || g["taps_7d"] != 5.0 || g["move_to"] != "/item/:id" || g["file"] != "lib/router.dart:12" {
		t.Fatalf("group: %v", g)
	}
	want := "This release removes /product/:id, used by 3 live links with 5 taps last week. Keep the screen, or move the links to /item/:id: platform links move /product/:id /item/:id."
	if g["message"] != want || out["message"] != want {
		t.Fatalf("message:\n%v\n%v", g["message"], out["message"])
	}
	// the link that opened no screen before is listed, and doesn't fail the check
	if a := out["already"].(map[string]any); a["links"] != 1.0 || a["taps_7d"] != 1.0 {
		t.Fatalf("already: %v", a)
	}
	if fmt.Sprint(out["added"]) != "[/item/:id]" || out["checked_links"] != 5.0 {
		t.Fatalf("added/checked: %v %v", out["added"], out["checked_links"])
	}
	// the check changed nothing
	if w, got := e.do("GET", base, "", "X-Role", "viewer"); w.Code != 200 || !strings.Contains(fmt.Sprint(got["paths"]), "/product/:id") {
		t.Fatalf("map changed: %v", got)
	}

	// allowing the removal passes, and says so
	w, out = e.do("POST", base+"/check", strings.TrimSuffix(next, "}")+`,"allow":["/product/:id"]}`, "X-Role", "viewer")
	if out["ok"] != true || !strings.Contains(out["message"].(string), "except the screens you allowed") || !strings.HasPrefix(out["removed"].([]any)[0].(map[string]any)["message"].(string), "Allowed: ") {
		t.Fatalf("allow: %s", w.Body)
	}

	// moving: viewers can't; a target with a :name the old screen lacks is refused; a dry run changes nothing
	if w, _ := e.do("POST", base+"/move", `{"from":"/product/:id","to":"/item/:id"}`, "X-Role", "viewer"); w.Code != 403 {
		t.Fatalf("viewer move: %d", w.Code)
	}
	if w, out := e.do("POST", base+"/move", `{"from":"/product/:id","to":"/item/:sku","dry_run":true}`); w.Code != 400 || !strings.Contains(out["message"].(string), ":sku") {
		t.Fatalf("bad names: %d %v", w.Code, out)
	}
	// the target must be in the saved map
	if w, out := e.do("POST", base+"/move", `{"from":"/product/:id","to":"/item/:id"}`); w.Code != 400 || !strings.Contains(out["message"].(string), "--save") {
		t.Fatalf("not saved yet: %d %v", w.Code, out)
	}
	w, out = e.do("POST", base+"/move", `{"from":"/product/:id","to":"/item/:id","dry_run":true}`)
	if w.Code != 200 || out["moved"] != 3.0 || !strings.Contains(out["message"].(string), "Nothing changed") {
		t.Fatalf("dry run: %d %s", w.Code, w.Body)
	}
	// save the new build's map, then move
	if w, _ := e.do("PUT", base, next); w.Code != 200 {
		t.Fatal("save next")
	}
	w, out = e.do("POST", base+"/move", `{"from":"/product/:id","to":"/item/:id"}`)
	if w.Code != 200 || out["moved"] != 3.0 {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	dest := func(id string) string {
		var d string
		e.s.db().QueryRow(`SELECT destination FROM links WHERE id = ?`, id).Scan(&d)
		return d
	}
	if d := dest(p2); d != "https://shop.example/item/7?size=9" {
		t.Fatalf("moved destination: %s", d)
	}
	if d := dest(paused); d != "https://shop.example/product/99" {
		t.Fatalf("paused link moved: %s", d)
	}
	// and the same build now passes
	if _, out := e.do("POST", base+"/check", next, "X-Role", "viewer"); out["ok"] != true || len(out["removed"].([]any)) != 0 {
		t.Fatalf("after move: %v", out)
	}
	// bad input says what to send
	if w, out := e.do("POST", base+"/check", `{"routes":[]}`, "X-Role", "viewer"); w.Code != 400 || !strings.Contains(out["message"].(string), "platform links guard") {
		t.Fatalf("empty: %d %v", w.Code, out)
	}
}

// with no saved map the check still works: each link's own path stands for its screen
func TestReleaseGuardWithoutSavedMap(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	e.do("POST", "/api/projects/1/links", `{"destination":"https://shop.example/promo/winter","app":{"app_id":"`+app+`"}}`)
	_, out := e.do("POST", "/api/projects/1/link-apps/"+app+"/routes/check", `{"source":"expo_router","routes":[{"path":"/promo/:slug"}]}`, "X-Role", "viewer")
	if out["ok"] != true {
		t.Fatalf("covered: %v", out)
	}
	_, out = e.do("POST", "/api/projects/1/link-apps/"+app+"/routes/check", `{"source":"expo_router","routes":[{"path":"/sale/:slug"}]}`, "X-Role", "viewer")
	if out["ok"] != false || !strings.Contains(out["message"].(string), "opens no screen at /promo/winter, used by 1 live link with 0 taps") {
		t.Fatalf("not covered: %v", out["message"])
	}
}
