package geo

import "testing"

func TestBuiltInCountries(t *testing.T) {
	d := Default()
	if d == nil {
		t.Fatal("the built-in file did not open")
	}
	cases := map[string]string{
		"8.8.8.8":        "US",
		"81.2.69.142":    "GB",
		"10.0.0.1":       "",
		"127.0.0.1":      "",
		"not an address": "",
	}
	if d.Country("2001:4860::1") == "" {
		t.Error("an IPv6 address should get a country")
	}
	for ip, want := range cases {
		if got := d.Country(ip); got != want {
			t.Errorf("Country(%q) = %q, want %q", ip, got, want)
		}
	}
}
