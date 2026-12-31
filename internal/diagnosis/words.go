package diagnosis

import (
	_ "embed"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

//go:embed copy.en.yaml
var copyYAML []byte

type vars map[string]string

type verdictCopy struct {
	Title, Text, Found, Clear, Channel, Plain string
	ChannelConverted                          string `yaml:"channel_converted"`
}

type issueCopy struct {
	Title, Text, Why, Do, Keep, Check, Expect, Wait, Same string
	Steps, Files                                          map[string]strs
}

// strs reads one string or a list of them
type strs []string

func (s *strs) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*s = strs{n.Value}
		return nil
	}
	var v []string
	err := n.Decode(&v)
	*s = v
	return err
}

type words struct {
	Verdicts map[string]verdictCopy
	Stages   map[string]struct{ Title, Question string }
	Outside  map[string]string
	Tracker  map[string]struct{ Title, Todo, Wait, Done string }
	Coverage map[string]string
	Issues   map[string]issueCopy
	Kinds    map[string]kindCopy
	Prompt   map[string]string
}

var en = mustWords(copyYAML)

func mustWords(b []byte) *words {
	w := &words{}
	if err := yaml.Unmarshal(b, w); err != nil {
		panic(err)
	}
	for id, c := range w.Issues {
		if c.Same == "" {
			continue
		}
		s := w.Issues[c.Same]
		s.Title, s.Text, s.Same = c.Title, c.Text, ""
		if c.Why != "" {
			s.Why = c.Why
		}
		w.Issues[id] = s
	}
	return w
}

// fill puts the facts into a sentence and starts it with a capital letter
func fill(s string, v vars) string {
	if strings.Contains(s, "{") {
		args := make([]string, 0, len(v)*2)
		for k, x := range v {
			args = append(args, "{"+k+"}", x)
		}
		s = strings.NewReplacer(args...).Replace(s)
	}
	return capital(strings.TrimSpace(s))
}

func capital(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsLower(r) || strings.HasPrefix(s, "http") && strings.Contains(strings.SplitN(s, " ", 2)[0], "://") {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// plain words for what Google says about a page (R4.3)
func coverage(state string) string {
	best, out := 0, state
	for k, v := range en.Coverage {
		if strings.HasPrefix(strings.ToLower(state), strings.ToLower(k)) && len(k) > best {
			best, out = len(k), v
		}
	}
	return out
}

func pageName(p string) string {
	if p == "/" {
		return "your homepage"
	}
	return clip(p, 60)
}

// pagesText: "your homepage", "/menu", "/menu and 3 more pages"
func pagesText(paths []string) string {
	switch len(paths) {
	case 0:
		return "your site"
	case 1:
		return pageName(paths[0])
	case 2:
		return pageName(paths[0]) + " and " + pageName(paths[1])
	}
	return fmt.Sprintf("%s and %d more pages", pageName(paths[0]), len(paths)-1)
}

// verbs that follow {pages} or {names}, for one and for many
func agree(v vars, n int) vars {
	one := map[string]string{"carry": "carries", "tell": "tells", "arrive": "arrives", "are": "is", "them": "it", "they": "it", "show": "shows", "download": "downloads", "ask": "asks", "have": "has", "answer": "answers", "get": "gets", "is": "is"}
	for many, single := range one {
		if n == 1 {
			v[many] = single
		} else if many == "is" {
			v[many] = "is"
		} else {
			v[many] = many
		}
	}
	return v
}

func list(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		if s[i-1] != '-' {
			s = s[:i] + "," + s[i:]
		}
	}
	return s
}

func length(d time.Duration) string {
	m := int(d.Round(time.Minute).Minutes())
	plural := func(n int, w string) string {
		if n == 1 {
			return "1 " + w
		}
		return fmt.Sprintf("%d %ss", n, w)
	}
	switch {
	case m < 1:
		return "under a minute"
	case m < 60:
		return plural(m, "minute")
	case m < 48*60:
		if m%60 == 0 || m > 600 {
			return plural((m+30)/60, "hour")
		}
		return plural(m/60, "hour") + " " + plural(m%60, "minute")
	}
	return plural((m+720)/1440, "day")
}

func megabytes(n int64) string {
	if n < 1e6 {
		return fmt.Sprintf("%d KB", n/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

func percent(x float64) string { return fmt.Sprintf("%.0f%%", x*100) }
