// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/background-image.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

// backgroundLength is a length, or 0 for an invalid one.
func backgroundLength(value string, base float64, style *Obj) float64 {
	return paintDeref(lengthToNumber(value, paintFontSize(style), base, style, true), 0)
}

// backgroundSizeValues are the lowercase values of `background-size`, `auto` by
// default.
func backgroundSizeValues(size string) (value, width, height string) {
	if size == "" {
		size = "auto"
	}
	value = strings.ToLower(jsTrim(size))
	fields := paintFields(value)
	if len(fields) > 1 {
		return value, fields[0], fields[1]
	}
	return value, fields[0], "auto"
}

// backgroundSize resolves `background-size` in a positioning area, with the
// intrinsic size of the image if it has one. Gradients don't, so they fill the
// area. Without a size (hasSize), an image with a ratio is sized like `contain`.
// https://www.w3.org/TR/css-backgrounds-3/#the-background-size
func backgroundSize(size string, areaWidth, areaHeight, imageWidth, imageHeight float64, style *Obj, hasSize bool) [2]float64 {
	value, widthValue, heightValue := backgroundSizeValues(size)
	hasRatio := imageWidth > 0 && imageHeight > 0
	isAuto := widthValue == "auto" && heightValue == "auto"
	if !hasSize && hasRatio && isAuto && len(paintFields(value)) <= 2 {
		value = "contain"
	}
	if value == "cover" || value == "contain" {
		if !hasRatio {
			return [2]float64{areaWidth, areaHeight}
		}
		scaleX, scaleY := areaWidth/imageWidth, areaHeight/imageHeight
		scale := min(scaleX, scaleY)
		if value == "cover" {
			scale = max(scaleX, scaleY)
		}
		return [2]float64{float64(imageWidth * scale), float64(imageHeight * scale)}
	}

	switch {
	case isAuto && hasRatio:
		return [2]float64{imageWidth, imageHeight}
	case isAuto:
		return [2]float64{areaWidth, areaHeight}
	}
	width, height := areaWidth, areaHeight
	if widthValue != "auto" {
		width = backgroundLength(widthValue, areaWidth, style)
	}
	if heightValue != "auto" {
		height = backgroundLength(heightValue, areaHeight, style)
	}
	if hasRatio && widthValue == "auto" {
		width = float64((imageWidth / imageHeight) * height)
	}
	if hasRatio && heightValue == "auto" {
		height = float64((imageHeight / imageWidth) * width)
	}
	return [2]float64{width, height}
}

// backgroundPosition resolves `background-position` with 1 to 4 values.
// Percentages are of the space left by the image, so `100%` aligns the edges of
// the image and area.
// https://www.w3.org/TR/css-backgrounds-3/#the-background-position
func backgroundPosition(position string, freeWidth, freeHeight float64, style *Obj) [2]float64 {
	if position == "" {
		position = "0% 0%"
	}
	tokens := paintFields(strings.ToLower(jsTrim(position)))
	isX := func(token string) bool { return token == "left" || token == "right" }
	isY := func(token string) bool { return token == "top" || token == "bottom" }
	isKeyword := func(token string) bool { return isX(token) || isY(token) || token == "center" }

	// The edge each offset is from, and the offset.
	type edgeOffset struct{ edge, offset string }
	x := edgeOffset{"left", "50%"}
	y := edgeOffset{"top", "50%"}
	resolveKeyword := func(token, start string) edgeOffset {
		switch {
		case token == "center":
			return edgeOffset{start, "50%"}
		case isKeyword(token):
			return edgeOffset{token, "0%"}
		}
		return edgeOffset{start, token}
	}

	if len(tokens) <= 2 {
		first, second := tokens[0], "center"
		if len(tokens) == 2 {
			second = tokens[1]
		}
		if isY(first) || isX(second) {
			first, second = second, first
		}
		x = resolveKeyword(first, "left")
		y = resolveKeyword(second, "top")
	} else {
		// Keywords, each followed by an optional offset.
		assignedX, assignedY := false, false
		for i := 0; i < len(tokens); i++ {
			keyword, offset := tokens[i], "0%"
			if i+1 < len(tokens) && !isKeyword(tokens[i+1]) {
				i++
				offset = tokens[i]
			}
			if isX(keyword) || keyword == "center" && !assignedX {
				x = edgeOffset{keyword, offset}
				if keyword == "center" {
					x = edgeOffset{"left", "50%"}
				}
				assignedX = true
			} else {
				y = edgeOffset{keyword, offset}
				if keyword == "center" {
					y = edgeOffset{"top", "50%"}
				}
				assignedY = true
			}
		}
		if !assignedY {
			y = edgeOffset{"top", "50%"}
		}
	}

	resolve := func(v edgeOffset, free float64) float64 {
		value := backgroundLength(v.offset, free, style)
		if v.edge == "right" || v.edge == "bottom" {
			return free - value
		}
		return value
	}
	return [2]float64{resolve(x, freeWidth), resolve(y, freeHeight)}
}

// getBoxArea is the area of a box (`border-box`, `padding-box` or
// `content-box`) of an element, which positions its backgrounds. name is ""
// for the default, the padding box.
func getBoxArea(b box, style *Obj, name string) box {
	inset := func(side string) float64 {
		result := 0.0
		if name != "border-box" {
			n, _ := style.Num("border" + side + "Width")
			result = n
		}
		if name == "content-box" {
			n, _ := style.Num("padding" + side)
			result += n
		}
		return result
	}
	return box{
		left:   b.left + inset("Left"),
		top:    b.top + inset("Top"),
		width:  b.width - inset("Left") - inset("Right"),
		height: b.height - inset("Top") - inset("Bottom"),
	}
}

type backgroundImageArgs struct {
	id  string
	box box
	// origin is the positioning area.
	origin                        box
	image, size, position, repeat string
	asMask                        bool
}

// gradientArgs is what the builders of gradients need.
type gradientArgs struct {
	env           *renderEnv
	id            string
	width, height float64
	// tiles is the distance between repeated images.
	tiles, dimensions, offsets [2]float64
	style                      *Obj
	asMask                     bool
}

// pattern repeats the image of a gradient.
func (a *gradientArgs) pattern(patternID, content string) (string, string) {
	paintCheckSize(a.env, len(content))
	return patternID, xmlString("pattern", obj(
		"id", patternID,
		"x", a.offsets[0]/a.width,
		"y", a.offsets[1]/a.height,
		"width", a.tiles[0]/a.width,
		"height", a.tiles[1]/a.height,
		"patternUnits", "objectBoundingBox",
	), content)
}

var (
	backgroundGradient      = regexp.MustCompile(`^(repeating-)?(linear|radial|conic)-gradient\(`)
	backgroundConicGradient = regexp.MustCompile(`^(repeating-)?conic-gradient\(`)
)

// backgroundImage is the default export of builder/background-image.ts. It
// returns the id of a pattern and its definition, or "" for a layer without an
// image.
func backgroundImage(env *renderEnv, a backgroundImageArgs, inheritableStyle *Obj) (string, string) {
	image := a.image
	// A layer without an image.
	if jsTrim(image) == "none" {
		return "", ""
	}
	left, top, width, height := a.box.left, a.box.top, a.box.width, a.box.height

	// One keyword for both axes, or one for each.
	repeats := paintFields(strings.ToLower(jsTrim(ternary(a.repeat == "", "repeat", a.repeat))))
	repeatX, repeatY := repeats[0], repeats[0]
	switch {
	case repeatX == "repeat-x":
		repeatX, repeatY = "repeat", "no-repeat"
	case repeatX == "repeat-y":
		repeatX, repeatY = "no-repeat", "repeat"
	case len(repeats) > 1:
		repeatY = repeats[1]
	}

	isGradient := backgroundGradient.MatchString(image)
	// `element(#id)`: the element's border box is the image, see
	// element-reference.ts.
	referenceID := getElementReference(image)
	var referenced *LayoutNode
	if referenceID != "" {
		if elements, _ := inheritableStyle.Get("_elements").(*elementReferences); elements != nil {
			referenced = elements.nodes[referenceID]
		}
		if referenced == nil {
			throw("`element(#%s)` needs an element with that id in the image.", referenceID)
		}
	}

	patternID := "satori_bi" + a.id
	if !isGradient && referenced == nil && !strings.HasPrefix(image, "url(") {
		// A color as an image, which Satori supports in `background-image` lists.
		if !isColor(image) {
			throw("Invalid background image: \"%s\"", image)
		}
		return patternID, xmlString("pattern", obj(
			"id", patternID,
			"patternContentUnits", "userSpaceOnUse",
			"patternUnits", "userSpaceOnUse",
			"x", left,
			"y", top,
			"width", width,
			"height", height,
		), xmlString("rect", obj("x", 0.0, "y", 0.0, "width", width, "height", height, "fill", image), ""))
	}

	src := ""
	hasSize := true
	var imageWidth, imageHeight float64
	if referenced != nil {
		// Sized like an image with an intrinsic size.
		imageWidth, imageHeight = referenced.layout.width, referenced.layout.height
	} else if !isGradient {
		url := image[len("url("):]
		if len(url) > 0 {
			url = url[:len(url)-1]
		}
		resolved := resolveImageData(env, url)
		src = resolved.src
		imageWidth, imageHeight = paintDeref(resolved.width, 0), paintDeref(resolved.height, 0)
		hasSize = src == "" || hasIntrinsicSize(src)
	}

	area := a.origin
	dimensions := backgroundSize(a.size, area.width, area.height, imageWidth, imageHeight, inheritableStyle, hasSize)

	// `round` scales images to repeat a whole number of times, keeping the
	// ratio if the other size is `auto`.
	_, widthValue, heightValue := backgroundSizeValues(a.size)
	roundSize := func(imageSize, areaSize float64) float64 {
		return areaSize / max(1, jsRound(areaSize/imageSize))
	}
	if repeatX == "round" && dimensions[0] > 0 {
		rounded := roundSize(dimensions[0], area.width)
		if repeatY != "round" && heightValue == "auto" {
			dimensions[1] = float64(dimensions[1] * (rounded / dimensions[0]))
		}
		dimensions[0] = rounded
	}
	if repeatY == "round" && dimensions[1] > 0 {
		rounded := roundSize(dimensions[1], area.height)
		if repeatX != "round" && widthValue == "auto" {
			dimensions[0] = float64(dimensions[0] * (rounded / dimensions[1]))
		}
		dimensions[1] = rounded
	}

	position := backgroundPosition(a.position, area.width-dimensions[0], area.height-dimensions[1], inheritableStyle)

	// The offset of the first image from the box, and the distance between
	// images. `space` repeats images that fit from edge to edge.
	tile := func(keyword string, imageSize, areaSize, areaOffset, boxSize, offset float64) (float64, float64) {
		count := 0.0
		if imageSize > 0 {
			count = math.Floor(areaSize / imageSize)
		}
		if keyword == "space" && count > 1 {
			return areaOffset, imageSize + (areaSize-float64(count*imageSize))/(count-1)
		}
		if keyword == "no-repeat" || keyword == "space" {
			// Large enough to not repeat the image in the box.
			return areaOffset + offset, boxSize + math.Abs(areaOffset+offset) + imageSize
		}
		return areaOffset + offset, imageSize
	}
	offsetX, tileX := tile(repeatX, dimensions[0], area.width, area.left-left, width, position[0])
	offsetY, tileY := tile(repeatY, dimensions[1], area.height, area.top-top, height, position[1])

	if isGradient {
		g := &gradientArgs{
			env:        env,
			id:         a.id,
			width:      width,
			height:     height,
			tiles:      [2]float64{tileX, tileY},
			dimensions: dimensions,
			offsets:    [2]float64{offsetX, offsetY},
			style:      inheritableStyle,
			asMask:     a.asMask,
		}
		switch {
		case backgroundConicGradient.MatchString(image):
			return buildConicGradient(g, image)
		case strings.Contains(image, "linear-gradient("):
			return buildLinearGradient(g, image)
		}
		return buildRadialGradient(g, image)
	}

	var content string
	if referenced != nil {
		scale := func(size, imageSize float64) float64 {
			if imageSize == 0 || imageSize != imageSize {
				return 1
			}
			return size / imageSize
		}
		content = buildElementUse(referenceID, scale(dimensions[0], imageWidth), scale(dimensions[1], imageHeight))
		// An element as an image. As a mask, like other images, its alpha masks:
		// SVG masks use luminance, so it's drawn in white with its alpha.
		if a.asMask {
			filterID := patternID + "-alpha"
			content = buildAlphaFilter(filterID) + xmlString("g", obj("filter", "url(#"+filterID+")"), content)
		}
	} else {
		content = xmlString("image", obj(
			"x", 0.0,
			"y", 0.0,
			"width", dimensions[0],
			"height", dimensions[1],
			"preserveAspectRatio", "none",
			"href", orUndef(src),
		), "")
	}
	return patternID, xmlString("pattern", obj(
		"id", patternID,
		"patternContentUnits", "userSpaceOnUse",
		"patternUnits", "userSpaceOnUse",
		"x", offsetX+left,
		"y", offsetY+top,
		"width", tileX,
		"height", tileY,
	), content)
}
