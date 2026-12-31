package flags

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

/* TARGET GROUPS (feature flags PRD FX-6; main PRD FF-04, FF-34, FF-36)
 *   A named audience many flags point at: rules (conditions that all hold) or one of the
 *   project's cohorts. A flag rule says "is in group X" or "is not in group X".
 *   rules    compiled into the ruleset, so browsers evaluate them like any condition
 *   cohort   the members stay on the server: an in-memory set per group, refreshed every five
 *            minutes and on save; a browser asks /v1/flags/groups which ones its visitor is in
 *   count    a cohort's member count; for rules, the same evaluator run over a sample of up to
 *            20,000 signed-in people's properties, scaled to all of them ("up to" when device or
 *            account conditions can only be checked during a visit)
 *   Saving or deleting a group republishes the ruleset. A group a flag uses can't be deleted. */

const (
	countSample   = 20_000
	countAge      = 10 * time.Minute
	memberCap     = 500_000
	memberRefresh = 5 * time.Minute
)

// GroupRow is a target group as the app sees it
type GroupRow struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Kind        string      `json:"kind"` // rules | cohort
	Conditions  []Condition `json:"conditions"`
	CohortID    int64       `json:"cohort_id,omitempty"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
	// read only
	CohortName string   `json:"cohort_name,omitempty"`
	UsedBy     []string `json:"used_by"`
	People     *int64   `json:"people,omitempty"`
	UpTo       bool     `json:"people_up_to,omitempty"`
	Estimated  bool     `json:"people_estimated,omitempty"` // scaled from a sample
	TooBig     bool     `json:"too_big,omitempty"`          // a cohort over the member cap: nobody matches until it shrinks
}

type groupCount struct {
	n    int64
	upTo bool
	est  bool
	at   time.Time
	sig  string
}

// groups state on the Store (members and counts live in memory only)
type groupState struct {
	mu      sync.RWMutex
	members map[int64]map[string]map[string]struct{} // project → group → person keys
	tooBig  map[string]bool
	counts  map[string]groupCount
}

const groupCols = `id, name, description, kind, conditions, coalesce(cohort_id, 0), created_at, updated_at`

func scanGroup(sc scanner) (*GroupRow, error) {
	g := &GroupRow{}
	var conds string
	if err := sc.Scan(&g.ID, &g.Name, &g.Description, &g.Kind, &conds, &g.CohortID, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(conds), &g.Conditions)
	if g.Conditions == nil {
		g.Conditions = []Condition{}
	}
	return g, nil
}

func loadGroups(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, project int64) (map[string]*GroupRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+groupCols+` FROM target_groups WHERE project_id = ? ORDER BY name`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*GroupRow{}
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out[g.ID] = g
	}
	return out, rows.Err()
}

func validateGroup(g *GroupRow) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || len(g.Name) > 80 {
		return &Problem{400, "invalid_group", "A group needs a name of up to 80 characters.", "name"}
	}
	switch g.Kind {
	case "cohort":
		if g.CohortID == 0 {
			return &Problem{400, "invalid_group", "Pick the cohort this group follows.", "cohort_id"}
		}
		g.Conditions = []Condition{}
	case "rules":
		g.CohortID = 0
		if len(g.Conditions) == 0 || len(g.Conditions) > 20 {
			return &Problem{400, "invalid_group", "A group has between 1 and 20 conditions.", "conditions"}
		}
		for _, c := range g.Conditions {
			if c.Scope != "person" && c.Scope != "device" && c.Scope != "account" {
				return &Problem{400, "invalid_group", "A group's condition looks at the person, the device or the account.", "conditions"}
			}
			if strings.TrimSpace(c.Property) == "" || !Operators[c.Op] {
				return &Problem{400, "invalid_group", "Each condition needs a property and an operator.", "conditions"}
			}
		}
	default:
		return &Problem{400, "invalid_group", "A group is built from rules or from a cohort.", "kind"}
	}
	return nil
}

// usedBy: the live flags whose rules point at each group
func usedBy(rows map[string]*Row) map[string][]string {
	out := map[string][]string{}
	for _, r := range rows {
		if r.ArchivedAt != "" {
			continue
		}
		seen := map[string]bool{}
		for _, rule := range r.Rules {
			for _, c := range rule.Conditions {
				if c.Scope == "group" && !seen[c.Property] {
					seen[c.Property] = true
					out[c.Property] = append(out[c.Property], r.Key)
				}
			}
		}
	}
	return out
}

func (s *Store) flagRows(ctx context.Context, project int64) (map[string]*Row, error) {
	list, err := s.List(ctx, project, false)
	if err != nil {
		return nil, err
	}
	all := map[string]*Row{}
	for _, r := range list {
		all[r.Key] = r
	}
	return all, nil
}

// Groups lists a project's target groups with who uses them and how many people they hold
func (s *Store) Groups(ctx context.Context, project int64) ([]*GroupRow, error) {
	gs, err := loadGroups(ctx, s.DB, project)
	if err != nil {
		return nil, err
	}
	flags, err := s.flagRows(ctx, project)
	if err != nil {
		return nil, err
	}
	used := usedBy(flags)
	out := make([]*GroupRow, 0, len(gs))
	for _, g := range gs {
		g.UsedBy = used[g.ID]
		if g.UsedBy == nil {
			g.UsedBy = []string{}
		}
		s.describe(ctx, project, g)
		out = append(out, g)
	}
	return out, nil
}

// Group is one target group
func (s *Store) Group(ctx context.Context, project int64, id string) (*GroupRow, error) {
	gs, err := s.Groups(ctx, project)
	if err != nil {
		return nil, err
	}
	for _, g := range gs {
		if g.ID == id {
			return g, nil
		}
	}
	return nil, sql.ErrNoRows
}

// describe fills a group's cohort name and people count
func (s *Store) describe(ctx context.Context, project int64, g *GroupRow) {
	if g.Kind == "cohort" {
		var n int64
		if s.DB.QueryRowContext(ctx, `SELECT name, members FROM cohorts WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, g.CohortID, project).Scan(&g.CohortName, &n) == nil {
			g.People = &n
		}
		s.groups.mu.RLock()
		g.TooBig = s.groups.tooBig[g.ID]
		s.groups.mu.RUnlock()
		return
	}
	if c, ok := s.countRules(ctx, project, g); ok {
		g.People, g.UpTo, g.Estimated = &c.n, c.upTo, c.est
	}
}

// countRules: the evaluator over a sample of signed-in people's current properties, scaled up
func (s *Store) countRules(ctx context.Context, project int64, g *GroupRow) (groupCount, bool) {
	if s.Events == nil {
		return groupCount{}, false
	}
	sigB, _ := json.Marshal(g.Conditions)
	sig := string(sigB)
	s.groups.mu.RLock()
	c, ok := s.groups.counts[g.ID]
	s.groups.mu.RUnlock()
	if ok && c.sig == sig && time.Since(c.at) < countAge {
		return c, true
	}
	upTo := false
	var conds []Condition
	for _, c := range g.Conditions {
		if c.Scope == "person" {
			conds = append(conds, c)
		} else {
			upTo = true // device and account properties are only known during a visit
		}
	}
	var total int64
	if err := s.Events.QueryRowContext(ctx, `SELECT count(DISTINCT user_id) FROM person_properties WHERE project_id = ? AND environment = 'production'`, uint64(project)).Scan(&total); err != nil {
		slog.Warn("flags: group count", "err", err)
		return groupCount{}, false
	}
	var n int64
	est := false
	if total > 0 {
		rows, err := s.Events.QueryContext(ctx, `SELECT user_id, CAST(json_group_object(key, json(v)) AS VARCHAR) FROM (
			SELECT user_id, key, coalesce(arg_max(value, set_at) FILTER (WHERE mode = 'set'), arg_min(value, set_at) FILTER (WHERE mode = 'once')) AS v
			FROM person_properties WHERE project_id = ? AND environment = 'production'
			AND user_id IN (SELECT DISTINCT user_id FROM person_properties WHERE project_id = ? AND environment = 'production' ORDER BY hash(user_id) LIMIT ?)
			GROUP BY user_id, key) GROUP BY user_id`, uint64(project), uint64(project), countSample)
		if err != nil {
			slog.Warn("flags: group count", "err", err)
			return groupCount{}, false
		}
		var sampled, matched int64
		rs := &Ruleset{Groups: map[string]*Group{"g": {Conditions: conds}}}
		for rows.Next() {
			var u, raw string
			if rows.Scan(&u, &raw) != nil {
				continue
			}
			props := map[string]any{}
			json.Unmarshal([]byte(raw), &props)
			sampled++
			if in, _ := member(rs, "g", Context{UserID: u, Properties: map[string]map[string]any{"person": props}}); in {
				matched++
			}
		}
		rows.Close()
		if sampled > 0 {
			n = matched
			if total > sampled {
				n, est = int64(float64(matched)/float64(sampled)*float64(total)), true
			}
		}
	}
	s.groups.mu.Lock()
	if s.groups.counts == nil {
		s.groups.counts = map[string]groupCount{}
	}
	c = groupCount{n, upTo, est, time.Now(), sig}
	s.groups.counts[g.ID] = c
	s.groups.mu.Unlock()
	return c, true
}

// SaveGroup creates (no ID) or updates a target group, then republishes the ruleset
func (s *Store) SaveGroup(ctx context.Context, project, user int64, in GroupRow) (*GroupRow, error) {
	if err := validateGroup(&in); err != nil {
		return nil, err
	}
	if in.Kind == "cohort" {
		var one int
		if s.DB.QueryRowContext(ctx, `SELECT 1 FROM cohorts WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, in.CohortID, project).Scan(&one) != nil {
			return nil, &Problem{400, "invalid_group", "That cohort isn't in this project.", "cohort_id"}
		}
	}
	conds, _ := json.Marshal(in.Conditions)
	at := s.now().UTC().Format(time.RFC3339)
	var cohort any
	if in.CohortID != 0 {
		cohort = in.CohortID
	}
	if in.ID == "" {
		in.ID = token("tg_", 8)
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO target_groups (id, project_id, name, description, kind, conditions, cohort_id, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			in.ID, project, in.Name, strings.TrimSpace(in.Description), in.Kind, string(conds), cohort, nullableUser(user), at, at); err != nil {
			return nil, err
		}
	} else {
		res, err := s.DB.ExecContext(ctx, `UPDATE target_groups SET name = ?, description = ?, kind = ?, conditions = ?, cohort_id = ?, updated_at = ? WHERE id = ? AND project_id = ?`,
			in.Name, strings.TrimSpace(in.Description), in.Kind, string(conds), cohort, at, in.ID, project)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, sql.ErrNoRows
		}
	}
	if err := s.republish(ctx, project); err != nil {
		return nil, err
	}
	return s.Group(ctx, project, in.ID)
}

// DeleteGroup removes a group no live flag uses
func (s *Store) DeleteGroup(ctx context.Context, project int64, id string) error {
	flags, err := s.flagRows(ctx, project)
	if err != nil {
		return err
	}
	if keys := usedBy(flags)[id]; len(keys) > 0 {
		return &Problem{409, "in_use", "Flags still use this group: " + strings.Join(keys, ", ") + ". Take it out of their rules first.", ""}
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM target_groups WHERE id = ? AND project_id = ?`, id, project)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return s.republish(ctx, project)
}

// republish compiles the project's ruleset again (a group changed) and refreshes cohort members
func (s *Store) republish(ctx context.Context, project int64) error {
	flags, err := s.flagRows(ctx, project)
	if err != nil {
		return err
	}
	groups, err := loadGroups(ctx, s.DB, project)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	tx.QueryRowContext(ctx, `SELECT version FROM flag_rulesets WHERE project_id = ?`, project).Scan(&version)
	pub, err := compile(flags, groups, version+1)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO flag_rulesets (project_id, version, published_at) VALUES (?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET version = excluded.version, published_at = excluded.published_at`, project, version+1, s.now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.swap(project, pub)
	s.refreshMembers(ctx, project, pub, groups)
	return nil
}

func (s *Store) swap(project int64, pub *Published) {
	s.mu.Lock()
	if s.published == nil {
		s.published = map[int64]*Published{}
	}
	s.published[project] = pub
	s.mu.Unlock()
}

// refreshMembers loads the members of every cohort group the ruleset uses
func (s *Store) refreshMembers(ctx context.Context, project int64, pub *Published, groups map[string]*GroupRow) {
	if s.Members == nil {
		return
	}
	next := map[string]map[string]struct{}{}
	big := map[string]bool{}
	for id, g := range pub.Ruleset.Groups {
		if !g.Cohort || groups[id] == nil {
			continue
		}
		keys, err := s.Members(ctx, project, groups[id].CohortID, memberCap+1)
		if err != nil {
			slog.Warn("flags: cohort members", "group", id, "err", err)
			s.groups.mu.RLock()
			next[id] = s.groups.members[project][id] // keep the last good set
			s.groups.mu.RUnlock()
			continue
		}
		set := map[string]struct{}{}
		if len(keys) > memberCap {
			big[id] = true
		} else {
			for _, k := range keys {
				set[k] = struct{}{}
			}
		}
		next[id] = set
	}
	s.groups.mu.Lock()
	if s.groups.members == nil {
		s.groups.members = map[int64]map[string]map[string]struct{}{}
		s.groups.tooBig = map[string]bool{}
	}
	s.groups.members[project] = next
	for id := range groups {
		delete(s.groups.tooBig, id)
	}
	for id := range big {
		s.groups.tooBig[id] = true
	}
	s.groups.mu.Unlock()
}

// GroupsFor: the cohort groups any of these person keys (user id, device id) is in
func (s *Store) GroupsFor(project int64, keys ...string) []string {
	s.groups.mu.RLock()
	defer s.groups.mu.RUnlock()
	var out []string
	for id, set := range s.groups.members[project] {
		for _, k := range keys {
			if k == "" {
				continue
			}
			if _, ok := set[k]; ok {
				out = append(out, id)
				break
			}
		}
	}
	return out
}

// RunGroups refreshes cohort members for every published project every five minutes
func (s *Store) RunGroups(ctx context.Context) {
	t := time.NewTicker(memberRefresh)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.RLock()
		todo := map[int64]*Published{}
		for p, pub := range s.published {
			if len(pub.Ruleset.Groups) > 0 {
				todo[p] = pub
			}
		}
		s.mu.RUnlock()
		for p, pub := range todo {
			if groups, err := loadGroups(ctx, s.DB, p); err == nil {
				s.refreshMembers(ctx, p, pub, groups)
			}
		}
	}
}

/* ── API ──────────────────────────────────────────────── */

func (a *API) mountGroups(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/flag-groups"
	mux.HandleFunc("GET "+p, guard("viewer", a.listGroups))
	mux.HandleFunc("POST "+p, guard("editor", a.saveGroup))
	mux.HandleFunc("GET "+p+"/{gid}", guard("viewer", a.getGroup))
	mux.HandleFunc("PUT "+p+"/{gid}", guard("editor", a.saveGroup))
	mux.HandleFunc("DELETE "+p+"/{gid}", guard("editor", a.deleteGroup))
	mux.HandleFunc("GET /v1/flags/groups", a.visitorGroups)
	mux.HandleFunc("OPTIONS /v1/flags/groups", cors)
}

func (a *API) listGroups(w http.ResponseWriter, r *http.Request) {
	gs, err := a.Store.Groups(r.Context(), pid(r))
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, map[string]any{"groups": gs})
}

func (a *API) getGroup(w http.ResponseWriter, r *http.Request) {
	g, err := a.Store.Group(r.Context(), pid(r), r.PathValue("gid"))
	if errors.Is(err, sql.ErrNoRows) {
		send(w, 404, map[string]string{"code": "not_found", "message": "That group does not exist."})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, g)
}

func (a *API) saveGroup(w http.ResponseWriter, r *http.Request) {
	var in GroupRow
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "Send {name, kind, conditions | cohort_id}."})
		return
	}
	in.ID = r.PathValue("gid")
	g, err := a.Store.SaveGroup(r.Context(), pid(r), a.UserID(r), in)
	if errors.Is(err, sql.ErrNoRows) {
		send(w, 404, map[string]string{"code": "not_found", "message": "That group does not exist."})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	status := 200
	if r.Method == http.MethodPost {
		status = 201
	}
	send(w, status, g)
}

func (a *API) deleteGroup(w http.ResponseWriter, r *http.Request) {
	err := a.Store.DeleteGroup(r.Context(), pid(r), r.PathValue("gid"))
	if errors.Is(err, sql.ErrNoRows) {
		send(w, 404, map[string]string{"code": "not_found", "message": "That group does not exist."})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// visitorGroups: what only the server knows about this visitor: the cohort groups they're in
// (u = user id, d = device id) and their country. Private, briefly cached; asked only when the
// rules need one of them
func (a *API) visitorGroups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	project, err := a.Project(r, a.key(r))
	if err != nil || project == 0 {
		send(w, 401, map[string]string{"code": "invalid_key", "message": "This write key is unknown or revoked."})
		return
	}
	q := r.URL.Query()
	in := a.Store.GroupsFor(project, q.Get("u"), q.Get("d"))
	if in == nil {
		in = []string{}
	}
	out := map[string]any{"groups": in}
	if a.Country != nil {
		if c := a.Country(r); c != "" {
			out["country"] = c
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("Vary", "Origin")
	json.NewEncoder(w).Encode(out)
}
