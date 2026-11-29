// Package flags is Clearlook's feature flags (feature flags PRD FX-1 to FX-3, main PRD FF-01 to
// FF-50): flags live in SQLite, a project's ruleset is compiled in the save request and served
// from memory, and the same evaluator runs on the server and, as a port, in the web script.
package flags

import (
	"encoding/json"
	"time"
)

// Variant is one value a flag can serve; Weight is its share of a split in hundredths of a
// percent (all of a flag's weights sum to 10,000)
type Variant struct {
	Key     string          `json:"key"`
	Weight  int             `json:"weight"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Condition is one test on a property; Value is a string, number, bool or list
type Condition struct {
	Scope      string `json:"scope"` // person | device | account | group (Property = the group's id, Op = in_group | not_in_group)
	Property   string `json:"property"`
	Op         string `json:"op"`
	Value      any    `json:"value,omitempty"`
	IgnoreCase bool   `json:"ignoreCase,omitempty"`
}

// Rule (main PRD 12.4): conditions joined with AND, a rollout of 0 to 10,000, and what it serves:
// one fixed variant, or a split by weight; an optional schedule
type Rule struct {
	ID         string      `json:"id"`
	Conditions []Condition `json:"conditions"`
	Rollout    int         `json:"rollout"`
	Variant    string      `json:"variant,omitempty"` // fixed; empty = split
	StartsAt   *time.Time  `json:"startsAt,omitempty"`
	EndsAt     *time.Time  `json:"endsAt,omitempty"`
}

// Prerequisite: another flag must serve this variant first
type Prerequisite struct {
	Flag    string `json:"flag"`
	Variant string `json:"variant"`
}

// Flag as the ruleset carries it
type Flag struct {
	Key            string         `json:"key"`
	Salt           string         `json:"salt"`
	Kind           string         `json:"kind"` // boolean | multivariate | config
	Enabled        bool           `json:"enabled"`
	Variants       []Variant      `json:"variants"`
	DefaultVariant string         `json:"defaultVariant"`
	BucketBy       string         `json:"bucketBy"` // device | account
	Rules          []Rule         `json:"rules"`
	Prerequisites  []Prerequisite `json:"prerequisites,omitempty"`
	// SampleRate: share of plain-flag exposures sent (FF-33), 0 to 1; experiments send all
	SampleRate float64 `json:"sampleRate,omitempty"`
	Experiment bool    `json:"experiment,omitempty"`
}

// Group is a target group as the ruleset carries it (FX-6): conditions that must all hold, or a
// cohort, whose members never leave the server: the unit's Context.Groups says which it is in
type Group struct {
	Conditions []Condition `json:"conditions,omitempty"`
	Cohort     bool        `json:"cohort,omitempty"`
}

// Ruleset is everything a project's SDKs need, one version at a time
type Ruleset struct {
	Version     int               `json:"version"`
	HashVersion int               `json:"hashVersion"`
	Flags       map[string]*Flag  `json:"flags"`
	Groups      map[string]*Group `json:"groups,omitempty"` // only the groups live flags use
}

// Context is who is asking: the units a flag can bucket on and the properties rules read
type Context struct {
	DeviceID   string                    `json:"device_id,omitempty"`
	UserID     string                    `json:"user_id,omitempty"`
	AccountID  string                    `json:"account_id,omitempty"`
	Properties map[string]map[string]any `json:"properties,omitempty"` // scope → property → value
	// Groups: the cohort-backed target groups this unit is in (the server knows; browsers ask it)
	Groups []string  `json:"groups,omitempty"`
	Now    time.Time `json:"-"`
}

// Result of one evaluation (reasons from main PRD 12.x)
type Result struct {
	Variant           string          `json:"variant"`
	Value             any             `json:"value"` // bool for boolean flags, else the variant key
	Payload           json.RawMessage `json:"payload,omitempty"`
	Reason            string          `json:"reason"`
	RuleID            string          `json:"ruleId,omitempty"`
	Bucket            int             `json:"bucket,omitempty"`
	MissingProperties []string        `json:"missingProperties,omitempty"`
	// OutOfRollout: rules that matched but whose rollout left this unit out, with its bucket
	// (explains a DEFAULT on the Test tab)
	OutOfRollout []RolloutMiss `json:"outOfRollout,omitempty"`
}

// RolloutMiss is a rule that matched a unit its rollout didn't admit
type RolloutMiss struct {
	RuleID  string `json:"ruleId"`
	Bucket  int    `json:"bucket"`
	Rollout int    `json:"rollout"`
}

// Reasons
const (
	TargetingMatch      = "TARGETING_MATCH"
	Split               = "SPLIT"
	Default             = "DEFAULT"
	Disabled            = "DISABLED"
	PrerequisiteFailed  = "PREREQUISITE_FAILED"
	FlagNotFound        = "FLAG_NOT_FOUND"
	TargetingKeyMissing = "TARGETING_KEY_MISSING"
)
