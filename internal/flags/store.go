package flags

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

/* Storage and publishing (FX-1, FX-3; main PRD FF-13, FF-14, FF-16, FF-41, FF-42). A save writes
 * the flag, compiles the whole project's ruleset in the same transaction, refuses it when the
 * ruleset passes the 500 KB budget, then swaps the in-memory copy. Nothing queues, nothing reads
 * the event store: flags keep answering whatever the rest of the server is doing. */

// ClientBudget is the most a project's ruleset may weigh (FF-14)
const ClientBudget = 500 << 10

// Row is a flag as the app sees it
type Row struct {
	ID          string         `json:"id"`
	Key         string         `json:"key"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Kind        string         `json:"kind"`
	Enabled     bool           `json:"enabled"`
	Variants    []Variant      `json:"variants"`
	Default     string         `json:"default_variant"`
	BucketBy    string         `json:"bucket_by"`
	Rules       []Rule         `json:"rules"`
	Prereqs     []Prerequisite `json:"prerequisites"`
	SampleRate  float64        `json:"sample_rate"`
	KilledAt    string         `json:"killed_at,omitempty"`
	KillReason  string         `json:"kill_reason,omitempty"`
	ArchivedAt  string         `json:"archived_at,omitempty"`
	Version     int            `json:"version"`
	CreatedAt   string         `json:"created_at"`
	UpdatedAt   string         `json:"updated_at"`
	// Comment rides on a change (why it was made); kept in the history, not on the flag
	Comment string `json:"comment,omitempty"`
	salt    string
}

// Problem is a refused save, with the field when one is to blame
type Problem struct {
	Status        int
	Code, Message string
	Field         string
}

func (p *Problem) Error() string { return p.Message }

func bad(field, msg string) error { return &Problem{400, "invalid_flag", msg, field} }

// Store keeps flags and their published rulesets
type Store struct {
	DB  *sql.DB
	Now func() time.Time
	// Events: DuckDB, for counting a rules group's people (optional)
	Events *sql.DB
	// Members: a cohort's person keys, at most limit of them (cohort groups; optional)
	Members func(ctx context.Context, project, cohort int64, limit int) ([]string, error)

	groups groupState

	mu        sync.RWMutex
	published map[int64]*Published
}

// Published is a project's ruleset as served: the parsed ruleset, its JSON and its ETag
type Published struct {
	Ruleset *Ruleset
	Body    []byte
	ETag    string
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

const cols = `id, key, name, description, kind, enabled, variants, default_variant, bucket_by, rules, prerequisites, sample_rate, coalesce(killed_at, ''), coalesce(kill_reason, ''), coalesce(archived_at, ''), version, created_at, updated_at, salt`

type scanner interface{ Scan(...any) error }

func scanRow(sc scanner) (*Row, error) {
	var r Row
	var variants, rules, prereqs string
	if err := sc.Scan(&r.ID, &r.Key, &r.Name, &r.Description, &r.Kind, &r.Enabled, &variants, &r.Default, &r.BucketBy, &rules, &prereqs, &r.SampleRate,
		&r.KilledAt, &r.KillReason, &r.ArchivedAt, &r.Version, &r.CreatedAt, &r.UpdatedAt, &r.salt); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(variants), &r.Variants)
	json.Unmarshal([]byte(rules), &r.Rules)
	json.Unmarshal([]byte(prereqs), &r.Prereqs)
	if r.Rules == nil {
		r.Rules = []Rule{}
	}
	if r.Prereqs == nil {
		r.Prereqs = []Prerequisite{}
	}
	return &r, nil
}

// List gives a project's flags, archived ones only when asked
func (s *Store) List(ctx context.Context, project int64, archived bool) ([]*Row, error) {
	q := `SELECT ` + cols + ` FROM flags WHERE project_id = ? AND archived_at IS NULL ORDER BY key`
	if archived {
		q = `SELECT ` + cols + ` FROM flags WHERE project_id = ? AND archived_at IS NOT NULL ORDER BY archived_at DESC`
	}
	rows, err := s.DB.QueryContext(ctx, q, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Row{}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Get one flag by id
func (s *Store) Get(ctx context.Context, project int64, id string) (*Row, error) {
	return scanRow(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM flags WHERE project_id = ? AND id = ?`, project, id))
}

func token(prefix string, n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

var keyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Create a flag: a key, a name and a kind; the rest starts from the kind's defaults and the flag
// starts switched off, so nobody sees it until someone turns it on
func (s *Store) Create(ctx context.Context, project, user int64, in Row, source string) (*Row, error) {
	in.Key = strings.TrimSpace(in.Key)
	if !keyRe.MatchString(in.Key) {
		return nil, bad("key", "A key is lower case letters, numbers, - and _, up to 64, like new-checkout.")
	}
	switch in.Kind {
	case "boolean":
		// payloads given for true or false are kept (a banner's message); the variants are fixed
		pay := map[string]json.RawMessage{}
		for _, v := range in.Variants {
			pay[v.Key] = v.Payload
		}
		in.Variants = []Variant{{Key: "true", Payload: pay["true"]}, {Key: "false", Payload: pay["false"]}}
		in.Default = "false"
		if in.Rules == nil {
			in.Rules = []Rule{{ID: "everyone", Conditions: []Condition{}, Rollout: 10000, Variant: "true"}}
		}
	case "multivariate":
		if len(in.Variants) == 0 {
			in.Variants = []Variant{{Key: "control", Weight: 5000}, {Key: "test", Weight: 5000}}
		}
		if in.Default == "" {
			in.Default = in.Variants[0].Key
		}
		if in.Rules == nil {
			in.Rules = []Rule{{ID: "everyone", Conditions: []Condition{}, Rollout: 10000}}
		}
	case "config":
		if len(in.Variants) == 0 {
			in.Variants = []Variant{{Key: "on", Payload: json.RawMessage(`{}`)}}
		}
		in.Default = in.Variants[0].Key
		if in.Rules == nil {
			in.Rules = []Rule{}
		}
	default:
		return nil, bad("kind", "A flag is boolean (on or off), multivariate (several variants) or config (a payload).")
	}
	if in.BucketBy == "" {
		in.BucketBy = "device"
	}
	if in.SampleRate == 0 {
		in.SampleRate = 1
	}
	if in.Name == "" {
		in.Name = in.Key
	}
	in.ID, in.salt = token("flg_", 8), token("", 8)
	now := s.now().UTC().Format(time.RFC3339)
	in.CreatedAt, in.UpdatedAt, in.Version = now, now, 1
	err := s.save(ctx, project, user, nil, &in, source, "Created", "")
	if err != nil {
		return nil, err
	}
	return &in, nil
}

// Update replaces what can change (never the key's salt); version is the one the editor started
// from, so two people saving at once can't silently undo each other (FF-49)
func (s *Store) Update(ctx context.Context, project, user int64, id string, version int, in Row, source, comment string) (*Row, error) {
	cur, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, &Problem{404, "not_found", "That flag does not exist.", ""}
	}
	if version != 0 && version != cur.Version {
		return nil, &Problem{412, "changed", "Someone changed this flag since you opened it. Reload to see their change.", ""}
	}
	next := *cur
	next.Name, next.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if next.Name == "" {
		next.Name = cur.Key
	}
	if in.Key != "" && in.Key != cur.Key {
		if !keyRe.MatchString(in.Key) {
			return nil, bad("key", "A key is lower case letters, numbers, - and _, up to 64, like new-checkout.")
		}
		next.Key = in.Key // the salt stays: everyone keeps their variant (FF-08)
	}
	next.Enabled = in.Enabled
	if cur.Kind != "boolean" && in.Variants != nil {
		next.Variants = in.Variants
	}
	if in.Default != "" {
		next.Default = in.Default
	}
	if in.Rules != nil {
		next.Rules = in.Rules
	}
	if in.Prereqs != nil {
		next.Prereqs = in.Prereqs
	}
	if in.BucketBy != "" {
		next.BucketBy = in.BucketBy
	}
	if in.SampleRate > 0 {
		next.SampleRate = in.SampleRate
	}
	next.Version = cur.Version + 1
	next.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.save(ctx, project, user, cur, &next, source, "Changed", comment); err != nil {
		return nil, err
	}
	return &next, nil
}

// Kill turns a flag off at once, everywhere, with a reason (FF-41); Revive undoes it
func (s *Store) Kill(ctx context.Context, project, user int64, id, reason, source string) (*Row, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, bad("reason", "Say why, so the team knows later.")
	}
	return s.mark(ctx, project, user, id, source, "Killed", reason, func(r *Row) {
		r.KilledAt, r.KillReason = s.now().UTC().Format(time.RFC3339), reason
	})
}

func (s *Store) Revive(ctx context.Context, project, user int64, id, source string) (*Row, error) {
	return s.mark(ctx, project, user, id, source, "Revived", "", func(r *Row) { r.KilledAt, r.KillReason = "", "" })
}

// Archive takes a flag out of the lists and the ruleset (FF-45); Restore brings it back, switched off
func (s *Store) Archive(ctx context.Context, project, user int64, id, source string) (*Row, error) {
	return s.mark(ctx, project, user, id, source, "Archived", "", func(r *Row) { r.ArchivedAt = s.now().UTC().Format(time.RFC3339) })
}

func (s *Store) Restore(ctx context.Context, project, user int64, id, source string) (*Row, error) {
	return s.mark(ctx, project, user, id, source, "Restored", "", func(r *Row) { r.ArchivedAt, r.Enabled = "", false })
}

// Mark changes a flag through a function and saves it as one change (experiments use it to send
// every exposure while running, and to roll out a winner)
func (s *Store) Mark(ctx context.Context, project, user int64, id, source, summary string, change func(*Row)) (*Row, error) {
	return s.mark(ctx, project, user, id, source, summary, "", change)
}

func (s *Store) mark(ctx context.Context, project, user int64, id, source, summary, comment string, change func(*Row)) (*Row, error) {
	cur, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, &Problem{404, "not_found", "That flag does not exist.", ""}
	}
	next := *cur
	change(&next)
	next.Version = cur.Version + 1
	next.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.save(ctx, project, user, cur, &next, source, summary, comment); err != nil {
		return nil, err
	}
	return &next, nil
}

// Revert puts a flag back the way it was before a change (FF-42), as a new change
func (s *Store) Revert(ctx context.Context, project, user int64, id string, change int64, source string) (*Row, error) {
	var before sql.NullString
	if s.DB.QueryRowContext(ctx, `SELECT before FROM flag_changes WHERE id = ? AND flag_id = ? AND project_id = ?`, change, id, project).Scan(&before) != nil || !before.Valid {
		return nil, &Problem{404, "not_found", "There's nothing to go back to for that change.", ""}
	}
	var old Row
	if json.Unmarshal([]byte(before.String), &old) != nil {
		return nil, &Problem{500, "internal", "That change could not be read.", ""}
	}
	cur, err := s.Get(ctx, project, id)
	if err != nil {
		return nil, &Problem{404, "not_found", "That flag does not exist.", ""}
	}
	next := *cur
	next.Name, next.Description, next.Enabled, next.Variants, next.Default, next.Rules, next.Prereqs, next.BucketBy, next.SampleRate =
		old.Name, old.Description, old.Enabled, old.Variants, old.Default, old.Rules, old.Prereqs, old.BucketBy, old.SampleRate
	next.Version = cur.Version + 1
	next.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.save(ctx, project, user, cur, &next, source, fmt.Sprintf("Reverted change %d", change), ""); err != nil {
		return nil, err
	}
	return &next, nil
}

// Change is one line of a flag's history
type Change struct {
	ID      int64           `json:"id"`
	At      string          `json:"at"`
	Who     string          `json:"who,omitempty"`
	Source  string          `json:"source"`
	Summary string          `json:"summary"`
	Comment string          `json:"comment,omitempty"`
	Before  json.RawMessage `json:"before,omitempty"`
	After   json.RawMessage `json:"after,omitempty"`
}

// History, newest first
func (s *Store) History(ctx context.Context, project int64, id string) ([]Change, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id, c.at, coalesce(u.name, u.email, ''), c.source, c.summary, c.comment, c.before, c.after
		FROM flag_changes c LEFT JOIN users u ON u.id = c.user_id WHERE c.flag_id = ? AND c.project_id = ? ORDER BY c.id DESC LIMIT 200`, id, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Change{}
	for rows.Next() {
		var c Change
		var b, a sql.NullString
		rows.Scan(&c.ID, &c.At, &c.Who, &c.Source, &c.Summary, &c.Comment, &b, &a)
		if b.Valid {
			c.Before = json.RawMessage(b.String)
		}
		if a.Valid {
			c.After = json.RawMessage(a.String)
		}
		out = append(out, c)
	}
	return out, nil
}

// validate one flag against the rest of the project's flags
func validate(r *Row, others map[string]*Row, groups map[string]*GroupRow) error {
	if len(r.Variants) == 0 || len(r.Variants) > 20 {
		return bad("variants", "A flag has between 1 and 20 variants.")
	}
	if r.Kind == "multivariate" && len(r.Variants) < 2 {
		return bad("variants", "A multivariate flag has at least 2 variants.")
	}
	seen, sum := map[string]bool{}, 0
	for _, v := range r.Variants {
		if !keyRe.MatchString(v.Key) && !(r.Kind == "boolean") {
			return bad("variants", "A variant key is lower case letters, numbers, - and _, like control.")
		}
		if seen[v.Key] {
			return bad("variants", "Two variants share the key "+v.Key+".")
		}
		seen[v.Key] = true
		if len(v.Payload) > 16<<10 {
			return bad("variants", "A payload is at most 16 KB; "+v.Key+"'s is bigger.")
		}
		if len(v.Payload) > 0 && !json.Valid(v.Payload) {
			return bad("variants", v.Key+"'s payload isn't valid JSON.")
		}
		if v.Weight < 0 {
			return bad("variants", "Weights can't be negative.")
		}
		sum += v.Weight
	}
	if !seen[r.Default] {
		return bad("default_variant", "The default must be one of the flag's variants.")
	}
	splits := false
	if len(r.Rules) > 50 {
		return bad("rules", "A flag has at most 50 rules.")
	}
	ids := map[string]bool{}
	for i, rule := range r.Rules {
		if rule.ID == "" {
			r.Rules[i].ID = token("r_", 4)
		}
		if ids[r.Rules[i].ID] {
			return bad("rules", "Two rules share an id.")
		}
		ids[r.Rules[i].ID] = true
		if rule.Rollout < 0 || rule.Rollout > 10000 {
			return bad("rules", "A rollout is between 0 and 100%.")
		}
		if rule.Variant == "" {
			splits = true
		} else if !seen[rule.Variant] {
			return bad("rules", "A rule serves "+rule.Variant+", which isn't one of the variants.")
		}
		if len(rule.Conditions) > 20 {
			return bad("rules", "A rule has at most 20 conditions.")
		}
		for _, c := range rule.Conditions {
			if c.Scope == "group" {
				if groups[c.Property] == nil {
					return bad("rules", "A rule points at a target group that no longer exists.")
				}
				if c.Op != "in_group" && c.Op != "not_in_group" {
					return bad("rules", "A group condition is in the group or not in it.")
				}
				continue
			}
			if c.Scope != "person" && c.Scope != "device" && c.Scope != "account" {
				return bad("rules", "A condition looks at the person, the device or the account.")
			}
			if strings.TrimSpace(c.Property) == "" {
				return bad("rules", "A condition needs a property.")
			}
			if !Operators[c.Op] {
				return bad("rules", c.Op+" isn't an operator Clearlook knows.")
			}
			if c.Op == "regex" {
				if _, err := regexp.Compile(str(c.Value)); err != nil {
					return bad("rules", "That pattern can't be read: "+err.Error())
				}
			}
		}
		if rule.StartsAt != nil && rule.EndsAt != nil && !rule.EndsAt.After(*rule.StartsAt) {
			return bad("rules", "A rule's end comes after its start.")
		}
	}
	if splits && sum != 10000 {
		return bad("variants", fmt.Sprintf("A split's weights add up to 100%%; these add up to %.2f%%.", float64(sum)/100))
	}
	for _, p := range r.Prereqs {
		o := others[p.Flag]
		if o == nil || o.ID == r.ID {
			return bad("prerequisites", "A prerequisite is another flag of this project.")
		}
	}
	// no cycles, depth 5 at most
	var walk func(key string, depth int, path map[string]bool) error
	walk = func(key string, depth int, path map[string]bool) error {
		if depth > 5 {
			return bad("prerequisites", "Prerequisites go at most 5 flags deep.")
		}
		f := others[key]
		if key == r.Key {
			f = r
		}
		if f == nil {
			return nil
		}
		for _, p := range f.Prereqs {
			if path[p.Flag] {
				return bad("prerequisites", "Those prerequisites go round in a circle.")
			}
			path[p.Flag] = true
			if err := walk(p.Flag, depth+1, path); err != nil {
				return err
			}
			delete(path, p.Flag)
		}
		return nil
	}
	return walk(r.Key, 0, map[string]bool{r.Key: true})
}

func toFlag(r *Row) *Flag {
	return &Flag{Key: r.Key, Salt: r.salt, Kind: r.Kind, Enabled: r.Enabled && r.KilledAt == "", Variants: r.Variants, DefaultVariant: r.Default,
		BucketBy: r.BucketBy, Rules: r.Rules, Prerequisites: r.Prereqs, SampleRate: r.SampleRate}
}

// save writes a flag and its history, compiles the project's ruleset in the same transaction,
// refuses it over budget, then publishes it (FF-13: no queue; FF-14: the budget)
func (s *Store) save(ctx context.Context, project, user int64, before, after *Row, source, summary, comment string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// the project's other flags, for prerequisites and the ruleset
	rows, err := tx.QueryContext(ctx, `SELECT `+cols+` FROM flags WHERE project_id = ? AND id <> ?`, project, after.ID)
	if err != nil {
		return err
	}
	others := map[string]*Row{}
	for rows.Next() {
		o, err := scanRow(rows)
		if err != nil {
			rows.Close()
			return err
		}
		others[o.Key] = o
	}
	rows.Close()
	if o := others[after.Key]; o != nil {
		return &Problem{409, "taken", "Another flag already uses the key " + after.Key + ".", "key"}
	}
	groups, err := loadGroups(ctx, tx, project)
	if err != nil {
		return err
	}
	if after.ArchivedAt == "" {
		if err := validate(after, others, groups); err != nil {
			return err
		}
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	nullable := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	if before == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO flags (id, project_id, key, name, description, salt, kind, enabled, variants, default_variant, bucket_by, rules, prerequisites, sample_rate, version, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			after.ID, project, after.Key, after.Name, after.Description, after.salt, after.Kind, after.Enabled, js(after.Variants), after.Default, after.BucketBy,
			js(after.Rules), js(after.Prereqs), after.SampleRate, after.Version, nullableUser(user), after.CreatedAt, after.UpdatedAt)
	} else {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE flags SET key = ?, name = ?, description = ?, enabled = ?, variants = ?, default_variant = ?, bucket_by = ?, rules = ?, prerequisites = ?,
			sample_rate = ?, killed_at = ?, kill_reason = ?, archived_at = ?, version = ?, updated_at = ? WHERE id = ? AND project_id = ? AND version = ?`,
			after.Key, after.Name, after.Description, after.Enabled, js(after.Variants), after.Default, after.BucketBy, js(after.Rules), js(after.Prereqs),
			after.SampleRate, nullable(after.KilledAt), nullable(after.KillReason), nullable(after.ArchivedAt), after.Version, after.UpdatedAt, after.ID, project, before.Version)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				return &Problem{412, "changed", "Someone changed this flag since you opened it. Reload to see their change.", ""}
			}
		}
	}
	if err != nil {
		return err
	}
	var b any
	if before != nil {
		b = js(before)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO flag_changes (flag_id, project_id, at, user_id, source, summary, comment, before, after) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		after.ID, project, after.UpdatedAt, nullableUser(user), orStr(source, "app"), summary, comment, b, js(after)); err != nil {
		return err
	}
	// the new ruleset: every live flag of the project
	all := others
	if after.ArchivedAt == "" {
		all[after.Key] = after
	}
	var version int
	tx.QueryRowContext(ctx, `SELECT version FROM flag_rulesets WHERE project_id = ?`, project).Scan(&version)
	pub, err := compile(all, groups, version+1)
	if err != nil {
		return err
	}
	if len(pub.Body) > ClientBudget {
		return &Problem{413, "too_big", fmt.Sprintf("This project's flags would weigh %d KB; the limit is %d KB. Archive flags you no longer use.", len(pub.Body)>>10, ClientBudget>>10), ""}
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

func nullableUser(u int64) any {
	if u == 0 {
		return nil
	}
	return u
}

func orStr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func compile(rows map[string]*Row, groups map[string]*GroupRow, version int) (*Published, error) {
	rs := &Ruleset{Version: version, HashVersion: 1, Flags: map[string]*Flag{}}
	for k, r := range rows {
		if r.ArchivedAt != "" {
			continue
		}
		rs.Flags[k] = toFlag(r)
		for _, rule := range r.Rules {
			for _, c := range rule.Conditions {
				g := groups[c.Property]
				if c.Scope != "group" || g == nil {
					continue
				}
				if rs.Groups == nil {
					rs.Groups = map[string]*Group{}
				}
				if g.Kind == "cohort" {
					rs.Groups[g.ID] = &Group{Cohort: true}
				} else {
					rs.Groups[g.ID] = &Group{Conditions: g.Conditions}
				}
			}
		}
	}
	body, err := json.Marshal(rs)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	return &Published{Ruleset: rs, Body: body, ETag: `"` + hex.EncodeToString(sum[:12]) + `"`}, nil
}

// Ruleset is a project's published ruleset, loaded from SQLite on first use after a restart
func (s *Store) Ruleset(ctx context.Context, project int64) (*Published, error) {
	s.mu.RLock()
	p := s.published[project]
	s.mu.RUnlock()
	if p != nil {
		return p, nil
	}
	rows, err := s.List(ctx, project, false)
	if err != nil {
		return nil, err
	}
	all := map[string]*Row{}
	for _, r := range rows {
		all[r.Key] = r
	}
	groups, err := loadGroups(ctx, s.DB, project)
	if err != nil {
		return nil, err
	}
	var version int
	s.DB.QueryRowContext(ctx, `SELECT version FROM flag_rulesets WHERE project_id = ?`, project).Scan(&version)
	p, err = compile(all, groups, version)
	if err != nil {
		return nil, err
	}
	defer s.refreshMembers(ctx, project, p, groups)
	s.mu.Lock()
	if s.published == nil {
		s.published = map[int64]*Published{}
	}
	if cur := s.published[project]; cur != nil && cur.Ruleset.Version >= p.Ruleset.Version {
		p = cur
	} else {
		s.published[project] = p
	}
	s.mu.Unlock()
	return p, nil
}

// ErrNoProject is returned for an unknown write key
var ErrNoProject = errors.New("no project")
