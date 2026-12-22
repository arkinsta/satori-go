// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/writing-mode.ts.

package engine

// Vertical `writing-mode` (`vertical-rl`, `vertical-lr`, `sideways-rl` and
// `sideways-lr`), for horizontal scripts: the content of the element is laid out
// horizontally in a box of its own, turned by 90°, like glyphs set sideways.
// Upright glyphs (`text-orientation: upright`) aren't supported, and `vertical-lr`
// stacks lines like `vertical-rl`.
//
// The first layout pass finds the size of the content; the second gives it to the
// element where its width or height is auto, and lays the content out in the
// element's height where it isn't.

// verticalProp is the prop of the box of the content, with the id of its element.
const verticalProp = "__satoriVertical"

type verticalElement struct {
	node, inner           *LayoutNode
	autoWidth, autoHeight bool
}

type verticalSize struct{ width, height, inlineSize *float64 }

type verticalWriting struct {
	// elements are the elements with a vertical writing mode of the pass, by id.
	elements map[string]*verticalElement
	// sizes are the sizes from the first pass, by element id.
	sizes map[string]*verticalSize
}

// getVerticalSizes returns the sizes for the second pass, or nil without vertical
// elements.
func getVerticalSizes(v *verticalWriting) map[string]*verticalSize {
	var sizes map[string]*verticalSize
	for id, e := range v.elements {
		if e.inner == nil {
			continue
		}
		l := &e.node.layout
		paddingX := l.padding.left + l.padding.right + l.border.left + l.border.right
		paddingY := l.padding.top + l.padding.bottom + l.border.top + l.border.bottom
		outerX, outerY := 0.0, 0.0
		if e.node.style.boxSizing == "border-box" {
			outerX, outerY = paddingX, paddingY
		}
		// The turned content: its height across, its width along.
		size := &verticalSize{}
		if e.autoWidth {
			size.width = ptr(e.inner.layout.height + outerX)
		}
		if e.autoHeight {
			size.height = ptr(e.inner.layout.width + outerY)
		} else {
			size.inlineSize = ptr(l.height - paddingY)
		}
		if sizes == nil {
			sizes = map[string]*verticalSize{}
		}
		sizes[id] = size
	}
	return sizes
}
