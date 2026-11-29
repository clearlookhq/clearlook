// Package scrub takes secrets out of what visitors' browsers and servers send, before anything is
// stored (security PRD 3.3 and 3.4, B6). It runs on the server, so it also covers senders that
// skip our SDK, such as any Sentry SDK.
//
//	keys    values under keys that name a secret (password, token, api_key, authorization,
//	        cookie, session, card, cvv…) become [Filtered], however deep they sit
//	values  strings that look like a secret are masked wherever they appear: JWTs, AWS keys,
//	        private key blocks, bearer tokens, well-known API key formats, and card numbers
//	        that pass the Luhn check
//	URLs    secret query parameters are dropped, and emails or long tokens in the path are
//	        replaced, so /reset/3f9c…e1 or /users/ada@example.com never land in a report
package scrub

import (
	"net/url"
	"regexp"
	"strings"
)

// Filtered replaces a value whose key names a secret.
const Filtered = "[Filtered]"

// words that name a secret when they are a whole word of the key (so "author" or "dashboard_card"
// are left alone), and run-together names that do the same
var secretWords = map[string]bool{"password": true, "passwd": true, "pwd": true, "pass": true, "passphrase": true, "secret": true,
	"token": true, "auth": true, "authorization": true, "cookie": true, "cookies": true, "csrf": true, "xsrf": true, "cvv": true,
	"cvc": true, "ssn": true, "otp": true, "pin": true, "credentials": true, "sessionid": true, "apikey": true, "privatekey": true}
var secretJoined = []string{"api_key", "apikey", "private_key", "privatekey", "card_number", "cardnumber", "credit_card", "creditcard",
	"access_token", "refresh_token", "session_key", "sessionkey", "set_cookie", "client_secret"}

var wordSplit = regexp.MustCompile(`[^a-z0-9]+`)
var camel = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// SecretKey says whether a field name names a secret.
func SecretKey(k string) bool {
	low := strings.ToLower(camel.ReplaceAllString(k, "${1}_${2}"))
	for _, w := range wordSplit.Split(low, -1) {
		if secretWords[w] {
			return true
		}
	}
	flat := strings.ReplaceAll(strings.ToLower(k), "-", "_")
	for _, j := range secretJoined {
		if strings.Contains(flat, j) {
			return true
		}
	}
	return false
}

var patterns = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), "[private key]"},
	{regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), "[jwt]"},
	{regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`), "[aws key]"},
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{12,}`), "Bearer [Filtered]"},
	{regexp.MustCompile(`\b(sk|rk)_(live|test)_[A-Za-z0-9]{16,}\b`), "[api key]"},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`), "[api key]"},
	{regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}\b`), "[api key]"},
	{regexp.MustCompile(`\b(pat|svc)_[A-Za-z0-9_]{20,}\b`), "[api key]"},
}

var cardish = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)

// Value masks secrets inside a string.
func Value(s string) string {
	if s == "" {
		return s
	}
	for _, p := range patterns {
		if p.re.MatchString(s) {
			s = p.re.ReplaceAllString(s, p.with)
		}
	}
	return cardish.ReplaceAllStringFunc(s, func(m string) string {
		if luhn(m) {
			return "[card]"
		}
		return m
	})
}

func luhn(s string) bool {
	var digits []int
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
		if (len(digits)-1-i)%2 == 1 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// Any scrubs a decoded JSON value in place and returns it: maps by key and value, lists item by
// item, strings by Value.
func Any(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if SecretKey(k) {
				if x != nil && x != "" {
					t[k] = Filtered
				}
				continue
			}
			t[k] = Any(x)
		}
		return t
	case []any:
		for i := range t {
			t[i] = Any(t[i])
		}
		return t
	case string:
		return Value(t)
	default:
		return v
	}
}

// Strings scrubs a string map in place.
func Strings(m map[string]string) {
	for k, v := range m {
		if SecretKey(k) {
			m[k] = Filtered
		} else {
			m[k] = Value(v)
		}
	}
}

var secretParams = map[string]bool{"token": true, "access_token": true, "refresh_token": true, "id_token": true, "auth": true,
	"password": true, "pass": true, "pwd": true, "email": true, "code": true, "state": true, "session": true, "sessionid": true,
	"key": true, "api_key": true, "apikey": true, "secret": true, "client_secret": true, "jwt": true, "otp": true, "sig": true, "signature": true}

var emailish = regexp.MustCompile(`(?i)^[^/@\s]+@[^/@\s]+\.[a-z]{2,}$`)
var tokenish = regexp.MustCompile(`^[A-Za-z0-9_-]{24,}$`)

// URL drops secret query parameters and replaces emails and long tokens in the path. It leaves
// anything that does not parse as a URL to Value.
func URL(href string) string {
	u, err := url.Parse(href)
	if err != nil || (u.Scheme == "" && u.Host == "" && !strings.HasPrefix(href, "/")) {
		return Value(href)
	}
	changed := false
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if secretParams[strings.ToLower(k)] || SecretKey(k) {
				q.Del(k)
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
	}
	if u.Path != "" {
		parts := strings.Split(u.Path, "/")
		for i, p := range parts {
			switch {
			case emailish.MatchString(p):
				parts[i], changed = "[email]", true
			case tokenish.MatchString(p) && hasDigit(p) && hasLetter(p):
				parts[i], changed = "[token]", true
			}
		}
		if changed {
			u.Path = strings.Join(parts, "/")
			u.RawPath = ""
		}
	}
	if !changed {
		return href
	}
	return u.String()
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }
func hasLetter(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }) >= 0
}
