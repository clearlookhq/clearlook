package mfa

import (
	"encoding/base32"
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1, truncated to 6 digits
func TestRFC6238(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		got, _ := code(secret, uint64(at/30))
		if got != want {
			t.Errorf("t=%d: %s, want %s", at, got, want)
		}
		if _, ok := Check(secret, want, time.Unix(at+20, 0)); !ok {
			t.Errorf("t=%d: drift of 20s refused", at)
		}
	}
	if _, ok := Check(secret, "000000", time.Unix(59, 0)); ok {
		t.Error("wrong code accepted")
	}
}
