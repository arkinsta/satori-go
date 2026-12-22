// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/svg-transform.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

var svgTransformPattern = regexp.MustCompile(`^` + shapesSpace + `*([a-zA-Z]+)` + shapesSpace + `*\(([^)]*)\)` + shapesSpace + `*,?`)

// svgTransformToCSS converts the `transform` attribute of an SVG element to a
// CSS `matrix()`, or returns "" if it's invalid. Unlike CSS, its functions take
// unitless numbers, in degrees for angles, and `rotate()` takes an optional
// center: https://www.w3.org/TR/css-transforms-1/#svg-syntax
func svgTransformToCSS(value string) string {
	matrix := matrix2d{1, 0, 0, 1, 0, 0}
	found := false
	for {
		match := svgTransformPattern.FindStringSubmatchIndex(value)
		if match == nil {
			break
		}
		var args []float64
		for _, arg := range strings.FieldsFunc(value[match[4]:match[5]], func(r rune) bool { return r == ',' || shapesIsSpace(r) }) {
			n := toNumber(arg)
			if n != n {
				return ""
			}
			args = append(args, n)
		}
		fn, ok := svgTransformMatrix(value[match[2]:match[3]], args)
		if !ok {
			return ""
		}
		matrix = multiplyMatrix(matrix, fn)
		found = true
		value = value[match[1]:]
	}
	if !found || jsTrim(value) != "" {
		return ""
	}
	return svgMatrix(matrix)
}

// svgMatrix is the `matrix()` with up to 6 decimals.
func svgMatrix(m matrix2d) string {
	var b strings.Builder
	b.WriteString("matrix(")
	for i, n := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(numStr(shapesRound(n, 6)))
	}
	b.WriteByte(')')
	return b.String()
}

func svgTransformMatrix(name string, args []float64) (m matrix2d, ok bool) {
	arg := func(i int, fallback float64) float64 {
		if i < len(args) {
			return args[i]
		}
		return fallback
	}
	first := arg(0, 0)
	radians := (first * shapesPi) / 180
	switch name {
	case "matrix":
		if len(args) == 6 {
			return matrix2d(args), true
		}
	case "translate":
		return matrix2d{1, 0, 0, 1, first, arg(1, 0)}, len(args) == 1 || len(args) == 2
	case "scale":
		return matrix2d{first, 0, 0, arg(1, first), 0, 0}, len(args) == 1 || len(args) == 2
	case "rotate":
		cos, sin := math.Cos(radians), math.Sin(radians)
		cx, cy := arg(1, 0), arg(2, 0)
		return matrix2d{
			cos, sin, -sin, cos,
			cx - float64(cos*cx) + float64(sin*cy),
			cy - float64(sin*cx) - float64(cos*cy),
		}, len(args) == 1 || len(args) == 3
	case "skewX":
		return matrix2d{1, 0, math.Tan(radians), 1, 0, 0}, len(args) == 1
	case "skewY":
		return matrix2d{1, math.Tan(radians), 0, 1, 0, 0}, len(args) == 1
	}
	return m, false
}
