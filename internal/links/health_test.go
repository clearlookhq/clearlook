package links

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
)

// DL-26: a broken store page or association file is an alert; a blip is not; a fix closes it
func TestLinkHealth(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	link := e.makeAppLink(app, "")
	lid := link["id"].(string)

	var mu sync.Mutex
	status := map[string]int{"play.google.com": 200, "apps.apple.com": 200, "shop.example": 200}
	blips := 0 // answers that fail once, then work
	aasa := "" // a body in place of the real apple-app-site-association
	set := func(host string, code int) { mu.Lock(); status[host] = code; mu.Unlock() }
	// the domain's files, the way phones fetch them
	e.s.CheckClient = &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if strings.HasSuffix(r.URL.Path, "apple-app-site-association") && aasa != "" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(aasa))
			return w.Result(), nil
		}
		e.pub.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	var signals []notify.Signal
	h := &Health{S: e.s, Confirm: time.Millisecond, Emit: func(_ context.Context, s notify.Signal) { signals = append(signals, s) },
		Client: &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			w := httptest.NewRecorder()
			if blips > 0 {
				blips--
				w.WriteHeader(404)
				return w.Result(), nil
			}
			w.WriteHeader(status[r.URL.Host])
			return w.Result(), nil
		})}}
	firing := func() map[string]notify.Signal {
		m := map[string]notify.Signal{}
		for _, s := range signals {
			if s.Firing {
				m[s.DedupKey] = s
			} else {
				delete(m, s.DedupKey)
			}
		}
		return m
	}
	appKey := "links.health.app:" + app
	ctx := context.Background()

	// all well: no alert, and the answers are kept
	h.Project(ctx, 1, true)
	if f := firing(); len(f) != 0 {
		t.Fatalf("healthy project alerted: %+v", f)
	}
	if got := h.read(ctx, 1, "app:"+app); got.State != "ok" || len(got.Checks) != 4 {
		t.Fatalf("app answer: %+v", got)
	}

	// a blip (each address fails once) is checked again and is not an alert
	blips = 3
	h.Project(ctx, 1, true)
	if f := firing(); len(f) != 0 {
		t.Fatalf("a blip alerted: %+v", f)
	}

	// the app is gone from Google Play: a critical alert naming the fix
	set("play.google.com", 404)
	h.Project(ctx, 1, true)
	if _, ok := firing()[appKey]; ok {
		t.Fatalf("a store page missing once alerted")
	}
	h.Project(ctx, 1, true) // missing twice in a row
	a, ok := firing()[appKey]
	if !ok || a.Severity != "critical" || a.Source != "links" || !strings.Contains(a.Title, "the Google Play page is broken") ||
		!strings.Contains(a.Summary, "Google Play has no app com.shop.app") || !strings.Contains(a.Summary, "Links › App links") {
		t.Fatalf("play alert: %+v", firing())
	}
	if got := h.read(ctx, 1, "app:"+app); got.State != "fail" || got.FailingSince == "" {
		t.Fatalf("kept: %+v", got)
	}
	set("play.google.com", 200)

	// apple-app-site-association names another app (the domain moved servers)
	aasa = `{"applinks":{"details":[{"appIDs":["ZZZZZ99999.com.shop.old"]}]}}`
	h.Project(ctx, 1, true)
	a = firing()[appKey]
	if !strings.Contains(a.Title, "apple-app-site-association") || !strings.Contains(a.Summary, "lists ZZZZZ99999.com.shop.old but your app is A1B2C3D4E5.com.shop.app") {
		t.Fatalf("aasa alert: %+v", a)
	}

	// fixed: the alert closes on the next check
	aasa = ""
	h.Project(ctx, 1, true)
	if _, open := firing()[appKey]; open {
		t.Fatalf("fixed app still alerting")
	}

	// the destination page is gone: one warning for the project's links, naming the link
	set("shop.example", 404)
	h.Project(ctx, 1, true)
	l, ok := firing()["links.health.links:1"]
	if !ok || l.Severity != "warning" || !strings.Contains(l.Title, "go.shop.example/shoes leads to a broken page") || !strings.Contains(l.Summary, "answers 404") {
		t.Fatalf("link alert: %+v", firing())
	}

	// the API shows the link's answer with its app's
	w, out := e.call("viewer", "GET", "/api/projects/1/links/"+lid+"/health", "")
	if w.Code != 200 || out["state"] != "fail" || out["app"].(map[string]any)["state"] != "ok" || !strings.Contains(w.Body.String(), "page not found") {
		t.Fatalf("health api: %d %s", w.Code, w.Body)
	}
	// "Check now" sees the page is back
	set("shop.example", 200)
	e.s.CheckClient = nil
	api := &API{S: e.s, Health: h}
	mux := http.NewServeMux()
	api.Mount(mux, func(_ string, f http.HandlerFunc) http.HandlerFunc { return f })
	rq := httptest.NewRequest("POST", "/api/projects/1/links/"+lid+"/health", nil)
	rec := httptest.NewRecorder()
	h.S.CheckClient = &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		e.pub.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	mux.ServeHTTP(rec, rq)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"ok"`) {
		t.Fatalf("check now: %d %s", rec.Code, rec.Body)
	}
	if _, open := firing()["links.health.links:1"]; open {
		t.Fatalf("fixed link still alerting")
	}
	// other projects can't see it
	if w, _ := e.call("viewer", "GET", "/api/projects/2/links/"+lid+"/health", ""); w.Code != 404 {
		t.Fatalf("other project: %d", w.Code)
	}
}

// a destination that can't be told this time (timeout, busy) is never an alert, and a dead name is
func TestHealthPages(t *testing.T) {
	h := &Health{S: &Service{}, Client: &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch r.URL.Host {
		case "busy.example":
			w.WriteHeader(503)
		case "robots.example":
			w.WriteHeader(403)
		case "broken.example":
			w.WriteHeader(500)
		case "gone.example":
			w.WriteHeader(410)
		default:
			w.WriteHeader(200)
		}
		return w.Result(), nil
	})}}
	for u, want := range map[string]string{
		"https://busy.example/": "wait", "https://robots.example/": "ok", "https://broken.example/": "fail",
		"https://gone.example/x": "fail", "https://fine.example/": "ok", "myapp://product/42": "ok",
	} {
		if got := h.page(context.Background(), u); got.State != want {
			t.Errorf("%s: %s (%s), want %s", u, got.State, got.Detail, want)
		}
	}
}
