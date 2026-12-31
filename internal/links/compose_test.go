package links

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// DL-37: 20 plain-words requests each become a valid link (made through the normal POST /links,
// so the route map, safety and name checks all run), and the reading is right
func TestComposeEvals(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "") // the app's pages live on https://shop.example
	routes := `{"source":"go_router","routes":[{"path":"/"},{"path":"/cart"},{"path":"/product/:id"},{"path":"/sale/:campaign"},{"path":"/account/orders/:orderId"},{"path":"/invite/:code"},{"path":"/help/*"},{"path":"/collections/:handle"}]}`
	if w, _ := e.call("editor", "PUT", "/api/projects/1/link-apps/"+app+"/routes", routes); w.Code != 200 {
		t.Fatal("routes")
	}

	type want struct {
		path, template, campaign, slug, title, to string
		qr, wa                                    bool
		tags                                      []string
	}
	evals := []struct {
		text string
		want want
	}{
		{"Invite link for Black Friday to the sale screen, with a QR and a WhatsApp message", want{path: "/sale/black-friday", campaign: "Black Friday", qr: true, wa: true, title: "Black Friday invite", tags: []string{"invite"}, template: "whatsapp_broadcast"}},
		{"link to product 42 for Instagram", want{path: "/product/42", template: "instagram"}},
		{"open the cart", want{path: "/cart", title: "Cart"}},
		{"QR code for the flyer that opens the home screen", want{path: "/", qr: true, template: "flyer"}},
		{"Cyber Monday sale link for the newsletter", want{path: "/sale/cyber-monday", campaign: "Cyber Monday", template: "newsletter"}},
		{"order 512 link to send on WhatsApp to +234 803 123 4567", want{path: "/account/orders/512", wa: true, to: "2348031234567", template: "whatsapp_broadcast"}},
		{"invite code JOHN10 link", want{path: "/invite/JOHN10", tags: []string{"invite"}}},
		{"help page link for TikTok bio", want{path: "/help", template: "tiktok"}},
		{"product page for item SKU-881 with a QR", want{path: "/product/SKU-881", qr: true}},
		{"Make a short link to https://shop.example/product/7 for LinkedIn", want{path: "/product/7", template: "linkedin"}},
		{"Link for the summer launch campaign to collection summer-24", want{path: "/collections/summer-24", campaign: "Summer Launch"}},
		{"Mother's Day promo to the sale screen on Facebook", want{path: "/sale/mothers-day", campaign: "Mother's Day", template: "facebook_ad"}},
		{`a link to /account/orders/77 called "Your order"`, want{path: "/account/orders/77", title: "Your order"}},
		{"Black Friday QR for the poster to the sale page, named bf-poster", want{path: "/sale/black-friday", slug: "bf-poster", qr: true, template: "flyer", campaign: "Black Friday"}},
		{"Share link for the cart on X", want{path: "/cart", template: "x"}},
		{"Easter campaign link to product 99, tag spring and promo", want{path: "/product/99", campaign: "Easter", tags: []string{"spring", "promo"}}},
		{"referral link for Ramadan to the home screen", want{path: "/", campaign: "Ramadan", tags: []string{"referral"}}},
		{"link to the orders screen for order 1024", want{path: "/account/orders/1024"}},
		{"Telegram link to the help screen about returns", want{path: "/help", template: "telegram"}},
		{"Give me a link for Singles Day to collection 11-11 with a QR code for the email", want{path: "/collections/11-11", campaign: "Singles Day", qr: true, template: "newsletter"}},
	}
	if len(evals) != 20 {
		t.Fatal("the PRD asks for 20")
	}
	for _, ev := range evals {
		w, out := e.call("editor", "POST", "/api/projects/1/links/compose", `{"text":`+jsonStr(ev.text)+`}`)
		var d Draft
		json.Unmarshal(w.Body.Bytes(), &d)
		if w.Code != 200 || !d.Ready {
			t.Errorf("%q: not ready: %v", ev.text, out)
			continue
		}
		got := strings.TrimPrefix(d.Destination, "https://shop.example")
		if got != ev.want.path || d.AppID != app {
			t.Errorf("%q: path %q app %q, want %q", ev.text, got, d.AppID, ev.want.path)
		}
		if d.Template != ev.want.template || d.Campaign != ev.want.campaign || d.Slug != ev.want.slug || d.QR != ev.want.qr || d.WhatsApp != ev.want.wa || d.To != ev.want.to {
			t.Errorf("%q: got template %q campaign %q slug %q qr %v wa %v to %q", ev.text, d.Template, d.Campaign, d.Slug, d.QR, d.WhatsApp, d.To)
		}
		if ev.want.title != "" && d.Title != ev.want.title {
			t.Errorf("%q: title %q, want %q", ev.text, d.Title, ev.want.title)
		}
		if strings.Join(d.Tags, ",") != strings.Join(ev.want.tags, ",") {
			t.Errorf("%q: tags %v, want %v", ev.text, d.Tags, ev.want.tags)
		}
		if d.WhatsApp && d.ShareText == "" {
			t.Errorf("%q: no message", ev.text)
		}
		if len(d.Reading) == 0 {
			t.Errorf("%q: no reading", ev.text)
		}
		// the draft makes a real link
		body, _ := json.Marshal(d.Create)
		if w, out := e.call("editor", "POST", "/api/projects/1/links", string(body)); w.Code != 201 {
			t.Errorf("%q: create %d %v (%s)", ev.text, w.Code, out, body)
		}
	}

	// what's missing comes back as one question with the choices
	for text, missing := range map[string]string{
		"link to the checkout screen": "screen",
		"link to the product screen":  "screen",
		"":                            "page",
	} {
		_, out := e.call("editor", "POST", "/api/projects/1/links/compose", `{"text":`+jsonStr(text)+`}`)
		if out["ready"] != false || out["missing"] != missing || out["question"] == "" {
			t.Errorf("%q: %v", text, out)
		}
	}
	_, out := e.call("editor", "POST", "/api/projects/1/links/compose", `{"text":"link to the checkout screen"}`)
	if c := fmt.Sprint(out["choices"]); !strings.Contains(c, "/product/:id") {
		t.Errorf("the screens should come as choices: %v", out)
	}
	if q, _ := out["question"].(string); strings.Contains(q, "/:") {
		t.Errorf("the question shows route code: %v", q)
	}
	if w, _ := e.call("viewer", "POST", "/api/projects/1/links/compose", `{"text":"cart"}`); w.Code != 403 {
		t.Errorf("viewer: %d", w.Code)
	}
}

// a project without apps: a page in the words makes a plain short link
func TestComposePlain(t *testing.T) {
	e := appSetup(t)
	_, out := e.call("editor", "POST", "/api/projects/1/links/compose", `{"text":"short link to https://shop.example/blog/spring for Instagram"}`)
	if out["ready"] != true || out["app_id"] != nil || out["destination"] != "https://shop.example/blog/spring" || out["template"] != "instagram" {
		t.Fatalf("%v", out)
	}
	_, out = e.call("editor", "POST", "/api/projects/1/links/compose", `{"text":"link to the sale screen"}`)
	if out["ready"] != false || out["missing"] != "page" || !strings.Contains(out["question"].(string), "Links › App links") {
		t.Fatalf("%v", out)
	}
}

func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
