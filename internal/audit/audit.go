// Package audit keeps the audit log (security PRD 9.1, B15). Code already writes audit events as
// slog records named "audit" (slog.Info("audit", "action", …)); this handler also writes each one to
// audit_log, a hash-chained, append-only table, and Ship copies new rows off the server every hour,
// so someone who gets onto the box can't quietly erase what they did.
package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// Handler passes every record on, and keeps the audit ones.
type Handler struct {
	next  slog.Handler
	db    *sql.DB
	mu    *sync.Mutex
	attrs []slog.Attr
}

func NewHandler(next slog.Handler, db *sql.DB) *Handler {
	return &Handler{next: next, db: db, mu: &sync.Mutex{}}
}

// Enabled lets Info and above through even when the printed log is quieter: audit records are kept regardless.
func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelInfo || h.next.Enabled(ctx, l)
}

func (h *Handler) WithAttrs(a []slog.Attr) slog.Handler {
	return &Handler{next: h.next.WithAttrs(a), db: h.db, mu: h.mu, attrs: append(append([]slog.Attr{}, h.attrs...), a...)}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{next: h.next.WithGroup(name), db: h.db, mu: h.mu, attrs: h.attrs}
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if h.next.Enabled(ctx, r.Level) {
		err = h.next.Handle(ctx, r)
	}
	if r.Message == "audit" && h.db != nil {
		detail := map[string]any{}
		action := ""
		var uid any
		take := func(a slog.Attr) bool {
			switch a.Key {
			case "action":
				action = a.Value.String()
			case "user_id":
				uid = a.Value.Any()
			default:
				detail[a.Key] = a.Value.Any()
			}
			return true
		}
		for _, a := range h.attrs {
			take(a)
		}
		r.Attrs(take)
		if action == "" {
			action = "unnamed"
		}
		h.write(r.Time, action, uid, detail)
	}
	return err
}

func (h *Handler) write(at time.Time, action string, uid any, detail map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	js, _ := json.Marshal(detail)
	ts := at.UTC().Format(time.RFC3339Nano)
	var prev string
	h.db.QueryRow(`SELECT hash FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&prev)
	sum := sha256.Sum256([]byte(prev + "|" + ts + "|" + action + "|" + toString(uid) + "|" + string(js)))
	hash := hex.EncodeToString(sum[:])
	h.db.Exec(`INSERT INTO audit_log (at, action, user_id, detail, prev_hash, hash) VALUES (?, ?, ?, ?, ?, ?)`, ts, action, uid, string(js), prev, hash)
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Verify walks the chain and returns the id of the first row that doesn't fit, or 0 when all do.
func Verify(ctx context.Context, db *sql.DB) (int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, at, action, user_id, detail, prev_hash, hash FROM audit_log ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	prev := ""
	for rows.Next() {
		var id int64
		var at, action, detail, p, hash string
		var uid sql.NullInt64
		if err := rows.Scan(&id, &at, &action, &uid, &detail, &p, &hash); err != nil {
			return 0, err
		}
		var u any
		if uid.Valid {
			u = uid.Int64
		}
		sum := sha256.Sum256([]byte(prev + "|" + at + "|" + action + "|" + toString(u) + "|" + detail))
		if p != prev || hex.EncodeToString(sum[:]) != hash {
			return id, nil
		}
		prev = hash
	}
	return 0, rows.Err()
}
