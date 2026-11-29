// Package migrate holds the embedded SQL migrations for every store (PRD 32.4) and one runner.
//
// Files are immutable once released. A migration is recorded only after every statement in it
// succeeds; a failure names the file and the instance does not start (SH-10).
package migrate

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed sqlite/*.sql duckdb/*.sql
var files embed.FS

// Run applies the pending migrations in dir ("sqlite" or "duckdb") to db and returns the names applied.
func Run(ctx context.Context, db *sql.DB, dir string) ([]string, error) {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name VARCHAR PRIMARY KEY, applied_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		return nil, fmt.Errorf("migrations table: %w", err)
	}
	done := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		done[n] = true
	}
	rows.Close()

	names, err := fs.Glob(files, dir+"/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var applied []string
	for _, path := range names {
		name := strings.TrimPrefix(path, dir+"/")
		if done[name] {
			continue
		}
		body, _ := files.ReadFile(path)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return applied, err
		}
		for _, stmt := range Statements(string(body)) {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				tx.Rollback()
				return applied, fmt.Errorf("migration %s/%s failed: %w", dir, name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES (?)`, name); err != nil {
			tx.Rollback()
			return applied, err
		}
		if err := tx.Commit(); err != nil {
			return applied, fmt.Errorf("migration %s/%s failed to commit: %w", dir, name, err)
		}
		applied = append(applied, dir+"/"+name)
	}
	return applied, nil
}

// Known lists the migration names this binary carries for dir, for the schema-version check.
func Known(dir string) []string {
	names, _ := fs.Glob(files, dir+"/*.sql")
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, strings.TrimPrefix(n, dir+"/"))
	}
	sort.Strings(out)
	return out
}

// Statements splits a file on semicolons at line ends, dropping comment-only pieces.
func Statements(sqlText string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(sqlText, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "--") && cur.Len() == 0 {
			continue
		}
		cur.WriteString(line)
		cur.WriteString("\n")
		if strings.HasSuffix(t, ";") {
			s := strings.TrimSpace(cur.String())
			if s != ";" {
				out = append(out, strings.TrimSuffix(s, ";"))
			}
			cur.Reset()
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}
