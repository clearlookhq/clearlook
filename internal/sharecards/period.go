package sharecards

import (
	"time"
)

/* A card's days. The plain ranges (today, the last 7, 28 and 30 days) are the Web page's own, with
 * the same days before to compare with, so a card and the page never disagree. A week, month,
 * quarter or year that is still running is compared with as much of the one before, never with the
 * whole of it, and says "so far". */

type Period struct {
	ID       string    `json:"id"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"` // not included
	PrevFrom time.Time `json:"prev_from,omitzero"`
	PrevTo   time.Time `json:"prev_to,omitzero"`
	SoFar    bool      `json:"so_far,omitempty"`
	Trimmed  bool      `json:"trimmed,omitempty"` // counting began after the period did
	Label    string    `json:"label"`
	Versus   string    `json:"versus,omitempty"`
	Before   string    `json:"before,omitempty"` // the period before by name, for before and after
	Now      string    `json:"now,omitempty"`
	TZ       string    `json:"tz"`
	every    string    // the chart's step: hour, day, week, month
}

func midnight(t time.Time, loc *time.Location, add int) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+add, 0, 0, 0, 0, loc)
}

func quarterOf(t time.Time) int { return (int(t.Month())-1)/3 + 1 }

// periodOf works out a period's days. from and to are only read for "custom" (2026-11-12)
func periodOf(id, from, to string, loc *time.Location, now time.Time, w *words) (Period, bool) {
	p := Period{ID: id, TZ: loc.String(), every: "day"}
	day := func(n int) time.Time { return midnight(now, loc, n) }
	l := now.In(loc)
	first := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, loc) }
	last := func(n int) {
		p.From, p.To = day(1-n), day(1)
		p.PrevFrom, p.PrevTo = p.From.Add(-p.To.Sub(p.From)), p.From // as the Web page's Compare does
		p.Label, p.Versus = w.count("last_days", n), w.f("vs_days", n)
	}
	// running: the period now, against the same number of days of the one before
	running := func(start, before, end time.Time) {
		p.From, p.To, p.SoFar = start, day(1), true
		n := int(p.To.Sub(p.From).Hours()/24 + 0.5)
		p.PrevFrom, p.PrevTo = before, midnight(before, loc, n)
		// the last day is still running too: cut the one it is compared with at the same hour
		p.PrevTo = p.PrevTo.Add(-p.To.Sub(now)).Truncate(time.Minute)
		if p.PrevTo.After(end) {
			p.PrevTo = end
		}
	}
	q := func(t time.Time) string { return quarterName(w, t) }
	year := func(t time.Time) string { return t.Format("2006") }
	named := func(t time.Time) string {
		if t.Year() != l.Year() {
			return w.month(t) + t.Format(" 2006")
		}
		return w.month(t)
	}
	switch id {
	case "today":
		running(day(0), day(-1), day(0))
		p.Label, p.Versus, p.every = w.t("today")+" · "+w.date(l), w.t("vs_yesterday"), "hour"
	case "7d":
		last(7)
	case "28d":
		last(28)
	case "30d":
		last(30)
	case "this_week":
		mon := day(-(int(l.Weekday()) + 6) % 7)
		running(mon, midnight(mon, loc, -7), mon)
		p.Label, p.Versus = w.t("this_week")+" · "+w.date(l), w.t("vs_week_same")
	case "last_week":
		mon := day(-(int(l.Weekday()) + 6) % 7)
		p.From, p.To = midnight(mon, loc, -7), mon
		p.PrevFrom, p.PrevTo = midnight(mon, loc, -14), p.From
		p.Label, p.Versus = w.t("last_week"), w.t("vs_week")
	case "this_month":
		a, b := first(l.Year(), l.Month()), first(l.Year(), l.Month()-1)
		running(a, b, a)
		p.Label, p.Versus = w.f("so_far", named(a))+" · "+w.date(l), w.f("vs_same", named(b))
		p.Now, p.Before = named(a), named(b)
	case "last_month":
		a, b, c := first(l.Year(), l.Month()-1), first(l.Year(), l.Month()), first(l.Year(), l.Month()-2)
		p.From, p.To, p.PrevFrom, p.PrevTo = a, b, c, a
		p.Label, p.Versus = w.month(a)+a.Format(" 2006"), w.f("vs", w.inLine(named(c)))
		p.Now, p.Before = named(a), named(c)
	case "this_quarter", "last_quarter":
		a := first(l.Year(), time.Month((quarterOf(l)-1)*3+1))
		b := first(a.Year(), a.Month()-3)
		p.every = "week"
		if id == "this_quarter" {
			running(a, b, a)
			p.Label, p.Versus = w.f("so_far", q(a))+" · "+w.date(l), w.f("vs_same", q(b))
			p.Now, p.Before = q(a), q(b)
		} else {
			c := first(b.Year(), b.Month()-3)
			p.From, p.To, p.PrevFrom, p.PrevTo = b, a, c, b
			p.Label, p.Versus = q(b), w.f("vs", q(c))
			p.Now, p.Before = q(b), q(c)
		}
	case "this_year", "last_year":
		a, b := first(l.Year(), 1), first(l.Year()-1, 1)
		p.every = "month"
		if id == "this_year" {
			running(a, b, a)
			p.Label, p.Versus = w.f("so_far", year(a))+" · "+w.date(l), w.f("vs_same", year(b))
			p.Now, p.Before = year(a), year(b)
		} else {
			c := first(l.Year()-2, 1)
			p.From, p.To, p.PrevFrom, p.PrevTo = b, a, c, b
			p.Label, p.Versus = year(b), w.f("vs", year(c))
			p.Now, p.Before = year(b), year(c)
		}
	case "custom":
		a, e1 := time.ParseInLocation("2006-01-02", from, loc)
		b, e2 := time.ParseInLocation("2006-01-02", to, loc)
		if e1 != nil || e2 != nil || b.Before(a) || a.After(now) || b.Sub(a) > 800*24*time.Hour {
			return p, false
		}
		p.From, p.To = a, midnight(b, loc, 1)
		if p.To.After(day(1)) {
			p.To = day(1)
		}
		p.PrevFrom, p.PrevTo = p.From.Add(-p.To.Sub(p.From)), p.From
		p.Label = span(w, p.From, p.To)
		n := int(p.To.Sub(p.From).Hours()/24 + 0.5)
		p.Versus = w.f("vs_days", n)
		switch {
		case n == 1:
			p.Versus, p.every = "", "hour"
		case n > 184:
			p.every = "month"
		case n > 31:
			p.every = "week"
		}
	case "all":
		p.Label, p.To = w.t("all"), day(1)
	default:
		return p, false
	}
	return p, true
}

func quarterName(w *words, t time.Time) string {
	q := "Q"
	if w.lang == "fr" || w.lang == "pt" || w.lang == "es" {
		q = "T"
	}
	return q + string(rune('0'+quarterOf(t))) + t.Format(" 2006")
}

// span: "8 Dec to 14 Dec"; to is the day after the last one
func span(w *words, from, to time.Time) string {
	end := to.Add(-time.Second)
	a, b := w.date(from), w.date(end)
	if a == b && from.Year() == end.Year() {
		return w.fullDate(from)
	}
	if from.Year() != end.Year() {
		return w.f("to", w.fullDate(from), w.fullDate(end))
	}
	return w.f("to", a, b)
}

// trim starts the period on the day counting began, and says which days that leaves
func (p *Period) trim(began time.Time, loc *time.Location, w *words) {
	d := midnight(began, loc, 0)
	if !d.After(p.From) || !d.Before(p.To) {
		return
	}
	p.From, p.Trimmed = d, true
	p.Label = span(w, p.From, p.To)
	p.PrevFrom, p.PrevTo, p.Versus, p.Before = time.Time{}, time.Time{}, "", ""
}

type step struct{ from, to time.Time }

// steps cuts the period for its chart. A last week or month still running is left off: it would
// look like a fall
func (p Period) steps(from, to time.Time, loc *time.Location, now time.Time) []step {
	var out []step
	for a := from; a.Before(to); {
		l := a.In(loc)
		var b time.Time
		switch p.every {
		case "hour":
			b = a.Add(time.Hour)
		case "week":
			b = midnight(a, loc, 7)
		case "month":
			b = time.Date(l.Year(), l.Month()+1, 1, 0, 0, 0, 0, loc)
		default:
			b = midnight(a, loc, 1)
		}
		if p.every == "hour" && a.After(now) {
			break
		}
		if b.After(to) {
			if p.every == "week" || p.every == "month" {
				if len(out) > 1 {
					break
				}
			}
			b = to
		}
		if (p.every == "week" || p.every == "month") && b.After(now) && len(out) > 1 {
			break
		}
		out = append(out, step{a, b})
		a = b
	}
	return out
}
