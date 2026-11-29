package capture

import "testing"

func TestChannelAIAssistants(t *testing.T) {
	cases := []struct {
		ref  string
		u    utmValues
		want string
	}{
		{"chatgpt.com", utmValues{}, "AI Assistants"},
		{"", utmValues{source: "chatgpt.com"}, "AI Assistants"},
		{"claude.ai", utmValues{}, "AI Assistants"},
		{"perplexity.ai", utmValues{}, "AI Assistants"},
		{"gemini.google.com", utmValues{}, "AI Assistants"},
		{"copilot.microsoft.com", utmValues{}, "AI Assistants"},
		{"google.com", utmValues{}, "Organic Search"},
		{"news.google.com", utmValues{}, "Organic Search"},
		{"notchatgpt.com", utmValues{}, "Referral"},
		{"chatgpt.com", utmValues{medium: "cpc"}, "Paid Search"},
		{"chatgpt.com", utmValues{medium: "email"}, "Email"},
		{"", utmValues{}, "Direct"},
	}
	for _, c := range cases {
		if got := channel(c.ref, c.u); got != c.want {
			t.Errorf("channel(%q, %+v) = %q, want %q", c.ref, c.u, got, c.want)
		}
	}
}

// payment pages are never a source; an app's in-app browser names the app (revenue PRD 5.3)
func TestPaymentPagesAndInApp(t *testing.T) {
	for _, ref := range []string{"https://checkout.paystack.com/abc123", "https://paystack.com/pay/shoes", "https://checkout.stripe.com/c/pay/cs_1", "https://www.paypal.com/checkoutnow", "https://checkout.flutterwave.com/v3/hosted/pay"} {
		if d := referrerDomain(ref, "shop.example"); d != "" {
			t.Errorf("%s became a source: %q", ref, d)
		}
	}
	if d := referrerDomain("https://news.ycombinator.com/item?id=1", "shop.example"); d != "news.ycombinator.com" {
		t.Errorf("a real referrer was dropped: %q", d)
	}
	for ua, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Instagram 305.0.0.36.111": "instagram.com",
		"Mozilla/5.0 (iPhone) Mobile/15E148 [FBAN/FBIOS;FBAV/440.0]":                                                                             "facebook.com",
		"Mozilla/5.0 (Linux; Android 14) Chrome/120 Mobile Safari/537.36 musical_ly_2023":                                                        "tiktok.com",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15":                                      "",
	} {
		if got := inAppReferrer(ua); got != want {
			t.Errorf("%s → %q, want %q", ua[len(ua)-30:], got, want)
		}
	}
}
