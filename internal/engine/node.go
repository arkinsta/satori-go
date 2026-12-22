// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/layout-engine/node.ts.

package engine

import "slices"

// fragmentType is the type of React fragments.
const fragmentType = "\x00fragment"

// Element is an element of the tree to draw, like a React element. Its children
// are the "children" prop: nil, jsNull, bool, float64, string, *Element, or
// []any of them.
type Element struct {
	Type  string
	Key   any
	Props *Obj
	// Path is where the element is in the input, for errors and warnings.
	Path string
}

func newElement(typ string, props *Obj) *Element {
	return &Element{Type: typ, Key: jsNull, Props: props}
}

// calcLength is a calc() expression with percentages, see parseMath.
type calcLength struct {
	calc func(basis float64) float64
}

// fitContent is fit-content() with a length in px (float64) or a percentage
// (string).
type fitContent struct{ limit any }

type gridTrackSize struct{ min, max any }

type gridRepeat struct {
	// count is a float64, "auto-fill" or "auto-fit".
	count     any
	tracks    []gridTrackSize
	lineNames [][]string
}

// gridTrackList has gridTrackSize and *gridRepeat as tracks. lineNames are the
// names of the lines between tracks, none or one more than tracks.
type gridTrackList struct {
	tracks    []any
	lineNames [][]string
}

type gridTemplateArea struct {
	name                                     string
	rowStart, rowEnd, columnStart, columnEnd int
}

type gridTemplateAreas struct {
	rowCount, columnCount int
	areas                 []gridTemplateArea
}

// gridLine is a line (span false) or a span, with an optional name. A nil
// *gridLine is `auto`.
type gridLine struct {
	span   bool
	number float64
	name   string
}

// LayoutStyle is the style of a node of the layout. Lengths are nil (unset),
// float64 px, a string ("50%", "auto", or a sizing keyword), *calcLength, or
// *fitContent. Empty strings are unset.
type LayoutStyle struct {
	display, position, boxSizing                             string
	overflowX, overflowY                                     string
	width, height, minWidth, minHeight, maxWidth, maxHeight  any
	aspectRatio                                              *float64
	marginTop, marginRight, marginBottom, marginLeft         any
	paddingTop, paddingRight, paddingBottom, paddingLeft     any
	borderTopWidth, borderRightWidth                         any
	borderBottomWidth, borderLeftWidth                       any
	top, right, bottom, left                                 any
	rowGap, columnGap                                        any
	alignItems, alignSelf, alignContent                      string
	justifyItems, justifySelf, justifyContent                string
	flexDirection, flexWrap                                  string
	flexBasis                                                any
	flexGrow, flexShrink                                     *float64
	order                                                    float64
	gridTemplateColumns, gridTemplateRows                    *gridTrackList
	gridAutoColumns, gridAutoRows                            []gridTrackSize
	gridAutoFlow                                             string
	gridTemplateAreas                                        *gridTemplateAreas
	gridRowStart, gridRowEnd, gridColumnStart, gridColumnEnd *gridLine
	replaced                                                 bool
	float, clear, direction                                  string
}

type edges struct{ left, right, top, bottom float64 }

// computedLayout is the border box, relative to the parent's border box.
type computedLayout struct {
	left, top, width, height float64
	padding, border, margin  edges
}

// measureResult has the baselines as distances from the top, or nil.
type measureResult struct {
	width, height               float64
	firstBaseline, lastBaseline *float64
}

// floatExclusion is a float that intersects a measured leaf: its top and bottom
// relative to the leaf, and how far it extends into it from both sides.
type floatExclusion struct{ top, bottom, left, right float64 }

// measureFunc measures a leaf, e.g. text. width is the known or available
// width: 0 for the min-content size, +Inf for the max-content size. height is
// NaN if it's not known.
type measureFunc func(width, height float64, exclusions []floatExclusion, minContent bool) measureResult

// LayoutNode is a node of the layout tree.
type LayoutNode struct {
	style    LayoutStyle
	children []*LayoutNode
	parent   *LayoutNode
	// measure measures the node, which must not have children.
	measure measureFunc
	// lastBaseline is the baseline of the last line of a measured node with a
	// width, e.g. of an inline-block element.
	lastBaseline func(width float64) *float64
	layout       computedLayout
}

func newLayoutNode(style LayoutStyle) *LayoutNode { return &LayoutNode{style: style} }

func (n *LayoutNode) insertChild(child *LayoutNode) { n.insertChildAt(child, len(n.children)) }

func (n *LayoutNode) insertChildAt(child *LayoutNode, index int) {
	if child.parent != nil {
		child.parent.removeChild(child)
	}
	child.parent = n
	n.children = slices.Insert(n.children, min(index, len(n.children)), child)
}

func (n *LayoutNode) removeChild(child *LayoutNode) {
	if i := slices.Index(n.children, child); i >= 0 {
		n.children = slices.Delete(n.children, i, i+1)
	}
	child.parent = nil
}

func (n *LayoutNode) contentWidth() float64 {
	l := &n.layout
	return l.width - l.padding.left - l.padding.right - l.border.left - l.border.right
}
