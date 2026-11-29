package mcp

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* ─────────────────────────────────────────────────────────
 * SKILLS OVER MCP (io.modelcontextprotocol/skills, SEP-2640, spec
 * "beta" of 2026-11-23): the five playbooks served as skills.
 *
 *   declare    capabilities.extensions["io.modelcontextprotocol/skills"]
 *              = {} (no directory reads), with resources
 *   list/get   each skill: uri of its SKILL.md, the frontmatter as
 *              JSON, and every file with "sha256:<hex>" and size;
 *              ttlMs 300000, cacheScope private (tailored per person)
 *   files      resources/read at skill://clearlook/<name>/<file>,
 *              text/markdown
 * ───────────────────────────────────────────────────────── */

const skillsExt = "io.modelcontextprotocol/skills"

type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillEntry struct {
	URI         string          `json:"uri"`
	Frontmatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

type listSkillsParams struct {
	sdk.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type listSkillsResult struct {
	sdk.ResultBase
	ResultType string       `json:"resultType"`
	Skills     []skillEntry `json:"skills"`
	TTLMs      int          `json:"ttlMs"`
	CacheScope string       `json:"cacheScope"`
}

type getSkillParams struct {
	sdk.ParamsBase
	URI string `json:"uri"`
}

type getSkillResult struct {
	sdk.ResultBase
	ResultType string     `json:"resultType"`
	Skill      skillEntry `json:"skill"`
	TTLMs      int        `json:"ttlMs"`
	CacheScope string     `json:"cacheScope"`
}

func skillURI(name, file string) string { return "skill://clearlook/" + name + "/" + file }

func entryOf(sk Skill) skillEntry {
	fm := map[string]any{}
	for k, v := range frontmatter(sk.Files[0].Body) {
		fm[k] = v
	}
	e := skillEntry{URI: skillURI(sk.Name, "SKILL.md"), Frontmatter: fm}
	for _, f := range sk.Files {
		e.Resources = append(e.Resources, skillResource{URI: skillURI(sk.Name, f.Path), Digest: "sha256:" + f.SHA256, Size: len(f.Body)})
	}
	return e
}

// skillsExtension serves the skills to clients that support them.
func (s *Service) skillsExtension(srv *sdk.Server, c *caller) {
	if !c.grants["mcp:read"] {
		return
	}
	render := func(ctx context.Context) []Skill {
		v := s.skillValues(ctx)
		var out []Skill
		for _, n := range SkillNames() {
			if sk, err := RenderSkill(n, v); err == nil {
				out = append(out, sk)
			}
		}
		return out
	}
	sdk.AddReceivingCustomMethod(srv, "skills/list", func(ctx context.Context, _ *sdk.ServerSession, _ *listSkillsParams) (*listSkillsResult, error) {
		res := &listSkillsResult{ResultType: "complete", TTLMs: 300_000, CacheScope: "private", Skills: []skillEntry{}}
		for _, sk := range render(ctx) {
			res.Skills = append(res.Skills, entryOf(sk))
		}
		return res, nil
	})
	sdk.AddReceivingCustomMethod(srv, "skills/get", func(ctx context.Context, _ *sdk.ServerSession, p *getSkillParams) (*getSkillResult, error) {
		for _, sk := range render(ctx) {
			if skillURI(sk.Name, "SKILL.md") == p.URI {
				return &getSkillResult{ResultType: "complete", TTLMs: 300_000, CacheScope: "private", Skill: entryOf(sk)}, nil
			}
		}
		return nil, &jsonrpc.Error{Code: -32602, Message: "No skill is served at " + clean(trunc(p.URI, 120))}
	})
	// every file, readable through resources/read
	for _, n := range SkillNames() {
		sk, err := RenderSkill(n, SkillValues{Site: "your site", Project: "your-project", Timezone: "UTC"})
		if err != nil {
			continue
		}
		for _, f := range sk.Files {
			name, file := n, f.Path
			uri := skillURI(name, file)
			r := &sdk.Resource{URI: uri, Name: name + "/" + file, MIMEType: "text/markdown"}
			if file == "SKILL.md" {
				r.Name, r.Description = name, sk.Description
			}
			srv.AddResource(r, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
				full, err := RenderSkill(name, s.skillValues(ctx))
				if err != nil {
					return nil, &jsonrpc.Error{Code: -32603, Message: "The skill could not be made."}
				}
				for _, ff := range full.Files {
					if ff.Path == file {
						return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: "text/markdown", Text: string(ff.Body)}}}, nil
					}
				}
				return nil, &jsonrpc.Error{Code: -32602, Message: "No file at " + strings.TrimSpace(uri)}
			})
		}
	}
}
