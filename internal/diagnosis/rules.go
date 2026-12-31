// Package diagnosis answers "why aren't people coming?" (Diagnosis PRD). It looks at a site from the
// outside (fetch.go, page.go, robots.go, agents.go), joins that to what real visitors did
// (visits.go) and what Google says (google.go), and turns it into one plain verdict, four stages
// and at most three fixes (diagnose.go), each with steps and a prompt for a coding agent
// (prompts.go). service.go runs it, politely and only when the machine has room.
//
// Two rules hold everywhere: when Clearlook can't be sure it says so and shows what it does know;
// and no number appears without its source, nor any overall score or grade.
package diagnosis

import (
	_ "embed"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed rules.yaml
var rulesYAML []byte

type Band struct{ Good, Poor float64 }

// CheckRule is one line of the catalogue
type CheckRule struct {
	ID, Tier, Stage, Effort, Title string
	Blocking, Setup                bool
	Area                           string // which part of the site it speaks of
	Sev                            int    // 3 blocks the site's job, 2 hurts it, 1 is a small thing
}

// Playbook is what matters most on one kind of site
type Playbook struct{ Fatal, Up, Down []string }

// Agent is a crawler whose access is checked
type Agent struct {
	Name, Label, Operator, Purpose, Published, UA string
	RobotsOnly                                    bool `yaml:"robots_only"`
}

// Rules are the public, versioned thresholds and weights
type Rules struct {
	Version    string
	Severity   map[string]float64
	Confidence map[string]float64
	Effort     map[string]float64
	Sure       map[string]float64
	Days       map[string]float64
	Goal       struct{ Fatal, Up, Normal, Down float64 }
	SevOf      map[string]int `yaml:"sev_of"` // variants that weigh more or less than their check
	Playbooks  map[string]Playbook
	Minimums   struct {
		PageShare          float64 `yaml:"page_share"`
		ClickedImpressions float64 `yaml:"clicked_impressions"`
		StayedVisits       int     `yaml:"stayed_visits"`
		ConvertedVisits    int     `yaml:"converted_visits"`
		FoundDays          int     `yaml:"found_days"`
		HistoryDays        int     `yaml:"history_days"`
		NewSiteDays        int     `yaml:"new_site_days"`
		NewSiteImpressions float64 `yaml:"new_site_impressions"`
		NotIndexedPatience int     `yaml:"not_indexed_patience_days"`
		DropVisitors       int     `yaml:"drop_visitors"`
	}
	Fall  struct{ Clicks, Shown, Least, Failing float64 }
	Proof struct {
		Sample, Weeks int
		GiveUp        int `yaml:"give_up_days"`
	}
	EmptyToBots struct{ Words int } `yaml:"empty_to_bots"`
	Speed       struct {
		LCP Band `yaml:"lcp_ms"`
		INP Band `yaml:"inp_ms"`
		CLS Band `yaml:"cls"`
	}
	PageWeight   int64 `yaml:"page_weight_bytes"`
	PreviewImage struct {
		MaxBytes int64   `yaml:"max_bytes"`
		MinWidth int     `yaml:"min_width"`
		MaxRatio float64 `yaml:"max_ratio"`
	} `yaml:"preview_image"`
	LeaveSeconds int     `yaml:"leave_seconds"`
	LeaveShare   float64 `yaml:"leave_share"`
	Checks       []CheckRule
	Agents       []Agent

	byID map[string]CheckRule
}

// weigh is how much a finding matters on this kind of site
func (r *Rules) weigh(kind, id string) float64 {
	p := r.Playbooks[kind]
	switch {
	case contains(p.Fatal, id):
		return r.Goal.Fatal
	case contains(p.Up, id):
		return r.Goal.Up
	case contains(p.Down, id):
		return r.Goal.Down
	}
	return r.Goal.Normal
}

// severityOf reads a finding's weight by its full name: W20 or W20_button
func (r *Rules) severityOf(key string) int {
	if n := r.SevOf[key]; n > 0 {
		return n
	}
	id, _, _ := strings.Cut(key, "_")
	return r.byID[id].Sev
}

// R are the rules this build runs; a broken file stops the server's tests, never a customer's check
var R = mustRules(rulesYAML)

func LoadRules(b []byte) (*Rules, error) {
	r := &Rules{}
	if err := yaml.Unmarshal(b, r); err != nil {
		return nil, err
	}
	r.byID = map[string]CheckRule{}
	for _, c := range r.Checks {
		if _, dup := r.byID[c.ID]; dup {
			return nil, fmt.Errorf("rules: %s is listed twice", c.ID)
		}
		if _, ok := r.Effort[c.Effort]; !ok {
			return nil, fmt.Errorf("rules: %s has no known effort", c.ID)
		}
		if !contains(areaOrder, c.Area) || c.Sev < 1 || c.Sev > 3 {
			return nil, fmt.Errorf("rules: %s has no area, or no weight from 1 to 3", c.ID)
		}
		r.byID[c.ID] = c
	}
	for kind, p := range r.Playbooks {
		for _, id := range append(append(append([]string{}, p.Fatal...), p.Up...), p.Down...) {
			if _, ok := r.byID[id]; !ok {
				return nil, fmt.Errorf("rules: the playbook for %s names %s, which isn't a check", kind, id)
			}
		}
	}
	if r.Version == "" || len(r.Checks) == 0 || len(r.Agents) == 0 || r.Minimums.PageShare == 0 || r.Fall.Least == 0 || r.Proof.Sample == 0 {
		return nil, fmt.Errorf("rules: incomplete")
	}
	return r, nil
}

func mustRules(b []byte) *Rules {
	r, err := LoadRules(b)
	if err != nil {
		panic(err)
	}
	return r
}

// Check finds a rule by id
func (r *Rules) Check(id string) CheckRule { return r.byID[id] }
