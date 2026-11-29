package checkup

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

/* AI wording (Databuddy PRD PI-4): when the server has its own model (PLATFORM_AI; Clearlook
 * holds no team keys), the week's headline and findings are reworded in plain words. The
 * template wording (PI-3) is always made first and is what goes out whenever the rewrite fails
 * any check:
 *   numbers   every number in the rewrite must be one already in the template ("never adds
 *             numbers that aren't in the evidence"); one new number and the rewrite is dropped
 *   shape     the same findings, in the same order; links are never the model's to change
 *   style     plain words, no event codes, no dashes, no markdown */

// Words sends one instruction and one message to the server's model and returns its reply;
// nil when the server has none (then the template wording goes out as it is).
type Words func(ctx context.Context, system, user string) (string, error)

const wordsPrompt = `You reword a website's weekly analytics check-up so a busy founder understands it at a glance.
You get JSON: {"headline": "...", "findings": [{"title": "...", "detail": "...", "next": "..."}]}.
Reply with JSON of exactly the same shape, the same number of findings, in the same order.
Rules: use only numbers that appear in the input, written the same way; never add, compute, round differently or invent a number.
Plain words, short sentences, no event codes like "$pageview", no markdown, no dashes. Keep each title under 8 words and each detail under 30.`

type worded struct {
	Headline string `json:"headline"`
	Findings []struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Next   string `json:"next"`
	} `json:"findings"`
}

var numRe = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// numbers: every number in a text, commas dropped ("1,204" and "1204" are the same number)
func numbers(s string) map[string]bool {
	out := map[string]bool{}
	for _, n := range numRe.FindAllString(s, -1) {
		out[strings.ReplaceAll(n, ",", "")] = true
	}
	return out
}

// Reword returns the model's wording, or the template's when there is no model or any check fails.
func Reword(ctx context.Context, w Words, headline string, fs []Finding) (string, []Finding, bool) {
	if w == nil || len(fs) == 0 && headline == "" {
		return headline, fs, false
	}
	in := worded{Headline: headline}
	for _, f := range fs {
		in.Findings = append(in.Findings, struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
			Next   string `json:"next"`
		}{f.Title, f.Detail, f.Next})
	}
	b, _ := json.Marshal(in)
	reply, err := w(ctx, wordsPrompt, string(b))
	if err != nil {
		return headline, fs, false
	}
	if i, j := strings.Index(reply, "{"), strings.LastIndex(reply, "}"); i >= 0 && j > i {
		reply = reply[i : j+1]
	}
	var out worded
	if json.Unmarshal([]byte(reply), &out) != nil || len(out.Findings) != len(fs) || strings.TrimSpace(out.Headline) == "" {
		return headline, fs, false
	}
	allowed := numbers(string(b))
	var all strings.Builder
	all.WriteString(out.Headline)
	for _, f := range out.Findings {
		if strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Detail) == "" {
			return headline, fs, false
		}
		all.WriteString(" " + f.Title + " " + f.Detail + " " + f.Next)
	}
	text := all.String()
	for n := range numbers(text) {
		if !allowed[n] {
			return headline, fs, false // a number the evidence doesn't have
		}
	}
	if strings.ContainsAny(text, "—–") || strings.Contains(text, "$pageview") || strings.Contains(text, "**") {
		return headline, fs, false
	}
	res := make([]Finding, len(fs))
	for i, f := range fs {
		res[i] = Finding{Title: strings.TrimSpace(out.Findings[i].Title), Detail: strings.TrimSpace(out.Findings[i].Detail), Next: strings.TrimSpace(out.Findings[i].Next), Link: f.Link}
		if res[i].Next == "" {
			res[i].Next = f.Next
		}
	}
	return strings.TrimSpace(out.Headline), res, true
}
