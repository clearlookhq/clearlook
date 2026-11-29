package export

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// the server's owner saves a Google client from the app; Drive is offered from then on
func TestGoogleSetupByOwner(t *testing.T) {
	en := setup(t)
	en.e.Google.RedirectURL = "https://stats.example.test/oauth/google/callback"
	owner := true
	en.api.Operator = func(*http.Request) bool { return owner }
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		en.mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	if en.e.google().Ready() {
		t.Fatal("no client yet, so Drive should not be ready")
	}
	if w := do("GET", "/api/instance/google", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"redirect_uri":"https://stats.example.test/oauth/google/callback"`) {
		t.Fatalf("setup info: %d %s", w.Code, w.Body)
	}
	if w := do("PUT", "/api/instance/google", `{"client_id":"nope","client_secret":"GOCSPX-abcdefghijklmnopqrstuvwx"}`); w.Code != 400 {
		t.Fatalf("a wrong client ID should be refused, got %d", w.Code)
	}
	if w := do("PUT", "/api/instance/google", `{"client_id":"123-abc.apps.googleusercontent.com","client_secret":"GOCSPX-abcdefghijklmnopqrstuvwx"}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	g := en.e.google()
	if !g.Ready() || g.ClientID != "123-abc.apps.googleusercontent.com" || g.ClientSecret != "GOCSPX-abcdefghijklmnopqrstuvwx" {
		t.Fatalf("saved client not in use: %+v", g)
	}
	owner = false
	if w := do("PUT", "/api/instance/google", `{"client_id":"9-x.apps.googleusercontent.com","client_secret":"GOCSPX-abcdefghijklmnopqrstuvwx"}`); w.Code != 403 {
		t.Fatalf("only the owner may change it, got %d", w.Code)
	}
}
