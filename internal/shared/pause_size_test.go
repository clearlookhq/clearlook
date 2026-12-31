package shared

import "testing"

// a 1 GB box (800 MB limit) pauses at 480 MB and 40 sites; set values win; no limit changes nothing
func TestSizeFor(t *testing.T) {
	s := &Service{}
	s.SizeFor(800 << 20)
	if s.RSSBytes != 480<<20 || s.TenantCap != 40 {
		t.Fatalf("%d MB %d sites", s.RSSBytes>>20, s.TenantCap)
	}
	s = &Service{RSSBytes: 100 << 20, TenantCap: 7}
	s.SizeFor(800 << 20)
	if s.RSSBytes != 100<<20 || s.TenantCap != 7 {
		t.Fatal("overrides lost")
	}
	s = &Service{}
	s.SizeFor(0)
	if s.RSSBytes != 0 || s.TenantCap != 0 {
		t.Fatal("no limit should leave the defaults")
	}
}
