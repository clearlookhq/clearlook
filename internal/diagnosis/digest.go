package diagnosis

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * THE WEEK IN DIAGNOSIS (DX-18), for the Monday email:
 *   the verdict · any stage that changed · what got fixed and what it
 *   did · one next step
 *
 *   A week in which nothing changed says nothing at all. Alerts held
 *   back on a busy day (two a day is the limit) are told here. New
 *   problems come with the fixes that worked, so it is never only bad
 *   news.
 * ───────────────────────────────────────────────────────── */

// Digest is one site's week
type Digest struct {
	Verdict string
	Lines   []string // what changed, most useful first
	Next    string
}

// Week is what changed since a moment; nil when nothing did
func (s *Service) Week(ctx context.Context, pid int64, since time.Time) *Digest {
	s.init()
	if _, skip := s.site(ctx, pid); skip != "" {
		return nil
	}
	a := s.Latest(ctx, pid)
	if a.Report == nil {
		return nil
	}
	r := a.Report
	from := since.UTC().Format(time.RFC3339)
	var lines []string

	// what got fixed, and what it did
	for _, p := range a.Proofs {
		settled := p.State != "proving" && p.Outcome != nil && p.Outcome.Weeks > 0
		var first string // the week its answer came
		s.DB.QueryRowContext(ctx, `SELECT coalesce(answered_at, '') FROM diagnosis_proofs WHERE project_id = ? AND issue = ? AND fixed_at = ?`, pid, p.ID, p.FixedAt).Scan(&first)
		switch {
		case settled && first >= from && p.State != "no_change":
			l := p.Text + " Counted from real visitors."
			if p.State == "mixed" {
				l += " Mixed with Google's " + p.Outcome.Update + "."
			}
			if p.State == "changed" {
				l += " There was nothing to compare it with, so other things may be part of it."
			}
			if len(p.Outcome.Worse) > 0 {
				l += " " + p.Outcome.Worse[0] + "."
			}
			lines = append(lines, "Proven: "+p.Title+". "+l)
			if p.State != "proven" {
				lines[len(lines)-1] = p.Title + ". " + l
			}
		case p.FixedAt >= from && !settled:
			lines = append(lines, "Fixed: "+p.Title+".")
		}
	}

	// the four stages against the last check before the week began
	var was string
	was2 := map[string]string{}
	s.DB.QueryRowContext(ctx, `SELECT stages FROM diagnosis_runs WHERE project_id = ? AND stages <> '' AND ran_at < ? ORDER BY ran_at DESC, id DESC LIMIT 1`, pid, from).Scan(&was)
	json.Unmarshal([]byte(was), &was2)
	word := map[string]string{"working": "working", "problem": "in need of a fix", "blocked": "blocked", "not_enough_data": "too early to say", "not_set_up": "not set up"}
	for _, x := range r.Stages {
		b := was2[x.ID]
		if b == "" || b == x.Status {
			continue
		}
		// starting to measure a stage is news only when it starts with a problem
		if unset := b == "not_set_up" || b == "not_enough_data"; !unset {
			lines = append(lines, fmt.Sprintf("%s is now %s. It was %s.", x.Title, word[x.Status], word[b]))
		} else if x.Status == "problem" || x.Status == "blocked" {
			lines = append(lines, fmt.Sprintf("%s is now %s.", x.Title, word[x.Status]))
		}
	}

	// problems first seen this week
	var found []string
	for _, i := range r.Issues {
		if i.Hidden == "" && i.FirstSeen >= from && i.ID != r.Verdict.Cause && was != "" {
			found = append(found, i.Title)
		}
	}
	sort.Strings(found)
	if len(found) > 3 {
		found = append(found[:3], fmt.Sprintf("%d more", len(found)-3))
	}
	if len(found) > 0 {
		lines = append(lines, "New: "+strings.Join(found, ". ")+".")
	}

	lines = append(lines, r.Weeks.news(from)...)

	// alerts we held back, so a busy day wasn't a noisy one
	for _, e := range s.events(ctx, pid, since) {
		if e.Kind == "held" {
			lines = append(lines, e.Text+", on "+during(e.At)+".")
		}
	}

	// the verdict itself is news when it is another one
	var state, cause string
	had := s.DB.QueryRowContext(ctx, `SELECT state, cause FROM diagnosis_runs WHERE project_id = ? AND state <> 'failed' AND ran_at < ? ORDER BY ran_at DESC, id DESC LIMIT 1`, pid, from).Scan(&state, &cause) == nil
	moved := had && (state != r.Verdict.State || (cause != r.Verdict.Cause && r.Verdict.Cause != ""))
	if len(lines) == 0 && !moved {
		return nil
	}
	d := &Digest{Verdict: r.Verdict.Title + ". " + brief(r.Verdict.Text), Lines: lines}
	if n := r.Verdict.Next; n != nil && n.Kind == "fix" {
		for _, i := range append(append([]Issue{}, r.Issues...), r.Possible...) {
			if i.ID == n.Issue && len(i.Steps) > 0 {
				d.Next = i.Title + ": " + i.Steps[0]
			}
		}
	} else if n != nil {
		d.Next = n.Label + "."
	}
	return d
}

// brief keeps a text that fits an email's line, else its first sentence
func brief(s string) string {
	if len(s) <= 220 {
		return s
	}
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}
