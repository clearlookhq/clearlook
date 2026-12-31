package capture

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

/* ── sources and channels (PRD 9.6) ── */

var (
	searchRe = regexp.MustCompile(`(?i)(^|\.)(google|bing|duckduckgo|yahoo|yandex|baidu|ecosia|brave|startpage|qwant|kagi)\.`)
	socialRe = regexp.MustCompile(`(?i)(^|\.)(facebook|fb|instagram|twitter|x|t\.co|linkedin|lnkd|reddit|youtube|tiktok|pinterest|threads|mastodon|bsky|news\.ycombinator|ycombinator)\.|^t\.co$|^x\.com$|^news\.ycombinator\.com$`)
	// AI assistants that send people on (PRD 9.6, row 9): by referrer, or the utm_source they add
	aiRe    = regexp.MustCompile(`(?i)(^|\.)(chatgpt\.com|chat\.openai\.com|openai\.com|claude\.ai|perplexity\.ai|gemini\.google\.com|bard\.google\.com|copilot\.microsoft\.com|copilot\.com|you\.com|phind\.com|poe\.com|meta\.ai|chat\.deepseek\.com|deepseek\.com|grok\.com|chat\.mistral\.ai|kimi\.com)\.$`)
	emailRe = regexp.MustCompile(`(?i)(^|\.)(mail\.google|outlook\.live|mail\.yahoo|mail\.proton)\.`)
	paidMed = regexp.MustCompile(`^(cpc|ppc|paid_?search|sem)$`)
	paidSoc = regexp.MustCompile(`^(paid_?social|social_?paid)$`)
	mailMed = regexp.MustCompile(`^(e-?mail|newsletter)$`)
	dispMed = regexp.MustCompile(`^(display|banner|cpm)$`)
	socMed  = regexp.MustCompile(`^(social|social-network|sm)$`)
)

// payment pages are never a source: a buyer coming back from checkout keeps the visit's own
// source instead of crediting the payment provider (revenue PRD 5.3)
var payPageRe = regexp.MustCompile(`(?i)(^|\.)(paystack\.com|paystack\.co|paystack\.shop|stripe\.com|paypal\.com|flutterwave\.com|lemonsqueezy\.com|paddle\.com|polar\.sh|razorpay\.com|squadco\.com|monnify\.com|opay\.ng|selar\.co|selar\.com)$`)

// inAppReferrer: an app's in-app browser often sends no referrer; its user agent still names it
// InAppReferrer names the app whose in-app browser sent this user agent (instagram.com…), or "".
func InAppReferrer(ua string) string { return inAppReferrer(ua) }

func inAppReferrer(ua string) string {
	switch {
	case strings.Contains(ua, "Instagram"):
		return "instagram.com"
	case strings.Contains(ua, "FBAN") || strings.Contains(ua, "FBAV") || strings.Contains(ua, "FB_IAB"):
		return "facebook.com"
	case strings.Contains(ua, "LinkedInApp"):
		return "linkedin.com"
	case strings.Contains(ua, "musical_ly") || strings.Contains(ua, "BytedanceWebview") || strings.Contains(ua, "TikTok"):
		return "tiktok.com"
	case strings.Contains(ua, "Twitter for") || strings.Contains(ua, "TwitterAndroid"):
		return "x.com"
	case strings.Contains(ua, "Snapchat"):
		return "snapchat.com"
	}
	return ""
}

type utmValues struct{ source, medium, campaign, click string }

func readUTM(raw string) utmValues {
	u, err := url.Parse(raw)
	if err != nil || raw == "" {
		return utmValues{}
	}
	q := u.Query()
	v := utmValues{source: q.Get("utm_source"), medium: q.Get("utm_medium"), campaign: q.Get("utm_campaign")}
	if q.Has("gclid") || q.Has("msclkid") {
		v.click = "paid_search"
	} else if q.Has("fbclid") {
		v.click = "social"
	}
	return v
}

func referrerDomain(ref, host string) string {
	u, err := url.Parse(ref)
	if err != nil || ref == "" {
		return ""
	}
	d := strings.TrimPrefix(u.Hostname(), "www.")
	if d == "" || d == strings.TrimPrefix(host, "www.") || payPageRe.MatchString(d) {
		return ""
	}
	return d
}

func channel(ref string, u utmValues) string {
	med, src := strings.ToLower(u.medium), strings.ToLower(u.source)
	switch {
	case u.click == "paid_search" || paidMed.MatchString(med):
		if socialRe.MatchString(src + ".") {
			return "Paid Social"
		}
		return "Paid Search"
	case paidSoc.MatchString(med):
		return "Paid Social"
	case mailMed.MatchString(med) || src == "newsletter" || emailRe.MatchString(ref+"."):
		return "Email"
	case dispMed.MatchString(med):
		return "Display"
	case strings.HasPrefix(med, "affiliate"):
		return "Affiliates"
	case aiRe.MatchString(ref+".") || aiRe.MatchString(src+"."):
		return "AI Assistants"
	case socMed.MatchString(med) || socialRe.MatchString(ref+".") || socialRe.MatchString(src+"."):
		return "Organic Social"
	case searchRe.MatchString(ref + "."):
		return "Organic Search"
	case ref != "" || src != "":
		return "Referral"
	}
	return "Direct"
}

func rootDomain(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(u.Hostname(), "www.")
	parts := strings.Split(h, ".")
	last := parts[len(parts)-1]
	if len(parts) > 2 && strings.Trim(last, "0123456789") != "" {
		return strings.Join(parts[len(parts)-2:], ".")
	}
	return h
}

/* ── consent-free visitor id (PRD 9.5) ──────────────────────
 * HMAC-SHA256 with a daily salt over project, root domain, IP and User-Agent, cut to 16 bytes.
 * The salt rotates at 00:00 UTC and is deleted the day after, so ids cannot be joined across days
 * and the IP is never stored (PR-02). */

type Salts struct {
	db *sql.DB
	mu sync.Mutex
	at string
	v  []byte
}

func NewSalts(db *sql.DB) *Salts { return &Salts{db: db} }

func (s *Salts) get(ctx context.Context, day string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at == day {
		return s.v, nil
	}
	fresh := make([]byte, 32)
	rand.Read(fresh)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO visitor_salts (day, salt) VALUES (?, ?) ON CONFLICT (day) DO NOTHING`, day, fresh); err != nil {
		return nil, err
	}
	var v []byte
	if err := s.db.QueryRowContext(ctx, `SELECT salt FROM visitor_salts WHERE day = ?`, day).Scan(&v); err != nil {
		return nil, err
	}
	// yesterday's salt may still be needed for late events; anything older goes
	cut := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	s.db.ExecContext(ctx, `DELETE FROM visitor_salts WHERE day < ?`, cut)
	s.at, s.v = day, v
	return v, nil
}

// VisitorHash is the consent-free device id for one visitor on one day.
func (s *Salts) VisitorHash(ctx context.Context, projectID int64, pageURL, ip, agent string, at time.Time) (string, error) {
	salt, err := s.get(ctx, at.UTC().Format("2006-01-02"))
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, salt)
	fmt.Fprintf(m, "%d|%s|%s|%s", projectID, rootDomain(pageURL), ip, agent)
	return hex.EncodeToString(m.Sum(nil)[:16]), nil
}

// Source reads a page's address and referrer into the source columns exactly as live capture does,
// so imported history lands in the same channels (importers use it).
func Source(pageURL, referrer string, pageview bool) (refDomain, ch, utmSource, utmMedium, utmCampaign string) {
	host := ""
	if u, err := url.Parse(pageURL); err == nil {
		host = u.Hostname()
	}
	refDomain = referrerDomain(referrer, host)
	u := readUTM(pageURL)
	if pageview {
		ch = channel(refDomain, u)
	}
	return refDomain, ch, u.source, u.medium, u.campaign
}
