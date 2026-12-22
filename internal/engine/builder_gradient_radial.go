// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/gradient/radial.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

func buildRadialGradient(a *gradientArgs, image string) (string, string) {
	gradient, method := extractInterpolationMethod(image)
	var mathFunctions []string
	parsed := parseRadialGradient(radialWithDefaultShape(expandColorStops(gradient, &mathFunctions)))
	colorStops := resolveMathPositions(parsed.stops, mathFunctions, a.width, a.style)
	xDelta, yDelta := a.dimensions[0], a.dimensions[1]
	isCircle := parsed.shape == "circle"

	cx, cy := radialCenter(parsed.position, xDelta, yDelta, a.style)

	totalLength := a.width
	var last *lengthUnit
	if n := len(colorStops); n > 0 {
		last = colorStops[n-1].offset
	}
	if parsed.repeating && last != nil && last.unit != "%" {
		totalLength = paintLength(last.value+last.unit, a.width, a.style)
	}
	stops := normalizeStops(a, totalLength, colorStops, parsed.repeating, method)

	gradientID := "satori_radial_" + a.id

	// https://developer.mozilla.org/en-US/docs/Web/CSS/gradient/radial-gradient()#values
	spread := radialRadius(isCircle, parsed.size, cx, cy, xDelta, yDelta, a.style, parsed.repeating)

	var stopElements strings.Builder
	for _, stop := range stops {
		offset := stop.offset
		if offset != offset {
			offset = 0
		}
		stopElements.WriteString(xmlString("stop", obj("offset", offset, "stop-color", stop.color), ""))
	}

	var content string
	if parsed.repeating {
		if last == nil {
			throw("Cannot read properties of undefined (reading 'unit')")
		}
		var r any
		if last.unit == "%" {
			r = numStr((toNumber(last.value)*min(yDelta/xDelta, 1))/spread.NumOr("ratio", math.NaN())) + "%"
		} else {
			radius := spread.NumOr(ternary(isCircle, "r", "rx"), math.NaN()) * 2
			r = paintLength(last.value+last.unit, xDelta, a.style) / radius
		}
		// The shape is made large enough to cover the box, see radialPatchSpread.
		content = xmlString("radialGradient", obj(
			"id", gradientID,
			"spreadMethod", "repeat",
			"cx", "50%",
			"cy", "50%",
			"r", r,
		), stopElements.String()) +
			xmlString(parsed.shape, obj(
				"cx", cx,
				"cy", cy,
				"width", xDelta,
				"height", yDelta,
			).Assign(spread, obj("fill", "url(#"+gradientID+")")), "")
	} else {
		// The gradient covers the whole box, and its last color continues outside
		// of the ending shape. An ellipse is a circle scaled vertically.
		r, scaleY := spread.NumOr("r", math.NaN()), 1.0
		if !isCircle {
			r = spread.NumOr("rx", math.NaN())
			scaleY = spread.NumOr("ry", math.NaN()) / r
		}
		fill := "transparent"
		if n := len(stops); n > 0 && stops[n-1].color != "" {
			fill = stops[n-1].color
		}
		if r > 0 && scaleY > 0 && isFinite(scaleY) {
			fill = "url(#" + gradientID + ")"
			var transform any
			if scaleY != 1 {
				transform = "translate(" + numStr(cx) + " " + numStr(cy) + ") scale(1 " + numStr(scaleY) +
					") translate(" + numStr(-cx) + " " + numStr(-cy) + ")"
			}
			content = xmlString("radialGradient", obj(
				"id", gradientID,
				"gradientUnits", "userSpaceOnUse",
				"cx", cx,
				"cy", cy,
				"r", r,
				"gradientTransform", transform,
				"spreadMethod", "pad",
			), stopElements.String())
		}
		content += xmlString("rect", obj("x", 0.0, "y", 0.0, "width", xDelta, "height", yDelta, "fill", fill), "")
	}

	// TODO: check for repeat-x/repeat-y
	return a.pattern("satori_pattern_"+a.id, content)
}

func radialCenter(position gradientPosition, xDelta, yDelta float64, style *Obj) (x, y float64) {
	x, y = xDelta/2, yDelta/2
	resolve := func(coord gradientCoord, target *float64, delta float64) {
		if coord.typ != "keyword" {
			value := lengthToNumber(coord.length.value+coord.length.unit, paintFontSize(style), delta, style, true)
			*target = paintDeref(value, delta/2)
			return
		}
		switch coord.keyword {
		case "center":
			*target = delta / 2
		case "left":
			x = 0
		case "top":
			y = 0
		case "right":
			x = xDelta
		case "bottom":
			y = yDelta
		}
	}
	resolve(position.x, &x, xDelta)
	resolve(position.y, &y, yDelta)
	return x, y
}

// radialRadius returns the radii of the ending shape as attributes: r, or rx and
// ry, and the ratio that repeating gradients are enlarged by.
func radialRadius(isCircle bool, size []gradientSize, cx, cy, xDelta, yDelta float64, style *Obj, repeating bool) *Obj {
	spread := obj()
	patch := func() *Obj {
		if repeating {
			radialPatchSpread(spread, xDelta, yDelta, cx, cy, isCircle)
		}
		return spread
	}
	allLengths := true
	for _, s := range size {
		allLengths = allLengths && s.typ != "keyword"
	}
	if len(size) == 0 || allLengths && !isCircle && len(size) < 2 {
		throw("Cannot read properties of undefined (reading 'value')")
	}

	if allLengths {
		for _, s := range size {
			if strings.HasPrefix(s.length.value, "-") {
				throw("disallow setting negative values to the size of the shape. Check https://w3c.github.io/csswg-drafts/css-images/#valdef-rg-size-length-0")
			}
		}
		resolve := func(i int, delta float64) float64 {
			return paintLength(size[i].length.value+size[i].length.unit, delta, style)
		}
		if isCircle {
			spread.Set("r", resolve(0, xDelta))
		} else {
			spread.Set("rx", resolve(0, xDelta))
			spread.Set("ry", resolve(1, yDelta))
		}
		return patch()
	}

	// The distances to the sides.
	x1, x2, y1, y2 := math.Abs(xDelta-cx), math.Abs(cx), math.Abs(yDelta-cy), math.Abs(cy)
	fx, fy := 0.0, 0.0
	switch size[0].keyword {
	case "farthest-corner":
		fx, fy = max(x1, x2), max(y1, y2)
	case "closest-corner":
		fx, fy = min(x1, x2), min(y1, y2)
	case "farthest-side":
		if isCircle {
			spread.Set("r", max(x1, x2, y1, y2))
		} else {
			spread.Set("rx", max(x1, x2))
			spread.Set("ry", max(y1, y2))
		}
		return patch()
	case "closest-side":
		if isCircle {
			spread.Set("r", min(x1, x2, y1, y2))
		} else {
			spread.Set("rx", min(x1, x2))
			spread.Set("ry", min(y1, y2))
		}
		return patch()
	}
	if isCircle {
		spread.Set("r", math.Sqrt(float64(fx*fx)+float64(fy*fy)))
	} else {
		rx, ry := radialCornerRadii(fx, fy)
		if fx == 0 {
			spread.Set("rx", rx)
			spread.Set("ry", ry)
		} else {
			// The order of the attributes of the original.
			spread.Set("ry", ry)
			spread.Set("rx", rx)
		}
	}
	return patch()
}

// radialPatchSpread compares with farthest-corner to make a repeating gradient
// cover the whole container.
func radialPatchSpread(spread *Obj, xDelta, yDelta, cx, cy float64, isCircle bool) {
	mfx := max(math.Abs(xDelta-cx), math.Abs(cx))
	mfy := max(math.Abs(yDelta-cy), math.Abs(cy))
	if isCircle {
		mr := math.Sqrt(float64(mfx*mfx) + float64(mfy*mfy))
		ratio := mr / spread.NumOr("r", math.NaN())
		spread.Set("ratio", ratio)
		if ratio > 1 {
			spread.Set("r", mr)
		}
		return
	}
	mrx, mry := radialCornerRadii(mfx, mfy)
	rx, ry := spread.NumOr("rx", math.NaN()), spread.NumOr("ry", math.NaN())
	ratio := max(mrx/rx, mry/ry)
	spread.Set("ratio", ratio)
	if ratio > 1 {
		spread.Set("rx", rx*ratio)
		spread.Set("ry", ry*ratio)
	}
}

// radialCornerRadii are the radii of an ellipse through a corner.
// Spec: https://drafts.csswg.org/css-images/#typedef-size
func radialCornerRadii(fx, fy float64) (rx, ry float64) {
	if fx == 0 {
		return 0, 0
	}
	// Get the aspect ratio of the closest-side size.
	ratio := 1.0
	if fy != 0 {
		ratio = fx / fy
	}
	// fx^2/a^2 + fy^2/b^2 = 1
	// fx^2/(b*ratio)^2 + fy^2/b^2 = 1
	// (fx^2+fy^2*ratio^2) = (b*ratio)^2
	// b = sqrt(fx^2+fy^2*ratio^2)/ratio
	ry = math.Sqrt(float64(fx*fx)+float64(fy*fy*ratio*ratio)) / ratio
	return ry * ratio, ry
}

var radialSizeKeyword = regexp.MustCompile(`^((?:repeating-)?radial-gradient\([\s\v\pZ\x{feff}]*)((?:closest|farthest)-(?:side|corner)[\s\v\pZ\x{feff}]*,)`)

// radialWithDefaultShape adds the default `ellipse` shape before a size keyword
// without a shape, which the parser would read as a color.
func radialWithDefaultShape(gradient string) string {
	return radialSizeKeyword.ReplaceAllString(gradient, "${1}ellipse ${2}")
}
