package experiments

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
)

/* HTTP (FX-10, FX-12, FX-13):
 *   GET    /api/projects/{id}/experiments                    the list, each with its latest verdict
 *   POST   /api/projects/{id}/experiments                    set one up (a draft)
 *   GET    /api/projects/{id}/experiments/{eid}              one, with its latest snapshot
 *   POST   /api/projects/{id}/experiments/{eid}/start        start: the flag sends every exposure
 *   POST   /api/projects/{id}/experiments/{eid}/refresh      Refresh now (at most once per 10 minutes)
 *   POST   /api/projects/{id}/experiments/{eid}/end          {decision: ship:<variant> | stop, note, remove_by}
 *   POST   /api/projects/{id}/experiments/{eid}/archive      {flag: true also archives the flag} */

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	*Service
	UserID func(*http.Request) int64
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	var p *Problem
	if errors.As(err, &p) {
		out := map[string]string{"code": p.Code, "message": p.Message}
		if p.Field != "" {
			out["field"] = p.Field
		}
		send(w, p.Status, out)
		return
	}
	slog.Warn("experiments", "err", err)
	send(w, 500, map[string]string{"code": "internal", "message": "That didn't work. Try again."})
}

func pid(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func read(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v)
}

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/experiments"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("GET "+p+"/{eid}", guard("viewer", a.get))
	mux.HandleFunc("POST "+p+"/{eid}/start", guard("editor", a.start))
	mux.HandleFunc("POST "+p+"/{eid}/refresh", guard("viewer", a.refresh))
	mux.HandleFunc("POST "+p+"/{eid}/end", guard("editor", a.end))
	mux.HandleFunc("POST "+p+"/{eid}/archive", guard("editor", a.archive))
}

type withResult struct {
	*Experiment
	Result *Result `json:"result"`
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	es, err := a.List(r.Context(), pid(r))
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]withResult, 0, len(es))
	for _, e := range es {
		res, _ := a.Latest(r.Context(), e.ID)
		out = append(out, withResult{e, res})
	}
	send(w, 200, map[string]any{"experiments": out, "hosted_limit": map[bool]int{true: HostedRunning, false: 0}[a.Hosted]})
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var in Experiment
	if read(r, &in) != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "The form could not be read."})
		return
	}
	e, err := a.Create(r.Context(), pid(r), a.UserID(r), in)
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 201, e)
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	e, err := a.Get(r.Context(), pid(r), r.PathValue("eid"))
	if err != nil {
		fail(w, err)
		return
	}
	res, _ := a.Latest(r.Context(), e.ID)
	// a running experiment with no snapshot yet gets its first one now
	if res == nil && e.Status == "running" {
		res, _ = a.Refresh(r.Context(), pid(r), e.ID, false)
	}
	send(w, 200, withResult{e, res})
}

func (a *API) start(w http.ResponseWriter, r *http.Request) {
	e, err := a.Start(r.Context(), pid(r), a.UserID(r), r.PathValue("eid"))
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, e)
}

func (a *API) refresh(w http.ResponseWriter, r *http.Request) {
	res, err := a.Refresh(r.Context(), pid(r), r.PathValue("eid"), true)
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, res)
}

func (a *API) end(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
		RemoveBy string `json:"remove_by"`
	}
	if read(r, &b) != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "The form could not be read."})
		return
	}
	e, err := a.End(r.Context(), pid(r), a.UserID(r), r.PathValue("eid"), b.Decision, b.Note, b.RemoveBy)
	if err != nil {
		fail(w, err)
		return
	}
	// the final snapshot, over the whole run
	a.Refresh(r.Context(), pid(r), e.ID, false)
	send(w, 200, e)
}

func (a *API) archive(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Flag bool `json:"flag"`
	}
	read(r, &b)
	e, err := a.Archive(r.Context(), pid(r), a.UserID(r), r.PathValue("eid"), b.Flag)
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, e)
}
