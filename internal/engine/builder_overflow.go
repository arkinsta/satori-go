// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/overflow.ts.

package engine

// How far the clip region extends on an axis that isn't clipped.
const overflowUnbounded = 1e5

// overflowClipRegion is the clip region of `overflow`, or "" if it's the padding
// box: an axis that isn't clipped extends without limit, and `overflow: clip` on
// both axes is extended by `overflow-clip-margin` from its box.
// https://drafts.csswg.org/css-overflow-3/#overflow-clip-margin
func overflowClipRegion(b box, style *Obj) string {
	overflowX, overflowY := style.Str("overflowX"), style.Str("overflowY")
	clipX := overflowX != "visible"
	clipY := overflowY != "visible"
	// The margin only applies to `overflow: clip` on both axes.
	margin := 0.0
	visualBox := "padding-box"
	if overflowX == "clip" && overflowY == "clip" {
		if n := toNumber(style.Get("overflowClipMargin")); n == n {
			margin = n
		}
		if v := style.Str("_overflowClipBox"); v != "" {
			visualBox = v
		}
	}
	if clipX && clipY && margin == 0 && visualBox == "padding-box" {
		return ""
	}

	var inset [4]float64
	for i, side := range paintSides {
		if visualBox != "border-box" {
			inset[i] = paintNum(style, "border"+side+"Width")
		}
		if visualBox == "content-box" {
			inset[i] += paintNum(style, "padding"+side)
		}
		inset[i] -= margin
	}
	left, top, width, height := b.left, b.top, b.width, b.height
	if clipX && clipY {
		if path := borderRadiusPath(b, style, nil, false, &inset); path != "" {
			return path
		}
		return paintRectPath(left+inset[3], top+inset[0], width-inset[1]-inset[3], height-inset[0]-inset[2])
	}
	x, right := left-overflowUnbounded, left+width+overflowUnbounded
	if clipX {
		x, right = left+inset[3], left+width-inset[1]
	}
	y, bottom := top-overflowUnbounded, top+height+overflowUnbounded
	if clipY {
		y, bottom = top+inset[0], top+height-inset[2]
	}
	return paintRectPath(x, y, right-x, bottom-y)
}

type overflowArgs struct {
	id              string
	box             box
	path, matrix    string // "" = undefined
	currentClipPath any    // string or nil
	src             string
}

// overflow is the default export of builder/overflow.ts. It generates the clip
// path for the given element.
func overflow(a overflowArgs, style, inheritableStyle *Obj) string {
	b := a.box
	clipPath := ""
	if v := style.Get("clipPath"); truthy(v) && v != any("none") {
		clipPath = buildClipPath(a, style, inheritableStyle)
	}

	region := ""
	if a.src == "" {
		region = overflowClipRegion(b, style)
	}
	transform := hiddenOverflowTransform(a.matrix, style)
	clipID := genClipPathId(a.id)
	if clipPath != "" {
		clipID = "satori_ocp-" + a.id
	}
	maskID := "satori_om-" + a.id

	overflowClipPath := ""
	if style.Str("overflow") != "hidden" && a.src == "" {
		// Not clipped.
	} else if region != "" {
		// The clip path is the whole region, so the mask doesn't clip.
		return clipPath +
			xmlString("clipPath", obj("id", clipID, "clip-path", a.currentClipPath),
				xmlString("path", obj("d", region, "transform", transform), "")) +
			xmlString("mask", obj("id", maskID), xmlString("path", obj(
				"d", paintRectPath(
					b.left-overflowUnbounded,
					b.top-overflowUnbounded,
					b.width+overflowUnbounded*2,
					b.height+overflowUnbounded*2,
				),
				"fill", "#fff",
				"mask", paintURL(style.Get("_inheritedMaskId")),
			), ""))
	} else {
		overflowClipPath = xmlString("clipPath", obj("id", clipID, "clip-path", a.currentClipPath),
			xmlString(ternary(a.path != "", "path", "rect"), obj(
				"x", b.left,
				"y", b.top,
				"width", b.width,
				"height", b.height,
				"d", orUndef(a.path),
				// add transformation matrix to clip path if overflow is hidden AND a
				// transformation style is defined, otherwise children will be clipped
				// relative to the parent's original plane instead of the transformed
				// plane
				"transform", transform,
			), ""))
	}

	return clipPath + overflowClipPath + contentMask(contentMaskArgs{
		id:         maskID,
		box:        b,
		matrix:     a.matrix,
		borderOnly: a.src == "",
	}, style)
}
