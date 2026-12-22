// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/geometry/path.ts.

package engine

import (
	"math"
	"strings"
)

// Path geometry for the Satori extensions that change shapes
// (`--satori-long-shadow`, `--satori-warp`): SVG path data parsed into absolute
// segments, transformed, subdivided, flattened and serialized.

type point [2]float64
type matrix2d [6]float64

type box struct{ left, top, width, height float64 }

type pathSegment struct {
	typ    byte  // M L C Q Z
	c1, c2 point // Q uses c1
	to     point
}

// parsePathData parses path data into absolute segments: horizontal and
// vertical lines become lines, smooth curves explicit curves, and elliptical
// arcs cubic curves. Invalid data parses as far as it's valid, like in browsers.
func parsePathData(data string) []pathSegment {
	tokens := pathTokenize(data)
	var segments []pathSegment
	var current, start, control point
	hasControl := false
	var previous, command byte
	i := 0
	n := func() float64 {
		i++
		return tokens[i-1].number
	}
	for i < len(tokens) {
		if token := tokens[i]; token.isCommand() {
			command = token.command
			i++
		} else if command == 0 || command == 'z' || command == 'Z' {
			// Numbers that follow no command, or a closepath, which takes none,
			// are an error, where browsers stop.
			break
		} else if command == 'm' {
			command = 'l'
		} else if command == 'M' {
			command = 'L'
		}
		lower := command | 0x20
		count := pathArgumentCount(lower)
		if count == -1 || i+count > len(tokens) {
			break
		}
		relative := command == lower
		pt := func() point {
			x := n()
			y := n()
			if relative {
				return point{current[0] + x, current[1] + y}
			}
			return point{x, y}
		}
		smooth := func(a, b byte) point {
			if p := previous | 0x20; hasControl && (p == a || p == b) {
				return point{float64(2*current[0]) - control[0], float64(2*current[1]) - control[1]}
			}
			return current
		}
		var nextControl point
		isCurve := false
		switch lower {
		case 'm':
			current = pt()
			start = current
			segments = append(segments, pathSegment{typ: 'M', to: current})
		case 'l':
			current = pt()
			segments = append(segments, pathSegment{typ: 'L', to: current})
		case 'h':
			x := n()
			if relative {
				x += current[0]
			}
			current[0] = x
			segments = append(segments, pathSegment{typ: 'L', to: current})
		case 'v':
			y := n()
			if relative {
				y += current[1]
			}
			current[1] = y
			segments = append(segments, pathSegment{typ: 'L', to: current})
		case 'c', 's':
			c1 := smooth('c', 's')
			if lower == 'c' {
				c1 = pt()
			}
			c2 := pt()
			to := pt()
			segments = append(segments, pathSegment{'C', c1, c2, to})
			nextControl, isCurve = c2, true
			current = to
		case 'q', 't':
			c := smooth('q', 't')
			if lower == 'q' {
				c = pt()
			}
			to := pt()
			segments = append(segments, pathSegment{typ: 'Q', c1: c, to: to})
			nextControl, isCurve = c, true
			current = to
		case 'a':
			rx := n()
			ry := n()
			rotation := n()
			large := n() != 0
			sweep := n() != 0
			to := pt()
			segments = pathAppendArc(segments, current, rx, ry, rotation, large, sweep, to)
			current = to
		case 'z':
			segments = append(segments, pathSegment{typ: 'Z'})
			current = start
		}
		control, hasControl = nextControl, isCurve
		previous = command
	}
	return segments
}

// pathAppendArc adds an elliptical arc as cubic curves, at most a quarter turn
// each (SVG 2, F.6.5).
func pathAppendArc(segments []pathSegment, from point, rx, ry, rotation float64, large, sweep bool, to point) []pathSegment {
	if from == to {
		return segments
	}
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	if shapesUnset(rx) || shapesUnset(ry) {
		return append(segments, pathSegment{typ: 'L', to: to})
	}
	a := newPathArc(from, rx, ry, rotation, large, sweep, to)
	quarters := math.Ceil(math.Abs(a.delta) / (shapesPi / 2))
	if !(quarters >= 1) {
		return segments
	}
	// A turn is 4, or 5 with rounding errors.
	parts := int(min(quarters, 8))
	step := a.delta / quarters
	k := float64(4.0/3.0) * math.Tan(step/4)
	at := func(t float64) point {
		cos, sin := math.Cos(t), math.Sin(t)
		return point{
			a.cx + float64(a.rx*cos*a.cos) - float64(a.ry*sin*a.sin),
			a.cy + float64(a.rx*cos*a.sin) + float64(a.ry*sin*a.cos),
		}
	}
	derivative := func(t float64) point {
		cos, sin := math.Cos(t), math.Sin(t)
		return point{
			float64(-a.rx*sin*a.cos) - float64(a.ry*cos*a.sin),
			float64(-a.rx*sin*a.sin) + float64(a.ry*cos*a.cos),
		}
	}
	for i := range parts {
		t1 := a.start + float64(float64(i)*step)
		t2 := t1 + step
		p1 := at(t1)
		p2 := to
		if i < parts-1 {
			p2 = at(t2)
		}
		d1 := derivative(t1)
		d2 := derivative(t2)
		segments = append(segments, pathSegment{
			typ: 'C',
			c1:  point{p1[0] + float64(k*d1[0]), p1[1] + float64(k*d1[1])},
			c2:  point{p2[0] - float64(k*d2[0]), p2[1] - float64(k*d2[1])},
			to:  p2,
		})
	}
	return segments
}

func serializePath(segments []pathSegment) string {
	var b strings.Builder
	write := func(p point) {
		b.WriteString(shapesFmt(p[0]))
		b.WriteByte(' ')
		b.WriteString(shapesFmt(p[1]))
	}
	for _, s := range segments {
		b.WriteByte(s.typ)
		switch s.typ {
		case 'Z':
			continue
		case 'C':
			write(s.c1)
			b.WriteByte(' ')
			write(s.c2)
			b.WriteByte(' ')
		case 'Q':
			write(s.c1)
			b.WriteByte(' ')
		}
		write(s.to)
	}
	return b.String()
}

// mapPoints maps every point of the segments (control points included).
func mapPoints(segments []pathSegment, f func(point) point) []pathSegment {
	result := make([]pathSegment, len(segments))
	for i, s := range segments {
		result[i].typ = s.typ
		switch s.typ {
		case 'Z':
			continue
		case 'C':
			result[i].c1 = f(s.c1)
			result[i].c2 = f(s.c2)
		case 'Q':
			result[i].c1 = f(s.c1)
		}
		result[i].to = f(s.to)
	}
	return result
}

func applyMatrix(m matrix2d, p point) point {
	return point{
		float64(m[0]*p[0]) + float64(m[2]*p[1]) + m[4],
		float64(m[1]*p[0]) + float64(m[3]*p[1]) + m[5],
	}
}

func multiplyMatrix(a, b matrix2d) matrix2d {
	return matrix2d{
		float64(a[0]*b[0]) + float64(a[2]*b[1]),
		float64(a[1]*b[0]) + float64(a[3]*b[1]),
		float64(a[0]*b[2]) + float64(a[2]*b[3]),
		float64(a[1]*b[2]) + float64(a[3]*b[3]),
		float64(a[0]*b[4]) + float64(a[2]*b[5]) + a[4],
		float64(a[1]*b[4]) + float64(a[3]*b[5]) + a[5],
	}
}

func pathLerp(a, b point, t float64) point {
	return point{
		a[0] + float64((b[0]-a[0])*t),
		a[1] + float64((b[1]-a[1])*t),
	}
}

// pathSplitCubic returns the two halves of a cubic curve split at t
// (de Casteljau).
func pathSplitCubic(p0 point, s pathSegment, t float64) (first, second pathSegment) {
	a := pathLerp(p0, s.c1, t)
	b := pathLerp(s.c1, s.c2, t)
	c := pathLerp(s.c2, s.to, t)
	d := pathLerp(a, b, t)
	e := pathLerp(b, c, t)
	m := pathLerp(d, e, t)
	return pathSegment{'C', a, d, m}, pathSegment{'C', e, c, s.to}
}

// pathToCubic raises a quadratic curve to a cubic one.
func pathToCubic(from point, s pathSegment) pathSegment {
	if s.typ != 'Q' {
		return s
	}
	const t = 2.0 / 3.0
	return pathSegment{'C', pathLerp(from, s.c1, t), pathLerp(s.to, s.c1, t), s.to}
}

func pathControlLength(from point, s pathSegment) float64 {
	return shapesDistance(from, s.c1) + shapesDistance(s.c1, s.c2) + shapesDistance(s.c2, s.to)
}

// subdivide cuts the segments into pieces no longer than step, so that a
// nonlinear mapping bends straight lines and keeps curves close: lines into
// lines, curves into curves (quadratic curves are raised to cubic ones). At most
// about maxPieces pieces are made: longer paths get longer pieces.
func subdivide(segments []pathSegment, step float64, maxPieces int) []pathSegment {
	// The length of each segment (its control polygon's, for curves), with
	// lengths that aren't finite left as one piece.
	lengths := make([]float64, len(segments))
	total := 0.0
	var current, start point
	for i, s := range segments {
		if s.typ == 'M' {
			current, start = s.to, s.to
			continue
		}
		to := s.to
		if s.typ == 'Z' {
			to = start
		}
		length := 0.0
		if s.typ == 'L' || s.typ == 'Z' {
			length = shapesDistance(current, to)
		} else {
			length = pathControlLength(current, pathToCubic(current, s))
		}
		if isFinite(length) {
			lengths[i] = length
			total += length
		}
		current = to
	}
	if total/step > float64(maxPieces) {
		step = total / float64(maxPieces)
	}

	result := make([]pathSegment, 0, len(segments))
	current, start = point{}, point{}
	for i, s := range segments {
		if s.typ == 'M' {
			result = append(result, s)
			current, start = s.to, s.to
			continue
		}
		pieces := 1
		if n := math.Ceil(lengths[i] / step); n > 1 {
			pieces = int(min(n, float64(maxPieces)+1))
		}
		if s.typ == 'L' || s.typ == 'Z' {
			to := s.to
			if s.typ == 'Z' {
				to = start
			}
			for j := 1; j < pieces; j++ {
				result = append(result, pathSegment{typ: 'L', to: pathLerp(current, to, float64(j)/float64(pieces))})
			}
			result = append(result, pathSegment{typ: 'L', to: to})
			if s.typ == 'Z' {
				result = append(result, s)
			}
			current = to
			continue
		}
		rest := pathToCubic(current, s)
		for j := range pieces - 1 {
			var first pathSegment
			first, rest = pathSplitCubic(current, rest, 1/float64(pieces-j))
			result = append(result, first)
			current = first.to
		}
		result = append(result, rest)
		current = s.to
	}
	return result
}

// flattenPath returns the outlines of the segments as closed polygons, curves
// flattened to lines no longer than tolerance (0.25 by default) away from them.
func flattenPath(segments []pathSegment, tolerance float64) [][]point {
	if tolerance == 0 {
		tolerance = 0.25
	}
	var polygons [][]point
	var polygon []point
	var current point
	finish := func() {
		if len(polygon) > 2 {
			polygons = append(polygons, polygon)
		}
		polygon = nil
	}
	for _, s := range segments {
		switch s.typ {
		case 'M':
			finish()
			polygon = append(polygon, s.to)
			current = s.to
		case 'Z':
			finish()
		case 'L':
			polygon = append(polygon, s.to)
			current = s.to
		default:
			c := pathToCubic(current, s)
			length := pathControlLength(current, c)
			pieces := math.Ceil(math.Sqrt(length / tolerance))
			// No pieces if it isn't a number.
			pieces = max(1, min(64, pieces))
			for i := 1.0; i <= pieces; i++ {
				polygon = append(polygon, pathCubicAt(current, c.c1, c.c2, c.to, i/pieces))
			}
			current = s.to
		}
	}
	finish()
	return polygons
}
