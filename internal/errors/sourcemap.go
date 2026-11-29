package errors

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
)

// A parsed source map (ECMA-426, version 3): for each generated line, its mapping segments sorted
// by generated column. Index maps ("sections") are flattened on parse.

type segment struct {
	genCol int
	src    int // -1 when the segment maps to nothing
	line   int // 0-based original line
	col    int
	name   int // -1 when unnamed
}

type SourceMap struct {
	Sources []string
	Content []string // sourcesContent, "" when absent
	Names   []string
	lines   [][]segment
}

type rawMap struct {
	Version        int       `json:"version"`
	Sources        []string  `json:"sources"`
	SourceRoot     string    `json:"sourceRoot"`
	SourcesContent []*string `json:"sourcesContent"`
	Names          []string  `json:"names"`
	Mappings       string    `json:"mappings"`
	DebugID        string    `json:"debugId"`
	DebugIDOld     string    `json:"debug_id"`
	Sections       []struct {
		Offset struct{ Line, Column int } `json:"offset"`
		Map    *rawMap                    `json:"map"`
	} `json:"sections"`
}

// DebugIDOf reads the map's own Debug ID, if it carries one.
func DebugIDOf(b []byte) string {
	var r struct {
		DebugID    string `json:"debugId"`
		DebugIDOld string `json:"debug_id"`
	}
	json.Unmarshal(b, &r)
	return strings.ToLower(first(r.DebugID, r.DebugIDOld))
}

// ParseSourceMap reads a v3 map.
func ParseSourceMap(b []byte) (*SourceMap, error) {
	var r rawMap
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, errors.New("the source map is not JSON")
	}
	sm := &SourceMap{}
	if len(r.Sections) > 0 {
		for _, sec := range r.Sections {
			if sec.Map == nil {
				continue
			}
			if err := sm.add(sec.Map, sec.Offset.Line, sec.Offset.Column); err != nil {
				return nil, err
			}
		}
		return sm, nil
	}
	if r.Version != 3 {
		return nil, errors.New("only version 3 source maps are read")
	}
	return sm, sm.add(&r, 0, 0)
}

func (sm *SourceMap) add(r *rawMap, lineOff, colOff int) error {
	srcBase, nameBase := len(sm.Sources), len(sm.Names)
	for i, s := range r.Sources {
		if r.SourceRoot != "" && !strings.Contains(s, "://") && !strings.HasPrefix(s, "/") {
			s = strings.TrimSuffix(r.SourceRoot, "/") + "/" + s
		}
		sm.Sources = append(sm.Sources, s)
		c := ""
		if i < len(r.SourcesContent) && r.SourcesContent[i] != nil {
			c = *r.SourcesContent[i]
		}
		sm.Content = append(sm.Content, c)
	}
	sm.Names = append(sm.Names, r.Names...)
	var src, line, col, name int
	genLine := lineOff
	for _, l := range strings.Split(r.Mappings, ";") {
		for len(sm.lines) <= genLine {
			sm.lines = append(sm.lines, nil)
		}
		genCol := 0
		if genLine == lineOff {
			genCol = colOff
		}
		for _, seg := range strings.Split(l, ",") {
			if seg == "" {
				continue
			}
			v, err := vlq(seg)
			if err != nil {
				return err
			}
			genCol += v[0]
			s := segment{genCol: genCol, src: -1, name: -1}
			if len(v) >= 4 {
				src += v[1]
				line += v[2]
				col += v[3]
				s.src, s.line, s.col = src+srcBase, line, col
				if len(v) >= 5 {
					name += v[4]
					s.name = name + nameBase
				}
			}
			sm.lines[genLine] = append(sm.lines[genLine], s)
		}
		sort.Slice(sm.lines[genLine], func(a, b int) bool { return sm.lines[genLine][a].genCol < sm.lines[genLine][b].genCol })
		genLine++
	}
	return nil
}

const b64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

var b64idx = func() (t [128]int8) {
	for i := range t {
		t[i] = -1
	}
	for i, c := range b64 {
		t[c] = int8(i)
	}
	return
}()

func vlq(s string) ([]int, error) {
	var out []int
	val, shift := 0, 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 128 || b64idx[c] < 0 {
			return nil, errors.New("the mappings are not valid base64 VLQ")
		}
		d := int(b64idx[c])
		val += (d & 31) << shift
		if d&32 != 0 {
			shift += 5
			continue
		}
		if val&1 == 1 {
			out = append(out, -(val >> 1))
		} else {
			out = append(out, val>>1)
		}
		val, shift = 0, 0
	}
	return out, nil
}

// Original is where a generated position (1-based line, 1-based column, as SDKs report) came from.
type Original struct {
	Source  string
	Line    int // 1-based
	Column  int // 1-based
	Name    string
	Pre     []string
	Context string
	Post    []string
}

func (sm *SourceMap) Lookup(line, col int) (Original, bool) {
	l := line - 1
	if l < 0 || l >= len(sm.lines) {
		return Original{}, false
	}
	segs := sm.lines[l]
	c := col - 1
	i := sort.Search(len(segs), func(i int) bool { return segs[i].genCol > c }) - 1
	if i < 0 || segs[i].src < 0 {
		return Original{}, false
	}
	s := segs[i]
	o := Original{Source: sm.Sources[s.src], Line: s.line + 1, Column: s.col + 1}
	if s.name >= 0 && s.name < len(sm.Names) {
		o.Name = sm.Names[s.name]
	}
	if content := sm.Content[s.src]; content != "" {
		ls := strings.Split(content, "\n")
		// a map names the token at a position, not the function around it; read the source instead
		if fn, ok := enclosing(ls, s.line); ok {
			o.Name = fn
		} else {
			o.Name = ""
		}
		if s.line < len(ls) {
			o.Context = trimLine(ls[s.line])
			for k := max(0, s.line-5); k < s.line; k++ {
				o.Pre = append(o.Pre, trimLine(ls[k]))
			}
			for k := s.line + 1; k < min(len(ls), s.line+6); k++ {
				o.Post = append(o.Post, trimLine(ls[k]))
			}
		}
	}
	return o, true
}

func trimLine(s string) string {
	s = strings.TrimRight(s, "\r")
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

var (
	fnDecl   = regexp.MustCompile(`\bfunction\s*\*?\s*([A-Za-z_$][\w$]*)\s*\(`)
	fnAssign = regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*[:=]\s*(async\s+)?(function\b|\([^)]*\)\s*=>|[A-Za-z_$][\w$]*\s*=>)`)
	fnMethod = regexp.MustCompile(`^\s*(static\s+|async\s+|get\s+|set\s+)*([A-Za-z_$][\w$]*)\s*\([^)]*\)\s*\{`)
	keywords = map[string]bool{"if": true, "for": true, "while": true, "switch": true, "catch": true, "with": true, "function": true, "return": true}
)

// enclosing walks back from a line through the braces and returns the nearest enclosing function's
// name. Blocks that are not functions (if, try, loops) are stepped out of; top-level code has none.
func enclosing(lines []string, line int) (string, bool) {
	depth := 0
	for i := line; i >= 0 && line-i < 400; i-- {
		l := lines[i]
		if i == line {
			continue
		}
		for k := len(l) - 1; k >= 0; k-- {
			switch l[k] {
			case '}':
				depth++
			case '{':
				depth--
			}
		}
		if depth < 0 {
			if m := fnDecl.FindStringSubmatch(l); m != nil {
				return m[1], true
			}
			if m := fnAssign.FindStringSubmatch(l); m != nil {
				return m[1], true
			}
			if m := fnMethod.FindStringSubmatch(l); m != nil && !keywords[m[2]] {
				return m[2], true
			}
			depth = 0 // a plain block: keep walking out
		}
	}
	return "", false
}
