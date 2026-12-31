package links

/* ─────────────────────────────────────────────────────────
 * THE REFERRAL KIT (Deep Links PRD DL-21)
 *
 *   inviter   setUserId("u1"), createInviteLink(…)
 *               POST /api/mobile/v1/links/invite {user_id, long_link}
 *               one link per user and page, kept; the user id is never in the link
 *   invitee   taps it, installs, opens: the SDK is told "invite": true and keeps the link
 *             setUserId("u2")
 *               POST /api/mobile/v1/referrals {link_id, click_id, user_id}
 *             qualifyReferral("signup")
 *               POST /api/mobile/v1/referrals {…, event: "signup"}
 *   server    POST /api/v1/referrals/qualify {user_id, event}   with a secret key: the check
 *             to trust before paying anyone (the app's key is public, the server's is not)
 *             GET  /api/v1/referrals                            top referrers and each referral
 *             PATCH /api/v1/referrals/{rid} {reward_status}     rewarded | rejected
 *   webhook   referral.qualified, signed, each time a referral qualifies (source app or server)
 *
 *   rules     the inviter can't refer themselves; one referral per invitee and per phone;
 *             it qualifies once (the server may confirm one the app qualified: source server);
 *             user ids are the app's own: an email or a phone number is refused
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	eventRe = regexp.MustCompile(`^[A-Za-z0-9_.:\- ]{1,64}$`)
	phoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()\-.]{6,}$`)
)

// userIDProblem says what's wrong with a user id, or "" when it's fine
func userIDProblem(id string) string {
	switch {
	case id == "" || len(id) > 128:
		return "Send user_id: your app's own id for this person, up to 128 characters. Call setUserId after sign-up or log-in."
	case strings.Contains(id, "@"):
		return "user_id looks like an email address. Send your app's own id for the person instead, so no email reaches Clearlook."
	case phoneRe.MatchString(id):
		return "user_id looks like a phone number. Send your app's own id for the person instead, so no phone number reaches Clearlook."
	case strings.ContainsAny(id, "\n\r\t"):
		return "user_id can't contain line breaks or tabs."
	}
	return ""
}

func (a *API) mountReferrals(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("POST /api/mobile/v1/links/invite", a.inviteForApp)
	mux.HandleFunc("POST /api/mobile/v1/referrals", a.referralFromApp)
	v := func(need string, h http.HandlerFunc) http.HandlerFunc { return a.v1Project(guard(need, h)) }
	mux.HandleFunc("GET /api/v1/referrals", v("viewer", a.listReferrals))
	mux.HandleFunc("POST /api/v1/referrals/qualify", v("editor", a.qualifyFromServer))
	mux.HandleFunc("PATCH /api/v1/referrals/{rid}", v("editor", a.editReferral))
	p := "/api/projects/{id}/referrals"
	mux.HandleFunc("GET "+p, guard("viewer", a.listReferrals))
	mux.HandleFunc("PATCH "+p+"/{rid}", guard("editor", a.editReferral))
}

/* ── invite links ── */

func (a *API) inviteForApp(w http.ResponseWriter, r *http.Request) {
	p, ok := a.keyProject(w, r)
	if !ok {
		return
	}
	var in struct {
		UserID   string `json:"user_id"`
		LongLink string `json:"long_link"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in)
	in.UserID = strings.TrimSpace(in.UserID)
	if msg := userIDProblem(in.UserID); msg != "" {
		send(w, 400, problem("invalid_user_id", msg, "user_id"))
		return
	}
	u, err := url.Parse(strings.TrimSpace(in.LongLink))
	if err != nil || u.Scheme != "https" || u.Query().Get("link") == "" {
		send(w, 400, problem("invalid_link", "Send long_link: https://<your link domain>/?link=<the page in your app>.", "long_link"))
		return
	}
	host := strings.ToLower(u.Hostname())
	a.S.mu.RLock()
	owner, live := a.S.domains[host]
	a.S.mu.RUnlock()
	if !live || owner != p {
		send(w, 400, problem("invalid_link", host+" is not a live link domain of this project. Add it under Links › Domains.", "long_link"))
		return
	}
	dest, la, utm, _, bad := a.S.checkLong(r.Context(), host, p, u.Query())
	if bad != "" {
		send(w, 400, problem("not_allowed", bad+" isn't one of this project's sites. Add its site under Links › App links › Where links may go.", "long_link"))
		return
	}
	db := a.db()
	// the same person and page: the same link, every time
	var id string
	if db.QueryRowContext(r.Context(), `SELECT i.link_id FROM link_invites i JOIN links l ON l.id = i.link_id AND l.deleted_at IS NULL
		WHERE i.project_id = ? AND i.referrer_user_id = ? AND i.destination = ?`, p, in.UserID, dest).Scan(&id) == nil {
		if l, err := scanLink(db.QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE id = ?`, id)); err == nil {
			send(w, 200, inviteOut(l))
			return
		}
	}
	var n int
	db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM link_invites WHERE project_id = ? AND created_at > ?`, p, iso(now().Add(-time.Hour))).Scan(&n)
	if n >= perHour() {
		send(w, 429, problem("rate_limited", "This app made "+strconv.Itoa(n)+" invite links in the last hour, the most for now. Try again later."))
		return
	}
	if la != nil {
		la.Source = "invite"
	}
	app := []byte("{}")
	if la != nil {
		app, _ = json.Marshal(la)
	}
	uj, _ := json.Marshal(utm)
	title := ""
	if la != nil {
		title = la.Social.Title
	}
	t := iso(now())
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't make the invite link right now. Try again in a moment."))
		return
	}
	defer tx.Rollback()
	id = newID("lnk_")
	var slug string
	for try := 0; try < 5; try++ {
		slug = "~r" + newID("")[:10]
		res, err := tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO links (id, project_id, domain, slug, destination, title, tags, utm, app, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, '["invite"]', ?, ?, ?, ?)`, id, p, host, slug, dest, title, string(uj), string(app), t, t)
		if err != nil {
			send(w, 503, problem("unavailable", "Couldn't make the invite link right now. Try again in a moment."))
			return
		}
		if n, _ := res.RowsAffected(); n == 1 {
			break
		}
		slug = ""
	}
	if slug == "" {
		send(w, 503, problem("unavailable", "Couldn't make the invite link right now. Try again in a moment."))
		return
	}
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO link_invites (link_id, project_id, referrer_user_id, destination, created_at) VALUES (?, ?, ?, ?, ?)`, id, p, in.UserID, dest, t); err != nil {
		send(w, 503, problem("unavailable", "Couldn't make the invite link right now. Try again in a moment."))
		return
	}
	if tx.Commit() != nil {
		send(w, 503, problem("unavailable", "Couldn't make the invite link right now. Try again in a moment."))
		return
	}
	a.S.forget(host, slug)
	l, err := scanLink(db.QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE id = ?`, id))
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't make the invite link right now. Try again in a moment."))
		return
	}
	send(w, 200, inviteOut(l))
}

func inviteOut(l *Link) map[string]any {
	short := "https://" + l.Domain + "/" + l.Slug
	return map[string]any{"short_url": short, "link_id": l.ID, "debug_url": short + "?d=1"}
}

// isInvite: the link is someone's invite link (the SDK keeps it for setUserId and qualifyReferral)
func (a *API) isInvite(ctx context.Context, linkID string) bool {
	var one int
	return a.db().QueryRowContext(ctx, `SELECT 1 FROM link_invites WHERE link_id = ?`, linkID).Scan(&one) == nil
}

/* ── referrals ── */

// Referral is one person an invite link brought in.
type Referral struct {
	ID             string `json:"id"`
	LinkID         string `json:"link_id"`
	ReferrerUserID string `json:"referrer_user_id"`
	InviteeUserID  string `json:"invitee_user_id"`
	JoinedAt       string `json:"joined_at"`
	QualifiedEvent string `json:"qualified_event,omitempty"`
	QualifiedAt    string `json:"qualified_at,omitempty"`
	QualifiedBy    string `json:"qualified_by,omitempty"` // app | server
	RewardStatus   string `json:"reward_status"`
}

const refCols = `id, link_id, referrer_user_id, invitee_user_id, joined_at, coalesce(qualified_event, ''), coalesce(qualified_at, ''), coalesce(qualified_by, ''), reward_status`

func scanReferral(row interface{ Scan(...any) error }) (*Referral, error) {
	var x Referral
	if err := row.Scan(&x.ID, &x.LinkID, &x.ReferrerUserID, &x.InviteeUserID, &x.JoinedAt, &x.QualifiedEvent, &x.QualifiedAt, &x.QualifiedBy, &x.RewardStatus); err != nil {
		return nil, err
	}
	return &x, nil
}

type refError struct {
	code  int
	key   string
	msg   string
	field string
}

func (e *refError) Error() string { return e.msg }

// join records that the person with this user id came from an invite link (once)
func (a *API) join(ctx context.Context, project int64, linkID, clickID, user string) (*Referral, error) {
	db := a.db()
	if x, err := scanReferral(db.QueryRowContext(ctx, `SELECT `+refCols+` FROM referrals WHERE project_id = ? AND invitee_user_id = ?`, project, user)); err == nil {
		if x.LinkID != linkID {
			return x, &refError{200, "already_referred", "This person already came from another invite link; the first one counts.", ""}
		}
		return x, nil
	}
	var referrer string
	err := db.QueryRowContext(ctx, `SELECT i.referrer_user_id FROM link_invites i JOIN links l ON l.id = i.link_id
		WHERE i.link_id = ? AND i.project_id = ? AND l.deleted_at IS NULL`, linkID, project).Scan(&referrer)
	if err != nil {
		return nil, &refError{404, "not_an_invite", "That link is not one of this app's invite links. Make invite links with createInviteLink.", "link_id"}
	}
	if referrer == user {
		return nil, &refError{409, "self_referral", "The person who shared this invite link can't be credited for signing up through it.", "user_id"}
	}
	if clickID != "" {
		var other string
		if db.QueryRowContext(ctx, `SELECT invitee_user_id FROM referrals WHERE project_id = ? AND click_id = ?`, project, clickID).Scan(&other) == nil {
			return nil, &refError{409, "click_used", "This tap on the invite link already brought in another account, so this one isn't counted.", "click_id"}
		}
	}
	x := &Referral{ID: newID("ref_"), LinkID: linkID, ReferrerUserID: referrer, InviteeUserID: user, JoinedAt: iso(now()), RewardStatus: "pending"}
	_, err = db.ExecContext(ctx, `INSERT INTO referrals (id, project_id, link_id, referrer_user_id, invitee_user_id, click_id, joined_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		x.ID, project, linkID, referrer, user, clickID, x.JoinedAt)
	if err != nil {
		// two calls at once: the other one won
		if y, err2 := scanReferral(db.QueryRowContext(ctx, `SELECT `+refCols+` FROM referrals WHERE project_id = ? AND invitee_user_id = ?`, project, user)); err2 == nil {
			return y, nil
		}
		return nil, &refError{409, "click_used", "This tap on the invite link already brought in another account, so this one isn't counted.", "click_id"}
	}
	return x, nil
}

// qualify marks the referral qualified (once; the server may confirm what the app said) and
// tells the project's webhooks
func (a *API) qualify(ctx context.Context, project int64, x *Referral, event, by string) (*Referral, bool) {
	if x.QualifiedAt != "" && (x.QualifiedBy == "server" || by == "app") {
		return x, false // already: nothing new
	}
	t := iso(now())
	if x.QualifiedAt == "" {
		x.QualifiedEvent, x.QualifiedAt = event, t
	}
	x.QualifiedBy = by
	if x.RewardStatus == "pending" {
		x.RewardStatus = "qualified"
	}
	res, err := a.db().ExecContext(ctx, `UPDATE referrals SET qualified_event = ?, qualified_at = ?, qualified_by = ?, reward_status = ? WHERE id = ? AND (qualified_at IS NULL OR qualified_by = 'app')`,
		x.QualifiedEvent, x.QualifiedAt, by, x.RewardStatus, x.ID)
	if err != nil {
		return x, false
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return x, false
	}
	a.S.Emit(ctx, project, "referral.qualified", map[string]any{
		"referral_id": x.ID, "referrer_user_id": x.ReferrerUserID, "invitee_user_id": x.InviteeUserID, "event": x.QualifiedEvent,
		"source": by, "link_id": x.LinkID, "joined_at": x.JoinedAt, "qualified_at": x.QualifiedAt,
	})
	return x, true
}

func refFail(w http.ResponseWriter, err error) {
	var re *refError
	if errors.As(err, &re) {
		if re.field != "" {
			send(w, re.code, problem(re.key, re.msg, re.field))
		} else {
			send(w, re.code, problem(re.key, re.msg))
		}
		return
	}
	send(w, 503, problem("unavailable", "Couldn't record the referral right now. The SDK tries again later."))
}

// referralFromApp: setUserId (join) and qualifyReferral (join, then qualify), from the app
func (a *API) referralFromApp(w http.ResponseWriter, r *http.Request) {
	p, ok := a.keyProject(w, r)
	if !ok {
		return
	}
	var in struct {
		LinkID  string `json:"link_id"`
		ClickID string `json:"click_id"`
		UserID  string `json:"user_id"`
		Event   string `json:"event"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in)
	in.UserID = strings.TrimSpace(in.UserID)
	if msg := userIDProblem(in.UserID); msg != "" {
		send(w, 400, problem("invalid_user_id", msg, "user_id"))
		return
	}
	if !strings.HasPrefix(in.LinkID, "lnk_") {
		send(w, 400, problem("invalid_link", "Send link_id: the invite link the app was opened with (the SDK keeps it).", "link_id"))
		return
	}
	if in.ClickID != "" && !clickRe.MatchString(in.ClickID) {
		in.ClickID = ""
	}
	if in.Event != "" && !eventRe.MatchString(in.Event) {
		send(w, 400, problem("invalid_event", "event names the rewarded action, like signup or first_purchase: up to 64 letters, digits, spaces, _ . : or -.", "event"))
		return
	}
	x, err := a.join(r.Context(), p, in.LinkID, in.ClickID, in.UserID)
	if err != nil {
		var re *refError
		if errors.As(err, &re) && re.key == "already_referred" && x != nil {
			send(w, 200, map[string]any{"referral": x, "note": re.msg})
			return
		}
		refFail(w, err)
		return
	}
	if in.Event != "" {
		x, _ = a.qualify(r.Context(), p, x, in.Event, "app")
	}
	send(w, 200, map[string]any{"referral": x})
}

// qualifyFromServer: the app's server says the invitee did the rewarded action (secret key)
func (a *API) qualifyFromServer(w http.ResponseWriter, r *http.Request) {
	p := pid(r)
	var in struct {
		UserID string `json:"user_id"`
		Event  string `json:"event"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in)
	in.UserID = strings.TrimSpace(in.UserID)
	if msg := userIDProblem(in.UserID); msg != "" {
		send(w, 400, problem("invalid_user_id", strings.Replace(msg, "Call setUserId after sign-up or log-in.", "It is the invitee's id, the one the app passed to setUserId.", 1), "user_id"))
		return
	}
	if in.Event == "" {
		in.Event = "signup"
	}
	if !eventRe.MatchString(in.Event) {
		send(w, 400, problem("invalid_event", "event names the rewarded action, like signup or first_purchase: up to 64 letters, digits, spaces, _ . : or -.", "event"))
		return
	}
	x, err := scanReferral(a.db().QueryRowContext(r.Context(), `SELECT `+refCols+` FROM referrals WHERE project_id = ? AND invitee_user_id = ?`, p, in.UserID))
	if errors.Is(err, sql.ErrNoRows) {
		send(w, 404, problem("not_referred", "No invite link brought in this person. The app records it when it calls setUserId after being opened from an invite link.", "user_id"))
		return
	}
	if err != nil {
		send(w, 503, problem("unavailable", "Couldn't read the referral right now. Try again in a moment."))
		return
	}
	x, changed := a.qualify(r.Context(), p, x, in.Event, "server")
	send(w, 200, map[string]any{"referral": x, "changed": changed})
}

func (a *API) editReferral(w http.ResponseWriter, r *http.Request) {
	p := pid(r)
	var in struct {
		RewardStatus string `json:"reward_status"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 2<<10)).Decode(&in)
	if in.RewardStatus != "rewarded" && in.RewardStatus != "rejected" && in.RewardStatus != "qualified" {
		send(w, 400, problem("invalid_status", "reward_status is rewarded (you gave the reward), rejected (you won't) or qualified (undo either).", "reward_status"))
		return
	}
	db := a.db()
	x, err := scanReferral(db.QueryRowContext(r.Context(), `SELECT `+refCols+` FROM referrals WHERE id = ? AND project_id = ?`, r.PathValue("rid"), p))
	if err != nil {
		send(w, 404, problem("not_found", "No referral with that id in this project."))
		return
	}
	if x.QualifiedAt == "" && in.RewardStatus != "rejected" {
		send(w, 409, problem("not_qualified", "This referral hasn't qualified yet, so it can't be rewarded. Call qualify first.", "reward_status"))
		return
	}
	db.ExecContext(r.Context(), `UPDATE referrals SET reward_status = ? WHERE id = ?`, in.RewardStatus, x.ID)
	x.RewardStatus = in.RewardStatus
	send(w, 200, map[string]any{"referral": x})
}

// Referrer is one inviter's totals.
type Referrer struct {
	UserID    string `json:"user_id"`
	Invitees  int    `json:"invitees"`
	Qualified int    `json:"qualified"`
	Rewarded  int    `json:"rewarded"`
	LastAt    string `json:"last_at"`
}

func (a *API) listReferrals(w http.ResponseWriter, r *http.Request) {
	p := pid(r)
	q := r.URL.Query()
	days, _ := strconv.Atoi(q.Get("days"))
	if days <= 0 || days > 3650 {
		days = 90
	}
	since := iso(now().AddDate(0, 0, -days))
	db := a.db()
	out := map[string]any{"days": days, "top": []Referrer{}, "referrals": []*Referral{}}
	var invites, joined, qualified, rewarded int
	db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM link_invites WHERE project_id = ?`, p).Scan(&invites)
	db.QueryRowContext(r.Context(), `SELECT COUNT(*), COALESCE(SUM(qualified_at IS NOT NULL), 0), COALESCE(SUM(reward_status = 'rewarded'), 0) FROM referrals WHERE project_id = ? AND joined_at >= ?`, p, since).Scan(&joined, &qualified, &rewarded)
	out["totals"] = map[string]int{"invite_links": invites, "joined": joined, "qualified": qualified, "rewarded": rewarded}
	top := []Referrer{}
	if rows, err := db.QueryContext(r.Context(), `SELECT referrer_user_id, COUNT(*), COALESCE(SUM(qualified_at IS NOT NULL), 0), COALESCE(SUM(reward_status = 'rewarded'), 0), MAX(joined_at)
		FROM referrals WHERE project_id = ? AND joined_at >= ? GROUP BY referrer_user_id ORDER BY 3 DESC, 2 DESC, 5 DESC LIMIT 50`, p, since); err == nil {
		for rows.Next() {
			var x Referrer
			if rows.Scan(&x.UserID, &x.Invitees, &x.Qualified, &x.Rewarded, &x.LastAt) == nil {
				top = append(top, x)
			}
		}
		rows.Close()
	}
	out["top"] = top
	where, args := `project_id = ? AND joined_at >= ?`, []any{p, since}
	if v := q.Get("referrer"); v != "" {
		where, args = where+` AND referrer_user_id = ?`, append(args, v)
	}
	if v := q.Get("invitee"); v != "" {
		where, args = where+` AND invitee_user_id = ?`, append(args, v)
	}
	switch q.Get("status") {
	case "pending", "qualified", "rewarded", "rejected":
		where, args = where+` AND reward_status = ?`, append(args, q.Get("status"))
	}
	list := []*Referral{}
	if rows, err := db.QueryContext(r.Context(), `SELECT `+refCols+` FROM referrals WHERE `+where+` ORDER BY joined_at DESC LIMIT 500`, args...); err == nil {
		for rows.Next() {
			if x, err := scanReferral(rows); err == nil {
				list = append(list, x)
			}
		}
		rows.Close()
	}
	out["referrals"] = list
	send(w, 200, out)
}
