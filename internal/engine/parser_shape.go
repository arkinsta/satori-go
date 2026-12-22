// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/shape.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

var (
	shapeCirclePattern  = regexp.MustCompile(`circle\((` + shapesDot + `+)\)`)
	shapeEllipsePattern = regexp.MustCompile(`ellipse\((` + shapesDot + `+)\)`)
	shapePathPattern    = regexp.MustCompile(`path\((` + shapesDot + `+)\)`)
	shapePolygonPattern = regexp.MustCompile(`polygon\((` + shapesDot + `+)\)`)
	shapeInsetPattern   = regexp.MustCompile(`inset\((` + shapesDot + `+)\)`)
	shapeShapePattern   = regexp.MustCompile(`shape\((` + shapesDot + `+)\)`)

	shapeFillRulePattern = regexp.MustCompile(`^(nonzero|evenodd)?,?(` + shapesDot + `+)`)
	shapeQuotes          = strings.NewReplacer("'", "", `"`, "")
)

// shapeParser has the parsers of the shapes of `clip-path` for a box. They
// return the type and attributes of an SVG element, or nil if the value isn't
// their shape.
type shapeParser struct {
	parseCircle, parseEllipse, parsePath, parsePolygon, parseInset, parseShape func(str string) *Obj
}

func createShapeParser(width, height float64, style, inheritedStyle *Obj) shapeParser {
	fontSize := shapesFontSize(inheritedStyle)
	length := func(value any, base float64) *float64 {
		return lengthToNumber(value, fontSize, base, inheritedStyle, true)
	}
	// radiusAndPosition splits `<radius> at <position>`.
	radiusAndPosition := func(value string) (radius string, cx, cy any) {
		parts := strings.SplitN(value, "at", 3)
		position := ""
		if len(parts) > 1 {
			position = jsTrim(parts[1])
		}
		x, y := shapeResolvePosition(position, width, height)
		return jsTrim(parts[0]), shapesAny(length(x, width)), shapesAny(length(y, height))
	}
	match := func(pattern *regexp.Regexp, value string) (args string, ok bool) {
		m := pattern.FindStringSubmatch(value)
		if m == nil {
			return "", false
		}
		return m[1], true
	}

	parseCircle := func(value string) *Obj {
		args, ok := match(shapeCirclePattern, value)
		if !ok {
			return nil
		}
		radius, cx, cy := radiusAndPosition(args)
		base := math.Sqrt(float64(width*width)+float64(height*height)) / math.Sqrt2
		return obj("type", "circle", "r", shapesAny(length(radius, base)), "cx", cx, "cy", cy)
	}

	parseEllipse := func(value string) *Obj {
		args, ok := match(shapeEllipsePattern, value)
		if !ok {
			return nil
		}
		radius, cx, cy := radiusAndPosition(args)
		radii := strings.SplitN(radius, " ", 3)
		size := func(i int, base float64) any {
			if r := shapesAt(radii, i); r != "" {
				return shapesAny(length(r, base))
			}
			return shapesAny(length("50%", base))
		}
		return obj("type", "ellipse", "rx", size(0, width), "ry", size(1, height), "cx", cx, "cy", cy)
	}

	parsePath := func(value string) *Obj {
		args, ok := match(shapePathPattern, value)
		if !ok {
			return nil
		}
		fillRule, d := shapeResolveFillRule(args)
		return obj("type", "path", "d", orUndef(d), "fill-rule", fillRule)
	}

	parsePolygon := func(value string) *Obj {
		args, ok := match(shapePolygonPattern, value)
		if !ok {
			return nil
		}
		fillRule, points := shapeResolveFillRule(args)
		if points == "" {
			throw("Cannot read properties of undefined (reading 'length')")
		}
		// Points are separated by commas, and their coordinates by spaces, but
		// not in math functions like `calc(100% - 10px)`.
		var b strings.Builder
		for i, p := range splitEffects(points, nil) {
			if i > 0 {
				b.WriteByte(',')
			}
			for j, coordinate := range shapesSplit(p) {
				base := height
				if j == 0 {
					base = width
				} else {
					b.WriteByte(' ')
				}
				if n := length(coordinate, base); n != nil {
					b.WriteString(numStr(*n))
				}
			}
		}
		return obj("type", "polygon", "fill-rule", fillRule, "points", b.String())
	}

	parseInset := func(value string) *Obj {
		args, ok := match(shapeInsetPattern, value)
		if !ok {
			return nil
		}
		if !strings.Contains(args, "round") {
			args = jsTrim(args) + " round 0"
		}
		parts := strings.SplitN(args, "round", 3)
		// The values of the four sides or corners, in px.
		resolve := func(values *Obj) (result [4]float64) {
			for i, key := range values.Keys() {
				if i >= len(result) {
					break
				}
				base := width
				if i == 0 || i == 2 {
					base = height
				}
				if n := length(str(values.Get(key)), base); n != nil && *n == *n {
					result[i] = *n
				}
			}
			return result
		}
		radiusMap := getStylesForProperty("borderRadius", parts[1], true)
		radii := resolve(radiusMap)
		offsets := resolve(getStylesForProperty("margin", parts[0], true))
		x := offsets[3]
		y := offsets[0]
		w := width - (offsets[1] + offsets[3])
		h := height - (offsets[0] + offsets[2])
		for _, r := range radii {
			if r > 0 {
				d := borderRadiusPath(box{left: x, top: y, width: w, height: h}, style.Clone().Assign(radiusMap), nil, false, nil)
				return obj("type", "path", "d", d)
			}
		}
		return obj("type", "rect", "x", x, "y", y, "width", w, "height", h)
	}

	parseShape := func(value string) *Obj {
		if !shapeShapePattern.MatchString(value) {
			return nil
		}
		return parseShapeFunction(value, width, height, inheritedStyle)
	}

	return shapeParser{parseCircle, parseEllipse, parsePath, parsePolygon, parseInset, parseShape}
}

// shapeResolveFillRule splits an optional fill rule from the arguments, which
// are "" (undefined) if there are none.
func shapeResolveFillRule(value string) (fillRule, args string) {
	match := shapeFillRulePattern.FindStringSubmatch(shapeQuotes.Replace(value))
	if match == nil {
		return "nonzero", ""
	}
	if match[1] == "" {
		return "nonzero", match[2]
	}
	return match[1], match[2]
}

// shapeResolvePosition returns lengths, as numbers or strings.
func shapeResolvePosition(position string, width, height float64) (x, y any) {
	x, y = "50%", "50%"
	i := 0
	for v := range strings.SplitSeq(position, " ") {
		if v != "" && i == 0 {
			x = v
		} else if v != "" && i == 1 {
			y = v
		}
		i++
	}
	for v := range strings.SplitSeq(position, " ") {
		switch v {
		case "top":
			y = 0.0
		case "bottom":
			y = height
		case "left":
			x = 0.0
		case "right":
			x = width
		case "center":
			x = width / 2
			y = height / 2
		}
	}
	return x, y
}
