// Package stats is the experiment engine's statistics (feature flags PRD FX-11; main PRD EX-06,
// EX-08 to EX-11, EX-15, EX-30): a port of GrowthBook's gbstats 0.8.0 frequentist core to Go, so
// the server needs no Python. testdata/golden.json is written by gbstats itself
// (testdata/gen_golden.py) and every case must agree to 1e-6.
//
//	statistics  per-variation sums: a mean, a proportion, a ratio, and CUPED (regression
//	            adjusted on the same metric before exposure)
//	tests       the two-sided Welch t-test and the sequential test (confidence sequences,
//	            Waudby-Smith et al. 2023: safe to check every day), relative or absolute
//	checks      sample ratio mismatch (chi-squared) and Holm's correction for secondary metrics
package stats

import (
	"math"
	"sort"
)

// Statistic is one variation's numbers for one metric
type Statistic interface {
	N() float64
	Mean() float64
	Variance() float64
	// UnadjustedMean is the mean before CUPED (the denominator of a relative lift)
	UnadjustedMean() float64
}

// Mean: a metric averaged over people (sum and sum of squares of each person's value)
type Mean struct{ Count, Sum, SumSquares float64 }

func (s Mean) N() float64 { return s.Count }
func (s Mean) Mean() float64 {
	if s.Count == 0 {
		return 0
	}
	return s.Sum / s.Count
}
func (s Mean) Variance() float64 {
	if s.Count <= 1 {
		return 0
	}
	return (s.SumSquares - s.Sum*s.Sum/s.Count) / (s.Count - 1)
}
func (s Mean) UnadjustedMean() float64 { return s.Mean() }

// Proportion: a yes/no metric (Sum people out of Count converted)
type Proportion struct{ Count, Sum float64 }

func (s Proportion) N() float64 { return s.Count }
func (s Proportion) Mean() float64 {
	if s.Count == 0 {
		return 0
	}
	return s.Sum / s.Count
}
func (s Proportion) Variance() float64       { m := s.Mean(); return m * (1 - m) }
func (s Proportion) UnadjustedMean() float64 { return s.Mean() }

// base is a Mean or a Proportion: what a ratio and CUPED are built from
type base interface {
	Statistic
	sum() float64
	sumSquares() float64
}

func (s Mean) sum() float64              { return s.Sum }
func (s Mean) sumSquares() float64       { return s.SumSquares }
func (s Proportion) sum() float64        { return s.Sum }
func (s Proportion) sumSquares() float64 { return s.Sum }

// Ratio: a metric over another per person (revenue per order), by the delta method
type Ratio struct {
	Count         float64
	M, D          base
	SumOfProducts float64 // Σ m·d over people
}

func (s Ratio) N() float64 { return s.Count }
func (s Ratio) Mean() float64 {
	if s.D.sum() == 0 {
		return 0
	}
	return s.M.sum() / s.D.sum()
}
func (s Ratio) covariance() float64 {
	if s.Count <= 1 {
		return 0
	}
	return (s.SumOfProducts - s.M.sum()*s.D.sum()/s.Count) / (s.Count - 1)
}
func (s Ratio) Variance() float64 {
	dm := s.D.Mean()
	if dm == 0 || s.Count <= 1 {
		return 0
	}
	mm := s.M.Mean()
	return s.M.Variance()/(dm*dm) - 2*s.covariance()*mm/(dm*dm*dm) + mm*mm*s.D.Variance()/(dm*dm*dm*dm)
}
func (s Ratio) UnadjustedMean() float64 { return s.Mean() }

// CUPED: the metric after exposure, adjusted by the same metric before it (EX-10)
type CUPED struct {
	Count         float64
	Post, Pre     base
	SumOfProducts float64 // Σ post·pre over people
	Theta         float64 // set by the test from both variations together
}

func (s CUPED) N() float64              { return s.Count }
func (s CUPED) Mean() float64           { return s.Post.Mean() - s.Theta*s.Pre.Mean() }
func (s CUPED) UnadjustedMean() float64 { return s.Post.Mean() }
func (s CUPED) covariance() float64 {
	if s.Count <= 1 {
		return 0
	}
	return (s.SumOfProducts - s.Post.sum()*s.Pre.sum()/s.Count) / (s.Count - 1)
}
func (s CUPED) Variance() float64 {
	if s.Count <= 1 {
		return 0
	}
	return s.Post.Variance() + s.Theta*s.Theta*s.Pre.Variance() - 2*s.Theta*s.covariance()
}

func joint(a, b base, n float64) base {
	if _, ok := a.(Proportion); ok {
		return Proportion{Count: n, Sum: a.sum() + b.sum()}
	}
	return Mean{Count: n, Sum: a.sum() + b.sum(), SumSquares: a.sumSquares() + b.sumSquares()}
}

// theta: the CUPED coefficient from both variations pooled (gbstats compute_theta)
func theta(a, b CUPED) float64 {
	n := a.Count + b.Count
	post, pre := joint(a.Post, b.Post, n), joint(a.Pre, b.Pre, n)
	if pre.Variance() == 0 || post.Variance() == 0 {
		return 0
	}
	j := CUPED{Count: n, Post: post, Pre: pre, SumOfProducts: a.SumOfProducts + b.SumOfProducts}
	return j.covariance() / pre.Variance()
}

// Config of a test
type Config struct {
	Alpha      float64 // 0.05 by default
	Relative   bool    // lift as a share of control (the default); else the absolute difference
	Sequential bool    // confidence sequences: safe to look every day (the default, EX-09)
	Tuning     float64 // sequential tuning parameter, 5000 by default
}

// Default: relative lift, sequential, alpha 0.05
func Default() Config { return Config{Alpha: 0.05, Relative: true, Sequential: true, Tuning: 5000} }

// Result of comparing a variation with control
type Result struct {
	Expected float64    `json:"expected"`
	CI       [2]float64 `json:"ci"`
	PValue   float64    `json:"p_value"`
	StdDev   float64    `json:"stddev"`
	Error    string     `json:"error,omitempty"`
}

// errors gbstats reports, by their meaning
const (
	ErrBaselineZero = "baseline_zero" // control's mean is 0, so a relative lift has no meaning
	ErrZeroVariance = "zero_variance" // a variation has no spread yet
)

// Compare variation b with control a
func Compare(a, b Statistic, c Config) Result {
	if c.Alpha == 0 {
		c.Alpha = 0.05
	}
	if c.Tuning == 0 {
		c.Tuning = 5000
	}
	if ca, ok := a.(CUPED); ok {
		if cb, ok := b.(CUPED); ok {
			th := theta(ca, cb)
			if th == 0 {
				a, b = ca.Post, cb.Post // no variance before: plain test
			} else {
				ca.Theta, cb.Theta = th, th
				a, b = ca, cb
			}
		}
	}
	empty := func(e string) Result { return Result{PValue: 1, Error: e} }
	if a.Mean() == 0 || a.UnadjustedMean() == 0 {
		return empty(ErrBaselineZero)
	}
	if a.Variance() <= 0 || b.Variance() <= 0 {
		return empty(ErrZeroVariance)
	}
	ma, mb, mau := a.Mean(), b.Mean(), a.UnadjustedMean()
	mbu := b.UnadjustedMean()
	va, vb, na, nb := a.Variance(), b.Variance(), a.N(), b.N()
	var est, v float64
	if c.Relative {
		est = (mb - ma) / mau
		v = vb/(mau*mau*nb) + va*mbu*mbu/(mau*mau*mau*mau*na)
	} else {
		est = mb - ma
		v = vb/nb + va/na
	}
	sd := math.Sqrt(v)
	r := Result{Expected: est, StdDev: sd}
	if c.Sequential {
		n := na + nb
		rho := math.Sqrt((-2*math.Log(c.Alpha) + math.Log(-2*math.Log(c.Alpha)+1)) / c.Tuning)
		s2 := v * n
		w := math.Sqrt(s2) * math.Sqrt(2*(n*rho*rho+1)*math.Log(math.Sqrt(n*rho*rho+1)/c.Alpha)/((n*rho)*(n*rho)))
		r.CI = [2]float64{est - w, est + w}
		st2 := est * est * n / v
		tr := n*rho*rho + 1
		e := math.Exp(rho*rho*st2/(2*tr)) / math.Sqrt(tr)
		r.PValue = math.Min(1/e, 1)
		return r
	}
	dof := math.Pow(vb/nb+va/na, 2) / (vb*vb/(nb*nb*(nb-1)) + va*va/(na*na*(na-1)))
	r.PValue = 2 * tSF(math.Abs(est/sd), dof)
	w := TPPF(1-c.Alpha/2, dof) * sd
	r.CI = [2]float64{est - w, est + w}
	return r
}

// SRM: the chance of a split at least this far from the weights if assignment worked (gbstats
// check_srm); below 0.001 the results page stops and says the split is off (EX-17)
func SRM(users, weights []float64) float64 {
	total := 0.0
	for _, u := range users {
		total += u
	}
	if total == 0 {
		return 1
	}
	tw := 0.0
	for _, w := range weights {
		tw += w
	}
	x := 0.0
	for i, o := range users {
		if weights[i] <= 0 {
			continue
		}
		e := weights[i] / tw * total
		x += (o - e) * (o - e) / e
	}
	return Chi2SF(x, float64(len(users)-1))
}

// Holm adjusts p-values for several secondary metrics (Holm-Bonferroni, step-down): sort them,
// multiply the k-th smallest by (m-k+1), keep them non-decreasing, cap at 1
func Holm(p []float64) []float64 {
	m := len(p)
	idx := make([]int, m)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return p[idx[i]] < p[idx[j]] })
	out := make([]float64, m)
	run := 0.0
	for k, i := range idx {
		v := math.Min(1, float64(m-k)*p[i])
		run = math.Max(run, v)
		out[i] = run
	}
	return out
}
