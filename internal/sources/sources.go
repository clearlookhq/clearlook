// Package sources names traffic sources the way people think of them (revenue PRD 5.3, Web
// "Sources"): t.co and x.com are X, l.instagram.com is Instagram, google.de is Google. The same
// rules name revenue rows and the Web page's Sources tab, in Go and as one SQL expression.
package sources

import (
	"regexp"
	"strings"
)

type rule struct {
	Name    string
	Pattern string // RE2, used by Go and DuckDB alike
}

var rules = []rule{
	{"X", `(?i)^(x\.com|t\.co|twitter\.com|mobile\.twitter\.com|tweetdeck\.twitter\.com)$|^(x|twitter|tw)$`},
	{"Instagram", `(?i)(^|\.)instagram\.com$|^(instagram|ig|insta)$`},
	{"Facebook", `(?i)(^|\.)(facebook\.com|fb\.com|fb\.me)$|^(facebook|fb)$`},
	{"WhatsApp", `(?i)(^|\.)(whatsapp\.com|wa\.me)$|^(whatsapp|wa)$`},
	{"Telegram", `(?i)(^|\.)(t\.me|telegram\.org|telegram\.me)$|^(telegram|tg)$`},
	{"TikTok", `(?i)(^|\.)tiktok\.com$|^tiktok$`},
	{"LinkedIn", `(?i)(^|\.)(linkedin\.com|lnkd\.in)$|^linkedin$`},
	{"YouTube", `(?i)(^|\.)(youtube\.com|youtu\.be)$|^(youtube|yt)$`},
	{"Reddit", `(?i)(^|\.)reddit\.com$|^reddit$`},
	{"Hacker News", `(?i)^news\.ycombinator\.com$|^(hn|hackernews)$`},
	{"Snapchat", `(?i)(^|\.)snapchat\.com$|^snapchat$`},
	{"Threads", `(?i)(^|\.)threads\.net$|^threads$`},
	{"Pinterest", `(?i)(^|\.)pinterest\.[a-z.]+$|^pin\.it$|^pinterest$`},
	{"GitHub", `(?i)(^|\.)github\.com$|^github$`},
	{"Notion", `(?i)(^|\.)(notion\.so|notion\.site)$|^notion$`},
	{"Product Hunt", `(?i)(^|\.)producthunt\.com$|^producthunt$`},
	{"Gemini", `(?i)^gemini\.google\.com$|^gemini$`}, // before Google: it is a google.com host
	{"Google", `(?i)(^|\.)google\.[a-z.]+$|^google$`},
	{"Bing", `(?i)(^|\.)bing\.com$|^bing$`},
	{"DuckDuckGo", `(?i)(^|\.)duckduckgo\.com$|^duckduckgo$`},
	{"Yahoo", `(?i)(^|\.)yahoo\.[a-z.]+$|^yahoo$`},
	{"ChatGPT", `(?i)(^|\.)(chatgpt\.com|chat\.openai\.com)$|^chatgpt(\.com)?$`},
	{"Claude", `(?i)^claude\.ai$|^claude$`},
	{"Perplexity", `(?i)(^|\.)perplexity\.ai$|^perplexity$`},
	{"Email", `(?i)^(newsletter|email|e-mail|mailchimp|convertkit|substack|beehiiv)$`},
}

var compiled = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(rules))
	for i, r := range rules {
		out[i] = regexp.MustCompile(r.Pattern)
	}
	return out
}()

// Name: a tag or a referring domain as people say it; anything not known keeps its own words
func Name(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "www.")
	if v == "" {
		return ""
	}
	for i, re := range compiled {
		if re.MatchString(v) {
			return rules[i].Name
		}
	}
	return strings.ToLower(v)
}

// SQL: the same naming as a DuckDB expression over the events table: the utm_source tag first,
// then the referring domain, else Direct
func SQL() string {
	match := func(v string) string {
		var b strings.Builder
		b.WriteString("CASE")
		for _, r := range rules {
			b.WriteString(" WHEN regexp_matches(" + v + ", '" + strings.ReplaceAll(r.Pattern, "'", "''") + "') THEN '" + r.Name + "'")
		}
		b.WriteString(" ELSE lower(" + v + ") END")
		return b.String()
	}
	ref := "regexp_replace(referrer_domain, '^www\\.', '')"
	return "CASE WHEN coalesce(utm_source, '') != '' THEN " + match("utm_source") +
		" WHEN coalesce(referrer_domain, '') != '' THEN " + match(ref) + " ELSE 'Direct' END"
}
