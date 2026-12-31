package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* Diagnosis for agents (Diagnosis PRD R5.3): the same verdict, issues, evidence and prompts the page
 * shows, so an agent can go round: list, get one, fix it, deploy, verify. Reading and verifying change
 * nothing; mark_fixed only notes that someone says it is done, and the next look decides. */

type diagFact struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

type diagIssue struct {
	ID            string     `json:"id"`
	Stage         string     `json:"stage"`
	Title         string     `json:"title"`
	Text          string     `json:"text"`
	Why           string     `json:"why"`
	Pages         []string   `json:"pages"`
	AffectedText  string     `json:"affected_text"`
	Source        string     `json:"source"`
	Confidence    string     `json:"confidence"`
	ConfidenceWhy string     `json:"confidence_why"`
	Effort        string     `json:"effort"`
	Steps         []string   `json:"steps"`
	Wait          string     `json:"wait"`
	Evidence      []diagFact `json:"evidence"`
	PromptAgent   string     `json:"prompt_agent,omitempty"`
	Hidden        string     `json:"hidden,omitempty"`
	MarkedAt      string     `json:"marked_at,omitempty"`
	ReopenedAt    string     `json:"reopened_at,omitempty"`
}

type diagProof struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	State    string   `json:"state"`
	FixedAt  string   `json:"fixed_at"`
	MarkedBy string   `json:"marked_by,omitempty"`
	Text     string   `json:"text"`
	With     []string `json:"with,omitempty"`
	Steps    []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		State string `json:"state"`
		Text  string `json:"text"`
	} `json:"steps"`
	Outcome *struct {
		Compared string   `json:"compared"`
		Update   string   `json:"update,omitempty"`
		Worse    []string `json:"worse,omitempty"`
	} `json:"outcome,omitempty"`
}

// timeline is one fix on its way, for an agent to read out
func (p *diagProof) timeline() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s): %s\n", p.ID, clean(p.Title), strings.ReplaceAll(p.State, "_", " "), clean(p.Text))
	for _, x := range p.Steps {
		if x.Text != p.Text {
			fmt.Fprintf(&b, "  - %s, %s. %s\n", x.Title, map[string]string{"done": "done", "now": "under way", "waiting": "not yet", "skipped": "can't tell"}[x.State], clean(x.Text))
		}
	}
	if o := p.Outcome; o != nil && o.Compared != "" {
		fmt.Fprintf(&b, "  How we compared (real visitors): %s\n", clean(o.Compared))
		if o.Update != "" {
			fmt.Fprintf(&b, "  Mixed with Google's %s.\n", clean(o.Update))
		}
		for _, w := range o.Worse {
			fmt.Fprintf(&b, "  Went the other way: %s.\n", clean(w))
		}
	}
	return b.String()
}

type diagAnswer struct {
	State  string      `json:"state"`
	Site   string      `json:"site"`
	Proofs []diagProof `json:"proofs"`
	Report *struct {
		RanAt    string `json:"ran_at"`
		Rules    string `json:"rules_version"`
		Platform string `json:"platform_name"`
		Verdict  struct {
			State      string     `json:"state"`
			Title      string     `json:"title"`
			Text       string     `json:"text"`
			Cause      string     `json:"cause"`
			Confidence string     `json:"confidence"`
			Evidence   []diagFact `json:"evidence"`
		} `json:"verdict"`
		Stages []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Status string `json:"status"`
			Number string `json:"number"`
			Label  string `json:"label"`
			Source string `json:"source"`
			Change string `json:"change"`
			Note   string `json:"note"`
		} `json:"stages"`
		Issues   []diagIssue `json:"issues"`
		Possible []diagIssue `json:"possible"`
		Notes    []string    `json:"notes"`
		Goal     *struct {
			Kind    string   `json:"kind"`
			Sure    bool     `json:"sure"`
			Chosen  bool     `json:"chosen"`
			Because []string `json:"because"`
			Read    int      `json:"read"`
			Kinds   []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Job  string `json:"job"`
			} `json:"kinds"`
		} `json:"goal"`
		Walk *struct {
			Read  int `json:"read"`
			Known int `json:"known"`
			Found []struct {
				ID    string   `json:"id"`
				Pages []string `json:"pages"`
				N     int      `json:"n"`
			} `json:"found"`
		} `json:"walk"`
		Compared *struct {
			Peers []struct {
				Host  string `json:"host"`
				State string `json:"state"`
			} `json:"peers"`
			Gaps []struct {
				ID string `json:"id"`
				N  int    `json:"n"`
				Of int    `json:"of"`
			} `json:"gaps"`
		} `json:"compared"`
		Fall *struct {
			Kind  string   `json:"kind"`
			Since string   `json:"since"`
			Maybe []string `json:"maybe"`
		} `json:"fall"`
	} `json:"report"`
}

var diagSource = map[string]string{"clearlook_check": "Clearlook check", "real_visitors": "real visitors", "search_console": "Google Search Console", "google_lab": "Google lab test"}

// purpose is what the site is for, how much of it was read, and what similar sites have that it lacks
func (a *diagAnswer) purpose() string {
	var b strings.Builder
	r := a.Report
	if g := r.Goal; g != nil {
		for _, k := range g.Kinds {
			if k.ID != g.Kind {
				continue
			}
			how := "it looks like this, but we are not sure: the owner can say what it is on the Diagnosis page"
			if g.Chosen {
				how = "the owner said so"
			} else if g.Sure {
				how = clean(strings.Join(g.Because, ". "))
			}
			fmt.Fprintf(&b, "What the site is for: %s (%s). Its job: %s\n", clean(k.Name), how, clean(k.Job))
		}
	}
	if w := r.Walk; w != nil {
		fmt.Fprintf(&b, "Read %d of %d pages so far.\n", w.Read, w.Known)
		for _, f := range w.Found {
			fmt.Fprintf(&b, "- %s: %d, like %s\n", map[string]string{"broken": "answer with an error", "hidden": "hidden from search", "unfinished": "still show text from a template", "untitled": "have no title", "twins": "share a title with another page"}[f.ID], f.N, clean(strings.Join(f.Pages[:min(len(f.Pages), 5)], ", ")))
		}
	}
	if c := r.Compared; c != nil {
		for _, g := range c.Gaps {
			fmt.Fprintf(&b, "%d of %d sites the owner compares with have this on their homepage and this site doesn't: %s.\n", g.N, g.Of, map[string]string{"what": "a line that says what it is", "next": "a clear next step", "price": "prices", "vouch": "proof from customers", "contact": "a way to get in touch", "follow": "a way to follow", "hours": "opening hours", "phone": "a phone number", "address": "an address", "returns": "delivery and returns", "give": "a way to give", "app": "a link to get the app"}[g.ID])
		}
	}
	return b.String()
}

func facts(in []diagFact) string {
	var b strings.Builder
	for _, f := range in {
		fmt.Fprintf(&b, "- %s (%s)\n", clean(f.Text), diagSource[f.Source])
	}
	return b.String()
}

func (s *Service) diagnosis(srv *sdk.Server, c *caller) {
	type projIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
	}
	type issueIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		ID      string `json:"id" jsonschema:"The issue's id from list_issues, like A2."`
	}
	read := func(ctx context.Context, project string) (ProjectRef, *diagAnswer, error) {
		p, err := s.project(ctx, project)
		if err != nil {
			return p, nil, err
		}
		var a diagAnswer
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/diagnosis", p.id), nil, &a); err != nil {
			return p, nil, err
		}
		switch a.State {
		case "checking":
			return p, nil, fail("still_checking", "The first check of "+clean(a.Site)+" is running. It takes about a minute.", "Ask again in a minute.")
		case "app":
			return p, nil, fail("not_a_website", "Diagnosis is for websites, and this project is an app.", "")
		case "no_site":
			return p, nil, fail("no_site", "This project has no website address yet.", "Add it in Clearlook under Connect your site.")
		}
		if a.Report == nil {
			return p, nil, fail("upstream_error", "The diagnosis could not be read.", "Try again in a moment.")
		}
		return p, &a, nil
	}
	link := func(p ProjectRef) string { return fmt.Sprintf("Open it: %s/p/%d/diagnosis", s.BaseURL, p.id) }

	add(s, srv, c, "analytics:read", "diagnose_site", "Why aren't people coming?",
		"One plain verdict on why a website gets few visitors (hidden from Google or AI assistants, slow, down, or simply new), with the four stages found, clicked, stayed and converted. Repeat the verdict as given; there is no score.",
		func(ctx context.Context, in projIn) (*sdk.CallToolResult, Out, error) {
			p, a, err := read(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			r := a.Report
			var b strings.Builder
			fmt.Fprintf(&b, "%s: %s. %s\n", clean(a.Site), clean(r.Verdict.Title), clean(r.Verdict.Text))
			if r.Verdict.Confidence != "" {
				fmt.Fprintf(&b, "How sure: %s.\n", r.Verdict.Confidence)
			}
			b.WriteString(facts(r.Verdict.Evidence))
			if r.Fall != nil && len(r.Fall.Maybe) > 0 {
				b.WriteString("Could also be part of it, but we are not sure: " + clean(strings.Join(r.Fall.Maybe, ". ")) + ".\n")
			}
			if x := a.purpose(); x != "" {
				b.WriteString("\n" + x)
			}
			b.WriteString("\nStages:\n")
			for _, x := range r.Stages {
				fmt.Fprintf(&b, "- %s: %s", x.Title, strings.ReplaceAll(x.Status, "_", " "))
				if x.Number != "" {
					fmt.Fprintf(&b, ". %s %s (%s)", x.Number, x.Label, diagSource[x.Source])
					if x.Change != "" {
						b.WriteString(", " + x.Change)
					}
				}
				if x.Note != "" {
					b.WriteString(". " + clean(x.Note))
				}
				b.WriteString("\n")
			}
			open := 0
			for _, i := range r.Issues {
				if i.Hidden == "" {
					open++
				}
			}
			if len(a.Proofs) > 0 {
				b.WriteString("\nFixes and what they did:\n")
				for i := range a.Proofs[:min(len(a.Proofs), 5)] {
					b.WriteString(a.Proofs[i].timeline())
				}
			}
			fmt.Fprintf(&b, "\n%d things to fix: call list_issues. Checked %s with rules %s.\n%s", open, r.RanAt, r.Rules, link(p))
			return text(b.String()), Out{Project: &p, Result: map[string]any{"verdict": r.Verdict, "stages": r.Stages, "fall": r.Fall, "fixes": a.Proofs, "ran_at": r.RanAt, "rules_version": r.Rules, "built_with": r.Platform, "goal": r.Goal, "walk": r.Walk, "compared": r.Compared}, Notice: strings.Join(r.Notes, " ")}, nil
		})

	add(s, srv, c, "analytics:read", "list_issues", "What to fix on the website",
		"The website's problems from Diagnosis, most important first, with who they affect and how sure we are. Use get_issue for the evidence, steps and a fix prompt.",
		func(ctx context.Context, in projIn) (*sdk.CallToolResult, Out, error) {
			p, a, err := read(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			out := []map[string]any{}
			var b strings.Builder
			for n, l := range [][]diagIssue{a.Report.Issues, a.Report.Possible} {
				for _, i := range l {
					if i.Hidden != "" {
						continue
					}
					if n == 1 && !strings.Contains(b.String(), "Smaller things") {
						b.WriteString("Smaller things, or ones we are less sure about:\n")
					}
					who := i.AffectedText
					if who == "" {
						who = "No visits measured there yet"
					} else {
						who = clean(who) + " (" + diagSource[i.Source] + ")"
					}
					fmt.Fprintf(&b, "- %s: %s. %s. How sure: %s.\n", i.ID, clean(i.Title), who, i.Confidence)
					out = append(out, map[string]any{"id": i.ID, "title": clean(i.Title), "stage": i.Stage, "affected": clean(i.AffectedText), "source": i.Source, "confidence": i.Confidence, "effort": i.Effort, "marked_fixed_at": i.MarkedAt})
				}
			}
			if len(out) == 0 {
				b.WriteString("Nothing to fix on " + clean(a.Site) + ".\n")
			}
			return text(b.String() + link(p)), Out{Project: &p, Result: out}, nil
		})

	add(s, srv, c, "analytics:read", "get_issue", "One problem, with its fix",
		"One problem from Diagnosis: the evidence, the pages, numbered steps, and a prompt that says what to change and how to check it. After fixing and deploying, call verify_issue.",
		func(ctx context.Context, in issueIn) (*sdk.CallToolResult, Out, error) {
			p, a, err := read(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			for _, l := range [][]diagIssue{a.Report.Issues, a.Report.Possible} {
				for _, i := range l {
					if !strings.EqualFold(i.ID, strings.TrimSpace(in.ID)) {
						continue
					}
					prompt := i.PromptAgent
					i.PromptAgent = ""
					extra := ""
					if i.ReopenedAt != "" {
						extra = "\nThis came back on " + i.ReopenedAt + " after it was fixed."
					}
					return text(prompt + "\n\nHow sure: " + i.Confidence + ". " + i.ConfidenceWhy + extra + "\n" + link(p)),
						Out{Project: &p, Result: map[string]any{"id": i.ID, "confidence": i.Confidence, "steps": i.Steps, "wait": i.Wait}, Untrusted: map[string]any{"issue": i}}, nil
				}
			}
			return nil, Out{}, fail("not_found", fmt.Sprintf("No open problem %q on this site.", trunc(clean(in.ID), 20)), "Call list_issues to see what is open.")
		})

	add(s, srv, c, "analytics:read", "verify_issue", "Is it fixed?",
		"Looks at the live website again for one problem and says fixed, still_there or cant_tell. Once fixed, it also says what has to happen before the fix is proven: Google reading the page again, enough visits to compare, the result. Call it after deploying, and again weeks later for the result. A site can be looked at 6 times a day. It only reads the site.",
		func(ctx context.Context, in issueIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var v struct {
				ID       string     `json:"id"`
				Status   string     `json:"status"`
				Text     string     `json:"text"`
				Evidence []diagFact `json:"evidence"`
			}
			id := strings.ToUpper(strings.TrimSpace(in.ID))
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/diagnosis/issues/%s/verify", p.id, url.PathEscape(id)), nil, &v); err != nil {
				return nil, Out{}, err
			}
			b, _ := json.Marshal(v)
			var out map[string]any
			json.Unmarshal(b, &out)
			next := ""
			if v.Status == "fixed" { // the fix is only the first step: say what it has still to show
				if _, a, err := read(ctx, in.Project); err == nil {
					for i := range a.Proofs {
						if a.Proofs[i].ID == id {
							next = "\nWhat happens now:\n" + a.Proofs[i].timeline()
							out["proof"] = a.Proofs[i]
							break
						}
					}
				}
			}
			return text(v.Status + ": " + clean(v.Text) + "\n" + facts(v.Evidence) + next + link(p)), Out{Project: &p, Result: out}, nil
		})

	if !c.grants[writeScope] {
		return
	}
	f := false
	sdk.AddTool(srv, &sdk.Tool{Name: "mark_fixed", Title: "Say a problem is fixed", Description: "Notes in Clearlook that a Diagnosis problem was fixed. It changes nothing on the website, and Clearlook still checks for itself. Prefer verify_issue once the fix is live.",
		Annotations: &sdk.ToolAnnotations{Title: "Say a problem is fixed", DestructiveHint: &f, IdempotentHint: true, OpenWorldHint: no()}},
		func(ctx context.Context, req *sdk.CallToolRequest, in issueIn) (*sdk.CallToolResult, Out, error) {
			cc := callerOf(ctx)
			if cc == nil || !cc.grants[writeScope] {
				return nil, Out{}, fail("insufficient_scope", "This connection may not make changes.", "Reconnect the app and tick Make changes on the consent screen.")
			}
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, asTool(err)
			}
			if !s.underLimit(cc.who.UserID) {
				return nil, Out{}, fail("rate_limited", "That's 30 changes in the last hour, the limit.", "Wait a while, or mark it in the app.")
			}
			id := strings.ToUpper(strings.TrimSpace(in.ID))
			return doWrite(s, ctx, cc, "mark_fixed", plan{Project: p}, in, map[string]string{"id": id},
				func(ctx context.Context, p plan, in issueIn, v map[string]string) (string, string, error) {
					var out map[string]any
					if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/diagnosis/issues/%s", p.Project.id, url.PathEscape(id)), map[string]string{"action": "fixed", "by": "agent"}, &out); err != nil {
						return "", "", err
					}
					return fmt.Sprintf("Noted that %s is fixed on %s. The next check confirms it; verify_issue checks it now.", q(id), p.Project.Name), id, nil
				})
		})
}
