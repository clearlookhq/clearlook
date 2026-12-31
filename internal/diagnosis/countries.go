package diagnosis

import (
	_ "embed"
	"strings"
	"sync"
)

// Search Console names countries by three letters: ISO 3166 codes with CLDR's English names
//
//go:embed countries.txt
var countriesTXT string

var countryNames = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(countriesTXT), "\n") {
		code, name, _ := strings.Cut(l, " ")
		m[code] = name
	}
	return m
})

// countryName turns Search Console's three letters (ken) into a name (Kenya)
func countryName(iso3 string) string { return countryNames()[strings.ToLower(iso3)] }

// visits carry the two letter codes instead
//
//go:embed countries2.txt
var countries2TXT string

var countries2 = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(countries2TXT), "\n") {
		code, name, _ := strings.Cut(l, " ")
		m[code] = name
	}
	return m
})

// placeName turns NG into Nigeria
func placeName(iso2 string) string {
	if n := countries2()[strings.ToLower(iso2)]; n != "" {
		return n
	}
	return iso2
}
