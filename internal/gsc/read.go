package gsc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

/* What Diagnosis reads from Search Console, on the same read-only connection as the Search page. */

// Connection is a project's link to Search Console
type Connection struct {
	Connected bool
	Site      string // the property; "" until one is picked
	Since     time.Time
}

// ErrReconnect: Google no longer accepts the connection (access removed, or it ran out)
var ErrReconnect = errors.New("Search Console needs to be connected again.")

func (a *API) Connection(ctx context.Context, project int64) Connection {
	var c Connection
	var at string
	if a.DB.QueryRowContext(ctx, `SELECT site_url, created_at FROM gsc_connections WHERE project_id = ?`, project).Scan(&c.Site, &at) != nil {
		return c
	}
	c.Connected = true
	c.Since, _ = time.Parse(time.RFC3339, at)
	return c
}

// Covers says whether a property holds a site's pages
func Covers(property, host string) bool {
	host = strings.ToLower(host)
	if d, ok := strings.CutPrefix(property, "sc-domain:"); ok {
		d = strings.ToLower(d)
		return host == d || strings.HasSuffix(host, "."+d)
	}
	u, err := url.Parse(property)
	return err == nil && strings.EqualFold(u.Hostname(), host)
}

// ask sends one question about the property. scope "generativeAi" is Google's AI answers only
// (available from 18 May 2026, with no position).
func (a *API) ask(ctx context.Context, project int64, from, to time.Time, dims []string, limit int, scope, host string) ([]gRow, error) {
	c, site, err := a.authed(ctx, project)
	if err != nil {
		return nil, err
	}
	if site == "" {
		return nil, errors.New("no property picked")
	}
	body := map[string]any{"startDate": from.Format("2006-01-02"), "endDate": to.Format("2006-01-02"), "rowLimit": limit, "dataState": "final"}
	if len(dims) > 0 {
		body["dimensions"] = dims
	}
	if scope != "" {
		body["scope"] = scope
	}
	// a Domain property holds every subdomain: keep to this site's own
	if strings.HasPrefix(site, "sc-domain:") && host != "" {
		body["dimensionFilterGroups"] = []any{map[string]any{"filters": []any{map[string]any{"dimension": "page", "operator": "includingRegex", "expression": `^https?://(www\.)?` + strings.ReplaceAll(strings.TrimPrefix(host, "www."), ".", `\.`) + `/`}}}}
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", a.api()+"/sites/"+url.PathEscape(site)+"/searchAnalytics/query", strings.NewReader(string(b)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Rows []gRow `json:"rows"`
	}
	err = do(c, req, &out)
	return out.Rows, err
}

func do(c *http.Client, req *http.Request, out any) error {
	res, err := c.Do(req)
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) {
			return ErrReconnect
		}
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		// a used-up allowance is a 403 too, and that mends itself
		b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<10))
		if l := strings.ToLower(string(b)); strings.Contains(l, "quota") || strings.Contains(l, "ratelimit") {
			return fmt.Errorf("search console: allowance used up")
		}
		return ErrReconnect
	case res.StatusCode != 200:
		return fmt.Errorf("search console: %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out)
}

// Numbers are a site's figures on Google for some days
type Numbers struct {
	Total Row            `json:"total"`
	AI    Row            `json:"ai"` // Google's AI answers, part of the total
	Pages map[string]Row `json:"pages"`
}

// Read asks for totals, the part from Google's AI answers, and up to 500 pages by path
func (a *API) Read(ctx context.Context, project int64, host string, from, to time.Time) (Numbers, error) {
	n := Numbers{Pages: map[string]Row{}}
	t, err := a.ask(ctx, project, from, to, nil, 1, "", host)
	if err != nil {
		return n, err
	}
	if len(t) > 0 {
		n.Total = rows(t)[0]
	}
	// some properties have no AI figures yet: the rest still stands
	if ai, err := a.ask(ctx, project, from, to, nil, 1, "generativeAi", host); err == nil && len(ai) > 0 {
		n.AI = rows(ai)[0]
	}
	pages, err := a.ask(ctx, project, from, to, []string{"page"}, 500, "", host)
	if err != nil {
		return n, err
	}
	for _, r := range rows(pages) {
		u, err := url.Parse(r.Key)
		if err != nil {
			continue
		}
		p := strings.TrimRight(u.Path, "/")
		if p == "" {
			p = "/"
		}
		was := n.Pages[p]
		if all := was.Impressions + r.Impressions; all > 0 { // http/https or slash twins are one page
			r.Position = (was.Position*was.Impressions + r.Position*r.Impressions) / all
			r.Clicks, r.Impressions = r.Clicks+was.Clicks, all
			r.CTR = r.Clicks / all * 100
		}
		r.Key = p
		n.Pages[p] = r
	}
	return n, nil
}

// DayRow is one day on Google
type DayRow struct {
	Day                           string
	Clicks, Impressions, Position float64
}

// Days is every day Google has settled on between two dates, oldest first (it keeps 16 months)
func (a *API) Days(ctx context.Context, project int64, host string, from, to time.Time) ([]DayRow, error) {
	in, err := a.ask(ctx, project, from, to, []string{"date"}, 600, "", host)
	if err != nil {
		return nil, err
	}
	out := make([]DayRow, 0, len(in))
	for _, r := range in {
		if len(r.Keys) > 0 {
			out = append(out, DayRow{r.Keys[0], r.Clicks, r.Impressions, r.Position})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out, nil
}

// Split is the figures for some days by query, device or country, most clicks first
func (a *API) Split(ctx context.Context, project int64, host, dim string, from, to time.Time) ([]Row, error) {
	in, err := a.ask(ctx, project, from, to, []string{dim}, 250, "", host)
	if err != nil {
		return nil, err
	}
	return rows(in), nil
}

// Inspection is what Google knows about one page
type Inspection struct {
	Verdict         string   `json:"verdict"`
	CoverageState   string   `json:"coverageState"`
	RobotsTxtState  string   `json:"robotsTxtState"`
	IndexingState   string   `json:"indexingState"`
	LastCrawlTime   string   `json:"lastCrawlTime"`
	PageFetchState  string   `json:"pageFetchState"`
	GoogleCanonical string   `json:"googleCanonical"`
	UserCanonical   string   `json:"userCanonical"`
	Sitemap         []string `json:"sitemap"`
}

// Inspect asks Google about one page (2,000 a day a site; callers keep far under it)
func (a *API) Inspect(ctx context.Context, project int64, page string) (Inspection, error) {
	c, site, err := a.authed(ctx, project)
	if err != nil {
		return Inspection{}, err
	}
	b, _ := json.Marshal(map[string]string{"inspectionUrl": page, "siteUrl": site})
	base := "https://searchconsole.googleapis.com"
	if a.APIBase != "" {
		base = a.APIBase
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/v1/urlInspection/index:inspect", strings.NewReader(string(b)))
	if err != nil {
		return Inspection{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		InspectionResult struct {
			IndexStatusResult Inspection `json:"indexStatusResult"`
		} `json:"inspectionResult"`
	}
	err = do(c, req, &out)
	return out.InspectionResult.IndexStatusResult, err
}

// Sitemaps: how many the property has and when Google last read one
func (a *API) Sitemaps(ctx context.Context, project int64) (n int, read time.Time, err error) {
	c, site, err := a.authed(ctx, project)
	if err != nil {
		return 0, read, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", a.api()+"/sites/"+url.PathEscape(site)+"/sitemaps", nil)
	if err != nil {
		return 0, read, err
	}
	var out struct {
		Sitemap []struct {
			LastDownloaded string `json:"lastDownloaded"`
		} `json:"sitemap"`
	}
	if err := do(c, req, &out); err != nil {
		return 0, read, err
	}
	for _, s := range out.Sitemap {
		if t, err := time.Parse(time.RFC3339, s.LastDownloaded); err == nil && t.After(read) {
			read = t
		}
	}
	return len(out.Sitemap), read, nil
}
