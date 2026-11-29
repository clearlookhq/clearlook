package admin

// Install verification beyond "is the script there" (PRD 34.5.5): what would stop it working.
//
//	csp      the site's Content-Security-Policy does not let our script load, or send
//	consent  a consent manager on the page may hold the script until visitors agree
//	hosts    where this project's page views came from in the last day, so a key copied onto
//	         another site (or a staging copy) is plain to see

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var consentManagers = []struct {
	name string
	re   *regexp.Regexp
}{
	{"Cookiebot", regexp.MustCompile(`(?i)consent\.cookiebot\.com|cookiebot\.com/uc\.js`)},
	{"OneTrust", regexp.MustCompile(`(?i)cdn\.cookielaw\.org|onetrust`)},
	{"Usercentrics", regexp.MustCompile(`(?i)usercentrics\.eu|app\.usercentrics`)},
	{"Didomi", regexp.MustCompile(`(?i)sdk\.privacy-center\.org|didomi`)},
	{"CookieYes", regexp.MustCompile(`(?i)cookieyes\.com`)},
	{"Termly", regexp.MustCompile(`(?i)app\.termly\.io`)},
	{"iubenda", regexp.MustCompile(`(?i)iubenda\.com`)},
	{"Osano", regexp.MustCompile(`(?i)cmp\.osano\.com`)},
	{"Complianz", regexp.MustCompile(`(?i)complianz`)},
	{"Cookie Script", regexp.MustCompile(`(?i)cookie-script\.com`)},
	{"Klaro", regexp.MustCompile(`(?i)klaro(\.min)?\.js`)},
}

func consentManager(html string) string {
	for _, c := range consentManagers {
		if c.re.MatchString(html) {
			return c.name
		}
	}
	return ""
}

var metaCSP = regexp.MustCompile(`(?is)<meta[^>]+http-equiv=["']?content-security-policy["']?[^>]*content=["']([^"']+)["']`)

// cspBlocks says which of our needs ("script", "connect") the page's policy refuses.
func cspBlocks(h http.Header, html, site, ours string) []string {
	var policies []string
	for _, v := range h.Values("Content-Security-Policy") {
		policies = append(policies, v)
	}
	for _, m := range metaCSP.FindAllStringSubmatch(html, 3) {
		policies = append(policies, m[1])
	}
	if len(policies) == 0 {
		return nil
	}
	ou, err := url.Parse(ours)
	if err != nil || ou.Host == "" {
		return nil
	}
	su, _ := url.Parse(site)
	allows := func(sources []string) bool {
		for _, src := range sources {
			src = strings.Trim(strings.ToLower(src), "'\"")
			switch {
			case src == "*", src == ou.Scheme+":", src == "https:" && ou.Scheme == "https":
				return true
			case src == "self" && su != nil && strings.EqualFold(su.Host, ou.Host):
				return true
			}
			s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(src, "https://"), "http://"), "/")
			if i := strings.Index(s, "/"); i >= 0 {
				s = s[:i]
			}
			if s == strings.ToLower(ou.Host) || (strings.HasPrefix(s, "*.") && strings.HasSuffix(strings.ToLower(ou.Host), s[1:])) {
				return true
			}
		}
		return false
	}
	var blocked []string
	for _, need := range []string{"script-src", "connect-src"} {
		for _, p := range policies {
			dirs := map[string][]string{}
			for _, d := range strings.Split(p, ";") {
				f := strings.Fields(strings.TrimSpace(d))
				if len(f) > 0 {
					dirs[strings.ToLower(f[0])] = f[1:]
				}
			}
			src, ok := dirs[need]
			if !ok {
				src, ok = dirs["default-src"]
			}
			if ok && !allows(src) {
				blocked = append(blocked, strings.TrimSuffix(need, "-src"))
				break
			}
		}
	}
	return blocked
}

type hostCount struct {
	Host  string `json:"host"`
	Views int64  `json:"views"`
}

// recentHosts: where this project's page views came from in the last day
func (a *API) recentHosts(ctx context.Context, pid int64) []hostCount {
	ev, ok := a.Events.(interface{ DB() *sql.DB })
	if !ok || ev.DB() == nil {
		return nil
	}
	rows, err := ev.DB().QueryContext(ctx, `SELECT host, count(*) FROM events WHERE project_id = ? AND event = '$pageview' AND timestamp > now() - INTERVAL 1 DAY AND host <> ''
		GROUP BY host ORDER BY 2 DESC LIMIT 5`, pid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []hostCount
	for rows.Next() {
		var h hostCount
		rows.Scan(&h.Host, &h.Views)
		out = append(out, h)
	}
	return out
}
