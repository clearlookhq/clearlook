package errors

import "testing"

func TestSeverity(t *testing.T) {
	no := false
	for _, c := range []struct {
		a    Alert
		want string
	}{
		{Alert{Environment: "production", Level: "error", Handled: &no}, "info"},     // a new small error: the bell only
		{Alert{Environment: "production", Level: "fatal"}, "warning"},                // a crash
		{Alert{Environment: "", Level: "error", Regressed: true}, "warning"},         // a fixed error came back
		{Alert{Environment: "production", Level: "error", Escalated: 50}, "warning"}, // kept happening
		{Alert{Environment: "staging", Level: "fatal"}, "info"},                      // not production
	} {
		if got := Severity(c.a); got != c.want {
			t.Errorf("%+v = %s, want %s", c.a, got, c.want)
		}
	}
}
