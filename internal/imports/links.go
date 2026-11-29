package imports

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * Short links from Bitly and Dub (PRD v0.2 importers)
 *
 *   file      the CSV each one exports; headers are matched by
 *             meaning (Long URL, Destination URL, Bitlink, Short
 *             link, Domain and Key, Title, Tags), not position
 *   address   a link on your own domain that is live here keeps
 *             its exact address, so moving the domain's DNS keeps
 *             printed links working; others keep their name on
 *             this install's address when it is free, or get a
 *             new one; the mapping is a download
 *   rules     every link is made through the same API as the Links
 *             page, as you: slug, domain and safety checks apply
 *   undo      deleting the import deletes the links it made
 * ───────────────────────────────────────────────────────── */

type linkRow struct {
	Destination, Short, Domain, Slug, Title string
	Tags                                    []string
}

var linkHeads = map[string][]string{
	"destination": {"long url", "long_url", "destination url", "destination", "url", "target", "original url"},
	"short":       {"bitlink", "short link", "short_link", "shortlink", "short url", "link", "custom bitlinks"},
	"domain":      {"domain"},
	"key":         {"key", "slug", "back-half", "back half"},
	"title":       {"title", "name"},
	"tags":        {"tags", "tag"},
}

func parseLinks(data []byte) ([]linkRow, int, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if err != nil {
		return nil, 0, fmt.Errorf("the file is not a CSV export")
	}
	col := map[string]int{}
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(h))
		for k, names := range linkHeads {
			for _, n := range names {
				if h == n {
					if _, taken := col[k]; !taken {
						col[k] = i
					}
				}
			}
		}
	}
	if _, ok := col["destination"]; !ok {
		return nil, 0, fmt.Errorf("no column for where links go (Long URL or Destination URL)")
	}
	get := func(row []string, k string) string {
		if i, ok := col[k]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	var out []linkRow
	skipped := 0
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			skipped++
			continue
		}
		l := linkRow{Destination: get(row, "destination"), Short: get(row, "short"), Title: get(row, "title"), Domain: strings.ToLower(get(row, "domain")), Slug: get(row, "key")}
		if l.Destination == "" {
			skipped++
			continue
		}
		if l.Short != "" && (l.Domain == "" || l.Slug == "") {
			s := l.Short
			if !strings.Contains(s, "://") {
				s = "https://" + s
			}
			if u, err := url.Parse(s); err == nil {
				if l.Domain == "" {
					l.Domain = strings.ToLower(u.Hostname())
				}
				if l.Slug == "" {
					l.Slug = strings.Trim(u.Path, "/")
				}
			}
		}
		if l.Short == "" && l.Domain != "" && l.Slug != "" {
			l.Short = "https://" + l.Domain + "/" + l.Slug
		}
		for _, t := range strings.FieldsFunc(get(row, "tags"), func(r rune) bool { return r == ',' || r == ';' || r == '|' }) {
			if t = strings.TrimSpace(t); t != "" && len(l.Tags) < 10 {
				l.Tags = append(l.Tags, t)
			}
		}
		out = append(out, l)
		if len(out) > 20000 {
			return nil, 0, fmt.Errorf("that is more than 20,000 links; split the file")
		}
	}
	if len(out) == 0 {
		return nil, skipped, fmt.Errorf("no links were found in this file")
	}
	return out, skipped, nil
}

// call runs one API request in-process as the person who uploaded
func (a *API) call(r *http.Request, method, path string, body any) (int, []byte) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(context.Background(), method, path, rd)
	for _, h := range []string{"Cookie", "Authorization"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.RemoteAddr = r.RemoteAddr
	rec := httptest.NewRecorder()
	a.App.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (a *API) uploadLinks(w http.ResponseWriter, r *http.Request, src string) {
	if a.App == nil {
		send(w, 501, problem("not_available", "Links cannot be imported on this install."))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		send(w, 400, problem("invalid_upload", "Pick the CSV you exported."))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 50<<20))
	if err != nil {
		send(w, 400, problem("invalid_upload", "The file could not be read."))
		return
	}
	rows, skipped, err := parseLinks(data)
	if err != nil {
		send(w, 400, problem("invalid_upload", strings.ToUpper(err.Error()[:1])+err.Error()[1:]+"."))
		return
	}
	id := newID()
	var by any
	if a.Who != nil {
		if u := a.Who(r); u > 0 {
			by = u
		}
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO web_imports (id, project_id, source, file_name, tables, created_by, status, kind, skipped) VALUES (?, ?, ?, ?, '["links"]', ?, 'running', 'links', ?)`,
		id, pid(r), src, hdr.Filename, by, skipped); err != nil {
		send(w, 500, problem("internal", "The import could not be recorded."))
		return
	}
	p := pid(r)
	// a copy of who asked, for the background work
	asker := r.Clone(context.Background())
	go func() {
		made, kept, failed := 0, 0, 0
		var firstErr string
		for i, l := range rows {
			body := map[string]any{"destination": l.Destination}
			if l.Title != "" {
				body["title"] = l.Title
			}
			if len(l.Tags) > 0 {
				body["tags"] = l.Tags
			}
			try := func(domain, slug string) (string, bool) {
				b := map[string]any{}
				for k, v := range body {
					b[k] = v
				}
				if domain != "" {
					b["domain"] = domain
				}
				if slug != "" {
					b["slug"] = slug
				}
				code, out := a.call(asker, "POST", fmt.Sprintf("/api/projects/%d/links", p), b)
				if code >= 300 {
					var e struct {
						Message string `json:"message"`
					}
					json.Unmarshal(out, &e)
					if firstErr == "" {
						firstErr = e.Message
					}
					return "", false
				}
				var link struct {
					ID string `json:"id"`
				}
				json.Unmarshal(out, &link)
				return link.ID, link.ID != ""
			}
			// the same address on your own live domain; else the same name here; else a new one
			linkID, ok, sameName := "", false, false
			if l.Domain != "" && l.Slug != "" {
				if linkID, ok = try(l.Domain, l.Slug); ok {
					sameName = true
				}
			}
			if !ok && l.Slug != "" {
				if linkID, ok = try("", l.Slug); ok {
					sameName = true
				}
			}
			if !ok {
				linkID, ok = try("", "")
			}
			if !ok {
				failed++
			} else {
				made++
				if sameName {
					kept++
				}
				a.DB.Exec(`INSERT INTO import_links (import_id, link_id, original, kept_name) VALUES (?, ?, ?, ?)`, id, linkID, l.Short, sameName)
			}
			if i%50 == 0 {
				a.DB.Exec(`UPDATE web_imports SET rows = ? WHERE id = ?`, made, id)
			}
		}
		note := fmt.Sprintf("%d kept their name, %d got a new one.", kept, made-kept)
		if failed > 0 {
			note += fmt.Sprintf(" %d could not be made: %s", failed, firstErr)
		}
		status := "done"
		if made == 0 {
			status = "failed"
		}
		a.DB.Exec(`UPDATE web_imports SET status = ?, rows = ?, skipped = skipped + ?, error = ?, finished_at = ? WHERE id = ?`, status, made, failed, note, time.Now().UTC().Format(time.RFC3339Nano), id)
		slog.Info("audit", "action", "import_done", "import", id, "source", src, "project_id", p, "links", made, "kept_name", kept, "failed", failed)
	}()
	send(w, 202, map[string]any{"id": id, "status": "running", "links": len(rows)})
}

// removeLinks deletes the links one import made, through the Links API (so their names are held)
func (a *API) removeLinks(r *http.Request, id string) error {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT link_id FROM import_links WHERE import_id = ?`, id)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var l string
		rows.Scan(&l)
		ids = append(ids, l)
	}
	rows.Close()
	for _, l := range ids {
		a.call(r, "DELETE", fmt.Sprintf("/api/projects/%d/links/%s", pid(r), l), nil)
	}
	return nil
}

// mapping: old address to new, as a CSV
func (a *API) mapping(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT m.original, l.domain, l.slug, l.destination, m.kept_name FROM import_links m
		JOIN web_imports i ON i.id = m.import_id JOIN links l ON l.id = m.link_id WHERE m.import_id = ? AND i.project_id = ? ORDER BY m.rowid`, r.PathValue("iid"), pid(r))
	if err != nil {
		send(w, 500, problem("internal", "The mapping could not be read."))
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-links.csv"`, r.PathValue("iid")))
	cw := csv.NewWriter(w)
	cw.Write([]string{"old_address", "new_address", "destination", "kept_name"})
	for rows.Next() {
		var orig, domain, slug, dest string
		var kept bool
		rows.Scan(&orig, &domain, &slug, &dest, &kept)
		addr := a.LinkBase + slug
		if domain != "" {
			addr = "https://" + domain + "/" + slug
		}
		cw.Write([]string{orig, addr, dest, fmt.Sprint(kept)})
	}
	cw.Flush()
}
