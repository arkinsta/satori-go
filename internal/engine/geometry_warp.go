// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/geometry/warp.ts.

package engine

import (
	"math"
	"strings"
)

// `--satori-warp`: deforms everything an element draws. Satori draws text as
// glyph outlines and boxes as paths, so the geometry itself is warped: every
// point of the element's paths (and shapes, turned into paths) runs through the
// warp functions, after straight segments are cut into short pieces so they
// bend. The result is plain vector paths, exact at any resolution and the same
// in every renderer.
//
// The warp happens in the element's own coordinates, before its transform, over
// its border box. Clip paths and masks bend with what they clip; fills
// (gradients, patterns) and raster images aren't warped.

const warpProp = "--satori-warp"

type warpFunction struct {
	typ                          string
	angle                        float64 // arc, arch and twist, in degrees
	amount                       float64 // bulge
	amplitude, wavelength, phase float64 // wave
	x, y                         float64 // perspective, in degrees
}

// parseWarp parses `none | <warp-function>+`.
func parseWarp(value string, fontSize float64, style *Obj) []warpFunction {
	value = jsTrim(value)
	if value == "" || value == "none" {
		return nil
	}
	invalid := func() { throw("%s", "Invalid `"+warpProp+"` value: \""+value+"\".") }
	angle := func(part string) float64 {
		if part == "" {
			invalid()
		}
		if part == "0" {
			return 0
		}
		degrees, ok := shapesDegree(part)
		if !ok {
			invalid()
		}
		return degrees
	}
	length := func(part string) float64 {
		var n *float64
		if part != "" {
			n = lengthToNumber(part, fontSize, 0, style, false)
		}
		if n == nil || *n != *n {
			invalid()
		}
		return *n
	}
	var functions []warpFunction
	for _, text := range shapesSplit(value) {
		name, argument, ok := shapesFunction(text, false, false)
		if !ok {
			invalid()
		}
		args := shapesSplit(argument)
		first, second, third := shapesAt(args, 0), shapesAt(args, 1), shapesAt(args, 2)
		fn := warpFunction{typ: strings.ToLower(name)}
		switch fn.typ {
		case "arc", "arch", "twist":
			fn.angle = angle(first)
		case "bulge":
			if first == "" {
				invalid()
			}
			if fn.amount = toNumber(first); !isFinite(fn.amount) {
				invalid()
			}
		case "wave":
			fn.amplitude = length(first)
			fn.wavelength = max(1, length(second))
			if third != "" {
				fn.phase = angle(third)
			}
		case "perspective":
			fn.x = angle(first)
			if second != "" {
				fn.y = angle(second)
			}
		default:
			throw("%s", "Unsupported `"+name+"()` in `"+warpProp+"`.")
		}
		functions = append(functions, fn)
	}
	return functions
}

const warpRadians = shapesPi / 180

// warpMapping returns a warp function as a mapping of points of the box.
func warpMapping(fn warpFunction, b box) func(p point) point {
	x0, y0, w, h := b.left, b.top, b.width, b.height
	cx := x0 + w/2
	cy := y0 + h/2
	arc := func(theta float64) func(p point) point {
		// The box's horizontal middle line becomes an arc of the angle, of its
		// length; lines above and below become concentric arcs.
		if math.Abs(theta) < 1e-6 || shapesUnset(w) {
			return func(p point) point { return p }
		}
		radius := w / theta
		return func(p point) point {
			phi := (p[0] - cx) / radius
			r := radius + (cy - p[1])
			return point{cx + float64(r*math.Sin(phi)), cy + radius - float64(r*math.Cos(phi))}
		}
	}
	switch fn.typ {
	case "arc":
		return arc(fn.angle * warpRadians)
	case "arch":
		// The arc, eased out towards the bottom edge, which stays straight.
		bend := arc(fn.angle * warpRadians)
		return func(p point) point {
			t := 0.0
			if !shapesUnset(h) {
				t = min(1, max(0, (y0+h-p[1])/h))
			}
			return pathLerp(p, bend(p), t)
		}
	case "bulge":
		return func(p point) point {
			s := 0.0
			if !shapesUnset(w) {
				s = (p[0] - cx) / (w / 2)
			}
			return point{p[0], cy + float64((p[1]-cy)*(1+float64(fn.amount*max(0, 1-float64(s*s)))))}
		}
	case "wave":
		phase := float64(fn.phase * warpRadians)
		return func(p point) point {
			return point{p[0], p[1] + float64(fn.amplitude*math.Sin((2*shapesPi*(p[0]-x0))/fn.wavelength+phase))}
		}
	case "twist":
		reach := shapesHypot(w, h) / 2
		if shapesUnset(reach) {
			reach = 1
		}
		return func(p point) point {
			x, y := p[0]-cx, p[1]-cy
			a := fn.angle * warpRadians * (shapesHypot(x, y) / reach)
			c, s := math.Cos(a), math.Sin(a)
			return point{
				cx + float64(x*c) - float64(y*s),
				cy + float64(x*s) + float64(y*c),
			}
		}
	case "perspective":
		// The box as a plane tilted around its middle lines, seen from a distance
		// of twice its larger side.
		distance := 2 * max(w, h)
		if shapesUnset(distance) {
			distance = 1
		}
		cosX, sinX := math.Cos(fn.x*warpRadians), math.Sin(fn.x*warpRadians)
		cosY, sinY := math.Cos(fn.y*warpRadians), math.Sin(fn.y*warpRadians)
		return func(p point) point {
			x, y := p[0]-cx, p[1]-cy
			y1 := y * cosX
			z1 := y * sinX
			x2 := float64(x*cosY) + float64(z1*sinY)
			z2 := float64(-x*sinY) + float64(z1*cosY)
			scale := distance / max(1, distance+z2)
			return point{cx + float64(x2*scale), cy + float64(y1*scale)}
		}
	}
	return func(p point) point { return p }
}

func warpInvert(m matrix2d) matrix2d {
	a, b, c, d, e, f := m[0], m[1], m[2], m[3], m[4], m[5]
	det := float64(a*d) - float64(b*c)
	if shapesUnset(det) {
		det = 1
	}
	return matrix2d{
		d / det, -b / det, -c / det, a / det,
		(float64(c*f) - float64(d*e)) / det,
		(float64(b*e) - float64(a*f)) / det,
	}
}

var warpIdentity = matrix2d{1, 0, 0, 1, 0, 0}

func warpParseMatrix(transform string) matrix2d {
	if transform != "" {
		if m, ok := shapesMatrixNumbers(svgTransformToCSS(transform)); ok {
			return m
		}
	}
	return warpIdentity
}

// warpNode is a node of the SVG that Satori generates: an element with
// double-quoted attributes, or text (or markup that's kept as it is).
type warpNode struct {
	tag        string // "" for text
	text       string
	attributes *Obj // of strings
	children   []*warpNode
}

const (
	// warpMaxDepth bounds the recursion into nested elements.
	warpMaxDepth = 10000
	// warpMaxRescans is how often, on average, the text can be scanned again
	// for tags after a `<` that doesn't start one.
	warpMaxRescans = 8
)

var warpUnescaper = strings.NewReplacer("&quot;", `"`, "&lt;", "<", "&gt;", ">", "&#39;", "'", "&amp;", "&")

// warpTag is a tag, whose attributes are all quoted or without a value.
type warpTag struct {
	name                 string
	closing, selfClosing bool
	attributes           *Obj
}

// warpScanTag parses the tag at svg[start], which is a `<`. It returns where
// it ends, or if it isn't a tag, how far it got.
//
//	<(\/?)([a-zA-Z][\w:.-]*)((?:\s+[^\s=>/]+(?:="[^"]*")?)*)\s*(\/?)>
func warpScanTag(svg string, start int) (tag warpTag, end int, ok bool) {
	i := start + 1
	if i < len(svg) && svg[i] == '/' {
		tag.closing = true
		i++
	}
	n := xmlTagNameLength(svg[i:], true)
	if n == 0 {
		return tag, i, false
	}
	tag.name = svg[i : i+n]
	i += n
	for {
		spaces := i
		for n := shapesSpaceLen(svg, i); n > 0; n = shapesSpaceLen(svg, i) {
			i += n
		}
		if i >= len(svg) {
			return tag, i, false
		}
		if svg[i] == '>' {
			return tag, i + 1, true
		}
		if svg[i] == '/' {
			tag.selfClosing = true
			return tag, i + 2, i+1 < len(svg) && svg[i+1] == '>'
		}
		if i == spaces || svg[i] == '=' {
			return tag, i, false
		}
		name := i
		for i < len(svg) && svg[i] != '=' && svg[i] != '>' && svg[i] != '/' && shapesSpaceLen(svg, i) == 0 {
			i++
		}
		key, value := svg[name:i], ""
		if i < len(svg) && svg[i] == '=' {
			if i+1 >= len(svg) || svg[i+1] != '"' {
				return tag, i, false
			}
			i += 2
			length := strings.IndexByte(svg[i:], '"')
			if length == -1 {
				return tag, len(svg), false
			}
			value = svg[i : i+length]
			i += length + 1
		}
		if !tag.closing {
			if tag.attributes == nil {
				tag.attributes = &Obj{}
			}
			if strings.IndexByte(value, '&') != -1 {
				value = warpUnescaper.Replace(value)
			}
			tag.attributes.Set(key, value)
		}
	}
}

func warpParse(svg string) []*warpNode {
	root := &warpNode{}
	stack := []*warpNode{root}
	budget := warpMaxRescans*len(svg) + 1<<16
	for i := 0; i < len(svg); {
		parent := stack[len(stack)-1]
		if svg[i] != '<' {
			end := strings.IndexByte(svg[i:], '<')
			if end == -1 {
				end = len(svg) - i
			}
			parent.children = append(parent.children, &warpNode{text: svg[i : i+end]})
			i += end
			continue
		}
		if budget < 0 {
			i++
			continue
		}
		tag, end, ok := warpScanTag(svg, i)
		if !ok {
			// The `<` is dropped, and what follows is text.
			budget -= end - i
			i++
			continue
		}
		i = end
		if tag.closing {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		node := &warpNode{tag: tag.name, attributes: tag.attributes}
		if node.attributes == nil {
			node.attributes = &Obj{}
		}
		parent.children = append(parent.children, node)
		if !tag.selfClosing {
			if len(stack) > warpMaxDepth {
				throw("The elements in `%s` are nested too deeply.", warpProp)
			}
			stack = append(stack, node)
		}
	}
	return root.children
}

func warpSerialize(b *strings.Builder, nodes []*warpNode) {
	for _, node := range nodes {
		if node.tag == "" {
			b.WriteString(node.text)
			continue
		}
		assertValidXMLName(node.tag, "element")
		b.WriteByte('<')
		b.WriteString(node.tag)
		for _, attribute := range node.attributes.entries {
			assertValidXMLName(attribute.key, "attribute")
			b.WriteByte(' ')
			b.WriteString(attribute.key)
			b.WriteString(`="`)
			b.WriteString(escapeXML(attribute.val))
			b.WriteByte('"')
		}
		if len(node.children) == 0 {
			b.WriteString("/>")
			continue
		}
		b.WriteByte('>')
		warpSerialize(b, node.children)
		b.WriteString("</")
		b.WriteString(node.tag)
		b.WriteByte('>')
	}
}

func warpNumber(attributes *Obj, name string, fallback float64) float64 {
	if n := parseFloat(attributes.Str(name)); isFinite(n) {
		return n
	}
	return fallback
}

// warpShapePath returns a shape element's outline as path data; ok is false for
// other elements.
func warpShapePath(node *warpNode) (d string, ok bool) {
	a := node.attributes
	num := func(name string) float64 { return warpNumber(a, name, 0) }
	switch node.tag {
	case "path":
		return a.Str("d"), a.Has("d")
	case "rect":
		x, y, w, h := num("x"), num("y"), num("width"), num("height")
		if w <= 0 || h <= 0 {
			return "", true
		}
		rx := num("rx")
		if !a.Has("rx") {
			rx = num("ry")
		}
		ry := rx
		if a.Has("ry") {
			ry = num("ry")
		}
		rx = min(rx, w/2)
		ry = min(ry, h/2)
		if rx == 0 || ry == 0 {
			return shapesCat("M", x, " ", y, "H", x+w, "V", y+h, "H", x, "Z"), true
		}
		arc := shapesCat("A", rx, " ", ry, " 0 0 1 ")
		return shapesCat(
			"M", x+rx, " ", y,
			"H", x+w-rx, arc, x+w, " ", y+ry,
			"V", y+h-ry, arc, x+w-rx, " ", y+h,
			"H", x+rx, arc, x, " ", y+h-ry,
			"V", y+ry, arc, x+rx, " ", y, "Z",
		), true
	case "circle", "ellipse":
		cx, cy, rx, ry := num("cx"), num("cy"), num("rx"), num("ry")
		if node.tag == "circle" {
			rx = num("r")
			ry = rx
		}
		if rx <= 0 || ry <= 0 {
			return "", true
		}
		arc := shapesCat("A", rx, " ", ry, " 0 1 0 ")
		return shapesCat("M", cx-rx, " ", cy, arc, cx+rx, " ", cy, arc, cx-rx, " ", cy, "Z"), true
	case "line":
		return shapesCat("M", num("x1"), " ", num("y1"), "L", num("x2"), " ", num("y2")), true
	case "polyline", "polygon":
		values := shapesNumbers(a.Str("points"))
		var b strings.Builder
		for i := 0; i+1 < len(values); i += 2 {
			b.WriteByte(ternary[byte](i == 0, 'M', 'L'))
			b.WriteString(numStr(values[i]))
			b.WriteByte(' ')
			b.WriteString(numStr(values[i+1]))
		}
		if node.tag == "polygon" {
			b.WriteByte('Z')
		}
		return b.String(), true
	}
	return "", false
}

var warpGeometry = []string{
	"x", "y", "width", "height", "rx", "ry", "cx", "cy", "r",
	"x1", "y1", "x2", "y2", "points", "d", "transform",
}

// warpIsDefinition reports whether an element isn't geometry, and draws nothing
// where it is.
func warpIsDefinition(tag string) bool {
	switch tag {
	case "linearGradient", "radialGradient", "pattern", "filter", "style":
		return true
	}
	return false
}

// warpIsOpaque reports whether the contents of an element are in their own
// coordinates, or not geometry: they're kept as they are.
func warpIsOpaque(tag string) bool {
	return warpIsDefinition(tag) || tag == "text" || tag == "image" || tag == "foreignObject"
}

type warper struct {
	maps            []func(point) point
	matrix, inverse matrix2d
	step            float64
	// budget is of pieces for the whole element, so huge shapes get longer
	// pieces rather than taking unbounded time and memory.
	budget int
	// referrers has the transform of each element that uses a clip path or mask,
	// by its id.
	referrers map[string]matrix2d
}

// warpSVG returns the element's SVG with its geometry warped. elementMatrix is
// the element's own transform (from its border box to the image), so the warp
// happens in the element's coordinates.
func warpSVG(svg string, functions []warpFunction, b box, elementMatrix matrix2d) string {
	if len(functions) == 0 {
		return svg
	}
	w := &warper{
		matrix:  elementMatrix,
		inverse: warpInvert(elementMatrix),
		// Pieces short enough to bend smoothly, relative to the box.
		step:      min(8, max(1.5, min(b.width, b.height)/48)),
		budget:    500000,
		referrers: map[string]matrix2d{},
	}
	for _, fn := range functions {
		w.maps = append(w.maps, warpMapping(fn, b))
	}
	nodes := warpParse(svg)
	w.collect(nodes, warpIdentity)
	w.visit(nodes, warpIdentity)
	var result strings.Builder
	result.Grow(len(svg))
	warpSerialize(&result, nodes)
	return result.String()
}

func (w *warper) warp(p point) point {
	p = applyMatrix(w.inverse, p)
	for _, f := range w.maps {
		p = f(p)
	}
	return applyMatrix(w.matrix, p)
}

func (w *warper) collect(nodes []*warpNode, matrix matrix2d) {
	for _, node := range nodes {
		if node.tag == "" {
			continue
		}
		own := multiplyMatrix(matrix, warpParseMatrix(node.attributes.Str("transform")))
		for _, key := range [2]string{"clip-path", "mask"} {
			// ^url\(#(.+)\)$
			id, ok := strings.CutPrefix(node.attributes.Str(key), "url(#")
			id, closed := strings.CutSuffix(id, ")")
			if !ok || !closed || id == "" || strings.ContainsAny(id, "\n\r\u2028\u2029") {
				continue
			}
			if _, ok := w.referrers[id]; !ok {
				w.referrers[id] = own
			}
		}
		if !warpIsOpaque(node.tag) {
			w.collect(node.children, own)
		}
	}
}

func (w *warper) visit(nodes []*warpNode, matrix matrix2d) {
	for i, node := range nodes {
		if node.tag == "" {
			continue
		}
		if warpIsOpaque(node.tag) || node.tag == "use" || node.tag == "svg" {
			// Not warped (inline SVG has coordinates of its own). It keeps the
			// transforms of the groups around it, which are baked into the warped
			// shapes instead, by a group around it.
			isIdentity := true
			for k, v := range matrix {
				isIdentity = isIdentity && math.Abs(v-warpIdentity[k]) < 1e-9
			}
			if !isIdentity && !warpIsDefinition(node.tag) {
				nodes[i] = &warpNode{
					tag:        "g",
					attributes: obj("transform", svgMatrix(matrix)),
					children:   []*warpNode{node},
				}
			}
			continue
		}
		transform := warpParseMatrix(node.attributes.Str("transform"))
		if d, ok := warpShapePath(node); ok {
			w.shape(node, d, multiplyMatrix(matrix, transform))
			continue
		}
		if node.tag == "clipPath" || node.tag == "mask" {
			// Their content is in the coordinates of the element that uses them,
			// whose transform is baked into its warped shapes: so it's baked into
			// theirs too.
			if user, ok := w.referrers[node.attributes.Str("id")]; ok {
				matrix := multiplyMatrix(user, transform)
				w.container(node, matrix)
				continue
			}
		}
		// Containers (groups, defs and the rest): their transform is baked into
		// their children.
		w.container(node, multiplyMatrix(matrix, transform))
	}
}

func (w *warper) container(node *warpNode, matrix matrix2d) {
	// A mask's region covers where its warped content can go.
	if node.tag == "mask" && node.attributes.Str("width") != "" {
		w.maskRegion(node, matrix)
	}
	node.attributes.Delete("transform")
	w.visit(node.children, matrix)
}

// shape turns a shape element into a warped path.
func (w *warper) shape(node *warpNode, d string, matrix matrix2d) {
	// The transform is baked into the points, so strokes scale with it.
	scale := math.Sqrt(math.Abs(float64(matrix[0]*matrix[3]) - float64(matrix[1]*matrix[2])))
	if shapesUnset(scale) {
		scale = 1
	}
	segments := subdivide(
		mapPoints(parsePathData(d), func(p point) point { return applyMatrix(matrix, p) }),
		w.step*scale,
		min(100000, max(256, w.budget)),
	)
	w.budget -= len(segments)
	for _, key := range warpGeometry {
		node.attributes.Delete(key)
	}
	if node.attributes.Str("stroke-width") != "" && scale != 1 {
		node.attributes.Set("stroke-width", numStr(warpNumber(node.attributes, "stroke-width", 1)*scale))
	}
	node.attributes.Set("d", serializePath(mapPoints(segments, w.warp)))
	node.tag = "path"
	node.children = nil
}

func (w *warper) maskRegion(node *warpNode, matrix matrix2d) {
	num := func(name string) float64 { return warpNumber(node.attributes, name, 0) }
	x, y, width, height := num("x"), num("y"), num("width"), num("height")
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for t := 0.0; t <= 16; t++ {
		for _, p := range [4]point{
			{x + float64(width*t)/16, y},
			{x + float64(width*t)/16, y + height},
			{x, y + float64(height*t)/16},
			{x + width, y + float64(height*t)/16},
		} {
			p = w.warp(applyMatrix(matrix, p))
			x0 = min(x0, p[0])
			y0 = min(y0, p[1])
			x1 = max(x1, p[0])
			y1 = max(y1, p[1])
		}
	}
	node.attributes.Set("x", numStr(x0-1))
	node.attributes.Set("y", numStr(y0-1))
	node.attributes.Set("width", numStr(x1-x0+2))
	node.attributes.Set("height", numStr(y1-y0+2))
}
