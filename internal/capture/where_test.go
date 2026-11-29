package capture

import (
	"net/http/httptest"
	"testing"

	"github.com/clearlookhq/clearlook/internal/clientip"
	"github.com/clearlookhq/clearlook/internal/geo"
)

// A forged header from an untrusted address must not move a visitor to another country; through a
// trusted proxy, the real visitor's address is used.
func TestWhereIgnoresForgedHeaders(t *testing.T) {
	g := geo.Default()
	if g == nil {
		t.Skip("no country database in this build")
	}
	h := &Handler{Geo: g, GeoHeader: "CF-IPCountry"}
	us, de := "8.8.8.8", "85.214.132.117"
	if g.Country(us) == g.Country(de) {
		t.Skip("database gives the same country for both test addresses")
	}

	clientip.Trust("")
	r := httptest.NewRequest("POST", "/v1/b", nil)
	r.RemoteAddr = us + ":5000"
	r.Header.Set("X-Forwarded-For", de)
	r.Header.Set("X-Real-IP", de)
	r.Header.Set("CF-Connecting-IP", de)
	r.Header.Set("CF-IPCountry", "KP")
	if ip, cc := h.where(r); ip != us || cc != g.Country(us) {
		t.Fatalf("forged headers moved the visitor: %s %s", ip, cc)
	}

	clientip.Trust("127.0.0.1")
	defer clientip.Trust("")
	r = httptest.NewRequest("POST", "/v1/b", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", de)
	if ip, cc := h.where(r); ip != de || cc != g.Country(de) {
		t.Fatalf("behind a trusted proxy: %s %s", ip, cc)
	}
}
