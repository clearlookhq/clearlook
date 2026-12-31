package diagnosis

import (
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
)

/* What goes in (Input, gathered by service.go) and what comes out (Report, shown by the page, the
 * emails and the MCP tools alike). */

// Where a number comes from; every one is labelled (R6.1)
const (
	SrcCheck    = "clearlook_check"
	SrcVisitors = "real_visitors"
	SrcSearch   = "search_console"
	SrcLab      = "google_lab"
)

// Looked is one page as fetched, with the bodies already read and dropped
type Looked struct {
	Path, URL   string
	Browser     *Fetched
	Page        *Page
	Google, AI  *Page  // the same page as Googlebot and as an AI crawler are answered, when asked
	Image       *Image // the link preview's picture
	SkipsRobots bool   // robots.txt asks us not to read it, so we didn't
}

// Image is a link preview's picture
type Image struct {
	URL    string `json:"-"`
	OK     bool   `json:"ok"`
	Bytes  int64  `json:"bytes"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Saw is what a public check did, so nobody has to take its word for it
type Saw struct {
	Address  string `json:"address"` // where the typed address ended up
	Pages    int    `json:"pages"`
	Crawlers int    `json:"crawlers"` // names we asked the homepage as
	Listed   int    `json:"listed"`   // pages in the sitemap
	Seconds  int    `json:"seconds"`
}

// Lab is Google's test of a page on a phone (PageSpeed Insights)
type Lab struct {
	Weight   int64     `json:"weight"`
	LCP      float64   `json:"lcp_ms"`
	Shot     bool      `json:"shot"` // a screenshot is kept
	Seen     bool      `json:"seen"` // something showed on screen
	Biggest  string    `json:"biggest"`
	Places   []Place   `json:"places,omitempty"` // where things stand on the picture (pins.go)
	Tall     float64   `json:"tall,omitempty"`   // the picture's height for a width of 1; 0 = not the whole page
	Viewport *bool     `json:"viewport"`
	Real     *Field    `json:"real,omitempty"` // what Chrome's own users met over 28 days; nil = too few of them
	At       time.Time `json:"at"`
}

// Field is Google's public record of real visits (CrUX): what 3 in 4 visits did better than
type Field struct {
	LCP   float64 `json:"lcp_ms"`
	INP   float64 `json:"inp_ms"`
	CLS   float64 `json:"cls"`
	Whole bool    `json:"whole,omitempty"` // of the whole site, as this page alone has too few
}

// GoogleData is what Search Console told us
type GoogleData struct {
	State       string // none | pick_site | wrong_site | reconnect | ok | stale
	Property    string
	Since       time.Time
	At          time.Time // when these figures were read
	Now, Before gsc.Numbers
	Inspections map[string]gsc.Inspection // by path
	Sitemaps    int
	Days        []Day  // day by day, as far back as Google keeps it (16 months)
	Terms       *Terms // when visits fell: how the searches moved
	Parts       []Part // and the devices and countries
	SitemapRead time.Time
	Queries     []Asking // what people typed, most clicked first
}

func (g *GoogleData) ok() bool { return g != nil && (g.State == "ok" || g.State == "stale") }

// Outage is a time the site didn't answer
type Outage struct {
	Start, End time.Time // End zero = still down
	Summary    string
}

// Stuck is the place most people got stuck
type Stuck struct {
	Page, What string
	Visitors   int
}

// Update is one of Google's confirmed changes to search
type Update struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Wants   string // its job in their own words
	Started string `json:"started_at"`
	Ended   string `json:"ended_at,omitempty"`
	URL     string `json:"url"`
}

// Input is everything the diagnosis is made from. Diagnose is a pure function of it.
type Input struct {
	Outside    bool // a public check: nobody's visitors, nobody's Search Console
	Now        time.Time
	Origin     string // https://example.com, the address the site settled on
	Host       string
	Registered time.Time // when the domain was registered; zero = unknown
	Ends       time.Time // when it runs out; zero = unknown
	Mail       *Mail     // how the domain is set up for email; nil = couldn't ask
	Looked     bool      // Files was asked for
	Files      []File    // pictures, films and pages the site points at that aren't there, or weigh a lot
	LastGood   time.Time
	Robots     *Robots
	Sitemap    map[string]bool // paths; nil = none found
	SitemapCut bool
	Typed      string     // the address we were given, before it sent us anywhere
	Pages      []Looked   // the homepage first
	Other      []*Fetched // the site's other addresses: http, and www or bare
	Twin       *Page      // the homepage as the www or bare address serves it, when it answers itself
	Access     []Access
	Seen       Seen
	Icon       *bool
	LLMs       *bool
	Visits     *Visits
	Google     *GoogleData
	Lab        map[string]*Lab
	Outages    []Outage           // the last 28 days
	Downs      []Outage           // the last 13 weeks, for what a fall came after
	Failing    map[string]float64 // the share of each day's uptime checks that failed
	Events     []Event            // what changed on the site, newest first
	Watched    bool               // uptime watches the site
	WatchedFor int                // for how many days; 0 = not said, so at least the window asked about
	Stuck      []Stuck
	Weeks      *Weeks // searches and links, a week at a time (weeks.go)
	Lived      *Lived // what the insights are made of (insights.go)
	Goals      int
	Payments   bool
	Updates    []Update
	Hidden     map[string]string // issue → ignored | cant_change | wrong
	Keys       []string          // fingerprints (SHA-256, hex) of this project's write keys: the whole key, so no other key passes for it
	Silenced   map[string]bool   // causes someone said aren't why
	Must       []string          // pages with something to fix: looked at whatever else is
	Kind       string            // what the owner says the site is; "" = work it out
	Wants      string            // its job in their own words
	Peers      []Peer            // sites the owner wants to be laid beside
	Before     map[string]string // signal → a page that had it, read on another day (walk.go)
	Dead       []Outbound        // links to other sites that lead nowhere
	Unjudged   bool              // the questions about meaning couldn't be asked today
	Meant      map[string]Meant  // by page: answers to closed questions about its words (meaning.go)
	Reading    *Reading          // a model's answers about the homepage, checked against it
	Web        *Web              // what others say about the domain
	Gone       map[string]string // of those, the ones that no longer open here, and where they lead
}

// Fact is one thing seen, with where it was seen
type Fact struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

// Next is the one step a state offers
type Next struct {
	Label string `json:"label"`
	Kind  string `json:"kind"` // fix | install | search_console | goals | retry | channels | web | uptime
	Issue string `json:"issue,omitempty"`
}

// Verdict is the sentence at the top
type Verdict struct {
	State      string `json:"state"` // problem | unreachable | blocked_check | not_installed | no_visits | new_site | not_enough_data | fell | healthy
	Title      string `json:"title"`
	Text       string `json:"text"`
	Cause      string `json:"cause,omitempty"` // the issue behind it
	Stage      string `json:"stage,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	Evidence   []Fact `json:"evidence"`
	Next       *Next  `json:"next,omitempty"`
}

// Stage is one of the four steps of the strip
type Stage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Question string `json:"question"`
	Status   string `json:"status"` // working | problem | blocked | not_enough_data | not_set_up
	Number   string `json:"number,omitempty"`
	Label    string `json:"label,omitempty"` // what the number counts
	Source   string `json:"source,omitempty"`
	Change   string `json:"change,omitempty"` // against the 28 days before, in words
	Better   *bool  `json:"better,omitempty"`
	Note     string `json:"note,omitempty"`
	Worst    bool   `json:"worst,omitempty"`
}

// Issue is one thing to fix
type Issue struct {
	ID            string    `json:"id"`
	Variant       string    `json:"variant,omitempty"`
	Stage         string    `json:"stage"`
	Blocking      bool      `json:"blocking,omitempty"`
	Title         string    `json:"title"`
	Text          string    `json:"text"`
	Why           string    `json:"why"`
	Pages         []string  `json:"pages"`
	Affected      int       `json:"affected"` // a week
	AffectedText  string    `json:"affected_text"`
	Source        string    `json:"source"`
	Confidence    string    `json:"confidence"`
	ConfidenceWhy string    `json:"confidence_why"`
	Effort        string    `json:"effort"`
	Steps         []string  `json:"steps"`
	Wait          string    `json:"wait"`
	FixedWhen     string    `json:"fixed_when,omitempty"` // what the next check will look for
	Area          string    `json:"area,omitempty"`
	Severity      int       `json:"severity,omitempty"` // 3 blocks the site's job, 2 hurts it, 1 is a small thing
	Evidence      []Fact    `json:"evidence"`
	Quotes        []string  `json:"quotes,omitempty"` // the site's own words it is about
	Own           []OwnLine `json:"own,omitempty"`    // the owner's own sentences that would fix it (draft.go)
	Marks         *Marks    `json:"marks,omitempty"`  // where they are on the picture of the page
	PromptAgent   string    `json:"prompt_agent"`
	PromptBuilder string    `json:"prompt_builder"`

	// filled from what people did with it (service.go)
	Hidden     string `json:"hidden,omitempty"`
	FirstSeen  string `json:"first_seen,omitempty"`
	MarkedAt   string `json:"marked_at,omitempty"`
	MarkedBy   string `json:"marked_by,omitempty"`
	ReopenedAt string `json:"reopened_at,omitempty"`

	weight   float64 // among the goal findings: the one that costs a site like this most is 1
	rank     float64 // the published formula (rules.yaml)
	fatal    bool    // what a site of this kind can least do without
	sev      int
	area     string
	tier     string
	counts   bool // on pages that carry enough of the site's visits
	priority float64
	v        vars
}

// Check is one row of "All checks"
type Check struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Stage  string `json:"stage"`
	Status string `json:"status"` // pass | fail | unknown | info
	Value  string `json:"value"`
	Source string `json:"source"`
	path   string
}

// Step is one line of the new site tracker
type Step struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"` // done | now | waiting
	Text  string `json:"text"`
}

// BotView is a page as bots get it, beside what Google knows about it
type BotView struct {
	Path      string   `json:"path"`
	Words     int      `json:"words"`
	AIWords   *int     `json:"ai_words,omitempty"`
	Empty     bool     `json:"empty"`
	Page      *Page    `json:"page"`
	Chain     []Hop    `json:"chain,omitempty"`
	Shot      bool     `json:"shot"`
	Image     *Image   `json:"image,omitempty"` // its sharing picture, measured
	Biggest   string   `json:"biggest,omitempty"`
	Different bool     `json:"different,omitempty"` // bots and browsers get clearly different pages
	Google    string   `json:"google,omitempty"`    // what Google says, in plain words
	Crawled   string   `json:"crawled,omitempty"`
	Main      string   `json:"main,omitempty"` // the version Google chose, when it is another page
	Sees      []string `json:"-"`
}

// Report is one finished diagnosis
type Report struct {
	RanAt      string    `json:"ran_at"`
	Saw        *Saw      `json:"saw,omitempty"`
	Rules      string    `json:"rules_version"`
	Site       string    `json:"site"`
	Platform   string    `json:"platform,omitempty"`
	PlatformIs string    `json:"platform_name,omitempty"`
	AgeDays    int       `json:"age_days"`
	New        bool      `json:"new_site"`
	Installed  bool      `json:"installed"`
	Script     string    `json:"script,omitempty"` // our script in the page: here (this project's key) | elsewhere
	Google     string    `json:"google_state"`
	GoogleAt   string    `json:"google_at,omitempty"`
	Verdict    Verdict   `json:"verdict"`
	Stages     []Stage   `json:"stages"`
	Issues     []Issue   `json:"issues"`
	Possible   []Issue   `json:"possible"` // low confidence: never the verdict
	Tracker    []Step    `json:"tracker,omitempty"`
	Bots       []BotView `json:"bots"`
	Access     []Access  `json:"access"`
	Connected  bool      `json:"crawlers_connected"`
	Channels   []Channel `json:"channels"`
	Visits     int       `json:"visits"`
	AI         int       `json:"ai_visits"`
	DeepDirect int       `json:"deep_direct"`
	Outcome    string    `json:"outcome"` // what "converted" counts here
	Checks     []Check   `json:"checks"`
	Notes      []string  `json:"notes"`
	Updates    []Update  `json:"updates"`
	Goal       *Purpose  `json:"goal,omitempty"` // what the site is there to do, and how it does
	Compared   *Compared `json:"compared,omitempty"`
	Face       *Peer     `json:"face,omitempty"` // a public check's homepage in yes and no, to lay beside another
	Walk       *Walk     `json:"walk,omitempty"` // every page read so far, over days
	Weeks      *Weeks    `json:"weeks,omitempty"`
	Web        *Web      `json:"web,omitempty"`   // what others say about the domain
	Since      *Since    `json:"since,omitempty"` // a public check asked again: what changed
	// Areas is a word for each part of the site, for each kind it could be. Never a number
	Areas map[string][]Area `json:"areas,omitempty"`
	// Known is how many pages the site lists, when that is far more than we read
	Known int `json:"known,omitempty"`
	// Moved is the address we were given, when it sends people to another site
	Moved string `json:"moved,omitempty"`
	// Insights are what only the site's own visitors can show
	Insights []Insight `json:"insights,omitempty"`
	// Read is every page as we read it, so anything we quote can be looked up
	Read      []PageRead `json:"read,omitempty"`
	Quiet     bool       `json:"quiet,omitempty"` // adult or gambling: the technical checks, and nothing to share
	Traffic   *Traffic   `json:"traffic,omitempty"`
	Fall      *Fall      `json:"fall,omitempty"`
	TooLittle bool       `json:"too_little,omitempty"` // too few people to tell whether visits fell
}
