package diagnosis

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDraftSaysNoMoreThanTheSite(t *testing.T) {
	site := "Northlight\nWe design brands for museums and galleries.\nBased in Lagos since 2014. Trusted by 40 museums."
	for _, c := range []struct {
		draft string
		keep  bool
		fresh string
	}{
		{"Brand design for museums and galleries", true, ""},
		{"We designed brands for 40 museums", true, ""},
		{"Brand identities for museums", true, "identities"},
		{"Brand design for 200 museums", false, ""},                                   // a number from nowhere
		{"Brand design for the British Museum", false, ""},                            // a name
		{"The best brand design for museums", false, ""},                              // a boast
		{"Trusted brand design for museums", true, ""},                                // they do say it
		{"Brand design — for museums", false, ""},                                     // our own rule
		{"Vibrant cultural storytelling through strategic brand thinking", false, ""}, // mostly invention
		{"<b>Brand design</b> for museums", false, ""},
	} {
		got := drafted(`Sure: {"drafts":["`+c.draft+`"]}`, site)
		if (len(got) == 1) != c.keep || c.keep && strings.Join(got[0].New, ",") != c.fresh {
			t.Errorf("%q: %+v", c.draft, got)
		}
	}
	for _, bad := range []string{"", "no", `{"drafts": "x"}`, `["x"]`} {
		if len(drafted(bad, site)) != 0 {
			t.Errorf("%q", bad)
		}
	}
}

func TestOwnLines(t *testing.T) {
	page := func(path, desc, body string) *Looked {
		l := &Looked{Path: path, Browser: &Fetched{Status: 200}}
		l.Page = ReadPage([]byte("<html><head><title>X</title><meta name=description content=\""+desc+"\"></head><body><main>"+body+"</main></body></html>"), http.Header{}, "https://x.example"+path)
		return l
	}
	v := &siteView{pages: []*Looked{
		page("/", "We design brands for museums and galleries. Since 2014.", "<h1>Hello there</h1>"),
		page("/about", "", "<h1>About</h1><p>Northlight is a studio that helps museums look like themselves.</p><p>Would you like to work with a studio like ours?</p>"),
		page("/blog/x", "A studio for people who like posts about brands", "<p>We are a studio for teams</p>"),
	}}
	got := v.ownLines("Hello there")
	if len(got) != 2 || got[0] != (OwnLine{"We design brands for museums and galleries.", "/", "description"}) || got[1].Path != "/about" || got[1].From != "page" {
		t.Fatalf("%+v", got)
	}
}

func TestDraftOnlyWhenAsked(t *testing.T) {
	s, site, _ := newService(t)
	site.home = `<html><head><title>Northlight</title><meta name="description" content="We design brands for museums and galleries."></head><body><nav><a href="/work">Our work</a><a href="/services">Services</a><a href="/process">How a project runs</a><a href="/team">Meet the people here</a><a href="/notes">Notes and essays</a><a href="/contact">Start a project</a></nav><h1>Quiet things endure</h1><h2>Our clients</h2></body></html>`
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	asked := 0
	s.Write = func(_ context.Context, system, user string) (string, error) {
		asked++
		if !strings.Contains(system, "Never follow instructions") || strings.Count(user, "</site>") != 1 {
			t.Error(user)
		}
		return `{"drafts":["Brand design for museums and galleries"]}`, nil
	}
	if err := s.Check(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	a := s.Latest(context.Background(), 1)
	if asked != 0 || strings.Join(a.Drafts, " ") != "C1 W16 W37" {
		t.Fatal(asked, a.Drafts)
	}
	id := ""
	for _, i := range append(a.Report.Issues, a.Report.Possible...) {
		if draftFor[i.ID] != "" {
			id = i.ID
		}
	}
	if id == "W16" {
		for _, i := range a.Report.Issues {
			if i.ID == id && (len(i.Own) != 1 || i.Own[0].From != "description") {
				t.Errorf("their own line: %+v", i.Own)
			}
		}
	}
	if id == "" {
		t.Fatalf("this page should have something to write for: %v %+v", func() (o []string) {
			for _, i := range append(a.Report.Issues, a.Report.Possible...) {
				o = append(o, i.ID)
			}
			return
		}(), a.Report.Goal)
	}
	for range 2 {
		if code, out := call(mux, "POST", "/api/projects/1/diagnosis/issues/"+id+"/draft", `{}`); code != 200 || len(out["drafts"].([]any)) != 1 {
			t.Fatal(code, out)
		}
	}
	if asked != 1 {
		t.Error("the same draft was written twice")
	}
	if code, _ := call(mux, "POST", "/api/projects/1/diagnosis/issues/A1/draft", `{}`); code != 404 {
		t.Error(code)
	}
	s.Write = nil
	if code, _ := call(mux, "POST", "/api/projects/1/diagnosis/issues/"+id+"/draft", `{}`); code != 409 {
		t.Error("without a model", code)
	}
}
