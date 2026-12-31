// Package leads keeps consented leads (see who visits, phase 3): what a visitor typed into a form
// the owner marked with data-clearlook-lead and chose to send, joined to the visit it came from
// (the source and the pages read). Only what the visitor sent; nothing typed reaches the events;
// one lead, or every lead from one email, deletes on request.
package leads

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clearlookhq/clearlook/internal/scrub"
	"github.com/clearlookhq/clearlook/internal/store"
)

// Field is one answer in form order.
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

const (
	MaxFields     = 20
	maxName       = 60
	maxValue      = 2000
	maxForm       = 120
	maxPage       = 300
	RefPrefix     = "ld_"
	maxBodyFields = 4000 // bytes of answers in all
)

var refRe = regexp.MustCompile(`^ld_[0-9a-f]{24}$`)

// ValidRef: a reference the page made (ld_ and 24 hex)
func ValidRef(s string) bool { return refRe.MatchString(s) }

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Clean keeps what can be kept: named, non-empty answers, never one named like a secret (password,
// card, token…), secrets inside a value masked, at most MaxFields and a few KB in all
func Clean(in []Field) []Field {
	out := []Field{}
	total := 0
	seen := map[string]bool{}
	for _, f := range in {
		name, value := clip(f.Name, maxName), clip(f.Value, maxValue)
		if name == "" || value == "" || seen[strings.ToLower(name)] || scrub.SecretKey(name) {
			continue
		}
		value = scrub.Value(value)
		if total+len(value) > maxBodyFields {
			break
		}
		seen[strings.ToLower(name)] = true
		total += len(value)
		out = append(out, Field{name, value})
		if len(out) == MaxFields {
			break
		}
	}
	return out
}

var emailKey = regexp.MustCompile(`(?i)e-?mail`)
var nameKey = regexp.MustCompile(`(?i)^(full[ _-]?)?name$|^your[ _-]?name$|^first[ _-]?name$`)

// who finds the email and the name among the answers
func who(fs []Field) (email, name string) {
	for _, f := range fs {
		if email == "" {
			if a, err := mail.ParseAddress(f.Value); err == nil && (emailKey.MatchString(f.Name) || strings.Contains(f.Value, "@")) {
				email = strings.ToLower(a.Address)
			}
		}
		if name == "" && nameKey.MatchString(strings.TrimSpace(f.Name)) {
			name = f.Value
		}
	}
	return
}

func newID() string {
	b := make([]byte, 10)
	rand.Read(b)
	return "lead_" + hex.EncodeToString(b)
}

func iso(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// PerDay caps a project's new leads a day: the write key is public, so a flood stops here
var PerDay = 2000

// ErrFull: the project took PerDay leads today
var ErrFull = errors.New("leads: today's limit reached")

// Save keeps one lead. The same reference twice (a retried send) keeps the first answers; a visit
// that arrived first (Link) gets them.
func Save(ctx context.Context, db *sql.DB, projectID int64, ref, form, page string, fields []Field, at time.Time) (bool, error) {
	if !ValidRef(ref) {
		return false, nil
	}
	fs := Clean(fields)
	if len(fs) == 0 {
		return false, nil
	}
	var today int
	db.QueryRowContext(ctx, `SELECT count(*) FROM leads WHERE project_id = ? AND created_at >= ? AND fields <> '[]'`, projectID, iso(at.Add(-24*time.Hour))).Scan(&today)
	if today >= PerDay {
		return false, ErrFull
	}
	email, name := who(fs)
	b, _ := json.Marshal(fs)
	res, err := db.ExecContext(ctx, `INSERT INTO leads (id, project_id, reference, form, page, fields, email, name, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id, reference) DO UPDATE SET form = excluded.form, page = excluded.page, fields = excluded.fields, email = excluded.email, name = excluded.name, created_at = excluded.created_at
		WHERE leads.fields = '[]'`, newID(), projectID, ref, clip(form, maxForm), clip(page, maxPage), string(b), email, clip(name, maxName), iso(at))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Link ties leads to their visit: a $lead event carries the lead's reference, and by now its
// visitor and visit ids. The event may arrive before or after the lead; both orders end linked.
func Link(ctx context.Context, db *sql.DB, projectID int64, events []store.Event) error {
	for _, e := range events {
		if e.Event != "$lead" || e.IsBot || e.DeviceID == "" {
			continue
		}
		ref, _ := e.Properties["reference"].(string)
		if !ValidRef(ref) {
			continue
		}
		// a visit not yet seen keeps a placeholder row, filled in when the answers come
		if _, err := db.ExecContext(ctx, `INSERT INTO leads (id, project_id, reference, fields, device_id, session_id, created_at) VALUES (?, ?, ?, '[]', ?, ?, ?)
			ON CONFLICT (project_id, reference) DO UPDATE SET device_id = excluded.device_id, session_id = excluded.session_id`,
			newID(), projectID, ref, e.DeviceID, e.SessionID, iso(time.UnixMilli(e.Timestamp))); err != nil {
			return err
		}
	}
	return nil
}
