package admin

// "Export my data" (PRD 34.4.5, RP-30): one zip with everything a team holds, so leaving (or
// keeping a copy) never needs us. Settings and configuration as JSON lines, one file per table;
// events, error events, uptime results and the rest of the event store as gzipped CSV, one file
// per table and project. Secrets never leave: sealed values, key and token hashes and passwords
// are dropped. Replay recordings stay behind (their list does not); the README says so.

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

const exportLife = 7 * 24 * time.Hour

// tables never exported: internal bookkeeping, or nothing but secrets
var exportSkip = map[string]bool{"batch_log_index": true, "site_connect_codes": true, "issue_hashes": true, "ingested_batches": true}

// columns never exported, whatever the table
var secretCol = regexp.MustCompile(`(^|_)(hash|enc|secret|token|password)(_|$)|^key_hash$|_enc$`)

func (a *API) exportsDir() string { return filepath.Join(a.DataDir, "exports") }

func (a *API) startExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	oid := intPath(r, "oid")
	who := a.who(r)
	if role := auth.OrgRole(ctx, a.db(), who, oid); role != "owner" && role != "admin" {
		send(w, 403, bad("forbidden", "Only an owner or admin can export the team's data."))
		return
	}
	if a.DataDir == "" {
		send(w, 501, bad("not_available", "Exports are not set up on this server."))
		return
	}
	var running int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM data_exports WHERE organisation_id = ? AND status = 'running'`, oid).Scan(&running)
	if running > 0 {
		send(w, 409, bad("export_running", "An export is already being made. It shows here when it's ready."))
		return
	}
	id := "exp_" + strings.ToLower(auth.Token(10))
	var by any
	if who.UserID != 0 {
		by = who.UserID
	}
	if _, err := a.db().ExecContext(ctx, `INSERT INTO data_exports (id, organisation_id, requested_by, expires_at) VALUES (?, ?, ?, ?)`,
		id, oid, by, now0().Add(exportLife).Format(time.RFC3339Nano)); err != nil {
		send(w, 500, bad("internal", "The export could not be started."))
		return
	}
	audit("export_started", "organisation_id", oid, "user_id", who.UserID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		a.sweepExports(ctx)
		size, err := a.writeExport(ctx, oid, id)
		if err != nil {
			slog.Error("export", "id", id, "err", err)
			os.Remove(filepath.Join(a.exportsDir(), id+".zip"))
			a.db().ExecContext(ctx, `UPDATE data_exports SET status = 'failed', error = ?, finished_at = ? WHERE id = ?`, "The export could not be made. Try again.", now0().Format(time.RFC3339Nano), id)
			return
		}
		a.db().ExecContext(ctx, `UPDATE data_exports SET status = 'done', bytes = ?, finished_at = ? WHERE id = ?`, size, now0().Format(time.RFC3339Nano), id)
	}()
	send(w, 202, map[string]any{"id": id, "status": "running"})
}

func (a *API) listExports(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	oid := intPath(r, "oid")
	if role := auth.OrgRole(ctx, a.db(), a.who(r), oid); role != "owner" && role != "admin" {
		send(w, 403, bad("forbidden", "Only an owner or admin can see exports."))
		return
	}
	rows, err := a.db().QueryContext(ctx, `SELECT e.id, e.status, e.bytes, coalesce(e.error, ''), e.created_at, coalesce(e.finished_at, ''), e.expires_at, coalesce(u.name, u.email, '')
		FROM data_exports e LEFT JOIN users u ON u.id = e.requested_by WHERE e.organisation_id = ? AND e.expires_at > ? ORDER BY e.created_at DESC LIMIT 10`, oid, now0().Format(time.RFC3339Nano))
	if err != nil {
		send(w, 500, bad("internal", "Exports could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, status, errText, created, finished, expires, by string
		var size int64
		rows.Scan(&id, &status, &size, &errText, &created, &finished, &expires, &by)
		out = append(out, map[string]any{"id": id, "status": status, "bytes": size, "error": errText, "created_at": created, "finished_at": finished, "expires_at": expires, "by": by})
	}
	send(w, 200, map[string]any{"exports": out})
}

func (a *API) downloadExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	oid := intPath(r, "oid")
	if role := auth.OrgRole(ctx, a.db(), a.who(r), oid); role != "owner" && role != "admin" {
		send(w, 403, bad("forbidden", "Only an owner or admin can download exports."))
		return
	}
	id := r.PathValue("eid")
	var status, created string
	if a.db().QueryRowContext(ctx, `SELECT status, created_at FROM data_exports WHERE id = ? AND organisation_id = ? AND expires_at > ?`, id, oid, now0().Format(time.RFC3339Nano)).Scan(&status, &created) != nil || status != "done" {
		send(w, 404, bad("not_found", "That export has expired or is not ready."))
		return
	}
	f, err := os.Open(filepath.Join(a.exportsDir(), id+".zip"))
	if err != nil {
		send(w, 404, bad("not_found", "That export has expired."))
		return
	}
	defer f.Close()
	audit("export_downloaded", "organisation_id", oid, "user_id", a.who(r).UserID)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="export-%s.zip"`, created[:10]))
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// sweepExports deletes expired zips.
func (a *API) sweepExports(ctx context.Context) {
	rows, err := a.db().QueryContext(ctx, `SELECT id FROM data_exports WHERE expires_at <= ?`, now0().Format(time.RFC3339Nano))
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		os.Remove(filepath.Join(a.exportsDir(), id+".zip"))
		a.db().ExecContext(ctx, `DELETE FROM data_exports WHERE id = ?`, id)
	}
}

// writeExport makes <data-dir>/exports/<id>.zip and returns its size.
func (a *API) writeExport(ctx context.Context, oid int64, id string) (int64, error) {
	if err := os.MkdirAll(a.exportsDir(), 0o750); err != nil {
		return 0, err
	}
	work, err := os.MkdirTemp(a.exportsDir(), id+"-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(a.exportsDir(), id+".zip")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(out)
	fail := func(err error) (int64, error) { zw.Close(); out.Close(); return 0, err }

	var projects []int64
	rows, err := a.db().QueryContext(ctx, `SELECT id FROM projects WHERE organisation_id = ? ORDER BY id`, oid)
	if err != nil {
		return fail(err)
	}
	for rows.Next() {
		var p int64
		rows.Scan(&p)
		projects = append(projects, p)
	}
	rows.Close()
	in := "0"
	if len(projects) > 0 {
		in = strings.Trim(strings.Join(strings.Fields(fmt.Sprint(projects)), ","), "[]")
	}

	var files []string
	// the team, its people and its projects
	if err := a.jsonLines(ctx, zw, "team/organisation.jsonl", `SELECT id, name, slug, data_region, settings, created_at FROM organisations WHERE id = ?`, oid); err != nil {
		return fail(err)
	}
	if err := a.jsonLines(ctx, zw, "team/members.jsonl", `SELECT u.email, u.name, r.name AS role, m.created_at AS joined_at FROM memberships m
		JOIN users u ON u.id = m.user_id JOIN roles r ON r.id = m.role_id WHERE m.organisation_id = ? ORDER BY u.email`, oid); err != nil {
		return fail(err)
	}
	files = append(files, "team/organisation.jsonl", "team/members.jsonl")
	pcols, _ := a.safeColumns(ctx, "projects")
	if err := a.jsonLines(ctx, zw, "settings/projects.jsonl", `SELECT `+strings.Join(pcols, ", ")+` FROM projects WHERE organisation_id = ?`, oid); err != nil {
		return fail(err)
	}
	files = append(files, "settings/projects.jsonl")

	// every settings table that belongs to a project
	tables, err := a.projectTables(ctx)
	if err != nil {
		return fail(err)
	}
	for _, t := range tables {
		cols, err := a.safeColumns(ctx, t)
		if err != nil || len(cols) == 0 {
			continue
		}
		name := "settings/" + t + ".jsonl"
		if err := a.jsonLines(ctx, zw, name, `SELECT `+strings.Join(cols, ", ")+` FROM "`+t+`" WHERE project_id IN (`+in+`)`); err != nil {
			return fail(err)
		}
		files = append(files, name)
	}

	// the event store, as CSV
	if ev, ok := a.Events.(interface{ DB() *sql.DB }); ok && ev.DB() != nil && len(projects) > 0 {
		duck := ev.DB()
		for _, t := range []string{"events", "error_events", "uptime_checks", "heatmap_events", "replay_chunks", "imported_daily", "user_aliases", "device_links", "cohort_members"} {
			var has int
			if duck.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = ? AND column_name = 'project_id'`, t).Scan(&has); has == 0 {
				continue
			}
			for _, p := range projects {
				var n int64
				duck.QueryRowContext(ctx, `SELECT count(*) FROM "`+t+`" WHERE project_id = ?`, p).Scan(&n)
				if n == 0 {
					continue
				}
				tmp := filepath.Join(work, fmt.Sprintf("%s-%d.csv.gz", t, p))
				q := fmt.Sprintf(`COPY (SELECT * FROM "%s" WHERE project_id = %d) TO '%s' (FORMAT csv, HEADER, COMPRESSION gzip)`, t, p, strings.ReplaceAll(tmp, "'", "''"))
				if _, err := duck.ExecContext(ctx, q); err != nil {
					return fail(fmt.Errorf("%s: %w", t, err))
				}
				name := fmt.Sprintf("events/project-%d/%s.csv.gz", p, t)
				if err := addFile(zw, name, tmp); err != nil {
					return fail(err)
				}
				os.Remove(tmp)
				files = append(files, name)
			}
		}
	}

	readme, _ := zw.Create("README.txt")
	fmt.Fprintf(readme, "Everything your team holds, exported %s.\n\n", now0().Format("2 January 2006 15:04 UTC"))
	fmt.Fprint(readme, "team/       the team and its people\nsettings/   one JSON object per line, one file per table: projects, monitors, status pages,\n            links, dashboards, insights, goals, alerts and the rest\nevents/     per project: events, error events, uptime results and more, as gzipped CSV\n\n")
	fmt.Fprint(readme, "Left out on purpose: passwords, keys, tokens and other secrets (only their names and\nprefixes are here), and replay recordings themselves (their list is in settings/).\n\nFiles:\n")
	for _, f := range files {
		fmt.Fprintf(readme, "  %s\n", f)
	}
	if err := zw.Close(); err != nil {
		out.Close()
		return 0, err
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// projectTables: settings tables with a project_id column, minus internal ones
func (a *API) projectTables(ctx context.Context) ([]string, error) {
	rows, err := a.db().QueryContext(ctx, `SELECT m.name FROM sqlite_master m WHERE m.type = 'table'
		AND EXISTS (SELECT 1 FROM pragma_table_info(m.name) p WHERE p.name = 'project_id') ORDER BY m.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		rows.Scan(&t)
		if !exportSkip[t] {
			out = append(out, t)
		}
	}
	return out, nil
}

// safeColumns: a table's columns without secrets or binary blobs
func (a *API) safeColumns(ctx context.Context, table string) ([]string, error) {
	rows, err := a.db().QueryContext(ctx, `SELECT name, upper(type) FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name, typ string
		rows.Scan(&name, &typ)
		if typ == "BLOB" || secretCol.MatchString(name) {
			continue
		}
		cols = append(cols, `"`+name+`"`)
	}
	return cols, nil
}

// jsonLines writes a query's rows as one JSON object per line; JSON text columns stay JSON.
func (a *API) jsonLines(ctx context.Context, zw *zip.Writer, name, q string, args ...any) error {
	rows, err := a.db().QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	f, err := zw.Create(name)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		obj := make(map[string]any, len(cols))
		for i, c := range cols {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			if s, ok := v.(string); ok && len(s) > 1 && (s[0] == '{' || s[0] == '[') && json.Valid([]byte(s)) {
				v = json.RawMessage(s)
			}
			obj[c] = v
		}
		if err := enc.Encode(obj); err != nil {
			return err
		}
	}
	return rows.Err()
}

func addFile(zw *zip.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store}) // already gzipped
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

func now0() time.Time { return time.Now().UTC() }
