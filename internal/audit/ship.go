package audit

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// Put stores one object off the server (the backup bucket: an age-encrypted file under audit/).
type Put func(ctx context.Context, name string, body []byte) error

// Ship copies rows not yet shipped off the server every hour, as JSON lines, one object per hour.
// The last shipped id is kept in instance_state. Without a place to put them it does nothing.
func Ship(ctx context.Context, db *sql.DB, put Put) {
	if put == nil {
		return
	}
	once := func() {
		var since int64
		var v string
		if db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'audit_shipped'`).Scan(&v) == nil {
			fmt.Sscan(v, &since)
		}
		rows, err := db.QueryContext(ctx, `SELECT id, at, action, user_id, detail, prev_hash, hash FROM audit_log WHERE id > ? ORDER BY id LIMIT 50000`, since)
		if err != nil {
			return
		}
		var buf bytes.Buffer
		last := since
		for rows.Next() {
			var id int64
			var at, action, detail, prev, hash string
			var uid sql.NullInt64
			rows.Scan(&id, &at, &action, &uid, &detail, &prev, &hash)
			line, _ := json.Marshal(map[string]any{"id": id, "at": at, "action": action, "user_id": uid.Int64, "detail": json.RawMessage(detail), "prev_hash": prev, "hash": hash})
			buf.Write(line)
			buf.WriteByte('\n')
			last = id
		}
		rows.Close()
		if last == since {
			return
		}
		name := fmt.Sprintf("audit/%s-%d-%d.jsonl.age", time.Now().UTC().Format("2006-01-02T15"), since+1, last)
		if err := put(ctx, name, buf.Bytes()); err != nil {
			slog.Error("audit: shipping off the server failed", "err", err)
			return
		}
		db.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES ('audit_shipped', ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			fmt.Sprint(last), time.Now().UTC().Format(time.RFC3339Nano))
	}
	once()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			once()
		}
	}
}
