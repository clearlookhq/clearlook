package errors

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// Alert is what the hub hears about: a new issue or a regression, per environment.
type Alert struct {
	ProjectID   int64
	IssueID     string
	ShortID     int
	Title       string
	Culprit     string
	Environment string
	Release     string
	Regressed   bool
	// what decides how loud it is (Severity)
	Level     string
	Handled   *bool
	Escalated int // set when an open issue reaches EscalateAt events
}

// EscalateAt: an open issue that keeps happening this many times becomes important even if it began small
const EscalateAt = 50

// Severity: how loud an error alert is. Important ("warning": email and the other channels) when it
// breaks things for real people: in production, and a crash, a fixed error coming back, or one that
// keeps happening. Everything else ("info") goes only to the in-app inbox.
func Severity(a Alert) string {
	env := strings.ToLower(a.Environment)
	prod := env == "" || env == "production" || env == "prod" || env == "live"
	if !prod {
		return "info"
	}
	if a.Level == "fatal" || a.Regressed || a.Escalated > 0 {
		return "warning"
	}
	return "info"
}

type Processor struct {
	Meta   store.MetaStore
	Events store.EventStore
	Maps   *Maps
	Alert  func(ctx context.Context, a Alert)
	// Native symbolicates app crashes (Android mapping files); it returns what was missing
	Native func(ctx context.Context, pid int64, e *Event) []string
}

func newID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:16]
}

func iso(t time.Time) string    { return t.UTC().Format(time.RFC3339Nano) }
func parseT(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

// Process handles one stored batch of error events.
func (p *Processor) Process(ctx context.Context, m store.QueueMessage, raw []byte) error {
	var evs []Event
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			evs = append(evs, e)
		}
	}
	type key struct{ issue, env, release, msg string }
	var rows []store.ErrorRow
	burst := map[key]int{}
	var alerts []Alert
	for _, e := range evs {
		// the raw fingerprint first, then symbolicate, so before-map and after-map events meet
		raw := rawHash(e)
		if p.Maps != nil {
			e.MapsMissing = p.Maps.Symbolicate(ctx, m.ProjectID, &e)
		}
		if p.Native != nil {
			e.MapsMissing = append(e.MapsMissing, p.Native(ctx, m.ProjectID, &e)...)
		}
		hashes := Hashes(e)
		if raw != nil {
			hashes = append(hashes, *raw)
		}
		iss, alert, err := p.assign(ctx, m.ProjectID, e, hashes)
		if err != nil {
			return err
		}
		// harmless browser warnings are hidden on the Errors page, so they never alert either
		if alert != nil && !IsNoise(alert.Title, e.Message) {
			alerts = append(alerts, *alert)
		}
		title, typ, msg := Title(e)
		_ = title
		k := key{iss, e.Environment, e.Release, msg}
		// identical events in one batch are one row with a count (deduplicated bursts)
		if i, ok := burst[k]; ok {
			rows[i].Occurrences++
			continue
		}
		frames, _ := json.Marshal(e.Exceptions)
		props, _ := json.Marshal(map[string]any{"maps_missing": e.MapsMissing, "tags": e.Tags, "user": e.User, "request": e.Request, "contexts": e.Contexts, "breadcrumbs": e.Breadcrumbs,
			"sdk": e.SDK, "server_name": e.ServerName, "transaction": e.Transaction, "message": e.Message})
		uid := ""
		if e.User != nil {
			uid = fmt.Sprint(first(str(e.User["id"]), str(e.User["email"]), str(e.User["username"])))
		}
		fp := ""
		if len(hashes) > 0 {
			fp = hashes[0].Value
		}
		burst[k] = len(rows)
		rows = append(rows, store.ErrorRow{
			ID: e.ID, ProjectID: m.ProjectID, Environment: e.Environment, Timestamp: time.UnixMilli(e.Timestamp), ReceivedAt: time.UnixMilli(e.ReceivedAt),
			IssueID: iss, Fingerprint: fp, ExceptionType: typ, Message: trim(msg, 8192), Frames: string(frames), Level: e.Level, Handled: e.Handled,
			Release: e.Release, Platform: e.Platform, Source: "sentry", TraceID: e.TraceID, SpanID: e.SpanID, RequestID: e.Tags["request_id"],
			SessionID: first(e.Tags["session_id"], str(e.Contexts["session_id"])), ReplayID: e.Tags["replayId"], DeviceID: e.DeviceID, UserID: uid, Properties: string(props), Occurrences: 1,
		})
	}
	if err := p.Events.AppendErrors(ctx, m.BatchID, rows); err != nil {
		return err
	}
	if p.Alert != nil {
		for _, a := range alerts {
			p.Alert(ctx, a)
		}
	}
	return nil
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// assign finds the event's issue by any of its hashes (or makes one), moves its state for the
// event's environment, and says whether anyone should hear about it.
func (p *Processor) assign(ctx context.Context, pid int64, e Event, hashes []Hash) (string, *Alert, error) {
	title, typ, msg := Title(e)
	culprit := Culprit(e)
	at := time.UnixMilli(e.Timestamp).UTC()
	var issue string
	var short int
	var alert *Alert
	err := p.Meta.Tx(ctx, func(tx *sql.Tx) error {
		for _, h := range hashes {
			if tx.QueryRowContext(ctx, `SELECT issue_id FROM issue_hashes WHERE project_id = ? AND hash = ?`, pid, h.Value).Scan(&issue) == nil {
				break
			}
		}
		// follow merges to the surviving issue
		for i := 0; i < 5 && issue != ""; i++ {
			var into sql.NullString
			tx.QueryRowContext(ctx, `SELECT merged_into FROM issues WHERE id = ?`, issue).Scan(&into)
			if !into.Valid {
				break
			}
			issue = into.String
		}
		if issue == "" {
			issue = newID("iss_")
			tx.QueryRowContext(ctx, `SELECT coalesce(max(short_id), 0) + 1 FROM issues WHERE project_id = ?`, pid).Scan(&short)
			if _, err := tx.ExecContext(ctx, `INSERT INTO issues (id, project_id, short_id, title, type, message, culprit, level, platform, first_seen, last_seen, first_release, last_release, algo_version)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, issue, pid, short, title, typ, trim(msg, 2000), culprit, e.Level, e.Platform, iso(at), iso(at), e.Release, e.Release, AlgoVersion); err != nil {
				return err
			}
		} else {
			tx.QueryRowContext(ctx, `SELECT short_id FROM issues WHERE id = ?`, issue).Scan(&short)
			// once a map turns minified frames into source, the issue says where in the source it broke
			if mapped(e) && culprit != "" {
				tx.ExecContext(ctx, `UPDATE issues SET culprit = ? WHERE id = ? AND culprit <> ?`, culprit, issue, culprit)
			}
			// events can arrive out of order (offline queues, imports, retries): the earliest one, by
			// its own time, says when and with which release the issue began (every SET reads the old row)
			tx.ExecContext(ctx, `UPDATE issues SET last_seen = max(last_seen, ?), last_release = CASE WHEN ? >= last_seen AND ? <> '' THEN ? ELSE last_release END,
				first_release = CASE WHEN ? < first_seen AND ? <> '' THEN ? ELSE first_release END, first_seen = min(first_seen, ?) WHERE id = ?`,
				iso(at), iso(at), e.Release, e.Release, iso(at), e.Release, e.Release, iso(at), issue)
		}
		// every hash joins the issue, so a later rule or source map never splits it
		for _, h := range hashes {
			tx.ExecContext(ctx, `INSERT OR IGNORE INTO issue_hashes (project_id, hash, issue_id, kind, algo_version, created_at) VALUES (?, ?, ?, ?, ?, ?)`, pid, h.Value, issue, h.Kind, AlgoVersion, iso(time.Now()))
		}
		if e.Release != "" {
			var n int
			tx.QueryRowContext(ctx, `SELECT count(*) FROM releases WHERE project_id = ?`, pid).Scan(&n)
			tx.ExecContext(ctx, `INSERT OR IGNORE INTO releases (project_id, version, first_seen, seq) VALUES (?, ?, ?, ?)`, pid, e.Release, iso(time.Now()), n+1)
		}

		// state for this environment
		var status, sub string
		var resolution, resolvedRel, resolvedAt, muteUntil sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT status, substatus, resolution, resolved_release, resolved_at, mute_until FROM issue_states WHERE issue_id = ? AND environment = ?`, issue, e.Environment).
			Scan(&status, &sub, &resolution, &resolvedRel, &resolvedAt, &muteUntil)
		if err == sql.ErrNoRows {
			tx.ExecContext(ctx, `INSERT INTO issue_states (issue_id, environment, status, substatus, first_seen, last_seen, events) VALUES (?, ?, 'unresolved', 'new', ?, ?, 1)`, issue, e.Environment, iso(at), iso(at))
			history(ctx, tx, issue, e.Environment, "first_seen", map[string]string{"release": e.Release, "event": e.ID})
			alert = &Alert{ProjectID: pid, IssueID: issue, ShortID: short, Title: title, Culprit: culprit, Environment: e.Environment, Release: e.Release, Level: e.Level, Handled: e.Handled}
			return nil
		} else if err != nil {
			return err
		}
		tx.ExecContext(ctx, `UPDATE issue_states SET first_seen = min(first_seen, ?), last_seen = max(last_seen, ?), events = events + 1 WHERE issue_id = ? AND environment = ?`, iso(at), iso(at), issue, e.Environment)
		// a small error that keeps happening: tell once, when it reaches EscalateAt while still open
		var n int
		tx.QueryRowContext(ctx, `SELECT events FROM issue_states WHERE issue_id = ? AND environment = ?`, issue, e.Environment).Scan(&n)
		if n == EscalateAt && status == "unresolved" {
			alert = &Alert{ProjectID: pid, IssueID: issue, ShortID: short, Title: title, Culprit: culprit, Environment: e.Environment, Release: e.Release, Level: e.Level, Handled: e.Handled, Escalated: n}
		}
		switch status {
		case "resolved":
			if p.reopens(ctx, tx, pid, resolution.String, resolvedRel.String, parseT(resolvedAt.String), e) {
				tx.ExecContext(ctx, `UPDATE issue_states SET status = 'unresolved', substatus = 'regressed', resolution = NULL, resolved_release = NULL, resolved_at = NULL WHERE issue_id = ? AND environment = ?`, issue, e.Environment)
				history(ctx, tx, issue, e.Environment, "regressed", map[string]string{"release": e.Release, "event": e.ID})
				alert = &Alert{ProjectID: pid, IssueID: issue, ShortID: short, Title: title, Culprit: culprit, Environment: e.Environment, Release: e.Release, Regressed: true, Level: e.Level, Handled: e.Handled}
			}
		case "muted":
			if muteUntil.Valid && parseT(muteUntil.String).Before(time.Now()) {
				tx.ExecContext(ctx, `UPDATE issue_states SET status = 'unresolved', substatus = 'ongoing', mute_until = NULL WHERE issue_id = ? AND environment = ?`, issue, e.Environment)
				history(ctx, tx, issue, e.Environment, "unmuted", map[string]string{"reason": "the mute ended"})
			}
		}
		return nil
	})
	return issue, alert, err
}

// reopens applies the regression rules of 14.7:
//
//	now                any later event reopens it
//	in_next_release    stored as "after:<latest release when resolved>": only an event from a newer
//	                   release reopens it; events from the old build are expected and stay quiet
//	in_release X       only an event from release X or newer reopens it
func (p *Processor) reopens(ctx context.Context, tx *sql.Tx, pid int64, resolution, fixRelease string, resolvedAt time.Time, e Event) bool {
	switch resolution {
	case "in_next_release":
		base, ok := strings.CutPrefix(fixRelease, "after:")
		if !ok || e.Release == "" {
			return false
		}
		return base == "" || compareReleases(ctx, tx, pid, e.Release, base) > 0
	case "in_release":
		return e.Release != "" && compareReleases(ctx, tx, pid, e.Release, fixRelease) >= 0
	default:
		return e.Timestamp >= resolvedAt.UnixMilli()
	}
}

// compareReleases orders by semantic version when both parse, else by first-seen order (14.7 rule 4).
func compareReleases(ctx context.Context, tx *sql.Tx, pid int64, a, b string) int {
	if va, ok := semver(a); ok {
		if vb, ok := semver(b); ok {
			for i := 0; i < 3; i++ {
				if va[i] != vb[i] {
					if va[i] < vb[i] {
						return -1
					}
					return 1
				}
			}
			return 0
		}
	}
	var sa, sb int
	tx.QueryRowContext(ctx, `SELECT seq FROM releases WHERE project_id = ? AND version = ?`, pid, a).Scan(&sa)
	tx.QueryRowContext(ctx, `SELECT seq FROM releases WHERE project_id = ? AND version = ?`, pid, b).Scan(&sb)
	switch {
	case sa < sb:
		return -1
	case sa > sb:
		return 1
	}
	return 0
}

func semver(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "@"); i >= 0 { // "app@1.2.3"
		v = v[i+1:]
	}
	v = strings.SplitN(strings.SplitN(v, "-", 2)[0], "+", 2)[0]
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func history(ctx context.Context, tx *sql.Tx, issue, env, kind string, detail any) {
	d, _ := json.Marshal(detail)
	tx.ExecContext(ctx, `INSERT INTO issue_history (id, issue_id, environment, at, kind, actor, detail_json) VALUES (?, ?, ?, ?, ?, 'system', ?)`, newID("ih_"), issue, env, iso(time.Now()), kind, string(d))
}

func mapped(e Event) bool {
	for _, x := range e.Exceptions {
		for _, f := range x.Frames {
			if f.Mapped {
				return true
			}
		}
	}
	return false
}
