// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/border-radius.ts.

package engine

import (
	"math"
	"slices"
	"strings"
)

// Getting the intersection of a 45deg ray with the elliptical arc x^2/rx^2 + y^2/ry^2 = 1.
// Reference:
// https://www.w3.org/TR/SVG/implnote.html#ArcConversionEndpointToCenter
func radiusArcCenterOffset(r [2]float64) float64 {
	rx, ry := r[0], r[1]
	if jsRound(float64(rx*1000)) == 0 && jsRound(float64(ry*1000)) == 0 {
		return 0
	}
	return jsRound(float64(((rx*ry)/math.Sqrt(float64(rx*rx)+float64(ry*ry)))*1000)) / 1000
}

func radiusLimit(a, b *float64, limit float64) {
	if limit < *a+*b {
		if limit/2 < *a && limit/2 < *b {
			*a, *b = limit/2, limit/2
		} else if limit/2 < *a {
			*a = limit - *b
		} else if limit/2 < *b {
			*b = limit - *a
		}
	}
}

// radiusResolve resolves the horizontal and vertical radii of a corner. single
// is whether it's a single value that isn't a percentage.
func radiusResolve(v any, width, height, fontSize float64, style *Obj) (single bool, radius *[2]float64) {
	switch v := v.(type) {
	case string:
		sides := splitRadius(v)
		first, second := "", ""
		if len(sides) > 0 {
			first = sides[0]
		}
		if len(sides) > 1 {
			second = sides[1]
		}
		// Math functions with percentages are percentages of the width or height.
		parse := func(side string, basis float64) *mathValue {
			if !mathFunction.MatchString(side) {
				return nil
			}
			return parseMath(side, func(length string) *float64 {
				return lengthToNumber(length, fontSize, basis, style, true)
			})
		}
		resolve := func(side string, basis float64) float64 {
			if fn := parse(side, basis); fn != nil {
				return fn.evaluate(basis)
			}
			return paintDeref(lengthToNumber(side, fontSize, basis, style, true), 0)
		}
		single = second == "" && !strings.HasSuffix(first, "%")
		if single {
			fn := parse(first, width)
			single = fn == nil || !fn.percentage
		}
		if second == "" {
			second = first
		}
		return single, &[2]float64{
			min(resolve(first, width), width),
			min(resolve(second, height), height),
		}
	case float64:
		return true, &[2]float64{min(v, width), min(v, height)}
	}
	return true, nil
}

// resolveCornerShape returns the exponent of a superellipse, NaN if invalid.
func resolveCornerShape(value any) float64 {
	s, ok := value.(string)
	if !ok {
		return 1
	}
	return paintDeref(parseCornerShapeValue(s), math.NaN())
}

// The corners clockwise from the top left.
var cornerShapeProps = [4]string{
	"cornerTopLeftShape",
	"cornerTopRightShape",
	"cornerBottomRightShape",
	"cornerBottomLeftShape",
}

func resolveCornerShapes(style *Obj) (shapes [4]float64) {
	for i, name := range cornerShapeProps {
		shapes[i] = resolveCornerShape(style.Get(name))
	}
	return shapes
}

func radiusCornerPoints(start, end, outer, center [2]float64, shape float64) [][2]float64 {
	if math.IsInf(shape, 1) {
		return [][2]float64{start, outer, end}
	}
	if math.IsInf(shape, -1) {
		return [][2]float64{start, center, end}
	}
	if shape == 0 {
		return [][2]float64{start, {(start[0] + end[0]) / 2, (start[1] + end[1]) / 2}, end}
	}

	curveCenter := center
	if shape < 0 {
		curveCenter = outer
	}
	exponent := math.Pow(2, 1-math.Abs(shape))
	if exponent == 0 {
		return [][2]float64{start, ternary(shape > 0, outer, center), end}
	}
	const segments = 16
	points := make([][2]float64, 0, segments+1)
	for i := 0; i <= segments; i++ {
		angle := math.Pi * float64(i) / segments / 2
		x := math.Pow(math.Sin(angle), exponent)
		y := math.Pow(math.Cos(angle), exponent)
		points = append(points, [2]float64{
			curveCenter[0] + float64((end[0]-curveCenter[0])*x) + float64((start[0]-curveCenter[0])*y),
			curveCenter[1] + float64((end[1]-curveCenter[1])*x) + float64((start[1]-curveCenter[1])*y),
		})
	}
	return points
}

func radiusPointString(p [2]float64) string {
	return numStr(jsRound(float64(p[0]*1000))/1000) + "," + numStr(jsRound(float64(p[1]*1000))/1000)
}

func radiusOppositeScale(first, second [2]float64, width, height float64) float64 {
	or := func(a, b float64) float64 {
		if a == 0 || a != a {
			return b
		}
		return a
	}
	return min(1, width/or(first[0]+second[0], width), height/or(first[1]+second[1], height))
}

func radiusShapedPath(left, top, width, height float64, radii [4][2]float64, shapes [4]float64, partialSides []bool, fullCorners bool) string {
	if partialSides != nil && paintAll(partialSides) {
		partialSides = nil
	}

	right := left + width
	bottom := top + height
	topLeft, topRight, bottomRight, bottomLeft := radii[0], radii[1], radii[2], radii[3]
	corners := [4][][2]float64{
		radiusCornerPoints(
			[2]float64{left, top + topLeft[1]},
			[2]float64{left + topLeft[0], top},
			[2]float64{left, top},
			[2]float64{left + topLeft[0], top + topLeft[1]},
			shapes[0],
		),
		radiusCornerPoints(
			[2]float64{right - topRight[0], top},
			[2]float64{right, top + topRight[1]},
			[2]float64{right, top},
			[2]float64{right - topRight[0], top + topRight[1]},
			shapes[1],
		),
		radiusCornerPoints(
			[2]float64{right, bottom - bottomRight[1]},
			[2]float64{right - bottomRight[0], bottom},
			[2]float64{right, bottom},
			[2]float64{right - bottomRight[0], bottom - bottomRight[1]},
			shapes[2],
		),
		radiusCornerPoints(
			[2]float64{left + bottomLeft[0], bottom},
			[2]float64{left, bottom - bottomLeft[1]},
			[2]float64{left, bottom},
			[2]float64{left + bottomLeft[0], bottom - bottomLeft[1]},
			shapes[3],
		),
	}

	var path strings.Builder
	line := func(p [2]float64) {
		path.WriteString(" L")
		path.WriteString(radiusPointString(p))
	}

	if partialSides != nil {
		start := slices.Index(partialSides, true)
		if start == -1 {
			throw("Invalid `partialSides`.")
		}
		for partialSides[(start+3)%4] {
			start = (start + 3) % 4
		}

		// From the middle of the corner before the sides to the middle of the
		// corner after them, or through the whole corners.
		middle := func(corner [][2]float64) int {
			if fullCorners {
				return 0
			}
			return len(corner) / 2
		}
		path.WriteString("M" + radiusPointString(corners[start][middle(corners[start])]))
		side := start
		for {
			currentCorner := corners[side]
			for _, p := range currentCorner[middle(currentCorner)+1:] {
				line(p)
			}

			nextCorner := corners[(side+1)%4]
			line(nextCorner[0])
			isLast := !partialSides[(side+1)%4]
			nextMiddle := len(nextCorner) / 2
			if fullCorners && isLast {
				nextMiddle = len(nextCorner) - 1
			}
			for _, p := range nextCorner[1 : nextMiddle+1] {
				line(p)
			}

			side = (side + 1) % 4
			if !partialSides[side] || side == start {
				break
			}
		}
		return path.String()
	}

	path.WriteString("M" + radiusPointString(corners[0][len(corners[0])-1]))
	for side := 0; side < 4; side++ {
		for _, p := range corners[(side+1)%4] {
			line(p)
		}
	}
	path.WriteString(" Z")
	return path.String()
}

func getBorderRadiusClipPath(id, borderRadiusPath, borderType string, b box) (defs, clipID string) {
	clipID = "satori_brc-" + id
	return xmlString("clipPath", obj("id", clipID), xmlString(borderType, obj(
		"x", b.left,
		"y", b.top,
		"width", b.width,
		"height", b.height,
		"d", orUndef(borderRadiusPath),
	), "")), clipID
}

// resolveBorderRadii resolves the radii of the corners of a box, horizontal and
// vertical in px from the top left clockwise, reduced so they don't overlap.
// It returns nil if no corner is rounded, unless keepSquare is set.
func resolveBorderRadii(width, height float64, style *Obj, keepSquare bool) *[4][2]float64 {
	fontSize := paintFontSize(style)
	cornerShapes := resolveCornerShapes(style)

	var radii [4][2]float64
	var singles [4]bool
	isRound := false
	for i, name := range [4]string{"borderTopLeftRadius", "borderTopRightRadius", "borderBottomRightRadius", "borderBottomLeftRadius"} {
		single, r := radiusResolve(style.Get(name), width, height, fontSize, style)
		singles[i] = single
		if r != nil {
			radii[i] = *r
			isRound = isRound || r[0] != 0 && r[1] != 0
		}
	}
	if !keepSquare && !isRound {
		return nil
	}

	// Limit the radius sizes of each edge to make sure they will never overlap.
	tl, tr, br, bl := &radii[0], &radii[1], &radii[2], &radii[3]
	radiusLimit(&tl[0], &tr[0], width)  // Top
	radiusLimit(&bl[0], &br[0], width)  // Bottom
	radiusLimit(&tl[1], &bl[1], height) // Left
	radiusLimit(&tr[1], &br[1], height) // Right

	// If the specified border radius is a single value (e.g. 10px or 10em), we take
	// the minimum of the resolved horizontal and vertical radius and apply to both.
	for i := range radii {
		if singles[i] {
			smaller := min(radii[i][0], radii[i][1])
			radii[i] = [2]float64{smaller, smaller}
		}
	}

	for _, shape := range cornerShapes {
		if shape < 0 {
			scale := min(
				radiusOppositeScale(*tl, *br, width, height),
				radiusOppositeScale(*tr, *bl, width, height),
			)
			if scale < 1 {
				for i := range radii {
					radii[i][0] = float64(radii[i][0] * scale)
					radii[i][1] = float64(radii[i][1] * scale)
				}
			}
			break
		}
	}
	return &radii
}

// borderRadiusPath is the default export, radius(): the path of a box, or "" if
// no corner is rounded. partialSides is nil or has 4 items. fullCorners is
// whether partial sides include the whole corners at their ends. inset is nil,
// or the insets for the inner edge of a border, top, right, bottom and left:
// the radii are reduced by them.
func borderRadiusPath(b box, style *Obj, partialSides []bool, fullCorners bool, inset *[4]float64) string {
	left, top, width, height := b.left, b.top, b.width, b.height
	resolved := resolveBorderRadii(width, height, style, partialSides != nil)
	if resolved == nil {
		return ""
	}
	radii := *resolved
	cornerShapes := resolveCornerShapes(style)

	if inset != nil {
		t, r, b, l := inset[0], inset[1], inset[2], inset[3]
		left += l
		top += t
		width = max(0, width-l-r)
		height = max(0, height-t-b)
		reduce := func(corner *[2]float64, x, y float64) {
			corner[0] = max(0, corner[0]-x)
			corner[1] = max(0, corner[1]-y)
		}
		reduce(&radii[0], l, t)
		reduce(&radii[1], r, t)
		reduce(&radii[2], r, b)
		reduce(&radii[3], l, b)
	}

	if cornerShapes != [4]float64{1, 1, 1, 1} {
		return radiusShapedPath(left, top, width, height, radii, cornerShapes, partialSides, fullCorners)
	}

	topLeft, topRight, bottomRight, bottomLeft := radii[0], radii[1], radii[2], radii[3]
	pair := func(x, y float64) string { return numStr(x) + "," + numStr(y) }
	arc := func(r [2]float64) string { return pair(r[0], r[1]) }
	// The radii of the arcs at the ends of the sides.
	p := [4]string{arc(topRight), arc(bottomRight), arc(bottomLeft), arc(topLeft)}
	segments := [4]string{
		"h" + numStr(width-topLeft[0]-topRight[0]) + " a" + p[0] + " 0 0 1 " + pair(topRight[0], topRight[1]),
		"v" + numStr(height-topRight[1]-bottomRight[1]) + " a" + p[1] + " 0 0 1 " + pair(-bottomRight[0], bottomRight[1]),
		"h" + numStr(bottomRight[0]+bottomLeft[0]-width) + " a" + p[2] + " 0 0 1 " + pair(-bottomLeft[0], -bottomLeft[1]),
		"v" + numStr(bottomLeft[1]+topLeft[1]-height) + " a" + p[3] + " 0 0 1 " + pair(topLeft[0], -topLeft[1]),
	}

	if partialSides != nil {
		// "However it is not defined what these transitions look like or what function maps from this ratio to a point on the curve."
		// https://w3c.github.io/csswg-drafts/css-backgrounds-3/#corner-transitions
		start := slices.Index(partialSides, false)
		if !paintAny(partialSides) {
			throw("Invalid `partialSides`.")
		}
		if start == -1 {
			start = 0
		} else {
			for !partialSides[start] {
				start = (start + 1) % 4
			}
		}

		getArc := func(i int) (from, to string) {
			c0 := radiusArcCenterOffset(radii[i])
			switch i {
			case 0:
				return pair(left+topLeft[0]-c0, top+topLeft[1]-c0),
					pair(left+topLeft[0], top)
			case 1:
				return pair(left+width-topRight[0]+c0, top+topRight[1]-c0),
					pair(left+width, top+topRight[1])
			case 2:
				return pair(left+width-bottomRight[0]+c0, top+height-bottomRight[1]+c0),
					pair(left+width-bottomRight[0], top+height)
			}
			return pair(left+bottomLeft[0]-c0, top+height-bottomLeft[1]+c0),
				pair(left, top+height-bottomLeft[1])
		}

		from, to := getArc(start)
		if fullCorners {
			// The start of the corner before the sides.
			from = [4]string{
				pair(left, top+topLeft[1]),
				pair(left+width-topRight[0], top),
				pair(left+width, top+height-bottomRight[1]),
				pair(left+bottomLeft[0], top+height),
			}[start]
		}
		l := "M" + from + " A" + p[(start+3)%4] + " 0 0 1 " + to
		result := ""
		length := 0
		for ; length < 4 && partialSides[(start+length)%4]; length++ {
			result += l + " "
			l = segments[(start+length)%4]
		}
		if fullCorners {
			return result + l
		}

		// For the last segment, we skip the full arc and add the half arc.
		end := (start + length) % 4
		l, _, _ = strings.Cut(l, " ")
		from, _ = getArc(end)
		return result + l + " A" + p[(end+3)%4] + " 0 0 1 " + from
	}

	// Generate the path
	return "M" + pair(left+topLeft[0], top) + " " + strings.Join(segments[:], " ")
}
