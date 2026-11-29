package security

// Exposed files (PRD 31.6.3, verified passive). A fixed list of public paths (paths.yaml), each
// confirmed by its content: first the site's own not-found page is fingerprinted from a random
// path, then each path is fetched with Range: bytes=0-4095. A hit needs 200 or 206, a body unlike
// the not-found page (SimHash more than 3 bits away), no HTML for a file that is not a page, and
// the path's validator. Only the path, status, validator and a SHA-256 of the 4 KB are kept;
// never the body, which may hold secrets. At most one request a second.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"io"
	"math/bits"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"
)

//go:embed paths.yaml
var pathsYAML []byte

type rule struct {
	StartsWith    string `yaml:"starts_with"`
	StartsWithHex string `yaml:"starts_with_hex"`
	Contains      string `yaml:"contains"`
	Regex         string `yaml:"regex"`
	Min           int    `yaml:"min"`
	Any           []rule `yaml:"any"`
	re            *regexp.Regexp
	prefix        []byte
}

type exposedPath struct {
	ID    string `yaml:"id"`
	Path  string `yaml:"path"`
	Tier  string `yaml:"tier"`
	HTML  bool   `yaml:"html"`
	Match []rule `yaml:"match"`
	Title string `yaml:"title"`
	Why   string `yaml:"why"`
	Fix   string `yaml:"fix"`
}

// ExposedPaths is the parsed list; a bad list is a build-time mistake, so it panics at start
var ExposedPaths = mustPaths(pathsYAML)

func mustPaths(b []byte) []exposedPath {
	var ps []exposedPath
	if err := yaml.Unmarshal(b, &ps); err != nil {
		panic("security/paths.yaml: " + err.Error())
	}
	var prep func(r *rule)
	prep = func(r *rule) {
		if r.Regex != "" {
			r.re = regexp.MustCompile("(?m)" + r.Regex)
			if r.Min == 0 {
				r.Min = 1
			}
		}
		if r.StartsWithHex != "" {
			p, err := hex.DecodeString(r.StartsWithHex)
			if err != nil {
				panic("security/paths.yaml: bad starts_with_hex " + r.StartsWithHex)
			}
			r.prefix = p
		}
		for i := range r.Any {
			prep(&r.Any[i])
		}
	}
	seen := map[string]bool{}
	for i := range ps {
		p := &ps[i]
		if p.ID == "" || !strings.HasPrefix(p.Path, "/") || len(p.Match) == 0 || (p.Tier != "page" && p.Tier != "digest") || p.Title == "" || p.Fix == "" || seen[p.ID] {
			panic("security/paths.yaml: incomplete or repeated entry " + p.ID)
		}
		seen[p.ID] = true
		for j := range p.Match {
			prep(&p.Match[j])
		}
	}
	return ps
}

func (r *rule) holds(body []byte) bool {
	switch {
	case len(r.Any) > 0:
		for i := range r.Any {
			if r.Any[i].holds(body) {
				return true
			}
		}
		return false
	case r.prefix != nil:
		return len(body) >= len(r.prefix) && string(body[:len(r.prefix)]) == string(r.prefix)
	case r.StartsWith != "":
		return strings.HasPrefix(string(body), r.StartsWith)
	case r.Contains != "":
		return strings.Contains(string(body), r.Contains)
	case r.re != nil:
		return len(r.re.FindAllIndex(body, r.Min)) >= r.Min
	}
	return false
}

func (p *exposedPath) matches(body []byte) bool {
	for i := range p.Match {
		if !p.Match[i].holds(body) {
			return false
		}
	}
	return true
}

// simhash: a 64-bit fingerprint of a page's words, so two near-identical pages differ by few bits
func simhash(b []byte) uint64 {
	var v [64]int
	words := strings.FieldsFunc(string(b), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		words = []string{string(b)}
	}
	for _, w := range words {
		h := fnv.New64a()
		h.Write([]byte(strings.ToLower(w)))
		x := h.Sum64()
		for i := 0; i < 64; i++ {
			if x&(1<<i) != 0 {
				v[i]++
			} else {
				v[i]--
			}
		}
	}
	var out uint64
	for i := 0; i < 64; i++ {
		if v[i] > 0 {
			out |= 1 << i
		}
	}
	return out
}

type answer struct {
	status int
	ctype  string
	body   []byte
}

func (c *Checker) rangeGet(ctx context.Context, host, path string) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.scheme()+"://"+host+c.port()+path, nil)
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Range", "bytes=0-4095")
	res, err := c.client(false, c.TLS).Do(req) // a redirect (to a login page, say) is not the file
	if err != nil {
		return answer{}, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return answer{status: res.StatusCode, ctype: strings.ToLower(res.Header.Get("Content-Type")), body: b}, nil
}

// checkFiles requests each listed path on host and reports the confirmed ones
func (c *Checker) checkFiles(ctx context.Context, host string, add func(Finding)) {
	gap := c.Gap
	if gap == 0 {
		gap = time.Second // politeness: one request a second per host (PRD 31.6)
	}
	wait := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(gap):
			return true
		}
	}
	rnd := make([]byte, 16)
	rand.Read(rnd)
	nf, err := c.rangeGet(ctx, host, "/"+hex.EncodeToString(rnd))
	if err != nil {
		return // the site did not answer; say nothing rather than guess
	}
	notFound := simhash(nf.body)
	found := 0
	for i := range ExposedPaths {
		p := &ExposedPaths[i]
		if !wait() {
			return
		}
		a, err := c.rangeGet(ctx, host, p.Path)
		if err != nil || (a.status != 200 && a.status != 206) {
			continue
		}
		if (nf.status == 200 || nf.status == 206) && bits.OnesCount64(simhash(a.body)^notFound) <= 3 {
			continue // the site's catch-all page, not the file
		}
		if !p.HTML && strings.HasPrefix(a.ctype, "text/html") {
			continue
		}
		if !p.matches(a.body) {
			continue
		}
		sum := sha256.Sum256(a.body)
		sev := map[string]string{"page": "high", "digest": "medium"}[p.Tier]
		add(Finding{ID: "exposed_" + p.ID, Area: "files", Severity: sev, Title: p.Title, Why: p.Why, Fix: p.Fix,
			Evidence: fmt.Sprintf("GET %s answered %d and matched %s (sha256 %s)", p.Path, a.status, p.ID, hex.EncodeToString(sum[:8]))})
		found++
	}
	if found == 0 {
		add(Finding{ID: "files_ok", Area: "files", Severity: "pass", Title: fmt.Sprintf("None of %d commonly leaked files can be downloaded", len(ExposedPaths))})
	}
}
