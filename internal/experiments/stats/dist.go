package stats

import "math"

/* Distributions the tests need, without scipy: Student's t (CDF and quantile) and the chi-squared
 * survival function. Built on the regularized incomplete beta and gamma functions (continued
 * fractions as in Numerical Recipes, 3rd ed., 6.2 and 6.4), accurate far past the 1e-6 the golden
 * tests ask of the results. */

const (
	eps   = 1e-15
	tiny  = 1e-300
	iters = 500
)

// betacf: the continued fraction for the incomplete beta function
func betacf(a, b, x float64) float64 {
	qab, qap, qam := a+b, a+1, a-1
	c, d := 1.0, 1-qab*x/qap
	if math.Abs(d) < tiny {
		d = tiny
	}
	d = 1 / d
	h := d
	for m := 1; m <= iters; m++ {
		fm := float64(m)
		m2 := 2 * fm
		aa := fm * (b - fm) * x / ((qam + m2) * (a + m2))
		d = 1 + aa*d
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = 1 + aa/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		h *= d * c
		aa = -(a + fm) * (qab + fm) * x / ((a + m2) * (qap + m2))
		d = 1 + aa*d
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = 1 + aa/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < eps {
			break
		}
	}
	return h
}

// betaInc is the regularized incomplete beta function I_x(a, b)
func betaInc(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	lab, _ := math.Lgamma(a + b)
	front := math.Exp(lab - la - lb + a*math.Log(x) + b*math.Log1p(-x))
	if x < (a+1)/(a+b+2) {
		return front * betacf(a, b, x) / a
	}
	return 1 - front*betacf(b, a, 1-x)/b
}

// TCDF is Student's t cumulative distribution with dof degrees of freedom
func TCDF(t, dof float64) float64 {
	if math.IsInf(dof, 1) || dof > 1e10 {
		return 0.5 * math.Erfc(-t/math.Sqrt2)
	}
	x := dof / (dof + t*t)
	tail := 0.5 * betaInc(dof/2, 0.5, x)
	if t > 0 {
		return 1 - tail
	}
	return tail
}

// tSF is 1 - TCDF, computed without cancellation for large t
func tSF(t, dof float64) float64 { return TCDF(-t, dof) }

// TPPF is the quantile of Student's t: the t with TCDF(t) = p
func TPPF(p, dof float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}
	if p == 0.5 {
		return 0
	}
	if p < 0.5 {
		return -TPPF(1-p, dof)
	}
	// bracket, then bisect to the last representable bit (monotone, so this cannot fail)
	lo, hi := 0.0, 1.0
	for TCDF(hi, dof) < p {
		lo, hi = hi, hi*2
		if hi > 1e12 {
			break
		}
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		if mid == lo || mid == hi {
			break
		}
		if TCDF(mid, dof) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// gammaQ is the regularized upper incomplete gamma Q(a, x)
func gammaQ(a, x float64) float64 {
	if x <= 0 {
		return 1
	}
	lga, _ := math.Lgamma(a)
	if x < a+1 {
		// series for P, then 1 - P
		ap, sum := a, 1/a
		del := sum
		for n := 0; n < iters; n++ {
			ap++
			del *= x / ap
			sum += del
			if math.Abs(del) < math.Abs(sum)*eps {
				break
			}
		}
		return 1 - sum*math.Exp(-x+a*math.Log(x)-lga)
	}
	// continued fraction for Q
	b := x + 1 - a
	c, d := 1/tiny, 1/b
	h := d
	for i := 1; i <= iters; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2
		d = an*d + b
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = b + an/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < eps {
			break
		}
	}
	return math.Exp(-x+a*math.Log(x)-lga) * h
}

// Chi2SF is the chi-squared survival function with k degrees of freedom
func Chi2SF(x, k float64) float64 { return gammaQ(k/2, x/2) }
