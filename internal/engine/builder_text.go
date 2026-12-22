// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/text.ts.

package engine

import (
	"math"
	"slices"
)

// buildTransformedContainer is container() of builder/text.ts; "" = no matrix.
func buildTransformedContainer(b box, isInheritingTransform bool, style *Obj) string {
	transforms, ok := style.Get("transform").(*transformList)
	if !ok || transforms == nil {
		return ""
	}
	return buildTransform(b, transforms, isInheritingTransform)
}

// getTextFillColor returns the color glyphs are filled with.
func getTextFillColor(style *Obj) any {
	if color := style.Get("WebkitTextFillColor"); !isNullish(color) {
		return color
	}
	return style.Get("color")
}

func textURL(id string) any {
	if id == "" {
		return nil
	}
	return "url(#" + id + ")"
}

// buildGlyphPaths returns the path elements of glyphs, with attributes such as
// the fill and the text stroke. Synthetic bold glyphs are emboldened by a stroke
// of boldWidth with the fill color, like the fake bold of browsers, and their
// text stroke is around the emboldened glyphs. id makes the ids of masks unique.
func buildGlyphPaths(path, boldPath string, attributes *Obj, boldWidth float64, id string) string {
	result := ""
	if jsTrim(path) != "" {
		a := attributes.Clone()
		a.Set("d", path)
		result = xmlString("path", a, "")
	}
	if jsTrim(boldPath) == "" {
		return result
	}

	stroke := attributes.Get("stroke")
	strokeLinejoin := attributes.Get("stroke-linejoin")
	fillAttributes := attributes.Clone()
	for _, key := range []string{"stroke", "stroke-width", "stroke-linejoin", "paint-order"} {
		fillAttributes.Delete(key)
	}
	fillTransform := fillAttributes.Get("transform")
	fillAttributes.Assign(obj(
		"d", boldPath,
		"stroke", fillAttributes.Get("fill"),
		"stroke-width", boldWidth,
	))
	fill := xmlString("path", fillAttributes, "")
	if !truthy(stroke) {
		return result + fill
	}

	// The text stroke is centered on the edge of the emboldened glyphs, which
	// is half of boldWidth outside the glyphs. It's drawn as wide as both, and
	// masked to outside the glyphs moved out by half of their difference.
	width := parseFloat(str(attributes.Get("stroke-width")))
	if width != width {
		width = 0
	}
	maskId := "satori_sb-" + id
	region := obj("x", -1e5, "y", -1e5, "width", 2e5, "height", 2e5)
	mask := xmlString(
		"mask",
		obj("id", maskId, "maskUnits", "userSpaceOnUse").Assign(region),
		xmlString("rect", region.Clone().Assign(obj("fill", "#fff")), "")+
			xmlString("path", obj(
				"d", boldPath,
				"fill", "#000",
				"stroke", ternary(width > boldWidth, "#fff", "#000"),
				"stroke-width", math.Abs(width-boldWidth),
				"stroke-linejoin", strokeLinejoin,
			), ""),
	)
	ring := xmlString("path", obj(
		"d", boldPath,
		"fill", "none",
		"stroke", stroke,
		"stroke-width", width+boldWidth,
		"stroke-linejoin", strokeLinejoin,
		"transform", fillTransform,
		"mask", textURL(maskId),
	), "")
	// Parts that aren't listed in `paint-order` are painted after the listed
	// ones, in the default order.
	var order []string
	if paintOrder := attributes.Get("paint-order"); !isNullish(paintOrder) {
		order = processorFields(str(paintOrder))
	}
	for _, part := range []string{"fill", "stroke"} {
		if !slices.Contains(order, part) {
			order = append(order, part)
		}
	}
	if slices.Index(order, "stroke") < slices.Index(order, "fill") {
		return result + mask + ring + fill
	}
	return result + mask + fill + ring
}

// getTextStrokeAttributes returns the attributes for `-webkit-text-stroke` and
// `paint-order`.
func getTextStrokeAttributes(style *Obj) *Obj {
	width := style.Get("WebkitTextStrokeWidth")
	if !truthy(width) {
		return obj()
	}
	stroke := style.Get("WebkitTextStrokeColor")
	if isNullish(stroke) {
		stroke = style.Get("color")
	}
	// The stroke is painted above the fill by default.
	var paintOrder any
	if order := style.Get("paintOrder"); truthy(order) && order != "normal" {
		paintOrder = order
	}
	return obj(
		"stroke-width", str(width)+"px",
		"stroke", stroke,
		"stroke-linejoin", "round",
		"paint-order", paintOrder,
	)
}

type textArgs struct {
	content                  string
	filter, id               string
	left, top, width, height float64
	matrix                   string
	image                    string // "" = none
	clipPathId               string // "" = undefined
	debug, shape             bool
}

// textFiltered draws markup with a drop shadow filter, if there's one.
func textFiltered(filter, id, markup string) string {
	if filter == "" {
		return markup
	}
	return filter + xmlString("g", obj("filter", "url(#satori_s-"+id+")"), markup)
}

// buildText is the default export of builder/text.ts: it returns the markup, and
// the shape of the text for `background-clip: text`.
func buildText(a textArgs, style *Obj) (markup, shape string) {
	matrix := orUndef(a.matrix)
	clipPath := textURL(a.clipPathId)

	extra := ""
	if a.debug {
		extra = xmlString("rect", obj(
			"x", a.left,
			"y", a.top-a.height,
			"width", a.width,
			"height", a.height,
			"fill", "transparent",
			"stroke", "#575eff",
			"stroke-width", 1.0,
			"transform", matrix,
			"clip-path", clipPath,
		), "")
	}

	// This grapheme should be rendered as an image.
	if a.image != "" {
		image := xmlString("image", obj(
			"href", a.image,
			"x", a.left,
			"y", a.top,
			"width", a.width,
			"height", a.height,
			"transform", matrix,
			"clip-path", clipPath,
		), "")
		// SVG doesn't support `<image>` as the shape.
		return textFiltered(a.filter, a.id, image) + extra, ""
	}

	// Do not embed the font, use <text> with the raw content instead.
	var letterSpacing any
	if spacing := style.Get("letterSpacing"); truthy(spacing) {
		letterSpacing = spacing
	}
	attributes := obj(
		"x", a.left,
		"y", a.top,
		"width", a.width,
		"height", a.height,
		"font-weight", style.Get("fontWeight"),
		"font-style", style.Get("fontStyle"),
		"font-size", style.Get("fontSize"),
		"font-family", style.Get("fontFamily"),
		"letter-spacing", letterSpacing,
		"transform", matrix,
		"clip-path", clipPath,
	).Assign(getTextStrokeAttributes(style))
	content := escapeXML(a.content)
	if a.shape {
		shape = xmlString("text", attributes, content)
	}
	attributes.Set("fill", getTextFillColor(style))
	return textFiltered(a.filter, a.id, xmlString("text", attributes, content)) + extra, shape
}

// buildTextShadow returns the <defs> with the filter of `text-shadow`, or "".
func buildTextShadow(id string, width, height float64, style *Obj, transparentText bool) string {
	offsets := style.Get("textShadowOffset")
	if !truthy(offsets) {
		return ""
	}
	shadows := shadowStyle{
		shadowColor:  textShadowColors(style.Get("textShadowColor")),
		shadowOffset: textShadowOffsets(offsets),
		shadowRadius: textShadowRadii(style.Get("textShadowRadius")),
	}
	filter := ""
	if shadows.shadowColor != nil && shadows.shadowRadius != nil {
		// There's a color for each shadow. Upstream fails without the others.
		n := min(len(shadows.shadowColor), len(shadows.shadowOffset), len(shadows.shadowRadius))
		shadows.shadowColor = shadows.shadowColor[:n]
		filter = buildDropShadow(id, width, height, shadows, transparentText)
	}
	return xmlString("defs", obj(), filter)
}

func textShadowColors(value any) []string {
	switch value := value.(type) {
	case []string:
		return value
	case []any:
		colors := make([]string, len(value))
		for i, color := range value {
			colors[i] = str(color)
		}
		return colors
	}
	return nil
}

func textShadowRadii(value any) []float64 {
	switch value := value.(type) {
	case []float64:
		return value
	case []any:
		radii := make([]float64, len(value))
		for i, radius := range value {
			radii[i] = toNumber(textShadowNumber(radius))
		}
		return radii
	}
	return nil
}

func textShadowOffsets(value any) []shadowOffset {
	switch value := value.(type) {
	case []shadowOffset:
		return value
	case []any:
		offsets := make([]shadowOffset, len(value))
		for i, item := range value {
			switch item := item.(type) {
			case shadowOffset:
				offsets[i] = item
			case *Obj:
				offsets[i] = shadowOffset{
					width:  toNumber(textShadowNumber(item.Get("width"))),
					height: toNumber(textShadowNumber(item.Get("height"))),
				}
			}
		}
		return offsets
	}
	return nil
}

// textShadowNumber unwraps the results of lengthToNumber().
func textShadowNumber(value any) any {
	if p, ok := value.(*float64); ok {
		if p == nil {
			return nil
		}
		return *p
	}
	return value
}
