package mobile

import (
	"bufio"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
)

/* ProGuard / R8 mapping files (mobile PRD F2): Android release builds rename classes and methods;
 * the mapping.txt from the build turns a crash's a.b.c(SourceFile:3) back into
 * com.shop.Checkout.pay(Checkout.kt:42). R8 also folds small methods into their callers: one
 * renamed line can stand for several original frames, innermost first, and all are kept.
 *
 *   com.shop.Checkout -> a.b:
 *   # {"id":"sourceFile","fileName":"Checkout.kt"}
 *       1:4:void pay(int):40:43 -> c          a range, mapped to original lines
 *       5:5:void log():12:12 -> c             another original method behind the same name
 *       void plain() -> d                     no lines */

type member struct {
	start, end         int // renamed lines; 0, 0 = no line info
	origStart, origEnd int
	name               string // original method name
	class              string // original class, when the method was inlined from another class
	obf                string
}

type class struct {
	name    string
	file    string
	members map[string][]member // by renamed method name, in file order
}

// Mapping is a parsed mapping file: renamed class name → its class.
type Mapping map[string]*class

func ParseMapping(r io.Reader) (Mapping, error) {
	m := Mapping{}
	var cur *class
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Text()
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "#") {
			if cur != nil && strings.Contains(t, `"sourceFile"`) {
				var meta struct {
					ID   string `json:"id"`
					File string `json:"fileName"`
				}
				if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(t, "#"))), &meta) == nil && meta.ID == "sourceFile" {
					cur.file = meta.File
				}
			}
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			// a class line: original -> renamed:
			i := strings.Index(t, " -> ")
			if i < 0 || !strings.HasSuffix(t, ":") {
				cur = nil
				continue
			}
			cur = &class{name: t[:i], members: map[string][]member{}}
			m[strings.TrimSuffix(t[i+4:], ":")] = cur
			continue
		}
		if cur == nil {
			continue
		}
		i := strings.LastIndex(t, " -> ")
		if i < 0 {
			continue
		}
		left, obf := t[:i], t[i+4:]
		if !strings.Contains(left, "(") {
			continue // a field
		}
		var mb member
		mb.obf = obf
		// leading "a:b:" renamed lines
		if p := strings.SplitN(left, ":", 3); len(p) == 3 && isNum(p[0]) && isNum(p[1]) {
			mb.start, _ = strconv.Atoi(p[0])
			mb.end, _ = strconv.Atoi(p[1])
			left = p[2]
		}
		// trailing ":x:y" or ":x" original lines
		if j := strings.LastIndex(left, ")"); j >= 0 && j+1 < len(left) && left[j+1] == ':' {
			tail := strings.Split(left[j+2:], ":")
			mb.origStart, _ = strconv.Atoi(tail[0])
			mb.origEnd = mb.origStart
			if len(tail) > 1 {
				mb.origEnd, _ = strconv.Atoi(tail[1])
			}
			left = left[:j+1]
		}
		// "returnType name(args)": the name may carry its original class (inlined from elsewhere)
		sig := left
		if k := strings.Index(sig, " "); k >= 0 {
			sig = sig[k+1:]
		}
		if k := strings.Index(sig, "("); k >= 0 {
			sig = sig[:k]
		}
		if k := strings.LastIndex(sig, "."); k >= 0 {
			mb.class, mb.name = sig[:k], sig[k+1:]
		} else {
			mb.name = sig
		}
		cur.members[obf] = append(cur.members[obf], mb)
	}
	return m, sc.Err()
}

func isNum(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil && s != ""
}

// Retrace turns one renamed frame into its original frames (several when R8 inlined), innermost
// first. ok is false when the class isn't in the mapping (a library kept as is, or a missing map).
func (m Mapping) Retrace(f errtrack.Frame) (out []errtrack.Frame, ok bool) {
	c := m[f.Module]
	if c == nil {
		return []errtrack.Frame{f}, false
	}
	base := f
	base.Module = c.name
	if c.file != "" {
		base.File = c.file
	} else if f.File == "SourceFile" || f.File == "" {
		base.File = simpleFile(c.name)
	}
	cands := c.members[f.Function]
	if len(cands) == 0 {
		return []errtrack.Frame{base}, true
	}
	// the members whose renamed range holds the line; without a line, those with no range, else all
	var hit []member
	for _, mb := range cands {
		if f.Line > 0 && mb.start > 0 && f.Line >= mb.start && f.Line <= mb.end {
			hit = append(hit, mb)
		}
	}
	if len(hit) == 0 {
		for _, mb := range cands {
			if mb.start == 0 {
				hit = append(hit, mb)
			}
		}
	}
	if len(hit) == 0 {
		hit = cands[:1]
	}
	for _, mb := range hit {
		x := base
		x.Function = mb.name
		if mb.class != "" {
			x.Module = mb.class
			x.File = simpleFile(mb.class)
		}
		switch {
		case mb.origStart > 0 && mb.start > 0 && mb.origEnd-mb.origStart == mb.end-mb.start:
			x.Line = mb.origStart + (f.Line - mb.start)
		case mb.origStart > 0:
			x.Line = mb.origStart
		}
		x.Mapped = true
		x.Generated = f.Module + "." + f.Function + ":" + strconv.Itoa(f.Line)
		out = append(out, x)
	}
	return out, true
}

func simpleFile(cls string) string {
	if i := strings.LastIndex(cls, "."); i >= 0 {
		cls = cls[i+1:]
	}
	if i := strings.Index(cls, "$"); i >= 0 {
		cls = cls[:i]
	}
	return cls + ".java"
}

// RetraceEvent rewrites every frame of an Android crash in place.
func (m Mapping) RetraceEvent(e *errtrack.Event) {
	for i := range e.Exceptions {
		var frames []errtrack.Frame
		for _, f := range e.Exceptions[i].Frames {
			got, _ := m.Retrace(f)
			frames = append(frames, got...)
		}
		e.Exceptions[i].Frames = frames
		if c := m[e.Exceptions[i].Type]; c != nil {
			e.Exceptions[i].Type = c.name // a renamed exception class
		}
	}
}
