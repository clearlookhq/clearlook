package links

/* ─────────────────────────────────────────────────────────
 * AUTO PREVIEWS (Deep Links PRD A4, DL-37)
 *
 * The social preview (title, text, picture) is drafted from the destination page itself: its
 * Open Graph and X tags, its <title>, description, first heading, first paragraph and first
 * large picture, plus its theme colour. Every field is copied from the page, never written, and
 * each says which tag it came from; onPage() proves it before the draft goes out. The owner
 * approves by saving it on the link (nothing is applied here).
 *
 *   POST /api/projects/{id}/links/preview-draft   editor   {url}
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

// PreviewDraft is a preview copied from a page.
type PreviewDraft struct {
	URL         string            `json:"url"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Image       string            `json:"image"`
	Color       string            `json:"color,omitempty"` // the page's theme-color, #rrggbb
	SiteName    string            `json:"site_name,omitempty"`
	From        map[string]string `json:"from"` // field → the tag it was copied from
}

type webPage struct {
	url    *url.URL
	meta   map[string]string // lower-case property or name → content (first wins)
	title  string
	h1     string
	para   string
	images []string // absolute, in page order
	text   string   // every word on the page and in its tags, for onPage
}

var (
	metaTagRe = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	attrRe2   = regexp.MustCompile(`(?is)([a-z][a-z0-9:_-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	titleTag  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	h1Tag     = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
	pTag      = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	imgTag    = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	scriptTag = regexp.MustCompile(`(?is)<(script|style|noscript|svg|template)\b.*?</(script|style|noscript|svg|template)>`)
	anyTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces    = regexp.MustCompile(`\s+`)
	hexColor  = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
)

func attrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRe2.FindAllStringSubmatch(tag, -1) {
		k := strings.ToLower(m[1])
		if _, ok := out[k]; !ok {
			out[k] = html.UnescapeString(m[2] + m[3] + m[4])
		}
	}
	return out
}

func plain(s string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(anyTag.ReplaceAllString(s, " ")), " "))
}

// parsePage reads what a preview may use from a page's HTML
func parsePage(u *url.URL, body string) *webPage {
	p := &webPage{url: u, meta: map[string]string{}}
	body = scriptTag.ReplaceAllString(body, " ")
	var extra []string
	for _, t := range metaTagRe.FindAllString(body, -1) {
		a := attrs(t)
		k := a["property"]
		if k == "" {
			k = a["name"]
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v := strings.TrimSpace(a["content"])
		if k == "" || v == "" {
			continue
		}
		if _, ok := p.meta[k]; !ok {
			p.meta[k] = v
		}
		extra = append(extra, v)
	}
	if m := titleTag.FindStringSubmatch(body); m != nil {
		p.title = plain(m[1])
	}
	if m := h1Tag.FindStringSubmatch(body); m != nil {
		p.h1 = plain(m[1])
	}
	for _, m := range pTag.FindAllStringSubmatch(body, 30) {
		if t := plain(m[1]); len(t) >= 40 {
			p.para = t
			break
		}
	}
	for _, t := range imgTag.FindAllString(body, 60) {
		a := attrs(t)
		src := a["src"]
		if src == "" || strings.HasPrefix(src, "data:") {
			continue
		}
		// a tracking pixel or an icon is not a preview
		if w := a["width"]; w != "" && len(w) <= 2 {
			continue
		}
		if abs := absURL(u, src); abs != "" {
			p.images = append(p.images, abs)
		}
	}
	for _, k := range []string{"og:image", "og:image:url", "og:image:secure_url", "twitter:image", "twitter:image:src"} {
		if v := p.meta[k]; v != "" {
			if abs := absURL(u, v); abs != "" {
				p.meta[k] = abs
			}
		}
	}
	p.text = norm(plain(body) + " " + strings.Join(extra, " ") + " " + p.title)
	return p
}

func absURL(base *url.URL, ref string) string {
	r, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	a := base.ResolveReference(r)
	if a.Scheme != "https" && a.Scheme != "http" {
		return ""
	}
	return a.String()
}

func norm(s string) string {
	return strings.ToLower(strings.TrimSpace(spaces.ReplaceAllString(s, " ")))
}

// clipWords cuts at a word, so the result is still words from the page
func clipWords(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexAny(cut, " ,;:"); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}

// onPage: every word of the draft was found on the page (A4: no claim the page doesn't make)
func (p *webPage) onPage(d PreviewDraft) error {
	for f, v := range map[string]string{"title": d.Title, "description": d.Description} {
		if v = strings.TrimSuffix(v, "…"); v != "" && !strings.Contains(p.text, norm(v)) {
			return errors.New("the preview " + f + " isn't on the page")
		}
	}
	if d.Image != "" {
		ok := false
		for _, k := range []string{"og:image", "og:image:url", "og:image:secure_url", "twitter:image", "twitter:image:src"} {
			ok = ok || p.meta[k] == d.Image
		}
		for _, im := range p.images {
			ok = ok || im == d.Image
		}
		if !ok {
			return errors.New("the preview picture isn't on the page")
		}
	}
	return nil
}

// draft copies the preview from the page, saying where each part came from
func (p *webPage) draft() PreviewDraft {
	d := PreviewDraft{URL: p.url.String(), From: map[string]string{}}
	pick := func(field string, n int, opts ...[2]string) string {
		for _, o := range opts {
			if v := strings.TrimSpace(o[1]); v != "" {
				d.From[field] = o[0]
				return clipWords(v, n)
			}
		}
		return ""
	}
	d.Title = pick("title", 120, [2]string{"og:title", p.meta["og:title"]}, [2]string{"twitter:title", p.meta["twitter:title"]}, [2]string{"<title>", p.title}, [2]string{"<h1>", p.h1})
	d.Description = pick("description", 300, [2]string{"og:description", p.meta["og:description"]}, [2]string{"description", p.meta["description"]}, [2]string{"twitter:description", p.meta["twitter:description"]}, [2]string{"first paragraph", p.para})
	first := ""
	if len(p.images) > 0 {
		first = p.images[0]
	}
	d.Image = pick("image", 2000, [2]string{"og:image", p.meta["og:image"]}, [2]string{"og:image", p.meta["og:image:secure_url"]}, [2]string{"og:image", p.meta["og:image:url"]}, [2]string{"twitter:image", p.meta["twitter:image"]}, [2]string{"twitter:image", p.meta["twitter:image:src"]}, [2]string{"first picture", first})
	if c := p.meta["theme-color"]; hexColor.MatchString(c) {
		d.Color = strings.ToLower(c)
		d.From["color"] = "theme-color"
	}
	d.SiteName = clip(p.meta["og:site_name"], 80)
	return d
}

/* ── fetching ── */

var errNoPage = errors.New("no page")

func (a *API) previewClient() *http.Client {
	if a.PreviewClient != nil {
		return a.PreviewClient
	}
	return safehttp.Client(safehttp.Options{Timeout: 8 * time.Second, MaxRedirects: 5, PublicOnly: true})
}

// readPage fetches a public page the way a preview bot does (1 MB at most, HTML only)
func (a *API) readPage(ctx context.Context, raw string) (*webPage, string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, "Give the full web address of the page, starting with https://."
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ClearlookPreview/1.0; +https://clearlook.dev/docs/deep-links)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	res, err := a.previewClient().Do(req)
	if err != nil {
		if safehttp.Blocked(err) {
			return nil, "That address isn't a public page."
		}
		return nil, "Couldn't reach " + u.Host + ". Check the address, or write the preview yourself."
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, u.Host + " answered " + http.StatusText(res.StatusCode) + " for that page, so there's nothing to copy. Write the preview yourself."
	}
	if ct, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); ct != "" && ct != "text/html" && ct != "application/xhtml+xml" {
		return nil, "That address is not a web page (" + ct + "). Write the preview yourself."
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return parsePage(res.Request.URL, string(b)), ""
}

// DraftPreview copies a preview from the page at raw (used by the MCP tool too)
func (a *API) DraftPreview(ctx context.Context, raw string) (*PreviewDraft, string) {
	p, msg := a.readPage(ctx, raw)
	if p == nil {
		return nil, msg
	}
	d := p.draft()
	if d.Title == "" && d.Description == "" && d.Image == "" {
		return nil, "The page has no title, text or picture to copy. Write the preview yourself."
	}
	if err := p.onPage(d); err != nil {
		return nil, "Couldn't draft a preview that only uses the page: " + err.Error() + "."
	}
	return &d, ""
}

func (a *API) previewDraftHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in); err != nil || strings.TrimSpace(in.URL) == "" {
		send(w, 400, problem("invalid_body", "Send {url}: the page the link opens.", "url"))
		return
	}
	d, msg := a.DraftPreview(r.Context(), in.URL)
	if d == nil {
		send(w, 422, problem("no_preview", msg, "url"))
		return
	}
	send(w, 200, d)
}
