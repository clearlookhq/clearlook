package sharecards

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

/* What may be printed on a public picture. A caption with an email, phone or card number is sent
 * back; a goal, source or page name that could name a person is cut or left out, never shown. */

var (
	emailRe = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+\s*(@|\(at\)|\[at\])\s*[a-z0-9\-]+(\.[a-z0-9\-]+)+`)
	// digits with the separators people put in phone and card numbers; a comma groups thousands, so it ends a run
	runRe  = regexp.MustCompile(`\+?\(?\d[\d\s().\-]{6,}\d`)
	codeRe = regexp.MustCompile(`^[A-Za-z0-9_\-]*\d[A-Za-z0-9_\-]*$`)
)

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

func luhn(d string) bool {
	sum := 0
	for i := 0; i < len(d); i++ {
		v := int(d[len(d)-1-i] - '0')
		if i%2 == 1 {
			if v *= 2; v > 9 {
				v -= 9
			}
		}
		sum += v
	}
	return sum%10 == 0
}

// personal says what private thing a text holds, or ""
func personal(s string) string {
	// full-width and other scripts' digits count as digits
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Nd, r) && r > 127 {
			for z := r; z > r-10; z-- {
				if !unicode.Is(unicode.Nd, z-1) {
					return '0' + (r - z)
				}
			}
		}
		return r
	}, s)
	if emailRe.MatchString(s) {
		return "an email address"
	}
	for _, m := range runRe.FindAllString(s, -1) {
		d := digits(m)
		switch {
		case len(d) >= 13 && len(d) <= 19 && luhn(d):
			return "a card number"
		case len(d) >= 10, strings.HasPrefix(strings.TrimLeft(m, "("), "+"), len(d) >= 8 && d[0] == '0':
			return "a phone number"
		}
	}
	return ""
}

// topPath keeps a page's first folder: /user/john@x.com?ref=1 is /user
func topPath(p string) string {
	if u, err := url.Parse(p); err == nil {
		p = u.Path
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	if first == "" || personal(first) != "" || strings.Contains(first, "@") || len(first) > 12 && codeRe.MatchString(first) {
		return "/"
	}
	return "/" + first
}

// safeName is a goal's or source's name fit for a picture, or "" when it can't be shown
func safeName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if strings.HasPrefix(s, "/") {
		if s = topPath(s); s == "/" {
			return ""
		}
		return s
	}
	if personal(s) != "" || strings.Contains(s, "@") {
		return ""
	}
	if i := strings.IndexAny(s, "/?"); i > 0 && strings.Contains(s[:i], ".") { // a whole address: its site only
		s = s[:i]
	}
	if len(s) > 12 && !strings.Contains(s, " ") && !strings.Contains(s, ".") && len(digits(s)) > 5 { // an id, not a name
		return ""
	}
	if r := []rune(s); len(r) > 40 {
		s = strings.TrimSpace(string(r[:39])) + "…"
	}
	return s
}
