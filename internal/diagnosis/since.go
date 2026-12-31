package diagnosis

import "strings"

// Since is what became of the last report's problems, when a site is checked again
type Since struct {
	At    string      `json:"at"`
	Fixed []SinceItem `json:"fixed"`
	New   []SinceItem `json:"new"`
	Same  int         `json:"same"`
}

type SinceItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// sinceThen compares two reports made by the same rules. A problem counts as fixed only when this check
// looked for it again, on the same pages, and it was gone. nil = nothing fair to say
func sinceThen(was, now *Report, in *Input) *Since {
	ok := func(r *Report) bool { return r.Verdict.State != "unreachable" && r.Verdict.State != "blocked_check" }
	if was.RanAt == "" || was.Rules != now.Rules || !ok(was) || !ok(now) {
		return nil
	}
	all := func(r *Report) []Issue { // low confidence comes and goes: neither fixed nor new
		out := append([]Issue{}, r.Issues...)
		for _, i := range r.Goal.flaws() {
			if i.Confidence != "low" {
				out = append(out, i)
			}
		}
		return out
	}
	maybe := map[string]bool{}
	for _, l := range [][]Issue{now.Possible, now.Goal.flaws(), was.Possible, was.Goal.flaws()} {
		for _, i := range l {
			if i.Confidence == "low" {
				maybe[i.ID] = true
			}
		}
	}
	read := map[string]bool{}
	for _, l := range in.Pages {
		read[l.Path] = l.Page != nil && l.Browser.OK()
	}
	status := map[string]string{}
	for _, c := range now.Checks {
		status[c.ID] = c.Status
	}
	same := was.Goal.judged() == now.Goal.judged() && (was.Goal == nil) == (now.Goal == nil)
	before, after := map[string]bool{}, map[string]bool{}
	s := &Since{At: was.RanAt, Fixed: []SinceItem{}, New: []SinceItem{}}
	for _, i := range all(now) {
		after[i.ID] = true
	}
	for _, i := range all(was) {
		if before[i.ID] {
			continue
		}
		before[i.ID] = true
		if after[i.ID] {
			s.Same++
			continue
		}
		looked := !maybe[i.ID]
		for n, p := range i.Pages {
			looked = looked && (n > 2 || read[p])
		}
		if strings.HasPrefix(i.ID, "W") {
			looked = looked && same
		} else {
			looked = looked && (status[i.ID] == "pass" || status[i.ID] == "info")
		}
		if looked {
			s.Fixed = append(s.Fixed, SinceItem{i.ID, i.Title})
		}
	}
	for _, i := range all(now) {
		if !before[i.ID] && !maybe[i.ID] && (same || !strings.HasPrefix(i.ID, "W")) && !contains([]string{"W17"}, i.ID) {
			before[i.ID] = true
			s.New = append(s.New, SinceItem{i.ID, i.Title})
		}
	}
	return s
}
