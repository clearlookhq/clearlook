package errors

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// Maps stores source maps and symbolicates JavaScript frames (PRD 14.6).
type Maps struct {
	Meta store.MetaStore
	Dir  string // the data directory

	mu    sync.Mutex
	cache map[string]*cached // sha256 → parsed map
	order []string
}

type cached struct{ sm *SourceMap }

const cacheMaps = 64

func (m *Maps) path(pid int64, sum string) string {
	return filepath.Join(m.Dir, "blobs", "sourcemaps", strconv.FormatInt(pid, 10), sum+".map")
}

// Save stores one map. The same Debug ID with a different map is refused (409 at the API).
func (m *Maps) Save(ctx context.Context, pid int64, body []byte, debugID, release, fileURL, name string) (id string, existed bool, err error) {
	sm, err := ParseSourceMap(body)
	if err != nil {
		return "", false, err
	}
	if debugID == "" {
		debugID = DebugIDOf(body)
	}
	debugID = strings.ToLower(strings.TrimSpace(debugID))
	h := sha256.Sum256(body)
	sum := hex.EncodeToString(h[:])
	if debugID != "" {
		var old, oldSum string
		if m.Meta.DB().QueryRowContext(ctx, `SELECT id, sha256 FROM sourcemaps WHERE project_id = ? AND debug_id = ?`, pid, debugID).Scan(&old, &oldSum) == nil {
			if oldSum == sum {
				return old, true, nil
			}
			return "", false, ErrConflict
		}
	}
	p := m.path(pid, sum)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return "", false, err
	}
	if err := os.WriteFile(p, body, 0o640); err != nil {
		return "", false, err
	}
	id = newID("smp_")
	var dbg any
	if debugID != "" {
		dbg = debugID
	}
	if release != "" && fileURL != "" {
		// a newer upload for the same release and file replaces the older one
		m.Meta.DB().ExecContext(ctx, `DELETE FROM sourcemaps WHERE project_id = ? AND release = ? AND url = ? AND debug_id IS NULL`, pid, release, fileURL)
	}
	_, err = m.Meta.DB().ExecContext(ctx, `INSERT INTO sourcemaps (id, project_id, debug_id, release, url, file_name, sha256, size, sources, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, pid, dbg, release, fileURL, name, sum, len(body), len(sm.Sources), iso(time.Now()))
	return id, false, err
}

type conflict struct{}

func (conflict) Error() string { return "a different source map already has this Debug ID" }

// ErrConflict: the Debug ID is taken by a different map.
var ErrConflict error = conflict{}

func (m *Maps) load(sum string, pid int64) (*SourceMap, error) {
	m.mu.Lock()
	if m.cache == nil {
		m.cache = map[string]*cached{}
	}
	if c, ok := m.cache[sum]; ok {
		m.mu.Unlock()
		return c.sm, nil
	}
	m.mu.Unlock()
	b, err := os.ReadFile(m.path(pid, sum))
	if err != nil {
		return nil, err
	}
	sm, err := ParseSourceMap(b)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.cache[sum] = &cached{sm}
	m.order = append(m.order, sum)
	if len(m.order) > cacheMaps {
		delete(m.cache, m.order[0])
		m.order = m.order[1:]
	}
	m.mu.Unlock()
	return sm, nil
}

// find picks the map for one frame: by Debug ID, else by release and URL (exact, then ~/path).
func (m *Maps) find(ctx context.Context, pid int64, debugID, release, fileURL string) (string, bool) {
	db := m.Meta.DB()
	var sum string
	if debugID != "" && db.QueryRowContext(ctx, `SELECT sha256 FROM sourcemaps WHERE project_id = ? AND debug_id = ?`, pid, strings.ToLower(debugID)).Scan(&sum) == nil {
		return sum, true
	}
	if release == "" || fileURL == "" {
		return "", false
	}
	tilde := fileURL
	if u, err := url.Parse(fileURL); err == nil && u.Host != "" {
		tilde = "~" + u.Path
	}
	for _, cand := range []string{fileURL, tilde} {
		if db.QueryRowContext(ctx, `SELECT sha256 FROM sourcemaps WHERE project_id = ? AND release = ? AND url = ? ORDER BY created_at DESC LIMIT 1`, pid, release, cand).Scan(&sum) == nil {
			return sum, true
		}
	}
	// "~/assets/app.js" was uploaded, the frame says "https://host/assets/app.js?v=3"
	if db.QueryRowContext(ctx, `SELECT sha256 FROM sourcemaps WHERE project_id = ? AND release = ? AND ? LIKE '%' || substr(url, 2) ORDER BY length(url) DESC LIMIT 1`, pid, release, strings.SplitN(fileURL, "?", 2)[0]).Scan(&sum) == nil {
		return sum, true
	}
	return "", false
}

func isJS(e Event, f Frame) bool {
	p := strings.ToLower(f.AbsPath + f.File)
	return (e.Platform == "javascript" || e.Platform == "node" || strings.HasSuffix(p, ".bundle") || strings.HasSuffix(strings.SplitN(p, "?", 2)[0], ".js") || strings.HasSuffix(strings.SplitN(p, "?", 2)[0], ".mjs")) &&
		f.Line > 0 && f.Column > 0 && (strings.Contains(p, ".js") || strings.Contains(p, ".mjs") || strings.HasSuffix(p, ".bundle"))
}

// Symbolicate rewrites minified frames to their original source. It reports the files that had no
// map, so the issue page can say which map it expected.
func (m *Maps) Symbolicate(ctx context.Context, pid int64, e *Event) (missing []string) {
	used := map[string]bool{}
	for i := range e.Exceptions {
		for j := range e.Exceptions[i].Frames {
			f := &e.Exceptions[i].Frames[j]
			if !isJS(*e, *f) || f.Mapped {
				continue
			}
			fileURL := first(f.AbsPath, f.File)
			sum, ok := m.find(ctx, pid, e.DebugIDs[fileURL], e.Release, fileURL)
			if !ok {
				if !strings.HasPrefix(fileURL, "node:") && !strings.Contains(fileURL, "node_modules") {
					missing = appendOnce(missing, fileURL)
				}
				continue
			}
			sm, err := m.load(sum, pid)
			if err != nil {
				missing = appendOnce(missing, fileURL)
				continue
			}
			o, ok := sm.Lookup(f.Line, f.Column)
			if !ok {
				continue
			}
			used[sum] = true
			f.Generated = fmt.Sprintf("%s:%d:%d", fileURL, f.Line, f.Column)
			f.Mapped = true
			f.File, f.AbsPath = cleanSource(o.Source), cleanSource(o.Source)
			f.Line, f.Column = o.Line, o.Column
			f.Function = o.Name // the enclosing function from the source, or none at the top level
			if o.Context != "" {
				f.Context, f.Pre, f.Post = o.Context, o.Pre, o.Post
			}
			// in-app by path: the app's own sources, not dependencies bundled into it
			f.InApp = !strings.Contains(f.File, "node_modules") && !strings.Contains(f.File, "webpack/runtime") && !strings.HasPrefix(f.File, "vite/")
		}
	}
	for sum := range used {
		m.Meta.DB().ExecContext(ctx, `UPDATE sourcemaps SET last_used_at = ? WHERE project_id = ? AND sha256 = ?`, iso(time.Now()), pid, sum)
	}
	return missing
}

// webpack:///./src/app.js → src/app.js
func cleanSource(s string) string {
	for _, p := range []string{"webpack:///", "webpack://", "file://"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.TrimPrefix(s, "./")
	for strings.HasPrefix(s, "../") {
		s = s[3:]
	}
	if i := strings.Index(s, "/./"); i >= 0 {
		s = s[i+3:]
	}
	return s
}

func appendOnce(xs []string, s string) []string {
	for _, x := range xs {
		if x == s {
			return xs
		}
	}
	return append(xs, s)
}

// rawHash fingerprints minified frames before symbolication, scoped by release, so an issue made
// before its map arrived and one made after are the same issue (14.5 hash sets).
func rawHash(e Event) *Hash {
	var parts []string
	for _, ex := range e.Exceptions {
		parts = append(parts, "type:"+ex.Type)
		n := 0
		for _, f := range ex.Frames {
			if isJS(e, f) && !f.Mapped {
				file := strings.ToLower(strings.SplitN(first(f.AbsPath, f.File), "?", 2)[0])
				parts = append(parts, fmt.Sprintf("%s:%d:%d", file, f.Line, f.Column))
				n++
			}
			// an Android release build's renamed frames (a.b.c:3), before its mapping file turns them back
			if e.Platform == "java" && f.InApp && !f.Mapped {
				parts = append(parts, fmt.Sprintf("%s.%s:%d", f.Module, f.Function, f.Line))
				n++
			}
		}
		if n == 0 {
			return nil
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return &Hash{digest(append([]string{"raw", e.Release}, parts...)...), "raw"}
}

var _ = sql.ErrNoRows
