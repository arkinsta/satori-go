// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/border.ts.

package engine

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

var borderDirections = [4]string{"borderTop", "borderRight", "borderBottom", "borderLeft"}

func borderCompareDirections(a, b string, style *Obj) bool {
	return paintStrictEqual(style.Get(a+"Width"), style.Get(b+"Width")) &&
		paintStrictEqual(style.Get(a+"Style"), style.Get(b+"Style")) &&
		paintStrictEqual(style.Get(a+"Color"), style.Get(b+"Color"))
}

func borderHasWidth(style *Obj) bool {
	for _, d := range borderDirections {
		if truthy(style.Get(d + "Width")) {
			return true
		}
	}
	return false
}

func borderWidths(style *Obj) (widths [4]float64) {
	for i, d := range borderDirections {
		widths[i] = paintNum(style, d+"Width")
	}
	return widths
}

// getBorderClipPath returns "" if there's no border. currentClipPathID can be
// `overflow: hidden` from parent containers.
func getBorderClipPath(id string, currentClipPathID any, borderPath, borderType string, b box, style *Obj) (defs, clipID string) {
	if !borderHasWidth(style) {
		return "", ""
	}

	// In SVG, stroke is always centered on the path and there is no
	// existing property to make it behave like CSS border. So here we
	// 2x the border width and introduce another clip path to clip the
	// overflowed part.
	clipID = "satori_bc-" + id
	return xmlString("clipPath", obj(
		"id", clipID,
		"clip-path", paintURL(currentClipPathID),
	), xmlString(borderType, obj(
		"x", b.left,
		"y", b.top,
		"width", b.width,
		"height", b.height,
		"d", orUndef(borderPath),
	), "")), clipID
}

// borderSidesRegion is the region of a group of adjacent sides of a box. Sides
// are split at the lines from the outer to the inner corners, and extend into
// the box to include the strokes of rounded corners.
func borderSidesRegion(sides []bool, bx box, style *Obj) string {
	left, top, width, height := bx.left, bx.top, bx.width, bx.height
	widths := borderWidths(style)
	t, r, b, l := widths[0], widths[1], widths[2], widths[3]
	ratio := func(size, sum float64) float64 {
		if sum == 0 || sum != sum {
			return math.Inf(1)
		}
		return size / sum
	}
	scale := min(ratio(height, t+b), ratio(width, l+r))
	right := left + width
	bottom := top + height
	// The corners where each side starts, clockwise from the top left.
	outer := [4][2]float64{{left, top}, {right, top}, {right, bottom}, {left, bottom}}
	// The inner corners, moved towards the center.
	l, t, r, b = float64(l*scale), float64(t*scale), float64(r*scale), float64(b*scale)
	inner := [4][2]float64{{left + l, top + t}, {right - r, top + t}, {right - r, bottom - b}, {left + l, bottom - b}}

	// The first side of the group, after a side that isn't in it.
	first, count := 0, 0
	for i := 3; i >= 0; i-- {
		if sides[i] {
			count++
			if !sides[(i+3)%4] {
				first = i
			}
		}
	}
	points := make([]string, 0, 10)
	add := func(p [2]float64) { points = append(points, numStr(p[0])+","+numStr(p[1])) }
	for i := 0; i <= count; i++ {
		add(outer[(first+i)%4])
	}
	for i := count; i >= 0; i-- {
		add(inner[(first+i)%4])
	}
	return strings.Join(points, " ")
}

// The squared distances from black of `#202020`, and from white of `#ebebeb`.
// Colors closer to black are lightened instead of darkened, and colors closer
// to white aren't lightened.
const (
	borderNearBlack = 3 * 0x20 * 0x20
	borderNearWhite = 3 * (0xff - 0xeb) * (0xff - 0xeb)
)

func borderScaleColor(rgb [3]float64, multiplier float64) [3]float64 {
	for i, c := range rgb {
		rgb[i] = math.Floor((c / 255) * multiplier * 255.996)
	}
	return rgb
}

func borderLighten(rgb [3]float64) [3]float64 {
	v := max(rgb[0], rgb[1], rgb[2]) / 255
	if v == 0 {
		return [3]float64{0x54, 0x54, 0x54}
	}
	return borderScaleColor(rgb, min(1, v+0.33)/v)
}

func borderDarken(rgb [3]float64) [3]float64 {
	v := max(rgb[0], rgb[1], rgb[2]) / 255
	if v == 0 {
		return rgb
	}
	return borderScaleColor(rgb, max(0, (v-0.33)/v))
}

// borderShadeColor returns the dark and light shades of a color for the sides
// of `inset`, `outset`, `groove` and `ridge` borders. CSS leaves them to the
// user agent, these are the ones of Chrome.
func borderShadeColor(color any) (dark, light any) {
	s, _ := color.(string)
	parsed := parseColor(s, "")
	if parsed == nil {
		return color, color
	}
	rgb := [3]float64{jsRound(parsed[0]), jsRound(parsed[1]), jsRound(parsed[2])}
	alpha := parsed[3]
	distance := func(to float64) float64 {
		sum := 0.0
		for _, c := range rgb {
			sum += float64((c - to) * (c - to))
		}
		return sum
	}
	var darkRGB, lightRGB [3]float64
	if distance(0) <= borderNearBlack {
		darkRGB = borderLighten(rgb)
		lightRGB = borderLighten(darkRGB)
	} else {
		darkRGB = borderDarken(rgb)
		lightRGB = rgb
		if !(distance(255) < borderNearWhite) {
			lightRGB = borderLighten(rgb)
		}
	}
	format := func(c [3]float64) string {
		channels := numStr(c[0]) + "," + numStr(c[1]) + "," + numStr(c[2])
		if alpha < 1 {
			return "rgba(" + channels + "," + numStr(alpha) + ")"
		}
		return "rgb(" + channels + ")"
	}
	return format(darkRGB), format(lightRGB)
}

// borderPasses splits a border into passes of solid, dashed and dotted lines:
// `double`, `groove` and `ridge` borders have an outer and an inner line, and
// `inset`, `outset`, `groove` and `ridge` sides have shades of their color.
// inner is nil without a second line. offset is the inset of its outer edge,
// top, right, bottom and left.
func borderPasses(style *Obj) (outer, inner *Obj, offset [4]float64) {
	outer, inner = style.Clone(), style.Clone()
	hasInner := false
	for i, d := range borderDirections {
		width := paintNum(style, d+"Width")
		lineStyle := style.Get(d + "Style")
		if !truthy(lineStyle) {
			lineStyle = "solid"
		}
		color := style.Get(d + "Color")
		isTopLeft := i == 0 || i == 3
		outerWidth := width
		outerStyle := lineStyle
		outerColor := color
		innerWidth := 0.0
		innerColor := color
		switch lineStyle {
		case "none", "hidden":
			outerWidth = 0
		case "double":
			// Two lines with a third of the width each, solid if they'd be thinner
			// than a pixel.
			outerStyle = "solid"
			if width >= 3 {
				outerWidth = jsRound(width / 3)
				innerWidth = outerWidth
				offset[i] = width - innerWidth
			}
		case "groove", "ridge":
			// Two halves with shades of the color, the outer one rounded up. A
			// line thinner than 2px is solid.
			outerStyle = "solid"
			if width >= 2 {
				dark, light := borderShadeColor(color)
				outerWidth = min(width, math.Ceil(width/2))
				offset[i] = outerWidth
				innerWidth = width - outerWidth
				if (lineStyle == "groove") == isTopLeft { // dark outside
					outerColor, innerColor = dark, light
				} else {
					outerColor, innerColor = light, dark
				}
			}
		case "inset", "outset":
			dark, light := borderShadeColor(color)
			outerStyle = "solid"
			outerColor = light
			if (lineStyle == "inset") == isTopLeft {
				outerColor = dark
			}
		}
		outer.Set(d+"Width", outerWidth)
		outer.Set(d+"Style", outerStyle)
		outer.Set(d+"Color", outerColor)
		inner.Set(d+"Width", innerWidth)
		inner.Set(d+"Style", "solid")
		inner.Set(d+"Color", innerColor)
		if innerWidth != 0 {
			hasInner = true
		}
	}
	if !hasInner {
		inner = nil
	}
	return outer, inner, offset
}

type borderArgs struct {
	id    string
	box   box
	props *Obj
	// asContentMask draws the area of the border and, unless maskBorderOnly is
	// set, the padding.
	asContentMask, maskBorderOnly bool
}

// border is the default export of builder/border.ts.
func border(a borderArgs, style *Obj) string {
	if a.asContentMask {
		return borderDraw(a, style, style, [4]float64{})
	}

	outer, inner, offset := borderPasses(style)
	result := borderDraw(a, outer, style, [4]float64{})
	if inner == nil {
		return result
	}
	// The inner line is clipped to its outer edge, like the outer line to the
	// edge of the box.
	clipID := "satori_bc-" + a.id + "-inner"
	edge := borderEdge(a.box, style, offset)
	result += xmlString("defs", obj(), xmlString("clipPath",
		obj("id", clipID, "clip-path", a.props.Get("clip-path")),
		xmlString("path", obj("d", edge), "")))
	a.id += "-inner"
	a.props = a.props.Clone()
	a.props.Set("clip-path", "url(#"+clipID+")")
	return result + borderDraw(a, inner, style, offset)
}

// borderEdge is the path of a box inset by top, right, bottom and left.
func borderEdge(b box, style *Obj, inset [4]float64) string {
	if path := borderRadiusPath(b, style, nil, false, &inset); path != "" {
		return path
	}
	return paintRectPath(b.left+inset[3], b.top+inset[0], b.width-inset[3]-inset[1], b.height-inset[0]-inset[2])
}

// borderFitDashGap is the gap between dashes, as close to gap as possible, so
// that an open path starts and ends with a dash, and a closed path has whole
// dashes and gaps. Like `SelectBestDashGap` of Chrome.
func borderFitDashGap(length, dash, gap float64, closed bool) float64 {
	fewer := math.Floor(ternary(closed, length, length+gap) / (dash + gap))
	fewerGap := (length - float64(fewer*dash)) / ternary(closed, fewer, fewer-1)
	moreGap := (length - float64((fewer+1)*dash)) / ternary(closed, fewer+1, fewer)
	if moreGap <= 0 || math.Abs(fewerGap-gap) < math.Abs(moreGap-gap) {
		return fewerGap
	}
	return moreGap
}

// borderQuarterArc is a quarter of the perimeter of an ellipse, by Ramanujan's
// approximation.
func borderQuarterArc(x, y float64) float64 {
	return (math.Pi * (float64(3*(x+y)) - math.Sqrt((float64(3*x)+y)*(x+float64(3*y))))) / 4
}

// borderInsetRadii reduces the radii of the corners by insets.
func borderInsetRadii(radii *[4][2]float64, inset [4]float64) *[4][2]float64 {
	if radii == nil {
		return nil
	}
	result := *radii
	for i := range result {
		result[i][0] = max(0, result[i][0]-inset[ternary(i%3 == 0, 3, 1)])
		result[i][1] = max(0, result[i][1]-inset[ternary(i < 2, 0, 2)])
	}
	return &result
}

func borderIsRound(corner [2]float64) bool { return corner[0] > 0 && corner[1] > 0 }

// borderRoundedContour is a closed path around a rounded box, inset by inset,
// and the sum of the lengths of its sides and corners. Like in Chrome, it
// starts at the left end of the top side and goes clockwise.
func borderRoundedContour(b box, style *Obj, inset [4]float64) (d string, length float64) {
	left := b.left + inset[3]
	top := b.top + inset[0]
	right := b.left + b.width - inset[1]
	bottom := b.top + b.height - inset[2]
	radii := borderInsetRadii(resolveBorderRadii(b.width, b.height, style, true), inset)
	tl, tr, br, bl := radii[0], radii[1], radii[2], radii[3]
	arc := func(corner [2]float64, toX, toY float64) string {
		to := numStr(toX) + "," + numStr(toY)
		if borderIsRound(corner) {
			return "A" + numStr(corner[0]) + "," + numStr(corner[1]) + " 0 0 1 " + to
		}
		return "L" + to
	}
	d = "M" + numStr(left+tl[0]) + "," + numStr(top) +
		"H" + numStr(right-tr[0]) +
		arc(tr, right, top+tr[1]) +
		"V" + numStr(bottom-br[1]) +
		arc(br, right-br[0], bottom) +
		"H" + numStr(left+bl[0]) +
		arc(bl, left, bottom-bl[1]) +
		"V" + numStr(top+tl[1]) +
		arc(tl, left+tl[0], top) +
		"Z"
	corner := func(c [2]float64) float64 {
		if borderIsRound(c) {
			return borderQuarterArc(c[0], c[1])
		}
		return paintHypot(c[0], c[1])
	}
	for _, segment := range [8]float64{
		right - tr[0] - left - tl[0],
		corner(tr),
		bottom - br[1] - top - tr[1],
		corner(br),
		right - br[0] - left - bl[0],
		corner(bl),
		bottom - bl[1] - top - tl[1],
		corner(tl),
	} {
		length += max(0, segment)
	}
	return d, length
}

func borderDashes(dash, gap float64) string { return numStr(dash) + " " + numStr(gap) }

// borderClosedDashArray is the dashes of a closed path, like in Chrome: whole
// dashes and gaps, two smaller dashes on short paths, and a solid line on
// shorter ones.
func borderClosedDashArray(length, dash, gap float64) any {
	if length <= dash*2 {
		return nil
	}
	if length <= 2*(dash+gap) {
		scale := length / (2 * (dash + gap))
		return borderDashes(dash*scale, gap*scale)
	}
	return borderDashes(dash, borderFitDashGap(length, dash, gap, true))
}

// borderDrawPatternedSide draws a dotted or dashed side along the middle of the
// side. Dots are round, or square if they're smaller than 3px, with a dot at
// each corner. Dashes are twice as long as the width, or three times if it's
// smaller than 3px, with a dash at each end, so they cover the corners together
// with the dashes of the next sides. On rounded borders, dashes go around the
// whole border instead. clipped is whether the line is clipped to the area of
// the border.
func borderDrawPatternedSide(side int, lineStyle string, b box, style *Obj, offset [4]float64, attributes *Obj, clipped bool) string {
	widths := borderWidths(style)
	width := widths[side]
	sides := []bool{false, false, false, false}
	sides[side] = true
	horizontal := side%2 == 0
	var center [4]float64
	for i, o := range offset {
		center[i] = o + widths[i]/2
	}
	attributes = attributes.Clone()
	attributes.Set("fill", "none")

	if lineStyle == "dotted" {
		length := b.height - center[0] - center[2]
		if horizontal {
			length = b.width - center[1] - center[3]
		}
		count := max(1, jsRound(length/(2*width)))
		attributes.Set("stroke-width", width)
		if width >= 3 {
			attributes.Set("stroke-linecap", "round")
			attributes.Set("stroke-dasharray", borderDashes(0, length/count))
		} else {
			attributes.Set("stroke-dasharray", borderDashes(width, width))
			// Square dots start at the edge of the box.
			attributes.Set("stroke-dashoffset", width/2)
		}
		attributes.Set("d", borderRadiusPath(b, style, sides, false, &center))
		return xmlString("path", attributes, "")
	}

	dash, gap := float64(width*3), float64(width*2)
	if width >= 3 {
		dash, gap = float64(width*2), width
	}
	// A line without room for two dashes is solid.
	dasharray := func(length float64) any {
		if length > dash*2 {
			return borderDashes(dash, borderFitDashGap(length, dash, gap, false))
		}
		return nil
	}

	// Like in Chrome, dashes of rounded borders go around the whole border, and
	// each side shows the ones in its region. Chrome dashes a closed path inset
	// by half the widths rounded down, with its length rounded down, and draws
	// it wide enough to cover the border, clipped to it. The corners have the
	// same centers as those of the border, so the dashes are cut along the same
	// lines as if they were drawn along its middle.
	if borderIsRoundedBox(b, style) {
		inset := center
		strokeWidth := width
		if clipped {
			for i, o := range offset {
				inset[i] = o + math.Trunc(widths[i]/2)
			}
			strokeWidth = 2 * slices.Max(widths[:])
		}
		d, length := borderRoundedContour(b, style, inset)
		attributes.Set("stroke-width", strokeWidth)
		attributes.Set("stroke-dasharray", borderClosedDashArray(math.Trunc(length), dash, gap))
		attributes.Set("d", d)
		return xmlString("path", attributes, "")
	}

	attributes.Set("stroke-width", width)

	// Sides with shaped corners go from corner to corner, including the corners,
	// so the dashes at the ends of adjacent sides cover the corners together.
	if radii := borderInsetRadii(resolveBorderRadii(b.width, b.height, style, false), center); radii != nil {
		corners := [2][2]float64{radii[side], radii[(side+1)%4]}
		if borderIsRound(corners[0]) || borderIsRound(corners[1]) {
			sum := 0.0
			for _, c := range corners {
				sum = sum + ternary(horizontal, c[0], c[1]) - borderQuarterArc(c[0], c[1])
			}
			length := ternary(horizontal, b.width, b.height) - center[(side+3)%4] - center[(side+1)%4] - sum
			attributes.Set("stroke-dasharray", dasharray(length))
			attributes.Set("d", borderRadiusPath(b, style, sides, true, &center))
			return xmlString("path", attributes, "")
		}
	}

	left := b.left + offset[3]
	top := b.top + offset[0]
	right := b.left + b.width - offset[1]
	bottom := b.top + b.height - offset[2]
	half := width / 2
	attributes.Set("stroke-dasharray", dasharray(ternary(horizontal, right-left, bottom-top)))
	line := func(x, y float64, command string, to float64) string {
		return "M" + numStr(x) + "," + numStr(y) + command + numStr(to)
	}
	switch side {
	case 0:
		attributes.Set("d", line(left, top+half, "H", right))
	case 1:
		attributes.Set("d", line(right-half, top, "V", bottom))
	case 2:
		attributes.Set("d", line(right, bottom-half, "H", left))
	case 3:
		attributes.Set("d", line(left+half, bottom, "V", top))
	}
	return xmlString("path", attributes, "")
}

func borderHasRoundCorners(style *Obj) bool {
	return resolveCornerShapes(style) == [4]float64{1, 1, 1, 1}
}

// borderIsRoundedBox is whether a box has rounded corners, and none of another
// shape.
func borderIsRoundedBox(b box, style *Obj) bool {
	if !borderHasRoundCorners(style) {
		return false
	}
	radii := resolveBorderRadii(b.width, b.height, style, false)
	return radii != nil && slices.ContainsFunc(radii[:], borderIsRound)
}

// borderDraw is drawBorder(). regionStyle is the style of the whole border,
// which splits the sides at the corners. offset is the inset of the outer edge
// of the line, top, right, bottom and left.
func borderDraw(a borderArgs, style, regionStyle *Obj, offset [4]float64) string {
	b := a.box

	// No border
	if !a.asContentMask && !borderHasWidth(style) {
		return ""
	}

	var fullBorder strings.Builder

	// Sides with different styles meet diagonally at the corners, so each
	// group of sides is clipped to its region.
	splitCorners := false
	hasDashes := false
	if !a.asContentMask {
		for i, d := range borderDirections {
			if !borderCompareDirections(d, borderDirections[(i+1)%4], style) {
				splitCorners = true
			}
			if style.Get(d+"Style") == any("dashed") {
				hasDashes = true
			}
		}
	}
	group := 0
	ring := ""
	ringID := ""
	maxWidth := 0.0
	isRounded := !a.asContentMask && borderIsRoundedBox(b, style)
	// Rounded dashed borders are drawn clipped to the area of the border. The
	// inner edge of shaped corners isn't known, so their sides keep their own
	// widths.
	if (splitCorners || hasDashes && isRounded) && borderHasRoundCorners(style) {
		widths := borderWidths(style)
		maxWidth = slices.Max(widths[:])
		var innerInset [4]float64
		for i, o := range offset {
			innerInset[i] = o + widths[i]
		}
		inner := borderRadiusPath(b, style, nil, false, &innerInset)
		if inner == "" {
			inner = paintRectPath(
				b.left+innerInset[3],
				b.top+innerInset[0],
				max(0, b.width-innerInset[1]-innerInset[3]),
				max(0, b.height-innerInset[0]-innerInset[2]),
			)
		}
		// The area of the border, between the outer and inner edges.
		ringID = "satori_br-" + a.id
		ring = xmlString("clipPath", obj("id", ringID), xmlString("path", obj(
			"d", borderEdge(b, style, offset)+" "+inner,
			"clip-rule", "evenodd",
		), ""))
	}
	clipToRegion := func(sides []bool, content string) string {
		clipID := "satori_bs-" + a.id + "-" + strconv.Itoa(group)
		group++
		return xmlString("defs", obj(), ternary(group == 1, ring, "")+
			xmlString("clipPath", obj("id", clipID),
				xmlString("polygon", obj("points", borderSidesRegion(sides, b, regionStyle)), ""))) +
			xmlString("g", obj("transform", a.props.Get("transform"), "clip-path", "url(#"+clipID+")"), content)
	}
	drawSides := func(sides []bool, attributes *Obj) string {
		if !splitCorners {
			return xmlString("path", attributes, "")
		}
		attributes.Delete("transform")
		// Draw the whole corners, clipped where the sides meet and to the area of
		// the border, so the width changes along the corners.
		attributes.Set("d", borderRadiusPath(b, style, sides, true, &offset))
		if ringID != "" {
			attributes.Set("stroke-width", maxWidth*2)
		}
		path := xmlString("path", attributes, "")
		if ringID != "" {
			path = xmlString("g", obj("clip-path", "url(#"+ringID+")"), path)
		}
		return clipToRegion(sides, path)
	}

	// Draws a group of adjacent sides with the same style, the one of side i.
	drawGroup := func(sides []bool, i int) string {
		d := borderDirections[i]
		lineStyle := style.Str(d + "Style")
		color := style.Get(d + "Color")
		w := paintNum(style, d+"Width")
		if a.asContentMask && !a.maskBorderOnly {
			w += paintNum(style, "padding"+paintSides[i])
		}
		if w == 0 || w != w {
			return ""
		}
		if !a.asContentMask && (lineStyle == "dotted" || lineStyle == "dashed") {
			attributes := a.props.Clone()
			attributes.Delete("transform")
			attributes.Set("stroke", color)
			props := a.props.Clone()
			props.Set("stroke", color)
			clipped := lineStyle == "dashed" && ringID != "" && isRounded
			clipToRing := func(path string) string {
				if !clipped {
					return path
				}
				return xmlString("g", obj("clip-path", "url(#"+ringID+")"), path)
			}
			// Dashes of rounded borders with the same style on all sides go around
			// the whole border once.
			if lineStyle == "dashed" && paintAll(sides) && isRounded {
				path := borderDrawPatternedSide(0, lineStyle, b, style, offset, ternary(clipped, attributes, props), clipped)
				if !clipped {
					return path
				}
				return xmlString("defs", obj(), ring) +
					xmlString("g", obj("transform", a.props.Get("transform")), clipToRing(path))
			}
			lines := ""
			for side := 0; side < 4; side++ {
				if !sides[side] {
					continue
				}
				path := borderDrawPatternedSide(side, lineStyle, b, style, offset, ternary(splitCorners, attributes, props), clipped && splitCorners)
				if splitCorners {
					sideOnly := []bool{false, false, false, false}
					sideOnly[side] = true
					path = clipToRegion(sideOnly, clipToRing(path))
				}
				lines += path
			}
			return lines
		}
		if a.asContentMask {
			color = "#000"
		}
		return drawSides(sides, obj("width", b.width, "height", b.height).Assign(a.props, obj(
			"fill", "none",
			"stroke", color,
			"stroke-width", w*2,
			"d", borderRadiusPath(b, style, sides, false, &offset),
		)))
	}

	// Start after a change of style, so sides with the same style are drawn
	// together.
	start := 0
	for i := 0; i < 3 && borderCompareDirections(borderDirections[start], borderDirections[(start+3)%4], style); i++ {
		start = (start + 3) % 4
	}

	partialSides := []bool{false, false, false, false}
	i := 0
	for n := 0; n < 4; n++ {
		i = (start + n) % 4
		partialSides[i] = true
		if !borderCompareDirections(borderDirections[i], borderDirections[(i+1)%4], style) {
			fullBorder.WriteString(drawGroup(partialSides, i))
			partialSides = []bool{false, false, false, false}
		}
	}
	if paintAny(partialSides) {
		fullBorder.WriteString(drawGroup(partialSides, i))
	}
	return fullBorder.String()
}
