// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/content-mask.ts.

package engine

import "regexp"

type contentMaskArgs struct {
	id         string
	box        box
	matrix     string // "" = undefined
	borderOnly bool
}

// contentMask: when there is border radius, the content area should be clipped
// by the inner path of border + padding. This applies to <img> element as well
// as any child element inside a `overflow: hidden` container.
func contentMask(a contentMaskArgs, style *Obj) string {
	b := a.box
	var offsets [4]float64
	for i, side := range paintSides {
		offsets[i] = paintNum(style, "border"+side+"Width")
		if !a.borderOnly {
			offsets[i] += paintNum(style, "padding"+side)
		}
	}
	contentRect := xmlString("rect", obj(
		"x", b.left+offsets[3],
		"y", b.top+offsets[0],
		"width", b.width-offsets[3]-offsets[1],
		"height", b.height-offsets[0]-offsets[2],
		"fill", "#fff",
		// add transformation matrix to mask if overflow is hidden AND a
		// transformation style is defined, otherwise children will be clipped
		// incorrectly
		"transform", hiddenOverflowTransform(a.matrix, style),
	), "")
	// The mask of the ancestors is in their coordinates, so it isn't
	// transformed with the element.
	if inherited := style.Get("_inheritedMaskId"); truthy(inherited) {
		contentRect = xmlString("g", obj("mask", paintURL(inherited)), contentRect)
	}
	// The region of the mask is the box, transformed with it. Without one, it
	// depends on the bounding boxes of the masked elements, which renderers like
	// librsvg compute without their transforms.
	region := contentTransformedBounds(b, a.matrix)
	return xmlString("mask", obj(
		"id", a.id,
		"maskUnits", "userSpaceOnUse",
		"x", region.left,
		"y", region.top,
		"width", region.width,
		"height", region.height,
	), contentRect+border(borderArgs{
		box:            b,
		props:          obj("transform", orUndef(a.matrix)),
		asContentMask:  true,
		maskBorderOnly: a.borderOnly,
	}, style))
}

// hiddenOverflowTransform is the matrix for the clips of a transformed element
// with `overflow: hidden`, or undefined.
func hiddenOverflowTransform(matrix string, style *Obj) any {
	if style.Str("overflow") == "hidden" && paintTransform(style) != nil {
		return orUndef(matrix)
	}
	return nil
}

var contentMatrixNumber = regexp.MustCompile(`-?[\d.]+(?:e-?\d+)?`)

// contentTransformedBounds are the bounds of a box transformed by a
// `matrix(a, b, c, d, e, f)`.
func contentTransformedBounds(b box, matrix string) box {
	matches := contentMatrixNumber.FindAllString(matrix, 7)
	if len(matches) != 6 {
		return b
	}
	var m [6]float64
	for i, match := range matches {
		m[i] = toNumber(match)
		if m[i] != m[i] {
			return b
		}
	}
	var xs, ys [4]float64
	i := 0
	for _, x := range [2]float64{b.left, b.left + b.width} {
		for _, y := range [2]float64{b.top, b.top + b.height} {
			xs[i] = float64(m[0]*x) + float64(m[2]*y) + m[4]
			ys[i] = float64(m[1]*x) + float64(m[3]*y) + m[5]
			i++
		}
	}
	left := min(xs[0], xs[1], xs[2], xs[3])
	top := min(ys[0], ys[1], ys[2], ys[3])
	return box{
		left:   left,
		top:    top,
		width:  max(xs[0], xs[1], xs[2], xs[3]) - left,
		height: max(ys[0], ys[1], ys[2], ys[3]) - top,
	}
}
