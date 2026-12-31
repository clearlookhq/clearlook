package links

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// DL-40: Branch links come in with their short names, on the custom domain as they were and from
// app.link to the app's domain, with their own data on the page address
func TestBranchImport(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	e.app()
	file := "url,$canonical_url,$desktop_url,$deeplink_path,~channel,~feature,~campaign,$og_title,coupon,$one_time_use,Clicks,Created\n" +
		"https://go.shop.example/spring,https://shop.example/sale,,product/42,instagram,social,spring,Spring sale,SPRING,true,120,2024-03-01\n" +
		"https://shopapp.app.link/AbC123xyz,,https://shop.example/p/7,,,,,,,,4,\n" +
		"https://shopapp.app.link/noweb,,,product/1,,,,,,,0,\n"

	w, res := e.do("POST", "/api/v1/links/import?dry_run=1", file, "Content-Type", "text/csv")
	if w.Code != 200 || res["links"].(map[string]any)["would_add"] != 2.0 || fmt.Sprint(res["from"]) != "[branch]" {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	w, res = e.do("POST", "/api/v1/links/import", file, "Content-Type", "text/csv")
	got := res["links"].(map[string]any)
	if w.Code != 200 || got["created"] != 2.0 || got["failed"] != 1.0 {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	if p := fmt.Sprint(res["problems"]); !strings.Contains(p, "web_needed") || !strings.Contains(p, "noweb") {
		t.Errorf("a link with no web page says what to give: %s", p)
	}
	if m := fmt.Sprint(res["moves"]); !strings.Contains(m, "from:shopapp.app.link") || !strings.Contains(m, "to:go.shop.example") || !strings.Contains(m, "belongs to Branch") {
		t.Errorf("moves: %s", m)
	}
	if ws := fmt.Sprint(res["warnings"]); !strings.Contains(ws, "$one_time_use (1)") || strings.Contains(ws, "Firebase Auth") {
		t.Errorf("warnings: %s", ws)
	}
	ctx := context.Background()
	l := e.s.lookup(ctx, "go.shop.example", "spring")
	if l == nil || l.App == nil || l.Destination != "https://shop.example/product/42?coupon=SPRING" || l.UTM["source"] != "instagram" ||
		l.UTM["medium"] != "social" || l.UTM["campaign"] != "spring" || l.App.Social.Title != "Spring sale" || l.App.Source != "branch_import" {
		t.Fatalf("spring: %+v %+v", l, l.App)
	}
	// Branch's codes are mixed case; the old address still finds it
	if l := e.s.lookup(ctx, "go.shop.example", "abc123xyz"); l == nil || l.Destination != "https://shop.example/p/7" || l.App == nil {
		t.Errorf("app.link link moved: %+v", l)
	}
	if w := tap(e.s.Redirect(http.NotFoundHandler()), "https://go.shop.example/spring", android); w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "package=com.shop.app") {
		t.Errorf("the old custom-domain link opens the app: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := tap(e.s.Redirect(http.NotFoundHandler()), "https://go.shop.example/AbC123xyz", android); w.Code != 302 {
		t.Errorf("the old mixed-case code resolves: %d", w.Code)
	}
	// a default page for links with none
	w, res = e.do("POST", "/api/v1/links/import?web=https://shop.example", file, "Content-Type", "text/csv")
	if got := res["links"].(map[string]any); got["created"] != 1.0 || got["exists"] != 2.0 {
		t.Errorf("web=: %s", w.Body)
	}
	if l := e.s.lookup(ctx, "go.shop.example", "noweb"); l == nil || l.Destination != "https://shop.example/product/1" {
		t.Errorf("noweb with web=: %+v", l)
	}
}

// DL-40: OneLink, as a CSV and as long links, one a line
func TestOneLinkImport(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	e.app()
	csv := "OneLink URL,pid,c,af_channel,af_dp,af_web_dp,deep_link_value,af_sub1,is_retargeting\n" +
		"https://shop.onelink.me/H5hv/promo1,email,spring,newsletter,shopapp://product/9,https://shop.example/p/9,product9,vip,true\n"
	long := "https://shop.onelink.me/H5hv?pid=sms&c=drop&af_dp=shopapp%3A%2F%2Fcart&af_web_dp=https%3A%2F%2Fshop.example%2Fcart\n"
	body, ct := multipartBody(t, []byte(csv), []byte(long))
	w, res := e.do("POST", "/api/v1/links/import", body, "Content-Type", ct)
	if w.Code != 200 || res["links"].(map[string]any)["created"] != 2.0 || fmt.Sprint(res["from"]) != "[onelink]" {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	if m := fmt.Sprint(res["moves"]); !strings.Contains(m, "belongs to AppsFlyer") {
		t.Errorf("moves: %s", m)
	}
	ctx := context.Background()
	l := e.s.lookup(ctx, "go.shop.example", "h5hv/promo1")
	if l == nil || l.App == nil || l.Destination != "https://shop.example/product/9?af_sub1=vip&deep_link_value=product9" || l.UTM["source"] != "email" ||
		l.UTM["campaign"] != "spring" || l.UTM["medium"] != "newsletter" || l.App.DesktopFallback != "https://shop.example/p/9" || l.App.Source != "onelink_import" {
		t.Fatalf("promo1: %+v %+v", l, l.App)
	}
	n := 0
	e.s.db().QueryRow(`SELECT COUNT(*) FROM links WHERE project_id = 1 AND slug LIKE 'h5hv/%' AND destination = 'https://shop.example/cart'`).Scan(&n)
	if n != 1 {
		t.Errorf("the long link came in under its template's ID: %d", n)
	}
	// ?app= must name an app of the project
	if w, _ := e.do("POST", "/api/v1/links/import?app=com.nope", csv, "Content-Type", "text/csv"); w.Code != 400 || !strings.Contains(w.Body.String(), "Links › App links") {
		t.Errorf("unknown app: %d %s", w.Code, w.Body)
	}
}

func TestVendorOf(t *testing.T) {
	for _, c := range []struct {
		file, want string
	}{
		{"url,$desktop_url\nhttps://x.example/a,https://x.example\n", vendorBranch},
		{"https://shop.app.link/abc\n", vendorBranch},
		{"url,pid,c\nhttps://go.x.example/a/b,email,c\n", vendorOneLink},
		{"https://shop.onelink.me/AbCd/x\n", vendorOneLink},
		{"Short link,link,apn\nhttps://x.page.link/a,https://x.example,com.x\n", ""},
		{`{"short_link":"https://go.x.example/a","link":"https://x.example"}` + "\n", ""},
		{`[{"url":"https://go.x.example/a","data":{"$deeplink_path":"p/1","~campaign":"c"}}]`, vendorBranch},
	} {
		rows, head, err := readRaw([]byte(c.file))
		if err != nil {
			t.Fatal(err)
		}
		if got := vendorOf(head, rows); got != c.want {
			t.Errorf("%q: %q, want %q", c.file, got, c.want)
		}
	}
	if p := appPath("shopapp://product/42?x=1"); p != "/product/42?x=1" {
		t.Errorf("appPath: %s", p)
	}
	if p := appPath("product/42"); p != "/product/42" {
		t.Errorf("appPath: %s", p)
	}
}
