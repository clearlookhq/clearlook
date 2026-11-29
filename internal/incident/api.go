package incident

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/clearlookhq/clearlook/internal/auth"
)

// Mount adds the switches for the person who runs the server:
//
//	GET  /api/instance/incident            the switches
//	POST /api/instance/incident            {"switch": "script_off", "on": true}
//	POST /api/instance/incident/sessions   end every session but yours
//	POST /api/instance/incident/ai         end every AI app's access
func (s *Service) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc, who func(*http.Request) *auth.Who) {
	admin := func(h func(http.ResponseWriter, *http.Request, *auth.Who)) http.HandlerFunc {
		return person(func(w http.ResponseWriter, r *http.Request) {
			u := who(r)
			if u == nil || !u.Admin {
				send(w, 403, map[string]string{"code": "forbidden", "message": "Only the person who runs this server can do this."})
				return
			}
			h(w, r, u)
		})
	}
	mux.HandleFunc("GET /api/instance/incident", admin(func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
		s.mu.Lock()
		s.at = s.at.AddDate(-1, 0, 0) // read fresh
		s.mu.Unlock()
		send(w, 200, s.Now(r.Context()))
	}))
	mux.HandleFunc("POST /api/instance/incident", admin(func(w http.ResponseWriter, r *http.Request, u *auth.Who) {
		var b struct {
			Switch string `json:"switch"`
			On     bool   `json:"on"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b)
		if err := Set(r.Context(), s.DB, b.Switch, b.On, fmt.Sprintf("app:%d", u.UserID)); err != nil {
			send(w, 400, map[string]string{"code": "bad_switch", "message": err.Error()})
			return
		}
		s.mu.Lock()
		s.at = s.at.AddDate(-1, 0, 0)
		s.mu.Unlock()
		send(w, 200, s.Now(r.Context()))
	}))
	mux.HandleFunc("POST /api/instance/incident/sessions", admin(func(w http.ResponseWriter, r *http.Request, u *auth.Who) {
		n, err := EndSessions(r.Context(), s.DB, u.SessionID, fmt.Sprintf("app:%d", u.UserID))
		if err != nil {
			send(w, 500, map[string]string{"code": "internal", "message": "That did not work. Try again, or use the shell: platform incident end-sessions"})
			return
		}
		send(w, 200, map[string]int64{"ended": n})
	}))
	mux.HandleFunc("POST /api/instance/incident/ai", admin(func(w http.ResponseWriter, r *http.Request, u *auth.Who) {
		n, err := EndAI(r.Context(), s.DB, fmt.Sprintf("app:%d", u.UserID))
		if err != nil {
			send(w, 500, map[string]string{"code": "internal", "message": "That did not work. Try again, or use the shell: platform incident end-ai"})
			return
		}
		send(w, 200, map[string]int64{"tokens": n})
	}))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
