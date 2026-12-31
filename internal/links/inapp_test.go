package links

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// DL-25: each in-app browser gets what works inside it
func TestInAppBrowserRules(t *testing.T) {
	const (
		instaIOS = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Instagram 300.0.0.0 (iPhone14,2; iOS 17_0)"
		tiktokA  = "Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/130.0 Mobile Safari/537.36 musical_ly_2023 BytedanceWebview/d8a21c6"
		fbA      = "Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/130.0 Mobile Safari/537.36 [FB_IAB/FB4A;FBAV/450.0.0.0;]"
		fbIOS    = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 [FBAN/FBIOS;FBAV/450.0;FBBV/1]"
		lineA    = "Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/130.0 Mobile Safari/537.36 Line/14.0.0"
		threads  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Barcelona 289.0.0.77 Instagram 300.0"
	)
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "")
	e.drain()
	inApp := func(want string) {
		t.Helper()
		evs := e.drain()
		if len(evs) == 0 || evs[0].Properties["$link_in_app"] != want {
			t.Fatalf("want $link_in_app %q, got %+v", want, evs)
		}
	}

	// Instagram on Android blocks intent://: no Open button, the way to Chrome first, then Play
	w := e.visit("go.shop.example", "/shoes", "User-Agent", insta)
	body := w.Body.String()
	if w.Code != 200 || strings.Contains(body, "intent://") || !strings.Contains(body, "Tap ⋮ at the top right, then Open in Chrome.") ||
		!strings.Contains(body, `<span class="item">Open in Chrome</span>`) || !strings.Contains(body, `href="?cl_to=store"`) {
		t.Fatalf("instagram android: %d %s", w.Code, body)
	}
	inApp("instagram")
	// TikTok on Android: the same
	body = e.visit("go.shop.example", "/shoes", "User-Agent", tiktokA).Body.String()
	if strings.Contains(body, "intent://") || !strings.Contains(body, "then Open in browser.") {
		t.Fatalf("tiktok android: %s", body)
	}
	inApp("tiktok")
	// Facebook on Android follows intent://, with the way to the browser if it doesn't open
	body = e.visit("go.shop.example", "/shoes", "User-Agent", fbA).Body.String()
	if !strings.Contains(body, `href="intent://go.shop.example/shoes#Intent`) || !strings.Contains(body, "Didn't open? Tap ⋮ at the top right, then Open in external browser.") {
		t.Fatalf("facebook android: %s", body)
	}
	inApp("facebook")
	// LINE: Open goes to the phone's own browser with openExternalBrowser=1
	body = e.visit("go.shop.example", "/shoes?utm_x=1", "User-Agent", lineA).Body.String()
	if !strings.Contains(body, `href="https://go.shop.example/shoes?openExternalBrowser=1&amp;utm_x=1"`) || strings.Contains(body, "intent://") {
		t.Fatalf("line: %s", body)
	}
	inApp("line")

	// Instagram on iPhone: the App Store button is watched; after 2 s with no navigation the page says what to do
	body = e.visit("go.shop.example", "/shoes", "User-Agent", instaIOS).Body.String()
	if !strings.Contains(body, `id="store"`) || !strings.Contains(body, `id="stuck" hidden`) || !strings.Contains(body, "The App Store didn't open inside Instagram") ||
		!strings.Contains(body, "Tap ··· at the top right, then Open in external browser.") || !strings.Contains(body, "setTimeout") || !strings.Contains(body, "2000") {
		t.Fatalf("instagram ios: %s", body)
	}
	inApp("instagram")
	// Facebook on iPhone: the menu is at the bottom, the picture's menu opens upwards
	body = e.visit("go.shop.example", "/shoes", "User-Agent", fbIOS).Body.String()
	if !strings.Contains(body, "Tap ··· at the bottom right") || !strings.Contains(body, `class="pic bottom"`) {
		t.Fatalf("facebook ios: %s", body)
	}
	inApp("facebook")
	// Threads says Instagram too: it's Threads
	e.visit("go.shop.example", "/shoes", "User-Agent", threads)
	inApp("threads")

	// Safari: no in-app page, no watch, nothing in-app recorded
	body = e.visit("go.shop.example", "/shoes", "User-Agent", iphone).Body.String()
	if strings.Contains(body, `id="stuck"`) || strings.Contains(body, "external browser") {
		t.Fatalf("safari: %s", body)
	}
	if evs := e.drain(); evs[0].Properties["$link_in_app"] != nil {
		t.Fatalf("safari counted in-app: %+v", evs[0].Properties)
	}
	// Gmail on Android: Custom Tabs follow intent://, so the normal path, counted as Gmail
	w = e.visit("go.shop.example", "/shoes", "User-Agent", android, "Referer", "android-app://com.google.android.gm/")
	if w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "intent://") {
		t.Fatalf("gmail: %d %s", w.Code, w.Header().Get("Location"))
	}
	inApp("gmail")
	// the store button from Instagram is counted as Instagram's too
	if w := e.visit("go.shop.example", "/shoes?cl_to=store", "User-Agent", insta); w.Code != 302 {
		t.Fatalf("store: %d", w.Code)
	} else if u, _ := url.Parse(w.Header().Get("Location")); u.Host != "play.google.com" {
		t.Fatalf("store: %s", u)
	}
	inApp("instagram")
}

// DL-25: the device matrix from the test link's taps and opens
func TestDeviceMatrix(t *testing.T) {
	m := 60 * 1000
	ev := func(open bool, plat, src string, at int) tapEv {
		n := inAppName(src)
		if n == "" {
			_, n = browserSource(map[string]string{"safari": "Mobile Safari", "chrome": "Mobile Chrome"}[src])
		}
		return tapEv{open: open, plat: plat, src: src, nme: n, at: int64(at)}
	}
	got := matchTaps([]tapEv{
		ev(false, "ios", "instagram", 0),       // tapped in Instagram: stuck on the page
		ev(false, "ios", "instagram", 1*m),     // again, then Safari opened it
		ev(true, "ios", "", 2*m),               // opened: the latest tap's
		ev(true, "ios", "", 10*m),              // Universal Link caught it with no page at all
		ev(false, "android", "chrome", 11*m),   // Chrome: intent opened the app
		ev(true, "android", "", 11*m+5000),     //
		ev(false, "android", "tiktok", 12*m),   // TikTok: never opened
		ev(true, "android", "", 20*m),          // too late for the TikTok tap: straight from a tap
		ev(false, "other", "safari", 21*m),     // a desktop: not a phone row
		ev(false, "android", "facebook", 22*m), //
		ev(true, "android", "", 22*m+3000),     //
	})
	want := []matrixRow{
		{"ios", "instagram", "Instagram", 2, 1, 50},
		{"ios", "direct", "Straight from the tap", 1, 1, 100},
		{"android", "chrome", "Chrome", 1, 1, 100},
		{"android", "tiktok", "TikTok", 1, 0, 0},
		{"android", "direct", "Straight from the tap", 1, 1, 100},
		{"android", "facebook", "Facebook", 1, 1, 100},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("matrix:\n got %+v\nwant %+v", got, want)
	}
	if r := matchTaps(nil); len(r) != 0 {
		t.Fatalf("empty: %+v", r)
	}
}
