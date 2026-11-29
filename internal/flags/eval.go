package flags

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Operators (main PRD 12.4)
var Operators = map[string]bool{
	"equals": true, "not_equals": true, "in": true, "not_in": true, "contains": true, "not_contains": true,
	"starts_with": true, "ends_with": true, "regex": true, "gt": true, "gte": true, "lt": true, "lte": true,
	"before": true, "after": true, "semver_gt": true, "semver_gte": true, "semver_lt": true, "semver_lte": true,
	"is_set": true, "is_not_set": true,
}

// Evaluate one flag of a ruleset for a context. In order: the flag, its switch, its prerequisites
// (depth 5), then its rules in declared order, stopping at the first rule that matches AND admits
// the unit (FF-03); nothing → the default variant.
func Evaluate(rs *Ruleset, key string, c Context) Result {
	return eval(rs, key, c, 0)
}

func eval(rs *Ruleset, key string, c Context, depth int) Result {
	f := rs.Flags[key]
	if f == nil {
		return Result{Reason: FlagNotFound}
	}
	if !f.Enabled {
		return serve(f, f.DefaultVariant, Disabled, "", 0, nil)
	}
	if depth > 5 {
		return serve(f, f.DefaultVariant, PrerequisiteFailed, "", 0, nil)
	}
	for _, p := range f.Prerequisites {
		if r := eval(rs, p.Flag, c, depth+1); r.Variant != p.Variant {
			return serve(f, f.DefaultVariant, PrerequisiteFailed, "", 0, nil)
		}
	}
	unit := c.DeviceID
	if f.BucketBy == "account" {
		unit = c.AccountID
	}
	now := c.Now
	if now.IsZero() {
		now = time.Now()
	}
	var missing []string
	var misses []RolloutMiss
	for _, r := range f.Rules {
		if r.StartsAt != nil && now.Before(*r.StartsAt) || r.EndsAt != nil && !now.Before(*r.EndsAt) {
			continue
		}
		ok := true
		for _, cond := range r.Conditions {
			m, miss := matchIn(rs, cond, c)
			missing = append(missing, miss...)
			if !m {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		needsUnit := r.Rollout < 10000 || r.Variant == ""
		if needsUnit && unit == "" {
			return serve(f, f.DefaultVariant, TargetingKeyMissing, r.ID, 0, missing)
		}
		b := 0
		if r.Rollout < 10000 {
			b = Bucket(f.Salt, unit, 0)
			if b >= r.Rollout {
				misses = append(misses, RolloutMiss{r.ID, b, r.Rollout})
				continue // matched but not admitted: the next rule may admit
			}
		}
		if r.Variant != "" {
			return serve(f, r.Variant, TargetingMatch, r.ID, b, missing)
		}
		vb := Bucket(f.Salt, unit, 1)
		return serve(f, pick(f.Variants, vb), Split, r.ID, vb, missing)
	}
	res := serve(f, f.DefaultVariant, Default, "", 0, missing)
	res.OutOfRollout = misses
	return res
}

// pick: contiguous ranges in declared order (FF-09), so widening a split only adds units
func pick(vs []Variant, b int) string {
	cum := 0
	for _, v := range vs {
		cum += v.Weight
		if b < cum {
			return v.Key
		}
	}
	if len(vs) > 0 {
		return vs[len(vs)-1].Key
	}
	return ""
}

func serve(f *Flag, variant, reason, rule string, bucket int, missing []string) Result {
	r := Result{Variant: variant, Reason: reason, RuleID: rule, Bucket: bucket, MissingProperties: dedupe(missing)}
	if f.Kind == "boolean" {
		r.Value = variant == "true"
	} else {
		r.Value = variant
	}
	for _, v := range f.Variants {
		if v.Key == variant {
			r.Payload = v.Payload
		}
	}
	return r
}

func dedupe(xs []string) []string {
	if len(xs) == 0 {
		return nil
	}
	sort.Strings(xs)
	out := xs[:1]
	for _, x := range xs[1:] {
		if x != out[len(out)-1] {
			out = append(out, x)
		}
	}
	return out
}

// matchIn: a condition, group conditions included; the properties that were missing
func matchIn(rs *Ruleset, cond Condition, c Context) (bool, []string) {
	if cond.Scope != "group" {
		m, miss := match(cond, c)
		if miss {
			return m, []string{cond.Scope + "." + cond.Property}
		}
		return m, nil
	}
	in, missing := member(rs, cond.Property, c)
	if cond.Op == "not_in_group" {
		return !in, missing
	}
	return in, missing
}

// member: is the unit in a target group? A cohort group asks the Context (the server's list); a
// rules group needs all its conditions; an unknown group has nobody in it
func member(rs *Ruleset, id string, c Context) (bool, []string) {
	g := rs.Groups[id]
	if g == nil {
		return false, nil
	}
	if g.Cohort {
		for _, x := range c.Groups {
			if x == id {
				return true, nil
			}
		}
		return false, nil
	}
	var missing []string
	for _, cond := range g.Conditions {
		m, miss := match(cond, c)
		if miss {
			missing = append(missing, cond.Scope+"."+cond.Property)
		}
		if !m {
			return false, missing
		}
	}
	return true, missing
}

// match reports whether a condition holds, and whether its property was missing. A missing
// property makes every operator false except is_not_set (12.4).
func match(cond Condition, c Context) (bool, bool) {
	v, ok := c.Properties[cond.Scope][cond.Property]
	if !ok || v == nil {
		return cond.Op == "is_not_set", cond.Op != "is_not_set" && cond.Op != "is_set"
	}
	switch cond.Op {
	case "is_set":
		return true, false
	case "is_not_set":
		return false, false
	}
	s := str(v)
	norm := func(x string) string {
		if cond.IgnoreCase {
			return strings.ToLower(x)
		}
		return x
	}
	want := norm(str(cond.Value))
	switch cond.Op {
	case "equals":
		return norm(s) == want, false
	case "not_equals":
		return norm(s) != want, false
	case "in", "not_in":
		in := false
		for _, x := range list(cond.Value) {
			in = in || norm(s) == norm(x)
		}
		return in == (cond.Op == "in"), false
	case "contains":
		return strings.Contains(norm(s), want), false
	case "not_contains":
		return !strings.Contains(norm(s), want), false
	case "starts_with":
		return strings.HasPrefix(norm(s), want), false
	case "ends_with":
		return strings.HasSuffix(norm(s), want), false
	case "regex":
		re, err := compiled(str(cond.Value), cond.IgnoreCase)
		return err == nil && re.MatchString(s), false
	case "gt", "gte", "lt", "lte":
		a, e1 := number(s)
		b, e2 := number(str(cond.Value))
		if e1 != nil || e2 != nil {
			return false, false
		}
		return cmp(cond.Op, compareF(a, b)), false
	case "before", "after":
		a, e1 := when(s)
		b, e2 := when(str(cond.Value))
		if e1 != nil || e2 != nil {
			return false, false
		}
		if cond.Op == "before" {
			return a.Before(b), false
		}
		return a.After(b), false
	case "semver_gt", "semver_gte", "semver_lt", "semver_lte":
		a, ok1 := semver(s)
		b, ok2 := semver(str(cond.Value))
		if !ok1 || !ok2 {
			return false, false
		}
		return cmp(strings.TrimPrefix(cond.Op, "semver_"), compareSemver(a, b)), false
	}
	return false, false
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func list(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, len(x))
		for i, e := range x {
			out[i] = str(e)
		}
		return out
	case []string:
		return x
	}
	return []string{str(v)}
}

func cmp(op string, c int) bool {
	switch op {
	case "gt":
		return c > 0
	case "gte":
		return c >= 0
	case "lt":
		return c < 0
	case "lte":
		return c <= 0
	}
	return false
}

func compareF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func when(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02", s)
}

// semver: major.minor.patch, a leading v allowed, pre-release and build ignored
func semver(s string) ([3]int, bool) {
	var out [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func compareSemver(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			return compareF(float64(a[i]), float64(b[i]))
		}
	}
	return 0
}

var (
	reMu    sync.Mutex
	reCache = map[string]*regexp.Regexp{}
)

// compiled: Go's regexp is RE2, the syntax every SDK must share (12.4)
func compiled(p string, fold bool) (*regexp.Regexp, error) {
	if fold {
		p = "(?i)" + p
	}
	reMu.Lock()
	defer reMu.Unlock()
	if re, ok := reCache[p]; ok {
		return re, nil
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return nil, err
	}
	if len(reCache) < 2000 {
		reCache[p] = re
	}
	return re, nil
}

// numRe: plain decimal numbers only, so every SDK reads the same values as numbers ("Inf", hex,
// " 5" are not numbers here)
var numRe = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)

func number(s string) (float64, error) {
	if !numRe.MatchString(s) {
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseFloat(s, 64)
}

// On says whether a result counts as "on" for SDKs that only know on and off (PostHog's): a
// boolean flag serving true; a multivariate flag a rule served; a config flag that is switched on
func On(f *Flag, r Result) bool {
	if f == nil {
		return false
	}
	switch f.Kind {
	case "boolean":
		return r.Variant == "true"
	case "multivariate":
		return r.Reason == TargetingMatch || r.Reason == Split
	}
	return r.Reason != Disabled && r.Reason != PrerequisiteFailed && r.Reason != FlagNotFound
}
