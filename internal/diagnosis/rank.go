package diagnosis

import (
	_ "embed"
	"net/url"
	"regexp"
	"strings"
)

//go:embed catalogue.en.yaml
var catalogueYAML []byte

/* ─────────────────────────────────────────────────────────
 * IN WHAT ORDER, AND IN WHAT WORDS
 *   before   the order of findings: what this kind of site can least do
 *            without, then the published formula (rules.yaml). A small
 *            thing never goes ahead of a bigger one
 *   areas    nine parts of the site, each in a word: good, needs work,
 *            broken or not measured. Never a number, never a total
 *   read     every page as we read it, so a quote can be looked up. A
 *            quote that isn't on a page we read is taken out
 * ───────────────────────────────────────────────────────── */

var areaOrder = []string{"reach", "first", "finish", "act", "proof", "find", "speed", "outside", "ai"}

// Area is how one part of the site is doing
type Area struct {
	ID     string `json:"id"`
	Status string `json:"status"` // good | work | broken | unmeasured
	Top    string `json:"top,omitempty"`
	N      int    `json:"n"`     // things to fix
	Small  int    `json:"small"` // and small ones
}

func before(a, b *Issue) bool {
	if x, y := a.fatal && a.sev > 1, b.fatal && b.sev > 1; x != y {
		return x
	}
	if x, y := a.sev > 1, b.sev > 1; x != y {
		return x
	}
	if a.rank != b.rank {
		return a.rank > b.rank
	}
	// what visitors notice first
	order := func(i *Issue) int {
		for n, x := range []string{"first", "act", "finish", "proof"} {
			if i.area == x {
				return n
			}
		}
		return 9
	}
	return order(a) < order(b)
}

var keyPage = regexp.MustCompile(`(?i)^/(contact|pricing|prices|plans|work|projects?|portfolio|about|menu|book|shop|products?|services?|donate|tickets)[^/]*$`)

// reachOf is how much of the site a finding is on
func reachOf(pages []string, all []Looked) float64 {
	if len(pages) == 0 || contains(pages, "/") || len(pages)*3 >= len(all) {
		return 1
	}
	for _, p := range pages {
		if keyPage.MatchString(p) {
			return 0.7
		}
	}
	return 0.4
}

// finish gives every finding its area and weight, for the page and for what reads the report later
func (d *diag) finish() {
	set := func(i *Issue) {
		i.Area, i.Severity = R.Check(i.ID).Area, R.severityOf(i.ID+pre("_", i.Variant))
		if i.FixedWhen == "" {
			i.FixedWhen = fill(en.Issues[i.ID+pre("_", i.Variant)].Expect, i.v)
		}
	}
	for i := range d.r.Issues {
		set(&d.r.Issues[i])
	}
	for i := range d.r.Possible {
		set(&d.r.Possible[i])
	}
	if g := d.r.Goal; g != nil {
		for i := range g.Found {
			set(&g.Found[i])
		}
	}
	d.r.Areas = map[string][]Area{}
	kinds := []string{""}
	if g := d.r.Goal; g != nil && d.in.Outside {
		kinds = append(kinds, kindOrder...)
	} else if g != nil && g.Sure {
		kinds = append(kinds, g.Kind)
	}
	for _, k := range kinds {
		d.r.Areas[k] = d.areas(k)
	}
}

func (d *diag) areas(kind string) []Area {
	r := d.r
	measured := map[string]bool{}
	for _, c := range r.Checks {
		if c.Status == "pass" || c.Status == "fail" {
			measured[R.Check(c.ID).Area] = true
		}
	}
	if r.Goal != nil {
		for _, a := range []string{"first", "finish", "act", "proof"} {
			measured[a] = true
		}
	}
	// a setting in the page isn't speed
	measured["speed"] = false
	for _, c := range r.Checks {
		measured["speed"] = measured["speed"] || (c.ID == "B1" || c.ID == "B2") && (c.Status == "pass" || c.Status == "fail")
	}
	measured["outside"] = measured["outside"] && (d.in.Web != nil || d.in.Mail != nil || !d.in.Registered.IsZero())
	all := append([]Issue{}, r.Issues...)
	all = append(all, r.Possible...)
	if d.in.Outside {
		all = append(all, r.Goal.Of(kind)...)
	}
	var out []Area
	for _, id := range areaOrder {
		a := Area{ID: id, Status: "good"}
		for _, i := range all {
			if i.Area != id || i.Hidden != "" {
				continue
			}
			if i.Severity < 2 || i.Confidence == "low" {
				a.Small++
				continue
			}
			if a.N++; a.Top == "" {
				a.Top = i.ID
			}
			if i.Severity == 3 && i.Confidence == "high" {
				a.Status = "broken"
			} else if a.Status == "good" {
				a.Status = "work"
			}
		}
		if a.Status == "good" && !measured[id] {
			a.Status = "unmeasured"
		}
		out = append(out, a)
	}
	return out
}

/* ── the questions a visitor is left with ── */

// Asked is a question people have on a kind of site, and whether the pages answer it
type Asked struct {
	Q      string `json:"q"`
	Answer string `json:"answer"` // yes | no | unsure
	On     string `json:"on,omitempty"`
}

var (
	freeNow  = regexp.MustCompile(`(?i)\b(available (for|from|now)|open to|open for|taking on|hire me|work with me|freelanc\w+|looking for (work|a|my|new)|book(ing)? (me|projects|for)|accepting|seeking)\b`)
	daysRe   = regexp.MustCompile(`(?i)\b(\d+ ?(-|–|to) ?\d+|\d+|same|next) ?(business |working )?(day|hour)s?( delivery)?\b|\b(arrives|delivered|ships|dispatch\w*) (in|within|by|on|the)\b`)
	sendBack = regexp.MustCompile(`(?i)\b(returns?|refunds?|exchanges?|money.?back)\b`)
	carryRe  = regexp.MustCompile(`(?i)\b(shipping|delivery|deliveries|dispatch|postage)\b`)
	moneyTo  = regexp.MustCompile(`(?i)\b(where (your|the) money|your (gift|donation|money) (goes|pays|helps|will)|annual report|financials?|% of|impact report|every (dollar|pound|euro|naira)|provides?|funds)\b`)
	callRe   = regexp.MustCompile(`(?i)\b(call|book|reserve|reservations?|order)\b`)
	whenRe   = regexp.MustCompile(`(?i)\b(launch(ing|es)?|open(ing|s)?|coming|arriving|available|out|live) (in|on|this|early|late|next|spring|summer|autumn|fall|winter|q[1-4]|20\d\d|jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)`)
	ticketRe = regexp.MustCompile(`(?i)\b(tickets?|register|registration|rsvp|book (a |your )?(seat|place|spot)|sign up|buy)\b`)
	venueRe  = regexp.MustCompile(`(?i)\b(venue|location|online event|virtual|livestream|live stream|held (at|in)|hotel|hall|centre|center|arena|theatre|theater)\b`)
)

// asks answers, by code alone, the questions people have on this kind of site. "no" means we didn't
// see an answer on the pages we read
func (v *siteView) asks(kind string, g *Purpose, flaws []Issue) []Asked {
	first := func(id string) string {
		for _, f := range g.First {
			if f.ID == id {
				return map[string]string{"yes": "yes", "title": "yes", "no": "no"}[f.Answer]
			}
		}
		return ""
	}
	some := func(yes bool) string {
		if yes {
			return "yes"
		}
		return "no"
	}
	fine := func(id string) string {
		for _, i := range flaws {
			if i.ID == id {
				if i.Confidence == "low" {
					return ""
				}
				return "no"
			}
		}
		return "yes"
	}
	var out []Asked
	add := func(q, answer string) {
		if answer == "" {
			answer = "unsure"
		}
		out = append(out, Asked{Q: q, Answer: answer})
	}
	if !v.en {
		return nil
	}
	reachable := some(v.has("contact") || v.has("social"))
	switch kind {
	case "portfolio":
		add("What has this person made?", fine("W1"))
		add("What do they do best?", first("what"))
		add("Are they free to work?", some(v.says(freeNow)))
		add("How do I reach them?", reachable)
	case "software":
		add("What does it do?", first("what"))
		add("Is it for people like me?", first("who"))
		add("What does it cost?", some(v.has("price") || v.path(pricePath)))
		add("Who else uses it?", some(v.has("vouch")))
	case "store":
		add("What does delivery cost?", some(v.says(carryRe) || v.act(carryRe) != nil))
		add("When will it arrive?", some(v.says(daysRe)))
		add("Can I send it back?", some(v.says(sendBack) || v.act(sendBack) != nil))
		add("Is this shop real?", some(v.has("vouch") || v.has("address") || v.has("phone") || v.act(aboutRe) != nil || v.path(aboutPath)))
	case "local":
		add("Are you open now?", some(v.has("hours")))
		add("Where are you?", some(v.has("address")))
		add("How do I book or call?", some(v.has("phone") || v.act(callRe) != nil))
		add("What does it cost?", some(v.has("price") || v.act(menuRe) != nil))
	case "studio":
		add("What have they done for others?", fine("W1"))
		add("How did it go?", some(v.has("vouch") || v.says(resultRe)))
		add("Is it for someone like me?", first("who"))
		add("How do I start?", reachable)
	case "app":
		add("What does it do?", first("what"))
		add("Where do I get it?", some(v.has("app")))
		add("Do people like it?", some(v.has("vouch")))
	case "nonprofit":
		add("What do you actually do?", first("what"))
		add("Where does my money go?", some(v.says(moneyTo)))
		add("Who runs this?", some(v.act(aboutRe) != nil || v.path(aboutPath)))
		add("How do I help?", some(v.has("give")))
	case "blog":
		add("What is it about?", first("what"))
		add("Is it still going?", fine("W9"))
		add("How do I get the next one?", some(v.has("follow")))
	case "event":
		dates := v.any(func(s *Shape) bool { return len(s.Dates) > 0 }) || v.says(dayRe) || v.says(regexp.MustCompile(`(?i)\b\d{1,2}(st|nd|rd|th)?( ?[-–] ?\d{1,2})? (jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)|\b(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]* \d{1,2}\b`))
		add("When is it?", some(dates))
		add("Where is it?", some(v.has("address") || v.says(venueRe)))
		add("What does it cost?", some(v.has("price")))
		add("How do I get in?", some(v.act(ticketRe) != nil))
	case "prelaunch":
		add("What is it?", first("what"))
		add("When does it open?", some(v.says(whenRe)))
		add("How will I hear?", some(v.has("follow") || v.has("contact") || v.has("social")))
	case "linkhub", "personal":
		add("Who is this?", first("what"))
		add("How do I reach them?", reachable)
	}
	return out
}

/* ── what we read ── */

// PageRead is a page's words as we met them
type PageRead struct {
	Path   string `json:"path"`
	Title  string `json:"title"`
	Status int    `json:"status,omitempty"` // when it isn't a page that opened
	Words  int    `json:"words"`
	Lines  []Line `json:"lines"`
	Cut    bool   `json:"cut,omitempty"` // there was more
}

type Line struct {
	T string `json:"t"`
	L int    `json:"l,omitempty"` // 1 to 6: a heading. 7: a link or a button. 8: words only a screen reader hears
}

const linesShown, lettersShown = 70, 3500

func (d *diag) pagesRead() {
	var want []string // whatever we quote is shown, however far down the page it is
	each := func(is []Issue) {
		for _, i := range is {
			want = append(want, i.Quotes...)
		}
	}
	each(d.r.Issues)
	each(d.r.Possible)
	if d.r.Goal != nil {
		each(d.r.Goal.Found)
		for _, f := range d.r.Goal.First {
			want = append(want, f.Quote)
		}
	}
	for i := range d.in.Pages {
		l := &d.in.Pages[i]
		if l.SkipsRobots || l.Browser == nil || l.Browser.Problem != "" {
			continue
		}
		p := PageRead{Path: l.Path, Lines: []Line{}}
		if !l.Browser.OK() || l.Page == nil {
			p.Status = l.Browser.Status
			d.r.Read = append(d.r.Read, p)
			continue
		}
		p.Title, p.Words = l.Page.Title, l.Page.Words
		n, has := 0, map[string]bool{}
		quoted := func(t string) bool {
			for _, q := range want {
				if q != "" && strings.Contains(evened(t), evened(q)) {
					return true
				}
			}
			return false
		}
		put := func(t string, level int) {
			if t = strings.TrimSpace(t); t == "" || has[t] {
				return
			}
			if n > lettersShown || len(p.Lines) >= linesShown {
				if p.Cut = true; len(p.Lines) > linesShown+12 || !quoted(t) {
					return
				}
			}
			has[t] = true
			n += len(t)
			p.Lines = append(p.Lines, Line{clip(t, 320), level})
		}
		if s := l.Page.Shape; s != nil {
			for _, w := range s.Words {
				put(w.Text, w.Level)
			}
			for _, a := range s.Acts {
				if quoted(a.Text) {
					put(a.Text, 7)
				}
			}
			for _, r := range s.Rows {
				for _, x := range r.Pieces {
					if quoted(x.Name) {
						put(x.Name, 8)
					}
				}
			}
		}
		d.r.Read = append(d.r.Read, p)
	}
}

// evened is a text as it is compared: one kind of quote mark, one space, small letters
func evened(s string) string {
	s = strings.NewReplacer("“", "\"", "”", "\"", "’", "'", "‘", "'", " ", " ", "…", "").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// verified takes out every quote that isn't, word for word, on a page we read. What can't be shown
// isn't said
func (d *diag) verified() {
	var b strings.Builder
	for i := range d.in.Pages {
		p := d.in.Pages[i].Page
		if p == nil {
			continue
		}
		b.WriteString(p.Title + "\n" + p.Description + "\n")
		if s := p.Shape; s != nil {
			for _, w := range s.Words {
				b.WriteString(w.Text + "\n")
			}
			for _, a := range s.Acts {
				b.WriteString(a.Text + "\n" + a.Href + "\n")
			}
			b.WriteString(strings.Join(s.Tabs, "\n") + "\n")
			for _, r := range s.Rows {
				for _, x := range r.Pieces {
					b.WriteString(x.Shown + "\n" + x.Name + "\n" + x.Busy + "\n" + x.Src + "\n" + x.Href + "\n")
				}
			}
		}
	}
	for _, f := range d.in.Dead {
		b.WriteString(f.Text + "\n" + f.URL + "\n")
	}
	for _, f := range d.in.Files {
		b.WriteString(f.Text + "\n" + f.URL + "\n")
	}
	body := evened(b.String())
	there := func(q string) bool { return strings.Contains(body, evened(q)) }
	clean := func(is []Issue) {
		for i := range is {
			if is[i].ID == "W18" { // names of social sites, not words of the page
				continue
			}
			var keep []string
			for _, q := range is[i].Quotes {
				if there(q) {
					keep = append(keep, q)
				}
			}
			is[i].Quotes = keep
		}
	}
	clean(d.r.Issues)
	clean(d.r.Possible)
	if g := d.r.Goal; g != nil {
		clean(g.Found)
		for i := range g.First {
			if f := &g.First[i]; f.Quote != "" && !there(f.Quote) {
				f.Quote = ""
				if f.Answer == "yes" && f.ID != "next" {
					f.Answer = "unsure"
				}
			}
		}
	}
}

/* ── people's addresses, in a report anyone can open ── */

var (
	emailRe = regexp.MustCompile(`(?i)\b([a-z0-9])[a-z0-9._%+-]*@([a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,})\b`)
	phoneRe = regexp.MustCompile(`(\+\d[\d ().-]{2,5})[\d ().-]{5,12}(\d{2})\b`)
)

func masked(s string) string {
	if strings.Contains(s, "@") {
		s = emailRe.ReplaceAllString(s, "$1***@$2")
	}
	if strings.Contains(s, "+") {
		s = phoneRe.ReplaceAllString(s, "$1*** **$2")
	}
	return s
}

// mask hides emails and phone numbers in everything a public report shows
func (r *Report) mask() {
	all := func(is []Issue) {
		for i := range is {
			x := &is[i]
			for _, s := range []*string{&x.Title, &x.Text, &x.Why, &x.PromptAgent, &x.PromptBuilder, &x.FixedWhen} {
				*s = masked(*s)
			}
			for n := range x.Evidence {
				x.Evidence[n].Text = masked(x.Evidence[n].Text)
			}
			for n := range x.Own {
				x.Own[n].Text = masked(x.Own[n].Text)
			}
			for n := range x.Quotes {
				x.Quotes[n] = masked(x.Quotes[n])
			}
			for n := range x.Steps {
				x.Steps[n] = masked(x.Steps[n])
			}
		}
	}
	all(r.Issues)
	all(r.Possible)
	if g := r.Goal; g != nil {
		all(g.Found)
		g.Opening = masked(g.Opening)
		for i := range g.First {
			g.First[i].Quote = masked(g.First[i].Quote)
			if o := g.First[i].Own; o != nil {
				o.Text = masked(o.Text)
			}
		}
	}
	v := &r.Verdict
	v.Title, v.Text = masked(v.Title), masked(v.Text)
	for i := range v.Evidence {
		v.Evidence[i].Text = masked(v.Evidence[i].Text)
	}
	for i := range r.Read {
		p := &r.Read[i]
		p.Title = masked(p.Title)
		for n := range p.Lines {
			p.Lines[n].T = masked(p.Lines[n].T)
		}
	}
	for _, b := range r.Bots {
		if b.Page != nil {
			b.Page.Text, b.Page.Description, b.Page.Title = masked(b.Page.Text), masked(b.Page.Description), masked(b.Page.Title)
			for k, x := range b.Page.OG {
				b.Page.OG[k] = masked(x)
			}
		}
	}
}

/* ── addresses that open, with nobody's site behind them ── */

var walls = []struct {
	id string
	re *regexp.Regexp
}{
	{"parked", regexp.MustCompile(`(?i)\b(this domain (name )?(is|may be) (for sale|parked|available)|domain (is )?for sale|buy this domain|parked (free|domain|page)|domain parking|is parked (free|with)|hugedomains|make an offer on this domain|the domain .{3,60} is for sale|this domain has (recently )?been registered|future home of something quite cool)\b`)},
	{"suspended", regexp.MustCompile(`(?i)\b(account (has been )?suspended|this (site|website|account) (has been|is) (temporarily )?(suspended|disabled)|bandwidth limit exceeded)\b`)},
	{"listing", regexp.MustCompile(`(?i)^\W*index of /`)},
	{"server", regexp.MustCompile(`(?i)(welcome to nginx|apache2? (ubuntu|debian|centos|http server)? ?(default|test) page|^\W*it works!|iis windows server|^\W*iis\d*\W*$|test page for the (apache|nginx|http)|default web site page|plesk (obsidian|onyx)|there isn['’]t a github pages site here|web server['’]s default page|caddy works|cpanel.{0,20}default|site not (found|published) ?· ?)`)},
	{"region", regexp.MustCompile(`(?i)\b(not available in your (country|region|location)|unavailable in your (country|region|location)|(isn['’]t|is not) (available|accessible) (in|from) your (country|region|location)|blocked (in|from) your (country|region))\b`)},
	{"password", regexp.MustCompile(`(?i)(\benter (using|store using) password\b|\bthis (store|site|page|content|website) is password protected\b|\bprivate site\b.{0,80}\b(password|log ?in)\b|\bopening soon\b.{0,120}\bpassword\b)`)},
	{"maintenance", regexp.MustCompile(`(?i)\b(briefly unavailable for scheduled maintenance|(site|website|we are|we['’]re) (is )?(currently )?(down for|under(going)?|in) (scheduled |routine )?maintenance|maintenance mode)\b`)},
}

// wall names what stands at an address instead of a site: a parked name, a server's test page, a lock.
// Only short pages: a long one about parked domains is a site
func wall(l *Looked) string {
	if l == nil || l.Browser == nil {
		return ""
	}
	if l.Browser.Problem == "" && l.Browser.Status == 401 {
		return "password"
	}
	if l.Browser.Problem == "" && l.Browser.Status == 451 {
		return "region"
	}
	if l.Page == nil || l.Page.Words > 220 {
		return ""
	}
	if u, err := url.Parse(l.Browser.URL); err == nil && u.Path == "/password" && l.Browser.OK() {
		return "password" // Shopify's lock
	}
	for _, w := range walls {
		if w.re.MatchString(l.Page.Title) || w.re.MatchString(clip(l.Page.Text, 1500)) {
			return w.id
		}
	}
	return ""
}

var quietRe = regexp.MustCompile(`(?i)\b(porn|porno|xxx|hentai|escorts?|camgirls?|live sex|sex (cams?|videos?|shop|toys?)|nudes?|adult (videos?|content|entertainment|dating)|online casino|casino (games|bonus|online)|sports ?book|sports betting|bet(ting)? (online|site|tips|odds)|slots? (online|games)|free spins|onlyfans)\b`)

// quiet: adult and gambling sites get the technical checks and no opinion
func quiet(p *Page) bool {
	return p != nil && (quietRe.MatchString(p.Title) || len(quietRe.FindAllString(p.Description, 2)) > 0 && len(quietRe.FindAllString(p.Text, 4)) > 2)
}
