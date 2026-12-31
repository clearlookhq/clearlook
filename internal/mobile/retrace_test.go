package mobile

import (
	"strings"
	"testing"

	errtrack "github.com/clearlookhq/clearlook/internal/errors"
)

const mapping = `# compiler: R8
com.shop.Checkout -> a.b:
# {"id":"sourceFile","fileName":"Checkout.kt"}
    int total -> a
    1:4:void pay(int):40:43 -> c
    5:5:void com.shop.Logger.log(java.lang.String):12:12 -> c
    5:5:void pay(int):44 -> c
    void plain() -> d
com.shop.PaymentError -> a.e:
`

func TestRetrace(t *testing.T) {
	m, err := ParseMapping(strings.NewReader(mapping))
	if err != nil {
		t.Fatal(err)
	}
	// a line inside a plain range
	got, ok := m.Retrace(errtrack.Frame{Module: "a.b", Function: "c", File: "SourceFile", Line: 3})
	if !ok || len(got) != 1 || got[0].Module != "com.shop.Checkout" || got[0].Function != "pay" || got[0].Line != 42 || got[0].File != "Checkout.kt" {
		t.Fatalf("range: %+v", got)
	}
	// an inlined line: the inner method first, then its caller
	got, _ = m.Retrace(errtrack.Frame{Module: "a.b", Function: "c", Line: 5})
	if len(got) != 2 || got[0].Module != "com.shop.Logger" || got[0].Function != "log" || got[0].Line != 12 || got[1].Function != "pay" || got[1].Line != 44 {
		t.Fatalf("inlined: %+v", got)
	}
	// no line info
	got, _ = m.Retrace(errtrack.Frame{Module: "a.b", Function: "d"})
	if got[0].Function != "plain" {
		t.Fatalf("plain: %+v", got)
	}
	// a class the map doesn't know stays as it was
	if got, ok := m.Retrace(errtrack.Frame{Module: "okhttp3.Call", Function: "execute", Line: 9}); ok || got[0].Module != "okhttp3.Call" {
		t.Fatalf("unknown: %+v", got)
	}
	e := errtrack.Event{Exceptions: []errtrack.Exception{{Type: "a.e", Frames: []errtrack.Frame{{Module: "a.b", Function: "c", Line: 1}}}}}
	m.RetraceEvent(&e)
	if e.Exceptions[0].Type != "com.shop.PaymentError" || e.Exceptions[0].Frames[0].Line != 40 {
		t.Fatalf("event: %+v", e.Exceptions[0])
	}
}
