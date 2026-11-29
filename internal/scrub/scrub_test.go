package scrub

import (
	"strings"
	"testing"
)

// a made-up Stripe live key, assembled here so no key-shaped string sits in the source (GitHub's
// push protection blocks those, even fake ones)
var fakeStripe = "sk_" + "live_" + "51Hx" + strings.Repeat("x", 20) + "XX"

func TestValue(t *testing.T) {
	cases := map[string]string{
		"token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U failed": "token [jwt] failed",
		"key AKIAIOSFODNN7EXAMPLE leaked":                    "key [aws key] leaked",
		"Authorization: Bearer abc.def.ghijklmnopqrstu":      "Authorization: Bearer [Filtered]",
		"card 4242 4242 4242 4242 declined":                  "card [card] declined",
		"order 1234567890123 shipped":                        "order 1234567890123 shipped", // fails Luhn
		"stripe " + fakeStripe + " here":                     "stripe [api key] here",
		"TypeError: Cannot read properties of undefined (x)": "TypeError: Cannot read properties of undefined (x)",
	}
	for in, want := range cases {
		if got := Value(in); got != want {
			t.Errorf("Value(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Value("-----BEGIN RSA PRIVATE KEY-----\nMIIB\n-----END RSA PRIVATE KEY-----"); got != "[private key]" {
		t.Errorf("private key: %q", got)
	}
}

func TestAny(t *testing.T) {
	v := map[string]any{
		"headers": map[string]any{"Authorization": "Bearer x", "Cookie": "s=1", "Accept": "text/html"},
		"data":    map[string]any{"password": "hunter2", "user": map[string]any{"api_key": "k", "name": "Ada"}},
		"list":    []any{"ok", "4242424242424242"},
	}
	Any(v)
	h := v["headers"].(map[string]any)
	if h["Authorization"] != Filtered || h["Cookie"] != Filtered || h["Accept"] != "text/html" {
		t.Errorf("headers: %v", h)
	}
	d := v["data"].(map[string]any)
	if d["password"] != Filtered || d["user"].(map[string]any)["api_key"] != Filtered || d["user"].(map[string]any)["name"] != "Ada" {
		t.Errorf("data: %v", d)
	}
	if v["list"].([]any)[1] != "[card]" {
		t.Errorf("list: %v", v["list"])
	}
}

func TestURL(t *testing.T) {
	cases := map[string]string{
		"https://shop.example/checkout?token=abc&utm_source=x":       "https://shop.example/checkout?utm_source=x",
		"https://app.example/users/ada@example.com/settings":         "https://app.example/users/%5Bemail%5D/settings",
		"https://app.example/reset/3f9c1a8e7b2d4f60a9c3e1b7d5f20a8c": "https://app.example/reset/%5Btoken%5D",
		"https://shop.example/products/blue-running-shoes-size-ten":  "https://shop.example/products/blue-running-shoes-size-ten",
		"/pricing": "/pricing",
	}
	for in, want := range cases {
		if got := URL(in); got != want && strings.ReplaceAll(got, "%5B", "[") != strings.ReplaceAll(strings.ReplaceAll(want, "%5B", "["), "%5D", "]") {
			t.Errorf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSecretKey(t *testing.T) {
	for _, k := range []string{"password", "Authorization", "x-api-key", "apiKey", "access_token", "Cookie", "user_password", "cardNumber", "client_secret", "csrf_token"} {
		if !SecretKey(k) {
			t.Errorf("%s should be secret", k)
		}
	}
	for _, k := range []string{"author", "dashboard_card", "passenger_count", "tokenizer_version", "session_count", "plan", "email"} {
		if SecretKey(k) {
			t.Errorf("%s should not be secret", k)
		}
	}
}
