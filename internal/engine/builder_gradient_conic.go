// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/gradient/conic.ts.

package engine

import (
	"math"
	"slices"
	"sort"
	"strings"
)

const (
	// conicMaxBreaks bounds the positions of stops in a turn. The original has
	// no limit. A gradient that repeats more densely isn't visible as such, and
	// is only sampled.
	conicMaxBreaks = 20000
	// conicMaxWedges bounds the wedges. The original has no limit. Colors change
	// in larger steps past it.
	conicMaxWedges = 50000
)

// buildConicGradient: SVG has no conic gradients, so they're drawn as thin
// wedges around the center, each filled with the color in its middle.
// https://drafts.csswg.org/css-images-4/#conic-gradients
func buildConicGradient(a *gradientArgs, image string) (string, string) {
	gradient, method := extractInterpolationMethod(image)
	parsed := parseConicGradient(expandColorStops(gradient, nil))
	w, h := a.dimensions[0], a.dimensions[1]
	cx, cy := conicCenter(parsed.position, w, h, a.style)
	startAngle := calcDegree(parsed.angle)
	if startAngle != startAngle {
		startAngle = 0
	}

	stops := conicResolveStops(parsed.stops, a.style)
	colorAt := conicColorAt(stops, parsed.repeating, method)

	// Split at every stop, then into wedges of at most 1 degree, with at most
	// about 2 levels of difference in each channel.
	breaks := []float64{0, 1}
	for _, turn := range conicStopPositions(stops, parsed.repeating) {
		if turn > 0 && turn < 1 {
			breaks = append(breaks, turn)
		}
	}
	slices.Sort(breaks)
	breaks = slices.Compact(breaks)
	type segment struct{ start, end float64 }
	var segments []segment
	split := func(maxCount float64) bool {
		segments = segments[:0]
		for i := 0; i < len(breaks)-1; i++ {
			a.env.tick()
			start, end := breaks[i], breaks[i+1]
			if end-start < 1e-9 {
				continue
			}
			from := colorAt(start + 1e-9)
			to := colorAt(end - 1e-9)
			difference := math.Abs(from[3]-to[3]) * 255
			for c := 0; c < 3; c++ {
				difference = max(difference, math.Abs(float64(from[c]*from[3])-float64(to[c]*to[3]))*255)
			}
			count := min(maxCount, max(1, math.Ceil((end-start)*360), math.Ceil(difference/2)))
			if !(count >= 1) {
				count = 0 // like a loop to NaN
			}
			if len(segments)+int(count) > conicMaxWedges && maxCount > 1 {
				return false
			}
			for j := 0.0; j < count; j++ {
				segments = append(segments, segment{
					start + ((end-start)*j)/count,
					start + ((end-start)*(j+1))/count,
				})
			}
		}
		return true
	}
	if !split(256) {
		split(max(1, math.Floor(conicMaxWedges/float64(len(breaks)))))
	}

	// Far enough to cover the box with straight edges between arc points.
	radius := (max(
		paintHypot(cx, cy),
		paintHypot(w-cx, cy),
		paintHypot(cx, h-cy),
		paintHypot(w-cx, h-cy),
	) + 1) / math.Cos(math.Pi/12)
	center := "M" + conicRound(cx) + " " + conicRound(cy)
	wedge := func(start, end float64) string {
		var d strings.Builder
		d.WriteString(center)
		point := func(turn float64) {
			radians := ((startAngle + float64(turn*360)) * math.Pi) / 180
			d.WriteByte('L')
			d.WriteString(conicRound(cx + float64(radius*math.Sin(radians))))
			d.WriteByte(' ')
			d.WriteString(conicRound(cy - float64(radius*math.Cos(radians))))
		}
		point(start)
		// Points at most 30 degrees apart.
		steps := math.Ceil((end - start) * 12)
		for i := 1.0; i <= steps; i++ {
			point(start + ((end-start)*i)/steps)
		}
		d.WriteByte('Z')
		return d.String()
	}

	// Wedges are drawn without antialiasing, which would show their edges, e.g.
	// as seams. Each one overlaps the next one, which is drawn over it, and the
	// first one starts before the start, under the last one. Where the color
	// changes abruptly, an antialiased wedge is drawn over the edge.
	const overlap = 0.5 / 360
	isAbrupt := func(a, b rgba) bool {
		difference := 0.0
		for c := range a {
			difference = max(difference, math.Abs(a[c]-b[c]))
		}
		return difference*255 > 2
	}
	// Masks use the luminance, which is the alpha of the gradient.
	fillOf := func(color rgba) string {
		if a.asMask {
			return conicGray(color[3])
		}
		return conicHex(color)
	}
	// The color under the center, which may not be in any wedge.
	baseTurn := 0.0
	if len(segments) > 0 {
		baseTurn = segments[0].start
	}
	base := colorAt(baseTurn)
	translucent := base[3] < 1
	coverRect := func(fill string) string {
		return xmlString("rect", obj("width", w, "height", h, "fill", fill), "")
	}
	var colors, alphas, antialiasedColors, antialiasedAlphas strings.Builder
	colors.WriteString(coverRect(fillOf(base)))
	alphas.WriteString(coverRect(conicGray(base[3])))
	draw := func(start, end float64, color rgba, colors, alphas *strings.Builder) {
		a.env.tick()
		if color[3] < 1 {
			translucent = true
		}
		d := wedge(start, end)
		colors.WriteString(xmlString("path", obj("d", d, "fill", fillOf(color)), ""))
		if !a.asMask {
			alphas.WriteString(xmlString("path", obj("d", d, "fill", conicGray(color[3])), ""))
		}
	}
	for i, s := range segments {
		start, end := s.start, s.end
		if i == 0 {
			start -= overlap
		}
		if i != len(segments)-1 {
			end += overlap
		}
		draw(start, end, colorAt((s.start+s.end)/2), &colors, &alphas)
	}
	for i, s := range segments {
		before := colorAt(1 - 1e-9)
		if i > 0 {
			before = colorAt(s.start - 1e-9)
		}
		after := colorAt(s.start + 1e-9)
		if isAbrupt(before, after) {
			draw(s.start, min(s.end, s.start+2.0/360), after, &antialiasedColors, &antialiasedAlphas)
		}
	}
	group := func(content, antialiased *strings.Builder) string {
		return xmlString("g", obj("shape-rendering", "crispEdges"), content.String()) + antialiased.String()
	}
	content := group(&colors, &antialiasedColors)
	if translucent && !a.asMask {
		maskID := "satori_mask_" + a.id
		content = xmlString("mask", obj(
			"id", maskID,
			"maskUnits", "userSpaceOnUse",
			"x", 0.0,
			"y", 0.0,
			"width", w,
			"height", h,
		), group(&alphas, &antialiasedAlphas)) + xmlString("g", obj("mask", "url(#"+maskID+")"), content)
	}

	return a.pattern("satori_pattern_"+a.id, xmlString("svg", obj(
		"width", w,
		"height", h,
		"viewBox", "0 0 "+numStr(w)+" "+numStr(h),
		"overflow", "hidden",
	), content))
}

func conicRound(value float64) string { return numStr(jsRound(float64(value*10)) / 10) }

func conicHex(color rgba) string {
	const digits = "0123456789abcdef"
	out := []byte{'#'}
	for _, c := range color[:3] {
		if c != c {
			out = append(out, "NaN"...)
			continue
		}
		n := int(jsRound(float64(min(1, max(0, c)) * 255)))
		out = append(out, digits[n>>4], digits[n&15])
	}
	return string(out)
}

func conicGray(value float64) string { return conicHex(rgba{value, value, value}) }

type conicKeyword struct {
	axis     byte // x, y or 0 for both
	fraction float64
}

var conicKeywords = map[string]conicKeyword{
	"left":   {'x', 0},
	"right":  {'x', 1},
	"top":    {'y', 0},
	"bottom": {'y', 1},
	"center": {0, 0.5},
}

func conicCenter(position string, width, height float64, style *Obj) (float64, float64) {
	tokens := paintFields(position)
	x, y := width/2, height/2

	// `<x> <y>`, or keywords in any order.
	var lengths []string
	for _, token := range tokens {
		keyword, ok := conicKeywords[token]
		switch {
		case !ok:
			lengths = append(lengths, token)
		case keyword.axis == 'x':
			x = keyword.fraction * width
		case keyword.axis == 'y':
			y = keyword.fraction * height
		}
	}
	if len(lengths) > 0 && len(tokens) <= 2 {
		resolve := func(token string, base, fallback float64) float64 {
			return paintDeref(lengthToNumber(token, paintFontSize(style), base, style, true), fallback)
		}
		first, isKeyword := conicKeywords[tokens[0]]
		if len(tokens) == 1 || !isKeyword {
			x = resolve(lengths[0], width, x)
			if len(lengths) > 1 {
				y = resolve(lengths[1], height, y)
			}
		} else if first.axis == 'y' {
			x = resolve(lengths[0], width, x)
		} else {
			y = resolve(lengths[0], height, y)
		}
	}
	return x, y
}

// conicParseColor parses a color with channels from 0 to 1.
func conicParseColor(color, currentColor string) rgba {
	if strings.EqualFold(color, "currentcolor") {
		color = currentColor
	}
	parsed := parseColor(color, currentColor)
	if parsed == nil {
		return rgba{}
	}
	return rgba{parsed[0] / 255, parsed[1] / 255, parsed[2] / 255, parsed[3]}
}

// conicPosition is a position as a fraction of a turn, or nil.
func conicPosition(offset *lengthUnit) *float64 {
	if offset == nil {
		return nil
	}
	value := parseFloat(offset.value)
	switch offset.unit {
	case "%":
		value /= 100
	case "deg":
		value /= 360
	case "grad":
		value /= 400
	case "rad":
		value /= 2 * math.Pi
	case "turn":
	default:
		// Unitless zero.
		if value != 0 {
			return nil
		}
		value = 0
	}
	return &value
}

type conicResolvedStop struct {
	color rgba
	// parsed is the color before it's clipped to sRGB, or nil.
	parsed   *cssColor
	position float64
	hint     *float64
}

// conicResolveStops: https://drafts.csswg.org/css-images-4/#color-stop-fixup
func conicResolveStops(colorStops []conicStop, style *Obj) []conicResolvedStop {
	if len(colorStops) == 0 {
		return []conicResolvedStop{{}}
	}
	currentColor := str(style.Get("color"))
	stops := make([]conicResolvedStop, len(colorStops))
	hasPosition := make([]bool, len(colorStops))
	furthest := 1.0
	for i, stop := range colorStops {
		position := conicPosition(stop.offset)
		stops[i] = conicResolvedStop{
			color:    conicParseColor(stop.color, currentColor),
			parsed:   parseCSSColor(stop.color, currentColor),
			position: paintDeref(position, 0),
			hint:     conicPosition(stop.hint),
		}
		hasPosition[i] = position != nil
		furthest = max(furthest, stops[i].position)
	}
	hasPosition[0] = true
	if last := len(stops) - 1; !hasPosition[last] {
		stops[last].position = furthest
		hasPosition[last] = true
	}
	// A position can't be before the ones before it.
	previous := math.Inf(-1)
	for i := range stops {
		if hasPosition[i] {
			stops[i].position = max(stops[i].position, previous)
			previous = stops[i].position
		}
	}
	// Positions in between are spread evenly.
	for i := 1; i < len(stops); i++ {
		if hasPosition[i] {
			continue
		}
		next := i
		for !hasPosition[next] {
			next++
		}
		start, end := stops[i-1].position, stops[next].position
		for j := i; j < next; j++ {
			stops[j].position = start + ((end-start)*float64(j-i+1))/float64(next-i+1)
		}
		i = next
	}
	return stops
}

// conicStopPositions are the positions of all stops in [0, 1], repeated if
// needed.
func conicStopPositions(stops []conicResolvedStop, repeating bool) []float64 {
	first := stops[0].position
	period := stops[len(stops)-1].position - first
	positions := make([]float64, 0, len(stops))
	for _, stop := range stops {
		positions = append(positions, stop.position)
		if stop.hint != nil {
			positions = append(positions, *stop.hint)
		}
	}
	if !repeating || period <= 0 {
		return positions
	}
	startRepeat := math.Floor((0 - first) / period)
	endRepeat := math.Ceil((1 - first) / period)
	if (endRepeat-startRepeat+1)*float64(len(positions)) > conicMaxBreaks {
		return nil
	}
	var all []float64
	// Counting repeats instead of adding to k ends for huge numbers too.
	for i := 0.0; i <= endRepeat-startRepeat; i++ {
		k := startRepeat + i
		for _, position := range positions {
			all = append(all, position+float64(k*period))
		}
	}
	return all
}

func conicColorAt(stops []conicResolvedStop, repeating bool, method *interpolationMethod) func(turn float64) rgba {
	first := stops[0].position
	last := stops[len(stops)-1].position
	period := last - first
	return func(turn float64) rgba {
		p := turn
		if repeating && period > 0 {
			p = first + math.Mod(math.Mod(p-first, period)+period, period)
		}
		if p <= first {
			return stops[0].color
		}
		if p >= last || len(stops) < 2 {
			return stops[len(stops)-1].color
		}
		// The last stop at or before p that isn't the last one.
		i := sort.Search(len(stops)-2, func(i int) bool { return !(p >= stops[i+1].position) })
		a, b := &stops[i], &stops[i+1]
		length := b.position - a.position
		if length <= 0 {
			return b.color
		}
		t := (p - a.position) / length
		// A hint moves the middle of the transition.
		if a.hint != nil {
			t = gradientApplyHint(t, (*a.hint-a.position)/length)
		}
		if method != nil && a.parsed != nil && b.parsed != nil {
			c := mixColors(*a.parsed, *b.parsed, t, method)
			return rgba{c[0] / 255, c[1] / 255, c[2] / 255, c[3]}
		}
		// Interpolate with premultiplied alpha.
		alpha := a.color[3] + float64((b.color[3]-a.color[3])*t)
		if alpha == 0 {
			return rgba{}
		}
		result := rgba{3: alpha}
		for c := 0; c < 3; c++ {
			from, to := float64(a.color[c]*a.color[3]), float64(b.color[c]*b.color[3])
			result[c] = (from + float64((to-from)*t)) / alpha
		}
		return result
	}
}
