// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/culling.ts.

package engine

import "math"

// What's entirely outside of the image isn't drawn, which makes the SVGs of
// long content, e.g. pages rendered at the size of a viewport, much smaller.
// Descendants of transformed elements are always drawn, as they can be drawn
// elsewhere than their boxes, and descendants of filtered elements are checked
// with how far the filters draw outside of them.

// paintBounds is the size of the image, known once the layout is. Nothing is
// culled when it's unbounded, e.g. when `element()` draws elements again
// elsewhere.
type paintBounds struct {
	width, height float64
	unbounded     bool
}

// isOutside reports whether a box, grown by margin on each side, is entirely
// outside of the image. Anti-aliasing can draw next to the edges of shapes, so
// boxes that touch the image are drawn.
func isOutside(bounds *paintBounds, left, top, width, height, margin float64) bool {
	if bounds.unbounded {
		return false
	}
	grow := margin + 1
	return left+width+grow <= 0 || top+height+grow <= 0 ||
		left-grow >= bounds.width || top-grow >= bounds.height
}

// getBoxShadowExtent returns how far outside of its box the box shadows of an
// element are drawn, at most, which includes the region of the filters that
// draw them, and its long shadows (`--satori-long-shadow`), which are as long
// as their length.
func getBoxShadowExtent(style *Obj) float64 {
	extent := 0.0
	if value := style.Get("_boxLongShadow"); truthy(value) {
		err := tryCatch(func() {
			for _, shadow := range parseLongShadow(str(value), shapesFontSize(style), style, str(style.Get("color"))) {
				extent = max(extent, shadow.length)
			}
		})
		if err != nil {
			// The error is reported where the shadow is drawn.
			return math.Inf(1)
		}
	}
	number := func(value any) float64 {
		n, _ := value.(float64)
		if n != n {
			return 0
		}
		return n
	}
	shadows, _ := style.Get("boxShadow").([]*boxShadowValue)
	for _, shadow := range shadows {
		if shadow == nil || shadow.inset {
			continue
		}
		blur := number(shadow.blurRadius)
		extent = max(extent, math.Abs(number(shadow.offsetX))+
			math.Abs(number(shadow.offsetY))+
			math.Abs(number(shadow.spreadRadius))+
			float64(blur*3)+
			float64(blur*blur)/4)
	}
	return extent
}

// getFilterExtent returns how far filters draw outside of what they filter, at
// most. Filters are applied one after the other, so their extents add up.
// Filters of colors draw in place.
func getFilterExtent(filters []*cssFilter) float64 {
	extent := 0.0
	for _, filter := range filters {
		// SVG filters can draw anywhere, e.g. with `<feOffset>`.
		if filter.typ == "url" {
			return math.Inf(1)
		}
		e := getExpansion([]*cssFilter{filter})
		extent += max(e.left, e.top, e.right, e.bottom)
	}
	return extent
}

// getOutlineExtent returns how far outside of its box the outline of an element
// is drawn.
func getOutlineExtent(style *Obj) float64 {
	if outline := style.Get("outlineStyle"); !truthy(outline) || outline == any("none") {
		return 0
	}
	width, ok := style.Num("outlineWidth")
	if !ok {
		width = 3
	}
	offset, _ := style.Num("outlineOffset")
	return width + max(offset, 0)
}
