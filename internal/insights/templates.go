package insights

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Dashboard templates: one JSON file each (copied from apps/app/templates). A template names
// placeholders; the user maps each to their own event or account type, every {{key}} in a tile is
// replaced, and the dashboard and its insights are created in one transaction.

//go:embed templates/*.json
var templateFiles embed.FS

type Placeholder struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Hint    string   `json:"hint,omitempty"`
	Kind    string   `json:"kind"`
	Suggest []string `json:"suggest,omitempty"`
}

type Template struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	Placeholders []Placeholder     `json:"placeholders"`
	Tiles        []json.RawMessage `json:"tiles"`
}

var (
	tplOnce sync.Once
	tplList []Template
	order   = []string{"product-overview", "activation", "retention", "feature-adoption", "b2b-account-health", "marketing-acquisition", "web-overview"}
)

func rank(id string) int {
	for i, x := range order {
		if x == id {
			return i
		}
	}
	return 99
}

func Templates() []Template {
	tplOnce.Do(func() {
		names, _ := fs.Glob(templateFiles, "templates/*.json")
		sort.Strings(names)
		for _, n := range names {
			b, _ := templateFiles.ReadFile(n)
			var t Template
			if json.Unmarshal(b, &t) == nil && t.ID != "" {
				tplList = append(tplList, t)
			}
		}
		sort.SliceStable(tplList, func(i, j int) bool { return rank(tplList[i].ID) < rank(tplList[j].ID) })
	})
	return tplList
}

var holeRe = regexp.MustCompile(`\{\{(\w+)\}\}`)

// fill replaces {{key}} everywhere in a JSON value, escaped as JSON string content
func fill(raw json.RawMessage, m map[string]string) json.RawMessage {
	return json.RawMessage(holeRe.ReplaceAllStringFunc(string(raw), func(s string) string {
		b, _ := json.Marshal(m[holeRe.FindStringSubmatch(s)[1]])
		return string(b[1 : len(b)-1])
	}))
}

func (a *API) listTemplates(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, t := range Templates() {
		n := 0
		for _, x := range t.Tiles {
			var tt struct{ Type string }
			json.Unmarshal(x, &tt)
			if tt.Type == "insight" {
				n++
			}
		}
		ph := t.Placeholders
		if ph == nil {
			ph = []Placeholder{}
		}
		out = append(out, map[string]any{"id": t.ID, "name": t.Name, "description": t.Description, "placeholders": ph, "tiles": n})
	}
	send(w, 200, map[string]any{"templates": out})
}

func (a *API) fromTemplate(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Template string         `json:"template"`
		Mapping  map[string]any `json:"mapping"`
		Name     *string        `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&b)
	var t *Template
	for i, x := range Templates() {
		if x.ID == b.Template {
			t = &Templates()[i]
		}
	}
	if t == nil {
		send(w, 404, problem("not_found", "That template does not exist."))
		return
	}
	m := map[string]string{}
	for _, p := range t.Placeholders {
		v := ""
		if x, ok := b.Mapping[p.Key]; ok && x != nil {
			if s, ok := x.(string); ok {
				v = s
			} else {
				j, _ := json.Marshal(x)
				v = string(j)
			}
		}
		v = strings.TrimSpace(v)
		if v == "" || len([]rune(v)) > 200 {
			send(w, 400, problem("missing_mapping", `Pick something for "`+p.Label+`".`, p.Key))
			return
		}
		m[p.Key] = v
	}
	ctx := r.Context()
	owner := a.who(r) // before the transaction: tiny mode may have a single connection
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, problem("internal", "The dashboard could not be made."))
		return
	}
	defer tx.Rollback()
	ts := iso(now())
	tiles := []Tile{}
	for _, raw := range t.Tiles {
		var x struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			W       int    `json:"w"`
			Insight struct {
				Name string          `json:"name"`
				Kind string          `json:"kind"`
				Def  json.RawMessage `json:"def"`
			} `json:"insight"`
		}
		if json.Unmarshal(fill(raw, m), &x) != nil {
			continue
		}
		w1 := x.W
		if w1 < 1 || w1 > 3 {
			w1 = 1
		}
		if x.Type == "insight" {
			def := x.Insight.Def
			if len(def) == 0 {
				def = json.RawMessage("{}")
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO insights (project_id, name, kind, query_spec, spec_version, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, ?)`,
				pid(r), x.Insight.Name, x.Insight.Kind, string(def), ts, ts)
			if err != nil {
				send(w, 500, problem("internal", "The dashboard could not be made."))
				return
			}
			id, _ := res.LastInsertId()
			tiles = append(tiles, Tile{ID: uuid(), Type: "insight", InsightID: &id, W: w1})
		} else {
			if x.Type == "heading" {
				w1 = 3
			}
			text := x.Text
			tiles = append(tiles, Tile{ID: uuid(), Type: x.Type, Text: &text, W: w1})
		}
	}
	name := t.Name
	if b.Name != nil {
		if n := cut(strings.TrimSpace(*b.Name), 200); n != "" {
			name = n
		}
	}
	layout, _ := json.Marshal(tiles)
	res, err := tx.ExecContext(ctx, `INSERT INTO dashboards (project_id, name, description, layout, template, owner_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pid(r), name, t.Description, string(layout), t.ID, owner, ts, ts)
	if err != nil {
		send(w, 500, problem("internal", "The dashboard could not be made."))
		return
	}
	id, _ := res.LastInsertId()
	if tx.Commit() != nil {
		send(w, 500, problem("internal", "The dashboard could not be made."))
		return
	}
	send(w, 200, map[string]any{"id": id})
}
