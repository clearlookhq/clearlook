package replay

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

/* ── sharing, comments, collections, export (PRD 11, SR-30) ──
 *
 *  share links   /r/{token}: one recording, read only, from 128 random bits; they last a day,
 *                a week, a month or until revoked; a revoked or lapsed link is a 404 at once
 *                (every request reads the row). The page leaves out who it was and what the
 *                events carried; ?t= opens at a moment
 *  comments      pinned to a moment; anyone on the project writes them, their author or an
 *                admin removes them
 *  collections   named lists of recordings; the list filters by one
 *  export        the whole recording as one JSON file (metadata, every rrweb event, comments),
 *                for a self-hosted install to keep or load elsewhere
 * ───────────────────────────────────────────────────────── */

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func nowISO() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(v)
}

// exists says whether the project has this recording at all.
func (s *Service) exists(r *http.Request, project int64, sid string) bool {
	if !uuidRe.MatchString(sid) {
		return false
	}
	var n int
	s.Events.QueryRowContext(r.Context(), `SELECT count(*) FROM replay_chunks WHERE project_id = $1 AND session_id = $2`, project, sid).Scan(&n)
	return n > 0
}

func (s *Service) mountCollab(mux *http.ServeMux, guard Guard, who func(*http.Request) int64, role func(*http.Request) string) {
	p := "/api/projects/{id}/replays/{sid}"

	/* share links */
	mux.HandleFunc("GET "+p+"/shares", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.Meta.QueryContext(r.Context(), `SELECT s.id, s.token, s.expires_at, s.created_at, coalesce(u.name, u.email, '') FROM replay_shares s LEFT JOIN users u ON u.id = s.created_by
			WHERE s.project_id = ? AND s.session_id = ? AND s.revoked_at IS NULL AND (s.expires_at IS NULL OR s.expires_at > ?) ORDER BY s.created_at DESC`, pid(r), r.PathValue("sid"), nowISO())
		if err != nil {
			send(w, 500, problem("internal", "Links could not be read."))
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, tok, at, by string
			var exp sql.NullString
			if rows.Scan(&id, &tok, &exp, &at, &by) == nil {
				out = append(out, map[string]any{"id": id, "token": tok, "expires_at": exp.String, "created_at": at, "created_by": by})
			}
		}
		send(w, 200, map[string]any{"links": out})
	}))
	mux.HandleFunc("POST "+p+"/shares", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		sid := r.PathValue("sid")
		if !s.exists(r, pid(r), sid) {
			send(w, 404, problem("not_found", "This recording does not exist."))
			return
		}
		var b struct {
			Days int `json:"days"` // 0 = until revoked
		}
		readJSON(r, &b)
		if b.Days < 0 || b.Days > 365 {
			send(w, 400, map[string]any{"code": "invalid_expiry", "message": "Pick 1 to 365 days, or no end.", "field": "days"})
			return
		}
		var n int
		s.Meta.QueryRowContext(r.Context(), `SELECT count(*) FROM replay_shares WHERE project_id = ? AND session_id = ? AND revoked_at IS NULL`, pid(r), sid).Scan(&n)
		if n >= 10 {
			send(w, 400, problem("too_many", "A recording can have 10 links. Turn one off first."))
			return
		}
		var exp any
		if b.Days > 0 {
			exp = time.Now().UTC().Add(time.Duration(b.Days) * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
		}
		var by any
		if u := who(r); u > 0 {
			by = u
		}
		id, tok := "rsh_"+randToken(12), randToken(16)
		if _, err := s.Meta.ExecContext(r.Context(), `INSERT INTO replay_shares (id, project_id, session_id, token, expires_at, created_by) VALUES (?, ?, ?, ?, ?, ?)`, id, pid(r), sid, tok, exp, by); err != nil {
			send(w, 500, problem("internal", "The link could not be made."))
			return
		}
		slog.Info("audit", "action", "replay_shared", "project_id", pid(r), "session_id", sid, "link", id, "days", b.Days, "by", who(r))
		send(w, 201, map[string]any{"id": id, "token": tok, "expires_at": exp})
	}))
	mux.HandleFunc("DELETE "+p+"/shares/{lid}", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		res, _ := s.Meta.ExecContext(r.Context(), `UPDATE replay_shares SET revoked_at = ? WHERE id = ? AND project_id = ? AND session_id = ? AND revoked_at IS NULL`, nowISO(), r.PathValue("lid"), pid(r), r.PathValue("sid"))
		if n, _ := res.RowsAffected(); n == 0 {
			send(w, 404, problem("not_found", "That link does not exist."))
			return
		}
		slog.Info("audit", "action", "replay_share_revoked", "project_id", pid(r), "link", r.PathValue("lid"), "by", who(r))
		send(w, 200, map[string]bool{"ok": true})
	}))

	/* the link itself: no sign-in */
	mux.HandleFunc("GET /api/r/{token}", func(w http.ResponseWriter, r *http.Request) {
		project, sid, ok := s.shared(r)
		if !ok {
			send(w, 404, problem("not_found", "This link does not exist, ran out, or was turned off."))
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		s.detailOf(w, r, project, sid, true)
	})
	mux.HandleFunc("GET /api/r/{token}/chunks/{file}", func(w http.ResponseWriter, r *http.Request) {
		project, sid, ok := s.shared(r)
		if !ok {
			send(w, 404, problem("not_found", "This link does not exist, ran out, or was turned off."))
			return
		}
		s.chunkOf(w, r, project, sid, r.PathValue("file"))
	})

	/* comments */
	mux.HandleFunc("GET "+p+"/comments", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, map[string]any{"comments": s.comments(r, pid(r), r.PathValue("sid"), who(r))})
	}))
	mux.HandleFunc("POST "+p+"/comments", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		sid := r.PathValue("sid")
		var b struct {
			At     int64  `json:"at_ms"`
			Body   string `json:"body"`
			Parent string `json:"parent_id"`
		}
		if readJSON(r, &b) != nil || strings.TrimSpace(b.Body) == "" {
			send(w, 400, map[string]any{"code": "empty", "message": "Write something first.", "field": "body"})
			return
		}
		body := strings.TrimSpace(b.Body)
		if len(body) > 2000 {
			send(w, 400, map[string]any{"code": "too_long", "message": "Keep it under 2,000 characters.", "field": "body"})
			return
		}
		if b.At < 0 || b.At > 24*3600*1000 {
			send(w, 400, map[string]any{"code": "invalid_time", "message": "That moment is not in the recording.", "field": "at_ms"})
			return
		}
		if !s.exists(r, pid(r), sid) {
			send(w, 404, problem("not_found", "This recording does not exist."))
			return
		}
		// a reply sits under a top-level comment on the same recording, at its moment
		var parent any
		if b.Parent != "" {
			var at int64
			var up sql.NullString
			if s.Meta.QueryRowContext(r.Context(), `SELECT at_ms, parent_id FROM replay_comments WHERE id = ? AND project_id = ? AND session_id = ?`, b.Parent, pid(r), sid).Scan(&at, &up) != nil {
				send(w, 404, problem("not_found", "The comment you replied to was deleted."))
				return
			}
			if up.Valid && up.String != "" {
				b.Parent = up.String // a reply to a reply joins the same thread
				s.Meta.QueryRowContext(r.Context(), `SELECT at_ms FROM replay_comments WHERE id = ?`, b.Parent).Scan(&at)
			}
			parent, b.At = b.Parent, at
		}
		var by any
		if u := who(r); u > 0 {
			by = u
		}
		id := "rcm_" + randToken(12)
		if _, err := s.Meta.ExecContext(r.Context(), `INSERT INTO replay_comments (id, project_id, session_id, at_ms, body, user_id, parent_id) VALUES (?, ?, ?, ?, ?, ?, ?)`, id, pid(r), sid, b.At, body, by, parent); err != nil {
			send(w, 500, problem("internal", "The comment could not be saved."))
			return
		}
		send(w, 201, map[string]any{"id": id})
	}))
	mux.HandleFunc("DELETE "+p+"/comments/{cid}", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		// the author removes their own; an admin removes any
		q, args := `DELETE FROM replay_comments WHERE id = ? AND project_id = ? AND session_id = ? AND user_id = ?`, []any{r.PathValue("cid"), pid(r), r.PathValue("sid"), who(r)}
		if role(r) == "admin" {
			q, args = `DELETE FROM replay_comments WHERE id = ? AND project_id = ? AND session_id = ?`, args[:3]
		}
		res, _ := s.Meta.ExecContext(r.Context(), q, args...)
		if n, _ := res.RowsAffected(); n == 0 {
			send(w, 404, problem("not_found", "That comment does not exist, or it is not yours."))
			return
		}
		// its replies go with it; reactions follow their comment
		cid := r.PathValue("cid")
		s.Meta.ExecContext(r.Context(), `DELETE FROM replay_comment_reactions WHERE comment_id = ? OR comment_id IN (SELECT id FROM replay_comments WHERE parent_id = ?)`, cid, cid)
		s.Meta.ExecContext(r.Context(), `DELETE FROM replay_comments WHERE parent_id = ? AND project_id = ?`, cid, pid(r))
		send(w, 200, map[string]bool{"ok": true})
	}))

	/* reactions: a small set, toggled one at a time */
	react := func(on bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			emoji, me := r.PathValue("emoji"), who(r)
			if !Reactions[emoji] || me <= 0 {
				send(w, 400, problem("invalid_reaction", "That reaction is not one of ours."))
				return
			}
			var n int
			s.Meta.QueryRowContext(r.Context(), `SELECT count(*) FROM replay_comments WHERE id = ? AND project_id = ? AND session_id = ?`, r.PathValue("cid"), pid(r), r.PathValue("sid")).Scan(&n)
			if n == 0 {
				send(w, 404, problem("not_found", "That comment does not exist."))
				return
			}
			if on {
				s.Meta.ExecContext(r.Context(), `INSERT OR IGNORE INTO replay_comment_reactions (comment_id, user_id, emoji) VALUES (?, ?, ?)`, r.PathValue("cid"), me, emoji)
			} else {
				s.Meta.ExecContext(r.Context(), `DELETE FROM replay_comment_reactions WHERE comment_id = ? AND user_id = ? AND emoji = ?`, r.PathValue("cid"), me, emoji)
			}
			send(w, 200, map[string]bool{"ok": true})
		}
	}
	mux.HandleFunc("PUT "+p+"/comments/{cid}/reactions/{emoji}", guard("viewer", react(true)))
	mux.HandleFunc("DELETE "+p+"/comments/{cid}/reactions/{emoji}", guard("viewer", react(false)))

	/* collections */
	c := "/api/projects/{id}/replay-collections"
	mux.HandleFunc("GET "+c, guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.Meta.QueryContext(r.Context(), `SELECT c.id, c.name, c.created_at, count(i.session_id) FROM replay_collections c LEFT JOIN replay_collection_items i ON i.collection_id = c.id
			WHERE c.project_id = ? GROUP BY c.id ORDER BY lower(c.name)`, pid(r))
		if err != nil {
			send(w, 500, problem("internal", "Collections could not be read."))
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, at string
			var n int64
			if rows.Scan(&id, &name, &at, &n) == nil {
				out = append(out, map[string]any{"id": id, "name": name, "created_at": at, "count": n})
			}
		}
		// which of them hold one recording, for the player's menu
		in := []string{}
		if sid := r.URL.Query().Get("session"); sid != "" {
			ir, _ := s.Meta.QueryContext(r.Context(), `SELECT i.collection_id FROM replay_collection_items i JOIN replay_collections c ON c.id = i.collection_id WHERE c.project_id = ? AND i.session_id = ?`, pid(r), sid)
			if ir != nil {
				for ir.Next() {
					var id string
					if ir.Scan(&id) == nil {
						in = append(in, id)
					}
				}
				ir.Close()
			}
		}
		send(w, 200, map[string]any{"collections": out, "holding": in})
	}))
	mux.HandleFunc("POST "+c, guard("editor", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Name string }
		readJSON(r, &b)
		name := strings.TrimSpace(b.Name)
		if name == "" || len(name) > 80 {
			send(w, 400, map[string]any{"code": "invalid_name", "message": "Give it a name under 80 characters.", "field": "name"})
			return
		}
		var n int
		s.Meta.QueryRowContext(r.Context(), `SELECT count(*) FROM replay_collections WHERE project_id = ? AND lower(name) = lower(?)`, pid(r), name).Scan(&n)
		if n > 0 {
			send(w, 409, map[string]any{"code": "exists", "message": "A collection has that name already.", "field": "name"})
			return
		}
		var by any
		if u := who(r); u > 0 {
			by = u
		}
		id := "rcl_" + randToken(9)
		if _, err := s.Meta.ExecContext(r.Context(), `INSERT INTO replay_collections (id, project_id, name, created_by) VALUES (?, ?, ?, ?)`, id, pid(r), name, by); err != nil {
			send(w, 500, problem("internal", "The collection could not be made."))
			return
		}
		send(w, 201, map[string]any{"id": id, "name": name})
	}))
	mux.HandleFunc("PATCH "+c+"/{cid}", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Name string }
		readJSON(r, &b)
		name := strings.TrimSpace(b.Name)
		if name == "" || len(name) > 80 {
			send(w, 400, map[string]any{"code": "invalid_name", "message": "Give it a name under 80 characters.", "field": "name"})
			return
		}
		res, _ := s.Meta.ExecContext(r.Context(), `UPDATE replay_collections SET name = ? WHERE id = ? AND project_id = ?`, name, r.PathValue("cid"), pid(r))
		if n, _ := res.RowsAffected(); n == 0 {
			send(w, 404, problem("not_found", "That collection does not exist."))
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("DELETE "+c+"/{cid}", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		s.Meta.ExecContext(r.Context(), `DELETE FROM replay_collection_items WHERE collection_id = (SELECT id FROM replay_collections WHERE id = ? AND project_id = ?)`, r.PathValue("cid"), pid(r))
		res, _ := s.Meta.ExecContext(r.Context(), `DELETE FROM replay_collections WHERE id = ? AND project_id = ?`, r.PathValue("cid"), pid(r))
		if n, _ := res.RowsAffected(); n == 0 {
			send(w, 404, problem("not_found", "That collection does not exist."))
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("PUT "+c+"/{cid}/items/{sid}", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownCollection(r) || !s.exists(r, pid(r), r.PathValue("sid")) {
			send(w, 404, problem("not_found", "That collection or recording does not exist."))
			return
		}
		s.Meta.ExecContext(r.Context(), `INSERT OR IGNORE INTO replay_collection_items (collection_id, session_id) VALUES (?, ?)`, r.PathValue("cid"), r.PathValue("sid"))
		send(w, 200, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("DELETE "+c+"/{cid}/items/{sid}", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownCollection(r) {
			send(w, 404, problem("not_found", "That collection does not exist."))
			return
		}
		s.Meta.ExecContext(r.Context(), `DELETE FROM replay_collection_items WHERE collection_id = ? AND session_id = ?`, r.PathValue("cid"), r.PathValue("sid"))
		send(w, 200, map[string]bool{"ok": true})
	}))

	/* export */
	mux.HandleFunc("GET "+p+"/export", guard("viewer", s.export(who)))
}

func (s *Service) ownCollection(r *http.Request) bool {
	var n int
	s.Meta.QueryRowContext(r.Context(), `SELECT count(*) FROM replay_collections WHERE id = ? AND project_id = ?`, r.PathValue("cid"), pid(r)).Scan(&n)
	return n > 0
}

// inCollection lists the recordings in one of the project's collections, for the list's filter.
func (s *Service) inCollection(r *http.Request, project int64, cid string) []string {
	out := []string{}
	rows, err := s.Meta.QueryContext(r.Context(), `SELECT i.session_id FROM replay_collection_items i JOIN replay_collections c ON c.id = i.collection_id WHERE c.id = ? AND c.project_id = ?`, cid, project)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var sid string
		if rows.Scan(&sid) == nil {
			out = append(out, sid)
		}
	}
	return out
}

// shared finds the recording behind a live link; a revoked or lapsed one finds nothing.
func (s *Service) shared(r *http.Request) (int64, string, bool) {
	return s.sharedTok(r.Context(), r.PathValue("token"))
}

func (s *Service) sharedTok(ctx context.Context, tok string) (int64, string, bool) {
	if len(tok) < 16 || len(tok) > 64 {
		return 0, "", false
	}
	var project int64
	var sid string
	err := s.Meta.QueryRowContext(ctx, `SELECT project_id, session_id FROM replay_shares WHERE token = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`, tok, nowISO()).Scan(&project, &sid)
	return project, sid, err == nil
}

// LiveLink says whether a token is a live link, for the server's page route (a dead one is a 404 page).
func (s *Service) LiveLink(ctx context.Context, tok string) bool {
	_, _, ok := s.sharedTok(ctx, tok)
	return ok
}

// Reactions people can leave on a comment.
var Reactions = map[string]bool{"👍": true, "👀": true, "🔥": true, "✅": true, "😂": true, "❤️": true}

type reaction struct {
	Emoji string `json:"emoji"`
	N     int    `json:"n"`
	Mine  bool   `json:"mine"`
}

type comment struct {
	ID        string     `json:"id"`
	Parent    string     `json:"parent_id,omitempty"`
	At        int64      `json:"at_ms"`
	Body      string     `json:"body"`
	Author    string     `json:"author"`
	Mine      bool       `json:"mine"`
	Created   string     `json:"created_at"`
	Reactions []reaction `json:"reactions"`
}

func (s *Service) comments(r *http.Request, project int64, sid string, me int64) []comment {
	out := []comment{}
	rows, err := s.Meta.QueryContext(r.Context(), `SELECT c.id, coalesce(c.parent_id, ''), c.at_ms, c.body, coalesce(u.name, u.email, 'Someone'), coalesce(c.user_id, 0), c.created_at FROM replay_comments c LEFT JOIN users u ON u.id = c.user_id
		WHERE c.project_id = ? AND c.session_id = ? ORDER BY c.at_ms, c.created_at`, project, sid)
	if err != nil {
		return out
	}
	at := map[string]int{}
	for rows.Next() {
		var c comment
		var uid int64
		if rows.Scan(&c.ID, &c.Parent, &c.At, &c.Body, &c.Author, &uid, &c.Created) == nil {
			c.Mine = uid != 0 && uid == me
			c.Reactions = []reaction{}
			at[c.ID] = len(out)
			out = append(out, c)
		}
	}
	rows.Close()
	rr, err := s.Meta.QueryContext(r.Context(), `SELECT x.comment_id, x.emoji, count(*), max(x.user_id = ?) FROM replay_comment_reactions x JOIN replay_comments c ON c.id = x.comment_id
		WHERE c.project_id = ? AND c.session_id = ? GROUP BY x.comment_id, x.emoji ORDER BY min(x.created_at)`, me, project, sid)
	if err == nil {
		for rr.Next() {
			var id, e string
			var n int
			var mine bool
			if rr.Scan(&id, &e, &n, &mine) == nil {
				if i, ok := at[id]; ok {
					out[i].Reactions = append(out[i].Reactions, reaction{e, n, mine})
				}
			}
		}
		rr.Close()
	}
	return out
}

// export writes the whole recording as one JSON file: what the list knows, every event in order, the comments.
func (s *Service) export(who func(*http.Request) int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		project, sid := pid(r), r.PathValue("sid")
		if !s.exists(r, project, sid) {
			send(w, 404, problem("not_found", "This recording does not exist."))
			return
		}
		rows, err := s.Events.QueryContext(r.Context(), fmt.Sprintf(sessionSelect, "AND session_id = $2"), project, sid)
		if err != nil {
			send(w, 500, problem("query_failed", "The recording could not be read."))
			return
		}
		var meta *session
		for rows.Next() {
			if v, err := scanSession(rows); err == nil {
				meta = &v
			}
		}
		rows.Close()
		files := []string{}
		fr, err := s.Events.QueryContext(r.Context(), `SELECT file FROM replay_chunks WHERE project_id = $1 AND session_id = $2 ORDER BY first_ts, window_id, seq`, project, sid)
		if err == nil {
			for fr.Next() {
				var f string
				if fr.Scan(&f) == nil {
					files = append(files, f)
				}
			}
			fr.Close()
		}
		slog.Info("audit", "action", "replay_exported", "project_id", project, "session_id", sid, "by", who(r))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="recording-`+sid+`.json"`)
		// streamed: the events go out a chunk at a time, never all held at once
		m, _ := json.Marshal(meta)
		cm, _ := json.Marshal(s.comments(r, project, sid, 0))
		fmt.Fprintf(w, `{"format":"rrweb","version":1,"exported_at":%q,"recording":%s,"comments":%s,"events":[`, nowISO(), m, cm)
		first := true
		for _, f := range files {
			b, err := s.readChunk(r.Context(), project, sid, f)
			if err != nil {
				continue
			}
			raw, err := s.dec.DecodeAll(b, nil)
			if err != nil {
				continue
			}
			var evs []json.RawMessage
			if json.Unmarshal(raw, &evs) != nil {
				continue
			}
			for _, e := range evs {
				if !first {
					w.Write([]byte{','})
				}
				first = false
				w.Write(e)
			}
		}
		w.Write([]byte("]}"))
	}
}
