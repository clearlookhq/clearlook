package mfa

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Time-based one-time codes (RFC 6238): 6 digits, 30 seconds, SHA-1, as every authenticator app reads.

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret is 20 random bytes in base32, the form apps take.
func NewSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return b32.EncodeToString(b)
}

func code(secret string, counter uint64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000), nil
}

// Check accepts the code for now, or for the 30 seconds either side (clocks drift). It returns the
// step that matched, so the same code can't be used twice.
func Check(secret, typed string, at time.Time) (uint64, bool) {
	typed = strings.ReplaceAll(strings.TrimSpace(typed), " ", "")
	if len(typed) != 6 {
		return 0, false
	}
	step := uint64(at.Unix() / 30)
	for _, s := range []uint64{step, step - 1, step + 1} {
		if c, err := code(secret, s); err == nil && hmac.Equal([]byte(c), []byte(typed)) {
			return s, true
		}
	}
	return 0, false
}

// URI is what the QR code holds.
func URI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}
