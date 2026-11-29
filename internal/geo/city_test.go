package geo

import (
	"os"
	"testing"

	"github.com/oschwald/maxminddb-golang"
)

// with a real DB-IP city file (GEO_CITY_TEST=path), well-known addresses land in their state and city
func TestPlaceWithCityFile(t *testing.T) {
	path := os.Getenv("GEO_CITY_TEST")
	if path == "" {
		t.Skip("set GEO_CITY_TEST to a DB-IP city file")
	}
	r, err := maxminddb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := &DB{r: r}
	for ip, want := range map[string]string{"8.8.8.8": "US", "1.1.1.1": "AU", "41.58.0.1": "NG"} {
		p := d.Place(ip)
		t.Logf("%s → %+v", ip, p)
		if p.Country != want || p.City == "" || p.Region == "" || p.Lat == 0 {
			t.Errorf("%s: %+v", ip, p)
		}
	}
	if (d.Place("10.0.0.1") != Place{}) {
		t.Error("a private address got a place")
	}
}
