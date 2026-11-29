// Package diskguard keeps a full disk from breaking the install (PRD SH-23, operations table):
//
//	80%   a warning to the install's admins (email, once)
//	90%   critical (email, once)
//	95%   capture answers 429 with Retry-After, so SDKs keep events and send them later instead
//	      of the disk filling; dashboards, exports and everything else keep working
//
// Levels drop back 3 points below each mark, so a disk hovering at a line does not flap. The
// limits endpoint shows disk use per store and per table.
package diskguard

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	LevelOK = iota
	LevelWarn
	LevelCritical
	LevelBlock
)

var levelName = map[int]string{LevelOK: "ok", LevelWarn: "warning", LevelCritical: "critical", LevelBlock: "blocking capture"}

// Guard watches the data volume.
type Guard struct {
	DataDir string
	Meta    *sql.DB // the install's admins, and the settings store's tables
	Events  *sql.DB // the event store's tables (DuckDB)
	// Mail tells the install's admins (nil = only the log)
	Mail                  func(ctx context.Context, to []string, subject, body string) error
	Warn, Critical, Block int                                            // percentages; 0 = 80, 90, 95
	Statfs                func(dir string) (used, total uint64, ok bool) // tests

	level atomic.Int32
	pct   atomic.Int32
	mu    sync.Mutex
	told  int // the highest level already emailed
}

func (g *Guard) marks() (int, int, int) {
	w, c, b := g.Warn, g.Critical, g.Block
	if w == 0 {
		w = 80
	}
	if c == 0 {
		c = 90
	}
	if b == 0 {
		b = 95
	}
	return w, c, b
}

func statfs(dir string) (uint64, uint64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil || st.Blocks == 0 {
		return 0, 0, false
	}
	total := st.Blocks * uint64(st.Bsize)
	return total - st.Bavail*uint64(st.Bsize), total, true // what a non-root process can still use
}

// Status is the level's name and the share of the disk in use.
func (g *Guard) Status() (string, int) { return levelName[g.Level()], int(g.pct.Load()) }

// Level is the current level; Blocked reports whether capture is refused.
func (g *Guard) Level() int    { return int(g.level.Load()) }
func (g *Guard) Blocked() bool { return g.Level() >= LevelBlock }

// Check reads the disk once and acts on a change of level.
func (g *Guard) Check(ctx context.Context) {
	sf := g.Statfs
	if sf == nil {
		sf = statfs
	}
	used, total, ok := sf(g.DataDir)
	if !ok {
		return
	}
	pct := int(used * 100 / total)
	g.pct.Store(int32(pct))
	w, c, b := g.marks()
	prev := g.Level()
	// up at a mark, down only 3 points under it
	at := func(mark int) int {
		if prev >= levelFor(mark, w, c, b) {
			return mark - 3
		}
		return mark
	}
	lvl := LevelOK
	switch {
	case pct >= at(b):
		lvl = LevelBlock
	case pct >= at(c):
		lvl = LevelCritical
	case pct >= at(w):
		lvl = LevelWarn
	}
	if lvl == prev {
		return
	}
	g.level.Store(int32(lvl))
	slog.Warn("disk guard", "level", levelName[lvl], "used_pct", pct, "data_dir", g.DataDir)
	g.mu.Lock()
	tell := lvl > g.told && lvl >= LevelWarn
	if tell {
		g.told = lvl
	}
	if lvl == LevelOK {
		g.told = LevelOK
	}
	g.mu.Unlock()
	if tell {
		g.email(ctx, lvl, pct, used, total)
	}
}

func levelFor(mark, w, c, b int) int {
	switch mark {
	case b:
		return LevelBlock
	case c:
		return LevelCritical
	}
	return LevelWarn
}

func gb(b uint64) string { return fmt.Sprintf("%.1f GB", float64(b)/1e9) }

func (g *Guard) email(ctx context.Context, lvl, pct int, used, total uint64) {
	if g.Mail == nil || g.Meta == nil {
		return
	}
	rows, err := g.Meta.QueryContext(ctx, `SELECT email FROM users WHERE is_instance_admin = 1 AND coalesce(email, '') <> ''`)
	if err != nil {
		return
	}
	var to []string
	for rows.Next() {
		var e string
		rows.Scan(&e)
		to = append(to, e)
	}
	rows.Close()
	if len(to) == 0 {
		return
	}
	subject := fmt.Sprintf("Your server's disk is %d%% full", pct)
	body := fmt.Sprintf("The disk that holds %s is %d%% full (%s of %s).\n\n", g.DataDir, pct, gb(used), gb(total))
	switch lvl {
	case LevelBlock:
		subject = fmt.Sprintf("Your server's disk is %d%% full: new events are on hold", pct)
		body += "To keep the disk from filling up, new events are being refused for now. Sites keep them and send them again once there is room, so nothing is lost yet. Dashboards still work.\n\n"
	case LevelCritical:
		body += "At 95% new events are put on hold until there is room.\n\n"
	}
	body += "Free space by making the disk bigger, shortening how long data is kept (Settings › Project › Data retention), or turning off session replay. Server settings shows what uses the most."
	if err := g.Mail(ctx, to, subject, body); err != nil {
		slog.Warn("disk guard email", "err", err)
	}
}

// Run checks every 30 seconds until ctx ends.
func (g *Guard) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		g.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// capture paths: the SDK batch, recordings, heatmaps, and Sentry SDKs
var captureRe = regexp.MustCompile(`^/(v1/(b|r|h)|api/[0-9]+/(envelope|store)/)$`)

// Gate refuses capture with 429 while the disk is at the blocking mark.
func (g *Guard) Gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && g.Blocked() && captureRe.MatchString(r.URL.Path) {
			w.Header().Set("Retry-After", "300")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(map[string]string{"code": "disk_full", "message": "This server's disk is nearly full. Keep the events and try again later."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

/* ── the limits endpoint ── */

type size struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Rows  int64  `json:"rows,omitempty"`
}

func dirSize(p string) int64 {
	var n int64
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// Limits: GET /api/instance/limits (install admins). The disk, each store's folder, and the
// biggest tables.
func (g *Guard) Limits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sf := g.Statfs
	if sf == nil {
		sf = statfs
	}
	used, total, _ := sf(g.DataDir)
	wm, cm, bm := g.marks()
	out := map[string]any{
		"disk":  map[string]any{"data_dir": g.DataDir, "used_bytes": used, "total_bytes": total, "used_pct": g.pct.Load(), "level": levelName[g.Level()]},
		"marks": map[string]int{"warn": wm, "critical": cm, "block": bm},
	}
	var stores []size
	entries, _ := os.ReadDir(g.DataDir)
	for _, e := range entries {
		p := filepath.Join(g.DataDir, e.Name())
		var n int64
		if e.IsDir() {
			n = dirSize(p)
		} else if fi, err := e.Info(); err == nil {
			n = fi.Size()
		}
		stores = append(stores, size{Name: e.Name(), Bytes: n})
	}
	sort.Slice(stores, func(i, j int) bool { return stores[i].Bytes > stores[j].Bytes })
	out["stores"] = stores
	var tables []size
	if g.Events != nil {
		if rows, err := g.Events.QueryContext(ctx, `SELECT table_name, coalesce(estimated_size, 0) FROM duckdb_tables() WHERE NOT internal`); err == nil {
			for rows.Next() {
				var t size
				rows.Scan(&t.Name, &t.Rows)
				t.Name = "events store: " + t.Name
				tables = append(tables, t)
			}
			rows.Close()
		}
		var block int64
		var blocks int64
		if g.Events.QueryRowContext(ctx, `SELECT block_size, used_blocks FROM pragma_database_size()`).Scan(&block, &blocks) == nil {
			out["events_store_bytes"] = block * blocks
		}
	}
	if g.Meta != nil {
		if rows, err := g.Meta.QueryContext(ctx, `SELECT name, sum(pgsize) FROM dbstat WHERE name NOT LIKE 'sqlite_%' GROUP BY name ORDER BY 2 DESC LIMIT 15`); err == nil {
			for rows.Next() {
				var t size
				rows.Scan(&t.Name, &t.Bytes)
				t.Name = "settings: " + t.Name
				tables = append(tables, t)
			}
			rows.Close()
		}
	}
	out["tables"] = tables
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}
