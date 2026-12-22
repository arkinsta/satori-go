// SPDX-License-Identifier: MPL-2.0

package engine

import "math"

// Conversions of colors end in rounded channels, and common ones are exactly
// halfway, like the 127.5 of hsl(0 0% 50%). The last digits of Math.pow() and
// Math.cbrt() decide how those round, so they need to be the ones of V8. It uses
// the pow() of the C library, whose results are correctly rounded with very few
// exceptions, unlike Go's.

// colorDD is the sum of two numbers, for twice the precision.
type colorDD struct{ hi, lo float64 }

func colorQuickSum(a, b float64) colorDD {
	s := a + b
	return colorDD{s, b - (s - a)}
}

func colorTwoSum(a, b float64) colorDD {
	s := a + b
	t := s - a
	return colorDD{s, (a - (s - t)) + (b - t)}
}

func (a colorDD) add(b colorDD) colorDD {
	s := colorTwoSum(a.hi, b.hi)
	return colorQuickSum(s.hi, s.lo+(a.lo+b.lo))
}

func (a colorDD) mul(b colorDD) colorDD {
	p := float64(a.hi * b.hi)
	e := math.FMA(a.hi, b.hi, -p)
	return colorQuickSum(p, e+(float64(a.hi*b.lo)+float64(a.lo*b.hi)))
}

func (a colorDD) div(b colorDD) colorDD {
	q := a.hi / b.hi
	r := math.FMA(-q, b.hi, a.hi) + a.lo - float64(q*b.lo)
	return colorQuickSum(q, r/b.hi)
}

var (
	colorLn2 = colorDD{0.6931471805599453, 2.3190468138462996e-17}
	// colorOdd has 1/(2k+1), and colorFactorial 1/k!.
	colorOdd       = colorInverses(8, func(k int) float64 { return float64(2*k + 1) })
	colorFactorial = colorInverses(5, func(k int) float64 { return [...]float64{1, 1, 2, 6, 24}[k] })
)

func colorInverses(n int, f func(k int) float64) []colorDD {
	result := make([]colorDD, n)
	for k := range result {
		result[k] = colorDD{1, 0}.div(colorDD{f(k), 0})
	}
	return result
}

// colorPow is x ** y.
func colorPow(x, y float64) float64 {
	if !(x > 0) || math.IsInf(x, 0) || !isFinite(y) || x == 1 || y == 0 {
		return math.Pow(x, y)
	}
	// log(x) = e * log(2) + 2 * atanh((m - 1) / (m + 1)). The small terms of the
	// series don't need more precision.
	m, e := math.Frexp(x)
	if m < math.Sqrt2/2 {
		m *= 2
		e--
	}
	s := colorDD{m - 1, 0}.div(colorTwoSum(m, 1))
	square := s.mul(s)
	tail := 0.0
	for k := 21; k >= len(colorOdd); k-- {
		tail = float64(tail*square.hi) + 1/float64(2*k+1)
	}
	sum := colorDD{tail, 0}
	for k := len(colorOdd) - 1; k >= 0; k-- {
		sum = sum.mul(square).add(colorOdd[k])
	}
	log := sum.mul(s)
	log = colorDD{2 * log.hi, 2 * log.lo}
	log = colorLn2.mul(colorDD{float64(e), 0}).add(log)

	// exp(p) = 2 ** n * exp(r / 16) ** 16.
	p := log.mul(colorDD{y, 0})
	if math.Abs(p.hi) > 700 {
		return math.Pow(x, y)
	}
	n := math.RoundToEven(p.hi / colorLn2.hi)
	r := p.add(colorLn2.mul(colorDD{-n, 0}))
	r = colorDD{r.hi / 16, r.lo / 16}
	tail = 0
	for k := 13; k >= len(colorFactorial); k-- {
		tail = float64(tail*r.hi/float64(k+1)) + 1
	}
	// tail is the sum from the first small term, relative to that term.
	result := colorDD{tail / 120, 0}
	for k := len(colorFactorial) - 1; k >= 0; k-- {
		result = result.mul(r).add(colorFactorial[k])
	}
	for range 4 {
		result = result.mul(result)
	}
	return math.Ldexp(result.hi, int(n))
}

// colorCbrt is Math.cbrt(), from FreeBSD's s_cbrt.c like Go's, but without fused
// operations.
//
// Copyright (C) 1993 by Sun Microsystems, Inc. All rights reserved.
// Developed at SunPro, a Sun Microsystems, Inc. business. Permission to use,
// copy, modify, and distribute this software is freely granted, provided that
// this notice is preserved.
func colorCbrt(x float64) float64 {
	const (
		b1 = 715094163 // (1023-1023/3-0.03306235651)*2**20
		p0 = 1.87595182427177009643
		p1 = -1.88497979543377169875
		p2 = 1.621429720105354466140
		p3 = -0.758397934778766047437
		p4 = 0.145996192886612446982
	)
	if x == 0 || !isFinite(x) || math.Abs(x) < 1e-300 {
		return math.Cbrt(x)
	}
	if x < 0 {
		return -colorCbrt(-x)
	}
	t := math.Float64frombits(uint64(uint32(math.Float64bits(x)>>32)/3+b1) << 32)
	r := float64(t*t) * (t / x)
	t = t * (float64(p0+float64(r*(p1+float64(r*p2)))) + float64(float64(float64(r*r)*r)*(p3+float64(r*p4))))
	t = math.Float64frombits((math.Float64bits(t) + 0x80000000) &^ 0x3fffffff)
	s := float64(t * t)
	r = x / s
	w := t + t
	r = (r - t) / (w + r)
	return t + float64(t*r)
}
