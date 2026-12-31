package diagnosis

import (
	"context"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestKindsLive measures how often we are right about what a site is for, on real sites a person
// labelled (testdata/kinds.txt). KEEP=dir keeps what was read, so rules can be tried again without
// asking anyone's server twice. Never part of a normal run
func TestKindsLive(t *testing.T) {
	if os.Getenv("LIVE") != "kinds" {
		t.Skip("set LIVE=kinds")
	}
	file := "testdata/kinds.txt"
	if k := os.Getenv("KINDS"); k != "" { // world, unseen
		file = "testdata/kinds_" + k + ".txt"
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	keep := os.Getenv("KEEP")
	var mu sync.Mutex
	var wg sync.WaitGroup
	lines, n := []string{}, map[string]int{}
	lanes := make(chan struct{}, 30)
	s, _, _ := newService(t)
	s.Fetch, s.Now = &Fetcher{PublicOnly: true, Slots: 90, Timeout: 15 * time.Second}, nil
	for _, l := range strings.Split(string(b), "\n") {
		want, host, ok := strings.Cut(l, " ")
		if !ok || strings.HasPrefix(l, "#") {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			lanes <- struct{}{}
			defer func() { <-lanes }()
			in, err := readKept(s, keep, host)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				n["unread"]++
				lines = append(lines, fmt.Sprintf("unread  %-26s %v", host, err))
				return
			}
			r := Diagnose(in)
			if os.Getenv("SHOW") == "findings" { // every one of them, to be checked by a person against the site
				shown := append(append([]Issue{}, r.Goal.flaws()...), append(append([]Issue{}, r.Issues...), r.Possible...)...)
				for _, i := range shown {
					ev := ""
					for _, e := range i.Evidence {
						ev += " {" + e.Text + "}"
					}
					fmt.Printf("%s|%s|%s|%s|%s |%s\n", i.ID+pre("_", i.Variant), host, i.Confidence, i.Title, i.Text, ev)
				}
			}
			g := r.Goal
			if g == nil {
				n["unread"]++
				lines = append(lines, fmt.Sprintf("unread  %-26s not judged: %s", host, Diagnose(in).Verdict.Title))
				return
			}
			right := contains(strings.Split(want, "/"), g.Kind)
			verdict := map[[2]bool]string{{true, true}: "right", {true, false}: "guess", {false, true}: "WRONG", {false, false}: "missed"}[[2]bool{right, g.Sure}]
			n[verdict]++
			lines = append(lines, fmt.Sprintf("%-7s %-26s want %-16s got %-10s %v | %s", verdict, host, want, g.Kind, g.Because, ids(g.flaws())))
		}()
	}
	wg.Wait()
	sort.Strings(lines)
	fmt.Println(strings.Join(lines, "\n"))
	read := n["right"] + n["guess"] + n["WRONG"] + n["missed"]
	fmt.Printf("read %d: sure and right %d, right guess %d, missed %d, WRONG %d. Right %.0f%%\n", read, n["right"], n["guess"], n["missed"], n["WRONG"], 100*float64(n["right"]+n["guess"])/float64(max(read, 1)))
}

func readKept(s *Service, dir, host string) (*Input, error) {
	file := filepath.Join(dir, host+".gob")
	if dir != "" {
		if f, err := os.Open(file); err == nil {
			defer f.Close()
			in := &Input{}
			return in, gob.NewDecoder(f).Decode(in)
		}
	}
	ctx, stop := context.WithTimeout(context.Background(), 6*time.Minute)
	defer stop()
	in, err := s.gather(ctx, 0, host, scope{outside: true}, func(string) {})
	if err != nil || len(in.Pages) == 0 || !in.Pages[0].Browser.OK() || dir == "" {
		return in, err
	}
	f, err := os.Create(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return in, gob.NewEncoder(f).Encode(in)
}
