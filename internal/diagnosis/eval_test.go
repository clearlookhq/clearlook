package diagnosis

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

/* ─────────────────────────────────────────────────────────
 * THE ACCURACY TEST (DC-17)
 *   Every labelled site as it was read one day, judged again by today's
 *   rules: nobody's server is asked, so the answer is the same each time.
 *   EVAL=dir of *.gob, made by TestKindsLive with KEEP. The pages are
 *   other people's words, so they are kept out of the repository
 *   (.data/eval on the machine that made them), and the numbers are
 *   published in docs/site/accuracy.md.
 *
 *   It fails when a kind is said for sure and is wrong, when fewer than
 *   three in four are right, or when any sentence breaks a rule of ours.
 * ───────────────────────────────────────────────────────── */

func TestEval(t *testing.T) {
	dir := os.Getenv("EVAL")
	if dir == "" {
		t.Skip("set EVAL to a folder of kept sites")
	}
	want := labelled(t)
	files, _ := filepath.Glob(filepath.Join(dir, "*.gob"))
	n, seen := map[string]int{}, map[string]int{}
	quoted := 0
	for _, file := range files {
		host := strings.TrimSuffix(filepath.Base(file), ".gob")
		in := &Input{}
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		err = gob.NewDecoder(f).Decode(in)
		f.Close()
		if err != nil {
			t.Errorf("%s: %v", host, err)
			continue
		}
		r := Diagnose(in)
		for _, i := range append(append(append([]Issue{}, r.Goal.flaws()...), r.Issues...), r.Possible...) {
			seen[i.ID]++
			for _, s := range []string{i.Title, i.Text, i.Why, i.FixedWhen} {
				s = regexp.MustCompile(`“[^”]*”`).ReplaceAllString(s, "“”") // their words, not ours
				if strings.ContainsAny(s, "{}—") || strings.Contains(s, "%!") || strings.Contains(s, "  ") {
					t.Errorf("%s %s: %q", host, i.ID, s)
				}
			}
			for _, q := range i.Quotes {
				quoted++
				if !onSite(in, q) {
					t.Errorf("%s %s quotes words that aren't there: %q", host, i.ID, q)
				}
			}
		}
		k, ok := want[host]
		if !ok || r.Goal == nil {
			n["unread"]++
			continue
		}
		right := contains(strings.Split(k, "/"), r.Goal.Kind)
		switch {
		case right && r.Goal.Sure:
			n["right"]++
		case right:
			n["guess"]++
		case r.Goal.Sure:
			n["wrong"]++
			t.Errorf("%s is %s, and we said %s for sure: %v", host, k, r.Goal.Kind, r.Goal.Because)
		default:
			n["unsure"]++
		}
	}
	judged := n["right"] + n["guess"] + n["wrong"] + n["unsure"]
	if judged == 0 {
		t.Fatal("no kept site could be judged")
	}
	share := float64(n["right"]+n["guess"]) / float64(judged)
	if share < 0.75 {
		t.Errorf("only %.0f%% right", 100*share)
	}
	var ids []string
	for id, c := range seen {
		ids = append(ids, fmt.Sprintf("%s %d", id, c))
	}
	sort.Strings(ids)
	t.Logf("%d kept, %d judged: %d right for sure, %d right as a guess, %d not sure, %d wrong (%.0f%% right). %d quotes checked", len(files), judged, n["right"], n["guess"], n["unsure"], n["wrong"], 100*share, quoted)
	t.Log(strings.Join(ids, ", "))
}

// labelled is what a person said each site is for
func labelled(t *testing.T) map[string]string {
	want := map[string]string{}
	for _, f := range []string{"testdata/kinds.txt", "testdata/kinds_world.txt"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(string(b), "\n") {
			if k, h, ok := strings.Cut(l, " "); ok && !strings.HasPrefix(l, "#") {
				want[strings.TrimSpace(h)] = k
			}
		}
	}
	return want
}

// onSite looks for a quote in everything we read, the way a person would: spaces and curls aside
func onSite(in *Input, q string) bool {
	fold := func(s string) string {
		return strings.ToLower(regexp.MustCompile(`[^\p{L}\p{N}]+`).ReplaceAllString(s, ""))
	}
	q = fold(strings.TrimSuffix(strings.TrimSpace(q), "…"))
	for _, l := range in.Pages {
		if l.Page == nil || l.Page.Shape == nil {
			continue
		}
		var b strings.Builder
		for _, s := range []string{l.Page.Title, l.Page.Description, l.Page.Text, strings.Join(l.Page.H1, " "), strings.Join(l.Page.Shape.Dates, " ")} {
			b.WriteString(s + " ")
		}
		for _, w := range l.Page.Shape.Words {
			b.WriteString(w.Text + " ")
		}
		for _, a := range l.Page.Shape.Acts {
			b.WriteString(a.Text + " " + a.Href + " ")
		}
		for _, row := range l.Page.Shape.Rows {
			for _, p := range row.Pieces {
				b.WriteString(p.Shown + " " + p.Name + " " + p.Busy + " ")
			}
		}
		if strings.Contains(fold(b.String()), q) {
			return true
		}
	}
	return false
}
