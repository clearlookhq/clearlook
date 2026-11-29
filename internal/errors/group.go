package errors

import (
	"crypto/md5"
	"encoding/hex"
	"path"
	"regexp"
	"strings"
)

// Grouping (PRD 14.5), algorithm version 1. Precedence: client fingerprint, then in-app frames, then
// all frames, then type plus parameterised message. Line and column numbers never take part, and
// minified function names are never used, so a redeploy does not split issues.

const AlgoVersion = 1

type Hash struct {
	Value string // 32 hex
	Kind  string // custom | in_app | system | message
}

var (
	hashedName = regexp.MustCompile(`[.-][0-9a-f]{6,}(\.)`) // app.3f9a1c.js → app.js
	numberRe   = regexp.MustCompile(`\b\d+(\.\d+)?\b`)
	uuidRe     = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	hexRe      = regexp.MustCompile(`(?i)\b(0x)?[0-9a-f]{9,}\b`)
	emailRe    = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	urlRe      = regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^\s'"<>]+`)
	ipRe       = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)
	isoRe      = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?`)
	quotedRe   = regexp.MustCompile(`'[^']{1,200}'|"[^"]{1,200}"`)
	lambdaRe   = regexp.MustCompile(`\$\$?\d+|lambda\$\d+|<lambda_\d+>|\{closure#\d+\}`)
	minified   = regexp.MustCompile(`^[a-zA-Z$_]{1,2}$`)
)

// Parameterise replaces the parts of a message that vary between occurrences with typed
// placeholders, so one payment bug with different amounts is one issue.
func Parameterise(s string) string {
	s = isoRe.ReplaceAllString(s, "<date>")
	s = urlRe.ReplaceAllString(s, "<url>")
	s = emailRe.ReplaceAllString(s, "<email>")
	s = uuidRe.ReplaceAllString(s, "<uuid>")
	s = ipRe.ReplaceAllString(s, "<ip>")
	s = hexRe.ReplaceAllString(s, "<hex>")
	s = quotedRe.ReplaceAllString(s, "<quoted>")
	s = numberRe.ReplaceAllString(s, "<n>")
	return s
}

// dropped frames: runtime internals, extensions, our own SDK, dependencies
func dropped(f Frame) bool {
	p := strings.ToLower(f.AbsPath + " " + f.File + " " + f.Module)
	return strings.Contains(p, "node:internal") || strings.Contains(p, "internal/process") ||
		strings.Contains(p, "chrome-extension://") || strings.Contains(p, "moz-extension://") || strings.Contains(p, "safari-extension://") ||
		strings.Contains(p, "@sentry/") || strings.Contains(p, "@platform/") || strings.Contains(p, "<anonymous>")
}

func frameKey(f Frame) string {
	file := f.Module
	if file == "" {
		file = f.File
		if file == "" {
			file = f.AbsPath
		}
		file = strings.ToLower(path.Base(strings.SplitN(strings.SplitN(file, "?", 2)[0], "#", 2)[0]))
		file = hashedName.ReplaceAllString(file, "$1")
	}
	fn := lambdaRe.ReplaceAllString(f.Function, "<lambda>")
	if minified.MatchString(fn) {
		fn = "" // minified names change on every build
	}
	ctx := strings.TrimSpace(f.Context)
	if len(ctx) > 200 {
		ctx = ""
	}
	return file + "|" + fn + "|" + ctx
}

func digest(parts ...string) string {
	h := md5.Sum([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

// inApp reports whether the SDK marked frames, and if so which are the app's own.
func inApp(f Frame) bool {
	if f.InApp {
		return true
	}
	p := f.AbsPath + f.File
	return p != "" && !strings.Contains(p, "node_modules") && !strings.Contains(p, "site-packages") && !strings.Contains(p, "/vendor/") && !dropped(f)
}

// Hashes computes an event's hash set, strongest first.
func Hashes(e Event) []Hash {
	var out []Hash
	if len(e.Fingerprint) > 0 {
		parts := make([]string, 0, len(e.Fingerprint))
		def := ""
		for _, p := range e.Fingerprint {
			if p == "{{ default }}" || p == "{{default}}" {
				if def == "" {
					if h := defaultHashes(e); len(h) > 0 {
						def = h[0].Value
					}
				}
				p = def
			}
			parts = append(parts, p)
		}
		out = append(out, Hash{digest(append([]string{"custom"}, parts...)...), "custom"})
		return out
	}
	return defaultHashes(e)
}

func defaultHashes(e Event) []Hash {
	var appParts, sysParts []string
	for _, ex := range e.Exceptions {
		appParts = append(appParts, "type:"+ex.Type)
		sysParts = append(sysParts, "type:"+ex.Type)
		for _, f := range ex.Frames {
			if dropped(f) {
				continue
			}
			k := frameKey(f)
			sysParts = append(sysParts, k)
			if inApp(f) {
				appParts = append(appParts, k)
			}
		}
	}
	var out []Hash
	hasApp := len(appParts) > len(e.Exceptions)
	hasSys := len(sysParts) > len(e.Exceptions)
	if hasApp {
		out = append(out, Hash{digest(append([]string{"in_app"}, appParts...)...), "in_app"})
	}
	if hasSys {
		out = append(out, Hash{digest(append([]string{"system"}, sysParts...)...), "system"})
	}
	if !hasApp && !hasSys {
		typ := ""
		msg := e.Message
		if n := len(e.Exceptions); n > 0 {
			typ = e.Exceptions[n-1].Type
			if e.Exceptions[n-1].Value != "" {
				msg = e.Exceptions[n-1].Value
			}
		}
		out = append(out, Hash{digest("message", typ, Parameterise(msg)), "message"})
	}
	return out
}

// Title is "Type: message" for the outermost exception, or the message.
func Title(e Event) (title, typ, msg string) {
	if n := len(e.Exceptions); n > 0 {
		x := e.Exceptions[n-1]
		typ, msg = x.Type, x.Value
	}
	if msg == "" {
		msg = e.Message
	}
	if typ == "" {
		typ = "Error"
		if len(e.Exceptions) == 0 {
			typ = "Message"
		}
	}
	title = typ
	if msg != "" {
		title += ": " + strings.SplitN(msg, "\n", 2)[0]
	}
	return trim(title, 300), typ, msg
}

// Culprit is the top in-app frame: where in the app it broke.
func Culprit(e Event) string {
	if e.Transaction != "" {
		return e.Transaction
	}
	for i := len(e.Exceptions) - 1; i >= 0; i-- {
		fs := e.Exceptions[i].Frames
		for j := len(fs) - 1; j >= 0; j-- {
			f := fs[j]
			if inApp(f) {
				where := first(f.Module, f.File)
				if where == "" && f.AbsPath != "" {
					// only a URL: name the file, without host or query
					where = path.Base(strings.SplitN(f.AbsPath, "?", 2)[0])
				}
				if f.Function != "" {
					return trim(where+" in "+f.Function, 300)
				}
				return trim(where, 300)
			}
		}
	}
	return ""
}
