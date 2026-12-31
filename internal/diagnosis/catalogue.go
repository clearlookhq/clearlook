package diagnosis

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * THE REST OF WHAT A VISITOR WOULD NOTICE (W19 to W56)
 *   act       a contact hidden away · long or broken forms · booking
 *             and app buttons that lead elsewhere
 *   finish    pictures and links that aren't there · a builder's icon ·
 *             misspelled buttons · stand-ins · nothing changed in years
 *   first     stock headlines · a row of job titles · many equal buttons
 *   proof     what your part was · who runs it · privacy · stock photos
 *   find      a site too thin, copies, headings, descriptions, language
 *   outside   certificate, domain, email, GitHub
 *
 *   The rule for each: seen by code, quoted or counted, and silent
 *   whenever there is an ordinary reason for it.
 * ───────────────────────────────────────────────────────── */

// a photo by its name, and the stars, dots and blank squares that repeat on purpose
var photoRe = regexp.MustCompile(`(?i)\.(jpe?g|png|webp|avif)\b`)
var decorRe = regexp.MustCompile(`(?i)(star|border|frame|gradient|rating|pattern|texture|check|tick|bullet|arrow|dot|spacer|pixel|blank|transparent|1x1|bg|background|shape|line|divider|quote|icon|logo|badge|tag)s?([\W_\d]|$)|[?&/=_-](size|w|width|h)[=_-]?\d{1,2}([^\d]|$)|\b\d{1,2}x\d{1,2}\b`)

// one thing for sale. A list of them carries no price of its own
var itemPath = regexp.MustCompile(`(?i)^/([a-z]{2}(-[a-z]{2})?/)?(collections/[^/]+/)?(products?|item)/[^/]+/?$`)

var (
	aboutRe    = regexp.MustCompile(`(?i)\b(about( us| me)?|who we are|our (story|team|people|mission|history)|meet the (team|owner)|the team|company|leadership|founders?|my story)\b`)
	aboutPath  = regexp.MustCompile(`(?i)/(about|about-us|about-me|team|our-team|who-we-are|our-story|story|company|people|mission|history|leadership|board)([-/.]|$)`)
	legalRe    = regexp.MustCompile(`(?i)\b(privacy|terms( (of|and|&)|$)|legal( notice)?|imprint|impressum|cookie (policy|notice)|datenschutz|mentions l[ée]gales|politique de confidentialit|privacidad|privacidade|refund policy)`)
	legalPath  = regexp.MustCompile(`(?i)/[^/]*(privacy|terms|legal|imprint|impressum|cookie|datenschutz|privacidad|policies|policy)`)
	headlineRe = regexp.MustCompile(`(?i)^\W*(welcome( to (our|my|the|this) (new )?(website|site|web ?page|home ?page|blog|online (store|shop)|store|shop))?|(hello|hi)( there| world)?|home ?page|home|untitled|your (headline|title|text)|main (heading|title)|heading( 1)?|title)\W*$`)
	rolesRe    = regexp.MustCompile(`(?i)^\W*[\p{L} ./&+-]{3,30}(\s*[|/•·,–—]\s*[\p{L} .&+-]{3,30}){2,}\W*$`)
	roleSplit  = regexp.MustCompile(`\s*[|/•·,–—]\s*`)
	roleRe     = regexp.MustCompile(`(?i)\b(designer|developer|engineer|photographer|writer|artist|thinker|dreamer|maker|creator|entrepreneur|founder|strategist|coder|programmer|illustrator|animator|speaker|consultant|marketer|storyteller|freelancer|creative|director|architect|educator|editor|musician|filmmaker)\b`)
	partRe     = regexp.MustCompile(`(?i)\b(my (role|part|work|contribution|responsib\w+)|roles?\b|i (led|designed|built|worked|was|helped|created|developed|made|joined|redesigned|wrote|shot)|responsib\w+|we (designed|built|developed|created|helped|worked|led|partnered|crafted|delivered|made)|services?\b|scope|deliverables?|credits?|team|disciplines?|expertise|what we did|contributions?)\b`)
	resultRe   = regexp.MustCompile(`(?i)\b(results?|outcomes?|impact|increas\w+|grew|growth|reduc\w+|rais\w+|saved|launched|award\w*|improv\w+|doubled|tripled|featured|shipped)\b|\d+ ?%|\b\d+(\.\d+)?x\b`)
	missingRe  = regexp.MustCompile(`(?i)^\W*((error )?404\b.*|(the |this |sorry,? )*(page|site|content) (was |is |could ?n[o']t be |can ?n[o']t be |cannot be )?(not found|found|doesn['’]?t exist|does not exist|isn['’]?t here|no longer exists?|unavailable)|not found|nothing (was )?found( here)?|(oops|whoops)\W.*(not found|can['’]?t find|couldn['’]?t find).*|we (can['’]?t|couldn['’]?t) find (that|this|the) page.*)\W*$`)
	stockPic   = regexp.MustCompile(`(?i)(images\.unsplash\.com|images\.pexels\.com|cdn\.pixabay\.com|(^|[/_-])(shutterstock|istock(photo)?|adobestock|gettyimages|depositphotos|dreamstime|pexels|unsplash|freepik|pixabay)([-_]|\d))`)
	whatsRe    = regexp.MustCompile(`(?i)^https?://(wa\.me|api\.whatsapp\.com|chat\.whatsapp\.com|m\.me|t\.me|www\.messenger\.com|line\.me|(www\.)?whatsapp\.com)/|^whatsapp:|^sms:`)
	whatsTLD   = regexp.MustCompile(`(?i)\.(ng|ke|gh|za|ug|tz|rw|zm|zw|cm|ci|sn|in|id|pk|bd|lk|my|sg|br|mx|co|ar|pe|cl|ec|ae|sa|eg|ma|tr|es|it|il)$`)
	whatsCall  = regexp.MustCompile(`^\W*(\+|00)\W*(234|254|233|27|256|255|250|260|263|237|225|221|91|62|92|880|94|60|65|55|52|57|54|51|56|593|971|966|20|212|90|34|39|972)`)
	seriesRe   = regexp.MustCompile(`(?i)^\W*(project|item|product|service|title|image|testimonial|team member|member name|case study|constructing|post title|feature title|card|slide|client|name|proyecto|projet|projeto|projekt)(?: (?:name|title|here))?\s*#?\s*0*(\d{1,3})\W*$`)
	soonAny    = regexp.MustCompile(`(?i)^\W*(coming (very )?soon|under construction|work in progress|wip|tbd|tba|to be announced|bient[oô]t( disponible)?|[aà] venir|en construction|en cours de (construction|r[ée]alisation)|pr[oó]ximamente|muy pronto|en construcci[oó]n|em breve|em constru[cç][aã]o|demn[aä]chst|in arbeit|im aufbau|in k[uü]rze|in costruzione|prossimamente|binnenkort)( verf[uü]gbar)?\W*$`)
	jargonRe   = regexp.MustCompile(`(?i)\b(composable|headless|orchestrat\w+|omni-?channel|synerg\w+|paradigm|holistic|end-to-end|next-gen(eration)?|cutting-edge|best-in-class|world-class|turnkey|hyper-?\w+|disrupt\w+|revolutioni[sz]\w+|transformative|mission-critical|value-add(ed)?|low-code|verticali[sz]ed|seamless(ly)?|frictionless|leverag\w+|empower\w*|unlock\w*|supercharge\w*|robust|scalable|agentic|ecosystems?|solutions?|stakeholders?|bespoke|innovative|state-of-the-art)\b`)
	prodLD     = []string{"Product", "ProductGroup", "Offer", "AggregateOffer"}
	postLD     = []string{"Article", "BlogPosting", "NewsArticle", "TechArticle", "Report", "ScholarlyArticle", "SocialMediaPosting"}
	eventRe    = regexp.MustCompile(`(?i)event|festival`)
	builderPic = regexp.MustCompile(`(?i)(wix\.com/favicon|static\.parastorage\.com/client/pfavico|squarespace\.com/universal/default-favicon|framer(usercontent)?\.com/.*default-favicon|website-files\.com/img/favicon|webflow\.com/img/favicon|w-logo-blue(-white-bg)?\.png|/vite\.svg|lovable\.dev/favicon|cdn\.gpteng\.co|/favicon\.ico\?.*vercel)`)
	builderIs  = map[string]string{"wix": "Wix", "parastorage": "Wix", "squarespace": "Squarespace", "framer": "Framer", "website-files": "Webflow", "webflow": "Webflow", "w-logo": "WordPress", "vite.svg": "Vite", "lovable": "Lovable", "gpteng": "Lovable"}
)

// misspelled: slips people make in headings and buttons. Only words that are never right
var misspelled = map[string]string{
	"contcat": "contact", "conatct": "contact", "contatc": "contact", "cotact": "contact", "contct": "contact", "abuot": "about", "aobut": "about", "portfoilo": "portfolio", "porfolio": "portfolio", "portoflio": "portfolio", "portfolo": "portfolio",
	"servies": "services", "serivces": "services", "sevices": "services", "servcies": "services", "prodcuts": "products", "prodcut": "product", "porducts": "products", "pricng": "pricing", "princing": "pricing", "recieve": "receive", "recieved": "received",
	"seperate": "separate", "seperately": "separately", "definately": "definitely", "occured": "occurred", "succesful": "successful", "successfull": "successful", "succesfully": "successfully", "sucess": "success", "accomodation": "accommodation", "accomodate": "accommodate",
	"experiance": "experience", "expereince": "experience", "expirience": "experience", "exprience": "experience", "bussiness": "business", "buisness": "business", "busines": "business", "enviroment": "environment", "goverment": "government", "managment": "management",
	"develpoment": "development", "developement": "development", "devlopment": "development", "desing": "design", "desinger": "designer", "desinged": "designed", "dowload": "download", "donwload": "download", "downlaod": "download", "subcribe": "subscribe", "suscribe": "subscribe", "subsribe": "subscribe",
	"testimonals": "testimonials", "testimonies": "", "tesimonials": "testimonials", "gaurantee": "guarantee", "guarentee": "guarantee", "garantee": "guarantee", "maintainance": "maintenance", "maintenence": "maintenance", "questons": "questions", "quesitons": "questions", "freqently": "frequently", "frequenty": "frequently",
	"calender": "calendar", "adress": "address", "addres": "address", "proffesional": "professional", "profesional": "professional", "professionel": "professional", "recomended": "recommended", "reccomended": "recommended", "reccommended": "recommended", "untill": "until", "wich": "which", "teh": "the", "thier": "their", "becuase": "because",
	"avaliable": "available", "availible": "available", "avialable": "available", "begining": "beginning", "comming": "coming", "custmer": "customer", "cusotmer": "customer", "costumers": "", "delivey": "delivery", "deilvery": "delivery", "shiping": "shipping", "shippping": "shipping", "refrence": "reference", "tommorow": "tomorrow", "tommorrow": "tomorrow",
	"welcom": "welcome", "wellcome": "welcome", "knowlege": "knowledge", "lisence": "license", "liscense": "license", "persue": "pursue", "priviledge": "privilege", "reasearch": "research", "strenght": "strength", "technolgy": "technology", "techology": "technology", "vist": "visit", "regsiter": "register", "registeration": "registration",
}

var tongues = map[string]*regexp.Regexp{
	"en": regexp.MustCompile(`(?i)\b(the|and|of|with|your|for|that|this|are|from|have|will)\b`),
	"fr": regexp.MustCompile(`(?i)\b(les|des|une|vous|nous|pour|avec|dans|est|votre|notre|qui|sur)\b`),
	"es": regexp.MustCompile(`(?i)\b(los|las|una|para|con|por|nuestro|nuestra|más|como|del|tu|está)\b`),
	"pt": regexp.MustCompile(`(?i)\b(os|uma|para|com|não|você|nosso|nossa|mais|são|seu|dos|das)\b`),
	"de": regexp.MustCompile(`(?i)\b(und|der|die|das|mit|für|ist|wir|sie|ein|eine|auf|nicht)\b`),
	"it": regexp.MustCompile(`(?i)\b(il|gli|una|per|con|che|sono|della|nostro|nostra|più|delle)\b`),
	"nl": regexp.MustCompile(`(?i)\b(het|een|van|voor|met|zijn|onze|wij|niet|ook|jouw|bij)\b`),
}
var tongueName = map[string]string{"en": "English", "fr": "French", "es": "Spanish", "pt": "Portuguese", "de": "German", "it": "Italian", "nl": "Dutch"}

// tongue is the language most of the words are in, when one is far ahead; "" = can't say
func tongue(text string) string {
	if len(text) > 12_000 {
		text = strings.ToValidUTF8(text[:12_000], "")
	}
	n := countWords(text)
	if n < 80 {
		return ""
	}
	best, top, second := "", 0.0, 0.0
	for id, re := range tongues {
		x := float64(len(re.FindAllStringIndex(text, -1))) / float64(n)
		if x > top {
			best, top, second = id, x, top
		} else if x > second {
			second = x
		}
	}
	if top < 0.08 || top < 2*second {
		return ""
	}
	return best
}

func pathOf(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	return cleanPath(u.Path)
}

func (d *diag) more(v *siteView, g *Purpose, kind, found string, reach bool, say sayer) {
	in, home := d.in, v.home.Page.Shape
	is := func(kinds ...string) bool { return contains(kinds, kind) }
	// the first screen: from the opening to the next heading
	lead := opening(home)
	until := len(home.Words)
	if len(lead) > 0 {
		past := false
		for i, w := range home.Words {
			if past && (w.Level > 0 || w.In == "footer") {
				until = i
				break
			}
			past = past || w == lead[0]
		}
	}

	/* ── act ── */
	if is("portfolio", "studio", "local", "nonprofit") && v.found["contact"] && v.opened > 1 {
		here := home.Email != "" || home.Phone != "" || home.Form || len(home.Social) > 0
		for _, a := range home.Acts {
			here = here || contactRe.MatchString(a.Text) || regexp.MustCompile(`(?i)/(contact|hire|get-in-touch|book)`).MatchString(a.Href)
		}
		if !here {
			for _, l := range v.pages {
				if l.Path != "/" && contains(signals(l.Page), "contact") {
					say("W19", "", "medium", []string{l.Path}, nil, nil, Fact{"The first way to reach you we met is on " + l.Path + ", and nothing on the homepage names it", SrcCheck})
					break
				}
			}
		}
	}
	for _, l := range v.pages {
		long, dead := Form{}, false
		for _, f := range l.Page.Shape.Forms {
			if f.Message && f.Fields >= 8 && f.Fields > long.Fields {
				long = f
			}
			dead = dead || f.Message && f.Fields >= 2 && !f.Button
		}
		if dead {
			say("W20", "button", "medium", []string{l.Path}, nil, nil, Fact{"A form with nothing to press on " + pageName(l.Path), SrcCheck})
			break
		}
		if long.Fields > 0 && !is("nonprofit", "event") {
			say("W20", "", "high", []string{l.Path}, vars{"n": fmt.Sprint(long.Fields)}, nil, Fact{fmt.Sprintf("%d fields on %s", long.Fields, pageName(l.Path)), SrcCheck})
			break
		}
	}
	if kind == "local" {
		for _, a := range v.acts {
			u, err := url.Parse(a.Href)
			if err != nil || u.Host == "" || sameSite(u.Host, in.Host) || !regexp.MustCompile(`(?i)\b(book|reserve|order)\b`).MatchString(a.Text) || countWords(a.Text) > 5 || whatsRe.MatchString(a.Href) {
				continue
			}
			to := bare(strings.ToLower(u.Hostname()))
			if strings.Contains(strings.ToLower(a.Text), strings.SplitN(to, ".", 2)[0]) {
				continue // "Book on OpenTable" says where it goes
			}
			say("W26", "", "low", []string{a.On}, vars{"quote": "“" + a.Text + "”", "to": to}, []string{a.Text}, Fact{"“" + a.Text + "” opens " + to, SrcCheck})
			break
		}
	}
	if is("local", "store") {
		phone := ""
		chat := v.links(whatsRe) || v.says(regexp.MustCompile(`(?i)whats ?app`))
		for _, l := range v.pages {
			phone = either(phone, l.Page.Shape.Phone)
		}
		if !chat && phone != "" && (whatsTLD.MatchString(hostOnly(in.Host)) || whatsCall.MatchString(phone)) {
			say("W27", "", "low", []string{"/"}, nil, nil, Fact{"No WhatsApp or chat link on " + v.read(), SrcCheck})
		}
	}
	for _, a := range v.acts {
		if to := emptyBadge(a.Href); to != "" {
			say("W28", "", "high", []string{a.On}, vars{"store": to, "quote": "“" + either(a.Text, to) + "”"}, nil, Fact{"A button opens " + clip(a.Href, 100), SrcCheck})
			break
		}
	}

	/* ── finish ── */
	var pics, links []File
	for _, f := range in.Files {
		switch {
		case f.Missing && f.Kind == "page":
			links = append(links, f)
		case f.Missing:
			pics = append(pics, f)
		}
	}
	onPages := func(fs []File) (out []string) {
		for _, f := range fs {
			if !contains(out, f.On) {
				out = append(out, f.On)
			}
		}
		return
	}
	if len(pics) > 0 {
		var ev []Fact
		for _, f := range pics[:min(len(pics), 5)] {
			ev = append(ev, Fact{clip(f.URL, 110) + " answers “not found”", SrcCheck})
		}
		say("W21", "", "high", onPages(pics), vars{"n": fmt.Sprint(len(pics)), "pictures": map[bool]string{true: "picture doesn't", false: "pictures don't"}[len(pics) == 1]}, nil, ev...)
	}
	if len(links) > 0 {
		var names []string
		var ev []Fact
		for _, f := range links {
			names = append(names, f.Text)
			ev = append(ev, Fact{"“" + clip(f.Text, 60) + "” opens " + pathOf(f.URL) + ", which answers “not found”", SrcCheck})
		}
		say("W22", "", "high", onPages(links), vars{"n": fmt.Sprint(len(links)), "quotes": quotes(names, 3), "links": map[bool]string{true: "link on your homepage opens", false: "links on your homepage open"}[len(links) == 1]}, names[:min(len(names), 6)], ev[:min(len(ev), 6)]...)
	}
	if icon := v.home.Page.Icon; builderPic.MatchString(icon) {
		who := "the builder"
		for k, name := range builderIs {
			if strings.Contains(strings.ToLower(icon), k) {
				who = name
			}
		}
		say("W23", "", "high", []string{"/"}, vars{"who": who}, nil, Fact{"The icon is " + clip(icon, 100), SrcCheck})
	}
	if v.en {
		var wrong, right []string
		var pages []string
		look := func(t, on string) {
			for _, w := range strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return r < 'a' || r > 'z' }) {
				if fix := misspelled[w]; fix != "" && !contains(wrong, w) {
					wrong, right = append(wrong, w), append(right, fix)
					if !contains(pages, on) {
						pages = append(pages, on)
					}
				}
			}
		}
		for _, l := range v.pages {
			if writtenRe.MatchString(l.Path) {
				continue
			}
			for _, w := range l.Page.Shape.Words {
				if w.Level > 0 {
					look(w.Text, l.Path)
				}
			}
			for _, a := range l.Page.Shape.Acts {
				if a.Button || a.In != "" {
					look(a.Text, l.Path)
				}
			}
		}
		if len(wrong) > 0 {
			say("W24", "", "high", pages, vars{"quotes": quotes(wrong, 3), "right": quotes(right, 3)}, wrong[:min(len(wrong), 6)], Fact{"In a heading or a button: " + quotes(wrong, 6), SrcCheck})
		}
	}
	if w := in.Web; w != nil && w.Moved != "" && w.Last != "" {
		last, e1 := time.Parse("2006-01", w.Moved)
		seen, e2 := time.Parse("2006-01", w.Last)
		if e1 == nil && e2 == nil && in.Now.Sub(last) > 3*365*24*time.Hour && in.Now.Sub(seen) < 2*365*24*time.Hour && seen.Sub(last) > 2*365*24*time.Hour {
			say("W25", "", "medium", []string{"/"}, vars{"when": last.Format("January 2006")}, nil, Fact{"The Wayback Machine has had the same homepage since " + last.Format("January 2006"), SrcCheck})
		}
	}
	for _, l := range v.pages {
		hit := false
		for _, r := range l.Page.Shape.Rows {
			same, said := map[string]int{}, map[string]bool{}
			for _, p := range r.Pieces {
				if p.Src != "" && photoRe.MatchString(p.Src) && !decorRe.MatchString(p.Src) && !logoRe.MatchString(p.Src+" "+p.Name) && countWords(p.Shown) >= 3 {
					same[p.Src]++
					said[p.Shown] = true
				}
			}
			for src, n := range same {
				// a row repeated to make it slide shows the same words again: that isn't this
				if n >= 3 && n*3 >= len(r.Pieces)*2 && len(said) >= n && !hit {
					hit = true
					say("W38", "", "low", []string{l.Path}, vars{"n": fmt.Sprint(n)}, nil, Fact{fmt.Sprintf("%d items in a row use %s", n, clip(src, 90)), SrcCheck})
				}
			}
		}
		if hit {
			break
		}
	}
	stand, soon := map[string][]string{}, []string{}
	standOn, soonOn := "", ""
	for _, l := range v.pages {
		if writtenRe.MatchString(l.Path) {
			continue
		}
		by, here := map[string][]string{}, []string{}
		ws := l.Page.Shape.Words
		for i, w := range ws {
			if m := seriesRe.FindStringSubmatch(w.Text); m != nil && (i+1 == len(ws) || countWords(ws[i+1].Text) < 15) {
				k := strings.ToLower(m[1])
				if !contains(by[k], w.Text) {
					by[k] = append(by[k], w.Text)
				}
			}
			if w.In != "nav" && w.In != "footer" && soonAny.MatchString(w.Text) {
				here = append(here, w.Text)
			}
		}
		for k, xs := range by {
			if len(xs) >= 3 && len(stand) == 0 {
				stand[k], standOn = xs, l.Path
			}
		}
		if len(here) >= 3 && len(here) > len(soon) {
			soon, soonOn = here, l.Path
		}
	}
	for _, xs := range stand {
		if !is("portfolio", "studio") || !d.work1(v, kind) {
			say("W39", "", "high", []string{standOn}, vars{"n": fmt.Sprint(len(xs)), "quotes": quotes(xs, 3)}, xs[:min(len(xs), 6)], Fact{"In a row on " + pageName(standOn) + ": " + quotes(xs, 5), SrcCheck})
		}
	}
	if len(soon) > 0 && !is("prelaunch") && !(is("portfolio", "studio") && d.work1(v, kind)) {
		say("W40", "", map[bool]string{true: "low", false: "medium"}[is("store", "software", "app")], []string{soonOn}, vars{"n": fmt.Sprint(len(soon)), "quote": "“" + soon[0] + "”"}, soon[:1], Fact{fmt.Sprintf("“%s” %d times on %s", soon[0], len(soon), pageName(soonOn)), SrcCheck})
	}

	/* ── first words ── */
	if v.en {
		for _, w := range home.Words {
			if w.Level == 1 && w.In != "nav" && w.In != "footer" {
				if headlineRe.MatchString(w.Text) {
					say("W33", "", "high", []string{"/"}, vars{"quote": "“" + clip(w.Text, 80) + "”"}, []string{w.Text}, Fact{"The main heading is “" + clip(w.Text, 80) + "”", SrcCheck})
				}
				break
			}
		}
		if kind == "portfolio" {
			for _, w := range lead {
				if !rolesRe.MatchString(w.Text) || forRe.MatchString(w.Text) {
					continue
				}
				n := 0
				parts := roleSplit.Split(w.Text, -1)
				for _, p := range parts {
					if roleRe.MatchString(p) {
						n++
					}
				}
				if n >= 3 {
					say("W34", "", "medium", []string{"/"}, vars{"quote": "“" + clip(w.Text, 100) + "”", "n": fmt.Sprint(n)}, []string{clip(w.Text, 100)}, Fact{"The opening line is “" + clip(w.Text, 100) + "”", SrcCheck})
					break
				}
			}
		}
		if is("software", "app", "studio", "nonprofit") {
			looks := map[string][]string{}
			main, clear := "", false
			for _, a := range home.Acts {
				if !a.Button || a.In == "nav" || a.In == "footer" || a.In == "header" || a.At > until || a.Text == "" || a.Look == "" {
					continue
				}
				if t := looks[a.Look]; !contains(t, a.Text) && countWords(a.Text) >= 2 && a.Href != "" {
					looks[a.Look] = append(t, a.Text)
				}
				if vagueRe.MatchString(a.Text) {
					main = either(main, a.Text)
				} else {
					clear = true
				}
			}
			for _, xs := range looks {
				if len(xs) >= 4 && len(xs) <= 8 {
					say("W35", "", "medium", []string{"/"}, vars{"n": fmt.Sprint(len(xs)), "quotes": quotes(xs, 4)}, xs[:min(len(xs), 6)], Fact{"Buttons that look the same before the second heading: " + quotes(xs, 6), SrcCheck})
					break
				}
			}
			if main != "" && !clear {
				say("W36", "", "medium", []string{"/"}, vars{"quote": "“" + main + "”"}, []string{main}, Fact{"The first button says “" + main + "”", SrcCheck})
			}
		}
		if is("software", "studio") && len(lead) > 0 {
			for _, w := range lead[:min(len(lead), 3)] {
				var got []string
				for _, m := range jargonRe.FindAllString(w.Text, -1) {
					if m = strings.ToLower(m); !contains(got, m) {
						got = append(got, m)
					}
				}
				if len(got) >= 3 && d.in.Reading != nil && d.in.Reading.Words == "plain" {
					break // the people it is for use these words
				}
				if len(got) >= 3 {
					conf := "low"
					if d.in.Reading != nil && d.in.Reading.Words == "insider" {
						conf = "medium"
					}
					say("W37", "", conf, []string{"/"}, vars{"quote": "“" + clip(w.Text, 110) + "”", "words": quotes(got, 3)}, got, Fact{"In the opening: “" + clip(w.Text, 140) + "”", SrcCheck})
					break
				}
			}
		}
	}

	/* ── proof ── */
	if is("portfolio", "studio") && v.en {
		n, part, result := 0, false, false
		var pages []string
		for _, l := range v.pages {
			if !workPath.MatchString(l.Path) || l.Page.Words < 60 {
				continue
			}
			n++
			pages = append(pages, l.Path)
			var b strings.Builder
			for _, w := range l.Page.Shape.Words {
				if w.In == "" {
					b.WriteString(w.Text + "\n")
				}
			}
			part, result = part || partRe.MatchString(b.String()), result || resultRe.MatchString(b.String())
		}
		switch {
		case n >= 2 && !part && !result:
			say("W29", "", "medium", pages, vars{"n": fmt.Sprint(n)}, nil, Fact{fmt.Sprintf("Read for words like role, I built, result and impact on %d pages", n), SrcCheck})
		case n >= 3 && !result:
			say("W29", "result", "low", pages, vars{"n": fmt.Sprint(n)}, nil, Fact{fmt.Sprintf("Read for words like result, impact and grew on %d pages", n), SrcCheck})
		}
	}
	says := func(re, path *regexp.Regexp) bool {
		if v.act(re) != nil || v.path(path) {
			return true
		}
		for _, l := range v.pages {
			for _, w := range l.Page.Shape.Words {
				if w.Level > 0 && re.MatchString(w.Text) {
					return true
				}
			}
		}
		return false
	}
	if v.en && v.opened > 1 {
		if is("studio", "store", "nonprofit", "software") && !says(aboutRe, aboutPath) {
			say("W30", "", found, nil, nil, nil)
		}
		if is("store", "software", "app", "nonprofit") && !says(legalRe, legalPath) {
			say("W31", "", found, nil, vars{"what": map[bool]string{true: "a privacy page, terms or a refund policy", false: "a privacy page or terms"}[kind == "store"]}, nil)
		}
	}
	for _, p := range home.Pics { // the first picture of any size: the logo is mostly an svg, or says so
		if p.Src == "" || p.Film || p.In == "nav" || p.In == "footer" || strings.Contains(p.Src, ".svg") || logoRe.MatchString(p.Src+" "+p.Alt) {
			continue
		}
		if m := stockPic.FindString(p.Src); m != "" && !is("blog") {
			lib := strings.Trim(strings.ToLower(m), "/_-0123456789")
			name := "a stock library"
			for k, n := range map[string]string{"unsplash": "Unsplash", "pexels": "Pexels", "pixabay": "Pixabay", "shutterstock": "Shutterstock", "istock": "iStock", "adobestock": "Adobe Stock", "gettyimages": "Getty Images", "freepik": "Freepik"} {
				if strings.Contains(lib, k) {
					name = n
				}
			}
			say("W32", "", "medium", []string{"/"}, vars{"library": name}, nil, Fact{"The first picture is " + clip(p.Src, 110), SrcCheck})
		}
		break
	}

	/* ── being found ── */
	if v.opened == 1 && len(v.paths) <= 2 && v.home.Page.Words < 200 && !is("linkhub", "prelaunch") {
		say("W41", "", "medium", []string{"/"}, vars{"words": commas(v.home.Page.Words)}, nil, Fact{commas(v.home.Page.Words) + " words on one page, and no other page linked", SrcCheck})
	}
	var gone, bareH, hops []string
	var tag string
	pictures, silent := 0, 0
	for _, l := range v.pages {
		p := l.Page
		h := strings.Join(p.H1, " ")
		if l.Path != "/" && p.Words < 150 && (missingRe.MatchString(h) || missingRe.MatchString(p.Title)) {
			gone = append(gone, l.Path)
			tag = either(h, p.Title)
			continue
		}
		if len(p.H1) == 0 && !p.Shape.H1Pic && len(p.Shape.Words) >= 5 && p.Words >= 80 {
			bareH = append(bareH, l.Path)
		}
		for _, x := range p.Shape.Pics {
			if !x.Film {
				if pictures++; x.NoAlt {
					silent++
				}
			}
		}
		if n := len(l.Browser.Chain) - 1; n >= 3 && l.Path != "/" {
			hops = append(hops, l.Path)
		}
	}
	if len(gone) > 0 {
		say("W49", "", "high", gone, vars{"quote": "“" + clip(tag, 80) + "”"}, nil, Fact{pagesText(gone) + " shows “" + clip(tag, 80) + "” and answers 200, which means fine", SrcCheck})
	}
	if len(bareH) > 0 {
		say("W43", "", "high", bareH, nil, nil, Fact{"No main heading (H1) on " + pagesText(bareH), SrcCheck})
	}
	if silent >= 5 && silent*2 >= pictures {
		say("W45", "", "high", nil, vars{"n": fmt.Sprint(silent), "all": fmt.Sprint(pictures)}, nil, Fact{fmt.Sprintf("%d of %d pictures have no alt text at all", silent, pictures), SrcCheck})
	}
	if len(hops) > 0 {
		say("W47", "", "high", hops, vars{"n": fmt.Sprint(len(d.look[hops[0]].Browser.Chain) - 1)}, nil, Fact{fmt.Sprintf("%d redirects before %s opens", len(d.look[hops[0]].Browser.Chain)-1, hops[0]), SrcCheck})
	}
	if same := copies(v.pages, gone); len(same) > 0 {
		say("W42", "", "medium", same, vars{"n": fmt.Sprint(len(same))}, nil, Fact{"Nearly the same words on " + pagesText(same), SrcCheck})
	}
	if lang := home.Lang; len(lang) >= 2 {
		if t := tongue(v.homeText()); t != "" && t != lang[:2] && tongueName[lang[:2]] != "" {
			say("W46", "", "high", []string{"/"}, vars{"is": tongueName[t], "says": tongueName[lang[:2]], "code": t}, nil, Fact{"The page says lang=“" + clip(lang, 12) + "”, and its words are " + tongueName[t], SrcCheck})
		}
	}
	d.marked(v, kind, say)

	/* ── seen from outside ── */
	if c := v.home.Browser; !c.CertTo.IsZero() && c.CertTo.Sub(c.CertFrom) > 30*24*time.Hour {
		if n := days(in.Now, c.CertTo); n >= 0 && n < 10 {
			say("W50", "", "high", []string{"/"}, vars{"left": inDays(n)}, nil, Fact{"The certificate runs out on " + c.CertTo.UTC().Format("2 January 2006"), SrcCheck})
		}
	}
	if !in.Ends.IsZero() {
		if n := days(in.Now, in.Ends); n >= 0 && n < 30 {
			say("W51", "", "medium", nil, vars{"left": inDays(n)}, nil, Fact{"The registry says the domain runs out on " + in.Ends.UTC().Format("2 January 2006"), SrcCheck})
		}
	}
	if m := in.Mail; m != nil && m.Takes && !(m.SPF && m.DMARC) && is("software", "studio", "store", "local", "nonprofit", "app", "event") {
		var miss []string
		if !m.SPF {
			miss = append(miss, "SPF")
		}
		if !m.DMARC {
			miss = append(miss, "DMARC")
		}
		say("W52", map[bool]string{true: "dmarc"}[m.SPF], "high", nil, vars{"records": list(miss), "record": map[bool]string{true: "record", false: "records"}[len(miss) == 1]}, nil, Fact{"No " + list(miss) + " in the domain's DNS", SrcCheck})
	}
	if w := in.Web; w != nil && w.GitHub != "" && !w.GitHubBack && is("portfolio", "personal") {
		say("W53", "", "high", nil, vars{"name": w.GitHub}, nil, Fact{"github.com/" + w.GitHub + " names no website, or another one", SrcCheck})
	}
	var heavy *File
	for i := range in.Files {
		if f := &in.Files[i]; !f.Missing && f.Kind != "page" && (heavy == nil || f.Bytes > heavy.Bytes) {
			heavy = f
		}
	}
	if heavy != nil {
		what := map[string]string{"film": "film that plays by itself", "picture": "picture"}[heavy.Kind]
		say("W54", "", "high", []string{heavy.On}, vars{"size": megabytes(heavy.Bytes), "what": what}, nil, Fact{clip(heavy.URL, 110) + " weighs " + megabytes(heavy.Bytes), SrcCheck})
	}

	/* ── kinds of their own ── */
	if kind == "event" {
		newest := ""
		for _, l := range v.pages {
			for _, x := range append(append([]string{}, l.Page.Shape.Dates...), l.Page.Starts...) {
				if x > newest {
					newest = x
				}
			}
		}
		if at, err := time.Parse("2006-01-02", newest); err == nil && in.Now.Sub(at) > 3*24*time.Hour {
			say("W55", "", "medium", nil, vars{"when": at.Format("2 January 2006")}, nil, Fact{"The latest date on the site is " + at.Format("2 January 2006"), SrcCheck})
		}
	}
	if kind == "prelaunch" && !home.Signup && !home.Form && home.Email == "" && !v.has("social") {
		say("W56", "", found, []string{"/"}, nil, nil)
	}
}

func inDays(n int) string {
	switch n {
	case 0:
		return "today"
	case 1:
		return "in a day"
	}
	return fmt.Sprintf("in %d days", n)
}

// work1 says whether the work itself was already found wanting: one finding for one thing
func (d *diag) work1(v *siteView, kind string) (yes bool) {
	d.work(v, kind, func(id, variant, conf string, _ []string, _ vars, _ []string, _ ...Fact) {
		yes = yes || variant == "waiting"
	})
	return yes
}

// emptyBadge names the store when a link opens its front page instead of an app
func emptyBadge(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	p := strings.Trim(u.Path, "/")
	switch h := strings.ToLower(u.Hostname()); {
	case (h == "apps.apple.com" || h == "itunes.apple.com") && !regexp.MustCompile(`(?i)(^|/)(app|id\d+|developer|story|bundle|apps-bundle)`).MatchString(p) && u.Query().Get("id") == "":
		return "the App Store"
	case (h == "www.apple.com" || h == "apple.com") && regexp.MustCompile(`(?i)^([a-z]{2}/)?(app-store|ios/app-store)$`).MatchString(p):
		return "the App Store"
	case h == "play.google.com" && (p == "" || p == "store" || p == "store/apps" || p == "store/games"):
		return "Google Play"
	}
	return ""
}

// copies is the largest set of three or more pages that say nearly the same thing. What the homepage
// says too (menus, drawers, the footer) is the site's, not the page's
func copies(pages []*Looked, not []string) []string {
	var best []string
	home, own := map[string]bool{}, map[string][]uint32{}
	for _, l := range pages {
		if l.Path == "/" {
			for _, w := range l.Page.Shape.Words {
				home[evened(w.Text)] = true
			}
		}
	}
	for _, l := range pages {
		var ws []Words
		for _, w := range l.Page.Shape.Words {
			if !home[evened(w.Text)] {
				ws = append(ws, w)
			}
		}
		own[l.Path] = sketch(ws)
	}
	for i, a := range pages {
		if contains(not, a.Path) || a.Page.NoIndex != "" || writtenRe.MatchString(a.Path) || goodsPath.MatchString(a.Path) || langRe.MatchString(a.Path+"/") {
			continue
		}
		set, where := []string{a.Path}, map[string]bool{cleanPath(pathOf(a.URL)): true}
		for _, b := range pages[i+1:] {
			at := cleanPath(pathOf(b.Browser.URL))
			if contains(not, b.Path) || b.Page.NoIndex != "" || where[at] || writtenRe.MatchString(b.Path) || goodsPath.MatchString(b.Path) || langRe.MatchString(b.Path+"/") {
				continue // the same page under two addresses is another matter
			}
			if c := pathOf(b.Page.Canonical); b.Page.Canonical != "" && c != cleanPath(b.Path) {
				continue
			}
			if alike(own[a.Path], own[b.Path]) >= 0.85 {
				set, where[at] = append(set, b.Path), true
			}
		}
		if len(set) >= 3 && len(set) > len(best) {
			best = set
		}
	}
	sort.Strings(best)
	return best
}

// marked: details a search engine reads, for the kinds it shows more of
func (d *diag) marked(v *siteView, kind string, say sayer) {
	any := func(ts []string) bool {
		for _, t := range ts {
			if v.ld[t] {
				return true
			}
		}
		return false
	}
	n := func(re *regexp.Regexp) (ps []string) {
		for _, l := range v.pages {
			if re.MatchString(l.Path) {
				ps = append(ps, l.Path)
			}
		}
		return
	}
	var what, gets string
	var pages []string
	switch kind {
	case "local":
		for t := range v.ld {
			if localType(t) || t == "FoodEstablishment" || t == "Organization" && v.home.Page.Local {
				return
			}
		}
		if v.home.Page.Local { // G4 says it
			return
		}
		what, gets, pages = "your hours and address", "show them beside your name", []string{"/"}
	case "store":
		if pages = n(itemPath); len(pages) == 0 || any(prodLD) {
			return
		}
		what, gets = "your prices and stock", "show the price under your link"
	case "event":
		for t := range v.ld {
			if eventRe.MatchString(t) {
				return
			}
		}
		what, gets, pages = "your date and place", "list it among events", []string{"/"}
	case "blog":
		if pages = n(postPath); len(pages) < 2 || any(postLD) {
			return
		}
		what, gets = "who wrote a post, and when", "show the date and the author"
	default:
		return
	}
	say("W44", "", "medium", pages, vars{"what": what, "gets": gets}, nil, Fact{"No structured data for this on the pages we read", SrcCheck})
}
