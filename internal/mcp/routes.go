package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

/* Route maps (Deep Links PRD A2, DL-36): the screens an app opens, read from its code by the
 * agent (or `platform links routes`), saved per app. New links to screens that don't exist are
 * then stopped with code unknown_route and the screens they could use. */

func (s *Service) routeTools(srv *sdk.Server, c *caller) {
	type getIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		App     string `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
	}
	add(s, srv, c, "links:read", "get_route_map", "App screens (route map)",
		"The screens the app opens, as saved from its code (go_router, auto_route, React Navigation, Expo Router, Android, iOS), with where each was found. New deep links must open one of them. Empty means links aren't checked yet: save_route_map adds the map.",
		func(ctx context.Context, in getIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return nil, Out{}, err
			}
			var res struct {
				Checking  bool             `json:"checking"`
				Source    string           `json:"source"`
				Routes    []routemap.Route `json:"routes"`
				Paths     []string         `json:"paths"`
				UpdatedAt string           `json:"updated_at"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/link-apps/%s/routes", p.id, url.PathEscape(app.ID)), nil, &res); err != nil {
				return nil, Out{}, err
			}
			if !res.Checking {
				return text(clean(app.Name) + " has no route map yet, so links to any path are allowed. Read the routes from the app's code and call save_route_map, or run platform links routes in the app's folder."), Out{Project: &p, Result: res}, nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%s opens %d screens (from %s, updated %s):\n", clean(app.Name), len(res.Paths), res.Source, res.UpdatedAt)
			for _, r := range res.Routes {
				fmt.Fprintf(&b, "- %s", r.Path)
				if r.Prefix {
					b.WriteString(" and anything under it")
				}
				if r.File != "" {
					fmt.Fprintf(&b, " (%s)", clean(r.File))
				}
				b.WriteString("\n")
			}
			return text(b.String()), Out{Project: &p, Result: res}, nil
		})

	type saveIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		App     string   `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
		Source  string   `json:"source" jsonschema:"Where the routes came from: go_router, auto_route, react_navigation, expo_router, android, ios or manual."`
		Paths   []string `json:"paths" jsonschema:"Every screen's path from the app's router, full from the root, like /product/:id. Use :name for a parameter and /* at the end for anything under a path."`
		confirmIn
	}
	addWrite(s, srv, c, "save_route_map", "Save the app's screens",
		"Saves the screens the app opens (its route map), read from the app's code, after the user confirms. From then on a new or changed deep link to a path that opens none of them is stopped with code unknown_route and the screens it could use. Existing links keep working; the answer lists any that match no screen.", false,
		func(ctx context.Context, in saveIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return plan{}, err
			}
			if len(in.Paths) == 0 {
				return plan{}, fail("paths_needed", "Send the app's screens.", "Pass paths: every route path in the app's router, like /product/:id, /cart.")
			}
			var norm []string
			for _, x := range in.Paths {
				norm = append(norm, routemap.Normalize(x))
			}
			list := strings.Join(norm, ", ")
			return plan{Project: p, Says: fmt.Sprintf("Check %s's links against %d screens: %s", q(app.Name), len(norm), trunc(list, 300)),
				Fields: []field{{Key: "app_id", Title: "App", Default: app.ID, Required: true}, {Key: "source", Title: "From", Default: orStr(in.Source, "manual"),
					Choices: []string{"go_router", "auto_route", "react_navigation", "expo_router", "android", "ios", "manual"}, Required: true},
					{Key: "paths", Title: "Screens (comma between)", Default: strings.Join(norm, ","), Required: true}}}, nil
		},
		func(ctx context.Context, pl plan, _ saveIn, v map[string]string) (string, string, error) {
			var routes []map[string]any
			for _, x := range strings.Split(v["paths"], ",") {
				if x = strings.TrimSpace(x); x != "" {
					routes = append(routes, map[string]any{"path": x})
				}
			}
			var res struct {
				Paths     []string `json:"paths"`
				Unmatched []struct {
					ShortURL string `json:"short_url"`
					Path     string `json:"path"`
				} `json:"unmatched"`
			}
			if err := s.call(ctx, "PUT", fmt.Sprintf("/api/projects/%d/link-apps/%s/routes", pl.Project.id, url.PathEscape(v["app_id"])), map[string]any{"source": v["source"], "routes": routes}, &res); err != nil {
				return "", "", err
			}
			said := fmt.Sprintf("Saved %d screens. New links are now checked against them.", len(res.Paths))
			if len(res.Unmatched) > 0 {
				said += fmt.Sprintf(" %d existing links open no screen in the map (they keep working):", len(res.Unmatched))
				for i, u := range res.Unmatched {
					if i == 10 {
						said += " …"
						break
					}
					said += " " + u.ShortURL + " → " + u.Path + ";"
				}
			}
			return said, v["app_id"], nil
		})

	type checkIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		App     string   `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
		Source  string   `json:"source,omitempty" jsonschema:"Where the routes came from: go_router, auto_route, react_navigation, expo_router, android, ios or manual."`
		Paths   []string `json:"paths" jsonschema:"Every screen the NEW build opens, read from its router, like /product/:id. Use /* at the end for anything under a path."`
		Allow   []string `json:"allow,omitempty" jsonschema:"Screens the release may drop on purpose, even though live links open them."`
	}
	type checkOut struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
		Removed []struct {
			Route    string `json:"route"`
			File     string `json:"file"`
			Links    int    `json:"links"`
			Taps     int64  `json:"taps_7d"`
			MoveTo   string `json:"move_to"`
			Allowed  bool   `json:"allowed"`
			Message  string `json:"message"`
			Examples []struct {
				ShortURL string `json:"short_url"`
				Path     string `json:"path"`
				Taps     int64  `json:"taps_7d"`
			} `json:"examples"`
		} `json:"removed"`
		Added   []string `json:"added"`
		Checked int      `json:"checked_links"`
		Already struct {
			Links int `json:"links"`
		} `json:"already"`
	}
	add(s, srv, c, "links:read", "check_release_screens", "Check a release against live links",
		"The release guard: before shipping an app build, send the screens the NEW build opens (read from its code). Says which screens the build drops that live links still open, with how many links and taps last week, and the fix for each: keep the screen, or move the links with move_links_to_screen. Changes nothing.",
		func(ctx context.Context, in checkIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return nil, Out{}, err
			}
			if len(in.Paths) == 0 {
				return nil, Out{}, fail("paths_needed", "Send the new build's screens.", "Pass paths: every route path in the new build's router, like /product/:id, /cart.")
			}
			var routes []map[string]any
			for _, x := range in.Paths {
				routes = append(routes, map[string]any{"path": x})
			}
			var res checkOut
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-apps/%s/routes/check", p.id, url.PathEscape(app.ID)),
				map[string]any{"source": orStr(in.Source, "manual"), "routes": routes, "allow": in.Allow}, &res); err != nil {
				return nil, Out{}, err
			}
			var b strings.Builder
			if res.OK {
				b.WriteString("Passed. ")
			} else {
				b.WriteString("Failed. ")
			}
			b.WriteString(res.Message)
			for _, g := range res.Removed {
				for i, x := range g.Examples {
					if i == 3 {
						break
					}
					fmt.Fprintf(&b, "\n- %s opens %s (%d taps last week)", x.ShortURL, x.Path, x.Taps)
				}
			}
			if res.Already.Links > 0 {
				fmt.Fprintf(&b, "\n%d live links already opened no screen before this release; they don't fail the check.", res.Already.Links)
			}
			return text(b.String()), Out{Project: &p, Result: res}, nil
		})

	type moveIn struct {
		Project string `json:"project" jsonschema:"The project's slug, name or id."`
		App     string `json:"app,omitempty" jsonschema:"The app's name, id, Android package or iOS bundle ID; empty when the project has one app."`
		From    string `json:"from" jsonschema:"The screen the links open now, like /product/:id."`
		To      string `json:"to" jsonschema:"The screen to open instead, like /item/:id. Use the same :names; each link keeps its values."`
		confirmIn
	}
	addWrite(s, srv, c, "move_links_to_screen", "Move links to another screen",
		"Points every live link of the app that opens one screen at another, after the user confirms: /product/42 becomes /item/42, and the short address, query and stats stay. Use it when a release renames a screen (check_release_screens says which). The new screen must be in the saved route map.", false,
		func(ctx context.Context, in moveIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			app, err := s.linkAppOf(ctx, p, in.App)
			if err != nil {
				return plan{}, err
			}
			if strings.TrimSpace(in.From) == "" || strings.TrimSpace(in.To) == "" {
				return plan{}, fail("screens_needed", "Say which screen the links open now and which to open instead.", "Pass from and to, like /product/:id and /item/:id.")
			}
			var dry struct {
				Moved   int    `json:"moved"`
				Message string `json:"message"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-apps/%s/routes/move", p.id, url.PathEscape(app.ID)),
				map[string]any{"from": in.From, "to": in.To, "dry_run": true}, &dry); err != nil {
				return plan{}, err
			}
			if dry.Moved == 0 {
				return plan{}, fail("nothing_to_move", dry.Message, "Check the screen's path with get_route_map, or list the app's links.")
			}
			return plan{Project: p, Says: fmt.Sprintf("Move %d links of %s from %s to %s", dry.Moved, q(app.Name), routemap.Normalize(in.From), routemap.Normalize(in.To)),
				Fields: []field{{Key: "app_id", Title: "App", Default: app.ID, Required: true},
					{Key: "from", Title: "From screen", Default: routemap.Normalize(in.From), Required: true},
					{Key: "to", Title: "To screen", Default: routemap.Normalize(in.To), Required: true}}}, nil
		},
		func(ctx context.Context, pl plan, _ moveIn, v map[string]string) (string, string, error) {
			var res struct {
				Message string `json:"message"`
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/link-apps/%s/routes/move", pl.Project.id, url.PathEscape(v["app_id"])),
				map[string]any{"from": v["from"], "to": v["to"]}, &res); err != nil {
				return "", "", err
			}
			return res.Message, v["app_id"], nil
		})
}
