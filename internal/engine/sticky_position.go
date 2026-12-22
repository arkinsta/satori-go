// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/sticky-position.ts.

package engine

import (
	"math"
	"strings"
)

type positionedBox struct {
	node   *LayoutNode
	offset *offset
}

// stickyInset resolves an inset of a sticky element, nil if it's `auto`.
func stickyInset(value any, base float64) *float64 {
	switch value := value.(type) {
	case float64:
		return &value
	case string:
		if strings.HasSuffix(value, "%") {
			return ptr(parseFloat(value) / 100 * base)
		}
	case *calcLength:
		if value != nil {
			return ptr(value.calc(base))
		}
	}
	return nil
}

type stickyBox struct{ left, top, right, bottom float64 }

// stickyInnerBox is the content box of a positioned box.
func stickyInnerBox(b *positionedBox) stickyBox {
	l := &b.node.layout
	return stickyBox{
		left:   b.offset.left + (l.border.left + l.padding.left),
		top:    b.offset.top + (l.border.top + l.padding.top),
		right:  b.offset.left + l.width - (l.border.right + l.padding.right),
		bottom: b.offset.top + l.height - (l.border.bottom + l.padding.bottom),
	}
}

// stickAxis moves a sticky element along one axis, into its sticky view rectangle
// without leaving its containing block. The start inset wins.
func stickAxis(start, end, marginStart, marginEnd float64, viewStart, viewEnd *float64, blockStart, blockEnd float64) float64 {
	offset := 0.0
	if viewEnd != nil && end > *viewEnd {
		offset = -math.Min(end-*viewEnd, math.Max(0, start-marginStart-blockStart))
	}
	if viewStart != nil && start+offset < *viewStart {
		offset = math.Max(0, math.Min(*viewStart-start, blockEnd-end-marginEnd))
	}
	return offset
}

// getStickyOffset returns the offset of a sticky element. Without scrolling, it's
// moved into the content box of its nearest scroll container, inset by its `top`,
// `right`, `bottom` and `left`, and kept in its containing block.
// https://www.w3.org/TR/css-position-3/#stickypos-insets
func getStickyOffset(b box, margin edges, style *Obj, parent, scrollport *positionedBox) (dx, dy float64) {
	// Like in browsers, the padding of the scroll container is excluded.
	port, block := stickyInnerBox(scrollport), stickyInnerBox(parent)
	width, height := port.right-port.left, port.bottom-port.top
	from := func(prop string, base, edge, sign float64) *float64 {
		inset := stickyInset(style.Get(prop), base)
		if inset != nil {
			*inset = edge + sign**inset
		}
		return inset
	}
	dx = stickAxis(b.left, b.left+b.width, margin.left, margin.right,
		from("left", width, port.left, 1), from("right", width, port.right, -1), block.left, block.right)
	dy = stickAxis(b.top, b.top+b.height, margin.top, margin.bottom,
		from("top", height, port.top, 1), from("bottom", height, port.bottom, -1), block.top, block.bottom)
	return dx, dy
}
