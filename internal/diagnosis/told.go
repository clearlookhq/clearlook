package diagnosis

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
)

/* What the owner tells us about their site: what it is, and which sites to lay beside it. Each change
 * is answered by a new check, which counts as one of the day's. */

func (s *Service) setSite(w http.ResponseWriter, r *http.Request) {
	ctx, pid := r.Context(), pidOf(r)
	if !s.ready(w, r) {
		return
	}
	var in struct {
		Kind  *string   `json:"kind"`
		Peers *[]string `json:"peers"`
		Goal  *string   `json:"goal"` // what they want people to do, in their own words
	}
	readJSON(r, &in)
	kind, peers := s.told(ctx, pid)
	if in.Kind != nil {
		if *in.Kind != "" && !contains(kindOrder, *in.Kind) {
			fail(w, 400, "invalid_kind", "Choose one of the kinds of site listed.")
			return
		}
		kind = *in.Kind
	}
	goal := s.wants(ctx, pid)
	if in.Kind != nil && in.Goal == nil {
		goal = ""
	}
	if in.Goal != nil {
		if goal = clip(strings.Join(strings.Fields(*in.Goal), " "), 120); goal != "" {
			if kind = kindFor(goal); kind == "" {
				fail(w, 400, "which_kind", "We couldn't tell what kind of site that is. Choose the closest one from the list.")
				return
			}
		}
	}
	if in.Peers != nil {
		site, _ := s.site(ctx, pid)
		mine := bare(hostOnly(hostName(site)))
		peers = []string{}
		for _, x := range *in.Peers {
			h, why := PublicHost(x)
			if why != "" {
				fail(w, 400, "invalid_site", "“"+clip(x, 60)+"” isn't a public website. Try something like example.com.")
				return
			}
			if h == mine {
				fail(w, 400, "invalid_site", "That is your own site. Add one you'd like to be compared with.")
				return
			}
			if !contains(peers, h) {
				peers = append(peers, h)
			}
		}
		if len(peers) > peersMost {
			fail(w, 400, "too_many", "Compare with up to four sites.")
			return
		}
	}
	if peers == nil {
		peers = []string{}
	}
	list, _ := json.Marshal(peers)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO diagnosis_sites (project_id, kind, peers, goal, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET kind = excluded.kind, peers = excluded.peers, goal = excluded.goal, updated_at = excluded.updated_at`, pid, kind, string(list), goal, s.now().Format(time.RFC3339)); err != nil {
		fail(w, 500, "internal", "That could not be saved. Try again.")
		return
	}
	checking := s.take(ctx, pid)
	if checking {
		s.again(pid)
	}
	send(w, 200, map[string]any{"kind": kind, "goal": goal, "peers": peers, "running": checking, "checks_left": s.left(ctx, pid)})
}

// again checks once more, after the check that may be running: that one started without this change
func (s *Service) again(pid int64) {
	s.mu.Lock()
	p := s.running[pid]
	s.mu.Unlock()
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 11*time.Minute)
		defer stop()
		if p != nil {
			select {
			case <-p.done:
			case <-ctx.Done():
				return
			}
		}
		s.Check(ctx, pid)
	}()
}

// wanted: words people use for what their site should get done, and the kind of site that does it. The
// first that fits wins, so the narrow ones come first. The browser reads the same list (GoalKind.Words)
var wanted = []struct{ kind, words string }{
	{"prelaunch", "waitlist|waiting list|wait list|before launch|pre-launch|prelaunch"},
	{"event", "ticket|tickets|attend|attendees|rsvp|event|conference|festival"},
	{"nonprofit", "donate|donations|donors|volunteer|volunteers|charity|fundraise|raise money"},
	{"app", "install|installs|app store|play store|download the app|downloads"},
	{"local", "reserve|reservation|reservations|table|appointment|appointments|visit us|come in|call us|phone us|walk in|bookings|order food"},
	{"store", "sell|sales|shop|buy|checkout|orders|products"},
	{"software", "sign up|signup|signups|trial|demo|demos|subscribe to the product|users|subscriptions"},
	{"portfolio", "hire me|hired|get a job|job offer|freelance|recruiter|recruiters"},
	{"studio", "clients|leads|enquiries|inquiries|start a project|book a call|quote|quotes|contact us"},
	{"blog", "read|readers|newsletter|followers|subscribers|audience"},
	{"personal", "know me|about me|find me"},
}

func kindFor(goal string) string {
	g := " " + strings.Join(regexp.MustCompile(`[^\p{L}\p{N}-]+`).Split(strings.ToLower(goal), -1), " ") + " "
	for _, w := range wanted {
		for _, x := range strings.Split(w.words, "|") {
			if strings.Contains(g, " "+x+" ") {
				return w.kind
			}
		}
	}
	return ""
}

func wordsOf(kind string) []string {
	for _, w := range wanted {
		if w.kind == kind {
			return strings.Split(w.words, "|")
		}
	}
	return nil
}
