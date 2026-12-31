package links

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// DL-27: a WhatsApp message with the link in it; taps from it are counted as WhatsApp and still
// open the app on the right screen
func TestWhatsAppShare(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	lid := e.makeAppLink(app, `,"social":{"title":"New shoes just dropped"}`)["id"].(string)

	w, out := e.call("viewer", "GET", "/api/projects/1/links/"+lid+"/share", "")
	if w.Code != 200 || out["link"] != "https://go.shop.example/shoes?wa=1" || out["text"] != "New shoes just dropped\nhttps://go.shop.example/shoes?wa=1" {
		t.Fatalf("share: %d %s", w.Code, w.Body)
	}
	wa, _ := url.Parse(out["whatsapp_url"].(string))
	if wa.Host != "wa.me" || wa.Path != "/" || wa.Query().Get("text") != out["text"] || strings.Contains(wa.RawQuery, "+") {
		t.Fatalf("wa.me: %s", out["whatsapp_url"])
	}
	// one chat, the message written by the person, {link} where they want it
	_, out = e.call("viewer", "GET", "/api/projects/1/links/"+lid+"/share?to="+url.QueryEscape("+234 0803 123 4567")+"&text="+url.QueryEscape("Get 10% off: {link} today"), "")
	if !strings.HasPrefix(out["whatsapp_url"].(string), "https://wa.me/2340803") && !strings.HasPrefix(out["whatsapp_url"].(string), "https://wa.me/234803") {
		t.Fatalf("to: %s", out["whatsapp_url"])
	}
	if out["text"] != "Get 10% off: https://go.shop.example/shoes?wa=1 today" {
		t.Fatalf("text: %v", out["text"])
	}
	if w, out := e.call("viewer", "GET", "/api/projects/1/links/"+lid+"/share?to=12", ""); w.Code != 400 || !strings.Contains(out["message"].(string), "country code") {
		t.Fatalf("bad number: %d %v", w.Code, out)
	}

	// tapped in WhatsApp on an Android phone with the app: it opens the app, counted as WhatsApp
	e.drain()
	r := httptest.NewRequest("GET", "https://go.shop.example/shoes?wa=1", nil)
	r.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Mobile Safari/537.36")
	rec := httptest.NewRecorder()
	e.pub.ServeHTTP(rec, r)
	evs := e.drain()
	if len(evs) == 0 || evs[0].Properties["$link_via"] != "whatsapp" {
		t.Fatalf("tap: %d %+v", rec.Code, evs)
	}
	if strings.Contains(rec.Body.String()+rec.Header().Get("Location"), "wa=1") && !strings.Contains(rec.Body.String(), "go.shop.example/shoes?wa=1") {
		t.Fatalf("wa=1 leaked to the destination: %s", rec.Header().Get("Location"))
	}
	if !strings.Contains(rec.Body.String(), "product/42") && !strings.Contains(rec.Header().Get("Location"), "product") && !strings.Contains(rec.Body.String(), "com.shop.app") {
		t.Fatalf("doesn't open the app screen: %d %s", rec.Code, rec.Body.String()[:min(300, rec.Body.Len())])
	}
}
