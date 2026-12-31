package staff

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestDue(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-16T10:00:00Z": "2026-12-14T07:00:00Z", // Wednesday: this Monday
		"2026-12-14T06:59:00Z": "2026-12-07T07:00:00Z", // Monday before 07:00: last Monday
		"2026-12-14T07:00:00Z": "2026-12-14T07:00:00Z",
		"2026-12-20T23:00:00Z": "2026-12-14T07:00:00Z", // Sunday
	} {
		n, _ := time.Parse(time.RFC3339, now)
		if got := due(n).Format(time.RFC3339); got != want {
			t.Errorf("due(%s) = %s, want %s", now, got, want)
		}
	}
}

func TestWatch(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	type post struct{ subject, body string }
	var sent []post
	g := &Gate{DB: meta.DB(), Emails: map[string]bool{"boss@clearlook.dev": true}, Mail: func(_ context.Context, _ []string, subject, body string) error {
		sent = append(sent, post{subject, body})
		return nil
	}}
	faq := `<html><head><title>x</title></head><body><nav>Docs</nav><p>Firebase Dynamic Links will shut down on January 11th, 2027. After that, links return 404.</p><p>Billing is unrelated to this page at all.</p></body></html>`
	apple := `<rss><channel><item><guid>a1</guid><title>Swift 7 released</title><description>Faster builds.</description><link>https://developer.apple.com/news/?id=a1</link></item></channel></rss>`
	pages := map[string]string{}
	for _, s := range Sources {
		pages[s.URL] = `<html><body><p>Nothing relevant on this page today, honestly.</p></body></html>`
	}
	pages[Sources[0].URL] = faq
	pages[Sources[2].URL] = apple
	pages[Sources[3].URL] = `<feed><entry><id>b1</id><title>Compose news</title><summary>Lists got faster.</summary><link rel="alternate" href="https://android-developers.googleblog.com/b1"/></entry></feed>`
	delete(pages, Sources[4].URL) // one source down
	clock := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	w := &Watch{
		Alerts: &Alerts{Gate: g},
		Now:    func() time.Time { return clock },
		Fetch: func(_ context.Context, url string) (string, error) {
			return pages[url], nil
		},
	}

	// week one: the baseline, no changes, the failed source named
	w.Tick(ctx)
	if len(sent) != 1 || !strings.Contains(sent[0].subject, "could not be read") || !strings.Contains(sent[0].body, "Play Install Referrer") {
		t.Fatalf("week one: %+v", sent)
	}
	// later the same week: nothing more
	clock = clock.Add(30 * time.Hour)
	w.Tick(ctx)
	if len(sent) != 1 {
		t.Fatalf("posted twice in a week: %+v", sent)
	}

	// week two: Google moves the date, Apple posts about Universal Links, a link-free post is ignored
	pages[Sources[4].URL] = `<p>Version 2.2 of the library is current today.</p>`
	pages[Sources[0].URL] = strings.Replace(faq, "January 11th, 2027", "March 1st, 2027", 1)
	pages[Sources[2].URL] = strings.Replace(apple, "</channel>", `<item><guid>a2</guid><title>Universal links in iOS 27</title><description>Associated domains now verify at install.</description><link>https://developer.apple.com/news/?id=a2</link></item><item><guid>a3</guid><title>Vision Pro labs</title><description>Book a slot.</description></item></channel>`, 1)
	clock = time.Date(2026, 12, 21, 7, 5, 0, 0, time.UTC)
	w.Tick(ctx)
	if len(sent) != 2 {
		t.Fatalf("week two not posted: %+v", sent)
	}
	b := sent[1].body
	for _, want := range []string{"New: March 1st, 2027", "Gone: January 11th, 2027", "Universal links in iOS 27", "links-data.ts"} {
		if !strings.Contains(b, want) {
			t.Errorf("week two body lacks %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "Vision Pro") || strings.Contains(b, "Compose") || strings.Contains(b, "Billing") {
		t.Errorf("unrelated news posted:\n%s", b)
	}
	if !strings.HasPrefix(sent[1].subject, "Platform watch: ") || strings.Contains(sent[1].subject, "nothing") {
		t.Errorf("subject: %s", sent[1].subject)
	}

	// week three: nothing changed, and it still posts
	clock = clock.AddDate(0, 0, 7)
	w.Tick(ctx)
	if len(sent) != 3 || !strings.Contains(sent[2].subject, "nothing about links changed") {
		t.Fatalf("quiet week: %+v", sent[len(sent)-1])
	}
}
