package imports

import (
	"archive/zip"
	"bytes"
	"testing"
)

// shaped like a GA4 Explorations export: a "#" header, then the table
const ga4Pages = "\ufeff# ----------------------------------------\r\n# Free form 1\r\n# Account: Shop, Inc\r\n# Property: shop.test\r\n# ----------------------------------------\r\n#\r\n# All users\r\n# Start date: 20260301\r\n# End date: 20260302\r\nDate,Page path and screen class,Total users,Sessions,Views,Bounce rate,Average session duration\r\n" +
	"20260301,/,100,120,300,0.5,60\r\n20260301,/pricing,40,45,60,0.2,30\r\n20260302,/,90,100,250,0.4,00:01:00\r\n20260302,(not set),5,5,5,1,0\r\n"

const ga4Channels = "# Start date: 20260301\nDate,Session default channel group,Session source / medium,Country,Device category,Active users,Sessions,Engaged sessions\n" +
	"20260301,Organic Search,google / organic,United States,desktop,70,80,60\n20260301,Direct,(direct) / (none),Germany,mobile,30,40,10\n" +
	"20260302,Referral,news.ycombinator.com / referral,Türkiye,tablet,50,100,50\n"

// a Reports snapshot chart: days counted from the start date, no other dimension
const ga4Chart = "# Start date: 20260301\n# End date: 20260302\n\nNth day,Active users\n0000,130\n0001,95\n\n# a later table of the same file\nPage title,Views\nHome,550\n"

func TestGA4(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"pages.csv": ga4Pages, "channels.csv": ga4Channels, "__MACOSX/._x.csv": "junk", "notes.txt": "x"} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	p, err := GA4("ga4.zip", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range p.Rows {
		got[r.Date.Format("0102")+"|"+r.Dimension+"|"+r.Key+"|v"] = r.Visitors
		got[r.Date.Format("0102")+"|"+r.Dimension+"|"+r.Key+"|n"] = r.Visits
		got[r.Date.Format("0102")+"|"+r.Dimension+"|"+r.Key+"|b"] = r.Bounces
		got[r.Date.Format("0102")+"|"+r.Dimension+"|"+r.Key+"|d"] = r.Duration
		got[r.Date.Format("0102")+"|"+r.Dimension+"|"+r.Key+"|pv"] = r.Pageviews
	}
	want := map[string]int64{
		"0301|pathname|/|v": 100, "0301|pathname|/|b": 60, "0301|pathname|/|d": 7200, "0301|pathname|/pricing|pv": 60,
		"0302|pathname|/|d":             6000,
		"0301|channel|Organic Search|n": 80, "0301|channel|Direct|b": 30,
		"0301|referrer_domain|google.com|v": 70, "0301|utm_medium|organic|n": 80,
		"0301|country_code|US|v": 70, "0301|country_code|DE|v": 30, "0302|country_code|TR|v": 50,
		"0301|device_type|Desktop|v": 70, "0301|device_type|Mobile|v": 30, "0302|device_type|Tablet|n": 100,
		// no date-only table: totals come from the device table
		"0301|||v": 100, "0301|||n": 120, "0302|||n": 100,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d", k, got[k], v)
		}
	}
	if _, ok := got["0301|referrer_domain||v"]; ok {
		t.Error("(direct) should not be a source")
	}
	if _, ok := got["0302|pathname|(not set)|v"]; ok {
		t.Error("(not set) should be left out")
	}
	if p.From.Format("0102") != "0301" || p.To.Format("0102") != "0302" {
		t.Errorf("range %v to %v", p.From, p.To)
	}

	// one Reports file: the Nth day chart becomes the day totals; the table without a date is ignored
	c, err := GA4("snapshot.csv", []byte(ga4Chart))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rows) != 2 || c.Rows[0].Dimension != "" || c.Rows[0].Visitors != 130 || c.Rows[1].Date.Format("0102") != "0302" {
		t.Errorf("chart rows %+v", c.Rows)
	}

	// a file with no Date column says how to fix it
	if _, err := GA4("pages.csv", []byte("Page path,Views\n/,10\n")); err == nil {
		t.Error("want an error without a Date column")
	}
}
