package flags

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* HTTP (FX-3; main PRD FF-15, FF-16, FF-41, FF-42, FF-48, FF-49).
 *
 *   app      /api/projects/{id}/flags…  list, create, read, change (If-Match: version), kill,
 *            revive, archive, restore, history, revert, test (explain one person's result)
 *   public   GET /v1/flags?key=pk_…     the project's ruleset, ETag + 304, cached briefly at the
 *                                       edge and served stale if the origin errors
 *            POST /v1/flags/evaluate     the same ruleset evaluated on the server (one compiled
 *                                       ruleset for both paths: FF-15) */

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	Store  *Store
	UserID func(*http.Request) int64
	// Project turns a public write key into its project (capture's check, origins included)
	Project func(r *http.Request, key string) (int64, error)
	// Country: the visitor's two-letter country from their address (optional; rules on device.country)
	Country func(r *http.Request) string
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
	slog.Warn("flags", "err", err)
	send(w, 500, map[string]string{"code": "internal", "message": "That didn't save. Try again."})
}

func pid(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/flags"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("GET "+p+"/{fid}", guard("viewer", a.get))
	mux.HandleFunc("PUT "+p+"/{fid}", guard("editor", a.update))
	mux.HandleFunc("POST "+p+"/{fid}/kill", guard("editor", a.act("kill")))
	mux.HandleFunc("POST "+p+"/{fid}/revive", guard("editor", a.act("revive")))
	mux.HandleFunc("POST "+p+"/{fid}/archive", guard("editor", a.act("archive")))
	mux.HandleFunc("POST "+p+"/{fid}/restore", guard("editor", a.act("restore")))
	mux.HandleFunc("GET "+p+"/{fid}/history", guard("viewer", a.history))
	mux.HandleFunc("POST "+p+"/{fid}/revert/{cid}", guard("editor", a.revert))
	mux.HandleFunc("POST "+p+"/{fid}/test", guard("viewer", a.test))
	a.mountGroups(mux, guard)
	mux.HandleFunc("GET /v1/flags", a.ruleset)
	mux.HandleFunc("OPTIONS /v1/flags", cors)
	mux.HandleFunc("POST /v1/flags/evaluate", a.evaluate)
	mux.HandleFunc("OPTIONS /v1/flags/evaluate", cors)
}

func cors(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, If-None-Match")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(204)
}

func source(r *http.Request) string {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return "api"
	}
	return "app"
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Store.List(r.Context(), pid(r), r.URL.Query().Get("archived") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	var version int
	a.Store.DB.QueryRowContext(r.Context(), `SELECT version FROM flag_rulesets WHERE project_id = ?`, pid(r)).Scan(&version)
	send(w, 200, map[string]any{"flags": rows, "ruleset_version": version})
}

func readRow(r *http.Request) (Row, error) {
	var in Row
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		return in, &Problem{400, "invalid_body", "The flag could not be read.", ""}
	}
	return in, nil
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	in, err := readRow(r)
	if err != nil {
		fail(w, err)
		return
	}
	f, err := a.Store.Create(r.Context(), pid(r), a.UserID(r), in, source(r))
	if err != nil {
		fail(w, err)
		return
	}
	slog.Info("audit", "action", "flag_created", "project_id", pid(r), "flag", f.Key, "user_id", a.UserID(r))
	send(w, 201, f)
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	f, err := a.Store.Get(r.Context(), pid(r), r.PathValue("fid"))
	if err != nil {
		send(w, 404, map[string]string{"code": "not_found", "message": "That flag does not exist."})
		return
	}
	w.Header().Set("ETag", strconv.Itoa(f.Version))
	send(w, 200, f)
}

func (a *API) update(w http.ResponseWriter, r *http.Request) {
	in, err := readRow(r)
	if err != nil {
		fail(w, err)
		return
	}
	version, _ := strconv.Atoi(strings.Trim(r.Header.Get("If-Match"), `"`))
	if version == 0 {
		version = in.Version
	}
	comment := in.Comment
	in.Comment = ""
	f, err := a.Store.Update(r.Context(), pid(r), a.UserID(r), r.PathValue("fid"), version, in, source(r), comment)
	if err != nil {
		fail(w, err)
		return
	}
	slog.Info("audit", "action", "flag_changed", "project_id", pid(r), "flag", f.Key, "user_id", a.UserID(r))
	send(w, 200, f)
}

func (a *API) act(what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Reason string `json:"reason"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
		ctx, p, u, id, src := r.Context(), pid(r), a.UserID(r), r.PathValue("fid"), source(r)
		var f *Row
		var err error
		switch what {
		case "kill":
			f, err = a.Store.Kill(ctx, p, u, id, in.Reason, src)
		case "revive":
			f, err = a.Store.Revive(ctx, p, u, id, src)
		case "archive":
			f, err = a.Store.Archive(ctx, p, u, id, src)
		case "restore":
			f, err = a.Store.Restore(ctx, p, u, id, src)
		}
		if err != nil {
			fail(w, err)
			return
		}
		slog.Info("audit", "action", "flag_"+what, "project_id", p, "flag", f.Key, "user_id", u, "reason", in.Reason)
		send(w, 200, f)
	}
}

func (a *API) history(w http.ResponseWriter, r *http.Request) {
	h, err := a.Store.History(r.Context(), pid(r), r.PathValue("fid"))
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, map[string]any{"changes": h})
}

func (a *API) revert(w http.ResponseWriter, r *http.Request) {
	cid, _ := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	f, err := a.Store.Revert(r.Context(), pid(r), a.UserID(r), r.PathValue("fid"), cid, source(r))
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, f)
}

// test explains one person's result (FF-48): the variant, the rule, the bucket, what was missing
func (a *API) test(w http.ResponseWriter, r *http.Request) {
	var c Context
	json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&c)
	f, err := a.Store.Get(r.Context(), pid(r), r.PathValue("fid"))
	if err != nil {
		send(w, 404, map[string]string{"code": "not_found", "message": "That flag does not exist."})
		return
	}
	pub, err := a.Store.Ruleset(r.Context(), pid(r))
	if err != nil {
		fail(w, err)
		return
	}
	c.Now = time.Now()
	c.Groups = append(c.Groups, a.Store.GroupsFor(pid(r), c.UserID, c.DeviceID)...)
	send(w, 200, Evaluate(pub.Ruleset, f.Key, c))
}

func (a *API) key(r *http.Request) string {
	if k := r.URL.Query().Get("key"); k != "" {
		return k
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// ruleset: what SDKs download and evaluate locally (FF-16)
func (a *API) ruleset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	project, err := a.Project(r, a.key(r))
	if err != nil {
		send(w, 503, map[string]string{"code": "unavailable", "message": "Try again shortly."})
		return
	}
	if project == 0 {
		send(w, 401, map[string]string{"code": "invalid_key", "message": "This write key is unknown or revoked."})
		return
	}
	pub, err := a.Store.Ruleset(r.Context(), project)
	if err != nil {
		send(w, 503, map[string]string{"code": "unavailable", "message": "Try again shortly."})
		return
	}
	w.Header().Set("ETag", pub.ETag)
	w.Header().Set("Cache-Control", "public, max-age=30, stale-while-revalidate=60, stale-if-error=86400")
	w.Header().Set("Vary", "Origin")
	if r.Header.Get("If-None-Match") == pub.ETag {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(pub.Body)
}

// evaluate: the same ruleset, evaluated here, for servers and SDKs that don't evaluate locally
func (a *API) evaluate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	var in struct {
		Key string `json:"key"`
		Context
		Flags []string `json:"flags"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "Send {key, device_id, user_id, properties}."})
		return
	}
	k := in.Key
	if k == "" {
		k = a.key(r)
	}
	project, err := a.Project(r, k)
	if err != nil || project == 0 {
		send(w, 401, map[string]string{"code": "invalid_key", "message": "This write key is unknown or revoked."})
		return
	}
	pub, err := a.Store.Ruleset(r.Context(), project)
	if err != nil {
		send(w, 503, map[string]string{"code": "unavailable", "message": "Try again shortly."})
		return
	}
	in.Context.Now = time.Now()
	in.Context.Groups = a.Store.GroupsFor(project, in.Context.UserID, in.Context.DeviceID)
	keys := in.Flags
	if len(keys) == 0 {
		for k := range pub.Ruleset.Flags {
			keys = append(keys, k)
		}
	}
	out := map[string]Result{}
	for _, k := range keys {
		out[k] = Evaluate(pub.Ruleset, k, in.Context)
	}
	send(w, 200, map[string]any{"version": pub.Ruleset.Version, "flags": out})
}
