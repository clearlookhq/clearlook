package links

import (
	"net/url"
	"strings"
	"testing"
)

func waCodes(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	var list []map[string]any
	for _, c := range out["codes"].([]any) {
		list = append(list, c.(map[string]any))
	}
	return list
}

func TestWhatsAppCodes(t *testing.T) {
	e := bioSetup(t)

	// a code needs the number first
	if w, _ := e.call("editor", "POST", "/api/projects/1/whatsapp/codes", `{"place":"Instagram bio"}`); w.Code != 409 {
		t.Fatalf("code before number: %d", w.Code)
	}
	if w, out := e.call("editor", "PUT", "/api/projects/1/whatsapp", `{"number":"12","message":"Hi"}`); w.Code != 400 || out["field"] != "number" {
		t.Fatalf("short number: %d %v", w.Code, out)
	}
	if w, _ := e.call("viewer", "PUT", "/api/projects/1/whatsapp", `{"number":"+234 801 234 5678"}`); w.Code != 403 {
		t.Fatalf("viewer saved: %d", w.Code)
	}
	w, out := e.call("editor", "PUT", "/api/projects/1/whatsapp", `{"number":"+234 801 234 5678","message":"Hi, I want to order"}`)
	if w.Code != 200 || out["setup"].(map[string]any)["number"] != "+2348012345678" {
		t.Fatalf("save: %d %v", w.Code, out)
	}

	// codes count up per prefix and never repeat, even after one is removed
	e.call("editor", "POST", "/api/projects/1/whatsapp/codes", `{"place":"Instagram bio","source":"Instagram","prefix":"IG"}`)
	e.call("editor", "POST", "/api/projects/1/whatsapp/codes", `{"place":"Instagram story","source":"Instagram","prefix":"IG"}`)
	_, out = e.call("editor", "POST", "/api/projects/1/whatsapp/codes", `{"place":"Flyer at the market"}`)
	codes := waCodes(t, out)
	// "Flyer at the market" with no prefix: the first letters of its first three words
	if len(codes) != 3 || codes[0]["code"] != "IG1" || codes[1]["code"] != "IG2" || codes[2]["code"] != "FAT1" {
		t.Fatalf("codes: %v", codes)
	}
	ig2 := codes[1]["link_id"].(string)
	_, out = e.call("editor", "DELETE", "/api/projects/1/whatsapp/codes/"+ig2, "")
	if len(waCodes(t, out)) != 2 {
		t.Fatalf("removed code still listed")
	}
	_, out = e.call("editor", "POST", "/api/projects/1/whatsapp/codes", `{"place":"Instagram reel","source":"Instagram","prefix":"IG"}`)
	codes = waCodes(t, out)
	if codes[len(codes)-1]["code"] != "IG3" {
		t.Fatalf("a removed code was handed out again: %v", codes)
	}

	// the link opens WhatsApp with the message and the code, and records the tap with its source
	ig1 := codes[0]
	slug := strings.TrimPrefix(ig1["short_url"].(string), "https://app.example/l/")
	res := e.visit("app.example", "/l/"+slug)
	if res.Code != 302 {
		t.Fatalf("follow: %d", res.Code)
	}
	loc, _ := url.Parse(res.Header().Get("Location"))
	if loc.Host != "wa.me" || loc.Path != "/2348012345678" || loc.Query().Get("text") != "Hi, I want to order (ref IG1)" {
		t.Fatalf("destination: %s", res.Header().Get("Location"))
	}
	var sawContact bool
	for _, ev := range e.drain() {
		if strings.Contains(strings.Join([]string{ev.UTMSource, ev.UTMCampaign}, " "), "2348012345678") {
			t.Fatalf("the number reached an event: %+v", ev)
		}
		if ev.Event == "$contact" {
			sawContact = true
			if ev.UTMSource != "instagram" || ev.UTMMedium != "whatsapp" || ev.UTMCampaign != "whatsapp-ig1" || ev.Properties["channel"] != "whatsapp" {
				t.Fatalf("contact event: %+v", ev)
			}
		}
	}
	if !sawContact {
		t.Fatalf("no $contact for the tap")
	}

	// a new number reaches every code's link
	e.call("editor", "PUT", "/api/projects/1/whatsapp", `{"number":"+44 7700 900123","message":"Hello"}`)
	res = e.visit("app.example", "/l/"+slug)
	if loc, _ := url.Parse(res.Header().Get("Location")); loc.Path != "/447700900123" || loc.Query().Get("text") != "Hello (ref IG1)" {
		t.Fatalf("after a new number: %s", res.Header().Get("Location"))
	}

	// chats: counted, undone, and kept to the project
	lid := ig1["link_id"].(string)
	e.call("editor", "POST", "/api/projects/1/whatsapp/codes/"+lid+"/chats", "")
	_, out = e.call("editor", "POST", "/api/projects/1/whatsapp/codes/"+lid+"/chats", "")
	if waCodes(t, out)[0]["chats"].(float64) != 2 {
		t.Fatalf("chats: %v", waCodes(t, out)[0])
	}
	_, out = e.call("editor", "DELETE", "/api/projects/1/whatsapp/codes/"+lid+"/chats/last", "")
	if waCodes(t, out)[0]["chats"].(float64) != 1 {
		t.Fatalf("undo: %v", waCodes(t, out)[0])
	}
	if w, _ := e.call("editor", "POST", "/api/projects/2/whatsapp/codes/"+lid+"/chats", ""); w.Code != 404 {
		t.Fatalf("another project counted a chat: %d", w.Code)
	}

	// the codes stay off the main Links list
	_, out = e.call("viewer", "GET", "/api/projects/1/links", "")
	if n := len(out["links"].([]any)); n != 0 {
		t.Fatalf("codes in the links list: %d", n)
	}
}

func TestInitialsOf(t *testing.T) {
	for in, want := range map[string]string{"Instagram bio": "IB", "Flyer": "F", "WhatsApp status at work today": "WSA", "  ": "W", "123 go": "G"} {
		if got := initialsOf(in); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}
