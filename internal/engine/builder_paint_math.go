// SPDX-License-Identifier: MPL-2.0

package engine

import "math"

// Math.sin(), Math.cos(), Math.tan() and Math.pow() of V8 are nearly always correctly
// rounded, while the ones of Go often differ in the last digit, which shows in
// gradients: they're written with all their digits. So these are computed with
// twice the precision of a float64, and then rounded.

// paintDD is the unevaluated sum of two numbers, the second of which is at most
// half a unit in the last place of the first.
type paintDD struct{ hi, lo float64 }

func paintDDSum(a, b float64) paintDD {
	s := a + b
	t := s - a
	return paintDD{s, (a - (s - t)) + (b - t)}
}

func paintDDProduct(a, b float64) paintDD {
	p := float64(a * b)
	return paintDD{p, math.FMA(a, b, -p)}
}

func (a paintDD) add(b paintDD) paintDD {
	s, t := paintDDSum(a.hi, b.hi), paintDDSum(a.lo, b.lo)
	s = paintDDSum(s.hi, s.lo+t.hi)
	return paintDDSum(s.hi, s.lo+t.lo)
}

func (a paintDD) mul(b paintDD) paintDD {
	p := paintDDProduct(a.hi, b.hi)
	return paintDDSum(p.hi, p.lo+(float64(a.hi*b.lo)+float64(a.lo*b.hi)))
}

func (a paintDD) neg() paintDD { return paintDD{-a.hi, -a.lo} }

func (a paintDD) div(b paintDD) paintDD {
	q1 := a.hi / b.hi
	r := a.add(b.mul(paintDD{q1, 0}).neg())
	q2 := r.hi / b.hi
	r = r.add(b.mul(paintDD{q2, 0}).neg())
	return paintDDSum(q1, q2).add(paintDD{r.hi / b.hi, 0})
}

// paintSinCos returns the sine and cosine of x, or ok false if x is too large,
// not finite, or tiny.
func paintSinCos(x float64) (sin, cos paintDD, ok bool) {
	if abs := math.Abs(x); !(abs < 1e5) || abs < 1e-100 {
		return sin, cos, false
	}
	// The remainder of the division by pi/2, given in three parts.
	n := math.RoundToEven(x / (math.Pi / 2))
	r := paintDD{x, 0}
	for _, part := range [3]float64{1.5707963267948966, 6.123233995736766e-17, -1.4973849048591833e-33} {
		r = r.add(paintDDProduct(-n, part))
	}
	// Taylor series.
	square := r.mul(r).neg()
	sin, cos = r, paintDD{1, 0}
	sinTerm, cosTerm := sin, cos
	for k := 2.0; k <= 26; k += 2 {
		cosTerm = cosTerm.mul(square).div(paintDD{(k - 1) * k, 0})
		cos = cos.add(cosTerm)
		sinTerm = sinTerm.mul(square).div(paintDD{k * (k + 1), 0})
		sin = sin.add(sinTerm)
	}
	switch int64(n) & 3 {
	case 1:
		sin, cos = cos, sin.neg()
	case 2:
		sin, cos = sin.neg(), cos.neg()
	case 3:
		sin, cos = cos.neg(), sin
	}
	return sin, cos, true
}

func paintSin(x float64) float64 {
	if sin, _, ok := paintSinCos(x); ok {
		return sin.hi
	}
	return math.Sin(x)
}

func paintCos(x float64) float64 {
	if _, cos, ok := paintSinCos(x); ok {
		return cos.hi
	}
	return math.Cos(x)
}

func paintTan(x float64) float64 {
	if sin, cos, ok := paintSinCos(x); ok {
		return sin.div(cos).hi
	}
	return math.Tan(x)
}

// paintDDExp is e to the power of a, for |a| < 700.
func paintDDExp(a paintDD) paintDD {
	n := math.RoundToEven(a.hi / math.Ln2)
	for _, part := range [2]float64{0.6931471805599453, 2.3190468138462996e-17} { // log(2)
		a = a.add(paintDDProduct(-n, part))
	}
	sum, term := paintDD{1, 0}, paintDD{1, 0}
	for k := 1.0; k <= 28; k++ {
		term = term.mul(a).div(paintDD{k, 0})
		sum = sum.add(term)
	}
	return paintDD{math.Ldexp(sum.hi, int(n)), math.Ldexp(sum.lo, int(n))}
}

// paintPow is Math.pow(x, y) for x between 0 and 1 and a positive y.
func paintPow(x, y float64) float64 {
	log := math.Log(x)
	if !(x > 1e-100 && x < 1 && y > 0 && log*y > -600) {
		return math.Pow(x, y)
	}
	// Refine the logarithm with a step of Newton's method.
	exact := paintDD{log, 0}
	exact = exact.add(paintDDExp(exact.neg()).mul(paintDD{x, 0}).add(paintDD{-1, 0}))
	return paintDDExp(exact.mul(paintDD{y, 0})).hi
}
