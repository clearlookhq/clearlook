package links

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type bioEnv struct {
	t   *testing.T
	s   *Service
	api *http.ServeMux
	pub http.Handler
	a   *API
}

var roleRank = map[string]int{"viewer": 1, "editor": 2, "admin": 3}

func bioSetup(t *testing.T) *bioEnv {
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	db := meta.DB()
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop'), (2, 'Other', 'other')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Shop'), (2, 2, 'Other')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Meta: meta, Salts: capture.NewSalts(db), BaseURL: "https://app.example"}
	s.cache, s.domains, s.clicks = map[string]*cached{}, map[string]int64{}, make(chan click, 100)
	mux := http.NewServeMux()
	// the role comes in a header here; the real guard reads the member's role on the project
	guard := func(need string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if roleRank[r.Header.Get("X-Role")] < roleRank[need] {
				send(w, 403, problem("forbidden", "Not allowed."))
				return
			}
			h(w, r)
		}
	}
	a := &API{S: s}
	a.Mount(mux, guard)
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	return &bioEnv{t, s, mux, s.Redirect(app), a}
}

func (e *bioEnv) call(role, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.api.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func (e *bioEnv) visit(host, path string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "http://"+host+path, nil)
	r.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.pub.ServeHTTP(w, r)
	return w
}

func (e *bioEnv) drain() []store.Event {
	var out []store.Event
	for {
		select {
		case c := <-e.s.clicks:
			out = append(out, c.ev)
		default:
			return out
		}
	}
}

const shopPage = `{"handle":"Tandem_Shop","display_name":"Tandem Shop","bio":"Shoes made in Lagos.","buttons":[
	{"kind":"link","label":"Shop the drop","url":"https://tandem.example/drop"},
	{"kind":"whatsapp","number":"+234 801 234 5678","message":"Hi, I saw your bio"},
	{"kind":"email","email":"hello@tandem.example"},
	{"kind":"telegram","username":"@tandemshop"}]}`

func (e *bioEnv) save() map[string]any {
	w, out := e.call("editor", "PUT", "/api/projects/1/bio", shopPage)
	if w.Code != 200 {
		e.t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	return out
}

func buttonID(out map[string]any, kind string) string {
	for _, b := range out["page"].(map[string]any)["buttons"].([]any) {
		if m := b.(map[string]any); m["kind"] == kind {
			return m["id"].(string)
		}
	}
	return ""
}

func TestBioHandleRules(t *testing.T) {
	for in, want := range map[string]string{"shop": "shop", "@Tandem_Shop": "tandem_shop", "abc": "abc", "a_b_9": "a_b_9"} {
		if got, err := CheckHandle(in); err != nil || got != want {
			t.Fatalf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"ab", "has space", "dash-ed", "dot.ted", strings.Repeat("a", 31), "admin", "émile", ""} {
		if _, err := CheckHandle(bad); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
	e := bioSetup(t)
	e.save()
	// one handle, one page: another project cannot take it
	w, out := e.call("editor", "PUT", "/api/projects/2/bio", `{"handle":"tandem_shop","buttons":[]}`)
	if w.Code != 409 || out["field"] != "handle" {
		t.Fatalf("taken: %d %v", w.Code, out)
	}
	if w, _ := e.call("editor", "PUT", "/api/projects/2/bio", `{"handle":"no","buttons":[]}`); w.Code != 400 {
		t.Fatalf("short handle: %d", w.Code)
	}
	if w, _ := e.call("editor", "PUT", "/api/projects/2/bio", `{"handle":"other_shop","buttons":[{"kind":"whatsapp","number":"12"}]}`); w.Code != 400 {
		t.Fatalf("bad number: %d", w.Code)
	}
	// saving what the editor got back keeps each button and its link
	out = e.save()
	page, _ := json.Marshal(out["page"])
	w, again := e.call("editor", "PUT", "/api/projects/1/bio", string(page))
	if w.Code != 200 {
		t.Fatalf("resave: %d %v", w.Code, again)
	}
	b1 := out["page"].(map[string]any)["buttons"].([]any)[1].(map[string]any)
	b2 := again["page"].(map[string]any)["buttons"].([]any)[1].(map[string]any)
	if b1["id"] != b2["id"] || b1["link_id"] != b2["link_id"] || b1["link_id"] == "" {
		t.Fatalf("buttons changed: %v %v", b1, b2)
	}
}

func TestBioEditorPermissions(t *testing.T) {
	e := bioSetup(t)
	if w, _ := e.call("viewer", "PUT", "/api/projects/1/bio", shopPage); w.Code != 403 {
		t.Fatalf("viewer saved: %d", w.Code)
	}
	if w, _ := e.call("viewer", "DELETE", "/api/projects/1/bio", ""); w.Code != 403 {
		t.Fatalf("viewer deleted: %d", w.Code)
	}
	if w, out := e.call("viewer", "GET", "/api/projects/1/bio", ""); w.Code != 200 || out["page"] != nil {
		t.Fatalf("viewer read: %d %v", w.Code, out)
	}
	e.save()
	w, out := e.call("viewer", "GET", "/api/projects/1/bio", "")
	if w.Code != 200 || out["url"] != "https://app.example/@tandem_shop" {
		t.Fatalf("read: %d %v", w.Code, out)
	}
	if w, _ := e.call("viewer", "GET", "/api/projects/1/bio/qr", ""); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "<svg") {
		t.Fatalf("qr: %d", w.Code)
	}
	// the buttons' links stay out of the Links list
	if w, out := e.call("viewer", "GET", "/api/projects/1/links", ""); w.Code != 200 || len(out["links"].([]any)) != 0 {
		t.Fatalf("links list: %d %v", w.Code, out)
	}
	if w, _ := e.call("editor", "DELETE", "/api/projects/1/bio", ""); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := e.visit("app.example", "/@tandem_shop"); w.Code != 404 {
		t.Fatalf("deleted page still served: %d", w.Code)
	}
}

func TestBioPublicPageAndView(t *testing.T) {
	e := bioSetup(t)
	e.save()
	w := e.visit("app.example", "/@tandem_shop", "Referer", "https://l.instagram.com/?u=secret")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Tandem Shop") || !strings.Contains(body, "Shoes made in Lagos.") || !strings.Contains(body, "Chat on WhatsApp") {
		t.Fatalf("page: %d %s", w.Code, body)
	}
	if strings.Contains(body, "<script") || strings.Contains(body, "—") || strings.Contains(body, "–") || strings.Contains(body, "8012345678") || strings.Contains(body, "hello@tandem.example") {
		t.Fatalf("page leaks or has a script: %s", body)
	}
	if w.Header().Get("Set-Cookie") != "" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("headers: %v", w.Header())
	}
	evs := e.drain()
	if len(evs) != 1 || evs[0].Event != "$pageview" || evs[0].Properties["$pathname"] != "/@tandem_shop" || evs[0].ReferrerDomain != "l.instagram.com" || evs[0].Channel != "Organic Social" {
		t.Fatalf("view: %+v", evs)
	}
	if strings.Contains(evs[0].Properties["$referrer"].(string), "secret") {
		t.Fatalf("referrer kept its path: %v", evs[0].Properties)
	}
	// Instagram's in-app browser sends no referrer; its user agent still names it
	e.visit("app.example", "/@tandem_shop", "User-Agent", "Mozilla/5.0 (iPhone) Instagram 300.0")
	if evs := e.drain(); len(evs) != 1 || evs[0].ReferrerDomain != "instagram.com" {
		t.Fatalf("in-app: %+v", evs)
	}
	// unknown handles, bad handles and other hosts
	for _, p := range []string{"/@nobody_here", "/@x", "/@tandem_shop/nope"} {
		if w := e.visit("app.example", p); w.Code != 404 {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	if w := e.visit("status.other.example", "/@tandem_shop"); w.Code != 299 {
		t.Fatalf("other host: %d", w.Code)
	}
	// the project's own link domain serves it; another project's does not
	e.s.domains["go.tandem.example"], e.s.domains["go.other.example"] = 1, 2
	if w := e.visit("go.tandem.example", "/@tandem_shop"); w.Code != 200 {
		t.Fatalf("own domain: %d", w.Code)
	}
	if w := e.visit("go.other.example", "/@tandem_shop"); w.Code != 404 {
		t.Fatalf("other project's domain: %d", w.Code)
	}
}

func TestBioTapRecordsClickAndContact(t *testing.T) {
	e := bioSetup(t)
	out := e.save()
	wa := buttonID(out, "whatsapp")
	w := e.visit("app.example", "/@tandem_shop/"+wa)
	if w.Code != 302 || w.Header().Get("Location") != "https://wa.me/2348012345678?text=Hi%2C+I+saw+your+bio" {
		t.Fatalf("tap: %d %s", w.Code, w.Header().Get("Location"))
	}
	evs := e.drain()
	if len(evs) != 2 || evs[0].Event != "$link_click" || evs[1].Event != "$contact" {
		t.Fatalf("events: %+v", evs)
	}
	c := evs[1]
	if c.Properties["channel"] != "whatsapp" || c.Properties["$pathname"] != "/@tandem_shop" || c.IsBot || c.SessionID == "" {
		t.Fatalf("contact: %+v", c)
	}
	raw, _ := json.Marshal(evs)
	for _, secret := range []string{"8012345678", "saw your bio", "hello@tandem"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("event holds %q: %s", secret, raw)
		}
	}

	// email: the channel, never the address
	w = e.visit("app.example", "/@tandem_shop/"+buttonID(out, "email"))
	evs = e.drain()
	raw, _ = json.Marshal(evs)
	if w.Header().Get("Location") != "mailto:hello@tandem.example" || len(evs) != 2 || evs[1].Properties["channel"] != "email" || strings.Contains(string(raw), "hello@") {
		t.Fatalf("email tap: %s %s", w.Header().Get("Location"), raw)
	}

	// a plain link: a click with the bio's tags and no $contact
	w = e.visit("app.example", "/@tandem_shop/"+buttonID(out, "link"))
	evs = e.drain()
	if !strings.HasPrefix(w.Header().Get("Location"), "https://tandem.example/drop?") || !strings.Contains(w.Header().Get("Location"), "utm_source=bio") || len(evs) != 1 || evs[0].Event != "$link_click" {
		t.Fatalf("link tap: %s %+v", w.Header().Get("Location"), evs)
	}

	// the same button through /l/ is the same link, and a preview bot records no contact
	r := httptest.NewRequest("GET", "http://app.example/l/@tandem_shop/"+wa, nil)
	r.Header.Set("User-Agent", "WhatsApp/2.23")
	rec := httptest.NewRecorder()
	e.pub.ServeHTTP(rec, r)
	evs = e.drain()
	if rec.Code != 302 || len(evs) != 1 || !evs[0].IsBot {
		t.Fatalf("preview: %d %+v", rec.Code, evs)
	}
}
