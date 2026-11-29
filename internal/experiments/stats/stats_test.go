package stats

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
)

type rawStat struct {
	Type          string   `json:"type"`
	N             float64  `json:"n"`
	Sum           float64  `json:"sum"`
	SumSquares    float64  `json:"sum_squares"`
	M             *rawStat `json:"m"`
	D             *rawStat `json:"d"`
	Post          *rawStat `json:"post"`
	Pre           *rawStat `json:"pre"`
	SumOfProducts float64  `json:"sum_of_products"`
}

func (r *rawStat) base() base {
	if r.Type == "proportion" {
		return Proportion{Count: r.N, Sum: r.Sum}
	}
	return Mean{Count: r.N, Sum: r.Sum, SumSquares: r.SumSquares}
}

func (r *rawStat) stat() Statistic {
	switch r.Type {
	case "ratio":
		return Ratio{Count: r.N, M: r.M.base(), D: r.D.base(), SumOfProducts: r.SumOfProducts}
	case "cuped":
		return CUPED{Count: r.N, Post: r.Post.base(), Pre: r.Pre.base(), SumOfProducts: r.SumOfProducts}
	}
	return r.base()
}

// close: 1e-6 absolute, or relative for large numbers; infinities must match exactly
func close(got, want float64) bool {
	if math.IsInf(want, 0) || math.IsNaN(want) {
		return got == want || (math.IsNaN(got) && math.IsNaN(want))
	}
	return math.Abs(got-want) <= 1e-6*math.Max(1, math.Abs(want))
}

func TestGoldenAgainstGbstats(t *testing.T) {
	raw, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Compare []struct {
			A, B   rawStat
			Config struct {
				Alpha      float64 `json:"alpha"`
				Relative   bool    `json:"relative"`
				Sequential bool    `json:"sequential"`
				Tuning     float64 `json:"tuning"`
			} `json:"config"`
			Want struct {
				Expected float64    `json:"expected"`
				CI       [2]float64 `json:"ci"`
				PValue   float64    `json:"p_value"`
				StdDev   float64    `json:"stddev"`
				Error    string     `json:"error"`
			} `json:"want"`
		} `json:"compare"`
		SRM []struct {
			Users, Weights []float64
			Want           float64 `json:"want"`
		} `json:"srm"`
		T []struct {
			X, DOF, P, CDF, PPF float64
		} `json:"t"`
		Chi2 []struct{ X, K, SF float64 } `json:"chi2"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Compare) < 240 || len(g.SRM) < 60 {
		t.Fatalf("golden file too small: %d comparisons", len(g.Compare))
	}
	checked := 0
	for i, c := range g.Compare {
		cfg := Config{Alpha: c.Config.Alpha, Relative: c.Config.Relative, Sequential: c.Config.Sequential, Tuning: c.Config.Tuning}
		r := Compare(c.A.stat(), c.B.stat(), cfg)
		w := c.Want
		if (r.Error != "") != (w.Error != "") {
			t.Fatalf("case %d (%s): error %q, gbstats %q", i, c.A.Type, r.Error, w.Error)
		}
		if w.Error != "" {
			continue
		}
		checked++
		for _, p := range []struct {
			name      string
			got, want float64
		}{{"expected", r.Expected, w.Expected}, {"ci low", r.CI[0], w.CI[0]}, {"ci high", r.CI[1], w.CI[1]}, {"p", r.PValue, w.PValue}, {"stddev", r.StdDev, w.StdDev}} {
			if !close(p.got, p.want) {
				t.Errorf("case %d (%s, %+v): %s = %.12g, gbstats %.12g", i, c.A.Type, c.Config, p.name, p.got, p.want)
			}
		}
	}
	if checked < 230 {
		t.Fatalf("only %d comparisons had numbers to check", checked)
	}
	t.Logf("%d comparisons agree with gbstats", checked)
	for i, c := range g.SRM {
		if got := SRM(c.Users, c.Weights); !close(got, c.Want) {
			t.Errorf("srm %d %v: %.12g, gbstats %.12g", i, c.Users, got, c.Want)
		}
	}
	for _, c := range g.T {
		if c.P != 0 {
			if got := TPPF(c.P, c.DOF); !close(got, c.PPF) {
				t.Errorf("t.ppf(%g, %g) = %.12g, scipy %.12g", c.P, c.DOF, got, c.PPF)
			}
		} else if got := TCDF(c.X, c.DOF); !close(got, c.CDF) {
			t.Errorf("t.cdf(%g, %g) = %.12g, scipy %.12g", c.X, c.DOF, got, c.CDF)
		}
	}
	for _, c := range g.Chi2 {
		if got := Chi2SF(c.X, c.K); !close(got, c.SF) {
			t.Errorf("chi2.sf(%g, %g) = %.12g, scipy %.12g", c.X, c.K, got, c.SF)
		}
	}
}

// Holm against the textbook: p = .01 .04 .03 .005 over 4 tests
func TestHolm(t *testing.T) {
	got := Holm([]float64{0.01, 0.04, 0.03, 0.005})
	want := []float64{0.03, 0.06, 0.06, 0.02}
	for i := range want {
		if !close(got[i], want[i]) {
			t.Fatalf("holm: %v, want %v", got, want)
		}
	}
	if fmt.Sprint(Holm(nil)) != "[]" {
		t.Fatal("holm of nothing")
	}
}
