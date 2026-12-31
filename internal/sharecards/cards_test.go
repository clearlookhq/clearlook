package sharecards

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNumbers(t *testing.T) {
	en, fr := localeOf("en"), localeOf("fr")
	for _, c := range []struct {
		l         locale
		v         float64
		unit, cur string
		m         Mode
		want      string
	}{
		{en, 1284, unitCount, "", Exact, "1,284"}, {en, 9999, unitCount, "", Exact, "9,999"}, {en, 12_400, unitCount, "", Exact, "12.4K"}, {en, 999_999, unitCount, "", Exact, "999.9K"},
		{en, 1_200_000, unitMoney, "NGN", Exact, "₦1.2M"}, {en, 48_000, unitMoney, "USD", Exact, "$48K"}, {en, 9_999_999, unitCount, "", Exact, "9.9M"},
		{en, 1284, unitCount, "", Rounded, "1,000+"}, {en, 1_240_000, unitMoney, "NGN", Rounded, "₦1M+"}, {en, 3, unitCount, "", Rounded, "<10"}, {en, 3, unitMoney, "USD", Rounded, "<$10"},
		{en, 1284, unitCount, "", Hidden, ""}, {fr, 12_400, unitCount, "", Exact, "12,4K"},
	} {
		if got := c.l.number(c.v, c.unit, c.cur, c.m); got != c.want {
			t.Errorf("%v %s %s: %q, want %q", c.v, c.cur, c.m, got, c.want)
		}
	}
	// the number itself never runs past 7 letters, however big; only a currency's letters add to it
	for e := 0.0; e < 14; e += 0.07 {
		if s := en.number(math.Pow(10, e), unitCount, "", Exact); len([]rune(s)) > 7 {
			t.Errorf("%q is too long", s)
		}
	}
}

func TestChange(t *testing.T) {
	w := &words{lang: "en"}
	for pct, want := range map[float64][2]string{38.06: {"+38%", "up"}, -12.2: {"down 12%", "down"}, 0.6: {"steady", "flat"}, -0.9: {"steady", "flat"}, 1100: {"12×", "up"}} {
		if s, d := w.change(pct); s != want[0] || d != want[1] {
			t.Errorf("%v: %q %q", pct, s, d)
		}
	}
	// green is only for up; down is the quiet ink, never red
	for _, s := range samples("en") {
		if s.Change == nil {
			continue
		}
		*s.Change = -12
		if s.allows(Hidden) && !strings.Contains(s.say(Hidden), "down 12%") {
			t.Errorf("%s in words: %q", s.Type, s.say(Hidden))
		}
		for _, look := range Looks {
			for _, e := range Layout(s, Design{Look: look, Size: "portrait"}, Exact, true, "x").Els {
				if e.T == "text" && strings.Contains(strings.ToLower(e.S), "down 12%") && e.C == "up" {
					t.Errorf("%s: a fall is green", s.Type)
				}
			}
		}
	}
}

func TestPeriods(t *testing.T) {
	lagos, _ := time.LoadLocation("Africa/Lagos")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, lagos) // a Monday
	w := &words{lang: "en"}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, lagos) }
	for _, c := range []struct {
		id               string
		from, to, before time.Time
		soFar            bool
	}{
		{"7d", day(12, 8), day(12, 15), day(12, 1), false}, {"last_week", day(12, 7), day(12, 14), day(11, 30), false}, {"this_week", day(12, 14), day(12, 15), day(12, 7), true},
		{"last_month", day(11, 1), day(12, 1), day(10, 1), false}, {"this_month", day(12, 1), day(12, 15), day(11, 1), true}, {"last_quarter", day(7, 1), day(10, 1), day(4, 1), false},
		{"today", day(12, 14), day(12, 15), day(12, 13), true},
	} {
		p, ok := periodOf(c.id, "", "", lagos, now, w)
		if !ok || !p.From.Equal(c.from) || !p.To.Equal(c.to) || !p.PrevFrom.Equal(c.before) || p.SoFar != c.soFar {
			t.Errorf("%s: %v to %v, before %v, so far %v", c.id, p.From, p.To, p.PrevFrom, p.SoFar)
		}
		if c.soFar && !strings.Contains(strings.ToLower(p.Label), "so far") {
			t.Errorf("%s: %q doesn't say so far", c.id, p.Label)
		}
	}
	// a running month is held against as much of the one before
	if p, _ := periodOf("this_month", "", "", lagos, now, w); !p.PrevTo.Equal(time.Date(2026, 11, 14, 15, 0, 0, 0, lagos)) {
		t.Errorf("this month is compared up to %v", p.PrevTo)
	}
	if _, ok := periodOf("custom", "2026-12-10", "2026-12-01", lagos, now, w); ok {
		t.Error("the last day came before the first")
	}
	p, _ := periodOf("7d", "", "", lagos, now, w)
	if p.trim(day(12, 11).Add(9*time.Hour), lagos, w); !p.Trimmed || !p.From.Equal(day(12, 11)) {
		t.Errorf("counting began on the 11th: %v %v", p.Trimmed, p.From)
	}
}

func TestPrivate(t *testing.T) {
	for s, want := range map[string]string{
		"Write to ada@example.com": "an email address", "ada (at) example.com": "an email address", "Call 0803 123 4567": "a phone number", "+234 803 123 4567": "a phone number", "٠٨٠٣١٢٣٤٥٦٧": "a phone number",
		"4242 4242 4242 4242": "a card number", "1,284,000 visitors, thank you": "", "We hit 10,000 in 2026": "", "Open 9 to 5, 2025 to 2026": "", "Best week since 12/10/2026": "",
	} {
		if got := personal(s); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
	for in, want := range map[string]string{
		"/user/john@x.com?ref=1": "/user", "/pricing?email=a@b.co": "/pricing", "/john@x.com": "", "Booked a table": "Booked a table", "ada@example.com": "", "shop.example/u/ada?x=1": "shop.example", "usr_8812736455120": "",
	} {
		if got := safeName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// what a mode hides is nowhere on the card or in its words
func TestHiddenStaysHidden(t *testing.T) {
	for _, s := range samples("en") {
		if !s.allows(Hidden) {
			continue
		}
		l := localeOf("en")
		secrets := []string{l.number(s.Value, s.Unit, s.Currency, Exact), l.number(s.Value, s.Unit, s.Currency, Rounded)}
		if s.Type == "first_sale" { // one sale is what it says; what it was worth is the secret
			secrets = []string{"12,500", "12.5K", "10K"}
		}
		if s.Prev != nil {
			secrets = append(secrets, l.number(*s.Prev, s.Unit, s.Currency, Exact))
		}
		var all strings.Builder
		for _, z := range Sizes {
			for _, look := range Looks {
				for _, e := range Layout(s, Design{Look: look, Size: z}, Hidden, true, "x").Els {
					all.WriteString(e.S + "\n")
				}
			}
		}
		all.WriteString(s.alt(Hidden, true) + s.post(Hidden) + s.say(Hidden))
		for _, x := range append(secrets, "₦") {
			if strings.Contains(all.String(), x) {
				t.Errorf("%s: hidden, and %q is there", s.Type, x)
			}
		}
	}
}

// every word reads on what is under it, in every colour a brand might have
func TestContrast(t *testing.T) {
	colors := []string{"#ffffff", "#000000", "#ffff00", "#00ff00", "#0000ff", "#ff00ff", "#808080", "#fefae0", "#1a1a2e"}
	for _, s := range Swatches {
		colors = append(colors, s.Hex)
	}
	for h := 0.0; h < 360; h += 24 {
		for _, l := range []float64{0.35, 0.6, 0.85} {
			colors = append(colors, lch{l, 0.16, h}.hex())
		}
	}
	on := [][2]string{{"hi", "ground"}, {"quiet", "ground"}, {"ona1", "a1"}, {"onb1", "b1"}, {"onc1", "c1"}, {"ong1", "g1"}, {"white", "night"}, {"onpop", "pop"}, {"ondeep", "deep"}, {"onbrush", "brush"}, {"white", "shade"}, {"brush", "shade"}, {"word", "dim"}, {"pen", "dim"}, {"onpen", "pen"}}
	for _, c := range colors {
		for _, th := range Themes {
			in := Inks(c, th)
			for _, p := range on {
				if in[p[0]] == "" || in[p[1]] == "" {
					t.Fatalf("no ink called %s or %s", p[0], p[1])
				}
				if r := contrast(in[p[0]], in[p[1]]); r < 4.5 {
					t.Errorf("%s %s: %s on %s is %.2f", c, th, p[0], p[1], r)
				}
			}
			if r := contrast(in["lo"], in["ground"]); r < 3 { // only at a headline's size
				t.Errorf("%s %s: lo on ground is %.2f", c, th, r)
			}
		}
	}
}

// a photo loses what the camera wrote in it, and makes a card small enough to send
func TestOwnPhoto(t *testing.T) {
	for l := 0.0; l <= 1; l += 0.05 { // and is darkened until white reads on its brightest part
		if o := shadeFor(l); (1.05)/(l*math.Pow(1-o, 1.6)+0.05) < 3 || o > 0.85 {
			t.Errorf("light %.2f is shaded %.2f", l, o)
		}
	}
	var b bytes.Buffer
	m := image.NewRGBA(image.Rect(0, 0, 500, 700))
	for i := range m.Pix {
		m.Pix[i] = 255
	}
	jpeg.Encode(&b, m, nil)
	out, lum, err := redraw(append(b.Bytes()[:2:2], append([]byte{0xff, 0xe1, 0, 12, 'E', 'x', 'i', 'f', 0, 0, 'G', 'P', 'S', '!'}, b.Bytes()[2:]...)...))
	if err != nil || lum < 0.95 {
		t.Fatalf("%v %v", err, lum)
	}
	if bytes.Contains(out, []byte("GPS!")) || bytes.Contains(out, []byte("Exif")) {
		t.Error("what the camera wrote is still in the file")
	}
	img, _ := jpeg.Decode(bytes.NewReader(out))
	p := Paint(Layout(samples("en")[0], Design{Look: "photo", Size: "portrait", Photo: &Photo{Href: "/x", Lum: lum}}, Exact, true, "x"), Inks(Swatches[0].Hex, "light"), Show{Site: true, Photo: img})
	if _, kind, err := image.DecodeConfig(bytes.NewReader(p)); kind != "jpeg" || err != nil || len(p) > MaxBytes {
		t.Errorf("a photo card came out as %s, %d bytes, %v", kind, len(p), err)
	}
}

// every word stays inside the card and clear of what stories cover, in every language, with long names and words
func TestNothingRunsOut(t *testing.T) {
	long := []rune("Thank you to every one of you who came by the shop this week!")[:60]
	for _, lang := range Languages {
		for _, s := range append(samples(lang), bare(lang)...) {
			s.Site = "the-very-long-name-of-a-small-bakery-and-catering-service.com.ng"
			s.Sample = lang == "fr"
			for i := range s.Supports {
				s.Supports[i].Label = "Booked a table for a big family dinner"
			}
			for _, z := range Sizes {
				for _, c := range s.modes() {
					if !c.OK {
						continue
					}
					ty := typers.Get().(*typer)
					for _, look := range Looks {
						sc := Layout(s, Design{Look: look, Size: z}, c.ID, true, "clearlook.dev/v/7KX2QM8HP")
						for _, show := range []Show{{Site: true, Link: true}, {Caption: string(long)}} {
							for _, e := range sc.Els {
								if e.T != "text" || !show.has(e.If) {
									continue
								}
								txt, size := e.S, e.Size
								if e.Bind != "" {
									txt, size = ty.fit(e.Weight, e.Size, e.Min, e.Track, show.Caption, e.Max)
								}
								w := ty.wide(e.Weight, size, e.Track, txt)
								x := e.X
								switch e.Anchor {
								case "end":
									x -= w
								case "middle":
									x -= w / 2
								}
								edge := 16.0
								if e.Weight == wLoud && size > 200 { // its own side room hangs over, the figure doesn't
									edge = 1
								}
								if x < edge || x+w > float64(sc.W)-edge || e.Y-size*0.73 < 30 || e.Y > float64(sc.H)-30 {
									t.Errorf("%s %s %s %s %s: %q runs out (%.0f to %.0f, at %.0f)", look, lang, s.Type, z, c.ID, txt, x, x+w, e.Y)
								}
								if z == "story" && (e.Y-size*0.73 < 150 || e.Y > 1920-340) {
									t.Errorf("%s %s %s: %q is under the app's buttons (%.0f)", look, lang, s.Type, txt, e.Y)
								}
								if e.Bind == "" && strings.HasPrefix(txt, "…") {
									t.Errorf("%s %s: cut to nothing", lang, s.Type)
								}
							}
						}
					}
					typers.Put(ty)
				}
			}
		}
	}
}

// the big number is never cut: it gets smaller instead
func TestTheNumberIsWhole(t *testing.T) {
	for _, v := range []float64{7, 264, 1_700_000, 999_900, 41_872, 88_800_000_000} {
		for _, cur := range []string{"NGN", "KES", "XOF", "USD"} {
			s := samples("en")[4]
			s.Value, s.Currency, s.Shares = v, cur, nil
			for _, look := range Looks {
				for _, z := range Sizes {
					found := false
					for _, e := range Layout(s, Design{Look: look, Size: z}, Exact, true, "x").Els {
						found = found || e.S == localeOf("en").number(v, unitMoney, cur, Exact)
					}
					if !found {
						t.Errorf("%v %s %s %s: the number is cut", v, cur, look, z)
					}
				}
			}
		}
	}
}

func TestEveryLetter(t *testing.T) {
	ty := typers.Get().(*typer)
	defer typers.Put(ty)
	for _, s := range []string{"₦₵€£$₹₩₺₪₴₱₫¥ KSh R USh TSh FRw CFA E£", "ÀÉÎÕÜ çñşğ Ọ̀ṣun ẹ̀kọ́ ŋ ɓ ɗ", "Привет мир", "Γειά", "مرحبا بالعالم", "שלום", "नमस्ते", "×…’•+%"} {
		want := strings.Join(strings.Fields(s), " ")
		if got := ty.drawable(s); got != want {
			t.Errorf("letters missing: %q became %q", want, got)
		}
	}
	if got := ty.drawable("Big week 🎉 ‮evil"); strings.ContainsRune(got, 0x202E) || strings.Contains(got, "🎉") {
		t.Errorf("%q", got)
	}
}

func TestCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 5000; i++ {
		c := random(9)
		if len(c) != 9 || seen[c] || strings.ContainsAny(c, "01OIL") {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	for in, want := range map[string]string{"7kx2qm8hp": "7KX2QM8HP", " 7KX-2QM-8HP ": "7KX2QM8HP", "https://clearlook.dev/v/7KX2QM8HP": "7KX2QM8HP", "7KX2QM8H": "", "0KX2QM8HP": "", "'; DROP--": ""} {
		if got := clean(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// 100 pictures, one at a time as the server does: each under 600 KB, memory under 50 MB more
func TestHundredPictures(t *testing.T) {
	all := samples("en")
	heap := func() uint64 { var m runtime.MemStats; runtime.ReadMemStats(&m); return m.HeapInuse + m.StackInuse }
	runtime.GC()
	before, peak := heap(), uint64(0)
	stop := make(chan struct{})
	var watch sync.WaitGroup
	watch.Add(1)
	go func() {
		defer watch.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				peak = max(peak, heap())
			}
		}
	}()
	var wg sync.WaitGroup
	slots := make(chan struct{}, 1)
	biggest, start := 0, time.Now()
	var mu sync.Mutex
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			s, z := all[i%len(all)], Sizes[i%4]
			b := Paint(Layout(s, Design{Look: Looks[i/4%5], Size: z, Color: Swatches[i%8].Hex}, s.DefaultMode(), true, "clearlook.dev/v/7KX2QM8HP"), Inks(Swatches[i%8].Hex, Themes[i%2]), Show{Site: true, Link: true, Caption: "Card " + strconv.Itoa(i)})
			cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
			if err != nil || cfg.Width != sizes[z].W || cfg.Height != sizes[z].H {
				t.Errorf("%s: %v %v", z, err, cfg)
			}
			mu.Lock()
			biggest = max(biggest, len(b))
			mu.Unlock()
		}()
	}
	wg.Wait()
	close(stop)
	watch.Wait()
	more := float64(peak-min(peak, before)) / (1 << 20)
	t.Logf("100 pictures in %v, the biggest %d KB, %.0f MB more at the peak", time.Since(start).Round(time.Millisecond), biggest>>10, more)
	if biggest > MaxBytes {
		t.Errorf("a picture is %d KB", biggest>>10)
	}
	if more > 50 {
		t.Errorf("%.0f MB more at the peak, the limit is 50", more)
	}
}

// on a wide card the picture stands beside the words, whichever side they are read from
func TestBesideTheWords(t *testing.T) {
	ty := typers.Get().(*typer)
	defer typers.Put(ty)
	for _, lang := range []string{"en", "ar"} {
		for _, s := range append(samples(lang), year(lang)) {
			for _, look := range []string{"number", "chart", "scene"} {
				for i := 0; i <= len(s.Slides); i++ {
					if s.Type == "year" && i == 0 {
						continue
					}
					sc := Layout(s, Design{Look: look, Size: "wide", Slide: i}, s.DefaultMode(), true, "clearlook.dev/v/7KX2QM8HP")
					var big El // the heading
					for _, e := range sc.Els {
						if e.T == "text" && e.Size > big.Size && e.Weight == wBig {
							big = e
						}
					}
					left, right := 0, 0
					for _, e := range sc.Els {
						if e.T != "path" || !e.art {
							continue
						}
						x0, x1 := spread(e.D)
						if mid := (x0 + x1) / 2; mid < float64(sc.W)/2 {
							left++
						} else {
							right++
						}
					}
					if fromRight := big.Anchor == "end"; fromRight != (left > right) {
						t.Errorf("%s %s %s %d: the picture is under the words (%d left, %d right)", lang, look, s.Type, i, left, right)
					}
				}
			}
		}
	}
}

func spread(d string) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	x := true
	for _, f := range strings.Fields(d) {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			x = true
			continue
		}
		if x {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		x = !x
	}
	return lo, hi
}
