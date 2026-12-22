// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/geometry/text-path.ts.

package engine

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// `--satori-text-path`: text set along a curve, each glyph kept rigid and turned
// to the curve's direction, like SVG's `<textPath>`. Satori draws text as glyph
// outlines, so each glyph's outline is moved and rotated as a whole: curves stay
// exact, and long shadows and other effects built from the outlines follow.
//
// A glyph is found as the contours of a line that overlap horizontally (the dot
// of an "i" with its stem). Its position along the line becomes a distance along
// the curve, its distance from the first line's baseline a distance from the
// curve.

const (
	textPathProp        = "--satori-text-path"
	textPathStartProp   = "--satori-text-path-start"
	textPathSideProp    = "--satori-text-path-side"
	textPathCornersProp = "--satori-text-path-corners"
	textPathOffsetProp  = "--satori-text-path-offset"
)

const (
	// textPathMaxPoints is the most points of curves, over all lines, that text
	// is set on.
	textPathMaxPoints = 20_000_000
	// textPathMaxCornerTests is the most tests of words against corners.
	textPathMaxCornerTests = 50_000_000
)

// textCurve is a curve as points with their distance along it.
type textCurve struct {
	points  []point
	lengths []float64
	closed  bool
}

func (c textCurve) total() float64 { return c.lengths[len(c.lengths)-1] }

// textPathShape resolves the arguments of a shape for a box.
type textPathShape struct {
	value    string
	box      box
	fontSize float64
	style    *Obj
}

func (s textPathShape) invalid() {
	throw("%s", "Invalid `"+textPathProp+"` value: \""+s.value+"\".")
}

func (s textPathShape) length(token string, basis float64) float64 {
	n := lengthToNumber(token, s.fontSize, basis, s.style, true)
	if n == nil || *n != *n {
		s.invalid()
	}
	return *n
}

func (s textPathShape) position(tokens []string) point {
	coordinate := func(token string, basis float64) float64 {
		switch token {
		case "left", "top":
			return 0
		case "center", "":
			return 0.5 * basis
		case "right", "bottom":
			return basis
		}
		return s.length(token, basis)
	}
	x, y := shapesAt(tokens, 0), shapesAt(tokens, 1)
	if len(tokens) == 1 && (x == "top" || x == "bottom") {
		x, y = "", x
	}
	return point{s.box.left + coordinate(x, s.box.width), s.box.top + coordinate(y, s.box.height)}
}

var (
	textPathAtPattern      = regexp.MustCompile(shapesSpace + `+(?i:at)` + shapesSpace + `+`)
	textPathRoundPattern   = regexp.MustCompile(shapesSpace + `+(?i:round)` + shapesSpace + `+`)
	textPathFillPattern    = regexp.MustCompile(`^(?:nonzero|evenodd)` + shapesSpace + `*,` + shapesSpace + `*`)
	textPathOutlinePattern = regexp.MustCompile(`^#(` + shapesNoSpace + `+)(?:` + shapesSpace + `+(?i:contour)` + shapesSpace + `+(\d+))?$`)
)

// parseTextPathShape parses `none | circle() | ellipse() | path()` into path
// data, in the coordinates of the image, or "" without a curve. The shapes take
// the arguments of `clip-path`'s, relative to the box; `circle()` and
// `ellipse()` start at the top and run clockwise.
func parseTextPathShape(value string, b box, fontSize float64, style *Obj, outlines map[string]string) string {
	value = jsTrim(value)
	if value == "" || value == "none" {
		return ""
	}
	s := textPathShape{value, b, fontSize, style}
	name, args, ok := shapesFunction(value, false, true)
	if !ok {
		s.invalid()
	}
	args = jsTrim(args)

	switch strings.ToLower(name) {
	case "path":
		d := args[len(textPathFillPattern.FindString(args)):]
		n := len(d)
		if n < 2 || d[0] != '"' && d[0] != '\'' || d[n-1] != d[0] {
			s.invalid()
		}
		// Relative to the box, like `clip-path: path()`.
		return serializePath(mapPoints(parsePathData(d[1:n-1]), func(p point) point {
			return point{b.left + p[0], b.top + p[1]}
		}))
	case "circle":
		return s.ellipse(args, true)
	case "ellipse":
		return s.ellipse(args, false)
	case "outline":
		return s.outline(args, outlines)
	case "inset":
		return s.rect(args, true)
	case "rect":
		return s.rect(args, false)
	}
	throw("%s", "Unsupported `"+strings.ToLower(name)+"()` in `"+textPathProp+"`.")
	return ""
}

func (s textPathShape) ellipse(args string, circle bool) string {
	parts := textPathAtPattern.Split(args, 3)
	tokens := shapesSplit(parts[0])
	center := s.position(shapesSplit(shapesAt(parts, 1)))
	cx, cy := center[0], center[1]
	toLeft := cx - s.box.left
	toTop := cy - s.box.top
	toRight := s.box.left + s.box.width - cx
	toBottom := s.box.top + s.box.height - cy
	side := func(token string, basis float64, distances ...float64) float64 {
		switch token {
		case "", "closest-side":
			return slices.Min(distances)
		case "farthest-side":
			return slices.Max(distances)
		}
		return s.length(token, basis)
	}
	var rx, ry float64
	if circle {
		rx = side(shapesAt(tokens, 0), shapesHypot(s.box.width, s.box.height)/math.Sqrt2, toLeft, toRight, toTop, toBottom)
		ry = rx
	} else {
		rx = side(shapesAt(tokens, 0), s.box.width, toLeft, toRight)
		ry = side(shapesAt(tokens, 1), s.box.height, toTop, toBottom)
	}
	if !(rx > 0) || !(ry > 0) {
		s.invalid()
	}
	return shapesCat("M", cx, " ", cy-ry,
		"A", rx, " ", ry, " 0 1 1 ", cx, " ", cy+ry,
		"A", rx, " ", ry, " 0 1 1 ", cx, " ", cy-ry, "Z")
}

// outline is `outline(#<id> [contour <n>])`: a contour of the glyphs of the
// element with that `id`, drawn before, the first by default. Contours run
// clockwise from their top, like `circle()`, so text stands outside.
func (s textPathShape) outline(args string, outlines map[string]string) string {
	m := textPathOutlinePattern.FindStringSubmatch(args)
	if m == nil {
		s.invalid()
	}
	outline := outlines[m[1]]
	if outline == "" {
		throw("%s", "`outline(#"+m[1]+")` in `"+textPathProp+"` needs an element with that id, with text, drawn before it.")
	}
	polygons := flattenPath(parsePathData(outline), 0.1)
	index := 1.0
	if m[2] != "" {
		index = toNumber(m[2])
	}
	if !(index >= 1 && index <= float64(len(polygons))) {
		s.invalid()
	}
	// Without repeated points, such as the contour's closing point: rotated to
	// the middle, a zero-length segment would break the curve's normals.
	all := polygons[int(index)-1]
	var points []point
	for i, p := range all {
		q := all[(i+1)%len(all)]
		if math.Abs(p[0]-q[0]) > 1e-3 || math.Abs(p[1]-q[1]) > 1e-3 {
			points = append(points, p)
		}
	}
	if len(points) < 3 {
		s.invalid()
	}
	// Clockwise on screen, where y points down, has a positive area.
	if longShadowSignedArea(points) < 0 {
		slices.Reverse(points)
	}
	top := 0
	for i, p := range points {
		if p[1] < points[top][1] {
			top = i
		}
	}
	var b strings.Builder
	for i := range points {
		p := points[(top+i)%len(points)]
		b.WriteByte(ternary[byte](i == 0, 'M', 'L'))
		b.WriteString(numStr(p[0]))
		b.WriteByte(' ')
		b.WriteString(numStr(p[1]))
	}
	b.WriteByte('Z')
	return b.String()
}

// rect is `inset(<top> <right> <bottom> <left> round <radius>)`, which is inset
// from the edges, or `rect()`, which has the offsets of its edges from the top
// and left edges, like with `clip-path`. Both start at the middle of the top
// edge and run clockwise.
func (s textPathShape) rect(args string, inset bool) string {
	parts := textPathRoundPattern.Split(args, 3)
	tokens := shapesSplit(parts[0])
	if len(tokens) == 0 || len(tokens) > 4 {
		s.invalid()
	}
	t := tokens[0]
	r, b, l := t, t, t
	if len(tokens) > 1 {
		r, l = tokens[1], tokens[1]
	}
	if len(tokens) > 2 {
		b = tokens[2]
	}
	if len(tokens) > 3 {
		l = tokens[3]
	}
	var x0, y0, x1, y1 float64
	if inset {
		x0 = s.box.left + s.length(l, s.box.width)
		y0 = s.box.top + s.length(t, s.box.height)
		x1 = s.box.left + s.box.width - s.length(r, s.box.width)
		y1 = s.box.top + s.box.height - s.length(b, s.box.height)
	} else {
		edge := func(token string, basis, auto float64) float64 {
			if token == "auto" {
				return auto
			}
			return s.length(token, basis)
		}
		y0 = s.box.top + edge(t, s.box.height, 0)
		x1 = s.box.left + edge(r, s.box.width, s.box.width)
		y1 = s.box.top + edge(b, s.box.height, s.box.height)
		x0 = s.box.left + edge(l, s.box.width, 0)
	}
	if !(x1 > x0) || !(y1 > y0) {
		s.invalid()
	}
	radius := 0.0
	if len(parts) > 1 && parts[1] != "" {
		radius = s.length(shapesWords(parts[1])[0], s.box.width)
	}
	k := max(min(radius, (x1-x0)/2, (y1-y0)/2), 0)
	arc := func(x, y float64) string {
		if k == 0 {
			return ""
		}
		return shapesCat("A", k, " ", k, " 0 0 1 ", x, " ", y)
	}
	return shapesCat("M", (x0+x1)/2, " ", y0, "H", x1-k, arc(x1, y0+k), "V", y1-k, arc(x1-k, y1),
		"H", x0+k, arc(x0, y1-k), "V", y0+k, arc(x0+k, y0), "Z")
}

// textCurveOf returns the first subpath as a curve; a closed one wraps around.
func textCurveOf(d string, reverse bool) (curve textCurve, ok bool) {
	segments := parsePathData(d)
	closed := false
	for _, s := range segments {
		closed = closed || s.typ == 'Z'
	}
	var points []point
	if polygons := flattenPath(segments, 0.05); len(polygons) > 0 {
		points = polygons[0]
	} else {
		// An open path with two points isn't a polygon to flattenPath; read it as
		// lines.
		for _, s := range segments {
			if s.typ != 'Z' {
				points = append(points, s.to)
			}
		}
		if len(points) < 2 {
			return curve, false
		}
	}
	if closed {
		points = append(points, points[0])
	}
	if reverse {
		slices.Reverse(points)
	}
	curve = newTextCurve(points, closed)
	return curve, !shapesUnset(curve.total())
}

func newTextCurve(points []point, closed bool) textCurve {
	lengths := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		lengths[i] = lengths[i-1] + shapesDistance(points[i-1], points[i])
	}
	return textCurve{points, lengths, closed}
}

// parallel returns the curve moved by offset along its normal, for a line below
// the first: the lines keep their spacing instead of crowding on the inside of a
// bend.
func (c textCurve) parallel(offset float64) textCurve {
	if shapesUnset(offset) {
		return c
	}
	n := len(c.points)
	moved := make([]point, n)
	for i, p := range c.points {
		// The normal at a point, from the directions of the segments around it.
		before, after := i-1, i+1
		if i == 0 {
			before = ternary(c.closed, n-2, 0)
		}
		if i == n-1 {
			after = ternary(c.closed, 1, n-1)
		}
		dx := c.points[after][0] - c.points[before][0]
		dy := c.points[after][1] - c.points[before][1]
		length := shapesHypot(dx, dy)
		if shapesUnset(length) {
			length = 1
		}
		moved[i] = point{p[0] - float64((dy/length)*offset), p[1] + float64((dx/length)*offset)}
	}
	// Inside a bend tighter than the offset the curve folds; keep the original.
	if curve := newTextCurve(moved, c.closed); curve.total() > 0 {
		return curve
	}
	return c
}

// at returns the point and unit tangent at a distance along the curve; past its
// ends, along the tangent there.
func (c textCurve) at(s float64) (p, tangent point) {
	total := c.total()
	if c.closed {
		s = math.Mod(math.Mod(s, total)+total, total)
	}
	last := len(c.points) - 1
	i := 1
	if s >= total {
		i = last
	} else if s > 0 {
		// The first point, from the second one, that's at least as far.
		i = 1 + sort.Search(last-1, func(k int) bool { return !(c.lengths[1+k] < s) })
	}
	a, b := c.points[i-1], c.points[i]
	segment := c.lengths[i] - c.lengths[i-1]
	if shapesUnset(segment) {
		segment = 1
	}
	tangent = point{(b[0] - a[0]) / segment, (b[1] - a[1]) / segment}
	return pathLerp(a, b, (s-c.lengths[i-1])/segment), tangent
}

// textContour is a subpath with its bounds (control points included).
type textContour struct {
	segments       []pathSegment
	x0, x1, y0, y1 float64
}

func textContours(d string) []textContour {
	var result []textContour
	inf := math.Inf(1)
	for _, s := range parsePathData(d) {
		if s.typ == 'M' || len(result) == 0 {
			result = append(result, textContour{nil, inf, -inf, inf, -inf})
		}
		c := &result[len(result)-1]
		c.segments = append(c.segments, s)
		add := func(p point) {
			c.x0 = min(c.x0, p[0])
			c.x1 = max(c.x1, p[0])
			c.y0 = min(c.y0, p[1])
			c.y1 = max(c.y1, p[1])
		}
		switch s.typ {
		case 'Z':
			continue
		case 'C':
			add(s.c1)
			add(s.c2)
		case 'Q':
			add(s.c1)
		}
		add(s.to)
	}
	return slices.DeleteFunc(result, func(c textContour) bool { return !(c.x0 <= c.x1) })
}

type textPathOptions struct {
	// curve is path data in the coordinates of the image.
	curve string
	// start is where the text starts along the curve, as a length or a
	// percentage of its length.
	start string
	// side is `right` to run the curve backwards.
	side string
	// corners is `avoid` to move words that would turn a corner past it.
	corners string
	// offset moves the curve along its normal, towards the side the glyphs stand
	// on: out of a clockwise shape.
	offset float64
	// words are the outlines to find words in, if there are more than the
	// outline.
	words string
	// anchorX is the point of each line placed at the start: its left edge,
	// center or right edge.
	anchorX float64
	// baselines are those of the lines, top to bottom.
	baselines []float64
	fontSize  float64
	style     *Obj
}

type textGlyph struct {
	contours []textContour
	x0, x1   float64
}

type textLine struct {
	index  int
	glyphs []textGlyph
}

// textGlyphsByLine returns the glyphs of each line, in the order that lines are
// first seen: contours of a line overlapping horizontally by a third of the
// narrower one, or one inside the other, on the line whose baseline is nearest
// to their middle.
func textGlyphsByLine(outline string, baselines []float64) []textLine {
	var lines []textLine
	var contours [][]textContour
	positions := map[int]int{}
	isSorted := slices.IsSorted(baselines)
	for _, c := range textContours(outline) {
		best := textNearestBaseline(baselines, isSorted, (c.y0+c.y1)/2)
		at, ok := positions[best]
		if !ok {
			at = len(lines)
			positions[best] = at
			lines = append(lines, textLine{index: best})
			contours = append(contours, nil)
		}
		contours[at] = append(contours[at], c)
	}
	for i := range lines {
		slices.SortStableFunc(contours[i], func(a, b textContour) int { return cmp.Compare(a.x0, b.x0) })
		var glyphs []textGlyph
		for _, c := range contours[i] {
			if len(glyphs) > 0 {
				glyph := &glyphs[len(glyphs)-1]
				overlap := min(glyph.x1, c.x1) - max(glyph.x0, c.x0)
				if overlap > min(glyph.x1-glyph.x0, c.x1-c.x0)/3 {
					glyph.contours = append(glyph.contours, c)
					glyph.x0 = min(glyph.x0, c.x0)
					glyph.x1 = max(glyph.x1, c.x1)
					continue
				}
			}
			glyphs = append(glyphs, textGlyph{[]textContour{c}, c.x0, c.x1})
		}
		lines[i].glyphs = glyphs
	}
	return lines
}

// textNearestBaseline returns the index of the first baseline that's nearest to
// a position.
func textNearestBaseline(baselines []float64, isSorted bool, y float64) int {
	if !isSorted || y != y {
		best := 0
		for i, baseline := range baselines {
			if math.Abs(baseline-y) < math.Abs(baselines[best]-y) {
				best = i
			}
		}
		return best
	}
	after := sort.SearchFloat64s(baselines, y)
	if after == 0 {
		return 0
	}
	if after < len(baselines) && math.Abs(baselines[after]-y) < math.Abs(baselines[after-1]-y) {
		return after
	}
	return sort.SearchFloat64s(baselines, baselines[after-1])
}

// textWordsOf returns the words of a line, as horizontal extents: glyphs split
// by gaps wider than a fifth of the font size, and than twice the usual gap, for
// spaced letters.
func textWordsOf(glyphs []textGlyph, fontSize float64) [][2]float64 {
	extents := make([][2]float64, len(glyphs))
	for i, glyph := range glyphs {
		extents[i] = [2]float64{glyph.x0, glyph.x1}
	}
	slices.SortStableFunc(extents, func(a, b [2]float64) int { return cmp.Compare(a[0], b[0]) })
	var gaps []float64
	for i := 1; i < len(extents); i++ {
		gaps = append(gaps, extents[i][0]-extents[i-1][1])
	}
	slices.Sort(gaps)
	usual := 0.0
	if len(gaps) > 0 {
		usual = gaps[len(gaps)/2]
	}
	threshold := max(fontSize*0.2, usual*2)
	var words [][2]float64
	for _, e := range extents {
		if n := len(words); n > 0 && e[0]-words[n-1][1] <= threshold {
			words[n-1][1] = max(words[n-1][1], e[1])
		} else {
			words = append(words, e)
		}
	}
	return words
}

// corners returns the corners of a curve, as ranges of distance along it: where
// it turns by more than 45° within window, e.g. a sharp corner or a tight round
// one.
func (c textCurve) corners(window float64) [][2]float64 {
	n := len(c.points)
	type turn struct{ s, angle float64 }
	var turns []turn
	for i := ternary(c.closed, 0, 1); i < n-1; i++ {
		before := c.points[ternary(i > 0, i-1, max(n-2, 0))]
		p, after := c.points[i], c.points[i+1]
		a := math.Atan2(p[1]-before[1], p[0]-before[0])
		b := math.Atan2(after[1]-p[1], after[0]-p[0])
		angle := b - a
		for angle > shapesPi {
			angle -= 2 * shapesPi
		}
		for angle < -shapesPi {
			angle += 2 * shapesPi
		}
		if math.Abs(angle) > 0.01 {
			turns = append(turns, turn{c.lengths[i], angle})
		}
	}
	var corners [][2]float64
	// Turns at the start of the window are taken from the sum, rather than
	// adding up every window.
	total := 0.0
	end := 0 // the first turn past the window
	for i := 0; i < len(turns); {
		if end <= i {
			total = turns[i].angle
			end = i + 1
		}
		for end < len(turns) && turns[end].s-turns[i].s <= window {
			total += turns[end].angle
			end++
		}
		if math.Abs(math.Abs(total)-shapesPi/4) < 1e-6 && end-i < 1000 {
			// Without the rounding errors of taking turns out of the sum.
			total = 0
			for _, t := range turns[i:end] {
				total += t.angle
			}
		}
		if math.Abs(total) > shapesPi/4 {
			corners = append(corners, [2]float64{turns[i].s, turns[end-1].s})
			i = end
		} else {
			total -= turns[i].angle
			i++
		}
	}
	return corners
}

// textCornerShifts returns how far each word of a line moves along the curve so
// that none turns a corner: a word that would is moved past it, with the words
// after it.
func textCornerShifts(words [][2]float64, path textCurve, begin, anchorX, fontSize float64, budget *int) []float64 {
	total := path.total()
	// A round corner counts while its radius is under about 2.5em: a word set
	// around it would visibly bend.
	corners := path.corners(fontSize * 2)
	pad := float64(fontSize * 0.15)
	shifts := make([]float64, len(words))
	shift := 0.0
	for i, word := range words {
		for range len(corners) + 1 {
			s0 := begin + word[0] - anchorX + shift
			s1 := s0 + (word[1] - word[0])
			moved := false
			for _, corner := range corners {
				if *budget--; *budget < 0 {
					break
				}
				// Corners again on each turn around a closed curve.
				turns := 0.0
				if path.closed {
					turns = math.Floor((s0-corner[1]-pad)/total) + 1
				}
				offset := float64(turns * total)
				if s0 < corner[1]+offset+pad && s1 > corner[0]+offset-pad {
					shift += corner[1] + offset + pad - s0
					moved = true
					break
				}
			}
			if !moved {
				break
			}
		}
		shifts[i] = shift
	}
	return shifts
}

// setOnPath sets glyph outlines (path data) along the curve.
func setOnPath(outline string, options textPathOptions) string {
	if jsTrim(outline) == "" {
		return outline
	}
	curve, ok := textCurveOf(options.curve, options.side == "right")
	if !ok || len(options.baselines) == 0 {
		return outline
	}
	// The normal of parallel points to the glyphs' feet.
	curve = curve.parallel(-options.offset)
	total := curve.total()
	startValue := options.start
	if startValue == "" {
		startValue = "0"
	}
	start := 0.0
	if n := lengthToNumber(startValue, options.fontSize, total, options.style, true); n != nil && *n == *n {
		start = *n
	}
	wordLines := map[int][]textGlyph{}
	if options.corners == "avoid" {
		words := options.words
		if words == "" {
			words = outline
		}
		for _, line := range textGlyphsByLine(words, options.baselines) {
			wordLines[line.index] = line.glyphs
		}
	}

	lines := textGlyphsByLine(outline, options.baselines)
	if len(lines)*len(curve.points) > textPathMaxPoints {
		throw("The curve of `%s` has too many points for the lines of the text.", textPathProp)
	}
	budget := textPathMaxCornerTests
	var result strings.Builder
	for _, line := range lines {
		baseline := options.baselines[line.index]
		// Each line on its own parallel curve, starting at the same fraction of
		// it.
		path := curve.parallel(baseline - options.baselines[0])
		scale := path.total() / total
		begin := float64(start * scale)
		var words [][2]float64
		var shifts []float64
		if glyphs := wordLines[line.index]; len(glyphs) > 0 {
			words = textWordsOf(glyphs, options.fontSize)
			shifts = textCornerShifts(words, path, begin, options.anchorX, options.fontSize, &budget)
		}
		for _, glyph := range line.glyphs {
			center := (glyph.x0 + glyph.x1) / 2
			shift := 0.0
			// Words are apart, in order.
			if word := sort.Search(len(words), func(i int) bool { return center <= words[i][1] }); word < len(words) && center >= words[word][0] {
				shift = shifts[word]
			}
			p, tangent := path.at(begin + (center - options.anchorX) + shift)
			normal := point{-tangent[1], tangent[0]}
			for _, c := range glyph.contours {
				result.WriteString(serializePath(mapPoints(c.segments, func(q point) point {
					along := q[0] - center
					across := q[1] - baseline
					return point{
						p[0] + float64(tangent[0]*along) + float64(normal[0]*across),
						p[1] + float64(tangent[1]*along) + float64(normal[1]*across),
					}
				})))
			}
		}
	}
	return result.String()
}
