// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/svg-text.ts.

package engine

import (
	"math"
	"strings"
)

// Draws the <text> elements of inline SVGs as the paths of their glyphs, with the
// fonts of Satori, because SVG renderers may not have them.

// svgTextStyle has the inherited properties of SVG text.
type svgTextStyle struct {
	fontFamily                   []string
	fontSize, fontWeight         float64
	fontStyle                    string
	letterSpacing                float64
	textAnchor, dominantBaseline string
	// fill is for synthetic bold glyphs which are stroked with it.
	fill string
}

type svgTextContext struct {
	font   *fontLoader
	locale string
	style  svgTextStyle
}

// svgTextProperties are the properties of svgTextStyle as attributes and in styles.
var svgTextProperties = map[string]string{
	"fontFamily":        "fontFamily",
	"font-family":       "fontFamily",
	"fontSize":          "fontSize",
	"font-size":         "fontSize",
	"fontWeight":        "fontWeight",
	"font-weight":       "fontWeight",
	"fontStyle":         "fontStyle",
	"font-style":        "fontStyle",
	"letterSpacing":     "letterSpacing",
	"letter-spacing":    "letterSpacing",
	"textAnchor":        "textAnchor",
	"text-anchor":       "textAnchor",
	"dominantBaseline":  "dominantBaseline",
	"dominant-baseline": "dominantBaseline",
	"fill":              "fill",
}

// isSVGTextProperty is whether an attribute is only about text, so it isn't kept on
// paths.
func isSVGTextProperty(name string) bool {
	switch name {
	case "x", "y", "dx", "dy", "rotate":
		// They position text.
		return true
	case "fill":
		return false
	}
	return svgTextProperties[name] != ""
}

func svgParseFontFamily(value string) []string {
	var families []string
	for name := range strings.SplitSeq(value, ",") {
		name = jsTrim(name)
		if name != "" && (name[0] == '"' || name[0] == '\'') {
			name = name[1:]
		}
		if n := len(name); n > 0 && (name[n-1] == '"' || name[n-1] == '\'') {
			name = name[:n-1]
		}
		if name != "" {
			families = append(families, strings.ToLower(name))
		}
	}
	return families
}

// parseFontWeight parses a font weight. inherited defaults to 400.
func parseFontWeight(value any, inherited float64) float64 {
	if n, ok := value.(float64); ok {
		return n
	}
	weight := strings.ToLower(jsTrim(str(value)))
	// https://drafts.csswg.org/css-fonts/#relative-weights
	switch weight {
	case "normal":
		return 400
	case "bold":
		return 700
	case "bolder":
		return ternary(inherited < 350, 400.0, ternary(inherited < 550, 700.0, 900))
	case "lighter":
		return ternary(inherited < 550, 100.0, ternary(inherited < 750, 400.0, 700))
	}
	if number := toNumber(weight); number >= 1 && number <= 1000 {
		return number
	}
	return inherited
}

// getSVGTextStyle returns the text style of an element, from its attributes and then
// its style, which takes precedence like in browsers. resolve resolves `var()` in
// values.
func getSVGTextStyle(props, style *Obj, inherited *svgTextStyle, resolve func(value any) any) *svgTextStyle {
	result := *inherited
	for _, source := range [...]*Obj{props, style} {
		if source == nil {
			continue
		}
		for _, entry := range source.entries {
			name := svgTextProperties[entry.key]
			if name == "" {
				continue
			}
			value := resolve(entry.val)
			if isNullish(value) || value == any("") {
				continue
			}
			text := jsTrim(str(value))
			if text == "inherit" {
				continue
			}
			switch name {
			case "fontFamily":
				if families := svgParseFontFamily(str(value)); len(families) > 0 {
					result.fontFamily = families
				}
			case "fontSize":
				if size := lengthToNumber(value, inherited.fontSize, inherited.fontSize, obj(), true); size != nil && *size >= 0 {
					result.fontSize = *size
				}
			case "fontWeight":
				result.fontWeight = parseFontWeight(value, inherited.fontWeight)
			case "fontStyle":
				lower := strings.ToLower(text)
				result.fontStyle = "normal"
				if strings.HasPrefix(lower, "italic") || strings.HasPrefix(lower, "oblique") {
					result.fontStyle = "italic"
				}
			case "letterSpacing":
				if text == "normal" {
					result.letterSpacing = 0
				} else if spacing := lengthToNumber(value, result.fontSize, result.fontSize, obj(), false); spacing != nil {
					result.letterSpacing = *spacing
				}
			case "textAnchor":
				result.textAnchor = text
			case "dominantBaseline":
				result.dominantBaseline = text
			case "fill":
				result.fill = text
			}
		}
	}
	return &result
}

// svgFirstLength is the first number of a list of lengths, like `x="10 20"`.
func svgFirstLength(value any, fontSize float64) *float64 {
	if isNullish(value) {
		return nil
	}
	first := jsTrim(str(value))
	if end := strings.IndexFunc(first, func(r rune) bool { return r == ',' || treeIsSpace(r) }); end >= 0 {
		first = first[:end]
	}
	if first == "" {
		return nil
	}
	return lengthToNumber(first, fontSize, fontSize, obj(), false)
}

// svgBaselineOffset is the offset of the alphabetic baseline from the position of
// text, for its `dominant-baseline`.
func svgBaselineOffset(baseline string, engine svgTextEngine) float64 {
	switch baseline {
	case "middle":
		return engine.xHeight() / 2
	case "central":
		return (engine.ascent("") - engine.descent("")) / 2
	case "hanging":
		return float64(engine.ascent("") * 0.8)
	case "text-before-edge", "text-top":
		return engine.ascent("")
	case "text-after-edge", "text-bottom", "ideographic":
		return -engine.descent("")
	case "mathematical":
		return engine.ascent("") / 2
	}
	return 0
}

type svgTextPiece struct {
	text        string
	style       *svgTextStyle
	x, y, width float64
	chunk       int
}

// svgCollapse collapses white space like `xml:space="default"`: newlines are
// removed, tabs become spaces and consecutive spaces are collapsed.
func svgCollapse(text string) string {
	b := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		switch c := text[i]; c {
		case '\r', '\n':
		case ' ', '\t':
			if n := len(b); n == 0 || b[n-1] != ' ' {
				b = append(b, ' ')
			}
		default:
			b = append(b, c)
		}
	}
	return string(b)
}

// renderText converts a <text> element to a group of paths, with the attributes of
// the element that aren't about text. wrap serializes a group with the remaining
// attributes of an element (<text> or <tspan>) around content.
func (z *svgSerializer) renderText(
	node *Element,
	inherited *svgTextStyle,
	getStyle func(element *Element, inherited *svgTextStyle) *svgTextStyle,
	wrap func(element *Element, content string) string,
) string {
	var pieces []*svgTextPiece
	// The piece of each text child in order, or nil without any text.
	var slots []*svgTextPiece
	var anchors []string
	penX, penY := 0.0, 0.0

	measure := func(piece *svgTextPiece) {
		piece.width = z.getEngine(piece.style).measure(piece.text, measureStyle{
			fontSize: piece.style.fontSize, letterSpacing: piece.style.letterSpacing,
		})
	}

	// The first pass lays out the pieces of text, the second one draws them.
	var layoutElement func(element *Element, inherited *svgTextStyle, depth int)
	layoutElement = func(element *Element, inherited *svgTextStyle, depth int) {
		treeCheckDepth(depth)
		z.env.tick()
		props := element.Props
		style := getStyle(element, inherited)
		position := func(name string) *float64 { return svgFirstLength(props.Get(name), style.fontSize) }
		x, y, dx, dy := position("x"), position("y"), position("dx"), position("dy")
		if x != nil || len(anchors) == 0 {
			// An absolute position starts a new chunk, which is anchored as a whole.
			anchors = append(anchors, style.textAnchor)
			if x != nil {
				penX = *x
			}
		}
		if y != nil {
			penY = *y
		}
		if dx != nil {
			penX += *dx
		}
		if dy != nil {
			penY += *dy
		}

		for _, child := range normalizeChildren(props.Get("children")) {
			switch child := child.(type) {
			case string:
				text := svgCollapse(child)
				// Spaces at the start of the text, and after other spaces, are
				// removed.
				if n := len(pieces); n == 0 || strings.HasSuffix(pieces[n-1].text, " ") {
					text = strings.TrimPrefix(text, " ")
				}
				if text == "" {
					slots = append(slots, nil)
					continue
				}
				piece := &svgTextPiece{text: text, style: style, x: penX, y: penY, chunk: len(anchors) - 1}
				slots = append(slots, piece)
				measure(piece)
				pieces = append(pieces, piece)
				penX += piece.width
			case *Element:
				if child != nil && child.Type == "tspan" {
					layoutElement(child, style, depth+1)
				}
			}
		}
	}
	layoutElement(node, inherited, 0)

	// And so are spaces at the end.
	if n := len(pieces); n > 0 && strings.HasSuffix(pieces[n-1].text, " ") {
		last := pieces[n-1]
		last.text = strings.TrimSuffix(last.text, " ")
		measure(last)
	}

	// The shift of each chunk for its `text-anchor`.
	type extent struct{ start, end float64 }
	extents := make([]extent, len(anchors))
	for i := range extents {
		extents[i] = extent{math.Inf(1), math.Inf(-1)}
	}
	for _, piece := range pieces {
		e := &extents[piece.chunk]
		e.start = math.Min(e.start, piece.x)
		e.end = math.Max(e.end, piece.x+piece.width)
	}
	shifts := make([]float64, len(anchors))
	for i, anchor := range anchors {
		e := extents[i]
		switch {
		case math.IsInf(e.start, 1):
			// It has no text.
		case anchor == "middle":
			shifts[i] = -(e.end - e.start) / 2
		case anchor == "end":
			shifts[i] = -(e.end - e.start)
		}
	}

	slot := 0
	var drawElement func(element *Element) string
	drawElement = func(element *Element) string {
		var content strings.Builder
		for _, child := range normalizeChildren(element.Props.Get("children")) {
			switch child := child.(type) {
			case string:
				if piece := slots[slot]; piece != nil {
					content.WriteString(z.drawPiece(piece, shifts[piece.chunk]))
				}
				slot++
			case *Element:
				if child != nil && child.Type == "tspan" {
					content.WriteString(drawElement(child))
				}
			}
		}
		return wrap(element, content.String())
	}
	return drawElement(node)
}

func (z *svgSerializer) drawPiece(piece *svgTextPiece, shift float64) string {
	style := piece.style
	if piece.text == "" || !truthy(style.fontSize) {
		return ""
	}
	engine := z.getEngine(style)
	paths := engine.getSVG(piece.text, glyphStyle{
		measureStyle: measureStyle{fontSize: style.fontSize, letterSpacing: style.letterSpacing},
		left:         piece.x + shift,
		top:          piece.y + svgBaselineOffset(style.dominantBaseline, engine),
	}, nil)
	result := ""
	if paths.path != "" {
		result = `<path d="` + escapeXML(paths.path) + `"/>`
	}
	if paths.boldPath != "" {
		// Synthetic bold glyphs are stroked with their fill.
		fill, _ := safeSVGAttribute(z.cssEnv(), "path", "stroke", style.fill, 0)
		result += `<path d="` + escapeXML(paths.boldPath) + `" stroke="` + escapeXML(fill) +
			`" stroke-width="` + numStr(getSyntheticBoldWidth(style.fontSize)) + `"/>`
	}
	return result
}
