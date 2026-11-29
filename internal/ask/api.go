package ask

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// GET  /api/ask/status                 {enabled, model, can_configure}
// GET  /api/instance/ai                admin: the settings (never the key)
// PUT  /api/instance/ai                admin: {base_url, model, api_key?} ("" base_url switches AI off)
// POST /api/instance/ai/test           admin: one tiny request to the model
// POST /api/projects/{id}/ask          {question} → Answer
func (s *Service) Mount(mux *http.ServeMux, guard Guard, person func(http.HandlerFunc) http.HandlerFunc) {
	s.mountContext(mux, guard)
	mux.HandleFunc("GET /api/ask/status", person(s.status))
	mux.HandleFunc("GET /api/instance/ai", person(s.getConfig))
	mux.HandleFunc("PUT /api/instance/ai", person(s.putConfig))
	mux.HandleFunc("POST /api/instance/ai/test", person(s.test))
	mux.HandleFunc("POST /api/projects/{id}/ask", guard("viewer", s.ask))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]string {
	return map[string]string{"code": code, "message": msg}
}

func (s *Service) status(w http.ResponseWriter, r *http.Request) {
	c := s.Config(r.Context())
	send(w, 200, map[string]any{"enabled": c.Ready(), "model": c.Model, "can_configure": s.Admin(r)})
}

func (s *Service) getConfig(w http.ResponseWriter, r *http.Request) {
	if !s.Admin(r) {
		send(w, 403, problem("forbidden", "Only an instance admin can see this."))
		return
	}
	send(w, 200, s.Config(r.Context()))
}

func (s *Service) putConfig(w http.ResponseWriter, r *http.Request) {
	if !s.Admin(r) {
		send(w, 403, problem("forbidden", "Only an instance admin can change this."))
		return
	}
	if s.Config(r.Context()).FromEnv {
		send(w, 409, problem("set_by_environment", "AI is set by AI_BASE_URL on the server. Change it there."))
		return
	}
	var b struct {
		Provider string  `json:"provider"`
		BaseURL  string  `json:"base_url"`
		Model    string  `json:"model"`
		Key      *string `json:"api_key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&b); err != nil {
		send(w, 400, problem("invalid_body", "The settings could not be read."))
		return
	}
	base := strings.TrimRight(strings.TrimSpace(b.BaseURL), "/")
	model := strings.TrimSpace(b.Model)
	switch b.Provider {
	case "":
		// switching AI off
	case "anthropic":
		base = ""
		if model == "" {
			model = ClaudeModel
		}
		if (b.Key == nil || strings.TrimSpace(*b.Key) == "") && !s.Config(r.Context()).HasKey {
			send(w, 400, map[string]string{"code": "invalid_key", "message": "Paste an Anthropic API key.", "field": "api_key"})
			return
		}
	case "openai":
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			send(w, 400, map[string]string{"code": "invalid_url", "message": "Paste the address that ends in /v1, like https://api.openai.com/v1.", "field": "base_url"})
			return
		}
		if model == "" {
			send(w, 400, map[string]string{"code": "invalid_model", "message": "Name the model to use.", "field": "model"})
			return
		}
	default:
		send(w, 400, problem("invalid_provider", "Pick Anthropic or an OpenAI-compatible address."))
		return
	}
	if b.Key != nil {
		k := strings.TrimSpace(*b.Key)
		b.Key = &k
	}
	if err := s.save(r.Context(), b.Provider, base, model, b.Key); err != nil {
		send(w, 500, problem("internal", "The settings could not be saved."))
		return
	}
	send(w, 200, s.Config(r.Context()))
}

func (s *Service) test(w http.ResponseWriter, r *http.Request) {
	if !s.Admin(r) {
		send(w, 403, problem("forbidden", "Only an instance admin can test this."))
		return
	}
	c := s.Config(r.Context())
	start := time.Now()
	reply, err := s.chat(r.Context(), c, []message{{Role: "user", Content: `Reply with the single word: ready`}}, false)
	if err != nil {
		send(w, 200, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	send(w, 200, map[string]any{"ok": true, "message": fmt.Sprintf("%s answered in %.1f s: %q", c.Model, time.Since(start).Seconds(), strings.TrimSpace(reply))})
}

// allow keeps one person to 40 questions an hour.
func (s *Service) allow(uid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.asked == nil {
		s.asked = map[int64][]time.Time{}
	}
	cut := time.Now().Add(-time.Hour)
	keep := s.asked[uid][:0]
	for _, t := range s.asked[uid] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 40 {
		s.asked[uid] = keep
		return false
	}
	s.asked[uid] = append(keep, time.Now())
	return true
}

func (s *Service) ask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c := s.Config(ctx)
	if !c.Ready() {
		send(w, 409, problem("ai_off", "AI is not set up on this server yet."))
		return
	}
	var b struct {
		Question string `json:"question"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b)
	q := strings.TrimSpace(b.Question)
	if q == "" || len([]rune(q)) > 500 {
		send(w, 400, map[string]string{"code": "invalid_question", "message": "Ask in a sentence, up to 500 characters.", "field": "question"})
		return
	}
	if !s.allow(s.UserID(r)) {
		w.Header().Set("Retry-After", "600")
		send(w, 429, problem("rate_limited", "That is 40 questions this hour. Try again a little later."))
		return
	}
	sc, err := s.schema(ctx, pid)
	if err != nil {
		send(w, 500, problem("internal", "Your events could not be read."))
		return
	}
	if len(sc.Events) == 0 {
		send(w, 200, Answer{Kind: "none", Reply: "There is no data here yet. Connect your site first, then ask again.", Model: c.Model})
		return
	}
	msgs := []message{{Role: "system", Content: sc.prompt() + s.readContext(ctx, pid).promptPart()}, {Role: "user", Content: q}}
	var a Answer
	// one setup, checked; a wrong one goes back once with what was wrong
	for try := 0; ; try++ {
		reply, err := s.chat(ctx, c, msgs, true)
		if err != nil {
			slog.Warn("ask: model", "err", err)
			send(w, 502, problem("model_failed", err.Error()))
			return
		}
		a = Answer{}
		perr := json.Unmarshal(jsonIn(reply), &a)
		if perr == nil && a.Kind == "none" {
			break
		}
		if perr == nil {
			perr = sc.check(&a)
		}
		if perr == nil {
			break
		}
		if try == 1 {
			send(w, 422, problem("not_understood", "The question could not be turned into a chart. Try naming an event or a page."))
			return
		}
		msgs = append(msgs, message{Role: "assistant", Content: reply}, message{Role: "user", Content: "That setup is not valid: " + perr.Error() + ". Reply with corrected JSON only."})
	}
	a.Model = c.Model
	if a.Kind == "none" {
		if a.Reply == "" {
			a.Reply = "That is not something these charts can answer."
		}
		a.Def = nil
		send(w, 200, a)
		return
	}
	a.Spec = specFor(a, sc.Timezone, time.Now())
	raw, _ := json.Marshal(a.Spec)
	res, err := s.Run(ctx, pid, raw)
	if err != nil {
		send(w, 422, problem("query_failed", "The chart could not be made: "+err.Error()))
		return
	}
	// the sentence, from the totals only
	sum, err := s.chat(ctx, c, []message{
		{Role: "system", Content: `You answer a question about website analytics from the totals of a chart, in one to three short sentences. Use the numbers given, round them, never invent any. Plain words, no event codes like "$pageview", no markdown, no dashes. If the totals cannot answer the question, say what they do show. Today is ` + sc.Today + "."},
		{Role: "user", Content: fmt.Sprintf("Question: %s\nChart: %s (%s)\nSetup: %s\nTotals: %s", q, a.Title, a.Kind, mustJSON(a.Def), digest(a.Kind, res))},
	}, false)
	if err != nil {
		sum = "Here is the chart for that. The model could not describe it this time."
	}
	a.Answer = strings.TrimSpace(sum)
	send(w, 200, a)
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

var _ = context.Background
