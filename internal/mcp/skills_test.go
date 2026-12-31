package mcp

import (
	"strings"
	"testing"
)

func TestSkills(t *testing.T) {
	names := SkillNames()
	want := []string{"check-a-release", "investigate-a-drop", "set-up-clearlook", "triage-errors", "weekly-site-check-up"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("skills: %v", names)
	}
	v := SkillValues{Site: "Tandem", Domain: "tandem.example", Project: "tandem", Timezone: "Africa/Lagos", Goals: []string{"Sign up", "Purchase"}, Replays: true}
	for _, n := range names {
		a, err := RenderSkill(n, v)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		b, _ := RenderSkill(n, v)
		if a.Files[0].SHA256 != b.Files[0].SHA256 {
			t.Errorf("%s: the same values gave different bytes", n)
		}
		md := string(a.Files[0].Body)
		fm := frontmatter(a.Files[0].Body)
		// authoring rules (agentskills.io, Anthropic's guidance)
		if a.Files[0].Path != "SKILL.md" || fm["name"] != n || len(n) > 64 || strings.Contains(n, "claude") || strings.Contains(n, "anthropic") {
			t.Errorf("%s: name rules", n)
		}
		if d := fm["description"]; d == "" || len(d) > 1024 {
			t.Errorf("%s: description", n)
		}
		if lines := strings.Count(md, "\n"); lines > 200 {
			t.Errorf("%s: %d lines, keep under 200", n, lines)
		}
		if !strings.Contains(md, "## Gotchas") || !strings.Contains(md, "clearlook:") {
			t.Errorf("%s: needs a Gotchas section and full tool names", n)
		}
		if strings.Contains(md, "{{") || strings.Contains(md, "<no value>") {
			t.Errorf("%s: unfilled template", n)
		}
	}
	// values change what's said
	off, _ := RenderSkill("investigate-a-drop", SkillValues{Site: "Tiny", Project: "tiny", Timezone: "UTC"})
	if !strings.Contains(string(off.Files[0].Body), "Replays are off") {
		t.Error("replays off isn't said")
	}
}

// Every tool a skill names must exist, so a playbook never points at nothing.
func TestSkillToolsExist(t *testing.T) {
	known := map[string]bool{}
	for _, n := range []string{"list_projects", "get_install_config", "verify_install", "get_schema", "list_metrics", "query_metric", "query_analysis",
		"get_overview", "get_tracking_health", "list_errors", "get_error", "list_incidents", "list_links", "diagnose_site", "list_issues", "get_issue", "verify_issue", "query", "get_timeseries", "compare_periods",
		"breakdown", "get_funnel", "list_releases", "get_error_impact", "list_replays", "get_replay_summary", "get_web_vitals", "list_anomalies", "get_playbook", "investigate"} {
		known[n] = true
	}
	for _, n := range SkillNames() {
		sk, _ := RenderSkill(n, SkillValues{Site: "S", Project: "s", Timezone: "UTC", Goals: []string{"G"}, Replays: true, Speed: true})
		for _, f := range sk.Files {
			for _, part := range strings.Split(string(f.Body), "clearlook:")[1:] {
				name := strings.FieldsFunc(part, func(r rune) bool { return !(r == '_' || r >= 'a' && r <= 'z') })[0]
				if !known[name] {
					t.Errorf("%s/%s names clearlook:%s, which doesn't exist", n, f.Path, name)
				}
			}
		}
	}
}

func TestInstructionsShort(t *testing.T) {
	if n := len(Instructions()); n > 4096 {
		t.Fatalf("server instructions are %d characters; Claude Code cuts them at 4,096", n)
	}
	for _, s := range SkillNames() {
		if !strings.Contains(Instructions(), s) || skillNotes[s] == "" {
			t.Errorf("instructions don't name %s", s)
		}
	}
}
