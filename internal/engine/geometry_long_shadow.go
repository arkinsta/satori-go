// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/geometry/long-shadow.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// `--satori-long-shadow`: a solid shadow cast far in one direction, drawn as
// vector geometry. The shadow is the area the shapes sweep through when moved
// along the line: each edge of the outline sweeps a parallelogram, and the
// outline itself is at both ends. That's exact at any length and angle and in
// every renderer, and one path instead of the hundreds of stacked
// `text-shadow`s it's usually faked with.

type longShadow struct {
	length float64
	// angle is in degrees, 0 casts to the right, clockwise.
	angle float64
	color string
	fade  bool
}

const longShadowProp = "--satori-long-shadow"

var longShadowAnglePattern = regexp.MustCompile(`^[+-]?[\d.]+(?i:deg|rad|grad|turn)$`)

// parseLongShadow parses `none | [ <length> <angle> <color> fade? ]#`.
func parseLongShadow(value string, fontSize float64, style *Obj, currentColor string) []longShadow {
	value = jsTrim(value)
	if value == "" || value == "none" {
		return nil
	}
	var shadows []longShadow
	for _, text := range splitEffects(value, nil) {
		text = jsTrim(text)
		shadow := longShadow{color: currentColor}
		hasLength, hasAngle := false, false
		for _, part := range shapesSplit(text) {
			switch {
			case part == "fade":
				shadow.fade = true
			case longShadowAnglePattern.MatchString(part):
				shadow.angle, hasAngle = shapesDegree(part)
			case strings.ToLower(part) == "currentcolor":
				shadow.color = currentColor
			case cssColorParse(part) != nil:
				shadow.color = part
			default:
				length := lengthToNumber(part, fontSize, 0, style, false)
				if length == nil || *length != *length {
					throw("%s", "Invalid `"+longShadowProp+"` value: \""+text+"\".")
				}
				shadow.length, hasLength = *length, true
			}
		}
		if !hasLength || !hasAngle || shadow.length < 0 {
			throw("%s", "Invalid `"+longShadowProp+"` value: \""+text+"\", expected a length, an angle and a color.")
		}
		shadows = append(shadows, shadow)
	}
	return shadows
}

func longShadowWrite(b *strings.Builder, command byte, x, y float64) {
	b.WriteByte(command)
	b.WriteString(shapesFmt(x))
	b.WriteByte(' ')
	b.WriteString(shapesFmt(y))
}

// longShadowEdges writes the parallelograms the edges of the polygons sweep
// along v, all wound the same way so the nonzero fill rule unites them.
func longShadowEdges(b *strings.Builder, polygons [][]point, v point) {
	for _, polygon := range polygons {
		for i, p := range polygon {
			q := polygon[(i+1)%len(polygon)]
			cross := float64((q[0]-p[0])*v[1]) - float64((q[1]-p[1])*v[0])
			if math.Abs(cross) < 1e-6 {
				continue
			}
			if !(cross > 0) {
				p, q = q, p
			}
			longShadowWrite(b, 'M', p[0], p[1])
			longShadowWrite(b, 'L', q[0], q[1])
			longShadowWrite(b, 'L', q[0]+v[0], q[1]+v[1])
			longShadowWrite(b, 'L', p[0]+v[0], p[1]+v[1])
			b.WriteByte('Z')
		}
	}
}

func longShadowSignedArea(polygon []point) float64 {
	area := 0.0
	for i, p := range polygon {
		q := polygon[(i+1)%len(polygon)]
		area += float64(p[0]*q[1]) - float64(q[0]*p[1])
	}
	return area
}

func longShadowContains(polygon []point, p point) bool {
	inside := false
	b := polygon[len(polygon)-1]
	for _, a := range polygon {
		if (a[1] > p[1]) != (b[1] > p[1]) &&
			p[0] < float64((b[0]-a[0])*(p[1]-a[1]))/(b[1]-a[1])+a[0] {
			inside = !inside
		}
		b = a
	}
	return inside
}

const (
	// longShadowMaxEdges is the most edges that orienting the contours of an
	// outline tests.
	longShadowMaxEdges = 50_000_000
	// longShadowMaxPairs is the most pairs of contours it compares.
	longShadowMaxPairs = 200_000_000
)

// longShadowOrient winds the polygons by their nesting: outer contours (inside
// an even number of others) like the swept edges, holes (inside an odd number,
// like the counter of an "o") the other way. Each shape then counts +1 inside
// it and 0 in its holes under the nonzero fill rule, whatever way its font
// wound it.
func longShadowOrient(polygons [][]point) [][]point {
	// Only contours whose bounds hold a point can contain it, so the bounds are
	// put in a grid of cells about a contour's size, and each point is tested
	// against the contours of its cell: text, with many small contours side by
	// side, takes about linear time rather than testing every pair.
	type bounds struct{ x0, y0, x1, y1 float64 }
	inf := math.Inf(1)
	all := make([]bounds, len(polygons))
	var sizes []float64
	origin := point{inf, inf}
	for i, polygon := range polygons {
		b := bounds{inf, inf, -inf, -inf}
		for _, p := range polygon {
			b.x0 = min(b.x0, p[0])
			b.y0 = min(b.y0, p[1])
			b.x1 = max(b.x1, p[0])
			b.y1 = max(b.y1, p[1])
		}
		all[i] = b
		if size := max(b.x1-b.x0, b.y1-b.y0); isFinite(size) {
			sizes = append(sizes, size)
		}
		if isFinite(b.x0) {
			origin[0] = min(origin[0], b.x0)
		}
		if isFinite(b.y0) {
			origin[1] = min(origin[1], b.y0)
		}
	}
	slices.Sort(sizes)
	cell := 1e-6
	if len(sizes) > 0 {
		cell = max(sizes[len(sizes)/2], cell)
	}
	// Cells are counted from the contours' corner, and only where they're exact
	// integers: other contours, far out, are tested for every point, like those
	// that would cover too many cells.
	for i := range origin {
		if !isFinite(origin[i]) {
			origin[i] = 0
		}
	}
	const maxSafeInteger = 1<<53 - 1
	cellOf := func(x, y float64) (c [2]int64, ok bool) {
		cx := math.Floor((x - origin[0]) / cell)
		cy := math.Floor((y - origin[1]) / cell)
		if !(math.Abs(cx) <= maxSafeInteger) || !(math.Abs(cy) <= maxSafeInteger) {
			return c, false
		}
		return [2]int64{int64(cx), int64(cy)}, true
	}
	grid := map[[2]int64][]int{}
	var large []int
	for i, b := range all {
		from, fromOK := cellOf(b.x0, b.y0)
		to, toOK := cellOf(b.x1, b.y1)
		across := float64(to[0]-from[0]) + 1
		down := float64(to[1]-from[1]) + 1
		if !fromOK || !toOK || !(across*down <= 64) {
			large = append(large, i)
			continue
		}
		for x := from[0]; x <= to[0]; x++ {
			for y := from[1]; y <= to[1]; y++ {
				key := [2]int64{x, y}
				grid[key] = append(grid[key], i)
			}
		}
	}
	// A budget of edges tested in all; past it, the rest count as outside, which
	// can only wind a hole the wrong way.
	edges, pairs := longShadowMaxEdges, longShadowMaxPairs
	result := make([][]point, len(polygons))
	for i, polygon := range polygons {
		p := polygon[0]
		depth := 0
		var nearby []int
		if at, ok := cellOf(p[0], p[1]); ok {
			nearby = grid[at]
		}
	search:
		for _, list := range [2][]int{nearby, large} {
			for _, j := range list {
				if pairs--; pairs < 0 {
					break search
				}
				b := all[j]
				if j == i || !(p[0] >= b.x0 && p[0] <= b.x1 && p[1] >= b.y0 && p[1] <= b.y1) {
					continue
				}
				if edges < len(polygons[j]) {
					break search
				}
				edges -= len(polygons[j])
				if longShadowContains(polygons[j], p) {
					depth++
				}
			}
		}
		result[i] = polygon
		if positive := longShadowSignedArea(polygon) > 0; positive != (depth%2 == 0) {
			result[i] = slices.Clone(polygon)
			slices.Reverse(result[i])
		}
	}
	return result
}

// longShadowSweep returns the area the polygons sweep along v, as one path: the
// swept edges, and the shapes at both ends, all under the nonzero fill rule.
// Every swept edge counts +1 and every shape at least 0 everywhere (its holes
// cancel only its own outline), so the path covers exactly the union, holes
// swept over included. One path, so renderers don't leave anti-aliasing seams
// where the parts meet.
func longShadowSweep(polygons [][]point, v point) string {
	var b strings.Builder
	longShadowEdges(&b, polygons, v)
	for _, polygon := range polygons {
		for _, d := range [2]point{{}, v} {
			command := byte('M')
			for _, p := range polygon {
				longShadowWrite(&b, command, p[0]+d[0], p[1]+d[1])
				command = 'L'
			}
			b.WriteByte('Z')
		}
	}
	return xmlString("path", obj("d", b.String()), "")
}

// buildLongShadows returns the long shadows of an outline (path data), back to
// front, to be drawn behind it in the same coordinates. A fading shadow is a
// rectangle of its color masked by copies of a short sweep, stepped along the
// line and painted far to near in lighter greys, so each point takes the grey of
// the nearest step: the shadow fades with the distance from the shape that casts
// it.
func buildLongShadows(outline string, shadows []longShadow, id string) string {
	if jsTrim(outline) == "" || !slices.ContainsFunc(shadows, func(s longShadow) bool { return !shapesUnset(s.length) }) {
		return ""
	}
	polygons := longShadowOrient(flattenPath(parsePathData(outline), 0.3))
	if len(polygons) == 0 {
		return ""
	}
	var result strings.Builder
	// The first shadow is on top, like `text-shadow`.
	for index, shadow := range slices.Backward(shadows) {
		if shapesUnset(shadow.length) {
			continue
		}
		radians := (shadow.angle * shapesPi) / 180
		direction := point{math.Cos(radians), math.Sin(radians)}
		move := point{direction[0] * shadow.length, direction[1] * shadow.length}
		if !shadow.fade {
			result.WriteString(xmlString("g", obj("fill", shadow.color), longShadowSweep(polygons, move)))
			continue
		}
		steps := max(2, min(32, math.Ceil(shadow.length/3)))
		step := shadow.length / steps
		v := point{direction[0] * step, direction[1] * step}
		maskID := "satori_ls-" + id + "-" + numStr(float64(index))
		unit := maskID + "-step"
		var copies strings.Builder
		for k := steps - 1; k >= 0; k-- {
			gray := numStr(jsRound(255 * (1 - k/steps)))
			gray = "rgb(" + gray + "," + gray + "," + gray + ")"
			var transform any
			if k > 0 {
				transform = "translate(" + shapesFmt(v[0]*k) + " " + shapesFmt(v[1]*k) + ")"
			}
			// Consecutive steps share their sides, where each only partly covers
			// the pixels; a thin stroke of the step's grey closes the seam.
			copies.WriteString(xmlString("use", obj(
				"href", "#"+unit,
				"fill", gray,
				"stroke", gray,
				"stroke-width", 0.8,
				"stroke-linejoin", "round",
				"transform", transform,
			), ""))
		}
		// The region the shadow can reach: the outline's bounds and their move.
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, polygon := range polygons {
			for _, p := range polygon {
				x0 = min(x0, p[0], p[0]+move[0])
				y0 = min(y0, p[1], p[1]+move[1])
				x1 = max(x1, p[0], p[0]+move[0])
				y1 = max(y1, p[1], p[1]+move[1])
			}
		}
		region := obj(
			"x", shapesFmt(x0-1),
			"y", shapesFmt(y0-1),
			"width", shapesFmt(x1-x0+2),
			"height", shapesFmt(y1-y0+2),
		)
		result.WriteString(xmlString("defs", obj(),
			xmlString("g", obj("id", unit), longShadowSweep(polygons, v))+
				xmlString("mask", obj("id", maskID, "maskUnits", "userSpaceOnUse").Assign(region), copies.String())))
		result.WriteString(xmlString("rect", region.Clone().Assign(obj("fill", shadow.color, "mask", "url(#"+maskID+")")), ""))
	}
	return result.String()
}
