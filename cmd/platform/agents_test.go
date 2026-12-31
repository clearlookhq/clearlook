package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/demo"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* ─────────────────────────────────────────────────────────
 * THE AI TOOLS, END TO END (AI agents PRD 8.3)
 *   a real server with the full sample project; a real MCP client
 *   signs in with a personal key and calls every tool in the
 *   catalogue the skills use. Each must answer without an error and
 *   say something about the sample site.
 * ───────────────────────────────────────────────────────── */

type agentEnv struct {
	base    string
	key     string
	other   string // another team's person's key
	project string
	shop    int64  // a real site of theirs
	write   string // its public write key
	svc     string // a service key with only query:read, as an unattended agent uses
	db      func() *tiny.Meta
	session *sdk.ClientSession
}

// the skills extension's wire shapes, as a client sees them (SEP-2640)
type skillsListParams struct {
	sdk.ParamsBase
}
type skillRes struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}
type skillWire struct {
	URI         string            `json:"uri"`
	Frontmatter map[string]string `json:"frontmatter"`
	Resources   []skillRes        `json:"resources"`
}
type skillsListResult struct {
	sdk.ResultBase
	ResultType string      `json:"resultType"`
	Skills     []skillWire `json:"skills"`
	TTLMs      int         `json:"ttlMs"`
	CacheScope string      `json:"cacheScope"`
}
type skillsGetParams struct {
	sdk.ParamsBase
	URI string `json:"uri"`
}
type skillsGetResult struct {
	sdk.ResultBase
	ResultType string    `json:"resultType"`
	Skill      skillWire `json:"skill"`
}

type bearer struct {
	key  string
	base http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return b.base.RoundTrip(r)
}

// startAgents starts a server with one team whose sample project is filled, and connects an MCP client.
func startAgents(t *testing.T) *agentEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	port := freePort(t)
	base := "http://127.0.0.1:" + port
	t.Setenv("PLATFORM_RATE_LIMITS", "off")
	t.Setenv("PLATFORM_SAMPLE", "on") // the agents are tested against the sample project
	t.Setenv("PLATFORM_ANOMALY_EVERY", "3s")
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	var owner int64
	db.QueryRow(`SELECT id FROM roles WHERE name = 'owner' AND organisation_id IS NULL`).Scan(&owner)
	r, _ := db.Exec(`INSERT INTO organisations (name, slug) VALUES ('Tandem', 'tandem')`)
	org, _ := r.LastInsertId()
	r, _ = db.Exec(`INSERT INTO users (email, password_hash, email_verified_at) VALUES ('ada@example.com', ?, ?)`, auth.HashPassword("a long enough password"), time.Now().UTC().Format(time.RFC3339))
	uid, _ := r.LastInsertId()
	db.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, ?, ?)`, uid, org, owner)
	key := "pat_agentstestkey000000000000000000"
	db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'test', ?, ?, '["*"]', ?)`, org, key[:12], auth.Sha(key), uid)
	// a real site of theirs (not the sample), for changes
	rs, _ := db.Exec(`INSERT INTO projects (organisation_id, name, settings) VALUES (?, 'Shop', json_object('site_url', 'https://shop.test'))`, org)
	shop, _ := rs.LastInsertId()
	write := "pk_live_releasetestkey00001"
	db.Exec(`INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, created_by, name) VALUES (?, ?, 'write', ?, ?, ?, 'w')`, shop, org, write[:12], auth.Sha(write), uid)
	// a service key, read-only, for agents that run with no one signed in (the eve template)
	svc := "svc_agentstestservice0000000000000"
	db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'service', 'agent', ?, ?, '["query:read"]', ?)`, org, svc[:12], auth.Sha(svc), uid)
	// someone in another team, for checks that one person can't reach another's things
	r, _ = db.Exec(`INSERT INTO organisations (name, slug) VALUES ('Other', 'other')`)
	org2, _ := r.LastInsertId()
	r, _ = db.Exec(`INSERT INTO users (email, password_hash, email_verified_at) VALUES ('bob@example.com', ?, ?)`, auth.HashPassword("a long enough password"), time.Now().UTC().Format(time.RFC3339))
	uid2, _ := r.LastInsertId()
	db.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, ?, ?)`, uid2, org2, owner)
	other := "pat_agentstestother00000000000000000"
	db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'test', ?, ?, '["*"]', ?)`, org2, other[:12], auth.Sha(other), uid2)
	meta.Close()

	go serve([]string{"--dev", "--data-dir", dir, "--addr", "127.0.0.1:" + port, "--base-url", base})
	for i := 0; ; i++ {
		if res, err := http.Get(base + "/healthz"); err == nil && res.StatusCode == 200 {
			break
		}
		if i > 100 {
			t.Fatal("the server did not start")
		}
		time.Sleep(200 * time.Millisecond)
	}
	hc := &http.Client{Timeout: 60 * time.Second, Transport: bearer{key, http.DefaultTransport}}
	// the sample project, as "Explore sample data" makes it
	req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/orgs/%d/demo", base, org), strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	if res, err := hc.Do(req); err != nil || res.StatusCode >= 300 {
		t.Fatalf("sample project: %v %v", err, res)
	}
	for i := 0; ; i++ {
		res, _ := hc.Get(fmt.Sprintf("%s/api/orgs/%d/demo", base, org))
		var st struct{ Status string }
		json.NewDecoder(res.Body).Decode(&st)
		res.Body.Close()
		if st.Status == "ready" {
			break
		}
		if i > 300 {
			t.Fatal("the sample project did not fill")
		}
		time.Sleep(time.Second)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "agents-test", Version: "1"}, nil)
	sdk.AddSendingCustomMethod[*skillsListParams, *skillsListResult](client, "skills/list")
	sdk.AddSendingCustomMethod[*skillsGetParams, *skillsGetResult](client, "skills/get")
	cs, err := client.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: base + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return &agentEnv{base: base, key: key, other: other, project: "demo", shop: shop, write: write, svc: svc, session: cs, db: func() *tiny.Meta {
		m, _, err := tiny.OpenMeta(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Close() })
		return m
	}}
}

// call runs one tool and returns its text, failing the test on an error result.
func (e *agentEnv) call(t *testing.T, name string, args map[string]any) (string, *sdk.CallToolResult) {
	t.Helper()
	res, err := e.session.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	if res.IsError {
		t.Fatalf("%s answered an error: %s", name, b.String())
	}
	return b.String(), res
}

func TestAgentTools(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	ctx := context.Background()

	tools, err := e.session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]*sdk.Tool{}
	for _, tl := range tools.Tools {
		have[tl.Name] = tl
		if len(tl.Name) > 64 || tl.Title == "" || tl.Annotations == nil || (tl.Annotations.ReadOnlyHint == false && tl.Annotations.DestructiveHint == nil) {
			t.Errorf("tool %s needs a short name, a title and a read-only or destructive hint (directory review)", tl.Name)
		}
	}
	for _, want := range []string{"list_projects", "get_overview", "get_timeseries", "compare_periods", "breakdown", "get_funnel", "get_tracking_health",
		"list_errors", "get_error", "get_error_impact", "list_replays", "get_replay_summary", "get_web_vitals", "list_releases", "list_incidents", "list_links", "diagnose_site", "list_issues", "get_issue", "verify_issue", "query", "list_anomalies", "revenue_by_source", "revenue_by_post"} {
		if have[want] == nil {
			t.Errorf("missing tool %s", want)
		}
	}

	out, _ := e.call(t, "list_projects", nil)
	if !strings.Contains(out, "demo") {
		t.Fatalf("list_projects: %s", out)
	}

	// skills over MCP: five skills, each file's digest and size match what resources/read returns,
	// tailored to this person's site
	sl, err := sdk.CallCustomMethod[*skillsListParams, *skillsListResult](ctx, e.session, "skills/list", &skillsListParams{})
	if err != nil {
		t.Fatalf("skills/list: %v", err)
	}
	if len(sl.Skills) != 5 || sl.ResultType != "complete" || sl.TTLMs <= 0 || sl.CacheScope == "" {
		t.Fatalf("skills/list: %+v", sl)
	}
	for _, sk := range sl.Skills {
		name := sk.Frontmatter["name"]
		if sk.URI != "skill://clearlook/"+name+"/SKILL.md" || sk.Frontmatter["description"] == "" {
			t.Errorf("skill entry: %+v", sk)
		}
		hasMain := false
		for _, r := range sk.Resources {
			hasMain = hasMain || r.URI == sk.URI
			rr, err := e.session.ReadResource(ctx, &sdk.ReadResourceParams{URI: r.URI})
			if err != nil || len(rr.Contents) != 1 {
				t.Fatalf("read %s: %v", r.URI, err)
			}
			body := []byte(rr.Contents[0].Text)
			if fmt.Sprintf("sha256:%x", sha256.Sum256(body)) != r.Digest || len(body) != r.Size || rr.Contents[0].MIMEType != "text/markdown" {
				t.Errorf("%s: digest, size or type don't match what's served", r.URI)
			}
			if r.URI == sk.URI && !strings.Contains(strings.ToLower(string(body)), "demo") && !strings.Contains(strings.ToLower(string(body)), "shop") {
				t.Errorf("%s isn't tailored to the site", r.URI)
			}
		}
		if !hasMain {
			t.Errorf("%s: resources don't include SKILL.md", name)
		}
	}
	got, err := sdk.CallCustomMethod[*skillsGetParams, *skillsGetResult](ctx, e.session, "skills/get", &skillsGetParams{URI: "skill://clearlook/investigate-a-drop/SKILL.md"})
	if err != nil || got.Skill.Frontmatter["name"] != "investigate-a-drop" {
		t.Fatalf("skills/get: %v %+v", err, got)
	}
	if _, err := sdk.CallCustomMethod[*skillsGetParams, *skillsGetResult](ctx, e.session, "skills/get", &skillsGetParams{URI: "skill://clearlook/nope/SKILL.md"}); err == nil {
		t.Error("an unknown skill didn't fail")
	}
	// the fallbacks: a prompt per skill, and get_playbook
	pr, err := e.session.ListPrompts(ctx, nil)
	if err != nil || len(pr.Prompts) < 5 {
		t.Fatalf("prompts: %v %d", err, len(pr.Prompts))
	}
	pb, _ := e.call(t, "get_playbook", map[string]any{"name": "triage-errors"})
	if !strings.Contains(pb, "clearlook:list_errors") {
		t.Errorf("get_playbook: %s", pb)
	}
	p := "demo"
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_overview", map[string]any{"project": p}, ""},
		{"get_timeseries", map[string]any{"project": p, "metric": "visitors"}, "Series"},
		{"compare_periods", map[string]any{"project": p, "metric": "visitors"}, "against"},
		{"compare_periods", map[string]any{"project": p, "metric": "Sign up"}, "against"}, // a goal, by its name
		{"compare_periods", map[string]any{"project": p, "metric": "sign up conversions"}, "against"},
		{"breakdown", map[string]any{"project": p, "metric": "visitors", "dimension": "device_type"}, "By device_type"},
		{"get_funnel", map[string]any{"project": p, "steps": []string{"$pageview", "signed_up"}}, ""},
		{"get_tracking_health", map[string]any{"project": p}, ""},
		{"list_releases", map[string]any{"project": p}, ""},
		{"get_web_vitals", map[string]any{"project": p}, "No page speed"},
		{"list_incidents", map[string]any{"project": p}, ""},
		{"list_links", map[string]any{"project": p}, ""},
		{"diagnose_site", map[string]any{"project": p}, "Stages:"},
		{"list_issues", map[string]any{"project": p}, "- C3: Links to your site show no picture"},
		{"get_issue", map[string]any{"project": p, "id": "c3"}, "## Check your work"},
		{"revenue_by_source", map[string]any{"project": p}, "customers in"},
		{"revenue_by_post", map[string]any{"project": p}, "Revenue by campaign or post"},
		{"list_replays", map[string]any{"project": p, "errors": true}, "recordings"},
		{"list_anomalies", map[string]any{"project": p, "status": "all"}, ""},
	} {
		out, _ := e.call(t, c.tool, c.args)
		if c.want != "" && !strings.Contains(out, c.want) {
			t.Errorf("%s: expected %q in:\n%s", c.tool, c.want, out)
		}
	}

	// one error, its impact; one replay as text
	_, res := e.call(t, "list_errors", map[string]any{"project": p})
	var errs struct {
		Untrusted struct {
			Issues []struct {
				ID string `json:"id"`
			} `json:"issues"`
		} `json:"untrusted"`
		Result []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	json.Unmarshal(b, &errs)
	issue := ""
	if len(errs.Result) > 0 {
		issue = errs.Result[0].ID
	} else if len(errs.Untrusted.Issues) > 0 {
		issue = errs.Untrusted.Issues[0].ID
	}
	if issue == "" {
		t.Fatalf("list_errors gave no issue id: %s", b)
	}
	e.call(t, "get_error", map[string]any{"project": p, "issue_id": issue})
	imp, err := e.session.CallTool(ctx, &sdk.CallToolParams{Name: "get_error_impact", Arguments: map[string]any{"project": p, "issue_id": issue}})
	if err != nil {
		t.Fatalf("get_error_impact: %v", err)
	}
	var it strings.Builder
	for _, c := range imp.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			it.WriteString(tc.Text)
		}
	}
	t.Logf("get_error_impact: %s", it.String())
	if imp.IsError && !strings.Contains(it.String(), "goal") {
		t.Errorf("get_error_impact failed without saying why: %s", it.String())
	}
	_, res = e.call(t, "list_replays", map[string]any{"project": p})
	b, _ = json.Marshal(res.StructuredContent)
	var reps struct {
		Untrusted struct {
			Recordings []struct {
				ID string `json:"session_id"`
			} `json:"recordings"`
		} `json:"untrusted"`
	}
	json.Unmarshal(b, &reps)
	if len(reps.Untrusted.Recordings) == 0 {
		t.Fatalf("no replays in the sample project: %s", b)
	}
	out, _ = e.call(t, "get_replay_summary", map[string]any{"project": p, "session_id": reps.Untrusted.Recordings[0].ID})
	if !strings.Contains(out, "clicks") {
		t.Errorf("get_replay_summary: %s", out)
	}
}

// The planted problems (AI agents PRD 2.7) must be findable with the tools, so a skill following its
// steps has the evidence: the release that broke Safari sign-ups, the campaign that ended, the bots.
func TestPlantedCausesFindable(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	p := "demo"
	pl := demo.PlantedFor(time.Now().UTC())
	day := func(t time.Time) string { return t.Format("2006-01-02") }

	// 1. release 1.6.0 broke sign-up on Safari
	out, _ := e.call(t, "list_releases", map[string]any{"project": p})
	if !strings.Contains(out, "1.6.0") {
		t.Errorf("release 1.6.0 not listed:\n%s", out)
	}
	out, res := e.call(t, "list_errors", map[string]any{"project": p})
	if !strings.Contains(out, "reading 'plan'") && !strings.Contains(out, "SignupForm") {
		t.Errorf("the sign-up error isn't listed:\n%s", out)
	}
	var errs struct {
		Result []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"result"`
		Untrusted struct {
			Issues []map[string]any `json:"issues"`
		} `json:"untrusted"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	json.Unmarshal(b, &errs)
	bug := ""
	for _, is := range errs.Untrusted.Issues {
		if strings.Contains(fmt.Sprint(is), "plan") {
			bug = fmt.Sprint(is["id"])
		}
	}
	if bug == "" {
		t.Fatalf("can't find the sign-up error's id in: %s", b)
	}
	out, _ = e.call(t, "get_error_impact", map[string]any{"project": p, "issue_id": bug, "goal": "Sign up", "window": map[string]any{"from": day(pl.Release), "to": day(time.Now().UTC())}})
	t.Logf("impact: %s", out)
	if !strings.Contains(out, "converted") {
		t.Errorf("no impact answer: %s", out)
	}
	out, _ = e.call(t, "breakdown", map[string]any{"project": p, "metric": "visitors", "dimension": "browser", "window": map[string]any{"from": day(pl.Release), "to": day(time.Now().UTC())},
		"filters": []map[string]any{{"dimension": "pathname", "op": "is", "value": "/signup"}}})
	if !strings.Contains(out, "Safari") {
		t.Errorf("Safari not in the sign-up page's browsers:\n%s", out)
	}

	// 2. the brand campaign ended
	before, _ := e.call(t, "breakdown", map[string]any{"project": p, "metric": "visitors", "dimension": "utm_campaign",
		"window": map[string]any{"from": day(pl.CampaignEnd.AddDate(0, 0, -10)), "to": day(pl.CampaignEnd.AddDate(0, 0, -1))}})
	after, _ := e.call(t, "breakdown", map[string]any{"project": p, "metric": "visitors", "dimension": "utm_campaign",
		"window": map[string]any{"from": day(pl.CampaignEnd), "to": day(time.Now().UTC())}})
	if !strings.Contains(before, "brand") || strings.Contains(after, "brand") {
		t.Errorf("the campaign's end doesn't show:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// 3. the bot spike is flagged by Clearlook itself
	var found string
	for i := 0; i < 40; i++ {
		out, _ := e.call(t, "list_anomalies", map[string]any{"project": p, "status": "all"})
		if strings.Contains(out, pl.BotSpike.Format(time.RFC3339)) {
			found = out
			break
		}
		time.Sleep(3 * time.Second)
	}
	if found == "" {
		out, _ := e.call(t, "list_anomalies", map[string]any{"project": p, "status": "all"})
		t.Errorf("the bot spike at %s wasn't flagged:\n%s", pl.BotSpike.Format(time.RFC3339), out)
	}
	out, _ = e.call(t, "breakdown", map[string]any{"project": p, "metric": "visitors", "dimension": "country_code", "window": map[string]any{"from": day(pl.BotSpike), "to": day(pl.BotSpike)}})
	if !strings.Contains(out, "SG") {
		t.Errorf("the bots' country doesn't show:\n%s", out)
	}
}

// rpc sends one JSON-RPC request the way a 2026-07-28 client does over Streamable HTTP, with this
// request's client capabilities in _meta, and returns the result or error object.
func (e *agentEnv) rpc(t *testing.T, key, method string, params map[string]any, tasks bool) map[string]any {
	t.Helper()
	caps := map[string]any{}
	if tasks {
		caps["extensions"] = map[string]any{"io.modelcontextprotocol/tasks": map[string]any{}}
	}
	return e.rpcCaps(t, key, method, params, caps)
}

func (e *agentEnv) rpcCaps(t *testing.T, key, method string, params map[string]any, caps map[string]any) map[string]any {
	t.Helper()
	params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28",
		"io.modelcontextprotocol/clientInfo": map[string]any{"name": "raw-test", "version": "1"}, "io.modelcontextprotocol/clientCapabilities": caps}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest("POST", e.base+"/mcp", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if n, ok := params["name"].(string); ok {
		req.Header.Set("Mcp-Name", n)
	} else if id, ok := params["taskId"].(string); ok {
		req.Header.Set("Mcp-Name", id)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	txt := string(raw)
	if i := strings.Index(txt, "data:"); i >= 0 { // an SSE answer: the JSON is on the data line
		txt = strings.TrimSpace(strings.SplitN(txt[i+5:], "\n", 2)[0])
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(txt), &out); err != nil {
		t.Fatalf("%s: %d %s", method, res.StatusCode, raw)
	}
	return out
}

// Tasks (SEP-2663): a slow tool becomes a task for a client that supports them; tasks/get gives the
// answer when it's done; nobody else can see it; a client without tasks gets a job and get_job.
func TestAgentTasks(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	start := e.rpc(t, e.key, "tools/call", map[string]any{"name": "investigate", "arguments": map[string]any{"project": "demo", "metric": "visitors"}}, true)
	r, _ := start["result"].(map[string]any)
	if r == nil || r["resultType"] != "task" || r["taskId"] == nil || r["status"] != "working" || r["ttlMs"] == nil {
		t.Fatalf("investigate didn't become a task: %v", start)
	}
	id := r["taskId"].(string)
	if !strings.HasPrefix(id, "t_") || len(id) < 28 {
		t.Errorf("task id should be long and random: %s", id)
	}
	var done map[string]any
	for i := 0; i < 120; i++ {
		g := e.rpc(t, e.key, "tasks/get", map[string]any{"taskId": id}, true)
		gr, _ := g["result"].(map[string]any)
		if gr == nil {
			t.Fatalf("tasks/get: %v", g)
		}
		if gr["status"] == "completed" || gr["status"] == "failed" {
			done = gr
			break
		}
		time.Sleep(time.Second)
	}
	if done == nil || done["status"] != "completed" || done["resultType"] != "complete" {
		t.Fatalf("the task didn't complete: %v", done)
	}
	b, _ := json.Marshal(done["result"])
	if !strings.Contains(string(b), "Evidence (") || !strings.Contains(string(b), `"verdict"`) {
		t.Errorf("the investigation's answer isn't in tasks/get: %s", b)
	}
	// without the capability, tasks/* is refused with -32021
	if g := e.rpc(t, e.key, "tasks/get", map[string]any{"taskId": id}, false); fmt.Sprint(g["error"]) == "<nil>" || !strings.Contains(fmt.Sprint(g["error"]), "-32021") {
		t.Errorf("tasks/get without the capability: %v", g)
	}
	// someone else's task is "not found", as if it didn't exist
	if g := e.rpc(t, e.other, "tasks/get", map[string]any{"taskId": id}, true); !strings.Contains(fmt.Sprint(g["error"]), "-32602") {
		t.Errorf("another person saw the task: %v", g)
	}
	// an unknown task is "not found"
	if g := e.rpc(t, e.key, "tasks/get", map[string]any{"taskId": "t_nope"}, true); !strings.Contains(fmt.Sprint(g["error"]), "-32602") {
		t.Errorf("unknown task: %v", g)
	}
	// a client without tasks gets a job id, and get_job gives the answer
	out, res := e.call(t, "investigate", map[string]any{"project": "demo"})
	if !strings.Contains(out, "get_job") {
		t.Fatalf("no job fallback: %s", out)
	}
	sc, _ := json.Marshal(res.StructuredContent)
	var job struct {
		JobID string `json:"job_id"`
	}
	json.Unmarshal(sc, &job)
	var answer string
	for i := 0; i < 120; i++ {
		answer, _ = e.call(t, "get_job", map[string]any{"job_id": job.JobID})
		if strings.Contains(answer, "Evidence (") {
			break
		}
		time.Sleep(time.Second)
	}
	if !strings.Contains(answer, "Evidence (") {
		t.Errorf("get_job never gave the answer: %s", answer)
	}
}

func goalNames(t *testing.T, e *agentEnv, project string) string {
	out, _ := e.call(t, "get_overview", map[string]any{"project": project})
	_ = out
	req, _ := http.NewRequest("GET", e.base+"/api/projects/"+project+"/goals", nil)
	req.Header.Set("Authorization", "Bearer "+e.key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

// Changes from chat (AI agents PRD 4): nothing changes without the person's yes.
func TestAgentWrites(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	ctx := context.Background()
	shopID := ""
	out, _ := e.call(t, "list_projects", nil)
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "shop,") {
			shopID = strings.Split(line, ",")[1]
		}
	}
	if shopID == "" {
		t.Fatalf("no shop project: %s", out)
	}

	// a client without a confirmation form: removals aren't offered
	tl, _ := e.session.ListTools(ctx, nil)
	for _, x := range tl.Tools {
		if x.Name == "delete_goal" || x.Name == "pause_monitor" || x.Name == "delete_alert" {
			t.Errorf("%s offered to a client that can't ask the person", x.Name)
		}
	}
	// preview first: nothing changes
	prev, res := e.call(t, "create_goal", map[string]any{"project": "shop", "name": "Sign up", "kind": "event", "match": "signed_up"})
	if !strings.Contains(prev, "Preview, nothing changed yet") || strings.Contains(goalNames(t, e, shopID), "Sign up") {
		t.Fatalf("no preview, or it changed something: %s", prev)
	}
	b, _ := json.Marshal(res.StructuredContent)
	var pv struct {
		Result struct {
			Token string `json:"confirm_token"`
		} `json:"result"`
	}
	json.Unmarshal(b, &pv)
	args := map[string]any{"project": "shop", "name": "Sign up", "kind": "event", "match": "signed_up", "confirm": true, "confirm_token": pv.Result.Token}
	done, _ := e.call(t, "create_goal", args)
	if !strings.Contains(done, "Created goal") || !strings.Contains(goalNames(t, e, shopID), "Sign up") {
		t.Fatalf("confirmed create didn't happen: %s", done)
	}
	// the token works once, and only for the same values
	if r, _ := e.session.CallTool(ctx, &sdk.CallToolParams{Name: "create_goal", Arguments: args}); !r.IsError {
		t.Error("a confirm token worked twice")
	}
	other := map[string]any{"project": "shop", "name": "Other", "kind": "event", "match": "x", "confirm": true, "confirm_token": pv.Result.Token}
	if r, _ := e.session.CallTool(ctx, &sdk.CallToolParams{Name: "create_goal", Arguments: other}); !r.IsError {
		t.Error("a confirm token worked for different values")
	}
	// a chart note, seen by later questions; start_import gives a link
	if out, _ := e.call(t, "annotate", map[string]any{"project": "shop", "text": "Launched pricing page"}); !strings.Contains(out, "Added the note") {
		t.Fatalf("annotate: %s", out)
	}
	if out, _ := e.call(t, "get_timeseries", map[string]any{"project": "shop", "metric": "visitors", "window": map[string]any{"preset": "this_week"}}); !strings.Contains(out, "Launched pricing page") {
		t.Errorf("the note isn't in get_timeseries:\n%s", out)
	}
	if out, _ := e.call(t, "start_import", map[string]any{"project": "shop"}); !strings.Contains(out, "/settings?tab=project#import") {
		t.Errorf("start_import: %s", out)
	}
	// the AI changes list, and Undo on a creation (through the app, as the person)
	api := func(method, path string) (int, string) {
		req, _ := http.NewRequest(method, e.base+path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+e.key)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	_, list := api("GET", "/api/projects/"+shopID+"/ai-actions")
	var acts struct {
		Actions []struct {
			ID, Tool string
			CanUndo  bool `json:"can_undo"`
		} `json:"actions"`
	}
	json.Unmarshal([]byte(list), &acts)
	undoID := ""
	for _, a := range acts.Actions {
		if a.Tool == "create_goal" && a.CanUndo {
			undoID = a.ID
		}
	}
	if undoID == "" {
		t.Fatalf("no undoable create_goal in: %s", list)
	}
	if code, body := api("POST", "/api/projects/"+shopID+"/ai-actions/"+undoID+"/undo"); code != 200 || strings.Contains(goalNames(t, e, shopID), "Sign up") {
		t.Errorf("undo didn't remove the goal: %d %s", code, body)
	}
	if code, _ := api("POST", "/api/projects/"+shopID+"/ai-actions/"+undoID+"/undo"); code != 409 {
		t.Errorf("undo twice: %d", code)
	}
	// a new site from setup: preview, confirm, then it's in list_projects with a write key
	_, pr := e.call(t, "create_project", map[string]any{"url": "blog.example.com", "name": "Blog"})
	pb, _ := json.Marshal(pr.StructuredContent)
	var pp struct {
		Result struct {
			Token string `json:"confirm_token"`
		} `json:"result"`
	}
	json.Unmarshal(pb, &pp)
	made, _ := e.call(t, "create_project", map[string]any{"url": "blog.example.com", "name": "Blog", "confirm": true, "confirm_token": pp.Result.Token})
	if !strings.Contains(made, "pk_live_") {
		t.Fatalf("create_project: %s", made)
	}
	if out, _ := e.call(t, "list_projects", nil); !strings.Contains(out, "Blog") {
		t.Errorf("the new site isn't listed:\n%s", out)
	}
	// a share card: preview says what it will show, a yes makes it, the app is named as its maker
	db := e.db()
	db.DB().Exec(`INSERT INTO share_milestones (project_id, metric, value, found_at) VALUES (?, 'visitors', 1000, ?)`, shopID, time.Now().UTC().Format(time.RFC3339))
	if out, _ := e.call(t, "list_milestones", map[string]any{"project": "shop"}); !strings.Contains(out, "You just passed 1,000 visitors") {
		t.Errorf("list_milestones: %s", out)
	}
	// a few days of visits first, or there is nothing to put on it
	var evs []map[string]any
	for i := 0; i < 40; i++ {
		id := uuid.NewString()
		evs = append(evs, map[string]any{"id": uuid.Must(uuid.NewV7()).String(), "event": "$pageview", "timestamp": time.Now().AddDate(0, 0, -i%5).Add(-time.Duration(i) * time.Minute).UTC().Format(time.RFC3339Nano),
			"device_id": id, "session_id": id, "properties": map[string]any{"$pathname": "/", "$current_url": "https://shop.test/"}})
	}
	eb, _ := json.Marshal(map[string]any{"historical": true, "events": evs, "lib": map[string]string{"name": "web", "version": "0.4.0"}})
	rq, _ := http.NewRequest("POST", e.base+"/v1/b", bytes.NewReader(eb))
	rq.Header.Set("Authorization", "Bearer "+e.write)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36")
	if rs, err := http.DefaultClient.Do(rq); err != nil || rs.StatusCode >= 300 {
		t.Fatalf("visits: %v %v", rs, err)
	}
	card := map[string]any{"project": "shop", "type": "single", "period": "30d", "look": "chart", "color": "green", "size": "square"}
	for i := 0; i < 60; i++ { // until they are counted
		if r, _ := e.session.CallTool(ctx, &sdk.CallToolParams{Name: "create_share_card", Arguments: card}); r != nil && !r.IsError {
			break
		}
		time.Sleep(time.Second)
	}
	said, cr := e.call(t, "create_share_card", card)
	if !strings.Contains(said, "public share card") || !strings.Contains(said, "isitors") {
		t.Fatalf("create_share_card preview: %s", said)
	}
	cb, _ := json.Marshal(cr.StructuredContent)
	json.Unmarshal(cb, &pp)
	card["confirm"], card["confirm_token"] = true, pp.Result.Token
	said, _ = e.call(t, "create_share_card", card)
	at := regexp.MustCompile(`Picture: (\S+)`).FindStringSubmatch(said)
	if at == nil {
		t.Fatalf("create_share_card: %s", said)
	}
	if res, err := http.Get(at[1]); err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("its picture at %s: %v %v", at[1], res, err)
	}
	var app string
	db.DB().QueryRow(`SELECT coalesce(made_by_app, '') FROM share_cards WHERE project_id = ?`, shopID).Scan(&app)
	if app == "" {
		t.Error("the card doesn't say an app made it")
	}
	// the sample is read-only
	if out, _ := e.call(t, "create_goal", map[string]any{"project": "demo", "name": "X", "kind": "event", "match": "x"}); !strings.Contains(out, "read-only") {
		t.Errorf("the demo took a change: %s", out)
	}

	// a client with a confirmation form (2026-07-28): the call asks; the answer can edit; decline changes nothing
	ask := func(name string, args map[string]any) map[string]any {
		return e.rpcCaps(t, e.key, "tools/call", map[string]any{"name": name, "arguments": args}, map[string]any{"elicitation": map[string]any{"form": map[string]any{}}})
	}
	r1 := ask("create_goal", map[string]any{"project": "shop", "name": "Purchase", "kind": "event", "match": "order_paid"})
	res1, _ := r1["result"].(map[string]any)
	if res1 == nil || res1["resultType"] != "input_required" || res1["requestState"] == nil {
		t.Fatalf("no confirmation asked: %v", r1)
	}
	irs, _ := res1["inputRequests"].(map[string]any)
	if irs["confirm"] == nil || !strings.Contains(fmt.Sprint(irs["confirm"]), "Create goal") {
		t.Fatalf("the form doesn't say what will change: %v", irs)
	}
	retry := func(name string, args map[string]any, state any, resp map[string]any) map[string]any {
		return e.rpcCaps(t, e.key, "tools/call", map[string]any{"name": name, "arguments": args, "requestState": state, "inputResponses": map[string]any{"confirm": resp}},
			map[string]any{"elicitation": map[string]any{"form": map[string]any{}}})
	}
	dec := retry("create_goal", map[string]any{"project": "shop", "name": "Purchase", "kind": "event", "match": "order_paid"}, res1["requestState"], map[string]any{"action": "decline"})
	if !strings.Contains(fmt.Sprint(dec), "you declined") || strings.Contains(goalNames(t, e, shopID), "Purchase") {
		t.Errorf("decline: %v", dec)
	}
	acc := retry("create_goal", map[string]any{"project": "shop", "name": "Purchase", "kind": "event", "match": "order_paid"}, res1["requestState"],
		map[string]any{"action": "accept", "content": map[string]any{"name": "Paid order", "kind": "event", "match": "order_paid"}})
	if !strings.Contains(fmt.Sprint(acc), "Created goal") || !strings.Contains(goalNames(t, e, shopID), "Paid order") {
		t.Errorf("accept with an edited name: %v", acc)
	}
	// a removal: the typed name must match
	r2 := ask("delete_goal", map[string]any{"project": "shop", "goal": "Paid order"})
	res2, _ := r2["result"].(map[string]any)
	if res2 == nil || res2["resultType"] != "input_required" {
		t.Fatalf("delete_goal didn't ask: %v", r2)
	}
	wrong := retry("delete_goal", map[string]any{"project": "shop", "goal": "Paid order"}, res2["requestState"], map[string]any{"action": "accept", "content": map[string]any{"type_the_name": "nope"}})
	if !strings.Contains(fmt.Sprint(wrong), "didn't match") || !strings.Contains(goalNames(t, e, shopID), "Paid order") {
		t.Errorf("a wrong name removed it: %v", wrong)
	}
	right := retry("delete_goal", map[string]any{"project": "shop", "goal": "Paid order"}, res2["requestState"], map[string]any{"action": "accept", "content": map[string]any{"type_the_name": "Paid order"}})
	if !strings.Contains(fmt.Sprint(right), "Deleted") || strings.Contains(goalNames(t, e, shopID), "Paid order") {
		t.Errorf("the right name didn't remove it: %v", right)
	}
	// someone else's project doesn't exist for them
	if r := e.rpcCaps(t, e.other, "tools/call", map[string]any{"name": "create_goal", "arguments": map[string]any{"project": shopID, "name": "x", "kind": "event", "match": "x"}}, map[string]any{"elicitation": map[string]any{}}); !strings.Contains(fmt.Sprint(r), "isError:true") && !strings.Contains(fmt.Sprint(r), "error") {
		t.Errorf("another person could aim at this project: %v", r)
	}
}

// Deploys as releases (go-to-market PRD 4): the sample's planted deploys line up, compare_release
// flags the bad one, CI can record one, and the script's data-release is picked up on first sight.
func TestReleases(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	ctx := context.Background()
	out, _ := e.call(t, "list_releases", map[string]any{"project": "demo"})
	if !strings.Contains(out, "tandem-web@1.6.0") || !strings.Contains(out, "New sign-up form") || !strings.Contains(out, "github") {
		t.Fatalf("the sample's releases:\n%s", out)
	}
	cmp, _ := e.call(t, "compare_release", map[string]any{"project": "demo", "release": "tandem-web@1.6.0", "hours": 24})
	t.Logf("compare_release: %s", cmp)
	if !strings.Contains(cmp, "Errors per hour") || !strings.Contains(cmp, "Worth a look") {
		t.Errorf("compare_release didn't flag 1.6.0:\n%s", cmp)
	}

	// shop: a CI release, then the script's
	shop, wk := e.shop, e.write
	api := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, e.base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+e.key)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	base := fmt.Sprintf("/api/projects/%d/releases", shop)
	code, body := api("POST", base, `{"commit_sha":"a1b2c3d4e5f6a7b8","commit_message":"new signup form\nlong body","author":"Ada Lovelace <ada@example.com>","provider":"github","url":"https://github.com/x/y/actions/runs/1"}`)
	if code != 201 || !strings.Contains(body, `"version":"a1b2c3d"`) || strings.Contains(body, "@example.com") || strings.Contains(body, "long body") {
		t.Fatalf("CI release: %d %s", code, body)
	}
	if code, _ := api("POST", base, `{"version":"bad version with spaces"}`); code != 400 {
		t.Errorf("a bad version was taken: %d", code)
	}
	if code, body := api("GET", base+"/a1b2c3d4", ""); code != 200 || !strings.Contains(body, "Ada Lovelace") {
		t.Errorf("get by SHA prefix: %d %s", code, body)
	}
	ev := fmt.Sprintf(`{"sent_at":%q,"lib":{"name":"@platform/web","version":"0.3.0"},"events":[{"id":"0190b5c2-7f3e-7c1a-9b2d-3e4f5a6b7c8e","event":"$pageview","timestamp":%q,"properties":{"$current_url":"https://shop.test/","$release":"web@2026.11.25"}}]}`, time.Now().UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))
	req, _ := http.NewRequest("POST", e.base+"/v1/b", strings.NewReader(ev))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+wk)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Logf("capture: %s", cb)
	}
	if _, body := api("GET", base, ""); res.StatusCode != 200 || !strings.Contains(body, "web@2026.11.25") || !strings.Contains(body, `"provider":"script"`) {
		t.Errorf("script release not recorded (capture %d): %s", res.StatusCode, body)
	}

	// errors out of order: the later one arrives first, yet the issue began with the earlier
	// one's release (imports, offline queues and retries all deliver late)
	sentry := func(id, release string, at time.Time) {
		ev := fmt.Sprintf(`{"event_id":%q,"timestamp":%f,"platform":"javascript","level":"error","release":%q,"environment":"production",
			"exception":{"values":[{"type":"TypeError","value":"order test","stacktrace":{"frames":[{"filename":"https://shop.test/app.js","function":"orderTest","lineno":1,"colno":9,"in_app":true}]}}]}}`,
			id, float64(at.UnixMilli())/1000, release)
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/%d/store/?sentry_key=%s", e.base, shop, wk), strings.NewReader(ev))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	now := time.Now().UTC()
	sentry("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "late1", now.Add(-time.Hour))
	time.Sleep(1500 * time.Millisecond) // the late one is grouped first
	sentry("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa2", "early1", now.Add(-3*time.Hour))
	var got string
	for i := 0; i < 40 && !strings.Contains(got, `"first_release":"early1"`); i++ {
		time.Sleep(500 * time.Millisecond)
		_, got = api("GET", fmt.Sprintf("/api/projects/%d/issues", shop), "")
	}
	if !strings.Contains(got, `"first_release":"early1"`) || !strings.Contains(got, `"last_release":"late1"`) {
		t.Errorf("first release should follow the earliest event, last the latest:\n%s", got)
	}
	_ = ctx
}

// investigate (go-to-market PRD 3): the planted Safari bug is found with proof, an ordinary day is
// "normal", and a site with no data gets "not enough data", never a made-up cause.
func (e *agentEnv) investigate(t *testing.T, args map[string]any) string {
	t.Helper()
	out, res := e.call(t, "investigate", args)
	if !strings.Contains(out, "get_job") {
		return out
	}
	sc, _ := json.Marshal(res.StructuredContent)
	var job struct {
		JobID string `json:"job_id"`
	}
	json.Unmarshal(sc, &job)
	for i := 0; i < 180; i++ {
		a, _ := e.call(t, "get_job", map[string]any{"job_id": job.JobID})
		if strings.Contains(a, "Evidence (") || strings.Contains(a, "failed") {
			return a
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("investigate never finished")
	return ""
}

func TestInvestigate(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startAgents(t)
	pl := demo.PlantedFor(time.Now().UTC())
	day := func(t time.Time) string { return t.Format("2006-01-02") }

	// 1. the planted bug: release 1.6.0 broke sign-up on Safari
	// "since the deploy": from the release to now, against the same span a week earlier
	bug := e.investigate(t, map[string]any{"project": "demo", "goal": "Sign up", "window": map[string]any{"from": pl.Release.Format(time.RFC3339), "to": time.Now().UTC().Truncate(time.Minute).Format(time.RFC3339)}})
	t.Logf("bug:\n%s", bug)
	// sign-ups overall can look normal (other traffic grew): the bug is then "worth fixing" instead
	for _, want := range []string{"tandem-web@1.6.0", "reading 'plan'", "Safari", "converted"} {
		if !strings.Contains(bug, want) {
			t.Errorf("the planted bug answer lacks %q", want)
		}
	}
	if !(strings.Contains(bug, "Likely cause") || strings.Contains(bug, "Worth fixing")) || strings.Contains(bug, "none found") {
		t.Errorf("no cause named for the planted bug")
	}

	// 2. an ordinary day, well before anything was planted: nothing to blame
	calm := time.Now().UTC().AddDate(0, 0, -16)
	normal := e.investigate(t, map[string]any{"project": "demo", "goal": "Sign up", "window": map[string]any{"from": day(calm), "to": day(calm)}})
	t.Logf("calm:\n%s", normal)
	if strings.Contains(normal, "Likely cause, strongest first") {
		t.Errorf("an ordinary day got a cause:\n%s", normal)
	}

	// 3. a site with no data
	empty := e.investigate(t, map[string]any{"project": "shop", "metric": "visitors"})
	if !strings.Contains(empty, "Not enough data") || strings.Contains(empty, "Likely cause") {
		t.Errorf("an empty site: %s", empty)
	}
}
