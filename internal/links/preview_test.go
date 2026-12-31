package links

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// DL-37 A4: previews are copied from the page, each part names its tag, nothing else gets in
func TestPreviewDraft(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/og":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<html><head><title>Ignored title</title>
<meta property="og:title" content="Black Friday: 40% off boots">
<meta property="og:description" content="Every boot in the shop, this weekend only &amp; while stock lasts.">
<meta property="og:image" content="/img/bf.jpg"><meta name="theme-color" content="#E4572E"><meta property="og:site_name" content="Tandem">
<script>var t = "Free money for everyone"</script></head><body><h1>Boots</h1></body></html>`))
		case "/plain":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head><title>Product 42 | Tandem</title></head><body>
<img src="/pixel.gif" width="1" height="1"><h1>The Trail Runner</h1>
<p>Hi</p><p>A light shoe for long days on rough ground, with a grippy sole and a soft heel.</p>
<img src="https://cdn.example/shoe.jpg" width="800"></body></html>`))
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	e := appSetup(t)
	e.a.PreviewClient = srv.Client()

	w, out := e.call("editor", "POST", "/api/projects/1/links/preview-draft", `{"url":"`+srv.URL+`/og"}`)
	if w.Code != 200 || out["title"] != "Black Friday: 40% off boots" || out["description"] != "Every boot in the shop, this weekend only & while stock lasts." ||
		out["image"] != srv.URL+"/img/bf.jpg" || out["color"] != "#e4572e" || out["site_name"] != "Tandem" {
		t.Fatalf("og: %d %v", w.Code, out)
	}
	from := out["from"].(map[string]any)
	if from["title"] != "og:title" || from["image"] != "og:image" || from["color"] != "theme-color" {
		t.Fatalf("from: %v", from)
	}

	_, out = e.call("editor", "POST", "/api/projects/1/links/preview-draft", `{"url":"`+srv.URL+`/plain"}`)
	if out["title"] != "Product 42 | Tandem" || !strings.HasPrefix(out["description"].(string), "A light shoe") || out["image"] != "https://cdn.example/shoe.jpg" || out["color"] != nil {
		t.Fatalf("plain: %v", out)
	}
	if f := out["from"].(map[string]any); f["description"] != "first paragraph" || f["image"] != "first picture" {
		t.Fatalf("plain from: %v", f)
	}

	for path, says := range map[string]string{"/gone": "Not Found", "/json": "not a web page"} {
		w, out := e.call("editor", "POST", "/api/projects/1/links/preview-draft", `{"url":"`+srv.URL+path+`"}`)
		if w.Code != 422 || out["code"] != "no_preview" || !strings.Contains(out["message"].(string), says) || !strings.Contains(out["message"].(string), "yourself") {
			t.Errorf("%s: %d %v", path, w.Code, out)
		}
	}
	if w, _ := e.call("viewer", "POST", "/api/projects/1/links/preview-draft", `{"url":"`+srv.URL+`/og"}`); w.Code != 403 {
		t.Errorf("viewer: %d", w.Code)
	}
}

// the guard: a draft with words the page doesn't have is refused (a script's text doesn't count)
func TestPreviewOnlyPageWords(t *testing.T) {
	u, _ := url.Parse("https://shop.example/p")
	p := parsePage(u, `<title>Boots</title><script>var x="Free money"</script><p>Warm boots for winter walks in the snow and rain.</p><img src="/a.jpg" width="600">`)
	for _, d := range []PreviewDraft{
		{Title: "Free money"},
		{Title: "Boots", Description: "The best boots in the world"},
		{Title: "Boots", Image: "https://evil.example/x.jpg"},
	} {
		if p.onPage(d) == nil {
			t.Errorf("let through: %+v", d)
		}
	}
	d := p.draft()
	if err := p.onPage(d); err != nil || d.Image != "https://shop.example/a.jpg" {
		t.Fatalf("own draft: %v %+v", err, d)
	}
	long := strings.Repeat("word ", 100)
	if c := clipWords(long, 120); !strings.HasSuffix(c, "…") || len([]rune(c)) > 121 || p.onPage(PreviewDraft{Description: c}) == nil {
		t.Fatalf("clip: %q", c)
	}
}
