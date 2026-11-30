package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// session is a signed-in connection to one install's /mcp
type session struct {
	store   *store
	profile *Profile
	cs      *sdk.ClientSession
	tools   map[string]bool // what this sign-in may call, read once
}

// has says whether the server offers this tool to this sign-in (write tools need a write grant)
func (se *session) has(name string) bool {
	if se.tools == nil {
		se.tools = map[string]bool{}
		for t, err := range se.cs.Tools(context.Background(), nil) {
			if err != nil {
				break
			}
			se.tools[t.Name] = true
		}
	}
	return se.tools[name]
}

type bearer struct {
	get  func() (string, error)
	base http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, err := b.get()
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+tok)
	return b.base.RoundTrip(r)
}

// connect opens /mcp on the chosen install, signing in first when needed. PLATFORM_CLI_TOKEN
// (a pat_ or svc_ key) skips the sign-in, for CI.
func connect(ctx context.Context, flagHost string, version string) (*session, error) {
	s, err := load()
	if err != nil {
		return nil, err
	}
	h, err := pickHost(s, flagHost)
	if err != nil {
		return nil, err
	}
	p := s.Profiles[h]
	key := os.Getenv("PLATFORM_CLI_TOKEN")
	if p == nil && key == "" {
		fmt.Printf("Not signed in to %s yet.\n", h)
		if p, err = login(ctx, s, h, noBrowser()); err != nil {
			return nil, err
		}
	}
	if p == nil {
		p = &Profile{Host: h}
	}
	get := func() (string, error) {
		if key != "" {
			return key, nil
		}
		return p.token(ctx, s)
	}
	if _, err := get(); errors.Is(err, errSignedOut) {
		fmt.Printf("Your sign-in to %s has ended.\n", h)
		if p, err = login(ctx, s, h, noBrowser()); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	hc := &http.Client{Transport: bearer{get: get, base: http.DefaultTransport}}
	c := sdk.NewClient(&sdk.Implementation{Name: "clearlook-cli", Version: version}, nil)
	cs, err := c.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: h + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return nil, fmt.Errorf("could not open %s/mcp: %w", h, err)
	}
	return &session{store: s, profile: p, cs: cs}, nil
}

func (se *session) close() { se.cs.Close() }

// call runs one tool and decodes its structured result into out (its "result" field)
func (se *session) call(ctx context.Context, tool string, args map[string]any, out any) (string, error) {
	res, err := se.cs.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", err
	}
	var text []string
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			text = append(text, t.Text)
		}
	}
	msg := strings.Join(text, "\n")
	if res.IsError {
		return msg, errors.New(orStr(msg, tool+" failed"))
	}
	if out != nil && res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		var wrap struct {
			Result json.RawMessage `json:"result"`
		}
		json.Unmarshal(b, &wrap)
		if len(wrap.Result) > 0 {
			if err := json.Unmarshal(wrap.Result, out); err != nil {
				return msg, fmt.Errorf("%s answered in a shape this CLI does not know; update it", tool)
			}
		}
	}
	return msg, nil
}

type project struct {
	Slug    string `json:"slug"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Team    string `json:"team"`
	Default bool   `json:"default"`
}

// pickProject: the flag, then the one init chose before, then the only one, then ask
func (se *session) pickProject(ctx context.Context, flagProject string) (project, error) {
	var list []project
	if _, err := se.call(ctx, "list_projects", map[string]any{}, &list); err != nil {
		return project{}, err
	}
	if len(list) == 0 {
		return project{}, errors.New("this sign-in can see no projects; sign in again and tick at least one, or add a site in the dashboard first")
	}
	find := func(want string) (project, bool) {
		for _, p := range list {
			if want == p.Slug || want == p.ID || strings.EqualFold(want, p.Name) {
				return p, true
			}
		}
		return project{}, false
	}
	if flagProject != "" {
		if p, ok := find(flagProject); ok {
			return p, nil
		}
		return project{}, fmt.Errorf("no project %q here; these are: %s", flagProject, names(list))
	}
	if p, ok := find(se.profile.Project); ok && se.profile.Project != "" {
		return p, nil
	}
	if len(list) == 1 {
		return list[0], nil
	}
	if !interactive() {
		return project{}, fmt.Errorf("say which project with --project; these are: %s", names(list))
	}
	fmt.Println("Which project?")
	for i, p := range list {
		fmt.Printf("  %d  %s (%s)\n", i+1, p.Name, p.Team)
	}
	var n int
	if _, err := fmt.Sscan(ask("Number: "), &n); err != nil || n < 1 || n > len(list) {
		return project{}, errors.New("no project picked")
	}
	return list[n-1], nil
}

func (se *session) remember(p project) {
	se.profile.Project = p.Slug
	if se.store.Profiles[se.profile.Host] != nil {
		se.store.save()
	}
}

func names(list []project) string {
	var n []string
	for _, p := range list {
		n = append(n, p.Slug)
	}
	return strings.Join(n, ", ")
}
