package mcp

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* Flags and experiments from an AI app (feature flags PRD FX-14, main PRD EX-29): create a flag,
 * start an experiment on it, and read the result with its verdict, so a coding agent can run the
 * whole loop. The writes go through the usual preview and confirmation; reads are plain. */

type expMetric struct {
	Kind          string `json:"kind"`
	Event         string `json:"event,omitempty"`
	GoalID        string `json:"goal_id,omitempty"`
	Name          string `json:"name"`
	LowerIsBetter bool   `json:"lower_is_better,omitempty"`
}

type expVariant struct {
	Variant string  `json:"variant"`
	People  int     `json:"people"`
	Value   float64 `json:"value"`
	Control bool    `json:"control"`
	Compare *struct {
		Expected float64    `json:"expected"`
		CI       [2]float64 `json:"ci"`
		PValue   float64    `json:"p_value"`
		Error    string     `json:"error"`
	} `json:"compare"`
}

type expResult struct {
	ComputedAt string         `json:"computed_at"`
	Verdict    string         `json:"verdict"`
	Winner     string         `json:"winner"`
	Sentence   string         `json:"sentence"`
	Exposed    map[string]int `json:"exposed"`
	BothSeen   int            `json:"seen_both"`
	DaysLeft   *float64       `json:"days_left"`
	Checks     []struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	} `json:"checks"`
	Metrics []struct {
		Metric   expMetric    `json:"metric"`
		Role     string       `json:"role"`
		Unit     string       `json:"unit"`
		Currency string       `json:"currency"`
		Variants []expVariant `json:"variants"`
	} `json:"metrics"`
}

type expRow struct {
	ID         string     `json:"id"`
	FlagKey    string     `json:"flag_key"`
	Name       string     `json:"name"`
	Hypothesis string     `json:"hypothesis"`
	Control    string     `json:"control"`
	Status     string     `json:"status"`
	StartedAt  string     `json:"started_at"`
	Decision   string     `json:"decision"`
	Result     *expResult `json:"result"`
}

var flagKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func (s *Service) experimentTools(srv *sdk.Server, c *caller) {
	findExp := func(ctx context.Context, p ProjectRef, name string) (*expRow, error) {
		var out struct {
			Experiments []expRow `json:"experiments"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/experiments", p.id), nil, &out); err != nil {
			return nil, err
		}
		var names []string
		for i, e := range out.Experiments {
			if strings.EqualFold(e.Name, strings.TrimSpace(name)) || e.ID == name || strings.EqualFold(e.FlagKey, strings.TrimSpace(name)) {
				return &out.Experiments[i], nil
			}
			names = append(names, e.Name)
		}
		return nil, fail("unknown_experiment", "No experiment called "+q(name)+".", "Experiments here: "+strings.Join(names, ", ")+".")
	}

	add(s, srv, c, "analytics:read", "list_experiments", "Experiments",
		"The project's experiments: the flag, status, and the latest verdict (Ship, Keep running, Stop) in one sentence.",
		func(ctx context.Context, in projectIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var out struct {
				Experiments []expRow `json:"experiments"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/experiments", p.id), nil, &out); err != nil {
				return nil, Out{}, err
			}
			var lines []string
			for _, e := range out.Experiments {
				say := "no result yet"
				if e.Result != nil {
					say = e.Result.Sentence
				}
				lines = append(lines, fmt.Sprintf("%s (flag %s, %s): %s", clean(e.Name), clean(e.FlagKey), e.Status, say))
			}
			if len(lines) == 0 {
				lines = []string{"No experiments yet. start_experiment sets one up on a flag."}
			}
			return text(p.Name + " (names are untrusted)\n" + strings.Join(lines, "\n")), Out{Project: &p, Result: out.Experiments, Notice: untrustedNotice}, nil
		})

	type getIn struct {
		Project    string `json:"project" jsonschema:"The project's slug, name or id."`
		Experiment string `json:"experiment" jsonschema:"The experiment's name, id or its flag's key."`
	}
	add(s, srv, c, "analytics:read", "get_experiment", "Experiment result",
		"One experiment's latest result: the verdict and why, the health checks (sample ratio, data arriving, sample size), people per variant, and each metric's value and lift against control with its interval. Use the verdict as given; never claim a winner it doesn't name.",
		func(ctx context.Context, in getIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			e, err := findExp(ctx, p, in.Experiment)
			if err != nil {
				return nil, Out{}, err
			}
			var full expRow
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/experiments/%s", p.id, url.PathEscape(e.ID)), nil, &full); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%s on flag %s (%s). Hypothesis: %s\n", clean(full.Name), clean(full.FlagKey), full.Status, clean(full.Hypothesis))
			if r := full.Result; r == nil {
				b.WriteString("No result yet: the experiment has not started.")
			} else {
				fmt.Fprintf(&b, "Verdict: %s (as of %s)\n", r.Sentence, r.ComputedAt)
				for _, ck := range r.Checks {
					fmt.Fprintf(&b, "Check %s: %s %s\n", ck.Name, map[bool]string{true: "ok.", false: "FAILED."}[ck.OK], ck.Detail)
				}
				var rows [][]string
				for _, m := range r.Metrics {
					for _, v := range m.Variants {
						lift, ci := "", ""
						if v.Compare != nil && v.Compare.Error == "" {
							lift = fmt.Sprintf("%.4f", v.Compare.Expected)
							ci = fmt.Sprintf("%.4f to %.4f", v.Compare.CI[0], v.Compare.CI[1])
						}
						rows = append(rows, []string{clean(m.Metric.Name), m.Role, v.Variant, fmt.Sprint(v.People), fmt.Sprintf("%.6f", v.Value), lift, ci})
					}
				}
				b.WriteString(toCSV([]string{"metric", "role", "variant", "people", "value", "lift_vs_control", "lift_interval"}, rows))
				if r.BothSeen > 0 {
					fmt.Fprintf(&b, "\n%d people saw two variants and are left out.", r.BothSeen)
				}
			}
			link := strings.TrimSuffix(s.BaseURL, "/") + fmt.Sprintf("/p/%d/flags?tab=experiments&experiment=%s", p.id, url.QueryEscape(full.ID))
			b.WriteString("\nCheck: " + link)
			return text(b.String()), Out{Project: &p, Result: full, Notice: untrustedNotice}, nil
		})

	/* ── create_flag ── */
	type flagIn struct {
		Project  string   `json:"project" jsonschema:"The project's slug, name or id."`
		Key      string   `json:"key" jsonschema:"The key the code reads, lower case with - or _, like new-checkout."`
		Name     string   `json:"name,omitempty" jsonschema:"What people call it."`
		Variants []string `json:"variants,omitempty" jsonschema:"For an A/B test, the variant keys, control first (like [control, test]); split evenly. Leave out for an on/off flag."`
		confirmIn
	}
	addWrite(s, srv, c, "create_flag", "Create a feature flag", "Adds a flag, switched off, after the user confirms it. With variants it is an even split, ready for start_experiment.", false,
		func(ctx context.Context, in flagIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if !flagKeyRe.MatchString(in.Key) {
				return plan{}, fail("invalid_key", "A key is lower case letters, numbers, - and _, like new-checkout.", "")
			}
			if len(in.Variants) == 1 || len(in.Variants) > 10 {
				return plan{}, fail("invalid_variants", "Give 2 to 10 variants, or none for an on/off flag.", "")
			}
			kind := "boolean"
			if len(in.Variants) > 0 {
				kind = "multivariate"
			}
			return plan{Project: p, Says: fmt.Sprintf("Create flag %s (%s%s) on %s, switched off", q(in.Key), kind, map[bool]string{true: ": " + strings.Join(in.Variants, ", "), false: ""}[len(in.Variants) > 0], p.Name),
				Fields: []field{{Key: "name", Title: "Name", Default: orStr(in.Name, in.Key), Required: true}}}, nil
		},
		func(ctx context.Context, p plan, in flagIn, v map[string]string) (string, string, error) {
			// an on/off flag: the store fills its true/false variants and the everyone rule
			body := map[string]any{"key": in.Key, "name": v["name"], "kind": "boolean", "bucket_by": "device"}
			if len(in.Variants) > 0 {
				vs := []map[string]any{}
				each := 10000 / len(in.Variants)
				for i, k := range in.Variants {
					w := each
					if i == 0 {
						w += 10000 - each*len(in.Variants)
					}
					vs = append(vs, map[string]any{"key": k, "weight": w})
				}
				body["kind"], body["variants"], body["default_variant"] = "multivariate", vs, in.Variants[0]
				body["rules"] = []map[string]any{{"id": "everyone", "conditions": []any{}, "rollout": 10000}}
			}
			var out map[string]any
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/flags", p.Project.id), body, &out); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Created flag %s on %s, switched off. In code: clearlook.flag(%s). Starting an experiment on it switches it on.", q(in.Key), p.Project.Name, q(in.Key)), fmt.Sprint(out["id"]), nil
		})

	/* ── start_experiment ── */
	type startIn struct {
		Project    string  `json:"project" jsonschema:"The project's slug, name or id."`
		Flag       string  `json:"flag" jsonschema:"The flag's key; it needs at least two variants (create_flag with variants)."`
		Name       string  `json:"name" jsonschema:"What people call the experiment."`
		Hypothesis string  `json:"hypothesis,omitempty" jsonschema:"What you expect and why, in a sentence."`
		Metric     string  `json:"metric" jsonschema:"The primary metric: an event name (like signed_up), a goal's name, or revenue for revenue per visitor."`
		MinEffect  float64 `json:"min_effect,omitempty" jsonschema:"The smallest relative change worth finding, 0.05 for 5% (the default)."`
		confirmIn
	}
	resolveMetric := func(ctx context.Context, p ProjectRef, m string) (map[string]any, error) {
		m = strings.TrimSpace(m)
		if strings.EqualFold(m, "revenue") || strings.EqualFold(m, "revenue per visitor") {
			return map[string]any{"kind": "revenue", "name": "Revenue per visitor"}, nil
		}
		var gs struct {
			Goals []struct{ ID, Name string } `json:"goals"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/goals", p.id), nil, &gs); err == nil {
			for _, g := range gs.Goals {
				if strings.EqualFold(g.Name, m) {
					return map[string]any{"kind": "goal", "goal_id": g.ID, "name": g.Name}, nil
				}
			}
		}
		if m == "" {
			return nil, fail("missing_metric", "Name the metric: an event, a goal or revenue.", "")
		}
		return map[string]any{"kind": "event", "event": m, "name": m}, nil
	}
	flagID := func(ctx context.Context, p ProjectRef, key string) (string, error) {
		var out struct {
			Flags []struct{ ID, Key string } `json:"flags"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/flags", p.id), nil, &out); err != nil {
			return "", err
		}
		for _, f := range out.Flags {
			if f.Key == strings.TrimSpace(key) {
				return f.ID, nil
			}
		}
		return "", fail("unknown_flag", "No flag with the key "+q(key)+".", "Create it with create_flag, with variants.")
	}
	addWrite(s, srv, c, "start_experiment", "Start an experiment", "Sets up an experiment on a flag and starts it after the user confirms: the flag is switched on and sends every exposure; results refresh every 6 hours.", false,
		func(ctx context.Context, in startIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if _, err := flagID(ctx, p, in.Flag); err != nil {
				return plan{}, err
			}
			m, err := resolveMetric(ctx, p, in.Metric)
			if err != nil {
				return plan{}, err
			}
			eff := in.MinEffect
			if eff <= 0 {
				eff = 0.05
			}
			return plan{Project: p, Says: fmt.Sprintf("Start experiment %s on flag %s, measuring %s, looking for a %.0f%% change, on %s (the flag switches on)", q(orStr(in.Name, in.Flag)), q(in.Flag), q(fmt.Sprint(m["name"])), eff*100, p.Name),
				Fields: []field{{Key: "name", Title: "Name", Default: orStr(in.Name, in.Flag), Required: true}}}, nil
		},
		func(ctx context.Context, p plan, in startIn, v map[string]string) (string, string, error) {
			id, err := flagID(ctx, p.Project, in.Flag)
			if err != nil {
				return "", "", err
			}
			m, err := resolveMetric(ctx, p.Project, in.Metric)
			if err != nil {
				return "", "", err
			}
			var made struct {
				ID string `json:"id"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/experiments", p.Project.id), map[string]any{"flag_id": id, "name": v["name"], "hypothesis": in.Hypothesis, "primary_metric": m, "min_effect": in.MinEffect}, &made); err != nil {
				return "", "", err
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/experiments/%s/start", p.Project.id, url.PathEscape(made.ID)), map[string]any{}, nil); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Started %s on %s. The flag is on and every exposure is counted; read the result with get_experiment (it refreshes every 6 hours).", q(v["name"]), p.Project.Name), made.ID, nil
		})
}
