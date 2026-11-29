// Package scripts serves the tracking script, every version that ever shipped (security PRD 3.1).
//
//	/s/<version>/w.js         the entry file sites load: 1-hour cache, so a fix or the off switch
//	                          reaches every visitor within the hour; pin it with integrity= to be
//	                          safe from any change at all
//	/s/<version>/r.js         files the entry loads with a hash: cached for a year
//	/s/<version>/integrity.json  the hashes, for "Copy with integrity check"
//	/s/latest/w.js            the newest version's entry file: 1-hour cache, can't be pinned (it
//	                          changes); it loads its own versioned r.js with a hash
//
// published/published.json lists every shipped file's hash and published/<version>/ holds the files.
// Check refuses to start the server if any listed file is missing or differs, so a tag handed out
// once can never quietly stop working. Versions stay for at least 12 months after a newer one
// ships (docs/script-versions.md).
package scripts

import (
	"crypto/sha512"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

//go:embed published
var files embed.FS

// Manifest is version → file → "sha384-…".
type Manifest map[string]map[string]string

// Load reads the manifest.
func Load() (Manifest, error) {
	b, err := files.ReadFile("published/published.json")
	if err != nil {
		return nil, err
	}
	var m Manifest
	return m, json.Unmarshal(b, &m)
}

// Versions lists the shipped versions, oldest first.
func (m Manifest) Versions() []string {
	vs := make([]string, 0, len(m))
	for v := range m {
		vs = append(vs, v)
	}
	sort.Slice(vs, func(i, j int) bool { return Less(vs[i], vs[j]) })
	return vs
}

// Latest is the newest shipped version.
func (m Manifest) Latest() string {
	vs := m.Versions()
	if len(vs) == 0 {
		return ""
	}
	return vs[len(vs)-1]
}

// Less compares dotted versions number by number (0.10.0 is newer than 0.9.0).
func Less(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// File reads one shipped file.
func File(version, name string) ([]byte, error) {
	if strings.ContainsAny(version, "/\\") || strings.ContainsAny(name, "/\\") || strings.HasPrefix(version, ".") {
		return nil, fs.ErrNotExist
	}
	return files.ReadFile("published/" + version + "/" + name)
}

// Check says what is wrong with the archive, or nil: every listed file present with its hash.
func Check() error {
	sri := SRI
	m, err := Load()
	if err != nil {
		return fmt.Errorf("the script archive has no readable published.json: %w", err)
	}
	if len(m) == 0 {
		return fmt.Errorf("the script archive lists no versions")
	}
	var bad []string
	for v, list := range m {
		for name, want := range list {
			b, err := File(v, name)
			switch {
			case err != nil:
				bad = append(bad, v+"/"+name+" is missing")
			case sri(b) != want:
				bad = append(bad, v+"/"+name+" differs from what shipped")
			}
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("script archive: %s. Sites that use these would stop collecting", strings.Join(bad, "; "))
	}
	return nil
}

// Handler serves /s/…. off, when it returns true, serves an empty script instead (the incident
// switch, for every version and for latest).
func Handler(m Manifest, off func(*http.Request) bool) http.Handler {
	latest := m.Latest()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/s/")
		version, name, ok := strings.Cut(rest, "/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		isLatest := version == "latest"
		if isLatest {
			if name != "w.js" && name != "integrity.json" {
				http.NotFound(w, r)
				return
			}
			version = latest
		} else if _, shipped := m[version]; !shipped {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cross-Origin-Resource-Policy", "cross-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		if name == "integrity.json" {
			out := map[string]string{"version": version}
			for k, v := range m[version] {
				out[k] = v
			}
			b, _ := json.Marshal(out)
			h.Set("Content-Type", "application/json")
			if isLatest {
				h.Set("Cache-Control", "public, max-age=3600")
			} else {
				h.Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			w.Write(b)
			return
		}
		if _, listed := m[version][name]; !listed {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		if off != nil && off(r) {
			h.Set("Cache-Control", "no-store")
			w.Write([]byte("/* Clearlook is paused on this site for a moment. Nothing is collected. */\n"))
			return
		}
		b, err := File(version, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if name == "w.js" {
			h.Set("Cache-Control", "public, max-age=3600")
		} else {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		h.Set("ETag", `"`+m[version][name]+`"`)
		w.Write(b)
	})
}

// SRI is a file's integrity value, as browsers check it.
func SRI(b []byte) string {
	h := sha512.Sum384(b)
	return "sha384-" + base64.StdEncoding.EncodeToString(h[:])
}

// Tag is the install snippet: the newest version, pinned, with its integrity hash, so the browser
// refuses the file if one byte differs (security PRD). The data-* attributes are added as given.
func Tag(host, key string, attrs ...string) string {
	host = strings.TrimSuffix(host, "/")
	m, err := Load()
	v := ""
	if err == nil {
		v = m.Latest()
	}
	extra := ""
	for i := 0; i+1 < len(attrs); i += 2 {
		extra += fmt.Sprintf(` %s="%s"`, attrs[i], html.EscapeString(attrs[i+1]))
	}
	if v == "" || m[v]["w.js"] == "" {
		return fmt.Sprintf(`<script defer src="%s/s/latest/w.js" data-key="%s"%s></script>`, host, key, extra)
	}
	return fmt.Sprintf(`<script defer src="%s/s/%s/w.js" integrity="%s" crossorigin="anonymous" data-key="%s"%s></script>`, host, v, m[v]["w.js"], key, extra)
}
