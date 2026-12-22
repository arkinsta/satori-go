// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/path-length.ts.

package engine

import (
	"math"
)

// The lengths of SVG shapes, for `pathLength`, which some renderers don't
// support: their dashes are scaled to the actual lengths instead.

const pathLengthSegments = 32

// pathCurveLength is the length of a curve, by sampling points on it.
func pathCurveLength(at func(t float64) point) float64 {
	length := 0.0
	previous := at(0)
	for i := 1; i <= pathLengthSegments; i++ {
		p := at(float64(i) / pathLengthSegments)
		length += shapesDistance(previous, p)
		previous = p
	}
	return length
}

func pathCubicAt(p0, p1, p2, p3 point, t float64) point {
	u := 1 - t
	a := u * u * u
	b := 3 * u * u * t
	c := 3 * u * t * t
	d := t * t * t
	return point{
		float64(a*p0[0]) + float64(b*p1[0]) + float64(c*p2[0]) + float64(d*p3[0]),
		float64(a*p0[1]) + float64(b*p1[1]) + float64(c*p2[1]) + float64(d*p3[1]),
	}
}

func pathQuadraticAt(p0, p1, p2 point, t float64) point {
	u := 1 - t
	return point{
		float64(u*u*p0[0]) + float64(2*u*t*p1[0]) + float64(t*t*p2[0]),
		float64(u*u*p0[1]) + float64(2*u*t*p1[1]) + float64(t*t*p2[1]),
	}
}

// pathArc is an elliptical arc in center parameterization.
type pathArc struct{ cx, cy, rx, ry, cos, sin, start, delta float64 }

// newPathArc converts an elliptical arc from its endpoint parameterization. The
// radii must not be 0.
// https://www.w3.org/TR/SVG2/implnote.html#ArcConversionEndpointToCenter
func newPathArc(from point, rx, ry, rotation float64, largeArc, sweep bool, to point) pathArc {
	phi := (rotation * shapesPi) / 180
	cos := math.Cos(phi)
	sin := math.Sin(phi)
	dx := (from[0] - to[0]) / 2
	dy := (from[1] - to[1]) / 2
	x1 := float64(cos*dx) + float64(sin*dy)
	y1 := float64(-sin*dx) + float64(cos*dy)
	// Radii that are too small are scaled up.
	lambda := float64((x1*x1)/(rx*rx)) + float64((y1*y1)/(ry*ry))
	if lambda > 1 {
		rx *= math.Sqrt(lambda)
		ry *= math.Sqrt(lambda)
	}
	numerator := float64(rx*rx*ry*ry) - float64(rx*rx*y1*y1) - float64(ry*ry*x1*x1)
	denominator := float64(rx*rx*y1*y1) + float64(ry*ry*x1*x1)
	factor := math.Sqrt(max(0, numerator/denominator))
	if largeArc == sweep {
		factor = -factor
	}
	cx1 := (factor * rx * y1) / ry
	cy1 := (-factor * ry * x1) / rx
	angle := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(float64(ux*vy)-float64(uy*vx), float64(ux*vx)+float64(uy*vy))
	}
	start := angle(1, 0, (x1-cx1)/rx, (y1-cy1)/ry)
	delta := angle((x1-cx1)/rx, (y1-cy1)/ry, (-x1-cx1)/rx, (-y1-cy1)/ry)
	if !sweep && delta > 0 {
		delta -= 2 * shapesPi
	}
	if sweep && delta < 0 {
		delta += 2 * shapesPi
	}
	return pathArc{
		cx: float64(cos*cx1) - float64(sin*cy1) + (from[0]+to[0])/2,
		cy: float64(sin*cx1) + float64(cos*cy1) + (from[1]+to[1])/2,
		rx: rx, ry: ry, cos: cos, sin: sin, start: start, delta: delta,
	}
}

func pathArcLength(from point, rx, ry, rotation float64, largeArc, sweep bool, to point) float64 {
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	if shapesUnset(rx) || shapesUnset(ry) {
		return shapesDistance(from, to)
	}
	a := newPathArc(from, rx, ry, rotation, largeArc, sweep, to)
	return pathCurveLength(func(t float64) point {
		theta := a.start + float64(a.delta*t)
		x := a.rx * math.Cos(theta)
		y := a.ry * math.Sin(theta)
		return point{
			a.cx + float64(a.cos*x) - float64(a.sin*y),
			a.cy + float64(a.sin*x) + float64(a.cos*y),
		}
	})
}

// pathToken is a command or a number of path data.
type pathToken struct {
	command byte    // 0 for numbers
	number  float64 // NaN for commands
	// exponent is set for numbers with an exponent. Where a command can be,
	// upstream takes their `e` for one, which is invalid.
	exponent bool
}

func (t pathToken) isCommand() bool { return t.command != 0 || t.exponent }

// pathTokenize finds the commands and numbers of path data, and skips anything
// else.
func pathTokenize(data string) []pathToken {
	var tokens []pathToken
	for i := 0; i < len(data); {
		c := data[i]
		if lower := c | 0x20; lower >= 'a' && lower <= 'z' && lower != 'e' {
			tokens = append(tokens, pathToken{command: c, number: math.NaN()})
			i++
			continue
		}
		if c != '+' && c != '-' && c != '.' && (c < '0' || c > '9') {
			i++
			continue
		}
		n := numberPrefix(data[i:])
		if n == 0 {
			i++
			continue
		}
		text := data[i : i+n]
		token := pathToken{number: parseFloat(text)}
		for j := 0; j < len(text); j++ {
			token.exponent = token.exponent || text[j]|0x20 == 'e'
		}
		tokens = append(tokens, token)
		i += n
	}
	return tokens
}

// pathArgumentCount returns the number of arguments of a command, in lower
// case, or -1 if it's unknown.
func pathArgumentCount(command byte) int {
	switch command {
	case 'm', 'l', 't':
		return 2
	case 'h', 'v':
		return 1
	case 'c':
		return 6
	case 's', 'q':
		return 4
	case 'a':
		return 7
	case 'z':
		return 0
	}
	return -1
}

// getPathDataLength returns the length of path data, or nil if it's invalid.
func getPathDataLength(data string) *float64 {
	tokens := pathTokenize(data)
	length := 0.0
	var current, start, control point
	// Whether there's a control point of the previous curve, for smooth curves.
	hasControl := false
	var previous, command byte
	i := 0
	valid := true
	number := func() float64 {
		n := tokens[i].number
		i++
		valid = valid && n == n
		return n
	}
	for i < len(tokens) {
		if token := tokens[i]; token.isCommand() {
			command = token.command
			i++
		} else if command == 0 {
			return nil
		} else if command == 'm' {
			// Coordinates after a move are lines.
			command = 'l'
		} else if command == 'M' {
			command = 'L'
		}
		lower := command | 0x20
		relative := command == lower
		count := pathArgumentCount(lower)
		if count == -1 || count > 0 && i+count > len(tokens) {
			return nil
		}
		pt := func() point {
			x := number()
			y := number()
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
		next := current
		var nextControl point
		isCurve := false
		switch lower {
		case 'm':
			next = pt()
			start = next
		case 'l':
			next = pt()
			length += shapesDistance(current, next)
		case 'h':
			x := number()
			if relative {
				x += current[0]
			}
			next = point{x, current[1]}
			length += shapesDistance(current, next)
		case 'v':
			y := number()
			if relative {
				y += current[1]
			}
			next = point{current[0], y}
			length += shapesDistance(current, next)
		case 'c', 's':
			p0 := current
			p1 := smooth('c', 's')
			if lower == 'c' {
				p1 = pt()
			}
			p2 := pt()
			next = pt()
			length += pathCurveLength(func(t float64) point { return pathCubicAt(p0, p1, p2, next, t) })
			nextControl, isCurve = p2, true
		case 'q', 't':
			p0 := current
			p1 := smooth('q', 't')
			if lower == 'q' {
				p1 = pt()
			}
			next = pt()
			length += pathCurveLength(func(t float64) point { return pathQuadraticAt(p0, p1, next, t) })
			nextControl, isCurve = p1, true
		case 'a':
			rx := number()
			ry := number()
			rotation := number()
			largeArc := number() != 0
			sweep := number() != 0
			next = pt()
			length += pathArcLength(current, rx, ry, rotation, largeArc, sweep, next)
		case 'z':
			next = start
			length += shapesDistance(current, next)
		}
		if !valid {
			return nil
		}
		current = next
		control, hasControl = nextControl, isCurve
		previous = command
		if lower == 'z' && i < len(tokens) && !tokens[i].isCommand() {
			return nil
		}
	}
	return &length
}

// getShapeLength returns the length of an SVG shape element from its
// attributes, or nil if it's unknown.
func getShapeLength(typ string, attrs *Obj) *float64 {
	n := func(name string) float64 {
		value := attrs.Get(name)
		if isNullish(value) {
			return 0
		}
		if f := parseFloat(str(value)); isFinite(f) {
			return f
		}
		return 0
	}
	switch typ {
	case "path":
		if d, ok := attrs.Get("d").(string); ok {
			return getPathDataLength(d)
		}
	case "line":
		return ptr(shapesHypot(n("x2")-n("x1"), n("y2")-n("y1")))
	case "circle":
		return ptr(2 * shapesPi * n("r"))
	case "ellipse":
		// Ramanujan's approximation.
		a := n("rx")
		b := n("ry")
		return ptr(shapesPi * (float64(3*(a+b)) - math.Sqrt((float64(3*a)+b)*(a+float64(3*b)))))
	case "rect":
		// Without rounded corners.
		return ptr(2 * (n("width") + n("height")))
	case "polyline", "polygon":
		points := ""
		if value := attrs.Get("points"); !isNullish(value) {
			points = str(value)
		}
		values := shapesNumbers(points)
		for _, v := range values {
			if v != v {
				return nil
			}
		}
		length := 0.0
		for i := 2; i+1 < len(values); i += 2 {
			length += shapesHypot(values[i]-values[i-2], values[i+1]-values[i-1])
		}
		if typ == "polygon" && len(values) >= 4 {
			length += shapesHypot(values[0]-values[len(values)-2], values[1]-values[len(values)-1])
		}
		return &length
	}
	return nil
}
