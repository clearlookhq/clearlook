package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"path"
	"sort"
	"strings"
	"text/template"
)

/* ─────────────────────────────────────────────────────────
 * SKILLS (AI agents PRD 2): the playbooks Clearlook ships beside its
 * tools. Fixed templates in the binary, filled only with safe values:
 * the site's name and domain, the project slug, the time zone, the
 * goals' names, and which parts are on (replays, speed). Never
 * anything a visitor can write (page titles, URLs, error messages,
 * campaign names). The same inputs always give the same bytes, so a
 * client's approval holds until something really changes.
 * ───────────────────────────────────────────────────────── */

//go:embed skills
var skillFS embed.FS

// SkillValues are the only things a skill is tailored with.
type SkillValues struct {
	Site, Domain, Project, Timezone string
	Goals                           []string
	Replays, Speed                  bool
}

// SkillFile is one file of a rendered skill.
type SkillFile struct {
	Path   string // relative to the skill, like SKILL.md or references/thresholds.md
	Body   []byte
	SHA256 string
}

// Skill is one rendered skill.
type Skill struct {
	Name, Description string
	Files             []SkillFile
}

// SkillNames lists the skills in the binary, in a stable order.
func SkillNames() []string {
	ents, _ := fs.ReadDir(skillFS, "skills")
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// RenderSkill fills one skill's files with v.
func RenderSkill(name string, v SkillValues) (Skill, error) {
	sk := Skill{Name: name}
	root := "skills/" + name
	err := fs.WalkDir(skillFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := skillFS.ReadFile(p)
		if err != nil {
			return err
		}
		t, err := template.New(path.Base(p)).Option("missingkey=error").Parse(string(raw))
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := t.Execute(&b, v); err != nil {
			return err
		}
		sum := sha256.Sum256(b.Bytes())
		sk.Files = append(sk.Files, SkillFile{Path: strings.TrimPrefix(p, root+"/"), Body: b.Bytes(), SHA256: hex.EncodeToString(sum[:])})
		return nil
	})
	if err != nil {
		return sk, err
	}
	sort.Slice(sk.Files, func(i, j int) bool {
		// SKILL.md first, then the rest by path
		if sk.Files[i].Path == "SKILL.md" || sk.Files[j].Path == "SKILL.md" {
			return sk.Files[i].Path == "SKILL.md"
		}
		return sk.Files[i].Path < sk.Files[j].Path
	})
	sk.Description = frontmatter(sk.Files[0].Body)["description"]
	return sk, nil
}

// frontmatter reads the simple key: value lines between the first two --- lines.
func frontmatter(b []byte) map[string]string {
	out := map[string]string{}
	s := string(b)
	if !strings.HasPrefix(s, "---\n") {
		return out
	}
	end := strings.Index(s[4:], "\n---")
	if end < 0 {
		return out
	}
	for _, line := range strings.Split(s[4:4+end], "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// skillValues works out the safe values for this caller: their default project (or their first).
func (s *Service) skillValues(ctx context.Context) SkillValues {
	v := SkillValues{Timezone: "UTC"}
	list, err := s.projects(ctx)
	if err != nil || len(list) == 0 {
		return v
	}
	p := list[0]
	if c := callerOf(ctx); c != nil && c.who.Connection != 0 {
		var def int64
		s.Meta.QueryRowContext(ctx, `SELECT coalesce(default_project, 0) FROM mcp_connections WHERE id = ?`, c.who.Connection).Scan(&def)
		for _, x := range list {
			if x.ID == def {
				p = x
			}
		}
	}
	v.Site, v.Project, v.Timezone = p.Name, slugOf(p.Name), orUTC(p.Timezone)
	var site, replays string
	s.Meta.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), ''), coalesce(json_extract(settings, '$.replay.enabled'), 0) FROM projects WHERE id = ?`, p.ID).Scan(&site, &replays)
	v.Domain = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://"), "/")
	v.Replays = replays == "1" || replays == "true"
	rows, err := s.Meta.QueryContext(ctx, `SELECT name FROM web_goals WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at LIMIT 8`, p.ID)
	if err == nil {
		for rows.Next() {
			var g string
			rows.Scan(&g)
			v.Goals = append(v.Goals, clean(trunc(g, 60)))
		}
		rows.Close()
	}
	v.Site = clean(trunc(v.Site, 80))
	return v
}
