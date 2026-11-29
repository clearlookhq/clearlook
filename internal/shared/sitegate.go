package shared

import (
	"context"
	"database/sql"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// SiteGate is the server's safety switch ("Your own Cloudflare" PRD 7.5): when the disk is over
// 80% full, or ingest stays busy, for 15 minutes, new hosted sites join a waitlist instead of
// being made. Existing sites keep working, and a site whose analytics live in the team's own
// Cloudflare is never held, since it adds no load here. Once both signals clear, waiting sites
// are let in oldest first, 5 a minute. Only on the shared instance.
type SiteGate struct {
	DB      *sql.DB
	Shared  bool
	DataDir string
	DiskPct int         // 0 = 80
	Busy    func() bool // ingest is busy right now (nil = never)
	// Admit makes the site for a waiting row and returns its project id
	Admit func(ctx context.Context, w Waiting) (int64, error)

	now     func() time.Time
	diskPct func() (int, bool) // tests
	mu      sync.Mutex
	since   map[string]time.Time
	reasons []string
}

// Waiting is one site on the waitlist.
type Waiting struct {
	ID         int64  `json:"id"`
	OrgID      int64  `json:"organisation_id"`
	UserID     int64  `json:"-"`
	Name       string `json:"name"`
	Domain     string `json:"domain"`
	Request    string `json:"-"`
	CreatedAt  string `json:"created_at"`
	AdmittedAt string `json:"admitted_at,omitempty"`
	ProjectID  int64  `json:"project_id,omitempty"`
	Place      int    `json:"place,omitempty"` // 1 = next in
}

func (g *SiteGate) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now().UTC()
}

// Closed says whether new hosted sites wait, and why ("disk", "ingest").
func (g *SiteGate) Closed() (bool, []string) {
	if g == nil || !g.Shared {
		return false, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.reasons) > 0, slices.Clone(g.reasons)
}

// Join puts a site on the waitlist and returns its place.
func (g *SiteGate) Join(ctx context.Context, w Waiting) (Waiting, error) {
	res, err := g.DB.ExecContext(ctx, `INSERT INTO site_waitlist (organisation_id, user_id, name, domain, request) VALUES (?, ?, ?, ?, ?)`,
		w.OrgID, w.UserID, w.Name, w.Domain, w.Request)
	if err != nil {
		return w, err
	}
	w.ID, _ = res.LastInsertId()
	w.Place = g.place(ctx, w.ID)
	slog.Info("audit", "action", "site_waitlisted", "organisation_id", w.OrgID, "domain", w.Domain)
	return w, nil
}

func (g *SiteGate) place(ctx context.Context, id int64) int {
	var n int
	g.DB.QueryRowContext(ctx, `SELECT count(*) FROM site_waitlist WHERE admitted_at IS NULL AND id <= ?`, id).Scan(&n)
	return n
}

// List is a team's waiting and recently let-in sites (30 days).
func (g *SiteGate) List(ctx context.Context, oid int64) []Waiting {
	out := []Waiting{}
	rows, err := g.DB.QueryContext(ctx, `SELECT id, organisation_id, name, domain, created_at, coalesce(admitted_at, ''), coalesce(project_id, 0)
		FROM site_waitlist WHERE organisation_id = ? AND (admitted_at IS NULL OR admitted_at > ?) ORDER BY id`, oid, ts(g.clock().Add(-30*24*time.Hour)))
	if err != nil {
		return out
	}
	for rows.Next() {
		var w Waiting
		rows.Scan(&w.ID, &w.OrgID, &w.Name, &w.Domain, &w.CreatedAt, &w.AdmittedAt, &w.ProjectID)
		out = append(out, w)
	}
	rows.Close()
	for i := range out {
		if out[i].AdmittedAt == "" {
			out[i].Place = g.place(ctx, out[i].ID)
		}
	}
	return out
}

// Waiting counts the sites waiting, for the operator.
func (g *SiteGate) Waiting(ctx context.Context) int {
	var n int
	g.DB.QueryRowContext(ctx, `SELECT count(*) FROM site_waitlist WHERE admitted_at IS NULL`).Scan(&n)
	return n
}

// Run checks the signals once a minute and lets waiting sites in while the gate is open.
func (g *SiteGate) Run(ctx context.Context) {
	if g == nil || !g.Shared {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		g.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick is one check: signals held 15 minutes close the gate; an open gate lets 5 sites in.
func (g *SiteGate) Tick(ctx context.Context) {
	now := g.clock()
	held := map[string]bool{}
	pct, ok := 0, false
	if g.diskPct != nil {
		pct, ok = g.diskPct()
	} else {
		pct, ok = diskUsed(g.DataDir)
	}
	if ok && pct > or(g.DiskPct, 80) {
		held["disk"] = true
	}
	if g.Busy != nil && g.Busy() {
		held["ingest"] = true
	}
	g.mu.Lock()
	if g.since == nil {
		g.since = map[string]time.Time{}
	}
	for k := range g.since {
		if !held[k] {
			delete(g.since, k)
		}
	}
	var reasons []string
	for k := range held {
		if _, ok := g.since[k]; !ok {
			g.since[k] = now
		}
		if now.Sub(g.since[k]) >= hold {
			reasons = append(reasons, k)
		}
	}
	slices.Sort(reasons)
	if !slices.Equal(reasons, g.reasons) {
		slog.Info("new sites", "waitlist_for", reasons)
	}
	// once closed, stay closed until every signal has cleared (no flapping at the line)
	if len(g.reasons) > 0 && len(held) > 0 && len(reasons) == 0 {
		reasons = g.reasons
	}
	g.reasons = reasons
	closed := len(reasons) > 0
	g.mu.Unlock()
	if !closed {
		g.admit(ctx, 5)
	}
}

func (g *SiteGate) admit(ctx context.Context, n int) {
	if g.Admit == nil {
		return
	}
	rows, err := g.DB.QueryContext(ctx, `SELECT id, organisation_id, coalesce(user_id, 0), name, domain, request FROM site_waitlist WHERE admitted_at IS NULL ORDER BY id LIMIT ?`, n)
	if err != nil {
		return
	}
	var list []Waiting
	for rows.Next() {
		var w Waiting
		rows.Scan(&w.ID, &w.OrgID, &w.UserID, &w.Name, &w.Domain, &w.Request)
		list = append(list, w)
	}
	rows.Close()
	for _, w := range list {
		pid, err := g.Admit(ctx, w)
		if err != nil {
			slog.Warn("waiting site not let in", "id", w.ID, "err", err)
			// a team that filled its sites meanwhile: let the row go, so the queue moves
			g.DB.ExecContext(ctx, `UPDATE site_waitlist SET admitted_at = ? WHERE id = ?`, ts(g.clock()), w.ID)
			continue
		}
		g.DB.ExecContext(ctx, `UPDATE site_waitlist SET admitted_at = ?, project_id = ? WHERE id = ?`, ts(g.clock()), pid, w.ID)
		slog.Info("audit", "action", "site_admitted", "organisation_id", w.OrgID, "project_id", pid)
	}
}
