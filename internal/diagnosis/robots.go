package diagnosis

import (
	"strings"
)

/* robots.txt, read as RFC 9309 says: the group that names the crawler (all its groups merged), else
 * the * group; the longest matching rule wins and Allow wins a tie; * matches anything and $ ends
 * the path. A missing file (4xx) allows everything; one that can't be fetched (5xx) allows nothing,
 * which is how Google reads it. */

type rule struct {
	allow   bool
	pattern string
	line    int
	text    string
}

type group struct {
	agents []string
	rules  []rule
}

// Robots is a site's robots.txt
type Robots struct {
	Status   int    // 0 when it could not be fetched at all
	Text     string // at most 500 KB, as Google reads
	Sitemaps []string
	// Cloudflare: the lines Cloudflare's managed robots.txt added (from its own markers)
	cfFrom, cfTo int
	groups       []group
}

const cfBegin, cfEnd = "BEGIN Cloudflare Managed", "END Cloudflare Managed"

func ParseRobots(status int, text string) *Robots {
	if len(text) > 500<<10 {
		text = text[:500<<10]
	}
	r := &Robots{Status: status, Text: text}
	if status < 200 || status >= 300 {
		return r
	}
	// a page instead of a robots.txt (a single-page app answering every path) has no rules
	if t := strings.TrimSpace(strings.ToLower(text)); strings.HasPrefix(t, "<!doctype") || strings.HasPrefix(t, "<html") {
		r.Text = ""
		return r
	}
	var cur *group
	inAgents := false
	for i, raw := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n"), "\r", "\n"), "\n") {
		n := i + 1
		if strings.Contains(raw, cfBegin) {
			r.cfFrom = n
		}
		if strings.Contains(raw, cfEnd) {
			r.cfTo = n
		}
		line, _, _ := strings.Cut(raw, "#")
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if !inAgents {
				r.groups = append(r.groups, group{})
				cur = &r.groups[len(r.groups)-1]
			}
			inAgents = true
			cur.agents = append(cur.agents, strings.ToLower(v))
		case "allow", "disallow":
			inAgents = false
			if cur == nil || v == "" { // an empty Disallow allows everything
				continue
			}
			cur.rules = append(cur.rules, rule{k == "allow", v, n, clip(strings.TrimSpace(raw), 200)})
		case "sitemap":
			if len(r.Sitemaps) < 50 && len(v) <= longest {
				r.Sitemaps = append(r.Sitemaps, v)
			}
		}
	}
	return r
}

// Decision is what robots.txt says about one crawler and path
type Decision struct {
	Allowed    bool
	Line       int    // the rule that decided (0 = none)
	Text       string // that line, as written
	Cloudflare bool   // Cloudflare's managed block added it
	Reason     string // set when there is no file to read: unreachable
}

// Check evaluates a crawler (its product token) against a path with its query
func (r *Robots) Check(agent, path string) Decision {
	if r.Status == 0 || r.Status >= 500 || r.Status == 429 {
		return Decision{Reason: "unreachable"}
	}
	if path == "" {
		path = "/"
	}
	var rules []rule
	pick := func(name string) bool {
		found := false
		for _, g := range r.groups {
			for _, a := range g.agents {
				if a == name {
					rules, found = append(rules, g.rules...), true
					break
				}
			}
		}
		return found
	}
	if !pick(strings.ToLower(agent)) {
		pick("*")
	}
	best := Decision{Allowed: true}
	size := -1
	for _, x := range rules {
		if !matchRobots(x.pattern, path) {
			continue
		}
		if l := len(x.pattern); l > size || (l == size && x.allow && !best.Allowed) {
			size = l
			best = Decision{Allowed: x.allow, Line: x.line, Text: x.text, Cloudflare: r.cfFrom > 0 && x.line > r.cfFrom && (r.cfTo == 0 || x.line < r.cfTo)}
		}
	}
	return best
}

// Refuses says whether the file turns this one crawler away by name. The * group doesn't count: it
// is written for crawlers in general, and people ask for a public check on purpose.
func (r *Robots) Refuses(agent string) bool {
	for _, g := range r.groups {
		for _, a := range g.agents {
			if a == strings.ToLower(agent) {
				return !r.Check(agent, "/").Allowed
			}
		}
	}
	return false
}

// matchRobots matches a rule's path: * is anything, a trailing $ is the end
func matchRobots(pattern, path string) bool {
	end := strings.HasSuffix(pattern, "$")
	parts := strings.Split(strings.TrimSuffix(pattern, "$"), "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, p := range parts[1:] {
		if end && i == len(parts)-2 {
			return strings.HasSuffix(rest, p)
		}
		j := strings.Index(rest, p)
		if j < 0 {
			return false
		}
		rest = rest[j+len(p):]
	}
	return !end || rest == ""
}
