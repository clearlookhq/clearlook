package links

import (
	"context"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/errpage"
)

// busy: the database didn't answer for a link we don't hold in memory (P4/P5: never a dead end).
// The page tries again by itself, and when the domain belongs to an app it offers the stores, so a
// person who wanted the app still gets it.
func (s *Service) busy(w http.ResponseWriter, domain string) {
	w.Header().Set("Retry-After", "5")
	var buttons []string
	if domain != "" {
		s.mu.RLock()
		var list []*App
		if s.apps != nil {
			list = s.apps.byDomain[domain]
		}
		s.mu.RUnlock()
		for _, a := range list {
			if a.AndroidPackage != "" {
				buttons = append(buttons, `<a class="b" href="`+template.HTMLEscapeString(playURL(a.AndroidPackage, ""))+`">Get `+template.HTMLEscapeString(a.Name)+` on Google Play</a>`)
			}
			if a.IOSAppStoreID != "" {
				buttons = append(buttons, `<a class="b" href="`+template.HTMLEscapeString(appStoreURL(a.IOSAppStoreID, nil))+`">Get `+template.HTMLEscapeString(a.Name)+` on the App Store</a>`)
			}
			break
		}
	}
	extra := `<script>setTimeout(function(){location.reload()},5000)</script><noscript><meta http-equiv="refresh" content="5"></noscript>`
	if len(buttons) > 0 {
		extra = `<p style="display:flex;flex-direction:column;gap:8px;margin-top:16px">` + strings.Join(buttons, "") + `</p>` + extra
	}
	errpage.Write(w, http.StatusServiceUnavailable, errpage.Page{Art: errpage.Offline, Title: "One moment", Body: "This link is fine, but our server is catching its breath. The page tries again in a few seconds.", Extra: template.HTML(extra)})
}

// warmLinks: how many of the newest links are read into memory at start, so they keep working if
// the database goes away later (P5). About 1 KB each.
const warmLinks = 10000

func (s *Service) warm(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE deleted_at IS NULL AND status <> 'paused'
		AND NOT EXISTS (SELECT 1 FROM projects pr JOIN organisations o ON o.id = pr.organisation_id WHERE pr.id = links.project_id AND o.suspended_at IS NOT NULL)
		ORDER BY updated_at DESC LIMIT ?`, warmLinks)
	if err != nil {
		return
	}
	defer rows.Close()
	at := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for rows.Next() {
		if l, err := scanLink(rows); err == nil {
			s.cache[l.Domain+"/"+l.Slug] = &cached{link: l, at: at}
		}
	}
}
