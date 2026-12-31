package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* Share cards (Share Cards PRD, SC-11): an AI app finds a round number worth posting and, after the
 * person's yes, makes the picture. The app's own route does it, so the same rules hold: only owners
 * and admins, and an amount of money only by a person in the dashboard. */

func (s *Service) shareCards(srv *sdk.Server, c *caller) {
	add(s, srv, c, "analytics:read", "list_milestones", "Round numbers just passed",
		"Round numbers this site passed in the last 7 days that have no share card yet (10,000 visitors, the first sale, 10 countries). Offer to make a card with create_share_card, type milestone (first_sale for a first sale).",
		func(ctx context.Context, in projectIn) (*sdk.CallToolResult, Out, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return nil, Out{}, err
			}
			var out struct {
				Milestones []struct {
					Metric  string  `json:"metric"`
					Value   float64 `json:"value"`
					Text    string  `json:"text"`
					Money   bool    `json:"money,omitempty"`
					FoundAt string  `json:"found_at"`
				} `json:"milestones"`
			}
			if err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/share-milestones", p.id), nil, &out); err != nil {
				return nil, Out{}, err
			}
			if len(out.Milestones) == 0 {
				return text("No round number was passed in the last 7 days."), Out{Project: &p, Result: out}, nil
			}
			var b strings.Builder
			for _, m := range out.Milestones {
				fmt.Fprintf(&b, "%s (metric %s, %s)", clean(m.Text), m.Metric, strings.SplitN(m.FoundAt, "T", 2)[0])
				if m.Money {
					b.WriteString(": money, so its card has to be made in the dashboard")
				}
				b.WriteString("\n")
			}
			return text(b.String()), Out{Project: &p, Result: out}, nil
		})

	type cardIn struct {
		Project string   `json:"project" jsonschema:"The project's slug, name or id."`
		Type    string   `json:"type" jsonschema:"weekly, milestone, single, growth, revenue, customer_proof, launch (one day, set day), first_sale, uptime, app (installs or crash-free sessions of a mobile app) or year (the whole year as a set of pictures)."`
		Metric  string   `json:"metric,omitempty" jsonschema:"visitors (default), visits, pageviews, countries, ai, contacts, whatsapp, installs, payments, customers or goal:ID. For app: installs or crash_free."`
		Day     string   `json:"day,omitempty" jsonschema:"For launch: the launch day, as YYYY-MM-DD. Ask the user, never guess it."`
		Several bool     `json:"several,omitempty" jsonschema:"true makes a carousel of pictures instead of one (weekly, single, growth, customer_proof and launch; year always is)."`
		Without []string `json:"without,omitempty" jsonschema:"What to leave out of a set: total, month, day, countries, sources, pages or ai, or one name of a list, like pages:/pricing."`
		Period  string   `json:"period,omitempty" jsonschema:"7d, last_week, today, 28d, 30d, this_month, last_month, last_quarter or this_year; empty uses the card's own."`
		Look    string   `json:"look,omitempty" jsonschema:"number (the number built in 3D; default), chart (its days as blocks), scene (drawn objects), poster (a picture cut to a shape, the number on a plate) or photo (a picture, white words on it)."`
		Color   string   `json:"color,omitempty" jsonschema:"orange, pink, violet, blue, green, yellow, red, ink, or the brand's colour as #rrggbb."`
		Size    string   `json:"size,omitempty" jsonschema:"portrait (default), story, square or wide."`
		Numbers string   `json:"numbers,omitempty" jsonschema:"exact (default), rounded or hidden. Revenue can only be hidden here."`
		Caption string   `json:"caption,omitempty" jsonschema:"The owner's words on the card, up to 60 letters."`
		Lang    string   `json:"lang,omitempty" jsonschema:"en, fr, pt, es or ar."`
		confirmIn
	}
	body := func(in cardIn, caption string) map[string]any {
		mode := in.Numbers
		if mode == "" {
			mode = "exact"
			if in.Type == "revenue" || in.Type == "first_sale" || in.Metric == "revenue" {
				mode = "hidden"
			}
		}
		size := "portrait"
		if in.Type == "year" {
			size = "story"
		}
		return map[string]any{"type": in.Type, "from": in.Day, "set": in.Several || in.Type == "year", "without": in.Without, "metric": in.Metric, "period": in.Period, "look": orStr(in.Look, "number"), "color": in.Color, "size": orStr(in.Size, size),
			"theme": "light", "numbers": mode, "caption": caption, "lang": orStr(in.Lang, "en")}
	}
	addWrite(s, srv, c, "create_share_card", "Make a share card", "Makes a picture of one of the site's real numbers to post, after the user confirms it, and gives back its address, a page where anyone can check it, and words to go with it. The numbers come from the dashboard and can't be changed. Anyone with the link can see it.", false,
		func(ctx context.Context, in cardIn) (plan, error) {
			p, err := s.project(ctx, in.Project)
			if err != nil {
				return plan{}, err
			}
			b := body(in, in.Caption)
			var pre struct {
				Views map[string]struct {
					Alt string `json:"alt"`
				} `json:"views"`
				Money    bool `json:"money"`
				Pictures []struct {
					Alt string `json:"alt"`
				} `json:"pictures"`
			}
			if in.Type == "launch" && in.Day == "" {
				return plan{}, fail("day_needed", "A launch card needs the launch day.", "Ask the user which day they launched, then send it in day as YYYY-MM-DD.")
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/share-cards/preview", p.id), b, &pre); err != nil {
				return plan{}, err
			}
			v, ok := pre.Views[b["numbers"].(string)]
			if !ok {
				return plan{}, fail("mode_not_possible", "This card can't show "+clean(trunc(fmt.Sprint(b["numbers"]), 20))+" numbers.", "Try exact, rounded or hidden.")
			}
			if pre.Money && b["numbers"] != "hidden" {
				return plan{}, fail("amount_needs_owner", "An amount of money can only be put on a card by a person, in the dashboard.", "Use numbers: hidden, which shows only how it changed, or ask the user to open Web, Share, Make a picture to post.")
			}
			says := "Make a public share card for " + p.Name + ". It shows: " + clean(trunc(v.Alt, 300))
			if n := len(pre.Pictures); n > 0 { // every name on every picture, so nothing is made public unseen
				says = fmt.Sprintf("Make a set of %d public pictures for %s.", n, p.Name)
				for i, x := range pre.Pictures {
					says += fmt.Sprintf(" %d: %s", i+1, clean(trunc(x.Alt, 300)))
				}
			}
			return plan{Project: p, Says: says,
				Fields: []field{{Key: "caption", Title: "Your words on it (optional, 60 letters)", Default: in.Caption}}}, nil
		},
		func(ctx context.Context, p plan, in cardIn, v map[string]string) (string, string, error) {
			var out struct {
				Code, URL, Post, Size string
				Pictures              []string
			}
			if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/share-cards", p.Project.id), body(in, v["caption"]), &out); err != nil {
				return "", "", err
			}
			if n := len(out.Pictures); n > 0 {
				return fmt.Sprintf("Made %d pictures.\nThey are at %s.png?size=%s&slide=1 to slide=%d\nPage where anyone can check them: %s\nWords to go with them: %s\nThe dashboard has them in one download, and as a PDF for LinkedIn. Undo it in Settings › AI › Changes.", n, out.URL, out.Size, n, out.URL, q(out.Post)), out.Code, nil
			}
			return fmt.Sprintf("Made the card.\nPicture: %s.png?size=%s\nPage where anyone can check it: %s\nWords to go with it: %s\nOther sizes: change size to portrait, story, square or wide. Undo it in Settings › AI › Changes.", out.URL, out.Size, out.URL, q(out.Post)), out.Code, nil
		})
}
