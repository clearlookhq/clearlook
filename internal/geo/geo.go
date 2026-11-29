// Package geo turns a visitor's IP into a country on arrival (PRD 9.7). The IP is never stored.
//
//	built in   the DB-IP Lite country file (CC BY 4.0, monthly), so every install shows
//	           countries offline from the first event; PostHog self-hosters see "Unknown"
//	your own   GEO_MMDB_PATH points at another MMDB (a DB-IP city file, or MaxMind GeoLite2
//	           under the operator's own licence); MaxMind is never bundled
//	order      a trusted proxy header (CF-IPCountry) first, then this
//	credit     DB-IP asks for a link on pages that show its results: Attribution below
package geo

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"log/slog"
	"math"
	"net"
	"os"
	"strings"
	"sync"

	"github.com/oschwald/maxminddb-golang"
)

//go:embed dbip-country-lite.mmdb.gz
var builtin []byte

// Attribution is the credit DB-IP's licence asks for wherever its results are shown
const Attribution = "IP geolocation by DB-IP"
const AttributionURL = "https://db-ip.com"

type DB struct {
	mu     sync.RWMutex
	r      *maxminddb.Reader
	Source string // "DB-IP Lite (built in)" or the file's path
}

var (
	once sync.Once
	def  *DB
)

// Default is the database in use: GEO_MMDB_PATH if set and readable, else the built-in file.
// It is opened once, on first use.
func Default() *DB {
	once.Do(func() {
		if p := os.Getenv("GEO_MMDB_PATH"); p != "" {
			if r, err := maxminddb.Open(p); err == nil {
				def = &DB{r: r, Source: p}
				return
			} else {
				slog.Warn("geo: GEO_MMDB_PATH could not be opened; using the built-in country file", "path", p, "err", err)
			}
		}
		zr, err := gzip.NewReader(bytes.NewReader(builtin))
		if err != nil {
			slog.Error("geo: built-in file", "err", err)
			return
		}
		b, err := io.ReadAll(zr)
		if err != nil {
			slog.Error("geo: built-in file", "err", err)
			return
		}
		r, err := maxminddb.FromBytes(b)
		if err != nil {
			slog.Error("geo: built-in file", "err", err)
			return
		}
		def = &DB{r: r, Source: "DB-IP Lite (built in)"}
	})
	return def
}

type record struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
}

// Country is the two-letter code for an IP, or "" for a private address or a miss
func (d *DB) Country(ip string) string {
	if d == nil {
		return ""
	}
	a := net.ParseIP(strings.TrimSpace(ip))
	if a == nil || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return ""
	}
	d.mu.RLock()
	r := d.r
	d.mu.RUnlock()
	if r == nil {
		return ""
	}
	var rec record
	if err := r.Lookup(a, &rec); err != nil {
		return ""
	}
	return strings.ToUpper(rec.Country.ISOCode)
}

type cityRecord struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
}

// Place is where an IP is, as far as a city file says: the country, the state or province (its
// English name, "California", "Lagos", "England"; or an ISO 3166-2 code when the file has one),
// the city, and the city's position rounded to about a kilometre. Never finer than a city; with the
// built-in country file only Country is set.
type Place struct {
	Country, Region, City string
	Lat, Lon              float64
}

// Place looks an IP up in a city file (GEO_MMDB_PATH, or the monthly DB-IP city file)
func (d *DB) Place(ip string) Place {
	if d == nil {
		return Place{}
	}
	d.mu.RLock()
	r := d.r
	d.mu.RUnlock()
	if r == nil {
		return Place{}
	}
	a := net.ParseIP(strings.TrimSpace(ip))
	if a == nil || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return Place{}
	}
	var rec cityRecord
	if err := r.Lookup(a, &rec); err != nil {
		return Place{}
	}
	p := Place{Country: strings.ToUpper(rec.Country.ISOCode), City: rec.City.Names["en"]}
	if len(rec.Subdivisions) > 0 {
		if code := rec.Subdivisions[0].ISOCode; code != "" && p.Country != "" {
			p.Region = p.Country + "-" + strings.ToUpper(code)
		} else {
			p.Region = rec.Subdivisions[0].Names["en"]
		}
	}
	if p.City != "" {
		p.Lat = math.Round(rec.Location.Latitude*100) / 100
		p.Lon = math.Round(rec.Location.Longitude*100) / 100
	}
	return p
}
