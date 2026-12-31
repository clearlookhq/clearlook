// Package ua reads browser, OS and device type from a User-Agent (PRD 9.8) and flags bots (9.9).
// It covers the agents that make up nearly all real traffic; anything else reads as empty, never wrong.
package ua

import (
	"regexp"
	"strings"
)

type Agent struct {
	Browser        string
	BrowserVersion string
	OS             string
	OSVersion      string
	DeviceType     string
	IsBot          bool
}

var bot = regexp.MustCompile(`(?i)bot|crawl|spider|slurp|headless|lighthouse|pingdom|uptime|monitor|preview|facebookexternalhit|curl|wget|python-requests|httpclient|go-http|axios|node-fetch|okhttp`)

// browsers in the order that matters: in-app browsers first (they say "Safari" or "Chrome" too, and
// people opened the link inside that app), then Edge and Opera (they say "Chrome"); Chrome says "Safari".
// A pattern's first group is the version, when the app gives one.
var browsers = []struct {
	name string
	re   *regexp.Regexp
}{
	{"Instagram app", regexp.MustCompile(`Instagram (\d+)`)},
	{"Threads app", regexp.MustCompile(`Barcelona (\d+)`)},
	{"Facebook app", regexp.MustCompile(`FBAN/FB|FB_IAB/|FBAV/(\d+)`)},
	{"Messenger app", regexp.MustCompile(`FBAN/Messenger|Orca-Android`)},
	{"X app", regexp.MustCompile(`Twitter for (?:iPhone|iPad)|TwitterAndroid`)},
	{"TikTok app", regexp.MustCompile(`musical_ly|BytedanceWebview|TikTok (\d+)`)},
	{"LinkedIn app", regexp.MustCompile(`LinkedInApp(?:/(\d+))?`)},
	{"Snapchat app", regexp.MustCompile(`Snapchat/(\d+)`)},
	{"Pinterest app", regexp.MustCompile(`\[?Pinterest/(?:iOS|Android)|Pinterest/(\d+)`)},
	{"Google app", regexp.MustCompile(`GSA/(\d+)`)},
	{"Edge", regexp.MustCompile(`Edg(?:e|A|iOS)?/(\d+)`)},
	{"Opera", regexp.MustCompile(`(?:OPR|Opera)/(\d+)`)},
	{"Samsung Internet", regexp.MustCompile(`SamsungBrowser/(\d+)`)},
	{"Yandex", regexp.MustCompile(`YaBrowser/(\d+)`)},
	{"Vivaldi", regexp.MustCompile(`Vivaldi/(\d+)`)},
	{"Firefox", regexp.MustCompile(`(?:Firefox|FxiOS)/(\d+)`)},
	{"Chrome", regexp.MustCompile(`(?:Chrome|CriOS)/(\d+)`)},
	{"Mobile Safari", regexp.MustCompile(`Version/(\d+)[^ ]* Mobile/[^ ]+ Safari/`)},
	{"Safari", regexp.MustCompile(`Version/(\d+)[^ ]* Safari/`)},
}

var (
	iosRe     = regexp.MustCompile(`(?:iPhone|iPad|iPod).*? OS (\d+)[_.](\d+)`)
	androidRe = regexp.MustCompile(`Android (\d+(?:\.\d+)?)`)
	winRe     = regexp.MustCompile(`Windows NT (\d+\.\d+)`)
	macRe     = regexp.MustCompile(`Mac OS X (\d+)[_.](\d+)`)
)

var windows = map[string]string{"10.0": "10", "6.3": "8.1", "6.2": "8", "6.1": "7"}

// Parse reads one User-Agent.
func Parse(s string) Agent {
	a := Agent{IsBot: s == "" || bot.MatchString(s)}
	if s == "" {
		return a
	}
	for _, b := range browsers {
		if m := b.re.FindStringSubmatch(s); m != nil {
			a.Browser = b.name
			if len(m) > 1 {
				a.BrowserVersion = m[1]
			}
			// Chrome on a phone or tablet reads as Mobile Chrome (as Mobile Safari does)
			if b.name == "Chrome" && (strings.Contains(s, "Mobile") || strings.Contains(s, "CriOS") || strings.Contains(s, "Android")) {
				a.Browser = "Mobile Chrome"
			}
			break
		}
	}
	switch {
	case iosRe.MatchString(s):
		m := iosRe.FindStringSubmatch(s)
		a.OS, a.OSVersion = "iOS", m[1]+"."+m[2]
	case androidRe.MatchString(s):
		a.OS, a.OSVersion = "Android", androidRe.FindStringSubmatch(s)[1]
	case winRe.MatchString(s):
		a.OS, a.OSVersion = "Windows", windows[winRe.FindStringSubmatch(s)[1]]
	case strings.Contains(s, "CrOS"):
		a.OS = "Chrome OS"
	case macRe.MatchString(s):
		m := macRe.FindStringSubmatch(s)
		a.OS, a.OSVersion = "macOS", m[1]+"."+m[2]
	case strings.Contains(s, "Linux"):
		a.OS = "Linux"
	}
	switch {
	case strings.Contains(s, "iPad") || (strings.Contains(s, "Android") && !strings.Contains(s, "Mobile")) || strings.Contains(s, "Tablet"):
		a.DeviceType = "Tablet"
	case strings.Contains(s, "Mobi") || strings.Contains(s, "iPhone") || strings.Contains(s, "iPod"):
		a.DeviceType = "Mobile"
	default:
		a.DeviceType = "Desktop"
	}
	return a
}
