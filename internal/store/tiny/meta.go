// Package tiny is the one-process backend (PRD 32.6): SQLite for configuration and identity,
// embedded DuckDB for events, an append-only batch log, an in-process queue, and the disk for
// blobs. Everything lives under one data directory, so a backup is a copy and an uninstall a delete.
package tiny

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"

	"github.com/clearlookhq/clearlook/internal/migrate"
	_ "modernc.org/sqlite"
)

// Meta is the SQLite MetaStore.
type Meta struct {
	db *sql.DB
}

// OpenMeta opens meta.db with the PRD 32.6.2 settings and applies pending migrations.
func OpenMeta(ctx context.Context, dir string) (*Meta, []string, error) {
	// FULL sync for configuration: it cannot be rebuilt from anything else
	dsn := "file:" + filepath.Join(dir, "meta.db") +
		"?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(ON)&_pragma=cache_size(-16000)&_pragma=temp_store(MEMORY)&_txlock=immediate"
	registerCalm()
	db, err := sql.Open(calmName, dsn) // calm.go: request cancellation never reaches SQLite
	if err != nil {
		return nil, nil, err
	}
	// SQLite has one writer at a time; a small pool, with immediate transactions so writers queue
	// on the lock instead of failing mid-transaction
	db.SetMaxOpenConns(4)
	if err := db.PingContext(ctx); err != nil {
		return nil, nil, fmt.Errorf("open meta.db: %w", err)
	}
	applied, err := migrate.Run(ctx, db, "sqlite")
	if err != nil {
		db.Close()
		return nil, applied, err
	}
	return &Meta{db: db}, applied, nil
}

func (m *Meta) DB() *sql.DB     { return m.db }
func (m *Meta) Dialect() string { return "sqlite" }
func (m *Meta) Close() error    { return m.db.Close() }

// Tx runs fn in one transaction, committing when it returns nil.
func (m *Meta) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
