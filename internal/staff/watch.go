package staff

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

/* ─────────────────────────────────────────────────────────
 * PLATFORM WATCH (Deep Links PRD P10, DL-20)
 *   what     Google's Dynamic Links FAQ, Firebase's release notes, Apple's developer news,
 *            the Android developers blog and the Play Install Referrer page
 *   when     once a week, Monday 07:00 UTC (08:00 Lagos); remembered in instance_state, so a
 *            restart never posts twice and a server that was off catches up once
 *   how      pages: the sentences that mention links are kept; a new one is a change.
 *            feeds: a new entry whose title or summary mentions links is a change.
 *            the FAQ: every date it names is kept; a new or missing date is said first,
 *            because the shutdown status page quotes it
 *   posts    always, to the admin Slack channel and admin email: what changed with its
 *            source, or "nothing changed" with what was read, so a silent week means the
 *            job broke, not that the platforms stood still
 *   where    the hosted server only (main.go); self-hosters don't need it
 * ───────────────────────────────────────────────────────── */

// Source is one thing the watch reads.
type Source struct {
	ID   string
	Name string
	URL  string
	Feed bool // RSS or Atom; otherwise an HTML page
	// Dates: keep the dates the page names (the FDL FAQ)
	Dates bool
}

// Sources is what the weekly watch reads.
var Sources = []Source{
	{ID: "fdl_faq", Name: "Firebase Dynamic Links FAQ", URL: "https://firebase.google.com/support/dynamic-links-faq", Dates: true},
	{ID: "firebase_releases", Name: "Firebase release notes", URL: "https://firebase.google.com/support/releases"},
	{ID: "apple_news", Name: "Apple developer news", URL: "https://developer.apple.com/news/rss/news.rss", Feed: true},
	{ID: "android_blog", Name: "Android developers blog", URL: "https://android-developers.googleblog.com/feeds/posts/default", Feed: true},
	{ID: "install_referrer", Name: "Play Install Referrer library", URL: "https://developer.android.com/google/play/installreferrer/library"},
}

// linky picks out text about links: deep links, Universal Links, App Links, the files phones
// fetch, install referrers and Dynamic Links themselves.
var linky = regexp.MustCompile(`(?i)\b(dynamic links?|deep ?links?|deferred|universal links?|app links?|associated domains?|apple-app-site-association|assetlinks|digital asset links|install referrer|page\.link|app clips?|instant apps?|intent filters?|autoverify|link verification|smart app banner)\b`)

// Watch runs the weekly read.
type Watch struct {
	Alerts *Alerts
	// Fetch reads a URL; nil uses a guarded client
	Fetch func(ctx context.Context, url string) (string, error)
	Now   func() time.Time
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

// Run checks once an hour whether this week's read is due.
func (w *Watch) Run(ctx context.Context) {
	if w.Alerts.Slack == "" {
		w.Alerts.Slack = os.Getenv("PLATFORM_ADMIN_SLACK_WEBHOOK")
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := w.Tick(ctx); err != nil {
			slog.Warn("platform watch", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// due is the start of this week's slot: the latest Monday 07:00 UTC at or before now.
func due(now time.Time) time.Time {
	d := (int(now.Weekday()) + 6) % 7 // days since Monday
	slot := time.Date(now.Year(), now.Month(), now.Day()-d, 7, 0, 0, 0, time.UTC)
	if slot.After(now) {
		slot = slot.AddDate(0, 0, -7)
	}
	return slot
}

type seen struct {
	Lines []string `json:"lines,omitempty"` // hashes of sentences or entry ids
	Dates []string `json:"dates,omitempty"`
	At    string   `json:"at"`
}

// Change is one thing the watch found.
type Change struct {
	Source string
	URL    string
	What   string
}

// Tick reads every source when this week's slot hasn't run yet, and posts.
func (w *Watch) Tick(ctx context.Context) error {
	db := w.Alerts.Gate.DB
	slot := due(w.now()).Format(time.RFC3339)
	var last string
	db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'link_watch_last'`).Scan(&last)
	if last >= slot {
		return nil
	}
	changes, read, failed := w.Read(ctx)
	// mark the week first, so a post that fails is not repeated every hour
	setState(ctx, db, "link_watch_last", slot)
	subject, body := report(changes, read, failed)
	w.Alerts.send(ctx, subject, body)
	return nil
}

// Read reads every source, compares it with last time and saves what it saw.
func (w *Watch) Read(ctx context.Context) (changes []Change, read []string, failed []string) {
	db := w.Alerts.Gate.DB
	fetch := w.Fetch
	if fetch == nil {
		fetch = getText
	}
	for _, s := range Sources {
		raw, err := fetch(ctx, s.URL)
		if err != nil || strings.TrimSpace(raw) == "" {
			failed = append(failed, s.Name)
			slog.Warn("platform watch: read", "source", s.ID, "err", err)
			continue
		}
		read = append(read, s.Name)
		var before seen
		var v string
		first := db.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = ?`, "link_watch:"+s.ID).Scan(&v) != nil
		if !first {
			json.Unmarshal([]byte(v), &before)
		}
		now := seen{At: w.now().Format(time.RFC3339)}
		had := map[string]bool{}
		for _, h := range before.Lines {
			had[h] = true
		}
		var found []string
		if s.Feed {
			for _, e := range entries(raw) {
				if !linky.MatchString(e.Title + " " + e.Summary) {
					continue
				}
				id := hash(e.ID + e.Title)
				now.Lines = append(now.Lines, id)
				if !had[id] {
					found = append(found, fmt.Sprintf("New post: %s %s", e.Title, e.Link))
				}
			}
			// a feed only shows its latest entries: keep what we saw before too, up to 500
			now.Lines = keep(append(now.Lines, before.Lines...), 500)
		} else {
			text := plain(raw)
			for _, line := range sentences(text) {
				if !linky.MatchString(line) {
					continue
				}
				id := hash(line)
				now.Lines = append(now.Lines, id)
				if !had[id] {
					found = append(found, "New or changed: “"+clip(line, 240)+"”")
				}
			}
			now.Lines = keep(now.Lines, 2000)
			if s.Dates {
				now.Dates = dates(text)
				if !first {
					if add, gone := diff(before.Dates, now.Dates); len(add)+len(gone) > 0 {
						msg := "The dates it names changed."
						if len(add) > 0 {
							msg += " New: " + strings.Join(add, ", ") + "."
						}
						if len(gone) > 0 {
							msg += " Gone: " + strings.Join(gone, ", ") + "."
						}
						msg += " Update the shutdown status page (apps/landing/src/links-data.ts)."
						changes = append(changes, Change{s.Name, s.URL, msg})
					}
				}
			}
		}
		b, _ := json.Marshal(now)
		setState(ctx, db, "link_watch:"+s.ID, string(b))
		if first {
			continue // the first read is the baseline
		}
		// a page that rewrote itself would list every sentence: say so once instead
		if len(found) > 8 {
			changes = append(changes, Change{s.Name, s.URL, fmt.Sprintf("%d passages about links are new or changed, too many to list. Read the page.", len(found))})
			continue
		}
		for _, f := range found {
			changes = append(changes, Change{s.Name, s.URL, f})
		}
	}
	return changes, read, failed
}

func report(changes []Change, read, failed []string) (string, string) {
	var b strings.Builder
	subject := "Platform watch: nothing about links changed this week"
	if len(changes) > 0 {
		subject = fmt.Sprintf("Platform watch: %d change%s that may affect links", len(changes), map[bool]string{true: "", false: "s"}[len(changes) == 1])
		by := map[string][]Change{}
		var order []string
		for _, c := range changes {
			if by[c.Source] == nil {
				order = append(order, c.Source)
			}
			by[c.Source] = append(by[c.Source], c)
		}
		for _, src := range order {
			fmt.Fprintf(&b, "%s (%s)\n", src, by[src][0].URL)
			for _, c := range by[src] {
				fmt.Fprintf(&b, "• %s\n", c.What)
			}
			b.WriteString("\n")
		}
		b.WriteString("Check each one against the SDKs, the phone files and the docs. If Google's FAQ changed, update the shutdown status page.\n")
	}
	if len(read) > 0 {
		fmt.Fprintf(&b, "Read: %s.\n", strings.Join(read, ", "))
	}
	if len(failed) > 0 {
		fmt.Fprintf(&b, "Could not read: %s. Check them by hand this week.\n", strings.Join(failed, ", "))
		if len(changes) == 0 {
			subject = "Platform watch: some sources could not be read"
		}
	}
	return subject, b.String()
}

func setState(ctx context.Context, db *sql.DB, key, value string) {
	if _, err := db.ExecContext(ctx, `INSERT INTO instance_state (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		slog.Warn("platform watch: save", "key", key, "err", err)
	}
}

/* ── reading ── */

var watchClient = safehttp.Client(safehttp.Options{Timeout: 20 * time.Second, PublicOnly: true})

func getText(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ClearlookPlatformWatch/1.0 (+https://clearlook.dev)")
	resp, err := watchClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return string(b), err
}

type entry struct{ ID, Title, Summary, Link string }

// entries reads RSS items and Atom entries.
func entries(raw string) []entry {
	var doc struct {
		Items []struct {
			GUID  string `xml:"guid"`
			Title string `xml:"title"`
			Desc  string `xml:"description"`
			Link  string `xml:"link"`
		} `xml:"channel>item"`
		Entries []struct {
			ID      string `xml:"id"`
			Title   string `xml:"title"`
			Summary string `xml:"summary"`
			Content string `xml:"content"`
			Links   []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	d := xml.NewDecoder(strings.NewReader(raw))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	if d.Decode(&doc) != nil {
		return nil
	}
	var out []entry
	for _, it := range doc.Items {
		id := it.GUID
		if id == "" {
			id = it.Link
		}
		out = append(out, entry{id, strings.TrimSpace(it.Title), clip(plain(it.Desc), 2000), strings.TrimSpace(it.Link)})
	}
	for _, e := range doc.Entries {
		link := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		sum := e.Summary
		if sum == "" {
			sum = e.Content
		}
		out = append(out, entry{e.ID, strings.TrimSpace(e.Title), clip(plain(sum), 2000), link})
	}
	return out
}

var (
	dropBlocks = regexp.MustCompile(`(?is)<(script|style|noscript|svg|head|nav|footer)\b.*?</(script|style|noscript|svg|head|nav|footer)>`)
	tags       = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces     = regexp.MustCompile(`\s+`)
	ends       = regexp.MustCompile(`([.!?])\s+`)
)

// plain is the visible text of HTML, entities decoded, on one line.
func plain(html string) string {
	s := dropBlocks.ReplaceAllString(html, " ")
	s = tags.ReplaceAllString(s, " ")
	s = strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&rsquo;", "’", "&lsquo;", "‘", "&ldquo;", "“", "&rdquo;", "”").Replace(s)
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

func sentences(text string) []string {
	parts := strings.Split(ends.ReplaceAllString(text, "$1\n"), "\n")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); len(p) >= 20 {
			out = append(out, p)
		}
	}
	return out
}

var months = `(January|February|March|April|May|June|July|August|September|October|November|December)`
var dateRe = regexp.MustCompile(`(?i)\b` + months + `\s+\d{1,2}(?:st|nd|rd|th)?,?\s+\d{4}\b|\b\d{1,2}\s+` + months + `\s+\d{4}\b`)

// dates are the dates a page names, as written, without duplicates, sorted.
func dates(text string) []string {
	set := map[string]bool{}
	for _, m := range dateRe.FindAllString(text, -1) {
		set[spaces.ReplaceAllString(m, " ")] = true
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func diff(before, after []string) (add, gone []string) {
	b, a := map[string]bool{}, map[string]bool{}
	for _, x := range before {
		b[x] = true
	}
	for _, x := range after {
		a[x] = true
		if !b[x] {
			add = append(add, x)
		}
	}
	for _, x := range before {
		if !a[x] {
			gone = append(gone, x)
		}
	}
	return
}

func keep(list []string, max int) []string {
	set := map[string]bool{}
	out := list[:0:0]
	for _, x := range list {
		if !set[x] {
			set[x] = true
			out = append(out, x)
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func hash(s string) string {
	h := sha256.Sum256([]byte(strings.ToLower(s)))
	return hex.EncodeToString(h[:8])
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
