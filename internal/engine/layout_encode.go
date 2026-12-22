// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/layout-engine/encode.ts.

package engine

import (
	"math"
	"slices"
	"strings"
	"unicode/utf16"
)

// The buffer starts with the node count, followed by each node: its style (see
// encodeStyle), whether it's measured, its child count and the indices of its
// children. The root is the first node. It must be kept in sync with
// wasm/layout/src/lib.rs.

var (
	encodeDisplay       = map[string]float64{"none": 0, "flex": 1, "block": 2, "grid": 3, "flow-root": 4}
	encodeAlignment     = map[string]float64{"start": 0, "end": 1, "flex-start": 2, "flex-end": 3, "center": 4, "baseline": 5, "stretch": 6, "space-between": 7, "space-evenly": 8, "space-around": 9}
	encodeFlexDirection = map[string]float64{"row": 0, "column": 1, "row-reverse": 2, "column-reverse": 3}
	encodeFlexWrap      = map[string]float64{"nowrap": 0, "wrap": 1, "wrap-reverse": 2}
	encodeOverflow      = map[string]float64{"visible": 0, "hidden": 1, "clip": 2, "scroll": 3}
	encodeFloat         = map[string]float64{"none": 0, "left": 1, "right": 2}
	encodeClear         = map[string]float64{"none": 0, "left": 1, "right": 2, "both": 3}
	encodeSizingKeyword = map[string]float64{"min-content": 4, "max-content": 5, "fit-content": 6, "stretch": 9, "content": 10}
	encodeGridAutoFlow  = map[string]float64{"row": 0, "column": 1, "row dense": 2, "column dense": 3}
)

type encodedTree struct {
	data         []float64
	nodes        []*LayoutNode
	childIndices [][]int
	// contents are the `display: contents` nodes, which aren't laid out.
	contents []*LayoutNode
	calcs    []func(float64) float64
	scale    float64
}

func (t *encodedTree) push(values ...float64) { t.data = append(t.data, values...) }

func (t *encodedTree) calc(f func(float64) float64) float64 {
	t.calcs = append(t.calcs, f)
	return float64(len(t.calcs) - 1)
}

func encodeBool(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func percentage(s string) (float64, bool) {
	if !strings.HasSuffix(s, "%") {
		return 0, false
	}
	return parseFloat(s) / 100, true
}

func (t *encodedTree) length(value, fallback any) {
	if value == nil {
		value = fallback
	}
	switch v := value.(type) {
	case float64:
		t.push(1, v*t.scale)
	case *fitContent:
		if limit, ok := v.limit.(float64); ok {
			t.push(7, limit*t.scale)
		} else {
			t.push(8, parseFloat(str(v.limit))/100)
		}
	case *calcLength:
		t.push(3, t.calc(v.calc))
	case string:
		if p, ok := percentage(v); ok {
			t.push(2, p)
		} else {
			t.push(encodeSizingKeyword[v], 0)
		}
	default:
		t.push(0, 0)
	}
}

func (t *encodedTree) alignment(v string) {
	if n, ok := encodeAlignment[v]; ok {
		t.push(n)
	} else {
		t.push(-1)
	}
}

func (t *encodedTree) style(s *LayoutStyle) {
	display, ok := encodeDisplay[s.display]
	if !ok {
		display = encodeDisplay["flex"]
	}
	t.push(display, encodeBool(s.position == "absolute"), encodeBool(s.boxSizing == "content-box"),
		encodeOverflow[s.overflowX], encodeOverflow[s.overflowY])
	for _, v := range []any{s.width, s.height, s.minWidth, s.minHeight, s.maxWidth, s.maxHeight} {
		t.length(v, "auto")
	}
	t.push(orNaN(s.aspectRatio))
	for _, v := range []any{
		s.marginLeft, s.marginRight, s.marginTop, s.marginBottom,
		s.paddingLeft, s.paddingRight, s.paddingTop, s.paddingBottom,
		s.borderLeftWidth, s.borderRightWidth, s.borderTopWidth, s.borderBottomWidth,
	} {
		t.length(v, 0.0)
	}
	for _, v := range []any{s.left, s.right, s.top, s.bottom} {
		t.length(v, "auto")
	}
	t.length(s.columnGap, 0.0)
	t.length(s.rowGap, 0.0)
	for _, v := range []string{s.alignItems, s.alignSelf, s.alignContent, s.justifyItems, s.justifySelf, s.justifyContent} {
		t.alignment(v)
	}
	t.push(encodeFlexDirection[s.flexDirection], encodeFlexWrap[s.flexWrap])
	t.length(s.flexBasis, "auto")
	grow, shrink := 0.0, 1.0
	if s.flexGrow != nil {
		grow = *s.flexGrow
	}
	if s.flexShrink != nil {
		shrink = *s.flexShrink
	}
	// 0 is `text-align` for block layout, which Satori doesn't use.
	t.push(grow, shrink, 0, encodeBool(s.replaced), encodeFloat[s.float], encodeClear[s.clear],
		encodeBool(s.direction == "rtl"))
	t.grid(s)
}

func orNaN(v *float64) float64 {
	if v == nil {
		return math.NaN()
	}
	return *v
}

// text pushes a length, then UTF-16 code units.
func (t *encodedTree) text(s string) {
	units := utf16.Encode([]rune(s))
	t.push(float64(len(units)))
	for _, u := range units {
		t.push(float64(u))
	}
}

func (t *encodedTree) lineNames(names [][]string) {
	t.push(float64(len(names)))
	for _, set := range names {
		t.push(float64(len(set)))
		for _, name := range set {
			t.text(name)
		}
	}
}

func (t *encodedTree) trackBreadth(breadth any) {
	switch v := breadth.(type) {
	case float64:
		t.push(1, v*t.scale)
	case *calcLength:
		t.push(8, t.calc(v.calc))
	case *fitContent:
		if limit, ok := v.limit.(float64); ok {
			t.push(6, limit*t.scale)
		} else {
			t.push(7, parseFloat(str(v.limit))/100)
		}
	case string:
		if p, ok := percentage(v); ok {
			t.push(2, p)
		} else if strings.HasSuffix(v, "fr") {
			t.push(5, parseFloat(v))
		} else if v == "min-content" {
			t.push(3, 0)
		} else if v == "max-content" {
			t.push(4, 0)
		} else {
			t.push(0, 0)
		}
	default:
		t.push(0, 0)
	}
}

func (t *encodedTree) trackSizes(tracks []gridTrackSize) {
	t.push(float64(len(tracks)))
	for _, track := range tracks {
		t.trackBreadth(track.min)
		t.trackBreadth(track.max)
	}
}

func (t *encodedTree) trackList(list *gridTrackList) {
	if list == nil {
		list = &gridTrackList{}
	}
	t.push(float64(len(list.tracks)))
	for _, track := range list.tracks {
		switch v := track.(type) {
		case *gridRepeat:
			t.push(1)
			switch count := v.count.(type) {
			case float64:
				t.push(0, count)
			case string:
				t.push(ternary(count == "auto-fill", 1.0, 2.0), 0)
			default:
				t.push(0, 1)
			}
			t.trackSizes(v.tracks)
			t.lineNames(v.lineNames)
		case gridTrackSize:
			t.push(0)
			t.trackSizes([]gridTrackSize{v})
		case *gridTrackSize:
			t.push(0)
			t.trackSizes([]gridTrackSize{*v})
		default:
			t.push(0)
			t.trackSizes([]gridTrackSize{{"auto", "auto"}})
		}
	}
	t.lineNames(list.lineNames)
}

func (t *encodedTree) line(l *gridLine) {
	if l == nil {
		t.push(0, 0, 0)
		return
	}
	kind := 1.0
	if l.span {
		kind = 2
	}
	if l.name != "" {
		kind += 2
	}
	t.push(kind, l.number)
	t.text(l.name)
}

func (t *encodedTree) grid(s *LayoutStyle) {
	if s.display == "grid" {
		t.push(1)
		t.trackList(s.gridTemplateColumns)
		t.trackList(s.gridTemplateRows)
		t.trackSizes(s.gridAutoColumns)
		t.trackSizes(s.gridAutoRows)
		t.push(encodeGridAutoFlow[s.gridAutoFlow])
		areas := s.gridTemplateAreas
		if areas == nil {
			areas = &gridTemplateAreas{}
		}
		t.push(float64(areas.rowCount), float64(areas.columnCount), float64(len(areas.areas)))
		for _, a := range areas.areas {
			t.text(a.name)
			t.push(float64(a.rowStart), float64(a.rowEnd), float64(a.columnStart), float64(a.columnEnd))
		}
	} else {
		t.push(0)
	}
	lines := []*gridLine{s.gridRowStart, s.gridRowEnd, s.gridColumnStart, s.gridColumnEnd}
	if !slices.ContainsFunc(lines, func(l *gridLine) bool { return l != nil }) {
		t.push(0)
		return
	}
	t.push(1)
	for _, l := range lines {
		t.line(l)
	}
}

// encodeTree encodes a tree. scale multiplies lengths, which makes rounding to
// whole pixels round to fractions of pixels instead.
func encodeTree(root *LayoutNode, scale float64) *encodedTree {
	t := &encodedTree{scale: scale}

	// The children of a `display: contents` node are laid out as children of
	// its parent.
	var collect func(node *LayoutNode, into []*LayoutNode) []*LayoutNode
	collect = func(node *LayoutNode, into []*LayoutNode) []*LayoutNode {
		for _, child := range node.children {
			if child.style.display == "contents" {
				t.contents = append(t.contents, child)
				into = collect(child, into)
			} else {
				into = append(into, child)
			}
		}
		return into
	}
	var visit func(node *LayoutNode) int
	visit = func(node *LayoutNode) int {
		index := len(t.nodes)
		t.nodes = append(t.nodes, node)
		t.childIndices = append(t.childIndices, nil)
		children := collect(node, nil)
		// Flex and grid items are laid out in `order`, then in tree order.
		if node.style.display == "flex" || node.style.display == "grid" {
			slices.SortStableFunc(children, func(a, b *LayoutNode) int {
				return compareFloat(a.style.order, b.style.order)
			})
		}
		for _, child := range children {
			i := visit(child)
			t.childIndices[index] = append(t.childIndices[index], i)
		}
		return index
	}
	visit(root)

	t.push(float64(len(t.nodes)))
	for i, node := range t.nodes {
		t.style(&node.style)
		t.push(encodeBool(node.measure != nil), float64(len(t.childIndices[i])))
		for _, child := range t.childIndices[i] {
			t.push(float64(child))
		}
	}
	return t
}

func compareFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
