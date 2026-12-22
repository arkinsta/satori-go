// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/outline.ts.

package engine

var outlineCorners = [4]string{
	"borderTopLeftRadius",
	"borderTopRightRadius",
	"borderBottomRightRadius",
	"borderBottomLeftRadius",
}

// outline draws the outline of a box: a border outside of its border edge,
// moved out by `outline-offset`. Rounded corners of the box are rounded by the
// same distance, and square ones stay square.
// https://drafts.csswg.org/css-ui-4/#outline-props
func outline(id string, b box, isInheritingTransform bool, style *Obj) string {
	lineStyle := style.Get("outlineStyle")
	lineWidth, ok := style.Num("outlineWidth")
	if !ok {
		lineWidth = 3
	}
	if !truthy(lineStyle) || lineStyle == any("none") || lineWidth <= 0 {
		return ""
	}

	offset, _ := style.Num("outlineOffset")
	spread := offset + lineWidth
	outer := box{
		left:   b.left - spread,
		top:    b.top - spread,
		width:  b.width + float64(spread*2),
		height: b.height + float64(spread*2),
	}
	if outer.width <= 0 || outer.height <= 0 {
		return ""
	}

	// `auto` is drawn like `solid`.
	if lineStyle == any("auto") {
		lineStyle = "solid"
	}
	color := style.Get("outlineColor")
	if isNullish(color) {
		color = style.Get("color")
	}
	outlineStyle := obj()
	for _, d := range borderDirections {
		outlineStyle.Set(d+"Width", lineWidth)
		outlineStyle.Set(d+"Style", lineStyle)
		outlineStyle.Set(d+"Color", color)
	}
	if radii := resolveBorderRadii(b.width, b.height, style, false); radii != nil {
		for i, r := range radii {
			if r[0] > 0 && r[1] > 0 {
				outlineStyle.Set(outlineCorners[i], numStr(max(0, r[0]+spread))+"px "+numStr(max(0, r[1]+spread))+"px")
			} else {
				outlineStyle.Set(outlineCorners[i], 0.0)
			}
		}
	}

	matrix := ""
	if list := paintTransform(style); list != nil {
		matrix = buildTransform(b, list, isInheritingTransform)
	}

	// The outline is clipped by the `overflow` of ancestors, not its own. A
	// transformed outline is clipped as a group, since the clip paths of
	// ancestors aren't transformed.
	clipURL := paintURL(style.Get("_inheritedClipPathId"))
	maskURL := paintURL(style.Get("_inheritedMaskId"))
	groupClipURL := clipURL
	if matrix != "" {
		clipURL = nil
	} else {
		groupClipURL = nil
	}
	clipID := "satori_oc-" + id
	lines := border(borderArgs{
		id:  id + "-outline",
		box: outer,
		props: obj(
			"transform", orUndef(matrix),
			"clip-path", "url(#"+clipID+")",
		),
	}, outlineStyle)
	if lines == "" {
		return ""
	}
	if maskURL != nil || groupClipURL != nil {
		lines = xmlString("g", obj("clip-path", groupClipURL, "mask", maskURL), lines)
	}
	edge := borderRadiusPath(outer, outlineStyle, nil, false, nil)
	if edge == "" {
		edge = paintRectPath(outer.left, outer.top, outer.width, outer.height)
	}
	return xmlString("defs", obj(), xmlString("clipPath", obj("id", clipID, "clip-path", clipURL),
		xmlString("path", obj("d", edge), ""))) + lines
}
