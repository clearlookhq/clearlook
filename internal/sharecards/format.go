package sharecards

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

/* Numbers as a card says them (PRD, Number formatting): under 10,000 in full, then one decimal K, M
 * or B, never over 7 characters. Rounded goes down to one figure and a plus, so it is never more
 * than the truth. Separators follow the owner's language. */

// Mode is how much of a number a card shows
type Mode string

const (
	Exact   Mode = "exact"
	Rounded Mode = "rounded"
	Hidden  Mode = "hidden"
)

type locale struct{ group, point string }

var locales = map[string]locale{
	"en": {",", "."}, "ar": {",", "."}, "he": {",", "."}, "hi": {",", "."}, "sw": {",", "."}, "ha": {",", "."}, "yo": {",", "."}, "ig": {",", "."},
	"fr": {" ", ","}, "ru": {" ", ","}, "pl": {" ", ","}, "sv": {" ", ","}, "nb": {" ", ","}, "fi": {" ", ","}, "cs": {" ", ","}, "uk": {" ", ","},
	"de": {".", ","}, "es": {".", ","}, "pt": {".", ","}, "it": {".", ","}, "nl": {".", ","}, "id": {".", ","}, "tr": {".", ","}, "da": {".", ","},
}

func localeOf(lang string) locale {
	if l, ok := locales[lang]; ok {
		return l
	}
	return locales["en"]
}

// grouped writes a whole number with its separators
func (l locale) grouped(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + l.group + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// short writes a number by the card's rules. It rounds down at the decimal: 9,999,999 is 9.9M, not 10M
func (l locale) short(v float64) string {
	v = math.Max(0, v)
	if math.Round(v) < 10_000 {
		return l.grouped(int64(math.Round(v)))
	}
	for _, u := range []struct {
		at   float64
		name string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if v < u.at {
			continue
		}
		t := int64(math.Floor(v/u.at*10 + 1e-9))
		s := strconv.FormatInt(t/10, 10)
		if t%10 != 0 {
			s += l.point + strconv.FormatInt(t%10, 10)
		}
		return s + u.name
	}
	return ""
}

// about writes a number down to its first figure: 1,284 is 1,000+, ₦1.2M is ₦1M+
func (l locale) about(v float64) string {
	if v < 10 {
		return "<10"
	}
	p := math.Pow(10, math.Floor(math.Log10(v)+1e-12))
	return l.short(math.Floor(v/p+1e-9)*p) + "+"
}

var symbols = map[string]string{"NGN": "₦", "USD": "$", "EUR": "€", "GBP": "£", "GHS": "₵", "KES": "KSh", "ZAR": "R", "INR": "₹", "UGX": "USh", "TZS": "TSh", "RWF": "FRw",
	"CAD": "C$", "AUD": "A$", "NZD": "NZ$", "JPY": "¥", "CNY": "¥", "BRL": "R$", "KRW": "₩", "TRY": "₺", "ILS": "₪", "UAH": "₴", "PHP": "₱", "VND": "₫", "XOF": "CFA", "XAF": "CFA", "EGP": "E£", "MXN": "MX$"}

func symbol(cur string) string {
	if s, ok := symbols[strings.ToUpper(cur)]; ok {
		return s
	}
	return strings.ToUpper(cur)
}

// number writes a value of a metric's unit in a mode; hidden is empty
func (l locale) number(v float64, unit, cur string, m Mode) string {
	if m == Hidden {
		return ""
	}
	if unit == unitPct { // down, never up: 99.996 is not 100
		s := strconv.FormatFloat(math.Floor(v*100+1e-6)/100, 'f', -1, 64)
		return strings.Replace(s, ".", l.point, 1) + "%"
	}
	s := ""
	if m == Rounded {
		s = l.about(v)
	} else {
		s = l.short(v)
	}
	if unit == unitMoney {
		sym := symbol(cur)
		if strings.HasPrefix(s, "<") {
			return "<" + sym + s[1:]
		}
		return sym + s
	}
	return s
}

// change writes how much a number moved: +38%, 12×, down 12%, steady
func (w *words) change(pct float64) (text, dir string) {
	switch {
	case math.Abs(pct) < 1:
		return w.t("steady"), "flat"
	case pct >= 1000:
		return localeOf(w.lang).short(math.Floor(pct/100+1)) + "×", "up"
	case pct > 0:
		return fmt.Sprintf("+%d%%", int(math.Round(pct))), "up"
	}
	return w.f("down", fmt.Sprintf("%d%%", int(math.Round(-pct)))), "down"
}
