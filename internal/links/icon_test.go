package links

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func pngOf(w, h int) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{30, 90, 200, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.String()
}

// the owner's icon: checked, drawn again as our own PNG, shown on the pages people see
func TestAppIcon(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "")
	p := "/api/projects/1/link-apps/" + app + "/icon"

	if w, _ := e.call("editor", "PUT", p, pngOf(300, 200)); w.Code != 403 {
		t.Fatalf("an editor changed the icon: %d", w.Code)
	}
	for _, c := range []struct{ body, want string }{
		{"<svg onload=alert(1)>", "not a picture"},
		{pngOf(20, 20), "too small"},
		{"", "No picture"},
	} {
		w, out := e.call("admin", "PUT", p, c.body)
		if w.Code != 400 || !strings.Contains(out["message"].(string), c.want) || strings.ContainsAny(out["message"].(string), "—–") {
			t.Errorf("%q: %d %v", c.want, w.Code, out)
		}
	}
	w, out := e.call("admin", "PUT", p, pngOf(300, 200))
	if w.Code != 200 || !strings.Contains(out["icon"].(string), "/icon?v=") {
		t.Fatalf("upload: %d %v", w.Code, out)
	}
	// what's served is a square PNG we drew, at our size
	w, _ = e.call("viewer", "GET", p, "")
	img, err := png.Decode(w.Body)
	if w.Code != 200 || err != nil || img.Bounds().Dx() != iconSize || img.Bounds().Dy() != iconSize {
		t.Fatalf("served icon: %d %v", w.Code, err)
	}
	// the tap page shows it, and the link domain serves it
	page := e.visit("go.shop.example", "/shoes").Body.String()
	if !strings.Contains(page, `<img class="icon" src="/_pl/icon/`+app+`?v=`) {
		t.Fatalf("page has no icon: %s", page)
	}
	if w := e.visit("go.shop.example", "/_pl/icon/"+app); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("public icon: %d %v", w.Code, w.Header())
	}
	// taken away: the first letter again
	if w, out := e.call("admin", "DELETE", p, ""); w.Code != 200 || out["icon"] != "" {
		t.Fatalf("delete: %d %v", w.Code, out)
	}
	if page := e.visit("go.shop.example", "/shoes").Body.String(); strings.Contains(page, `<img class="icon"`) || !strings.Contains(page, `<span class="icon" aria-hidden="true">S</span>`) {
		t.Fatal("the icon stayed after it was removed")
	}
	if w := e.visit("go.shop.example", "/_pl/icon/"+app); w.Code != 404 {
		t.Fatalf("removed icon still served: %d", w.Code)
	}
}
