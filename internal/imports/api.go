package imports

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	// CopyErase sends a deletion to the team's own copies (export.Engine.Erase); nil: none
	CopyErase func(ctx context.Context, project int64, what, cond string, args []any, kinds []string) error
	DB        *sql.DB
	Events    store.EventStore
	Who       func(*http.Request) int64
	// App is the API, asked in-process to make imported links as the person importing
	App http.Handler
	// LinkBase is where links on this install's own address live, like https://example.com/l/
	LinkBase string
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/imports"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("admin", a.upload))
	mux.HandleFunc("DELETE "+p+"/{iid}", guard("admin", a.remove))
	mux.HandleFunc("GET "+p+"/{iid}/links.csv", guard("viewer", a.mapping))
}

func (a *API) importer(w http.ResponseWriter) store.Importer {
	im, ok := a.Events.(store.Importer)
	if !ok {
		send(w, 501, problem("not_available", "This event store cannot hold imported history."))
		return nil
	}
	return im
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, source, file_name, coalesce(from_date,''), coalesce(to_date,''), coalesce(cutover,''), rows, skipped, tables, created_at,
		status, coalesce(error, ''), kind, duplicates
		FROM web_imports WHERE project_id = ? ORDER BY created_at DESC`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Imports could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, src, file, from, to, cut, tables, created, status, errText, kind string
		var n, skipped, dups int64
		rows.Scan(&id, &src, &file, &from, &to, &cut, &n, &skipped, &tables, &created, &status, &errText, &kind, &dups)
		var ts []string
		json.Unmarshal([]byte(tables), &ts)
		out = append(out, map[string]any{"id": id, "source": src, "file_name": file, "from": from, "to": to, "cutover": cut, "rows": n, "skipped": skipped, "tables": ts, "created_at": created,
			"status": status, "error": errText, "kind": kind, "duplicates": dups})
	}
	send(w, 200, map[string]any{"imports": out})
}

func newID() string {
	b := make([]byte, 10)
	rand.Read(b)
	return "imp_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// upload reads the export, keeps only days before the project's own data begins (so nothing is
// counted twice), and stores them as one import.
func (a *API) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<30)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		send(w, 400, problem("invalid_upload", "Upload one file, up to 1 GB."))
		return
	}
	switch src := r.FormValue("source"); src {
	case "posthog", "mixpanel", "amplitude", "auto":
		a.uploadEvents(w, r, src)
		return
	case "bitly", "dub":
		a.uploadLinks(w, r, src)
		return
	}
	im := a.importer(w)
	if im == nil {
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		send(w, 400, problem("invalid_upload", "Pick the exported file."))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		send(w, 400, problem("invalid_upload", "The file could not be read."))
		return
	}
	source, parse := "plausible", Plausible
	if r.FormValue("source") == "ga4" {
		source, parse = "ga4", GA4
	}
	parsed, err := parse(hdr.Filename, data)
	if err != nil {
		send(w, 400, problem("invalid_upload", strings.ToUpper(err.Error()[:1])+err.Error()[1:]+"."))
		return
	}
	scope := store.Scope{ProjectID: pid(r), Environment: "production"}
	cut := time.Time{}
	if first, ok, err := im.FirstEventAt(r.Context(), scope); err == nil && ok {
		cut = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	}
	kept := parsed.Rows[:0]
	var from, to time.Time
	for _, row := range parsed.Rows {
		if !cut.IsZero() && !row.Date.Before(cut) {
			continue
		}
		kept = append(kept, row)
		if from.IsZero() || row.Date.Before(from) {
			from = row.Date
		}
		if row.Date.After(to) {
			to = row.Date
		}
	}
	if len(kept) == 0 {
		send(w, 400, problem("nothing_to_import", "Every day in this export is on or after "+cut.Format("2 Jan 2006")+", when your own data begins, so there is nothing to add."))
		return
	}
	id := newID()
	if err := im.AppendImported(r.Context(), scope, id, kept); err != nil {
		send(w, 500, problem("internal", "The history could not be stored."))
		return
	}
	tables, _ := json.Marshal(parsed.Tables)
	var by any
	if a.Who != nil {
		if u := a.Who(r); u > 0 {
			by = u
		}
	}
	var cutS any
	if !cut.IsZero() {
		cutS = cut.Format("2006-01-02")
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO web_imports (id, project_id, source, file_name, from_date, to_date, cutover, rows, skipped, tables, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, pid(r), source, hdr.Filename, from.Format("2006-01-02"), to.Format("2006-01-02"), cutS, len(kept), parsed.Skipped, string(tables), by); err != nil {
		im.DeleteImported(r.Context(), scope, id)
		send(w, 500, problem("internal", "The import could not be recorded."))
		return
	}
	send(w, 201, map[string]any{"id": id, "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"), "rows": len(kept), "left_out": len(parsed.Rows) - len(kept), "skipped": parsed.Skipped, "cutover": cutS})
}

func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	var kind, status string
	if a.DB.QueryRowContext(r.Context(), `SELECT kind, status FROM web_imports WHERE id = ? AND project_id = ?`, r.PathValue("iid"), pid(r)).Scan(&kind, &status) != nil {
		send(w, 404, problem("not_found", "That import does not exist."))
		return
	}
	if status == "running" {
		send(w, 409, problem("running", "This import is still running. Delete it once it finishes."))
		return
	}
	switch kind {
	case "events":
		ei, ok := a.Events.(store.EventImporter)
		if !ok {
			send(w, 501, problem("not_available", "This event store cannot hold imported events."))
			return
		}
		a.eraseCopy(r.Context(), pid(r), r.PathValue("iid"))
		if _, err := ei.DeleteImportedEvents(r.Context(), store.Scope{ProjectID: pid(r), Environment: "production"}, r.PathValue("iid")); err != nil {
			send(w, 500, problem("internal", "The imported events could not be removed."))
			return
		}
		a.DB.ExecContext(r.Context(), `DELETE FROM web_imports WHERE id = ?`, r.PathValue("iid"))
		send(w, 200, map[string]bool{"ok": true})
		return
	case "links":
		if err := a.removeLinks(r, r.PathValue("iid")); err != nil {
			send(w, 500, problem("internal", "The imported links could not be removed."))
			return
		}
		a.DB.ExecContext(r.Context(), `DELETE FROM web_imports WHERE id = ?`, r.PathValue("iid"))
		send(w, 200, map[string]bool{"ok": true})
		return
	}
	im := a.importer(w)
	if im == nil {
		return
	}
	if err := im.DeleteImported(r.Context(), store.Scope{ProjectID: pid(r), Environment: "production"}, r.PathValue("iid")); err != nil {
		send(w, 500, problem("internal", "The history could not be removed."))
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM web_imports WHERE id = ?`, r.PathValue("iid"))
	send(w, 200, map[string]bool{"ok": true})
}

// uploadEvents keeps the file on disk and imports it in the background; the list shows progress
func (a *API) uploadEvents(w http.ResponseWriter, r *http.Request, src string) {
	ei, ok := a.Events.(store.EventImporter)
	if !ok {
		send(w, 501, problem("not_available", "This event store cannot hold imported events."))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		send(w, 400, problem("invalid_upload", "Pick the file you exported."))
		return
	}
	defer f.Close()
	tmp, err := os.CreateTemp("", "import-*")
	if err != nil {
		send(w, 500, problem("internal", "The file could not be kept."))
		return
	}
	if _, err := io.Copy(tmp, f); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		send(w, 400, problem("invalid_upload", "The file could not be read."))
		return
	}
	tmp.Close()
	scope := store.Scope{ProjectID: pid(r), Environment: "production"}
	// overlap: by default only what happened before your own data begins
	var cut time.Time
	if c := r.FormValue("cutover"); c != "" {
		if cut, err = time.Parse("2006-01-02", c); err != nil {
			os.Remove(tmp.Name())
			send(w, 400, map[string]any{"code": "invalid_cutover", "message": "The cut-over date is not a date.", "field": "cutover"})
			return
		}
	} else if first, ok, err := ei.NativeStart(r.Context(), scope); err == nil && ok {
		cut = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	}
	if src == "auto" {
		src = ""
	}
	id := newID()
	var by any
	if a.Who != nil {
		if u := a.Who(r); u > 0 {
			by = u
		}
	}
	var cutS any
	if !cut.IsZero() {
		cutS = cut.Format("2006-01-02")
	}
	label := src
	if label == "" {
		label = "auto"
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO web_imports (id, project_id, source, file_name, cutover, tables, created_by, status, kind) VALUES (?, ?, ?, ?, ?, '["events"]', ?, 'running', 'events')`,
		id, pid(r), label, hdr.Filename, cutS, by); err != nil {
		os.Remove(tmp.Name())
		send(w, 500, problem("internal", "The import could not be recorded."))
		return
	}
	go func() {
		defer os.Remove(tmp.Name())
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
		defer cancel()
		res, err := runEvents(ctx, ei, eventJob{ID: id, Source: src, Path: tmp.Name(), Scope: scope, Cutover: cut}, func(p result) {
			a.DB.ExecContext(ctx, `UPDATE web_imports SET rows = ?, duplicates = ? WHERE id = ?`, p.rows, p.duplicates, id)
		})
		finished := time.Now().UTC().Format(time.RFC3339Nano)
		if err != nil {
			logErr(id, err)
			// nothing half-done is left behind, here or in the copy
			a.eraseCopy(context.Background(), scope.ProjectID, id)
			ei.DeleteImportedEvents(context.Background(), scope, id)
			msg := err.Error()
			if len(msg) > 300 {
				msg = msg[:300]
			}
			a.DB.ExecContext(context.Background(), `UPDATE web_imports SET status = 'failed', error = ?, rows = 0, finished_at = ? WHERE id = ?`, msg, finished, id)
			return
		}
		var from, to any
		if !res.from.IsZero() {
			from, to = res.from.Format("2006-01-02"), res.to.Format("2006-01-02")
		}
		srcName := src
		if srcName == "" {
			srcName = "auto"
		}
		a.DB.ExecContext(context.Background(), `UPDATE web_imports SET status = 'done', rows = ?, skipped = ?, duplicates = ?, from_date = ?, to_date = ?, finished_at = ?,
			error = CASE WHEN ? > 0 THEN ? ELSE NULL END WHERE id = ?`,
			res.rows, res.skipped, res.duplicates, from, to, finished, res.late, fmt.Sprintf("%d events on or after %s were left out: your own data covers those days.", res.late, cut.Format("2 Jan 2006")), id)
		slog.Info("audit", "action", "import_done", "import", id, "source", srcName, "project_id", scope.ProjectID, "rows", res.rows, "duplicates", res.duplicates, "skipped", res.skipped, "late", res.late)
	}()
	send(w, 202, map[string]any{"id": id, "status": "running", "cutover": cutS})
}

// eraseCopy: an undone import leaves the team's copy too
func (a *API) eraseCopy(ctx context.Context, project int64, importID string) {
	if a.CopyErase == nil {
		return
	}
	a.CopyErase(ctx, project, "Imported events", `project_id = ? AND environment = 'production' AND starts_with(lib, 'import:') AND lib_version = ?`,
		[]any{uint64(project), importID}, []string{"events"})
}
