// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/backdrop-filter.ts.

package engine

import (
	"slices"
	"strings"
)

// backdropFilterArgs places a backdrop. The shape is a rect, or a path.
type backdropFilterArgs struct {
	id                                       string
	left, top, width, height                 float64
	path, typ, matrix, currentClipPath, mask string // "" = undefined
	filters                                  []*cssFilter
}

const (
	backdropMarker = "data-satori-backdrop"
	backdropRegion = "data-satori-backdrop-region"
)

// backdropFilter returns the definitions of a `backdrop-filter`, and a
// placeholder that resolveBackdrops replaces.
func backdropFilter(a backdropFilterArgs) (definitions, shape string) {
	if len(a.filters) == 0 {
		return "", ""
	}
	filterID := "satori_bf-" + a.id
	clipID := "satori_bfc-" + a.id
	expansion := getExpansion(a.filters)

	// The filter runs on a copy of what's drawn behind the element, in the
	// image's coordinates (see resolveBackdrops), so its region is the bounding
	// box of the transformed element, with what the filter reads around it.
	b := transformedBox(filterArea{a.left, a.top, a.width, a.height}, a.matrix)
	scale := max(shapesHypot(b.a, b.b), shapesHypot(b.c, b.d))
	x0 := b.x - float64(expansion.left*scale)
	y0 := b.y - float64(expansion.top*scale)
	x1 := b.x + b.width + float64(expansion.right*scale)
	y1 := b.y + b.height + float64(expansion.bottom*scale)
	placement := &filterPlacement{
		region: filterArea{x0, y0, x1 - x0, y1 - y0},
		box:    filterArea{b.x, b.y, b.width, b.height},
	}
	input := "SourceGraphic"
	var primitives strings.Builder
	for i, filter := range a.filters {
		result := shapesCat(filterID, "-", i)
		primitives.WriteString(buildFilterPrimitive(filter, input, result, true, placement))
		input = result
	}

	definitions = xmlString("filter", obj(
		"id", filterID,
		"x", x0,
		"y", y0,
		"width", x1-x0,
		"height", y1-y0,
		"filterUnits", "userSpaceOnUse",
		"color-interpolation-filters", "sRGB",
	), primitives.String()) + xmlString("clipPath", obj(
		"id", clipID,
		"clip-path", orUndef(a.currentClipPath),
	), xmlString(a.typ, obj(
		"x", a.left,
		"y", a.top,
		"width", a.width,
		"height", a.height,
		"d", orUndef(a.path),
		"transform", orUndef(a.matrix),
	), ""))

	// The placeholder has the region that the backdrop reads.
	region := shapesCat(jsRound(x0), " ", jsRound(y0), " ", jsRound(x1), " ", jsRound(y1))
	shape = xmlString("g", obj(
		backdropMarker, region,
		"filter", "url(#"+filterID+")",
		"clip-path", "url(#"+clipID+")",
		"mask", orUndef(a.mask),
	), "")
	return definitions, shape
}

const (
	// backdropMax is the most backdrops of an image.
	backdropMax = 64
	// backdropMaxCost is the most backdrops that drawing one backdrop draws,
	// itself included.
	backdropMaxCost = 64
	// backdropMaxUses is the most elements that the backdrops of an image draw
	// again in all.
	backdropMaxUses = 20000
)

// backdropIsDefinition reports whether an element only defines what other
// elements reference, and draws nothing.
func backdropIsDefinition(name string) bool {
	switch name {
	case "defs", "clipPath", "mask", "filter", "linearGradient", "radialGradient", "pattern", "marker", "symbol":
		return true
	}
	return false
}

// backdropArea is a region x0, y0, x1, y1.
type backdropArea [4]float64

func (a backdropArea) overlaps(b backdropArea) bool {
	return b[0] < a[2] && b[2] > a[0] && b[1] < a[3] && b[3] > a[1]
}

// backdropEdit is a change to the SVG: it replaces a part of it.
type backdropEdit struct {
	start, end int
	text       string
	// group is a resolved backdrop, instead of the text.
	group *backdropGroup
}

type backdropGroup struct {
	element *backdropElement
	// region and attributes are raw.
	region, attributes, uses string
}

// backdropElement is an element of the image, or a resolved backdrop.
type backdropElement struct {
	name       string
	attributes string // raw
	nameEnd    int
	id         string // once it's known
	// area is what a resolved backdrop reads, nil for other elements.
	area *backdropArea
	// cost is what the element costs to draw, in backdrops.
	cost     int
	children []*backdropElement // while it's open
}

// resolveBackdrops fills in the backdrops of `backdrop-filter`. SVG has no
// portable way to read what's already drawn (`BackgroundImage` works in few
// renderers), so each backdrop draws again what's drawn before it in its backdrop
// root, filtered and clipped to the element. The backdrop root is the image, or
// the closest group with a filter, opacity, a mask image or blending around the
// element. https://drafts.fxtf.org/filter-effects-2/#BackdropRoot
//
// The elements drawn before get an `id`, and the backdrop draws them with
// `<use>`, so the image doesn't grow with each backdrop. Shapes carry their own
// transforms, so they're drawn in place, inside the same groups as the backdrop.
// Earlier backdrops that don't overlap the region it reads are left out, so that
// each doesn't draw all the others again.
//
// Backdrops that read nothing of the image, given its size, are left out: they
// draw nothing, and librsvg fails to render an image with a filter that has an
// `feImage` and a region entirely outside of it.
//
// Where upstream searches the whole image again for each backdrop, this goes
// through its tags once, and applies all changes at the end.
func resolveBackdrops(svg string, image *paintBounds) string {
	if !strings.Contains(svg, backdropMarker) {
		return svg
	}
	if image != nil && image.unbounded {
		image = nil
	}
	var edits []backdropEdit
	idCount, resolvedCount, totalUses := 0, 0, 0
	// The elements that are open, from the image, which svg is the content of.
	open := []*backdropElement{{}}

	tags := xmlTagScanner{svg: svg}
	for tags.next() {
		tag := &tags.tag
		if tag.closing {
			if n := len(open); n > 1 {
				open[n-2].cost += open[n-1].cost
				open[n-1].children = nil
				open = open[:n-1]
			}
			continue
		}
		parent := open[len(open)-1]
		region, attributes, end, ok := backdropParseMarker(svg, tag)
		if !ok {
			element := &backdropElement{name: tag.name, attributes: tag.attributes, nameEnd: tag.nameEnd}
			parent.children = append(parent.children, element)
			if !tag.selfClosing {
				open = append(open, element)
			}
			continue
		}

		tags.position = end
		area := backdropParseArea(region)
		if image != nil && !area.overlaps(backdropArea{0, 0, image.width, image.height}) || resolvedCount >= backdropMax {
			edits = append(edits, backdropEdit{start: tag.start, end: end})
			continue
		}
		resolvedCount++

		// Without a group that's a backdrop root, it's the image.
		root := len(open) - 1
		for root > 0 && !backdropIsRoot(open[root].attributes) {
			root--
		}
		// Each backdrop drawn again draws the backdrops it reads again too, so
		// what an element costs to draw is counted, and elements that would take a
		// backdrop over the budget are left out of it.
		cost := 1
		var uses strings.Builder
	behind:
		for i, group := range open[root:] {
			elements := group.children
			if root+i < len(open)-1 {
				// The last one is the next open group.
				elements = elements[:len(elements)-1]
			}
			for _, element := range elements {
				if backdropIsDefinition(element.name) ||
					element.area != nil && !area.overlaps(*element.area) ||
					cost+element.cost > backdropMaxCost {
					continue
				}
				if totalUses >= backdropMaxUses {
					break behind
				}
				cost += element.cost
				totalUses++
				if element.id == "" {
					element.id = xmlRawAttribute(element.attributes, "id")
				}
				if element.id == "" {
					element.id = shapesCat("satori_bd-", idCount)
					idCount++
					if element.area == nil {
						edits = append(edits, backdropEdit{
							start: element.nameEnd,
							end:   element.nameEnd,
							text:  ` id="` + element.id + `"`,
						})
					}
				}
				uses.WriteString(`<use href="#`)
				uses.WriteString(element.id)
				uses.WriteString(`"/>`)
			}
		}
		edit := backdropEdit{start: tag.start, end: end}
		if uses.Len() > 0 {
			element := &backdropElement{name: "g", attributes: attributes, area: &area, cost: cost}
			parent.children = append(parent.children, element)
			parent.cost += cost
			edit.group = &backdropGroup{element, region, attributes, uses.String()}
		}
		edits = append(edits, edit)
	}

	slices.SortStableFunc(edits, func(a, b backdropEdit) int { return a.start - b.start })
	var result strings.Builder
	result.Grow(len(svg))
	position := 0
	for _, edit := range edits {
		result.WriteString(svg[position:edit.start])
		result.WriteString(edit.text)
		if group := edit.group; group != nil {
			result.WriteString("<g")
			// Its own `id` would be in the attributes.
			if id := group.element.id; id != "" && xmlRawAttribute(group.attributes, "id") == "" {
				result.WriteString(` id="` + id + `"`)
			}
			result.WriteString(` ` + backdropRegion + `="` + group.region + `"`)
			result.WriteString(group.attributes)
			result.WriteString(">")
			result.WriteString(group.uses)
			result.WriteString("</g>")
		}
		position = edit.end
	}
	result.WriteString(svg[position:])
	return result.String()
}

// backdropParseMarker returns the raw region and other attributes of a
// placeholder, and where it ends.
func backdropParseMarker(svg string, tag *xmlTag) (region, attributes string, end int, ok bool) {
	if tag.name != "g" {
		return "", "", 0, false
	}
	rest, ok := strings.CutPrefix(tag.attributes, " "+backdropMarker+`="`)
	if !ok {
		return "", "", 0, false
	}
	region, attributes, _ = strings.Cut(rest, `"`)
	end = tag.end
	if !tag.selfClosing {
		if !strings.HasPrefix(svg[end:], "</g>") {
			return "", "", 0, false
		}
		end += len("</g>")
	}
	return region, attributes, end, true
}

func backdropParseArea(region string) backdropArea {
	area := backdropArea{}
	values := strings.SplitN(region, " ", len(area)+1)
	for i := range area {
		area[i] = toNumber(nil)
		if i < len(values) {
			area[i] = toNumber(values[i])
		}
	}
	return area
}

func backdropIsRoot(attributes string) bool {
	return xmlHasRawAttribute(attributes, "filter") ||
		xmlHasRawAttribute(attributes, "opacity") ||
		strings.HasPrefix(xmlRawAttribute(attributes, "mask"), "url(#satori_mi-") ||
		strings.Contains(xmlRawAttribute(attributes, "style"), "mix-blend-mode") ||
		strings.Contains(xmlRawAttribute(attributes, "style"), "isolation:isolate")
}

// xmlTag is a start or end tag. Its attributes are raw, with the whitespace
// before them.
type xmlTag struct {
	start, nameEnd, end  int
	name, attributes     string
	closing, selfClosing bool
}

// xmlTagScanner finds the tags of an SVG, like this pattern, in linear time:
//
//	<(\/?)([a-zA-Z][\w:-]*)((?:[^>"']|"[^"]*"|'[^']*')*?)(\/?)>
//
// Data URIs in attributes, which can have megabytes and any character but the
// quote, are skipped as a whole.
type xmlTagScanner struct {
	svg      string
	position int
	tag      xmlTag
	// wasted counts the bytes that were scanned for tags without an end.
	wasted int
}

func (s *xmlTagScanner) next() bool {
	for {
		i := strings.IndexByte(s.svg[s.position:], '<')
		if i == -1 || s.wasted > 8*len(s.svg)+1<<16 {
			s.position = len(s.svg)
			return false
		}
		start := s.position + i
		s.tag = xmlTag{start: start}
		i = start + 1
		if i < len(s.svg) && s.svg[i] == '/' {
			s.tag.closing = true
			i++
		}
		n := xmlTagNameLength(s.svg[i:], false)
		if n == 0 {
			s.position = start + 1
			continue
		}
		s.tag.name = s.svg[i : i+n]
		s.tag.nameEnd = i + n
		end := xmlTagEnd(s.svg, i+n)
		if end == -1 {
			// It may be closed inside of what looks like a quoted value here.
			s.wasted += len(s.svg) - start
			s.position = start + 1
			continue
		}
		s.tag.end = end + 1
		s.position = s.tag.end
		s.tag.attributes = s.svg[i+n : end]
		if attributes, ok := strings.CutSuffix(s.tag.attributes, "/"); ok {
			s.tag.attributes = attributes
			s.tag.selfClosing = true
		}
		return true
	}
}

// xmlTagEnd returns the index of the first `>` that isn't quoted, or -1.
func xmlTagEnd(svg string, i int) int {
	for ; i < len(svg); i++ {
		switch c := svg[i]; c {
		case '>':
			return i
		case '"', '\'':
			n := strings.IndexByte(svg[i+1:], c)
			if n == -1 {
				return -1
			}
			i += n + 1
		}
	}
	return -1
}

// xmlTagNameLength returns the length of the tag name at the start of s:
// [a-zA-Z][\w:-]*, also with dots if they're allowed.
func xmlTagNameLength(s string, dots bool) int {
	i := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c|0x20 >= 'a' && c|0x20 <= 'z' {
			continue
		}
		if i > 0 && (c >= '0' && c <= '9' || c == '_' || c == ':' || c == '-' || dots && c == '.') {
			continue
		}
		break
	}
	return i
}

// xmlFindRawAttribute returns the raw value of an attribute of a tag. Unlike a
// search for ` name="`, it doesn't find names in the values of others, e.g. in
// data URIs.
func xmlFindRawAttribute(attributes, name string) (value string, ok bool) {
	for i := 0; i < len(attributes); {
		start := i
		for i < len(attributes) && attributes[i] != '"' && attributes[i] != '\'' {
			i++
		}
		if i == len(attributes) {
			break
		}
		n := strings.IndexByte(attributes[i+1:], attributes[i])
		if n == -1 {
			break
		}
		if attributes[i] == '"' {
			before, found := strings.CutSuffix(attributes[start:i], name+"=")
			if found && before != "" && isJSSpace(before[len(before)-1]) {
				return attributes[i+1 : i+1+n], true
			}
		}
		i += n + 2
	}
	return "", false
}

func xmlRawAttribute(attributes, name string) string {
	value, _ := xmlFindRawAttribute(attributes, name)
	return value
}

func xmlHasRawAttribute(attributes, name string) bool {
	_, ok := xmlFindRawAttribute(attributes, name)
	return ok
}
