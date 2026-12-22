// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/rect.ts.

package engine

import (
	"strconv"
	"strings"
)

var rectPositionKeywords = map[string]string{
	"left":   "0%",
	"center": "50%",
	"right":  "100%",
	"top":    "0%",
	"bottom": "100%",
}

// rectObjectPosition parses an object-position value into offsets in pixels. It
// supports keywords (left, center, right, top, bottom), percentages, and
// lengths, similar to background-position parsing.
func rectObjectPosition(position string, containerWidth, containerHeight float64) (float64, float64) {
	parts := paintFields(strings.ToLower(position))
	keywordToPercent := func(keyword string) string {
		if percent := rectPositionKeywords[keyword]; percent != "" {
			return percent
		}
		return keyword
	}

	xValue, yValue := "50%", "50%"
	first := parts[0]
	isYKeyword := first == "top" || first == "bottom"
	if isYKeyword {
		yValue = keywordToPercent(first)
	} else {
		xValue = keywordToPercent(first)
	}
	if len(parts) > 1 {
		second := parts[1]
		if !isYKeyword {
			// Normal order: x then y
			yValue = keywordToPercent(second)
		} else if second == "left" || second == "right" || second == "center" {
			xValue = keywordToPercent(second)
		}
	}

	// Convert to absolute pixels
	parseLength := func(value string, containerSize float64) (result float64) {
		if strings.HasSuffix(value, "%") {
			return (containerSize * parseFloat(value)) / 100
		}
		_ = tryCatch(func() {
			number, unit := parseCSSDimension(value)
			switch unit {
			case "", "em", "ex", "ch", "rem", "vh", "vw", "vmin", "vmax", "px", "mm", "cm", "in", "pt", "pc", "mozmm":
				result = number
			}
		})
		return result
	}
	return parseLength(xValue, containerWidth), parseLength(yValue, containerHeight)
}

type rectArgs struct {
	id                       string
	left, top, width, height float64
	isInheritingTransform    bool
	src                      string // "" = undefined
	// svgAspectRatio is the `preserveAspectRatio` of an inline SVG, which fits
	// its viewBox in its box.
	svgAspectRatio string
	debug          bool
	// opacity is of everything drawn here, 1 by default. Elements with children
	// are drawn as a group with their opacity instead.
	opacity float64
	// drawn is set to whether shapes are drawn, not just definitions.
	drawn *drawnFlags
}
type drawnFlags struct{ shapes bool }

// rect is the default export of builder/rect.ts: it draws the box of an element.
func rect(env *renderEnv, a rectArgs, style, inheritableStyle *Obj) string {
	if style.Str("display") == "none" {
		return ""
	}

	id := a.id
	left, top, width, height := a.left, a.top, a.width, a.height
	b := box{left, top, width, height}
	isImage := a.src != ""
	list := paintTransform(style)
	hasTransform := list != nil

	matrix := ""
	var defs strings.Builder
	type fillLayer struct{ fill, blendMode string }
	var fills []fillLayer

	if color := style.Get("backgroundColor"); truthy(color) {
		fills = append(fills, fillLayer{fill: str(color)})
	}

	if hasTransform {
		matrix = buildTransform(b, list, a.isInheritingTransform)
	}

	backgrounds, _ := style.Get("backgroundImage").([]*background)
	images := make([]string, len(backgrounds))
	imageDefs := make([]string, len(backgrounds))
	size := 0
	for i, bg := range backgrounds {
		env.tick()
		if bg == nil {
			continue
		}
		images[i], imageDefs[i] = backgroundImage(env, backgroundImageArgs{
			id:       id + "_" + strconv.Itoa(i),
			box:      b,
			origin:   getBoxArea(b, style, bg.origin),
			image:    bg.image,
			size:     bg.size,
			position: bg.position,
			repeat:   bg.repeat,
		}, inheritableStyle)
		size += len(imageDefs[i])
		paintCheckSize(env, size)
	}
	// Background images that come first in the array are rendered last.
	isBlending := false
	for i := len(images) - 1; i >= 0; i-- {
		if images[i] == "" {
			continue
		}
		blendMode := backgrounds[i].blendMode
		if blendMode == "normal" {
			blendMode = ""
		}
		isBlending = isBlending || blendMode != ""
		fills = append(fills, fillLayer{"url(#" + images[i] + ")", blendMode})
		defs.WriteString(imageDefs[i])
	}

	miID, mi := buildMaskImage(env, id, b, style, inheritableStyle)
	defs.WriteString(mi)
	mask := paintURL(miID)
	if mask == nil {
		mask = paintURL(style.Get("_inheritedMaskId"))
	}

	path := borderRadiusPath(b, style, nil, false, nil)
	typ := ternary(path != "", "path", "rect")
	clipPathID := style.Get("_inheritedClipPathId")

	extra := ""
	if a.debug {
		extra = xmlString("rect", obj(
			"x", left,
			"y", top,
			"width", width,
			"height", height,
			"fill", "transparent",
			"stroke", "#ff5757",
			"stroke-width", 1.0,
			"transform", orUndef(matrix),
			"clip-path", paintURL(clipPathID),
		), "")
	}

	backgroundClip := style.Str("backgroundClip")
	inheritedClipPath := paintURL(clipPathID)
	if backgroundClip == "text" {
		textID := style.Get("_backgroundClipTextId")
		if isNullish(textID) {
			textID = id
		}
		inheritedClipPath = "url(#satori_bct-" + str(textID) + ")"
	}
	// The element's own `clip-path` is clipped by the ones of its ancestors.
	currentClipPath := inheritedClipPath
	if v := style.Get("clipPath"); backgroundClip != "text" && truthy(v) && v != any("none") {
		currentClipPath = genClipPath(id)
	}

	// The element's own clip path is only clipped by the ones of its ancestors,
	// and must not reference itself.
	clip := overflow(overflowArgs{
		id:              id,
		box:             b,
		path:            path,
		matrix:          matrix,
		currentClipPath: inheritedClipPath,
		src:             a.src,
	}, style, inheritableStyle)

	filters, _ := style.Get("_backdropFilters").([]*cssFilter)
	currentClipPathString, _ := currentClipPath.(string)
	maskString, _ := mask.(string)
	backdropDefinitions, backdropShape := backdropFilter(backdropFilterArgs{
		id:              id,
		left:            left,
		top:             top,
		width:           width,
		height:          height,
		path:            path,
		typ:             typ,
		matrix:          matrix,
		currentClipPath: currentClipPathString,
		mask:            maskString,
		filters:         filters,
	})
	defs.WriteString(backdropDefinitions)

	hasBorder := borderHasWidth(style)
	hasLongShadow := truthy(style.Get("_boxLongShadow"))

	// When the element is a single plain shape (one background fill, no border,
	// box shadow, backdrop filter, mask or CSS filter), `opacity` is visually
	// equivalent to `fill-opacity` since there is nothing to composite as an
	// isolated group. Using `fill-opacity` avoids emitting a `<g opacity>`
	// wrapper, which forces rasterizers such as librsvg and resvg to allocate
	// and composite a temporary surface.
	useFillOpacity := a.opacity != 1 &&
		!isImage &&
		len(fills) == 1 &&
		backdropShape == "" &&
		mask == nil &&
		!truthy(style.Get("boxShadow")) &&
		!hasLongShadow &&
		!hasBorder

	// Each background generates a new rectangle.
	// @TODO: Not sure if this is the best way to do it, maybe <pattern> with
	// multiple <image>s is better.
	var shapes strings.Builder
	for _, f := range fills {
		attrs := obj(
			"x", left,
			"y", top,
			"width", width,
			"height", height,
			"fill", f.fill,
		)
		if useFillOpacity {
			attrs.Set("fill-opacity", a.opacity)
		}
		attrs.Set("d", orUndef(path))
		attrs.Set("transform", orUndef(matrix))
		if !hasTransform {
			attrs.Set("clip-path", currentClipPath)
			attrs.Set("mask", mask)
		}
		if f.blendMode != "" {
			attrs.Set("style", "mix-blend-mode:"+f.blendMode)
		}
		shapes.WriteString(xmlString(typ, attrs, ""))
	}
	shape := shapes.String()
	// Background layers only blend with the ones of the element.
	if isBlending {
		shape = xmlString("g", obj("style", "isolation:isolate"), shape)
	}

	// `background-clip: padding-box | content-box` masks the backgrounds with
	// the inner edge of the border, or of the padding.
	if shape != "" && (backgroundClip == "padding-box" || backgroundClip == "content-box") {
		borderOnly := backgroundClip == "padding-box"
		hasInset := hasBorder
		for _, side := range paintSides {
			hasInset = hasInset || !borderOnly && truthy(style.Get("padding"+side))
		}
		if hasInset {
			maskID := "satori_bgc-" + id
			// The shapes are transformed by themselves, so the mask needs the
			// transform too.
			maskStyle := style.Clone()
			maskStyle.Set("overflow", "hidden")
			maskStyle.Set("_inheritedMaskId", nil)
			defs.WriteString(contentMask(contentMaskArgs{
				id:         maskID,
				box:        b,
				matrix:     matrix,
				borderOnly: borderOnly,
			}, maskStyle))
			shape = xmlString("g", obj("mask", "url(#"+maskID+")"), shape)
		}
	}

	borderClipDefs, borderClipID := getBorderClipPath(id, clipPathID, path, typ, b, style)

	// border radius for images with transform property
	imageBorderRadius := ""

	// If it's an image (<img>) tag, we add an extra layer of the image itself.
	if isImage {
		imageClip, imageMask := any("url(#"+genClipPathId(id)+")"), any("url(#satori_om-"+id+")")
		if miID != "" {
			imageMask = paintURL(miID)
		}
		if hasTransform {
			var clipID string
			imageBorderRadius, clipID = getBorderRadiusClipPath(id, path, typ, b)
			imageClip, imageMask = "url(#"+clipID+")", nil
		}
		image, preserveAspectRatio := rectImageBox(b, style, a.svgAspectRatio)

		// An image without an area draws nothing, and renderers like librsvg
		// fail to draw it.
		if image.width > 0 && image.height > 0 {
			shape += xmlString("image", obj(
				"x", image.left,
				"y", image.top,
				"width", image.width,
				"height", image.height,
				"href", a.src,
				"preserveAspectRatio", preserveAspectRatio,
				"transform", orUndef(matrix),
				"clip-path", imageClip,
				"mask", imageMask,
			), "")
		}
	}

	if borderClipID != "" {
		defs.WriteString(borderClipDefs)
		shape += border(borderArgs{
			id:  id,
			box: b,
			props: obj(
				"transform", orUndef(matrix),
				// When using `background-clip: text`, we need to draw the extra border because
				// it shouldn't be clipped by the clip path, so we are not using currentClipPath here.
				"clip-path", "url(#"+borderClipID+")",
			),
		}, style)
	}

	// box-shadow.
	outerShadow, innerShadow := "", ""
	if truthy(style.Get("boxShadow")) {
		outerShadow, innerShadow = boxShadowLayers(env, id, width, height, xmlString(typ, obj(
			"x", left,
			"y", top,
			"width", width,
			"height", height,
			"fill", "#fff",
			"stroke", "#fff",
			"stroke-width", 0.0,
			"d", orUndef(path),
			"transform", orUndef(matrix),
			"clip-path", currentClipPath,
			"mask", mask,
		), ""), style)
	}

	// `--satori-long-shadow` cast by the box, where the element sets it.
	longShadow := ""
	if hasLongShadow && (shape != "" || hasBorder) {
		outline := path
		if outline == "" {
			outline = "M" + numStr(left) + " " + numStr(top) + "h" + numStr(width) + "v" + numStr(height) + "h" + numStr(-width) + "Z"
		}
		shadows := buildLongShadows(
			outline,
			parseLongShadow(str(style.Get("_boxLongShadow")), paintFontSize(style), style, style.Str("color")),
			id+"-box",
		)
		if shadows != "" {
			if matrix != "" {
				shadows = xmlString("g", obj("transform", matrix), shadows)
			}
			longShadow = xmlString("g", obj("clip-path", currentClipPath, "mask", mask), shadows)
		}
	}

	content := longShadow + backdropShape + shape
	if hasTransform && (currentClipPath != nil || mask != nil) {
		content = xmlString("g", obj("clip-path", currentClipPath, "mask", mask), content)
	}

	// Shadows and content are drawn as a group with the opacity, so e.g. a
	// shadow under the element doesn't show through it.
	// A hidden element isn't drawn, but its descendants still use the
	// definitions, e.g. of its `overflow` clip.
	drawn := ""
	if style.Str("visibility") != "hidden" {
		drawn = outerShadow + content + innerShadow
	}
	if a.drawn != nil {
		a.drawn.shapes = drawn != ""
	}
	if a.opacity != 1 && !useFillOpacity {
		drawn = xmlString("g", obj("opacity", a.opacity), drawn)
	}

	result := ""
	if defs.Len() > 0 {
		result = xmlString("defs", obj(), defs.String())
	}
	return result + imageBorderRadius + clip + drawn + extra
}

// rectImageBox is where the image of an <img> or <svg> with a box is drawn, and
// its `preserveAspectRatio`.
func rectImageBox(b box, style *Obj, svgAspectRatio string) (box, string) {
	// We need to subtract the border and padding sizes from the image size.
	var offsets [4]float64
	for i, side := range paintSides {
		offsets[i] = paintNum(style, "border"+side+"Width") + paintNum(style, "padding"+side)
	}
	innerWidth := b.width - offsets[3] - offsets[1]
	innerHeight := b.height - offsets[0] - offsets[2]
	image := box{b.left + offsets[3], b.top + offsets[0], innerWidth, innerHeight}
	if svgAspectRatio != "" {
		// Like in browsers, `object-fit` doesn't apply to inline SVGs, which
		// fit their viewBox in their box themselves.
		return image, svgAspectRatio
	}

	// Get natural image dimensions if available
	natural := func(key string, fallback float64) float64 {
		if n := paintNum(style, key); n != 0 {
			return n
		}
		return fallback
	}
	naturalWidth := natural("__naturalWidth", innerWidth)
	naturalHeight := natural("__naturalHeight", innerHeight)

	// Calculate objectFit behavior
	scaleX := innerWidth / naturalWidth
	scaleY := innerHeight / naturalHeight
	var scale float64
	switch style.Str("objectFit") {
	case "contain":
		// Scale to fit within container while preserving aspect ratio
		scale = min(scaleX, scaleY)
	case "cover":
		// Scale to cover the container while preserving aspect ratio
		scale = max(scaleX, scaleY)
	case "scale-down":
		// Like 'contain', but don't scale up
		scale = min(scaleX, scaleY)
		if naturalWidth != 0 && naturalHeight != 0 && scale >= 1 {
			scale = 1
		}
	default:
		// Stretch to fill (ignore aspect ratio)
		return image, "none"
	}

	// Apply object-position to position the image within the container
	position := "center"
	if v := style.Get("objectPosition"); truthy(v) {
		position = str(v)
	}
	x, y := rectObjectPosition(position, innerWidth, innerHeight)
	image.width = naturalWidth * scale
	image.height = naturalHeight * scale
	image.left += x
	image.left -= (image.width * x) / innerWidth
	image.top += y
	image.top -= (image.height * y) / innerHeight
	return image, "none"
}
