// Package sharecards makes pictures of a site's real numbers for its owner to post, and the public
// page where anyone can check one (Share Cards PRD, phase 1).
//
//	snapshot.go  the numbers, from the dashboard's own answers, frozen when the card is made
//	layout.go    where everything goes, as one list both painters read
//	paint.go     that list as a PNG; type.go draws its letters
//	privacy.go   what may never be printed
//	api.go       the editor's routes, for owners and admins
//	page.go      /v/{code}: the card, what it counts, and the link's preview picture
package sharecards

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/ratelimit"
	"github.com/clearlookhq/clearlook/internal/revenue"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// Bucket keeps finished pictures (the server's own R2). Without one they are drawn when asked for
type Bucket interface {
	Put(ctx context.Context, key string, b []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	DeletePrefix(ctx context.Context, prefix string) error
}

type Service struct {
	DB     *sql.DB
	Events *sql.DB // for the day counting began
	// Ask answers a question exactly as the app's /query does
	Ask func(ctx context.Context, project int64, raw []byte) (int, any)
	// Revenue is the Web page's revenue by day or source, [from, to)
	Revenue func(ctx context.Context, project int64, by, currency string, from, to time.Time, tz *time.Location) (revenue.DimReport, error)
	// Uptime reads the project's checks; Checks lists them. Nil where nothing watches
	Uptime UptimeFunc
	Checks func(ctx context.Context, project int64) (ids, names []string)
	UserID func(*http.Request) int64
	// Person says a signed-in person asked, not a key: only they may put an amount of money on a card
	Person func(*http.Request) bool
	// Agent is the AI app a request came through, "" for anyone else
	Agent func(*http.Request) string
	// Admin says whether the request comes from, or acts for, an admin of the project in its path
	Admin func(*http.Request) bool
	// Hosted: this is Clearlook's own service, so its cards may say "Verified by Clearlook"
	Hosted bool
	// BaseURL is where this app is; PublicURL where its cards' pages are (clearlook.dev for the hosted one)
	BaseURL, PublicURL string
	Bucket             Bucket
	Ops                func(ctx context.Context, classA, classB int, bytesIn int64)
	Now                func() time.Time

	once   sync.Once
	slots  chan struct{} // one picture at a time: the server is small, and one takes a few hundredths of a second
	recent *kept
	looks  *ratelimit.Window
	makes  *ratelimit.Window
	firsts sync.Map // project and metric kind → when counting began
}

func (s *Service) ready() {
	s.once.Do(func() {
		s.slots = make(chan struct{}, 1)
		s.recent = &kept{m: map[string][]byte{}}
		s.looks, s.makes = ratelimit.NewWindow(), ratelimit.NewWindow()
	})
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func hostOf(raw string) string {
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func (s *Service) public() string { return strings.TrimSuffix(first(s.PublicURL, s.BaseURL), "/") }

// printed is the address on a card: clearlook.dev/v/7KX2QM8HP
func (s *Service) printed(code string) string {
	_, rest, _ := strings.Cut(s.public(), "://")
	return rest + "/v/" + code
}

/* ── options ── */

// Options is how the owner wants it to look. It changes nothing about the numbers
type Options struct {
	Look     string `json:"look"`
	Color    string `json:"color,omitempty"` // a swatch's name or #rrggbb; none is the card's own
	Photo    string `json:"photo,omitempty"` // the photo look's own picture
	Size     string `json:"size"`
	Theme    string `json:"theme"`
	Mode     Mode   `json:"numbers"`
	Caption  string `json:"caption,omitempty"`
	ShowSite bool   `json:"show_site"`
	Link     bool   `json:"link"`
}

func (o *Options) check(s *Snapshot) error {
	bad := func(code, msg, field string) error {
		return &Refusal{Code: code, Message: msg, Field: field, Status: 400}
	}
	if o.Size == "" {
		o.Size = "portrait"
	}
	if o.Theme == "" {
		o.Theme = "light"
	}
	if o.Mode == "" {
		o.Mode = s.DefaultMode()
	}
	if o.Look == "" {
		o.Look = Looks[0]
	}
	if s.Type == "year" { // its pictures are drawn their own way
		o.Look = Looks[0]
	}
	if !has(Looks, o.Look) {
		return bad("unknown_look", "Pick a style.", "look")
	}
	if _, ok := seed(o.Color, s.Type); !ok {
		return bad("unknown_color", "Write the colour like #ff6a2b.", "color")
	}
	if o.Look != "photo" && o.Look != "poster" {
		o.Photo = ""
	}
	if !has(Sizes, o.Size) {
		return bad("unknown_size", "Pick a size.", "size")
	}
	if !has(Themes, o.Theme) {
		return bad("unknown_theme", "Pick light or dark.", "theme")
	}
	for _, m := range s.modes() {
		if m.ID == o.Mode && !m.OK {
			return bad("mode_not_possible", m.Why, "numbers")
		}
	}
	if o.Mode != Exact && o.Mode != Rounded && o.Mode != Hidden {
		return bad("unknown_mode", "Pick exact, rounded or hidden numbers.", "numbers")
	}
	o.Caption = strings.Join(strings.Fields(o.Caption), " ")
	if len([]rune(o.Caption)) > 60 {
		return bad("caption_long", "Keep your words to 60 letters.", "caption")
	}
	if what := personal(o.Caption); what != "" {
		return bad("caption_private", "Your words have "+what+" in them. Anyone can see a card, so leave it out.", "caption")
	}
	return nil
}

/* ── cards ── */

type Card struct {
	ID, Code  string
	Project   int64
	Type      string
	App       string // the AI app that made it, if one did
	Snap      Snapshot
	Opt       Options
	Version   string
	Hosted    bool
	Indexed   bool
	Revoked   bool
	Views     int64
	CreatedAt time.Time
}

// letters a person can't mix up: no 0 O 1 I L
const alphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func random(n int) string {
	out := make([]byte, 0, n)
	b := make([]byte, 1)
	for len(out) < n {
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		if int(b[0]) < 256-256%len(alphabet) { // every letter equally likely
			out = append(out, alphabet[int(b[0])%len(alphabet)])
		}
	}
	return string(out)
}

// clean reads a code as typed: any case, with spaces or a dash, or the whole address
func clean(code string) string {
	code = strings.TrimSpace(code)
	if i := strings.LastIndex(code, "/"); i >= 0 {
		code = code[i+1:]
	}
	code = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(code))
	if len(code) != 9 || strings.Trim(code, alphabet) != "" {
		return ""
	}
	return code
}

const cardCols = `id, code, project_id, type, snapshot_json, options_json, template_version, hosted, indexed, revoked_at IS NOT NULL, views, created_at, coalesce(made_by_app, '')`

func scan(row interface{ Scan(...any) error }) (*Card, error) {
	var c Card
	var snap, opt, at string
	if err := row.Scan(&c.ID, &c.Code, &c.Project, &c.Type, &snap, &opt, &c.Version, &c.Hosted, &c.Indexed, &c.Revoked, &c.Views, &at, &c.App); err != nil {
		return nil, err
	}
	c.CreatedAt, _ = time.Parse(time.RFC3339Nano, at)
	if err := json.Unmarshal([]byte(snap), &c.Snap); err != nil {
		return nil, err
	}
	return &c, json.Unmarshal([]byte(opt), &c.Opt)
}

func (s *Service) app(r *http.Request) string {
	if s.Agent == nil {
		return ""
	}
	n := []rune(safeName(s.Agent(r)))
	return string(n[:min(len(n), 40)])
}

func (s *Service) save(ctx context.Context, project, by int64, app string, snap *Snapshot, opt Options) (*Card, error) {
	a, _ := json.Marshal(snap)
	b, _ := json.Marshal(opt)
	var who any
	if by > 0 {
		who = by
	}
	for try := 0; ; try++ {
		code := random(9)
		_, err := s.DB.ExecContext(ctx, `INSERT INTO share_cards (id, code, project_id, created_by, type, snapshot_json, options_json, template_version, hosted, created_at, made_by_app) VALUES (?,?,?,?,?,?,?,?,?,?,nullif(?, ''))`,
			"crd_"+strings.ToLower(random(16)), code, project, who, snap.Type, string(a), string(b), Version, s.Hosted, s.now().UTC().Format(time.RFC3339Nano), app)
		if err == nil {
			return scan(s.DB.QueryRowContext(ctx, `SELECT `+cardCols+` FROM share_cards WHERE code = ?`, code))
		}
		if try == 3 {
			return nil, err
		}
	}
}

// kind is what the picture's file is
func (c *Card) kind(slide int) string {
	if c.Opt.Look == "photo" && slide <= 1 {
		return "image/jpeg"
	}
	return "image/png"
}

// ground is the colour under the card, for while its picture loads
func (c *Card) ground() string {
	if c.Opt.Look == "photo" {
		if c.Opt.Photo != "" {
			return c.inks(1)["shade"]
		}
		return c.inks(1)["dim"]
	}
	return c.inks(1)["ground"]
}

// hex is a picture's colour: in a set each has its own until the owner picks one for them all
func (c *Card) hex(slide int) string {
	color := c.Opt.Color
	if color == "" {
		color = c.Snap.slideColor(slide)
	}
	hex, _ := seed(color, c.Type)
	return hex
}

func (s *Snapshot) slideColor(slide int) string {
	if slide < 1 || slide > len(s.Slides) {
		return ""
	}
	return slideColor(s.Slides[slide-1].Kind, s.Type)
}

func (c *Card) inks(slide int) map[string]string { return Inks(c.hex(slide), c.Opt.Theme) }

func (s *Service) scene(c *Card, size string, slide int, p *Photo) Scene {
	return Layout(&c.Snap, Design{Look: c.Opt.Look, Color: c.hex(slide), Size: size, Photo: p, Slide: slide}, c.Opt.Mode, c.Hosted, s.printed(c.Code))
}

/* ── pictures ── */

// kept holds the last few pictures, so a link read by many isn't fetched or drawn for each
type kept struct {
	mu    sync.Mutex
	m     map[string][]byte
	order []string
}

func (k *kept) get(key string) []byte { k.mu.Lock(); defer k.mu.Unlock(); return k.m[key] }

func (k *kept) put(key string, b []byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m[key] == nil {
		k.order = append(k.order, key)
	}
	k.m[key] = b
	for len(k.order) > 60 {
		delete(k.m, k.order[0])
		k.order = k.order[1:]
	}
}

func (k *kept) drop(prefix string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	left := k.order[:0]
	for _, o := range k.order {
		if strings.HasPrefix(o, prefix) {
			delete(k.m, o)
		} else {
			left = append(left, o)
		}
	}
	k.order = left
}

func prefix(project int64, code string) string {
	if code == "" {
		return fmt.Sprintf("cards/%d/", project)
	}
	return fmt.Sprintf("cards/%d/%s/", project, code)
}

// Image is a card's picture at a size: from memory, from the bucket, or drawn now and kept
// and, for a set, which one of it (from 1)
func (s *Service) Image(ctx context.Context, c *Card, size string, slide int) ([]byte, error) {
	s.ready()
	if n := len(c.Snap.Slides); n == 0 {
		slide = 0
	} else if slide < 1 || slide > n {
		slide = 1
	}
	if !has(Sizes, size) {
		size = c.Opt.Size
	}
	a, _ := json.Marshal(c.Snap)
	b, _ := json.Marshal(c.Opt)
	as := size
	sum := sha256.Sum256([]byte(strings.Join([]string{string(a), string(b), size, c.Version, s.printed(c.Code)}, "\n")))
	if slide > 0 {
		as = fmt.Sprintf("%s-%d", size, slide)
	}
	key := prefix(c.Project, c.Code) + as + "-" + fmt.Sprintf("%x", sum[:12])
	if b := s.recent.get(key); b != nil {
		return b, nil
	}
	if s.Bucket != nil {
		short, cancel := context.WithTimeout(ctx, 4*time.Second)
		b, err := s.Bucket.Get(short, key)
		cancel()
		if s.Ops != nil {
			s.Ops(ctx, 0, 1, 0)
		}
		if err == nil && len(b) > 8 {
			s.recent.put(key, b)
			return b, nil
		}
	}
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.slots }()
	if b := s.recent.get(key); b != nil { // drawn while this one waited
		return b, nil
	}
	m, about := s.photo(ctx, c.Project, c.Opt.Photo)
	out := Paint(s.scene(c, size, slide, about), c.inks(slide), Show{Site: c.Opt.ShowSite, Link: c.Opt.Link, Caption: c.Opt.Caption, Photo: m})
	s.recent.put(key, out)
	if s.Bucket != nil {
		go func() { // a bucket that is away costs nothing: the next one asking tries again
			up, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			if err := s.Bucket.Put(up, key, out); err != nil {
				slog.Warn("share card: picture not kept", "code", c.Code, "err", err)
				return
			}
			if s.Ops != nil {
				s.Ops(up, 1, 0, int64(len(out)))
			}
			// taken back while it was being kept: don't leave it behind
			var live int
			if s.DB.QueryRowContext(up, `SELECT count(*) FROM share_cards WHERE code = ? AND revoked_at IS NULL`, c.Code).Scan(&live) == nil && live == 0 {
				s.Bucket.DeletePrefix(up, prefix(c.Project, c.Code))
			}
		}()
	}
	return out, nil
}

// Forget removes a site's pictures, when the site goes
func (s *Service) Forget(ctx context.Context, project int64) error {
	s.ready()
	s.recent.drop(prefix(project, ""))
	if s.Bucket == nil {
		return nil
	}
	return s.Bucket.DeletePrefix(ctx, prefix(project, ""))
}

/* ── when counting began ── */

type began struct {
	at    time.Time
	ok    bool
	until time.Time
}

// began is the first day a metric has numbers for. Events older than 30 days may have left for
// daily totals (rollup_state), which keep visitors, visits, pageviews and countries and nothing else
func (s *Service) began(ctx context.Context, project int64, metric string) (time.Time, bool) {
	kind := "web"
	switch {
	case metric == "revenue" || metric == "customers" || metric == "payments":
		kind = "money"
	case metric == "installs":
		kind = "app"
	case rawOnly(metric):
		kind = "raw"
	}
	key := fmt.Sprintf("%d %s", project, kind)
	if v, ok := s.firsts.Load(key); ok && s.now().Before(v.(began).until) {
		return v.(began).at, v.(began).ok
	}
	b := s.firstDay(ctx, project, kind)
	b.until = s.now().Add(10 * time.Minute)
	if !b.ok {
		b.until = s.now().Add(20 * time.Second)
	}
	s.firsts.Store(key, b)
	return b.at, b.ok
}

func (s *Service) firstDay(ctx context.Context, project int64, kind string) began {
	if kind == "money" {
		var at sql.NullString
		s.DB.QueryRowContext(ctx, `SELECT min(paid_at) FROM payments WHERE project_id = ? AND environment = 'production' AND status NOT IN ('seen','failed')`, project).Scan(&at)
		t, err := time.Parse(time.RFC3339Nano, at.String)
		return began{at: t, ok: err == nil}
	}
	var raw, rolled sql.NullTime
	if s.Events != nil {
		what := ` AND pathname <> ''`
		if kind == "app" {
			what = ` AND event = '$install'`
		}
		s.Events.QueryRowContext(ctx, `SELECT min(timestamp) FROM events WHERE project_id = $1 AND environment = 'production' AND NOT is_bot`+what, project).Scan(&raw)
		if kind == "web" {
			s.Events.QueryRowContext(ctx, `SELECT CAST(min(date) AS TIMESTAMP) FROM imported_daily WHERE project_id = $1 AND environment = 'production' AND dimension = '' AND visits > 0`, project).Scan(&rolled)
		}
	}
	if !raw.Valid && !rolled.Valid {
		// a site whose events live in its own Cloudflare: from the day it was added
		var at string
		if s.DB.QueryRowContext(ctx, `SELECT p.created_at FROM projects p JOIN project_collectors c ON c.project_id = p.id WHERE p.id = ? LIMIT 1`, project).Scan(&at) == nil {
			for _, l := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
				if t, err := time.Parse(l, at); err == nil {
					return began{at: t, ok: true}
				}
			}
		}
		return began{}
	}
	t := raw.Time
	if rolled.Valid && (!raw.Valid || rolled.Time.Before(t)) {
		t = rolled.Time.Add(12 * time.Hour) // a date, so noon: the same day in any zone
	}
	return began{at: t, ok: true}
}
