package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// linkComputers: what an app link does on a computer, where there's no app to open. By default a
// page with a QR code to scan on a phone; a link can send computers straight to the website.
func (s *Service) linkComputers(srv *sdk.Server, c *caller) {
	type in struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		Link    string `json:"link" jsonschema:"The deep link's id (lnk_…), its short address or its short name."`
		Show    string `json:"on_computers" jsonschema:"qr_page shows a page with a QR code to open the link on a phone; website sends computers straight to the website."`
		Website string `json:"website,omitempty" jsonschema:"With website: a page for computers instead of the link's own web address, like https://yourapp.com/product/42."`
		confirmIn
	}
	type linkApp = map[string]any
	read := func(ctx context.Context, p ProjectRef, ref string) (string, linkApp, string, error) {
		id, err := s.linkIDOf(ctx, p, ref)
		if err != nil {
			return "", nil, "", err
		}
		var l struct {
			ShortURL    string  `json:"short_url"`
			Destination string  `json:"destination"`
			App         linkApp `json:"app"`
		}
		if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/links/%s", p.id, url.PathEscape(id)), nil, &l); err != nil {
			return "", nil, "", err
		}
		if l.App == nil || l.App["app_id"] == "" {
			return "", nil, "", fail("not_app_link", q(ref)+" is a plain short link, so computers already go straight to "+l.Destination+".", "Pick a link that opens an app (a deep link).")
		}
		return id, l.App, l.Destination, nil
	}
	addWrite(s, srv, c, "set_link_on_computers", "Set what a link does on computers",
		"Chooses what a deep link shows on a computer, after the person confirms: a page with a QR code to open it on a phone (the default), or straight to the website. Phones are not affected.", false,
		func(ctx context.Context, x in) (plan, error) {
			p, err := s.project(ctx, x.Project)
			if err != nil {
				return plan{}, err
			}
			show := strings.ToLower(strings.TrimSpace(x.Show))
			if show != "qr_page" && show != "website" {
				return plan{}, fail("invalid_choice", "on_computers is "+q(x.Show)+".", "Use qr_page or website.")
			}
			if w := strings.TrimSpace(x.Website); w != "" {
				if show != "website" {
					return plan{}, fail("invalid_choice", "website only goes with on_computers: website.", "Set on_computers to website, or leave website out.")
				}
				if u, err := url.Parse(w); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
					return plan{}, fail("invalid_url", "website must be a full web address.", "Use one starting with https://, like https://yourapp.com/product/42.")
				}
			}
			_, _, dest, err := read(ctx, p, x.Link)
			if err != nil {
				return plan{}, err
			}
			says := "On computers, show " + q(x.Link) + " as a page with a QR code to open it on a phone."
			if show == "website" {
				says = "On computers, send " + q(x.Link) + " straight to " + orStr(strings.TrimSpace(x.Website), dest) + "."
			}
			return plan{Project: p, Says: says}, nil
		},
		func(ctx context.Context, p plan, x in, _ map[string]string) (string, string, error) {
			id, app, _, err := read(ctx, p.Project, x.Link)
			if err != nil {
				return "", "", err
			}
			web := strings.ToLower(strings.TrimSpace(x.Show)) == "website"
			app["desktop_web"] = web
			if !web {
				app["desktop_fallback"] = ""
			} else if w := strings.TrimSpace(x.Website); w != "" {
				app["desktop_fallback"] = w
			}
			var res struct {
				ShortURL string `json:"short_url"`
			}
			if err := s.call(ctx, "PATCH", fmt.Sprintf("/api/projects/%d/links/%s", p.Project.id, url.PathEscape(id)), map[string]any{"app": app}, &res); err != nil {
				return "", "", err
			}
			if web {
				return "Computers now go straight to the website from " + res.ShortURL + ".", res.ShortURL, nil
			}
			return "Computers now see the QR page for " + res.ShortURL + ".", res.ShortURL, nil
		})
}
