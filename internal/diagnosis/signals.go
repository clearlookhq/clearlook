package diagnosis

import (
	"regexp"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * WHAT A PAGE HAS, in yes or no
 *   One list for every place that asks "is there a price anywhere?":
 *   the pages read now, the ones read on other days (walk.go), and
 *   the sites an owner wants to be compared with (peers.go).
 * ───────────────────────────────────────────────────────── */

var (
	freeRe    = regexp.MustCompile(`(?i)\b(open source|free forever|it['’]?s free|always free|100% free|for free|waitlist|early access)\b`)
	soonRe    = regexp.MustCompile(`(?i)\b(coming soon|waitlist|early access|notify me)\b`)
	installRe = regexp.MustCompile(`(?i)\b(download|install|get the app)\b`)
)

// signals are what this page has for a visitor
func signals(p *Page) []string {
	if p == nil || p.Shape == nil {
		return nil
	}
	s := p.Shape
	acts := func(re *regexp.Regexp) bool {
		for _, a := range s.Acts {
			if re.MatchString(a.Text) {
				return true
			}
		}
		return false
	}
	links := func(re *regexp.Regexp) bool {
		for _, a := range s.Acts {
			if re.MatchString(a.Href) {
				return true
			}
		}
		return false
	}
	says := func(re *regexp.Regexp) bool {
		if re.MatchString(p.Title) || re.MatchString(p.Description) {
			return true
		}
		for _, w := range s.Words {
			if re.MatchString(w.Text) {
				return true
			}
		}
		return false
	}
	// prices, hours and streets have a figure in them: most lines of a page don't, and are passed over
	figures := func(re *regexp.Regexp, or string) bool {
		for _, t := range []string{p.Title, p.Description} {
			if re.MatchString(t) {
				return true
			}
		}
		for _, w := range s.Words {
			if (strings.ContainsAny(w.Text, "0123456789") || or != "" && strings.Contains(strings.ToLower(w.Text), or)) && re.MatchString(w.Text) {
				return true
			}
		}
		return false
	}
	has := func(field string) bool { // named in its structured data
		return p.Local && len(p.LocalMissing) > 0 && !contains(p.LocalMissing, field) && !contains(p.LocalMissing, "structured data")
	}
	var out []string
	add := func(id string, yes bool) {
		if yes {
			out = append(out, id)
		}
	}
	add("contact", s.Email != "" || s.Phone != "" || s.Form || acts(contactRe))
	add("social", len(s.Social) > 0)
	add("price", acts(priceNav) || figures(moneyRe, "") || says(freeRe))
	add("returns", acts(returnsRe) || says(returnsRe))
	add("address", links(mapsRe) || acts(mapsRe) || s.Address || figures(streetRe, "") || has("address"))
	add("hours", figures(hoursRe, "hours") || has("openingHours"))
	add("phone", s.Phone != "")
	add("follow", acts(followRe) || s.Signup || p.Feed)
	add("give", acts(giveRe) || says(giveRe))
	add("vouch", acts(vouchRe) || says(vouchRe))
	add("app", links(storeRe) || acts(installRe) || says(soonRe))
	return out
}

// has says whether any page has it: one read now, or one read on another day
func (v *siteView) has(id string) bool { return v.found[id] || v.before[id] != "" }
