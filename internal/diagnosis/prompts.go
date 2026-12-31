package diagnosis

import (
	"fmt"
	"strings"
)

/* Fix prompts (DX-9): eight parts, in two styles. Coding agents get file hints and a check they can
 * run; browser builders (Lovable, v0, Bolt, Replit) get short plain words and "publish, then come
 * back". Everything read from the site is quoted, trimmed and named as information. */

func safe(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 32 || r == 127 || (r >= 0x200b && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
	return clip(strings.ReplaceAll(s, "```", "'''"), 400)
}

func (d *diag) prompts(i *Issue) {
	key := i.ID
	if i.Variant != "" {
		key += "_" + i.Variant
	}
	c, p := en.Issues[key], en.Prompt
	v := vars{}
	for k, x := range i.v {
		v[k] = safe(strings.ReplaceAll(strings.ReplaceAll(x, "your homepage", "the homepage"), "Your homepage", "The homepage"))
	}
	if v["bots"] == "" {
		v["bots"] = "it"
	}
	var b strings.Builder
	part := func(title string, lines ...string) {
		b.WriteString("\n## " + title + "\n")
		for _, l := range lines {
			if l != "" {
				b.WriteString(l + "\n")
			}
		}
	}
	intro := fill(p["intro"], v)
	if d.in.Outside {
		intro = fill(p["intro_outside"], v)
	}
	stack := p["unknown_stack"]
	if d.r.PlatformIs != "" {
		stack = d.r.PlatformIs
	}
	var ev []string
	for _, f := range i.Evidence {
		ev = append(ev, "- "+safe(f.Text))
	}
	for n, q := range i.Pages {
		if n == 10 {
			ev = append(ev, fmt.Sprintf("- and %d more pages", len(i.Pages)-10))
			break
		}
		if len(i.Pages) > 1 {
			ev = append(ev, "- Page: "+d.in.Origin+safe(q))
		}
	}
	affected := p["nobody"]
	if i.AffectedText != "" {
		affected = i.AffectedText + "."
	}
	files := c.Files[d.r.Platform]
	if len(files) == 0 {
		files = c.Files["default"]
	}
	where := ""
	if len(files) > 0 {
		where = fillRaw(files[0], v)
	}

	// for coding agents
	b.WriteString(intro + "\n")
	part(p["problem"], safe(i.Title)+". "+safe(i.Text), i.Why)
	part(p["evidence"], ev...)
	part(p["affected"], affected)
	part(p["stack"], stack)
	part(p["files"], where)
	part(p["rules"], "- "+p["rule_small"], pre("- ", fill(c.Keep, v)), "- "+p["rule_quoted"])
	part(p["steps"], fill(c.Do, v))
	check := []string{"```", fill(c.Check, v), "```"}
	if strings.HasPrefix(c.Check, "open ") || c.Check == "" {
		check = []string{fill(c.Check, v)}
	} else {
		// page paths come from visitors' events: nothing in them may reach a shell as anything but a path
		cmd := vars{}
		for k, x := range v {
			cmd[k] = shellSafe(x)
		}
		check[1] = fillRaw(c.Check, cmd)
	}
	part(p["check"], append(check, fill(p["expect"], vars{"expect": fillRaw(c.Expect, v)}))...)
	report := p["report_agent"]
	if d.in.Outside {
		report = p["report_outside"]
	}
	part(p["report"], fill(report, v))
	i.PromptAgent = strings.TrimSpace(b.String())

	// for builders you talk to
	lines := []string{intro, "", "The problem: " + safe(i.Title) + ". " + safe(i.Text), "", "Please do this: " + fill(c.Do, v)}
	if k := fill(c.Keep, v); k != "" {
		lines = append(lines, k)
	}
	lines = append(lines, p["rule_small"], "", p["report_builder"])
	i.PromptBuilder = strings.Join(lines, "\n")
}

// shellSafe keeps only what an address or a crawler's name is made of
func shellSafe(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("/:._~%-", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func pre(a, b string) string {
	if b == "" {
		return ""
	}
	return a + b
}

// fillRaw is fill without the capital letter, for commands
func fillRaw(s string, v vars) string {
	for k, x := range v {
		s = strings.ReplaceAll(s, "{"+k+"}", x)
	}
	return s
}
