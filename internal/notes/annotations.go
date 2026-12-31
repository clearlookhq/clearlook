package notes

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sort"
	"time"
)

/* Annotations (Databuddy PRD DD-10): everything worth marking on a chart, in one read, most made
 * without anyone typing: notes (people and AI), production deploys, uptime outages, status page
 * incidents, campaigns (the first link made for each), and Google's confirmed search updates. */

// Annotation is one moment on a chart
type Annotation struct {
	Kind   string `json:"kind"` // note | deploy | outage | incident | campaign | google
	At     string `json:"at"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Href   string `json:"href,omitempty"`
	ID     string `json:"id,omitempty"` // a note's id, so it can be removed
}

// Annotations lists a project's annotations between from and to (RFC 3339), oldest first
func Annotations(ctx context.Context, db *sql.DB, project int64, from, to string) []Annotation {
	out := []Annotation{}
	each := func(q string, args []any, f func(rows *sql.Rows) Annotation) {
		rows, err := db.QueryContext(ctx, q, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			out = append(out, f(rows))
		}
	}
	str := func(s sql.NullString) string { return s.String }
	if ns, err := List(db, project, from, to); err == nil {
		for _, n := range ns {
			out = append(out, Annotation{Kind: "note", At: n.At, Label: n.Text, Detail: n.By, ID: n.ID})
		}
	}
	each(`SELECT version, coalesce(ready_at, first_seen), commit_message, url FROM releases
		WHERE project_id = ? AND environment = 'production' AND status = 'ready' AND coalesce(ready_at, first_seen) BETWEEN ? AND ? LIMIT 200`,
		[]any{project, from, to}, func(r *sql.Rows) Annotation {
			var v, at string
			var msg, u sql.NullString
			r.Scan(&v, &at, &msg, &u)
			return Annotation{Kind: "deploy", At: at, Label: "Deploy " + v, Detail: str(msg), Href: str(u)}
		})
	each(`SELECT o.started_at, m.name, o.summary FROM uptime_outages o JOIN monitors m ON m.id = o.monitor_id
		WHERE m.project_id = ? AND o.false_alarm = 0 AND o.started_at BETWEEN ? AND ? LIMIT 100`,
		[]any{project, from, to}, func(r *sql.Rows) Annotation {
			var at, name, sum string
			r.Scan(&at, &name, &sum)
			return Annotation{Kind: "outage", At: at, Label: name + " was down", Detail: sum, Href: fmt.Sprintf("/p/%d/uptime", project)}
		})
	each(`SELECT coalesce(i.starts_at, i.created_at), i.title, i.impact FROM status_incidents i JOIN status_pages p ON p.id = i.page_id
		WHERE p.project_id = ? AND i.state <> 'draft' AND coalesce(i.starts_at, i.created_at) BETWEEN ? AND ? LIMIT 100`,
		[]any{project, from, to}, func(r *sql.Rows) Annotation {
			var at, title, impact string
			r.Scan(&at, &title, &impact)
			return Annotation{Kind: "incident", At: at, Label: title, Detail: "Incident, " + impact}
		})
	each(`SELECT campaign, min(created_at), count(*) FROM links WHERE project_id = ? AND deleted_at IS NULL AND campaign <> ''
		GROUP BY campaign HAVING min(created_at) BETWEEN ? AND ? LIMIT 100`,
		[]any{project, from, to}, func(r *sql.Rows) Annotation {
			var c, at string
			var n int
			r.Scan(&c, &at, &n)
			d := "First link of the campaign"
			if n > 1 {
				d = fmt.Sprintf("Campaign started, %d links", n)
			}
			return Annotation{Kind: "campaign", At: at, Label: c, Detail: d, Href: fmt.Sprintf("/p/%d/links", project)}
		})
	each(`SELECT started_at, title, coalesce(ended_at, ''), url FROM google_updates WHERE started_at BETWEEN ? AND ? ORDER BY started_at DESC LIMIT 20`,
		[]any{from, to}, func(r *sql.Rows) Annotation {
			var at, title, end, u string
			r.Scan(&at, &title, &end, &u)
			d := "Google's own notice, still going"
			if t, err := time.Parse(time.RFC3339, end); err == nil {
				d = "Google's own notice, finished " + t.Format("2 January")
			}
			return Annotation{Kind: "google", At: at, Label: title, Detail: d, Href: u}
		})
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

func (a *API) annotations(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = "0000"
	}
	if to == "" {
		to = "9999"
	}
	send(w, 200, map[string]any{"annotations": Annotations(r.Context(), a.DB, pid(r), from, to)})
}
