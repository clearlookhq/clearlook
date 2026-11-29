package checkup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/mailtpl"
)

/* Tracking health (Databuddy PRD DD-7): an email when tracking stops, or when events are refused
 * because the page's origin isn't allowed for the key. Preview domains can be muted. Each person
 * chooses these emails (checkup_prefs.tracking); one per problem per day at most.
 *
 *   stopped   no visitors in the last 2 hours, after a week averaging 5+ every 2 hours
 *   refused   20+ events refused from one origin today, the origin not muted */

type refKey struct {
	project int64
	origin  string
}

// Refused counts an event refused for its origin; capture calls it, the tick writes the counts
func (s *Service) Refused(project int64, origin string) {
	if len(origin) > 200 {
		return
	}
	s.refMu.Lock()
	if s.refused == nil {
		s.refused = map[refKey]int{}
	}
	if len(s.refused) < 10000 {
		s.refused[refKey{project, origin}]++
	}
	s.refMu.Unlock()
}

func (s *Service) flushRefused(ctx context.Context) {
	s.refMu.Lock()
	m := s.refused
	s.refused = nil
	s.refMu.Unlock()
	now := s.now().UTC()
	for k, n := range m {
		s.DB.ExecContext(ctx, `INSERT INTO tracking_refusals (project_id, day, origin, n, last_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project_id, day, origin) DO UPDATE SET n = n + excluded.n, last_at = excluded.last_at`,
			k.project, now.Format("2006-01-02"), k.origin, n, now.Format(time.RFC3339))
	}
}

// Muted reports whether an origin matches one of the project's muted origins (*.example.com too)
func Muted(origin string, muted []string) bool {
	host := origin
	if u, err := url.Parse(origin); err == nil && u.Host != "" {
		host = u.Hostname()
	}
	for _, m := range muted {
		if m == origin {
			return true
		}
		if suf, ok := strings.CutPrefix(m, "*."); ok && (host == suf || strings.HasSuffix(host, "."+suf)) {
			return true
		}
	}
	return false
}

func (s *Service) muted(ctx context.Context, project int64) []string {
	rows, err := s.DB.QueryContext(ctx, `SELECT origin FROM tracking_muted WHERE project_id = ? ORDER BY origin`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var o string
		rows.Scan(&o)
		out = append(out, o)
	}
	return out
}

func (s *Service) visitors(ctx context.Context, project int64, from, to time.Time) float64 {
	r := s.ask(ctx, project, map[string]any{"kind": "web_overview", "range": rng(from, to, "UTC")})
	if len(r) > 0 && len(r[0]) > 0 {
		return num(r[0][0]["visitors"])
	}
	return -1
}

// health runs each tick: write the refusal counts, then email what's wrong
func (s *Service) health(ctx context.Context, project int64, name, tz string) {
	if project == firstProject(s) {
		s.flushRefused(ctx)
	}
	now := s.now().UTC()
	day := now.Format("2006-01-02")
	base := strings.TrimSuffix(s.BaseURL, "/")

	// stopped: checked hourly, on the tick that crosses the hour
	if now.Minute() < 10 {
		recent := s.visitors(ctx, project, now.Add(-2*time.Hour), now)
		if recent == 0 {
			week := s.visitors(ctx, project, now.AddDate(0, 0, -7), now.Add(-2*time.Hour))
			if week/84 >= 5 && s.claim(ctx, project, "tracking", "stopped|"+day) {
				if to, err := s.recipients(ctx, project, "tracking"); err == nil && len(to) > 0 {
					e := mailtpl.Email{Label: "Tracking", Title: "No visits for 2 hours", Art: "radar",
						Preheader: name + " usually gets visits by now.",
						Body:      []string{fmt.Sprintf("%s usually has about %s visitors every 2 hours, but none arrived in the last 2. Tracking may have stopped: a deploy that dropped the script, a blocked domain, or the site itself being down.", name, comma(week/84))},
						Button:    &mailtpl.Button{Label: "Check the setup", URL: fmt.Sprintf("%s/p/%d/settings?tab=integrations", base, project)},
						After:     []string{"Ask your AI: \"Why did tracking stop in Clearlook?\"."}}
					s.send(ctx, to, name+": no visits for 2 hours", e, "You get this because you chose tracking emails for "+name+". At most one a day.")
				}
			}
		}
	}

	// refused: the busiest unmuted origin today
	muted := s.muted(ctx, project)
	rows, err := s.DB.QueryContext(ctx, `SELECT origin, n FROM tracking_refusals WHERE project_id = ? AND day = ? AND n >= 20 ORDER BY n DESC LIMIT 10`, project, day)
	if err != nil {
		return
	}
	type ref struct {
		origin string
		n      int
	}
	var refs []ref
	for rows.Next() {
		var r ref
		rows.Scan(&r.origin, &r.n)
		refs = append(refs, r)
	}
	rows.Close()
	for _, r := range refs {
		if Muted(r.origin, muted) || !s.claim(ctx, project, "tracking", "refused|"+r.origin+"|"+day) {
			continue
		}
		to, err := s.recipients(ctx, project, "tracking")
		if err != nil || len(to) == 0 {
			return
		}
		e := mailtpl.Email{Label: "Tracking", Title: "Visits refused from " + r.origin, Art: "lock",
			Preheader: fmt.Sprintf("%d events today were turned away.", r.n),
			Body: []string{fmt.Sprintf("%s events from %s were refused today, because that address isn't one of the write key's allowed origins. Those visits aren't counted.", comma(float64(r.n)), r.origin),
				"If it's your site, add it to the key's allowed origins. If it's a preview or staging address, mute it and Clearlook won't tell you again."},
			Button: &mailtpl.Button{Label: "Fix or mute", URL: fmt.Sprintf("%s/p/%d/settings?tab=integrations", base, project)}}
		s.send(ctx, to, name+": visits refused from "+r.origin, e, "You get this because you chose tracking emails for "+name+". At most one a day per address.")
		return // one email per tick
	}
}

// firstProject: the refusal counts are written once per tick, on the first project's turn
func firstProject(s *Service) int64 {
	var id int64
	s.DB.QueryRow(`SELECT min(id) FROM projects`).Scan(&id)
	return id
}

// MountHealth: what tracking looks like now, and muting origins
func (s *Service) MountHealth(mux *http.ServeMux, guard func(string, http.HandlerFunc) http.HandlerFunc) {
	read := func(r *http.Request) int64 {
		var pid int64
		fmt.Sscan(r.PathValue("id"), &pid)
		return pid
	}
	mux.HandleFunc("GET /api/projects/{id}/tracking", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		pid := read(r)
		s.flushRefused(ctx)
		muted := s.muted(ctx, pid)
		type row struct {
			Origin string `json:"origin"`
			N      int    `json:"n"`
			Last   string `json:"last"`
			Muted  bool   `json:"muted"`
		}
		list := []row{}
		rows, err := s.DB.QueryContext(ctx, `SELECT origin, sum(n), max(last_at) FROM tracking_refusals WHERE project_id = ? AND day >= ? GROUP BY origin ORDER BY 2 DESC LIMIT 20`,
			pid, s.now().UTC().AddDate(0, 0, -7).Format("2006-01-02"))
		if err == nil {
			for rows.Next() {
				var x row
				rows.Scan(&x.Origin, &x.N, &x.Last)
				x.Muted = Muted(x.Origin, muted)
				list = append(list, x)
			}
			rows.Close()
		}
		now := s.now().UTC()
		recent := s.visitors(ctx, pid, now.Add(-2*time.Hour), now)
		day := s.visitors(ctx, pid, now.Add(-24*time.Hour), now)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"refused": list, "muted": muted, "visitors_2h": recent, "visitors_24h": day})
	}))
	mux.HandleFunc("PUT /api/projects/{id}/tracking/muted", guard("admin", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Origin string `json:"origin"`
			Muted  bool   `json:"muted"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&in)
		o := strings.TrimSuffix(strings.TrimSpace(in.Origin), "/")
		valid := strings.HasPrefix(o, "*.") && len(o) > 3 && !strings.ContainsAny(o[2:], "*/ ")
		if u, err := url.Parse(o); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.Path == "" {
			valid = true
		}
		w.Header().Set("Content-Type", "application/json")
		if !valid || len(o) > 200 {
			w.WriteHeader(400)
			w.Write([]byte(`{"code":"invalid_origin","message":"Use an address like https://preview.example.com, or *.vercel.app for all of its subdomains."}`))
			return
		}
		if in.Muted {
			s.DB.ExecContext(r.Context(), `INSERT INTO tracking_muted (project_id, origin, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, read(r), o, s.now().UTC().Format(time.RFC3339))
		} else {
			s.DB.ExecContext(r.Context(), `DELETE FROM tracking_muted WHERE project_id = ? AND origin = ?`, read(r), o)
		}
		w.Write([]byte(`{"ok":true}`))
	}))
}
