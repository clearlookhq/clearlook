package tlsauto

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"strings"
	"time"

	"github.com/caddyserver/certmagic"
)

// Storage keeps CertMagic's files in meta.db (tables tls_store and tls_locks), so a backup of the
// data directory carries the certificates and the ACME account.
type Storage struct{ DB *sql.DB }

var _ certmagic.Storage = (*Storage)(nil)

const stamp = "2006-01-02T15:04:05.000Z"

func (s *Storage) Store(ctx context.Context, key string, value []byte) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO tls_store (key, value, modified) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, modified = excluded.modified`, key, value, time.Now().UTC().Format(stamp))
	return err
}

func (s *Storage) Load(ctx context.Context, key string) ([]byte, error) {
	var v []byte
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM tls_store WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fs.ErrNotExist
	}
	return v, err
}

// like escapes LIKE wildcards so a key prefix matches literally
func like(prefix string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(prefix) + "/%"
}

func (s *Storage) Delete(ctx context.Context, key string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tls_store WHERE key = ? OR key LIKE ? ESCAPE '\'`, key, like(key))
	return err
}

func (s *Storage) Exists(ctx context.Context, key string) bool {
	var one int
	return s.DB.QueryRowContext(ctx, `SELECT 1 FROM tls_store WHERE key = ? OR key LIKE ? ESCAPE '\' LIMIT 1`, key, like(key)).Scan(&one) == nil
}

func (s *Storage) List(ctx context.Context, prefix string, recursive bool) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key FROM tls_store WHERE key LIKE ? ESCAPE '\' ORDER BY key`, like(prefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []string
	for rows.Next() {
		var k string
		rows.Scan(&k)
		if !recursive {
			rest := strings.TrimPrefix(k, prefix+"/")
			k = prefix + "/" + strings.SplitN(rest, "/", 2)[0]
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return nil, fs.ErrNotExist
	}
	return out, nil
}

func (s *Storage) Stat(ctx context.Context, key string) (certmagic.KeyInfo, error) {
	var size int64
	var mod string
	err := s.DB.QueryRowContext(ctx, `SELECT length(value), modified FROM tls_store WHERE key = ?`, key).Scan(&size, &mod)
	if err == nil {
		t, _ := time.Parse(stamp, mod)
		return certmagic.KeyInfo{Key: key, Modified: t, Size: size, IsTerminal: true}, nil
	}
	if s.Exists(ctx, key) {
		return certmagic.KeyInfo{Key: key, IsTerminal: false}, nil
	}
	return certmagic.KeyInfo{}, fs.ErrNotExist
}

// Lock: a row with an expiry. One process owns meta.db in tiny mode, so this mostly guards
// concurrent goroutines; a stale lock (crash) expires after two minutes.
func (s *Storage) Lock(ctx context.Context, name string) error {
	for {
		now := time.Now().UTC()
		s.DB.ExecContext(ctx, `DELETE FROM tls_locks WHERE name = ? AND expires < ?`, name, now.Format(stamp))
		res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO tls_locks (name, expires) VALUES (?, ?)`, name, now.Add(2*time.Minute).Format(stamp))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (s *Storage) Unlock(ctx context.Context, name string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tls_locks WHERE name = ?`, name)
	return err
}

func (s *Storage) String() string { return "meta.db" }
