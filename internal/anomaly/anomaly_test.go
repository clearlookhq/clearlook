package anomaly

import "testing"

func TestJudge(t *testing.T) {
	cases := []struct {
		name   string
		actual float64
		base   []float64
		r      Rule
		want   bool
		dir    string
	}{
		{"usual Tuesday", 200, []float64{190, 210, 205, 195}, visitorsRule, false, "up"},
		{"traffic halved", 90, []float64{190, 210, 205, 195}, visitorsRule, true, "down"},
		{"tiny site wobble", 2, []float64{9, 11, 10, 12}, visitorsRule, false, "down"},
		{"flat history, small dip", 170, []float64{200, 200, 200, 200}, visitorsRule, false, "down"},
		{"errors tripled", 60, []float64{18, 22, 20, 21}, errorsRule, true, "up"},
		{"a few errors", 6, []float64{1, 2, 1, 0}, errorsRule, false, "up"},
		{"conversion fell", 2.0, []float64{4.1, 3.9, 4.2, 4.0}, conversionRule, true, "down"},
		{"too little history", 50, []float64{200, 200}, visitorsRule, false, ""},
		// a small site's lucky hour: 24 against a steady 12 to 15 is chance (√13 ≈ 3.6), not news
		{"small site, lucky hour", 24, []float64{11, 12, 12, 15}, visitorsRule, false, "up"},
		{"small site, real spike", 45, []float64{11, 12, 12, 15}, visitorsRule, true, "up"},
	}
	for _, c := range cases {
		got, _, dir := Judge(c.actual, c.base, c.r)
		if got != c.want || (c.dir != "" && dir != c.dir) {
			t.Errorf("%s: got %v %s, want %v %s", c.name, got, dir, c.want, c.dir)
		}
	}
}
