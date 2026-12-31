package diagnosis

import (
	"net/url"
	"regexp"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * FOUR SMALLER KINDS OF SITE
 *   event       a date, a place and a way in
 *   prelaunch   one page that says it isn't open yet
 *   linkhub     one page whose links all go elsewhere
 *   personal    a person, with nothing for hire. Only ever a guess:
 *               it is too close to a portfolio to be sure
 * ───────────────────────────────────────────────────────── */

var (
	hubHost   = regexp.MustCompile(`(?i)(^|\.)(linktr\.ee|bio\.link|beacons\.ai|lnk\.bio|bento\.me|solo\.to|campsite\.bio|taplink\.cc|linkin\.bio|allmylinks\.com|about\.me)$`)
	eventWord = regexp.MustCompile(`(?i)\b(conference|festival|summit|hackathon|meetup|marathon|expo|symposium|retreat|convention|fair|gala|un-?conference|wedding)\b`)
	eventDate = regexp.MustCompile(`(?i)\b(\d{1,2}(st|nd|rd|th)?( ?(-|–|to|&|and) ?\d{1,2}(st|nd|rd|th)?)? (of )?(jan|feb|mar|apr|may|june?|july?|aug|sept?|oct|nov|dec)[a-z]*|(jan|feb|mar|apr|may|june?|july?|aug|sept?|oct|nov|dec)[a-z]* \d{1,2}(st|nd|rd|th)?( ?(-|–|to|&|and) ?\d{1,2})?)\b`)
	eventAct  = regexp.MustCompile(`(?i)^\W*((get|buy|book) (your |a |my )?(tickets?|pass(es)?|seat)|tickets?|register( now| today| here)?|rsvp|schedule|agenda|speakers|line-?up|program(me)?|venue)\W*$`)
	soonWord  = regexp.MustCompile(`(?i)\b(coming (very )?soon|launching (soon|in|this|next)|opening soon|join (the|our) wait(ing)? ?list|be the first to (know|hear)|notify me|get notified|early access|something (new|big|great) is coming|we['’]re (almost|nearly) (ready|there))\b`)
)

func (v *siteView) newer(host, top string, score map[string]int, add func(string, int, string, bool), ld func(...string) bool, nav func(*regexp.Regexp) bool, is map[string]bool) {
	s, text := v.home.Page.Shape, v.homeText()
	words := v.home.Page.Words
	small := v.opened <= 2 && len(v.paths) <= 4

	// a page of links: short, alone, and nearly everything on it leads away
	out, all := map[string]bool{}, 0
	for _, a := range s.Acts {
		u, err := url.Parse(a.Href)
		if err != nil || a.Href == "" || a.Text == "" {
			continue
		}
		all++
		if u.Host != "" && !sameSite(u.Host, host) {
			out[u.Host+u.Path] = true
		}
	}
	hub := small && words < 220 && len(out) >= 5 && len(out)*10 >= all*8
	add("linkhub", 6, "It lives on a service for link pages", hubHost.MatchString(host))
	add("linkhub", 4, "Nearly every link leads to another site", hub || hubHost.MatchString(host) && len(out) >= 3)
	add("linkhub", 2, "It is one short page", hub && !is["work"])

	// opening soon: says so at the top, and there is little else yet
	soon := soonWord.MatchString(top) || words < 120 && soonWord.MatchString(text)
	pre := soon && small && words < 250 && !is["sells"]
	add("prelaunch", 5, "It says it is coming soon", pre)
	add("prelaunch", 3, "It is one page, with a way to hear more", pre && (s.Signup || s.Form || s.Email != ""))
	add("prelaunch", 2, "There is nothing else on it yet", pre && words < 100)

	// an event: what it is, when, and how to get in
	called := eventWord.MatchString(v.home.Page.Title) || eventWord.MatchString(top)
	acts := 0
	seen := map[string]bool{}
	for _, a := range s.Acts {
		if t := strings.ToLower(strings.TrimSpace(a.Text)); eventAct.MatchString(t) && !seen[t] {
			seen[t] = true
			acts++
		}
	}
	marked := false
	for t := range v.ld {
		marked = marked || eventRe.MatchString(t) && t != "EventVenue" && t != "EventReservation"
	}
	dated := eventDate.MatchString(top)
	add("event", 3, "It calls itself an event", called)
	add("event", 3, "It is marked up as an event", marked && len(v.home.Page.Starts) <= 3)
	add("event", 3, "It opens with a date", dated && (called || acts >= 2))
	add("event", 3, "It has tickets, a schedule or speakers", acts >= 2)
	add("event", -4, "", is["we"] || is["sells"] && !called || nav(giveRe) && !dated)

	self := is["i"] && named(v.home.Page, host) && !is["work"] && !is["maker"]
	add("personal", score["portfolio"]+1, "It is about one person, and shows no work", self && !is["blog"] && !is["we"] && score["portfolio"] > 4)
}
