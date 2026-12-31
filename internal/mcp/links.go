package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* Deep links (Deep Links PRD DL-14, DL-15): a coding agent tests an app's link setup, makes deep
 * links, reads what they did, explains where one goes and takes everything out. Each tool runs the
 * app's own route, so the same checks and the same exact errors hold (P7). */

type linkApp struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Domain         string `json:"domain"`
	AndroidPackage string `json:"android_package"`
	IOSBundleID    string `json:"ios_bundle_id"`
}

// linkAppOf finds an app by id or name; with none named, the project's only app
func (s *Service) linkAppOf(ctx context.Context, p ProjectRef, name string) (linkApp, error) {
	var out struct {
		Apps []linkApp `json:"apps"`
	}
	if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-apps", p.id), nil, &out); err != nil {
		return linkApp{}, err
	}
	if len(out.Apps) == 0 {
		return linkApp{}, fail("no_app", p.Name+" has no app for links yet.", "Call setup_deep_links with the app's IDs, or add it in the dashboard under Links › App links, then try again.")
	}
	name = strings.TrimSpace(name)
	var names []string
	for _, a := range out.Apps {
		if name != "" && (a.ID == name || strings.EqualFold(a.Name, name) || a.AndroidPackage == name || a.IOSBundleID == name) {
			return a, nil
		}
		names = append(names, fmt.Sprintf("%s (%s)", a.Name, a.ID))
	}
	if name == "" && len(out.Apps) == 1 {
		return out.Apps[0], nil
	}
	if name == "" {
		return linkApp{}, fail("app_needed", p.Name+" has more than one app.", "Pass app: one of "+strings.Join(names, ", ")+".")
	}
	return linkApp{}, fail("no_app", "No app called "+q(name)+" in "+p.Name+".", "Pass app: one of "+strings.Join(names, ", ")+".")
}

// linkIDOf takes a link id, its short address or its short name
func (s *Service) linkIDOf(ctx context.Context, p ProjectRef, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "lnk_") {
		return ref, nil
	}
	if ref == "" {
		return "", fail("link_needed", "Say which link.", "Pass link: its id (lnk_…), its short address or its short name.")
	}
	slug := ref
	if u, err := url.Parse(ref); err == nil && u.Host != "" {
		slug = strings.TrimPrefix(u.Path, "/")
		slug = strings.TrimPrefix(slug, "l/")
	}
	var out struct {
		Links []struct {
			ID       string `json:"id"`
			Slug     string `json:"slug"`
			ShortURL string `json:"short_url"`
		} `json:"links"`
	}
	if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/links?q=%s", p.id, url.QueryEscape(slug)), nil, &out); err != nil {
		return "", err
	}
	for _, l := range out.Links {
		if l.ShortURL == ref || l.Slug == slug {
			return l.ID, nil
		}
	}
	return "", fail("no_link", "No link "+q(ref)+" in "+p.Name+".", "Check the address, or list links in the dashboard under Links.")
}

func (s *Service) deepLinks(srv *sdk.Server, c *caller) {
	type setupIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		App     string `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
	}
	add(s, srv, c, "links:read", "test_link_setup", "Test my link setup",
		"Checks that the app's deep links will open the app: fetches assetlinks.json and apple-app-site-association the way phones do, compares Google's and Apple's own copies, the HTTPS certificate and the signing keys real installs report. Each failed check comes with the exact fix; also gives the adb and Xcode lines to recheck a test phone, and the live test result when one was started.",
		func(ctx context.Context, in setupIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return nil, Out{}, err
			}
			var res struct {
				Checks []struct {
					ID     string `json:"id"`
					Title  string `json:"title"`
					State  string `json:"state"`
					Detail string `json:"detail"`
				} `json:"checks"`
				Commands []map[string]string `json:"commands"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-apps/%s/test", p.id, url.PathEscape(app.ID)), nil, &res); err != nil {
				return nil, Out{}, err
			}
			var live map[string]any
			s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-apps/%s/live-test", p.id, url.PathEscape(app.ID)), nil, &live) // none yet is fine
			var b strings.Builder
			fails := 0
			fmt.Fprintf(&b, "%s on %s:\n", clean(app.Name), app.Domain)
			for _, ch := range res.Checks {
				mark := map[string]string{"ok": "OK", "fail": "FIX", "wait": "WAIT", "tip": "TIP"}[ch.State]
				fmt.Fprintf(&b, "- [%s] %s", mark, clean(ch.Title))
				if ch.Detail != "" {
					fmt.Fprintf(&b, ": %s", clean(ch.Detail))
				}
				b.WriteString("\n")
				if ch.State == "fail" {
					fails++
				}
			}
			if len(res.Commands) > 0 {
				b.WriteString("\nOn a test phone:\n")
				for _, cm := range res.Commands {
					fmt.Fprintf(&b, "- %s: %s\n", cm["what"], cm["run"])
				}
			}
			if live != nil {
				fmt.Fprintf(&b, "\nLive test (%v): %v\n", live["short_url"], live["summary"])
				// DL-25: each app and browser it was tapped from, and how often the app opened
				if rows, _ := live["matrix"].([]any); len(rows) > 0 {
					b.WriteString("Tapped from:\n")
					for _, r := range rows {
						m, _ := r.(map[string]any)
						plat := map[any]string{"ios": "iPhone", "android": "Android"}[m["platform"]]
						fmt.Fprintf(&b, "- %v on %s: %v of %v opened the app (%v%%)\n", m["name"], plat, m["opened"], m["taps"], m["rate"])
					}
				}
			} else {
				b.WriteString("\nNo live test yet. Start one in the dashboard under Links › App links › Test my setup, then tap the link on each phone.\n")
			}
			if fails == 0 {
				b.WriteString("\nNothing to fix on the server side.")
			}
			return text(b.String()), Out{Project: &p, Result: map[string]any{"app": app, "checks": res.Checks, "commands": res.Commands, "live": live, "failures": fails}}, nil
		})

	type linkRefIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Link    string `json:"link" jsonschema:"The link's id (lnk_…), its short address or its short name."`
		Days    int    `json:"days,omitempty" jsonschema:"For stats: the last N days, 1 to 365 (default 30)."`
	}
	type healthIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Link    string `json:"link,omitempty" jsonschema:"A link's id (lnk_…), short address or short name: checks that link and its app. Empty checks the app."`
		App     string `json:"app,omitempty" jsonschema:"Without link: the app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
	}
	add(s, srv, c, "links:read", "check_link_health", "Check link health",
		"Runs the daily link health check now: the link's destination and fallback pages, and its app's apple-app-site-association, assetlinks.json, Google Play page and App Store page. Each failed check names the fix. Clearlook runs this every day on its own and alerts the project's Places when something breaks; this tool answers straight away.",
		func(ctx context.Context, in healthIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			type check struct {
				ID     string `json:"id"`
				Title  string `json:"title"`
				State  string `json:"state"`
				Detail string `json:"detail"`
			}
			type answer struct {
				Name      string  `json:"name"`
				State     string  `json:"state"`
				CheckedAt string  `json:"checked_at"`
				Checks    []check `json:"checks"`
			}
			var res struct {
				answer
				App *answer `json:"app"`
			}
			if strings.TrimSpace(in.Link) != "" {
				id, err := s.linkIDOf(ctx, p, in.Link)
				if err != nil {
					return nil, Out{}, err
				}
				if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/links/%s/health", p.id, url.PathEscape(id)), nil, &res); err != nil {
					return nil, Out{}, err
				}
				res.Name = in.Link
			} else {
				app, err := s.linkAppOf(ctx, p, in.App)
				if err != nil {
					return nil, Out{}, err
				}
				if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-apps/%s/health", p.id, url.PathEscape(app.ID)), nil, &res.answer); err != nil {
					return nil, Out{}, err
				}
				res.Name = app.Name
			}
			var b strings.Builder
			fails := 0
			write := func(a answer) {
				fmt.Fprintf(&b, "%s:\n", clean(a.Name))
				for _, ch := range a.Checks {
					mark := map[string]string{"ok": "OK", "fail": "FIX", "wait": "COULDN'T TELL"}[ch.State]
					fmt.Fprintf(&b, "- [%s] %s", mark, clean(ch.Title))
					if ch.Detail != "" {
						fmt.Fprintf(&b, ": %s", clean(ch.Detail))
					}
					b.WriteString("\n")
					if ch.State == "fail" {
						fails++
					}
				}
			}
			write(res.answer)
			if res.App != nil {
				write(*res.App)
			}
			if fails == 0 {
				b.WriteString("Everything a tap depends on is working.")
			}
			return text(b.String()), Out{Project: &p, Result: res}, nil
		})

	type waIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Link    string `json:"link" jsonschema:"The link's id (lnk_…), its short address or its short name."`
		Message string `json:"message,omitempty" jsonschema:"The words to send with the link; {link} places the link inside them. Empty uses the link's preview title."`
		To      string `json:"to,omitempty" jsonschema:"A WhatsApp number with its country code for one chat; empty lets the person pick the chat."`
	}
	add(s, srv, c, "links:read", "share_on_whatsapp", "Share a link on WhatsApp",
		"A WhatsApp message for a link: the text and a wa.me address that opens WhatsApp with it ready to send. The link inside is marked so taps from WhatsApp are counted on their own; it still opens the app on the right screen for people who have it.",
		func(ctx context.Context, in waIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			id, err := s.linkIDOf(ctx, p, in.Link)
			if err != nil {
				return nil, Out{}, err
			}
			q := url.Values{"text": {in.Message}}
			if in.To != "" {
				q.Set("to", in.To)
			}
			var res struct {
				Link        string `json:"link"`
				Text        string `json:"text"`
				WhatsAppURL string `json:"whatsapp_url"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/links/%s/share?%s", p.id, url.PathEscape(id), q.Encode()), nil, &res); err != nil {
				return nil, Out{}, err
			}
			return text(fmt.Sprintf("Message:\n%s\n\nOpen to send: %s", clean(res.Text), res.WhatsAppURL)), Out{Project: &p, Result: res}, nil
		})

	add(s, srv, c, "links:read", "get_link_stats", "Link stats",
		"What one link did: clicks, store redirects, installs, first opens and re-opens, in total and per platform (android, ios, other). Link-preview bots are counted apart as previews, never as clicks.",
		func(ctx context.Context, in linkRefIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			id, err := s.linkIDOf(ctx, p, in.Link)
			if err != nil {
				return nil, Out{}, err
			}
			days := in.Days
			if days <= 0 || days > 365 {
				days = 30
			}
			var st struct {
				Totals    map[string]int64            `json:"totals"`
				Platforms map[string]map[string]int64 `json:"platforms"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/v1/links/%s/stats?project=%d&days=%d", url.PathEscape(id), p.id, days), nil, &st); err != nil {
				return nil, Out{}, err
			}
			cols := []string{"clicks", "store_redirects", "installs", "first_opens", "reopens", "previews"}
			rows := [][]string{}
			row := func(name string, m map[string]int64) {
				r := []string{name}
				for _, k := range cols {
					r = append(r, fmt.Sprint(m[k]))
				}
				rows = append(rows, r)
			}
			row("total", st.Totals)
			for _, pl := range []string{"android", "ios", "other"} {
				if m, ok := st.Platforms[pl]; ok {
					row(pl, m)
				}
			}
			return text(fmt.Sprintf("Link %s, last %d days:\n%s", id, days, toCSV(append([]string{"platform"}, cols...), rows))),
				Out{Project: &p, Result: st}, nil
		})

	type doctorIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Link    string `json:"link" jsonschema:"The link that went wrong: its whole short address, like https://go.yourapp.com/abc."`
		Said    string `json:"said" jsonschema:"What happened, in the person's words: the phone, the app it was tapped in, and what opened. Like: opened the website in Instagram on iPhone."`
	}
	add(s, srv, c, "links:read", "diagnose_link", "Link doctor",
		"Says why a link didn't do what someone expected, with receipts. It reads the phone, the app it was tapped in and what went wrong from their words, replays the tap through the real resolve path (nothing is recorded), checks the domain's files and Apple's and Google's copies, the app's setup and screens, and that kind of phone's taps over the last week, then gives the cause and the fix. Use it for any 'the link opened the website / the store / the wrong screen' question.",
		func(ctx context.Context, in doctorIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			type find struct {
				ID       string `json:"id"`
				Cause    string `json:"cause"`
				Fix      string `json:"fix"`
				Sure     bool   `json:"sure"`
				Expected bool   `json:"expected"`
				Receipts []int  `json:"receipts"`
			}
			var d struct {
				Read struct {
					Summary string `json:"summary"`
				} `json:"read"`
				Answer   find   `json:"answer"`
				Also     []find `json:"also"`
				Receipts []struct {
					Kind  string `json:"kind"`
					Title string `json:"title"`
					Saw   string `json:"saw"`
					OK    bool   `json:"ok"`
				} `json:"receipts"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/links/doctor", p.id), map[string]any{"link": in.Link, "said": in.Said}, &d); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Read as: %s\n\n", d.Read.Summary)
			say := func(f find, lead string) {
				how := "Likely"
				if f.Sure {
					how = "Found"
				}
				if f.Expected {
					how += " (working as designed)"
				}
				fmt.Fprintf(&b, "%s%s: %s\nFix: %s\nReceipts:", lead, how, clean(f.Cause), clean(f.Fix))
				for _, i := range f.Receipts {
					if i >= 0 && i < len(d.Receipts) {
						r := d.Receipts[i]
						fmt.Fprintf(&b, "\n  - %s: %s", clean(r.Title), clean(trunc(r.Saw, 240)))
					}
				}
				b.WriteString("\n")
			}
			say(d.Answer, "")
			for i, f := range d.Also {
				if i == 3 {
					break
				}
				say(f, "\nAlso. ")
			}
			return text(b.String()), Out{Project: &p, Result: d}, nil
		})

	add(s, srv, c, "links:read", "explain_link", "Explain a link",
		"Where a link sends each kind of visitor (Android or iPhone with and without the app, iPad, in-app browsers like Instagram, a computer, link previews), as the ?d=1 page shows it, plus anything that stops it working (paused, stopped by the safety check, app removed).",
		func(ctx context.Context, in linkRefIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			id, err := s.linkIDOf(ctx, p, in.Link)
			if err != nil {
				return nil, Out{}, err
			}
			var ex struct {
				ShortURL string `json:"short_url"`
				Routes   []struct {
					Who  string `json:"who"`
					What string `json:"what"`
					To   string `json:"to"`
				} `json:"routes"`
				Warnings []string `json:"warnings"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/v1/links/%s/explain?project=%d", url.PathEscape(id), p.id), nil, &ex); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%s\n", ex.ShortURL)
			for _, w := range ex.Warnings {
				fmt.Fprintf(&b, "Warning: %s\n", clean(w))
			}
			for _, r := range ex.Routes {
				fmt.Fprintf(&b, "- %s: %s", r.Who, clean(r.What))
				if r.To != "" {
					fmt.Fprintf(&b, " (%s)", clean(trunc(r.To, 200)))
				}
				b.WriteString("\n")
			}
			return text(b.String()), Out{Project: &p, Result: ex}, nil
		})

	add(s, srv, c, "links:read", "export_links", "Export links",
		"Everything a project's links need, in Clearlook's documented export format (clearlook-links-export, version 1): domains, apps, allowed destinations and every link with its settings. POST the same JSON to /api/v1/links/import on any Clearlook to bring them back one for one. The download also comes as ?format=csv (Google's 29 Firebase columns, then Clearlook's) or ?format=jsonl.",
		func(ctx context.Context, in projectIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var doc struct {
				Format  string           `json:"format"`
				Version int              `json:"version"`
				Domains []map[string]any `json:"domains"`
				Apps    []map[string]any `json:"apps"`
				Allowed []map[string]any `json:"allowed_destinations"`
				Links   []map[string]any `json:"links"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/v1/links/export?project=%d", p.id), nil, &doc); err != nil {
				return nil, Out{}, err
			}
			rows := [][]string{}
			for i, l := range doc.Links {
				if i == 200 {
					break
				}
				rows = append(rows, []string{fmt.Sprint(l["short_url"]), clean(trunc(fmt.Sprint(l["destination"]), 160)), fmt.Sprint(l["status"])})
			}
			more := ""
			if len(doc.Links) > 200 {
				more = fmt.Sprintf("\n(%d more in the structured result)", len(doc.Links)-200)
			}
			return text(fmt.Sprintf("%d links, %d apps, %d domains. The whole file is in the structured result; the download is GET %s/api/v1/links/export?project=%d.\n%s%s",
					len(doc.Links), len(doc.Apps), len(doc.Domains), strings.TrimSuffix(s.BaseURL, "/"), p.id, toCSV([]string{"short_url", "destination", "status"}, rows), more)),
				Out{Project: &p, Result: doc}, nil
		})

	type deepIn struct {
		Project         string `json:"project" jsonschema:"The project's slug, name or id."`
		App             string `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
		Request         string `json:"request,omitempty" jsonschema:"The link in the user's plain words, like: invite link for Black Friday to the sale screen, with a QR and a WhatsApp message. Clearlook reads the screen from the app's route map, the campaign, channel, name, QR and WhatsApp message; deep_link and the other fields override it."`
		DeepLink        string `json:"deep_link,omitempty" jsonschema:"The web address of the screen to open, like https://yourapp.com/product/42. The app gets this address. Not needed with request."`
		Message         string `json:"whatsapp_message,omitempty" jsonschema:"Text for a WhatsApp message with the link; the answer then has a wa.me address that opens it."`
		Slug            string `json:"slug,omitempty" jsonschema:"A short name, like spring-sale; empty picks 12 random characters so nobody can guess it."`
		AndroidMin      string `json:"android_min_version,omitempty" jsonschema:"Older Android apps (versionCode) are sent to update first."`
		IOSMin          string `json:"ios_min_version,omitempty" jsonschema:"Older iOS apps are sent to update first."`
		DesktopFallback string `json:"desktop_fallback,omitempty" jsonschema:"A page for computers to go to instead of the QR page."`
		DesktopWeb      bool   `json:"desktop_web,omitempty" jsonschema:"true sends computers straight to the website (desktop_fallback, else deep_link) instead of a page with a QR code to scan on a phone."`
		Title           string `json:"social_title,omitempty" jsonschema:"The title link previews show (WhatsApp, Slack, X). Use only words from the page."`
		Description     string `json:"social_description,omitempty"`
		Image           string `json:"social_image,omitempty" jsonschema:"A full https address of the preview picture."`
		UTMSource       string `json:"utm_source,omitempty"`
		UTMMedium       string `json:"utm_medium,omitempty"`
		UTMCampaign     string `json:"utm_campaign,omitempty"`
		confirmIn
	}
	addWrite(s, srv, c, "create_deep_link", "Create a deep link", "Makes a link that opens the app at a screen, the store when it isn't installed (Android then opens the screen on first launch) and a web page or QR code on computers, after the user confirms it. Gives back the short link, its QR code and its ?d=1 page. Public once shared.", false,
		func(ctx context.Context, in deepIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			var dr struct {
				Ready       bool              `json:"ready"`
				Question    string            `json:"question"`
				Choices     []string          `json:"choices"`
				AppID       string            `json:"app_id"`
				Destination string            `json:"destination"`
				Title       string            `json:"title"`
				Campaign    string            `json:"campaign"`
				Slug        string            `json:"slug"`
				Tags        []string          `json:"tags"`
				QR          bool              `json:"qr"`
				WhatsApp    bool              `json:"whatsapp"`
				ShareText   string            `json:"share_text"`
				To          string            `json:"to"`
				UTM         map[string]string `json:"utm"`
				Reading     []struct{ What, Value string }
			}
			if strings.TrimSpace(in.Request) != "" && in.DeepLink == "" {
				appID := ""
				if in.App != "" {
					if a, err := s.linkAppOf(ctx, p, in.App); err == nil {
						appID = a.ID
					}
				}
				if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/links/compose", p.id), map[string]any{"text": in.Request, "app_id": appID}, &dr); err != nil {
					return plan{}, err
				}
				if !dr.Ready {
					msg := dr.Question
					if len(dr.Choices) > 0 {
						msg += " The app's screens: " + strings.Join(dr.Choices, ", ") + "."
					}
					return plan{}, fail("need_more", msg, "Ask the user, then call again with their answer added to request, or with deep_link.")
				}
				if dr.AppID == "" {
					return plan{}, fail("not_an_app_link", "That reads as a link to "+dr.Destination+", not a screen in an app.", "Use create_link for a plain short link, or name the app's screen.")
				}
				in.DeepLink, in.App = dr.Destination, dr.AppID
				in.Slug = orStr(in.Slug, dr.Slug)
				if dr.UTM != nil {
					in.UTMSource, in.UTMMedium, in.UTMCampaign = orStr(in.UTMSource, dr.UTM["source"]), orStr(in.UTMMedium, dr.UTM["medium"]), orStr(in.UTMCampaign, dr.UTM["campaign"])
				}
				if dr.WhatsApp {
					in.Message = orStr(in.Message, dr.ShareText)
				}
			}
			u, err := url.Parse(strings.TrimSpace(in.DeepLink))
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return plan{}, fail("invalid_url", "deep_link must be a full web address.", "Use the screen's web address, like https://yourapp.com/product/42.")
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return plan{}, err
			}
			// A4: the preview is copied from the page; the user approves it by confirming
			says := fmt.Sprintf("Create a deep link on %s that opens %s at %s", app.Domain, q(app.Name), q(u.String()))
			if len(dr.Reading) > 0 {
				var r []string
				for _, x := range dr.Reading {
					r = append(r, x.What+": "+x.Value)
				}
				says += " (read as " + strings.Join(r, "; ") + ")"
			}
			if in.Title+in.Description+in.Image == "" {
				var pv struct{ Title, Description, Image string }
				if s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/links/preview-draft", p.id), map[string]any{"url": u.String()}, &pv) == nil {
					in.Title, in.Description, in.Image = pv.Title, pv.Description, pv.Image
					says += ". Preview copied from the page: " + q(trunc(pv.Title, 80))
				}
			}
			return plan{Project: p, Says: says,
				Fields: []field{{Key: "app_id", Title: "App", Default: app.ID, Required: true}, {Key: "deep_link", Title: "Opens", Default: u.String(), Required: true},
					{Key: "link_title", Title: "Title", Default: dr.Title}, {Key: "campaign", Title: "Campaign", Default: dr.Campaign}, {Key: "tags", Title: "Tags (comma between)", Default: strings.Join(dr.Tags, ",")},
					{Key: "message", Title: "WhatsApp message", Default: in.Message}, {Key: "to", Title: "WhatsApp number", Default: dr.To},
					{Key: "slug", Title: "Short name (empty is random)", Default: in.Slug}, {Key: "android_min", Title: "Android min version", Default: in.AndroidMin},
					{Key: "ios_min", Title: "iOS min version", Default: in.IOSMin}, {Key: "desktop_web", Title: "On computers (qr page or website)", Default: map[bool]string{true: "website", false: "qr page"}[in.DesktopWeb || in.DesktopFallback != ""]}, {Key: "desktop", Title: "Website for computers (empty is the link's page)", Default: in.DesktopFallback},
					{Key: "title", Title: "Preview title", Default: in.Title}, {Key: "description", Title: "Preview text", Default: in.Description}, {Key: "image", Title: "Preview picture", Default: in.Image},
					{Key: "utm_source", Title: "utm_source", Default: in.UTMSource}, {Key: "utm_medium", Title: "utm_medium", Default: in.UTMMedium}, {Key: "utm_campaign", Title: "utm_campaign", Default: in.UTMCampaign}}}, nil
		},
		func(ctx context.Context, p plan, _ deepIn, v map[string]string) (string, string, error) {
			body := map[string]any{"app_id": v["app_id"], "deep_link": v["deep_link"]}
			if v["link_title"] != "" {
				body["title"] = v["link_title"]
			}
			if v["campaign"] != "" {
				body["campaign"] = v["campaign"]
			}
			var tags []string
			for _, t := range strings.Split(v["tags"], ",") {
				if t = strings.TrimSpace(t); t != "" {
					tags = append(tags, t)
				}
			}
			if len(tags) > 0 {
				body["tags"] = tags
			}
			if v["slug"] != "" {
				body["slug"] = v["slug"]
			}
			if v["android_min"] != "" {
				body["android"] = map[string]string{"min_version": v["android_min"]}
			}
			if v["ios_min"] != "" {
				body["ios"] = map[string]string{"min_version": v["ios_min"]}
			}
			if v["desktop"] != "" {
				body["desktop_fallback"] = v["desktop"]
			}
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(v["desktop_web"])), "web") {
				body["desktop_web"] = true
			}
			if v["title"]+v["description"]+v["image"] != "" {
				body["social"] = map[string]string{"title": v["title"], "description": v["description"], "image": v["image"]}
			}
			utm := map[string]string{}
			for _, k := range []string{"utm_source", "utm_medium", "utm_campaign"} {
				if v[k] != "" {
					utm[strings.TrimPrefix(k, "utm_")] = v[k]
				}
			}
			if len(utm) > 0 {
				body["utm"] = utm
			}
			var out map[string]any
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/links?project=%d", p.Project.id), body, &out); err != nil {
				return "", "", err
			}
			said := fmt.Sprintf("Created %v. It opens the app at %s. QR code: %v. See where it goes on each phone: %v", out["short_url"], q(v["deep_link"]), out["qr_url"], out["debug_url"])
			if v["message"] != "" {
				var sh struct {
					Text        string `json:"text"`
					WhatsAppURL string `json:"whatsapp_url"`
				}
				qs := url.Values{"text": {v["message"]}}
				if v["to"] != "" {
					qs.Set("to", v["to"])
				}
				if s.call(ctx, "GET", fmt.Sprintf("/api/v1/links/%v/share?project=%d&%s", out["id"], p.Project.id, qs.Encode()), nil, &sh) == nil {
					said += fmt.Sprintf(". WhatsApp message:\n%s\nOpen it in WhatsApp: %s", sh.Text, sh.WhatsAppURL)
				}
			}
			return said, fmt.Sprint(out["id"]), nil
		})

	type previewIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		URL     string `json:"url" jsonschema:"The page the link opens."`
	}
	add(s, srv, c, "links:read", "draft_link_preview", "Draft a link preview",
		"Copies a social preview (title, text, picture, brand colour) from the page a link opens: its Open Graph tags, title, first heading, paragraph and picture. Every part is taken from the page and names the tag it came from; nothing is written. Show it to the user, who approves it by using it as social_title, social_description and social_image.",
		func(ctx context.Context, in previewIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var d struct {
				Title       string            `json:"title"`
				Description string            `json:"description"`
				Image       string            `json:"image"`
				Color       string            `json:"color"`
				From        map[string]string `json:"from"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/links/preview-draft", p.id), map[string]any{"url": in.URL}, &d); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Preview copied from %s:\n", clean(in.URL))
			for _, f := range [][2]string{{"Title", d.Title}, {"Text", d.Description}, {"Picture", d.Image}, {"Colour", d.Color}} {
				if f[1] != "" {
					fmt.Fprintf(&b, "- %s: %s (from %s)\n", f[0], clean(f[1]), d.From[strings.ToLower(map[string]string{"Title": "title", "Text": "description", "Picture": "image", "Colour": "color"}[f[0]])])
				}
			}
			return text(b.String()), Out{Project: &p, Result: d}, nil
		})

	type referralsIn struct {
		Project  string `json:"project" jsonschema:"The project's slug, name or id."`
		Referrer string `json:"referrer,omitempty" jsonschema:"Only this inviter's referrals: the app's own user id for them."`
		Status   string `json:"status,omitempty" jsonschema:"Only referrals in this state: pending, qualified, rewarded or rejected."`
		Days     int    `json:"days,omitempty" jsonschema:"The last N days, 1 to 3650 (default 90)."`
	}
	add(s, srv, c, "links:read", "get_referrals", "Referrals",
		"Who invited whom through invite links (the referral kit): the top referrers with how many people they brought in, how many qualified (did the rewarded action, said by the app or confirmed by the app's server) and how many were rewarded, then each referral. User ids are the app's own.",
		func(ctx context.Context, in referralsIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			q := url.Values{"project": {fmt.Sprint(p.id)}}
			if in.Days > 0 {
				q.Set("days", fmt.Sprint(in.Days))
			}
			if in.Referrer != "" {
				q.Set("referrer", in.Referrer)
			}
			if in.Status != "" {
				q.Set("status", in.Status)
			}
			var res struct {
				Days   int            `json:"days"`
				Totals map[string]int `json:"totals"`
				Top    []struct {
					UserID    string `json:"user_id"`
					Invitees  int    `json:"invitees"`
					Qualified int    `json:"qualified"`
					Rewarded  int    `json:"rewarded"`
				} `json:"top"`
				Referrals []map[string]any `json:"referrals"`
			}
			if err := s.call(ctx, "GET", "/api/v1/referrals?"+q.Encode(), nil, &res); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Last %d days: %d invite links, %d people joined, %d qualified, %d rewarded.\n", res.Days, res.Totals["invite_links"], res.Totals["joined"], res.Totals["qualified"], res.Totals["rewarded"])
			rows := [][]string{}
			for _, t := range res.Top {
				rows = append(rows, []string{clean(t.UserID), fmt.Sprint(t.Invitees), fmt.Sprint(t.Qualified), fmt.Sprint(t.Rewarded)})
			}
			if len(rows) > 0 {
				b.WriteString("Top referrers:\n" + toCSV([]string{"referrer", "joined", "qualified", "rewarded"}, rows))
			} else {
				b.WriteString("No referrals yet. Invite links come from createInviteLink in the app; a referral is recorded when the invitee's app calls setUserId.")
			}
			return text(b.String()), Out{Project: &p, Result: res}, nil
		})

	type qualifyIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		UserID  string `json:"user_id" jsonschema:"The invitee's id, as the app passed it to setUserId."`
		Event   string `json:"event,omitempty" jsonschema:"The rewarded action, like signup or first_purchase (default signup)."`
		confirmIn
	}
	addWrite(s, srv, c, "qualify_referral", "Qualify a referral", "Confirms, as the app's server would, that an invitee did the rewarded action, so their inviter is credited: the referral becomes qualified by the server and the project's referral.qualified webhooks fire. Use it to settle one by hand; apps do it with POST /api/v1/referrals/qualify.", false,
		func(ctx context.Context, in qualifyIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if strings.TrimSpace(in.UserID) == "" {
				return plan{}, fail("invalid_user_id", "user_id is empty.", "Pass the invitee's id, the one the app gave setUserId. get_referrals lists them.")
			}
			ev := in.Event
			if ev == "" {
				ev = "signup"
			}
			return plan{Project: p, Says: fmt.Sprintf("Mark %s's referral qualified (%s) on %s, so the person who invited them is credited and the webhooks fire.", in.UserID, ev, p.Name)}, nil
		},
		func(ctx context.Context, p plan, in qualifyIn, _ map[string]string) (string, string, error) {
			var res struct {
				Referral map[string]any `json:"referral"`
				Changed  bool           `json:"changed"`
			}
			body := map[string]any{"user_id": in.UserID, "event": in.Event}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/referrals/qualify?project=%d", p.Project.id), body, &res); err != nil {
				return "", "", err
			}
			if !res.Changed {
				return fmt.Sprintf("%s's referral was already confirmed by the server; nothing changed.", in.UserID), fmt.Sprint(res.Referral["id"]), nil
			}
			return fmt.Sprintf("Qualified: %v invited %s. The referral.qualified webhooks fire with source server.", res.Referral["referrer_user_id"], in.UserID), fmt.Sprint(res.Referral["id"]), nil
		})

	// link webhooks (Deep Links PRD DL-22): the six link events, signed and retried
	const hookEvents = "link.click, link.install, link.first_open, link.conversion, referral.qualified, link.health_failed"
	type hooksIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Webhook string `json:"webhook,omitempty" jsonschema:"A webhook id (wh_…) to also list its last deliveries."`
	}
	add(s, srv, c, "links:read", "list_link_webhooks", "Link webhooks",
		"The project's link webhooks: where each sends, which events ("+hookEvents+") and how the last delivery went. With webhook, also its last 100 deliveries, each with its status, tries and the receiver's answer.",
		func(ctx context.Context, in hooksIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var res struct {
				Webhooks []struct {
					ID         string   `json:"id"`
					URL        string   `json:"url"`
					Events     []string `json:"events"`
					LastStatus string   `json:"last_status"`
					LastAt     string   `json:"last_at"`
				} `json:"webhooks"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/v1/webhooks?project=%d", p.id), nil, &res); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			if len(res.Webhooks) == 0 {
				b.WriteString("No link webhooks yet. add_link_webhook sends link events to an https address on the app's server.")
			} else {
				rows := [][]string{}
				for _, h := range res.Webhooks {
					rows = append(rows, []string{h.ID, clean(h.URL), strings.Join(h.Events, " "), orElse(h.LastStatus, "not used yet"), h.LastAt})
				}
				b.WriteString(toCSV([]string{"id", "url", "events", "last", "last_at"}, rows))
			}
			out := map[string]any{"webhooks": res.Webhooks}
			if in.Webhook != "" {
				var log struct {
					Deliveries []struct {
						ID        string `json:"id"`
						Event     string `json:"event"`
						Status    string `json:"status"`
						Attempts  int    `json:"attempts"`
						LastCode  int    `json:"last_code"`
						LastError string `json:"last_error"`
						CreatedAt string `json:"created_at"`
					} `json:"deliveries"`
				}
				if err := s.call(ctx, "GET", fmt.Sprintf("/api/v1/webhooks/%s/deliveries?project=%d", url.PathEscape(in.Webhook), p.id), nil, &log); err != nil {
					return nil, Out{}, err
				}
				rows := [][]string{}
				for _, d := range log.Deliveries {
					rows = append(rows, []string{d.ID, d.Event, d.Status, fmt.Sprint(d.Attempts), fmt.Sprint(d.LastCode), clean(d.LastError), d.CreatedAt})
				}
				b.WriteString("\nDeliveries of " + in.Webhook + ":\n" + toCSV([]string{"id", "event", "status", "tries", "code", "error", "at"}, rows))
				out["deliveries"] = log.Deliveries
			}
			return text(b.String()), Out{Project: &p, Result: out}, nil
		})

	type addHookIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		URL     string   `json:"url" jsonschema:"An https address on the app's server that accepts POST."`
		Events  []string `json:"events" jsonschema:"One or more of: link.click, link.install, link.first_open, link.conversion, referral.qualified, link.health_failed."`
		confirmIn
	}
	addWrite(s, srv, c, "add_link_webhook", "Add a link webhook", "Sends the chosen link events ("+hookEvents+") to an https address, signed the Standard Webhooks way and tried 5 more times over about 9 hours when the receiver is down. The answer holds the signing secret, shown once.", false,
		func(ctx context.Context, in addHookIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if !strings.HasPrefix(strings.TrimSpace(in.URL), "https://") {
				return plan{}, fail("invalid_url", "url must start with https://.", "Pass the https address on the app's server that should receive the events.")
			}
			if len(in.Events) == 0 {
				return plan{}, fail("invalid_event", "events is empty.", "Pass one or more of: "+hookEvents+".")
			}
			return plan{Project: p, Says: fmt.Sprintf("Send %s on %s to %s.", strings.Join(in.Events, ", "), p.Name, in.URL)}, nil
		},
		func(ctx context.Context, p plan, in addHookIn, _ map[string]string) (string, string, error) {
			var res struct {
				ID     string `json:"id"`
				Secret string `json:"secret"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/webhooks?project=%d", p.Project.id), map[string]any{"url": in.URL, "events": in.Events}, &res); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("Added %s. Its signing secret, shown once: %s. Check each delivery's webhook-signature with it. test_link_webhook sends a sample now.", res.ID, res.Secret), res.ID, nil
		})

	type changeHookIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		Webhook string   `json:"webhook" jsonschema:"The webhook's id (wh_…), from list_link_webhooks."`
		URL     string   `json:"url,omitempty" jsonschema:"A new https address, or empty to keep it."`
		Events  []string `json:"events,omitempty" jsonschema:"The new list of events, or empty to keep them."`
		confirmIn
	}
	addWrite(s, srv, c, "change_link_webhook", "Change a link webhook", "Changes where a link webhook sends, which events it gets, or both. The signing secret stays the same.", false,
		func(ctx context.Context, in changeHookIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if in.URL == "" && len(in.Events) == 0 {
				return plan{}, fail("nothing_to_change", "Neither url nor events was given.", "Pass a new url, a new list of events, or both.")
			}
			says := "Change webhook " + in.Webhook + " on " + p.Name + ":"
			if in.URL != "" {
				says += " send to " + in.URL + "."
			}
			if len(in.Events) > 0 {
				says += " events " + strings.Join(in.Events, ", ") + "."
			}
			return plan{Project: p, Says: says}, nil
		},
		func(ctx context.Context, p plan, in changeHookIn, _ map[string]string) (string, string, error) {
			body := map[string]any{}
			if in.URL != "" {
				body["url"] = in.URL
			}
			if len(in.Events) > 0 {
				body["events"] = in.Events
			}
			var res struct {
				URL    string   `json:"url"`
				Events []string `json:"events"`
			}
			if err := s.call(ctx, "PATCH", fmt.Sprintf("/api/v1/webhooks/%s?project=%d", url.PathEscape(in.Webhook), p.Project.id), body, &res); err != nil {
				return "", "", err
			}
			return fmt.Sprintf("%s now sends %s to %s.", in.Webhook, strings.Join(res.Events, ", "), res.URL), in.Webhook, nil
		})

	type oneHookIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Webhook string `json:"webhook" jsonschema:"The webhook's id (wh_…), from list_link_webhooks."`
		confirmIn
	}
	addWrite(s, srv, c, "remove_link_webhook", "Remove a link webhook", "Stops a link webhook. Deliveries still waiting are not sent.", true,
		func(ctx context.Context, in oneHookIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			return plan{Project: p, Says: "Remove webhook " + in.Webhook + " on " + p.Name + ". Its waiting deliveries are dropped."}, nil
		},
		func(ctx context.Context, p plan, in oneHookIn, _ map[string]string) (string, string, error) {
			if err := s.call(ctx, "DELETE", fmt.Sprintf("/api/v1/webhooks/%s?project=%d", url.PathEscape(in.Webhook), p.Project.id), nil, nil); err != nil {
				return "", "", err
			}
			return "Removed " + in.Webhook + ".", in.Webhook, nil
		})

	type testHookIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Webhook string `json:"webhook" jsonschema:"The webhook's id (wh_…), from list_link_webhooks."`
		Event   string `json:"event,omitempty" jsonschema:"Which event to sample (default the webhook's first)."`
		Retry   string `json:"retry,omitempty" jsonschema:"Instead of a sample, send this failed delivery (msg_…) again."`
		confirmIn
	}
	addWrite(s, srv, c, "test_link_webhook", "Test a link webhook", "Sends a sample event, marked \"test\": true, to a link webhook now and says how the receiver answered. With retry, sends a failed delivery again instead.", false,
		func(ctx context.Context, in testHookIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if in.Retry != "" {
				return plan{Project: p, Says: "Send delivery " + in.Retry + " of " + in.Webhook + " again."}, nil
			}
			return plan{Project: p, Says: "Send a sample " + orElse(in.Event, "event") + " to webhook " + in.Webhook + " on " + p.Name + "."}, nil
		},
		func(ctx context.Context, p plan, in testHookIn, _ map[string]string) (string, string, error) {
			var res struct {
				ID        string `json:"id"`
				Event     string `json:"event"`
				Status    string `json:"status"`
				LastCode  int    `json:"last_code"`
				LastError string `json:"last_error"`
			}
			path := fmt.Sprintf("/api/v1/webhooks/%s/test?project=%d", url.PathEscape(in.Webhook), p.Project.id)
			var body any = map[string]any{"event": in.Event}
			if in.Retry != "" {
				path = fmt.Sprintf("/api/v1/webhooks/%s/deliveries/%s/retry?project=%d", url.PathEscape(in.Webhook), url.PathEscape(in.Retry), p.Project.id)
				body = nil
			}
			if err := s.call(ctx, "POST", path, body, &res); err != nil {
				return "", "", err
			}
			if res.Status == "delivered" {
				return fmt.Sprintf("Delivered %s: the receiver answered %d.", res.Event, res.LastCode), res.ID, nil
			}
			return fmt.Sprintf("Not delivered (%s): %s. It is tried again with backoff; list_link_webhooks with this webhook shows each try.", res.Status, clean(res.LastError)), res.ID, nil
		})

	type bulkIn struct {
		Project string           `json:"project" jsonschema:"The project's slug, name or id."`
		Links   []map[string]any `json:"links,omitempty" jsonschema:"Up to 10,000 links, each with the fields of create_deep_link's API (deep_link, app_id, slug, domain, title, campaign, tags, utm, android, ios, desktop_fallback…)."`
		CSV     string           `json:"csv,omitempty" jsonschema:"Or the links as CSV text with a header row: deep_link, slug, domain, title, campaign, tags (split by |), app_id, utm_source, utm_medium, utm_campaign, utm_term, utm_content, android_fallback, ios_fallback, ipad_fallback, desktop_fallback, android_min_version, ios_min_version."`
		confirmIn
	}
	addWrite(s, srv, c, "create_links_bulk", "Create links in bulk", "Makes up to 10,000 short links or deep links in one go from a list or a CSV, after the user confirms the preview. Every row is checked first with the same rules as one link; rows with a problem are named by row and field and left out. Gives back each row's short link.", false,
		func(ctx context.Context, in bulkIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			body, err := bulkBody(in.Links, in.CSV)
			if err != nil {
				return plan{}, err
			}
			var res bulkOut
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/links/bulk?project=%d&dry_run=1&skip_invalid=1", p.id), body, &res); err != nil {
				return plan{}, err
			}
			if res.Valid == 0 {
				return plan{}, fail("invalid_link", "No row can be made. "+res.problems(10), "Fix the rows named and call again.")
			}
			says := fmt.Sprintf("Make %d links on %s.", res.Valid, p.Name)
			if res.Invalid > 0 {
				says += fmt.Sprintf(" %d rows have a problem and are left out. %s", res.Invalid, res.problems(10))
			}
			return plan{Project: p, Says: says}, nil
		},
		func(ctx context.Context, p plan, in bulkIn, _ map[string]string) (string, string, error) {
			body, err := bulkBody(in.Links, in.CSV)
			if err != nil {
				return "", "", err
			}
			var res bulkOut
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/links/bulk?project=%d&skip_invalid=1", p.Project.id), body, &res); err != nil {
				return "", "", err
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Made %d links.", res.Created)
			if res.Invalid > 0 {
				fmt.Fprintf(&b, " %d rows were left out. %s", res.Invalid, res.problems(20))
			}
			rows := [][]string{}
			for i, l := range res.Links {
				if i == 200 {
					fmt.Fprintf(&b, "\nThe first 200 of %d are below; GET /api/v1/links lists the rest.", len(res.Links))
					break
				}
				rows = append(rows, []string{fmt.Sprint(l.Row), l.ShortURL, clean(l.DeepLink)})
			}
			b.WriteString("\n" + toCSV([]string{"row", "short_url", "deep_link"}, rows))
			return b.String(), "", nil
		})

	type importIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		File    string `json:"file" jsonschema:"The export file's text: Google's Firebase Dynamic Links CSV (one per domain; call once for each), Branch's or AppsFlyer OneLink's links (CSV, JSON Lines, or one long link a line), or Clearlook's CSV, JSON Lines or JSON export."`
		Web     string `json:"web,omitempty" jsonschema:"Branch or OneLink: the page for links that name none (Branch's default fallback URL, or the OneLink template's web page), like https://yourapp.com."`
		App     string `json:"app,omitempty" jsonschema:"Branch or OneLink: the app their links open (its name, Android package or iOS bundle ID). Empty uses the project's only app."`
		confirmIn
	}
	addWrite(s, srv, c, "import_links", "Import links", "Brings in links from Google's Firebase Dynamic Links export, Branch, AppsFlyer OneLink or a Clearlook export, one for one with the same short names, after the user confirms the preview. Links on page.link, app.link or onelink.me move to the app's domain (only Google, Branch and AppsFlyer can serve those); custom domains stay as they are once they point here, so old links keep working. Branch link data and OneLink deep_link_value come along as query parameters of the page. Archived links come in switched off. Safe to run again: links already here are left alone.", false,
		func(ctx context.Context, in importIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			if strings.TrimSpace(in.File) == "" {
				return plan{}, fail("invalid_file", "file is empty.", "Pass the export's text. In Google Takeout, tick Advanced options for Firebase Dynamic Links, or links made by the SDK or API are left out.")
			}
			var res importOut
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/links/import?project=%d&dry_run=1%s", p.id, importQuery(in.Web, in.App)), rawBody(in.File), &res); err != nil {
				return plan{}, err
			}
			return plan{Project: p, Says: "Import links into " + p.Name + ". " + res.summary(true)}, nil
		},
		func(ctx context.Context, p plan, in importIn, _ map[string]string) (string, string, error) {
			var res importOut
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/v1/links/import?project=%d%s", p.Project.id, importQuery(in.Web, in.App)), rawBody(in.File), &res); err != nil {
				return "", "", err
			}
			return res.summary(false), "", nil
		})
}

// importQuery: Branch's and OneLink's options, for the import's address
func importQuery(web, app string) string {
	q := url.Values{}
	if web = strings.TrimSpace(web); web != "" {
		q.Set("web", web)
	}
	if app = strings.TrimSpace(app); app != "" {
		q.Set("app", app)
	}
	if len(q) == 0 {
		return ""
	}
	return "&" + q.Encode()
}

type importOut struct {
	Links    map[string]int   `json:"links"`
	Domains  []map[string]any `json:"domains"`
	Apps     []map[string]any `json:"apps"`
	Moves    []map[string]any `json:"moves"`
	Warnings []string         `json:"warnings"`
	Problems []map[string]any `json:"problems"`
}

// summary: what the import did (or would do), then each thing left to fix
func (r importOut) summary(preview bool) string {
	var b strings.Builder
	made := r.Links["created"]
	verb := "Imported"
	if preview {
		made, verb = r.Links["would_add"], "Would import"
	}
	fmt.Fprintf(&b, "%s %d links; %d already here, %d waiting, %d failed.", verb, made, r.Links["exists"], r.Links["waiting"], r.Links["failed"])
	for _, m := range r.Moves {
		fmt.Fprintf(&b, "\n[MOVE] %v links from %v to %v. %v", m["links"], m["from"], m["to"], m["note"])
	}
	for _, d := range r.Domains {
		if f, ok := d["fix"]; ok {
			fmt.Fprintf(&b, "\n[FIX] %v: %v", d["hostname"], f)
		}
	}
	for _, a := range r.Apps {
		if f, ok := a["fix"]; ok {
			fmt.Fprintf(&b, "\n[FIX] %v", f)
		}
	}
	for _, p := range r.Problems {
		fmt.Fprintf(&b, "\n[FAIL] %v: %v", p["link"], p["message"])
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "\n[CHECK] %s", w)
	}
	return b.String()
}

func orElse(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

type bulkOut struct {
	Valid    int `json:"valid"`
	Invalid  int `json:"invalid"`
	Created  int `json:"created"`
	Problems []struct {
		Row     int    `json:"row"`
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"problems"`
	Links []struct {
		Row      int    `json:"row"`
		ShortURL string `json:"short_url"`
		DeepLink string `json:"deep_link"`
	} `json:"links"`
}

// problems: the first n rows with a problem, each with its field and fix
func (r bulkOut) problems(n int) string {
	var parts []string
	for i, p := range r.Problems {
		if i == n {
			parts = append(parts, fmt.Sprintf("and %d more", len(r.Problems)-n))
			break
		}
		f := ""
		if p.Field != "" {
			f = " (" + p.Field + ")"
		}
		parts = append(parts, fmt.Sprintf("Row %d%s: %s", p.Row, f, p.Message))
	}
	return strings.Join(parts, "; ")
}

// bulkBody: the list as JSON, or the CSV as it is
func bulkBody(links []map[string]any, csv string) (any, error) {
	switch {
	case len(links) > 0 && strings.TrimSpace(csv) != "":
		return nil, fail("invalid_body", "Both links and csv were given.", "Pass one: links as a list, or csv as text.")
	case len(links) > 0:
		return map[string]any{"links": links}, nil
	case strings.TrimSpace(csv) != "":
		return rawBody(csv), nil
	}
	return nil, fail("invalid_body", "Neither links nor csv was given.", "Pass links (a list of links) or csv (text with a header row, deep_link first).")
}
