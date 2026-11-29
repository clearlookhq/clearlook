package revenue

import (
	"regexp"
	"strings"
)

/* Named sources (revenue PRD 5.3): referrers and utm_source values grouped the way people think of
 * them, so a revenue row reads "X", not "t.co". Anything not named keeps its own domain or tag.
 * A touch with no referrer and no tag is Unknown (never "Direct" on the revenue page: it is
 * usually WhatsApp, a DM or a friend). */

var named = []struct {
	name string
	re   *regexp.Regexp
}{
	{"X", regexp.MustCompile(`(?i)^(x\.com|t\.co|twitter\.com|mobile\.twitter\.com|tweetdeck\.twitter\.com)$|^(x|twitter|tw)$`)},
	{"Instagram", regexp.MustCompile(`(?i)(^|\.)instagram\.com$|^(instagram|ig|insta)$`)},
	{"Facebook", regexp.MustCompile(`(?i)(^|\.)(facebook\.com|fb\.com|fb\.me)$|^(facebook|fb)$`)},
	{"WhatsApp", regexp.MustCompile(`(?i)(^|\.)(whatsapp\.com|wa\.me)$|^(whatsapp|wa)$`)},
	{"Telegram", regexp.MustCompile(`(?i)(^|\.)(t\.me|telegram\.org|telegram\.me)$|^(telegram|tg)$`)},
	{"TikTok", regexp.MustCompile(`(?i)(^|\.)tiktok\.com$|^tiktok$`)},
	{"LinkedIn", regexp.MustCompile(`(?i)(^|\.)(linkedin\.com|lnkd\.in)$|^linkedin$`)},
	{"YouTube", regexp.MustCompile(`(?i)(^|\.)(youtube\.com|youtu\.be)$|^(youtube|yt)$`)},
	{"Reddit", regexp.MustCompile(`(?i)(^|\.)reddit\.com$|^reddit$`)},
	{"Hacker News", regexp.MustCompile(`(?i)^news\.ycombinator\.com$|^(hn|hackernews)$`)},
	{"Snapchat", regexp.MustCompile(`(?i)(^|\.)snapchat\.com$|^snapchat$`)},
	{"Threads", regexp.MustCompile(`(?i)(^|\.)threads\.net$|^threads$`)},
	{"Google", regexp.MustCompile(`(?i)(^|\.)google\.[a-z.]+$|^google$`)},
	{"Bing", regexp.MustCompile(`(?i)(^|\.)bing\.com$|^bing$`)},
	{"ChatGPT", regexp.MustCompile(`(?i)(^|\.)(chatgpt\.com|chat\.openai\.com)$|^chatgpt(\.com)?$`)},
	{"Claude", regexp.MustCompile(`(?i)^claude\.ai$|^claude$`)},
	{"Perplexity", regexp.MustCompile(`(?i)(^|\.)perplexity\.ai$|^perplexity$`)},
	{"Email", regexp.MustCompile(`(?i)^(newsletter|email|e-mail|mailchimp|convertkit|substack)$`)},
}

// Unknown is a sale with no source
const Unknown = "Unknown"

// SourceName is the named source of a touch: the utm_source tag first (the seller chose it), then
// the referrer, then Unknown
func SourceName(t Touch) string {
	for _, v := range []string{strings.TrimSpace(t.Source), strings.TrimPrefix(strings.TrimSpace(t.Referrer), "www.")} {
		if v == "" {
			continue
		}
		for _, n := range named {
			if n.re.MatchString(v) {
				return n.name
			}
		}
		return strings.ToLower(v)
	}
	return Unknown
}
