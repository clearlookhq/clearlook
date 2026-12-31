package links

import (
	"context"
	"strings"
	"testing"
)

// DL-36: once an app has its route map, a link to a screen it doesn't have is stopped, with the
// screens it could use; links that already exist and imports keep working
func TestRouteCheck(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	base := "/api/projects/1/link-apps/" + app + "/routes"
	// no map yet: anything goes
	old := e.makeAppLink(app, "")
	if w, out := e.call("viewer", "GET", base, ""); w.Code != 200 || out["checking"] != false {
		t.Fatalf("no map: %d %v", w.Code, out)
	}
	link := func(path string) (int, map[string]any) {
		w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example`+path+`","app":{"app_id":"`+app+`"}}`)
		return w.Code, out
	}
	if code, _ := link("/anything/at/all"); code != 201 {
		t.Fatal("without a map every path is fine")
	}

	// the map from go_router; viewers can't change it
	routes := `{"source":"go_router","routes":[{"path":"/"},{"path":"/product/:id","file":"lib/router.dart:9"},{"path":"cart"},{"path":"/help/*"},{"path":"/product/:id"}]}`
	if w, _ := e.call("viewer", "PUT", base, routes); w.Code != 403 {
		t.Fatalf("viewer: %d", w.Code)
	}
	w, out := e.call("editor", "PUT", base, routes)
	if w.Code != 200 || out["checking"] != true || len(out["routes"].([]any)) != 4 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	// links made before keep working; the one to /anything/at/all is listed as matching no screen
	if um := out["unmatched"].([]any); len(um) != 1 || !strings.Contains(w.Body.String(), "/anything/at/all") {
		t.Fatalf("unmatched: %v", um)
	}
	_ = old

	for path, ok := range map[string]bool{"/product/42": true, "/cart": true, "/help/returns/how": true, "/": true, "/product/42?size=9": true, "/products/42": false, "/product": false, "/checkout": false} {
		code, out := link(path)
		if (code == 201) != ok {
			t.Errorf("%s: %d %v", path, code, out)
		}
		if !ok {
			msg, _ := out["message"].(string)
			if out["code"] != "unknown_route" || out["field"] != "destination" || !strings.Contains(msg, "isn't a screen in Shop") ||
				!strings.Contains(msg, "/product/:id") || !strings.Contains(msg, "from go_router") || !strings.Contains(msg, "platform links routes") {
				t.Errorf("%s: message %v", path, out)
			}
		}
	}

	// changing a link to a missing screen is stopped too
	w, _ = e.call("editor", "PATCH", "/api/projects/1/links/"+old["id"].(string), `{"destination":"https://shop.example/gone/1"}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "unknown_route") {
		t.Fatalf("edit: %d %s", w.Code, w.Body)
	}

	// an import keeps what it brings (P2)
	dest := "https://shop.example/legacy/9"
	if _, p := (&API{S: e.s}).prepareLink(context.Background(), 1, input{Destination: &dest, App: &LinkApp{AppID: app}, source: "import"}, nil); p != nil {
		t.Fatalf("import stopped: %v", p)
	}

	// bad input names the fix
	if w, out := e.call("editor", "PUT", base, `{"source":"go_router","routes":[{"path":"https://shop.example/x"}]}`); w.Code != 400 || !strings.Contains(out["message"].(string), "not a full address") {
		t.Fatalf("full address: %d %v", w.Code, out)
	}
	if w, out := e.call("editor", "PUT", base, `{"source":"go_router","routes":[]}`); w.Code != 400 || !strings.Contains(out["message"].(string), "DELETE") {
		t.Fatalf("empty: %d %v", w.Code, out)
	}

	// stop checking
	e.call("editor", "DELETE", base, "")
	if code, _ := link("/products/42"); code != 201 {
		t.Fatal("still checking after DELETE")
	}
}
