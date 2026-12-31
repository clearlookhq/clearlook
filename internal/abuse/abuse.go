// Package abuse is the operator's queue for reports about what teams publish on the shared
// instance (PRD 34.4.7): short links and status pages. Reports come in through the public form
// (internal/links, /_pl/report); here the operator takes a link or page down, suspends a team,
// dismisses a report, or undoes any of those. Every action is logged, recorded on the reports, and
// emailed to the team's owners.
package abuse

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
)

type Service struct {
	DB      *sql.DB
	Mail    notify.SMTP
	BaseURL string
	Who     func(*http.Request) *auth.Who
	// after a change, what is served must follow at once
	LinkChanged func(ctx context.Context, linkID string)
	PageChanged func(ctx context.Context, projectID int64)
	TeamChanged func(ctx context.Context, orgID int64)
	// Screens and Decide run destination screening's queue (Deep Links DL-41); nil hides it
	Screens func(ctx context.Context, state string) (any, error)
	Decide  func(ctx context.Context, site, action string, by int64) (int, error)
	now     func() time.Time
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// Mount: instance admins only.
func (s *Service) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return person(func(w http.ResponseWriter, r *http.Request) {
			if u := s.Who(r); u == nil || !u.Admin {
				send(w, 403, problem("forbidden", "Only the person who runs this server can see abuse reports."))
				return
			}
			h(w, r)
		})
	}
	mux.HandleFunc("GET /api/instance/abuse", admin(s.list))
	mux.HandleFunc("POST /api/instance/abuse/{rid}", admin(s.act))
	mux.HandleFunc("GET /api/instance/screening", admin(s.screens))
	mux.HandleFunc("POST /api/instance/screening/{site}", admin(s.decide))
}

// screens: sites waiting for a person (state=review), or blocked, clean, checking (DL-41)
func (s *Service) screens(w http.ResponseWriter, r *http.Request) {
	if s.Screens == nil {
		send(w, 200, map[string]any{"on": false, "sites": []any{}})
		return
	}
	st := r.URL.Query().Get("state")
	if st == "" {
		st = "review"
	}
	if st != "review" && st != "blocked" && st != "clean" && st != "checking" {
		send(w, 400, problem("invalid_state", "Pick review, blocked, clean or checking."))
		return
	}
	list, err := s.Screens(r.Context(), st)
	if err != nil {
		send(w, 500, problem("internal", "The sites could not be read."))
		return
	}
	send(w, 200, map[string]any{"on": true, "sites": list})
}

func (s *Service) decide(w http.ResponseWriter, r *http.Request) {
	if s.Decide == nil {
		send(w, 404, problem("screening_off", "Destination screening is off on this server. Turn it on with PLATFORM_LINK_SCREENING=on."))
		return
	}
	var b struct {
		Action string `json:"action"` // allow | block
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b) != nil || (b.Action != "allow" && b.Action != "block") {
		send(w, 400, problem("invalid_action", "Pick allow or block."))
		return
	}
	var uid int64
	if who := s.Who(r); who != nil {
		uid = who.UserID
	}
	site := r.PathValue("site")
	n, err := s.Decide(r.Context(), site, b.Action, uid)
	if err != nil {
		send(w, 404, problem("no_site", "No site called "+site+" is in the queue. Check the name, or block it to add it."))
		return
	}
	if s.LinkChanged != nil {
		s.LinkChanged(r.Context(), "")
	}
	slog.Info("audit", "action", "screening_"+b.Action, "site", site, "links", n, "by", uid)
	send(w, 200, map[string]any{"site": site, "action": b.Action, "links": n})
}

// Target is one reported link or page, with its reports folded together.
type Target struct {
	Report      string         `json:"report"` // the newest report's id, to act on
	Kind        string         `json:"kind"`   // link | status_page | other
	URL         string         `json:"url"`
	LinkID      string         `json:"link_id,omitempty"`
	PageID      string         `json:"page_id,omitempty"`
	Destination string         `json:"destination,omitempty"`
	Team        string         `json:"team,omitempty"`
	TeamID      int64          `json:"team_id,omitempty"`
	Project     string         `json:"project,omitempty"`
	Reasons     map[string]int `json:"reasons"`
	Details     []string       `json:"details"`
	Reports     int            `json:"reports"`
	First       string         `json:"first"`
	Last        string         `json:"last"`
	State       string         `json:"state"`  // open | actioned | dismissed
	Status      string         `json:"status"` // what is served now: live | flagged | taken_down | suspended
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "open"
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT a.id, a.kind, a.short_url, coalesce(a.link_id, ''), coalesce(a.status_page_id, ''), a.reason, coalesce(a.details, ''), a.created_at,
		       coalesce(l.destination, ''), coalesce(l.status, ''), coalesce(l.flag_reason, ''), sp.taken_down_at IS NOT NULL,
		       coalesce(o.id, 0), coalesce(o.name, ''), o.suspended_at IS NOT NULL, coalesce(p.name, '')
		  FROM abuse_reports a
		  LEFT JOIN links l ON l.id = a.link_id
		  LEFT JOIN status_pages sp ON sp.id = a.status_page_id
		  LEFT JOIN projects p ON p.id = coalesce(l.project_id, sp.project_id)
		  LEFT JOIN organisations o ON o.id = p.organisation_id
		 WHERE a.state = ? ORDER BY a.created_at DESC LIMIT 500`, state)
	if err != nil {
		send(w, 500, problem("internal", "Reports could not be read."))
		return
	}
	defer rows.Close()
	byKey := map[string]*Target{}
	var order []string
	for rows.Next() {
		var id, kind, u, link, page, reason, details, at, dest, lstatus, flag, team, project string
		var down, suspended bool
		var oid int64
		rows.Scan(&id, &kind, &u, &link, &page, &reason, &details, &at, &dest, &lstatus, &flag, &down, &oid, &team, &suspended, &project)
		key := kind + ":" + link + page
		if link == "" && page == "" {
			key = "other:" + strings.ToLower(u)
		}
		t := byKey[key]
		if t == nil {
			status := "live"
			switch {
			case suspended:
				status = "suspended"
			case down || flag == "taken_down":
				status = "taken_down"
			case lstatus == "flagged":
				status = "flagged"
			}
			t = &Target{Report: id, Kind: kind, URL: u, LinkID: link, PageID: page, Destination: dest, Team: team, TeamID: oid, Project: project,
				Reasons: map[string]int{}, Details: []string{}, Last: at, State: state, Status: status}
			byKey[key] = t
			order = append(order, key)
		}
		t.Reports++
		t.Reasons[reason]++
		t.First = at
		if details != "" && len(t.Details) < 5 {
			t.Details = append(t.Details, details)
		}
	}
	out := make([]*Target, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	send(w, 200, map[string]any{"targets": out})
}

func (s *Service) act(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b struct {
		Action string `json:"action"` // take_down | suspend | dismiss | restore
		Note   string `json:"note"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b) != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	var link, page sql.NullString
	var shortURL string
	if s.DB.QueryRowContext(ctx, `SELECT link_id, status_page_id, short_url FROM abuse_reports WHERE id = ?`, r.PathValue("rid")).Scan(&link, &page, &shortURL) != nil {
		send(w, 404, problem("not_found", "That report does not exist."))
		return
	}
	var pid, oid int64
	if link.Valid {
		s.DB.QueryRowContext(ctx, `SELECT l.project_id, p.organisation_id FROM links l JOIN projects p ON p.id = l.project_id WHERE l.id = ?`, link.String).Scan(&pid, &oid)
	} else if page.Valid {
		s.DB.QueryRowContext(ctx, `SELECT sp.project_id, p.organisation_id FROM status_pages sp JOIN projects p ON p.id = sp.project_id WHERE sp.id = ?`, page.String).Scan(&pid, &oid)
	}
	now := ts(s.clock())
	who := s.Who(r)
	var what string
	state := "actioned"
	switch b.Action {
	case "take_down":
		switch {
		case link.Valid:
			s.DB.ExecContext(ctx, `UPDATE links SET status = 'flagged', flag_reason = 'taken_down', updated_at = ? WHERE id = ?`, now, link.String)
			if s.LinkChanged != nil {
				s.LinkChanged(ctx, link.String)
			}
			what = "We took down your short link " + shortURL + " after a report that it breaks this server's rules."
		case page.Valid:
			s.DB.ExecContext(ctx, `UPDATE status_pages SET taken_down_at = ? WHERE id = ?`, now, page.String)
			if s.PageChanged != nil {
				s.PageChanged(ctx, pid)
			}
			what = "We took down your status page " + shortURL + " after a report that it breaks this server's rules."
		default:
			send(w, 400, problem("nothing_to_take_down", "This report does not point at a link or page on this server. Dismiss it instead."))
			return
		}
	case "suspend":
		if oid == 0 {
			send(w, 400, problem("no_team", "This report does not point at a team on this server."))
			return
		}
		reason := strings.TrimSpace(b.Note)
		if reason == "" {
			reason = "Abuse report about " + shortURL
		}
		s.DB.ExecContext(ctx, `UPDATE organisations SET suspended_at = ?, suspended_reason = ? WHERE id = ?`, now, reason, oid)
		if s.TeamChanged != nil {
			s.TeamChanged(ctx, oid)
		}
		what = "We suspended your team after a report about " + shortURL + ". Your links and status pages are offline and new events are not collected. You can still sign in and export your data."
	case "dismiss":
		state = "dismissed"
	case "restore":
		if link.Valid {
			s.DB.ExecContext(ctx, `UPDATE links SET status = 'active', flag_reason = NULL, updated_at = ? WHERE id = ? AND status = 'flagged'`, now, link.String)
			if s.LinkChanged != nil {
				s.LinkChanged(ctx, link.String)
			}
		}
		if page.Valid {
			s.DB.ExecContext(ctx, `UPDATE status_pages SET taken_down_at = NULL WHERE id = ?`, page.String)
		}
		if oid != 0 {
			s.DB.ExecContext(ctx, `UPDATE organisations SET suspended_at = NULL, suspended_reason = NULL WHERE id = ?`, oid)
			if s.TeamChanged != nil {
				s.TeamChanged(ctx, oid)
			}
		}
		if page.Valid && s.PageChanged != nil {
			s.PageChanged(ctx, pid)
		}
		state = "dismissed"
		what = "We restored " + shortURL + ". Sorry for the trouble."
	default:
		send(w, 400, problem("invalid_action", "Pick take_down, suspend, dismiss or restore."))
		return
	}
	// the action settles every open report about the same thing
	var uid any
	if who != nil && who.UserID != 0 {
		uid = who.UserID
	}
	q := `UPDATE abuse_reports SET state = ?, action = ?, resolved_at = ?, resolved_by = ? WHERE id = ?`
	args := []any{state, b.Action, now, uid, r.PathValue("rid")}
	if link.Valid {
		q = `UPDATE abuse_reports SET state = ?, action = ?, resolved_at = ?, resolved_by = ? WHERE link_id = ? AND (state = 'open' OR ? = 'restore')`
		args = []any{state, b.Action, now, uid, link.String, b.Action}
	} else if page.Valid {
		q = `UPDATE abuse_reports SET state = ?, action = ?, resolved_at = ?, resolved_by = ? WHERE status_page_id = ? AND (state = 'open' OR ? = 'restore')`
		args = []any{state, b.Action, now, uid, page.String, b.Action}
	}
	s.DB.ExecContext(ctx, q, args...)
	slog.Info("audit", "action", "abuse_"+b.Action, "report", r.PathValue("rid"), "organisation_id", oid, "by", uid)
	if what != "" && oid != 0 {
		s.tell(ctx, oid, what)
	}
	send(w, 200, map[string]any{"ok": true, "state": state})
}

func (s *Service) tell(ctx context.Context, oid int64, text string) {
	if s.Mail.URL == "" {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT u.email FROM memberships m JOIN users u ON u.id = m.user_id JOIN roles r ON r.id = m.role_id
		WHERE m.organisation_id = ? AND r.name = 'owner'`, oid)
	if err != nil {
		return
	}
	var to []string
	for rows.Next() {
		var e string
		rows.Scan(&e)
		to = append(to, e)
	}
	rows.Close()
	if len(to) == 0 {
		return
	}
	base := strings.TrimSuffix(s.BaseURL, "/")
	html, plain := mailtpl.Render(base, mailtpl.Email{Label: "About your team", Title: "We acted on a report", Art: "report", Body: []string{text},
		Button: &mailtpl.Button{Label: "Read the rules", URL: base + "/legal/acceptable-use"}, Footnote: "Reply to this email if you think this is a mistake."})
	if _, err := notify.SendMail(ctx, s.Mail, to, "About your team on Clearlook", plain, html, nil); err != nil {
		slog.Warn("abuse email", "err", err)
	}
}

type prob struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func problem(code, msg string) prob { return prob{code, msg} }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
