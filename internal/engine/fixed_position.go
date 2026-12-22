// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/fixed-position.ts.

package engine

// Support for `position: fixed`. A fixed element is positioned and sized relative
// to the viewport, unless an ancestor establishes a containing block for it, e.g.
// with a `transform`:
// https://drafts.csswg.org/css-position/#fixed-positioning-containing-block
//
// The layout engine positions an absolute node relative to its parent, so the node
// of a fixed element is moved into the node of its containing block.

type offset struct{ left, top float64 }

type fixedContainingBlock struct {
	node *LayoutNode
	// offset is where the containing block is drawn, set once it's laid out. It's
	// shared by copies.
	offset *offset
	// clipPathId and maskId are the clip path and mask of fixed descendants, a
	// string or nil. `clip-path` and `mask-image` apply to all descendants, but
	// `overflow: hidden` doesn't clip descendants whose containing block is an
	// ancestor of the element.
	clipPathId, maskId any
}

type fixedElement struct {
	node            *LayoutNode
	containingBlock *fixedContainingBlock
	// placeholder is a node in the parent with the element's margins, alignment
	// and size. On an axis without insets, the element stays at its static
	// position: where it would be as an absolute child of its parent.
	placeholder      *LayoutNode
	staticX, staticY bool
}

// insertFixedNode inserts the node of a fixed element into the node of its
// containing block. It returns nil without inserting it if it can be laid out like
// an absolute element in its parent instead: when the parent is the containing
// block, or when there is none because an ancestor isn't displayed.
func insertFixedNode(node, parent *LayoutNode, containingBlock *fixedContainingBlock, fixedElements *[]*fixedElement) *fixedElement {
	if containingBlock == nil || containingBlock.node == parent {
		return nil
	}
	containingBlock.node.insertChild(node)

	s := &node.style
	element := &fixedElement{
		node:            node,
		containingBlock: containingBlock,
		staticX:         s.left == nil && s.right == nil,
		staticY:         s.top == nil && s.bottom == nil,
	}
	if element.staticX || element.staticY {
		element.placeholder = newLayoutNode(LayoutStyle{position: "absolute", alignSelf: s.alignSelf})
		parent.insertChild(element.placeholder)
	}
	*fixedElements = append(*fixedElements, element)
	return element
}

// sizeStaticPositionPlaceholders gives the static position placeholders the size
// and margins of their element, once the elements are laid out. It returns whether
// the layout needs to be calculated again.
func sizeStaticPositionPlaceholders(fixedElements []*fixedElement) bool {
	resized := false
	for _, e := range fixedElements {
		if e.placeholder == nil {
			continue
		}
		l := &e.node.layout
		// Percentages resolve against the containing block, not the parent.
		s := &e.placeholder.style
		s.width, s.height = l.width, l.height
		s.marginTop, s.marginRight = l.margin.top, l.margin.right
		s.marginBottom, s.marginLeft = l.margin.bottom, l.margin.left
		resized = true
	}
	return resized
}

// getFixedElementPosition returns where the fixed element is drawn, given where
// its parent is drawn.
func getFixedElementPosition(e *fixedElement, parentLeft, parentTop float64) (left, top float64) {
	if e.staticX {
		left = parentLeft + e.placeholder.layout.left
	} else {
		left = e.containingBlock.offset.left + e.node.layout.left
	}
	if e.staticY {
		top = parentTop + e.placeholder.layout.top
	} else {
		top = e.containingBlock.offset.top + e.node.layout.top
	}
	return left, top
}
