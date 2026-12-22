// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/layout.ts.

package engine

import (
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// layoutContext is LayoutContext. "" is undefined for strings.
type layoutContext struct {
	env                     *renderEnv
	id                      string
	parentStyle             *Obj
	inheritedStyle          *Obj
	isInheritingTransform   bool
	parent                  *LayoutNode
	font                    *fontLoader
	embedFont, debug        bool
	graphemeImages          map[string]string
	canLoadAdditionalAssets bool
	locale                  string
	getTwStyles             func(tw string, style *Obj) *Obj
	onNodeDetected          func(DetectedNode)
	pointScaleFactor        float64 // already defaulted to 1
	legacy                  LegacyOptions
	exactPerspective        bool
	planes                  *planes
	fixedContainingBlock    *fixedContainingBlock
	absoluteContainingBlock *fixedContainingBlock
	fixedElements           *[]*fixedElement
	counters                *counters
	countersHidden          bool
	listDepth               int
	markers                 []*Element
	parentBox, scrollport   *positionedBox
	paintBounds             *paintBounds
	svgFilters              map[string]*Element
	canvas                  *canvasState
	stackingContext         *stackingContext
	formattingContext       string
	inline                  *inlineFormatting
	computeLayout           computeLayoutFunc
	textNode                *LayoutNode
	floats                  *floatsState
	blockParagraph          bool
	containers              map[int]*LayoutNode
	outlines                map[string]string
	elementId               string
	vertical                *verticalWriting
	elements                *elementReferences
	depth                   int
	path                    string
}

type planes struct{ list []*plane }
type plane struct {
	depth float64
	svg   string
}
type stackingLayer struct {
	zIndex float64
	svg    string
}
type stackingContext struct {
	layers      []*stackingLayer
	hasBlending bool
}
type canvasState struct {
	background string
	pending    bool
}
type floatsState struct{ found bool }

// strRef is the mutable value of _inheritedBackgroundClipTextPath.
type strRef struct{ value string }

// DetectedNode is where an element was laid out.
type DetectedNode struct {
	Left, Top, Width, Height float64
	Type, Path               string
	Key                      any
	Props                    *Obj
	TextContent              any
}

// paintStackingContext paints a stacking context's layers around its in-flow
// content. Layers are added in tree order, which the sort keeps for equal
// z-index values.
func paintStackingContext(layers []*stackingLayer, content string) string {
	if len(layers) == 0 {
		return content
	}
	slices.SortStableFunc(layers, func(a, b *stackingLayer) int { return compareFloat(a.zIndex, b.zIndex) })
	var b strings.Builder
	i := 0
	for ; i < len(layers) && layers[i].zIndex < 0; i++ {
		b.WriteString(layers[i].svg)
	}
	b.WriteString(content)
	for ; i < len(layers); i++ {
		b.WriteString(layers[i].svg)
	}
	return b.String()
}

// fragmentRect is the border box of a fragment of an inline box, offset by the
// position of its block container.
func fragmentRect(b *inlineBox, f *inlineBoxFragment, left, top float64) box {
	p := &f.paragraph.node.layout
	boxes := append(append([]*inlineBox{}, b.ancestors...), b)
	dx, dy := relativeOffset(boxes, p.width)
	return box{
		left:   left + p.left + f.left + dx,
		top:    top + p.top + f.top + dy,
		width:  f.width,
		height: f.height,
	}
}

// publicProps are the props without children and Satori's own ones.
func publicProps(props *Obj) *Obj {
	rest := props.Clone()
	rest.Delete("children")
	rest.Delete(containerProp)
	rest.Delete(placeholderProp)
	return rest
}

func textContentOf(children any) any {
	if _, ok := isReactElement(children); ok || isNullish(children) {
		return nil
	}
	return children
}

// reportHiddenDescendants reports the descendants of an element that isn't
// displayed, which aren't laid out, with empty boxes like in browsers.
func reportHiddenDescendants(children any, c *layoutContext) {
	for _, child := range normalizeChildren(children) {
		el, ok := child.(*Element)
		if !ok {
			continue
		}
		typ, props := el.Type, publicProps(el.Props)
		if typ == fragmentType {
			typ, props = "div", obj("style", obj("display", "contents"))
		}
		descendants := el.Props.Get("children")
		c.onNodeDetected(DetectedNode{
			Type: typ, Path: el.Path, Key: el.Key, Props: props,
			TextContent: textContentOf(descendants),
		})
		// Like when they're displayed, the content of SVG elements isn't
		// reported.
		if typ != "svg" {
			reportHiddenDescendants(descendants, c)
		}
	}
}

// sameValue is a === b for the values of styles, which may be of types that Go
// can't compare.
func sameValue(a, b any) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case string:
		b, ok := b.(string)
		return ok && a == b
	case float64:
		b, ok := b.(float64)
		return ok && a == b
	case bool:
		b, ok := b.(bool)
		return ok && a == b
	case *transformList:
		b, ok := b.(*transformList)
		return ok && a == b
	}
	return false
}

func emptyIter() *layoutIter {
	return &layoutIter{prepare: func() {}, render: func(float64, float64) string { return "" }}
}

var (
	layoutWritingMode   = regexp.MustCompile(`^(vertical|sideways)-(rl|lr)$`)
	layoutWhiteSpace    = regexp.MustCompile(`^[ \t\n\r\f]*$`)
	layoutMatrixNumbers = regexp.MustCompile(`-?[\d.]+(?:e[-+]?\d+)?`)
	layoutTransparentFn = regexp.MustCompile(`^rgba\([^)]*[,/]\s*0(\.0*)?\s*\)$`)
	layoutTransparentHx = regexp.MustCompile(`^#([0-9a-f]{3}0|[0-9a-f]{6}00)$`)
)

// layout lays out an element with its descendants. It returns with the
// segments of text that no font has; prepare is called once fonts for them are
// loaded, and render once the layout is computed.
func layout(element any, c *layoutContext) *layoutIter {
	c.env.tick()
	// 1. Pre-process the node.
	if isNullish(element) {
		return emptyIter()
	}
	el, ok := element.(*Element)
	if !ok {
		// A text node. In a block container, it's inline content.
		if c.inline != nil {
			return buildInlineText(str(element), c)
		}
		return buildTextNodes(str(element), c)
	}
	if limit := c.env.limits.MaxDepth; limit > 0 && c.depth > limit {
		abort(&LimitError{Limit: "MaxDepth", Max: int64(limit), Path: el.Path})
	}
	// Errors are reported with the innermost element they come from.
	defer addErrorPath(el)

	// A fragment, e.g. returned by a component, generates no box.
	if el.Type == fragmentType {
		return layout(&Element{
			Type: "div", Key: el.Key, Path: el.Path,
			Props: obj("children", el.Props.Get("children"), "style", obj("display", "contents")),
		}, c)
	}

	// Process as element.
	id, typ, props := c.id, el.Type, el.Props
	if props == nil {
		props = obj()
	}
	inheritedStyle, font := c.inheritedStyle, c.font

	if props.Has("dangerouslySetInnerHTML") {
		throw("dangerouslySetInnerHTML property is not supported. See documentation for more information https://github.com/vercel/satori#jsx.")
	}
	// A line break in inline content.
	if typ == "br" {
		if c.inline != nil {
			c.inline.addBreak()
		}
		return emptyIter()
	}

	style, _ := props.Get("style").(*Obj)
	children := props.Get("children")
	newLocale := normalizeLocale(props.Get("lang"))
	if props.Get("lang") == nil {
		newLocale = normalizeLocale(orUndef(c.locale))
	}

	// Extend Tailwind styles. Like with Tailwind's preflight styles, elements
	// have `border-box` sizing and solid borders without a width.
	if tw := props.Get("tw"); truthy(tw) {
		twStyles := c.getTwStyles(str(tw), style)
		style = obj("boxSizing", "border-box", "borderWidth", 0.0, "borderStyle", "solid").Assign(twStyles, style)
	}

	// The `transform` attribute of an inline SVG transforms its box, unless the
	// `transform` property is set.
	if attribute, ok := props.Get("transform").(string); ok && typ == "svg" && style.Get("transform") == nil {
		if transform := svgTransformToCSS(attribute); transform != "" {
			style = style.Clone()
			style.Set("transform", transform)
		}
	}

	node := newLayoutNode(LayoutStyle{})
	// Container queries are evaluated with the sizes of these, see render.
	if container, ok := props.Get(containerProp).(int); ok && c.containers != nil {
		c.containers[container] = node
	}

	c.env.path = el.Path
	// Every element has a copy of the custom properties that it inherits.
	if c.env.computed += inheritedStyle.Len() + style.Len(); c.env.computed > maxComputedProperties {
		abort(errors.New("the elements have too many styles in total, with inherited ones"))
	}
	computedStyle, newInheritableStyle := compute(c.env, node, typ, inheritedStyle, style, props, computeOptions{
		onStyleError:     c.env.onStyleError,
		convertColors:    c.env.convertColors,
		pointScaleFactor: c.pointScaleFactor,
		listDepth:        c.listDepth,
		legacy:           c.legacy,
	})
	c.env.path = ""
	// ASCII art draws its characters in the element's font.
	for _, key := range []string{"_filters", "_backdropFilters"} {
		filters, _ := computedStyle.Get(key).([]*cssFilter)
		if !slices.ContainsFunc(filters, func(f *cssFilter) bool { return f.typ == "ascii" }) {
			continue
		}
		filters = slices.Clone(filters)
		for i, f := range filters {
			if f.typ != "ascii" {
				continue
			}
			width, height := asciiCell(f.cell)
			copied := *f
			copied.glyphs = buildAsciiGlyphs(f.ramp, width, height,
				font.getEngine(computedStyle.NumOr("fontSize", 16), "normal", computedStyle, newLocale))
			filters[i] = &copied
		}
		computedStyle.Set(key, filters)
	}

	// Like in browsers, the root element establishes an independent formatting
	// context, so the margins of its children don't collapse through it.
	if c.formattingContext == "root" && node.style.display == "block" {
		node.style.display = "flow-root"
	}

	// The background of the root `<html>` element, or else of its `<body>`,
	// covers the canvas instead, see render.
	canvas := c.canvas
	if canvas != nil && (typ == "html" && c.formattingContext == "root" || typ == "body" && canvas.pending) {
		color := computedStyle.Str("backgroundColor")
		hasColor := color != "" && !layoutIsTransparent(color)
		if hasColor && !truthy(computedStyle.Get("backgroundImage")) {
			canvas.background = color
			computedStyle.Delete("backgroundColor")
		}
		canvas.pending = typ == "html" && !hasColor && !truthy(computedStyle.Get("backgroundImage"))
	}

	// `element(#id)` in backgrounds and masks draws the element with that id.
	elementID, hasID := props.Get("id").(string)
	if elements := c.elements; elements != nil {
		if hasID {
			elements.nodes[elementID] = node
		}
		var images []string
		if layers, ok := computedStyle.Get("backgroundImage").([]*background); ok {
			for _, layer := range layers {
				images = append(images, layer.image)
			}
		}
		if layers, ok := computedStyle.Get("maskImage").([]*maskProperty); ok {
			for _, layer := range layers {
				images = append(images, layer.image)
			}
		}
		refers := false
		for _, image := range images {
			if reference := getElementReference(image); reference != "" {
				elements.referenced[reference] = true
				refers = true
			}
		}
		if refers {
			computedStyle.Set("_elements", elements)
			newInheritableStyle.Set("_elements", elements)
		}
	}

	// `--satori-long-shadow` is cast by the glyphs of the element and of its
	// descendants, which inherit it, and by the element's own box where it's
	// set, like `text-shadow` and `box-shadow`.
	if shadow := computedStyle.Get(longShadowProp); truthy(shadow) && !sameValue(shadow, inheritedStyle.Get(longShadowProp)) {
		computedStyle.Set("_boxLongShadow", shadow)
	}

	children = layoutVerticalWriting(c, id, node, style, computedStyle, children)
	if outer, ok := props.Get(verticalProp).(string); ok && c.vertical != nil {
		if v := c.vertical.elements[outer]; v != nil {
			v.inner = node
		}
	}

	// For the `ch` unit of descendants and of later properties, in the font of
	// the element.
	if chRatio := font.getChRatio(computedStyle); chRatio != nil {
		computedStyle.Set("_chRatio", *chRatio)
		newInheritableStyle.Set("_chRatio", *chRatio)
	}
	// Inputs show their value or placeholder instead of children, and selects
	// their options.
	switch typ {
	case "input":
		children = getInputContent(props, computedStyle, font)
	case "select":
		children = getSelectContent(props, computedStyle, font)
	}

	// Counters are changed in tree order, by elements that are displayed.
	countersHidden := c.countersHidden || computedStyle.Str("__outerDisplay") == "none"
	if !countersHidden {
		applyCounters(c.counters, computedStyle, id[:max(0, strings.LastIndexByte(id, '-'))], flattenOnce(children))
	}

	// Counters in the content of pseudo-elements have their values at this
	// point of the tree, after the counters they change, see applyStyleSheets.
	if typ == "::before" || typ == "::after" {
		normalized := normalizeChildren(children)
		for i, child := range normalized {
			if counter, ok := child.(*Element); ok && counter.Type == "::counter" {
				normalized[i] = getCounterText(c.counters, counter.Props.Str("name"),
					counter.Props.Get("separator"), counter.Props.Str("counterStyle"))
				c.env.charge(len(normalized[i].(string)), el.Path)
			}
		}
		children = normalized
	}

	// Elements are blockified in flex and grid containers, as the root
	// element, and when they're out of flow. Inline elements without a box are
	// laid out by the paragraphs of their block container, and atomic inlines
	// on their own.
	position := computedStyle.Str("position")
	isOutOfFlow := position == "absolute" || position == "fixed"
	outerDisplay := computedStyle.Str("__outerDisplay")
	// Floats only apply in block containers, and are blockified too.
	if node.style.float != "" && (c.formattingContext != "block" || c.inline == nil ||
		outerDisplay == "contents" || node.style.display == "none") {
		node.style.float = ""
	}
	isFloat := node.style.float != ""
	if outerDisplay == "inline" && (c.formattingContext != "block" || isOutOfFlow || isFloat || c.inline == nil) {
		outerDisplay = "block"
	}
	isReplacedElement := typ == "img" || typ == "svg"
	isInlineBox := outerDisplay == "inline" && computedStyle.Str("__innerDisplay") == "inline" && !isReplacedElement
	var atomic *atomicInline
	if outerDisplay == "inline" && !isInlineBox {
		atomic = &atomicInline{node: node, style: computedStyle}
	}
	isContents := outerDisplay == "contents" && c.inline != nil
	var inline *inlineBox
	if isInlineBox {
		// `transform` and `overflow` don't apply to inline boxes.
		computedStyle.Set("transform", inheritedStyle.Get("transform"))
		newInheritableStyle.Set("transform", inheritedStyle.Get("transform"))
		for _, prop := range []string{"overflow", "overflowX", "overflowY"} {
			computedStyle.Set(prop, "visible")
		}
		computedStyle.Set("clipPath", nil)
		inline = &inlineBox{style: computedStyle}
	}

	// Absolutely positioned and fixed elements are laid out in their containing
	// block. Without a box, they're not positioned.
	var containingBlock *fixedContainingBlock
	if node.style.display != "none" && node.style.display != "contents" {
		switch position {
		case "fixed":
			containingBlock = c.fixedContainingBlock
		case "absolute":
			containingBlock = c.absoluteContainingBlock
		}
	}
	var fixed *fixedElement
	if containingBlock != nil {
		fixed = insertFixedNode(node, c.parent, containingBlock, c.fixedElements)
	}
	switch {
	case fixed != nil:
		// `overflow: hidden` of elements between it and its containing block
		// doesn't clip it.
		for _, s := range []*Obj{computedStyle, newInheritableStyle} {
			s.Set("_inheritedClipPathId", fixed.containingBlock.clipPathId)
			s.Set("_inheritedMaskId", fixed.containingBlock.maskId)
		}
	case inline != nil:
		c.inline.openBox(inline)
	case atomic != nil:
		c.inline.addAtomic(atomic)
	case isFloat:
		c.inline.addFloat(node)
		if c.floats != nil {
			c.floats.found = true
		}
	case !isContents:
		// A block-level box ends the paragraph before it.
		if outerDisplay == "block" && !isOutOfFlow && c.inline != nil {
			c.inline.breakForBlock()
		}
		c.parent.insertChild(node)
	}

	// Post-process styles to attach inheritable properties for Satori.
	opacity := 1.0
	if o, ok := computedStyle.Num("opacity"); ok {
		opacity = o
	}

	// Elements that affect how their children are transformed, and children of
	// those, need their own transform state even without a `transform`. Like in
	// browsers, `opacity` makes `preserve-3d` flat, as the element and its
	// descendants are drawn as a group.
	preserve3d := computedStyle.Str("transformStyle") == "preserve-3d" && opacity == 1
	var perspective *float64
	if p, ok := computedStyle.Num("perspective"); ok {
		perspective = &p
	}
	_, parentHasPerspective := c.parentStyle.Num("perspective")

	// `--satori-warp` deforms the element and its descendants like a transform.
	warpValue := computedStyle.Get(warpProp)
	hasWarp := truthy(warpValue) && jsTrim(str(warpValue)) != "none"

	inheritedTransform, _ := inheritedStyle.Get("transform").(*transformList)
	transformOf := func() *transformList {
		t, _ := computedStyle.Get("transform").(*transformList)
		return t
	}

	// These properties make the element the containing block of its fixed
	// descendants, and a stacking context, which keeps its positioned
	// descendants in what it draws.
	backdropFilters, _ := computedStyle.Get("_backdropFilters").([]*cssFilter)
	filter := computedStyle.Get("filter")
	isFixedContainingBlock := hasWarp ||
		computedStyle.Str("transformStyle") == "preserve-3d" ||
		perspective != nil ||
		transformOf() != inheritedTransform && transformOf() != nil && len(transformOf().functions) > 0 ||
		truthy(filter) && !sameValue(filter, "none") && !sameValue(filter, inheritedStyle.Get("filter")) ||
		len(backdropFilters) > 0

	if transformOf() == inheritedTransform &&
		(preserve3d || perspective != nil || c.parentStyle.Str("transformStyle") == "preserve-3d" || parentHasPerspective) {
		own := &transformList{}
		computedStyle.Set("transform", own)
		newInheritableStyle.Set("transform", own)
	}

	// If the element is inheriting the parent `transform`, or applying its own.
	// This affects the coordinate system.
	isInheritingTransform := transformOf() == inheritedTransform
	if t := transformOf(); !isInheritingTransform && t != nil {
		t.parent = inheritedTransform
	}

	// Transformed and warped elements, and their descendants, can be drawn
	// elsewhere than their boxes, so they're always drawn, even when their boxes
	// are outside of the image. Filters can draw outside of what they filter,
	// e.g. with `drop-shadow()`, so they're checked with a margin.
	if !isInheritingTransform || hasWarp {
		newInheritableStyle.Set("_alwaysDrawn", 1.0)
	}
	filters, _ := computedStyle.Get("_filters").([]*cssFilter)
	if extent := getFilterExtent(filters); extent != 0 {
		newInheritableStyle.Set("_cullMargin", inheritedStyle.NumOr("_cullMargin", 0)+extent)
	}

	// A `preserve-3d` element establishes a 3D rendering context, or extends
	// the one it's in. Its children are drawn sorted by depth.
	var ownPlanes *planes
	if preserve3d {
		ownPlanes = c.planes
		if ownPlanes == nil {
			ownPlanes = &planes{}
		}
	}

	// If the element has `overflow` set to `hidden` or clip-path is set, we need
	// to create a clip path and use it in all its children.
	clipPath := computedStyle.Get("clipPath")
	hasClipPath := truthy(clipPath) && !sameValue(clipPath, "none")
	hasMask := truthy(computedStyle.Get("maskImage"))
	if computedStyle.Str("overflow") == "hidden" || hasClipPath {
		newInheritableStyle.Set("_inheritedClipPathId", "satori_cp-"+id)
		newInheritableStyle.Set("_inheritedMaskId", "satori_om-"+id)
	}
	if hasMask {
		newInheritableStyle.Set("_inheritedMaskId", "satori_mi-"+id)
	}

	// A filter or a warp applies to the element and its descendants first, and
	// the `overflow`, `clip-path` and masks of its ancestors clip the result,
	// e.g. a blur is cut sharply at the edge of an ancestor with
	// `overflow: hidden`. So the element and its descendants are drawn without
	// the ancestors' clip, and the clip is applied to the filtered group.
	hoisted := false
	hoistedClipID := computedStyle.Get("_inheritedClipPathId")
	hoistedMaskID := computedStyle.Get("_inheritedMaskId")
	if (len(filters) > 0 || hasWarp) && (truthy(hoistedClipID) || truthy(hoistedMaskID)) {
		hoisted = true
		computedStyle.Set("_inheritedClipPathId", nil)
		computedStyle.Set("_inheritedMaskId", nil)
		if sameValue(newInheritableStyle.Get("_inheritedClipPathId"), hoistedClipID) {
			newInheritableStyle.Set("_inheritedClipPathId", nil)
		}
		if sameValue(newInheritableStyle.Get("_inheritedMaskId"), hoistedMaskID) {
			newInheritableStyle.Set("_inheritedMaskId", nil)
		}
	}

	// Fixed descendants are clipped by their containing block, and by the
	// `clip-path` and `mask-image` of elements in between. Descendants of an
	// element that isn't displayed aren't displayed either.
	fixedBlock := c.fixedContainingBlock
	newBlock := func() *fixedContainingBlock {
		return &fixedContainingBlock{
			node: node, offset: &offset{},
			clipPathId: newInheritableStyle.Get("_inheritedClipPathId"),
			maskId:     newInheritableStyle.Get("_inheritedMaskId"),
		}
	}
	clippedBlock := func(b *fixedContainingBlock) *fixedContainingBlock {
		clipped := newBlock()
		clipped.node, clipped.offset = b.node, b.offset
		return clipped
	}
	if node.style.display == "none" {
		fixedBlock = nil
	} else if isFixedContainingBlock {
		fixedBlock = newBlock()
	} else if fixedBlock != nil && (hasClipPath || hasMask) {
		fixedBlock = clippedBlock(fixedBlock)
	}
	// Positioned elements are the containing block of absolutely positioned
	// descendants too, unless they don't have a box in the layout.
	absoluteBlock := c.absoluteContainingBlock
	if node.style.display == "none" {
		absoluteBlock = nil
	} else if fixedBlock != nil && fixedBlock.node == node {
		absoluteBlock = fixedBlock
	} else if position != "static" && inline == nil && outerDisplay != "contents" {
		absoluteBlock = newBlock()
	} else if absoluteBlock != nil && (hasClipPath || hasMask) {
		absoluteBlock = clippedBlock(absoluteBlock)
	}

	// The containing block of sticky children is the nearest block container,
	// and they stick to the nearest scroll container.
	ownBox := &positionedBox{node: node, offset: &offset{}}
	isScrollContainer := false
	for _, prop := range []string{"overflowX", "overflowY"} {
		switch computedStyle.Str(prop) {
		case "hidden", "scroll", "auto":
			isScrollContainer = inline == nil
		}
	}
	parentBox, scrollport := ownBox, c.scrollport
	if inline != nil || isContents {
		parentBox = c.parentBox
	}
	if isScrollContainer {
		scrollport = ownBox
	}

	// A stacking context paints its descendants together. Elements of a 3D
	// rendering context, elements projected by the `perspective` of their
	// parent, and elements hidden by `backface-visibility` are drawn with their
	// descendants too. `z-index` applies to positioned elements, and to flex
	// and grid items.
	isPositioned := position != "static"
	zIndex, hasZIndex := computedStyle.Num("zIndex")
	hasZIndex = hasZIndex && (isPositioned || c.formattingContext == "flex" || c.formattingContext == "grid")
	mixBlendMode := computedStyle.Str("mixBlendMode")
	if mixBlendMode == "normal" {
		mixBlendMode = ""
	}
	isStackingContext := c.stackingContext == nil || mixBlendMode != "" ||
		computedStyle.Str("isolation") == "isolate" || hasZIndex ||
		position == "fixed" || position == "sticky" || isFixedContainingBlock ||
		opacity < 1 || hasClipPath || hasMask || c.planes != nil || parentHasPerspective ||
		computedStyle.Str("backfaceVisibility") == "hidden"
	stacking := c.stackingContext
	if isStackingContext {
		stacking = &stackingContext{}
	}
	if mixBlendMode != "" && c.stackingContext != nil {
		c.stackingContext.hasBlending = true
	}

	// If the element has `background-clip: text` set, we need to create a clip
	// path and use it in all its children.
	if computedStyle.Str("backgroundClip") == "text" {
		ref := &strRef{}
		newInheritableStyle.Set("_inheritedBackgroundClipTextPath", ref)
		computedStyle.Set("_inheritedBackgroundClipTextPath", ref)
		if truthy(computedStyle.Get("backgroundImage")) {
			newInheritableStyle.Set("_inheritedBackgroundClipTextHasBackground", "true")
			computedStyle.Set("_inheritedBackgroundClipTextHasBackground", "true")
		}
	}

	// 2. Do layout recursively for its children. Those of elements that aren't
	// displayed, e.g. the text of <style>, would be laid out for nothing, and
	// the content of SVG elements is drawn as an image.
	var normalized []any
	if typ != "svg" && node.style.display != "none" {
		normalized = normalizeChildren(children)
	}
	var iters []*layoutIter

	// The markers of list items are placed at the start of the first line of
	// their block container: before its first in-flow child, or in the first
	// line of that child if it's a block container too.
	markers := c.markers
	if truthy(computedStyle.Get("__listItem")) && !countersHidden {
		engine := font.getEngine(computedStyle.NumOr("fontSize", 16), computedStyle.Get("lineHeight"), computedStyle, newLocale)
		markers = append(slices.Clone(markers),
			getListMarker(computedStyle, c.counters.value("list-item"), jsRound(engine.ascent("0")))...)
	}
	markerIndex := -1
	if len(markers) > 0 && typ != "svg" {
		inner := computedStyle.Str("__innerDisplay")
		isItemContainer := inner == "flex" || inner == "grid"
		target := findMarkerTarget(normalized, isItemContainer)
		added := make([]any, len(markers), len(markers)+1)
		for i, m := range markers {
			added[i] = m
		}
		switch {
		case target.nested:
			markerIndex = target.index
		case target.wrap && target.index >= 0 && target.index < len(normalized):
			normalized[target.index] = &Element{
				Type: "span", Key: jsNull, Path: el.Path,
				Props: obj("children", append(added, normalized[target.index])),
			}
		case !isItemContainer:
			normalized = slices.Insert(normalized, min(max(0, target.index), len(normalized)), added...)
		}
	}

	// Children of a block container take part in its inline content, and
	// children of inline boxes in the one of their block container.
	isBlockContainer := inline == nil && !isContents && !isReplacedElement &&
		(node.style.display == "block" || node.style.display == "flow-root")
	var childInline *inlineFormatting
	if isBlockContainer {
		childInline = newInlineFormatting(node, computedStyle, &inlineEnv{
			env: c.env, font: font, embedFont: c.embedFont, debug: c.debug,
			graphemeImages: c.graphemeImages, pointScaleFactor: c.pointScaleFactor,
			computeLayout: c.computeLayout,
		})
	} else if inline != nil || isContents {
		childInline = c.inline
	}
	childFormattingContext := "flex"
	switch {
	case isBlockContainer:
		childFormattingContext = "block"
	case inline != nil || outerDisplay == "contents":
		childFormattingContext = c.formattingContext
	case node.style.display == "grid":
		childFormattingContext = "grid"
	}
	childParent := node
	if inline != nil || isContents {
		childParent = c.inline.container
	}

	var missing []missingSegment
	// The `order` of the flex or grid item each child generates.
	var childOrders []float64
	hasOrder := false
	i := 0
	for index, child := range normalized {
		// In flex and grid containers, text with only white space isn't
		// rendered, even with `white-space: pre`, e.g. the newlines between the
		// lines of code blocks.
		if text, ok := child.(string); ok &&
			(childFormattingContext == "flex" || childFormattingContext == "grid") &&
			layoutWhiteSpace.MatchString(text) {
			continue
		}
		childCount := len(childParent.children)
		child := child
		childContext := *c
		childContext.id = id + "-" + strconv.Itoa(i)
		i++
		childContext.depth = c.depth + 1
		childContext.path = el.Path
		childContext.parentStyle = computedStyle
		childContext.inheritedStyle = newInheritableStyle
		childContext.isInheritingTransform = true
		childContext.parent = childParent
		childContext.locale = newLocale
		childContext.planes = ownPlanes
		childContext.fixedContainingBlock = fixedBlock
		childContext.absoluteContainingBlock = absoluteBlock
		// Only the `<body>` child of the root element can propagate it.
		childContext.canvas = nil
		if typ == "html" && canvas != nil && canvas.pending {
			childContext.canvas = canvas
		}
		childContext.countersHidden = countersHidden
		if typ == "ul" || typ == "ol" || typ == "menu" || typ == "dir" {
			childContext.listDepth++
		}
		childContext.markers = nil
		if index == markerIndex {
			childContext.markers = markers
		}
		childContext.parentBox = parentBox
		childContext.scrollport = scrollport
		childContext.stackingContext = stacking
		childContext.formattingContext = childFormattingContext
		childContext.inline = childInline
		childContext.elementId = elementID
		childContext.textNode = nil
		childContext.blockParagraph = false
		iter := layout(child, &childContext)
		missing = append(missing, iter.missing...)
		order := 0.0
		if len(childParent.children) == childCount+1 {
			order = childParent.children[childCount].style.order
		}
		hasOrder = hasOrder || order != 0
		childOrders = append(childOrders, order)
		iters = append(iters, iter)
	}
	if isBlockContainer {
		childInline.end()
	}
	if inline != nil {
		c.inline.closeBox(inline)
	}
	// Counters created by the children are out of scope.
	c.counters.closeScope(id)

	prepare := func() {
		for _, iter := range iters {
			iter.prepare()
		}
	}

	// 3. Post-process the node.
	render := func(x, y float64) string {
		defer addErrorPath(el)
		c.env.tick()
		// Atomic inlines are positioned by their paragraph.
		if atomic != nil && atomic.paragraph != nil {
			atomic.paragraph.finalize()
		}
		b := box{node.layout.left, node.layout.top, node.layout.width, node.layout.height}
		if fixed != nil {
			b.left, b.top = getFixedElementPosition(fixed, x, y)
		} else {
			// Attach offset to the current node.
			b.left += x
			b.top += y
		}
		if position == "sticky" && inline == nil && c.parentBox != nil && c.scrollport != nil {
			dx, dy := getStickyOffset(b, node.layout.margin, computedStyle, c.parentBox, c.scrollport)
			b.left += dx
			b.top += dy
		}
		ownBox.offset.left, ownBox.offset.top = b.left, b.top
		for _, block := range []*fixedContainingBlock{fixedBlock, absoluteBlock} {
			if block != nil && block.node == node {
				block.offset.left, block.offset.top = b.left, b.top
			}
		}

		// Add the layer before the descendants add theirs, to keep the tree
		// order. Elements of a 3D rendering context are drawn by depth instead.
		// Floats are drawn over the in-flow blocks around them.
		var layer *stackingLayer
		if c.stackingContext != nil && c.planes == nil && (isPositioned || isStackingContext || isFloat) {
			layer = &stackingLayer{}
			if hasZIndex {
				layer.zIndex = zIndex
			}
			c.stackingContext.layers = append(c.stackingContext.layers, layer)
		}

		// Inline boxes are reported like by getBoundingClientRect() in browsers,
		// as the union of the border boxes of their fragments on each line.
		if inline != nil {
			for _, p := range inline.paragraphs {
				p.finalize()
			}
		}
		if c.onNodeDetected != nil {
			detected := b
			if inline != nil && len(inline.fragments) > 0 {
				left, top := math.Inf(1), math.Inf(1)
				right, bottom := math.Inf(-1), math.Inf(-1)
				for _, f := range inline.fragments {
					r := fragmentRect(inline, f, b.left, b.top)
					left, top = min(left, r.left), min(top, r.top)
					right, bottom = max(right, r.left+r.width), max(bottom, r.top+r.height)
				}
				detected = box{left, top, right - left, bottom - top}
			}
			// The children aren't passed, because everything is already
			// flattened, unless it's a text node.
			c.onNodeDetected(DetectedNode{
				Left: detected.left, Top: detected.top, Width: detected.width, Height: detected.height,
				Type: typ, Path: el.Path, Key: el.Key, Props: publicProps(props),
				TextContent: textContentOf(props.Get("children")),
			})
			if node.style.display == "none" {
				reportHiddenDescendants(props.Get("children"), c)
			}
		}

		// Resolve transforms now that the layout is known. Children read the
		// state from their parent's transform list.
		transform := transformOf()
		if transform != nil && !isInheritingTransform {
			parentState := rootTransformState
			if transform.parent != nil && transform.parent.state != nil {
				parentState = transform.parent.state
			}
			origin, _ := computedStyle.Get("transformOrigin").(*transformOrigin)
			perspectiveOrigin, _ := computedStyle.Get("perspectiveOrigin").(*transformOrigin)
			transform.state = resolveTransformState(transformStateArgs{
				functions: transform.functions, box: b, origin: origin, parent: parentState,
				preserve3d: preserve3d, perspectiveDistance: perspective,
				perspectiveOrigin: perspectiveOrigin, canProject: c.exactPerspective,
			})
		}
		state := rootTransformState
		if transform != nil && transform.state != nil {
			state = transform.state
		}
		isHidden := state.behindViewer ||
			computedStyle.Str("backfaceVisibility") == "hidden" && isBackFacing(state)

		// Planes of a 3D rendering context are drawn back to front. Equal depths
		// keep the document order, so an element is added before its children.
		var ownPlane *plane
		contextPlanes := c.planes
		if contextPlanes == nil {
			contextPlanes = ownPlanes
		}
		if contextPlanes != nil {
			depth := getDepth(state, b.left+b.width/2, b.top+b.height/2)
			ownPlane = &plane{}
			// Round off floating point errors, so planes at the same depth are
			// equal.
			if isFinite(depth) {
				ownPlane.depth = jsRound(depth*1e6) / 1e6
			}
			contextPlanes.list = append(contextPlanes.list, ownPlane)
		}

		// An element is drawn as a group with its opacity, with its descendants
		// and the elements in its stacking context. Without children, it's drawn
		// by itself, which avoids an extra group for a single shape.
		groupOpacity, rectOpacity := 1.0, opacity
		if opacity < 1 && len(iters) > 0 {
			groupOpacity, rectOpacity = opacity, 1
		}
		drawn := &drawnFlags{shapes: true}

		// Boxes entirely outside of the image aren't drawn, with their shadows,
		// unless they define the clip paths or masks of their descendants. The
		// descendants are checked by themselves.
		bounds := c.paintBounds
		if truthy(newInheritableStyle.Get("_alwaysDrawn")) {
			bounds = nil
		}
		definesClip := !sameValue(newInheritableStyle.Get("_inheritedClipPathId"), inheritedStyle.Get("_inheritedClipPathId")) ||
			!sameValue(newInheritableStyle.Get("_inheritedMaskId"), inheritedStyle.Get("_inheritedMaskId"))
		cullMargin := newInheritableStyle.NumOr("_cullMargin", 0)
		shadowExtent := 0.0
		if bounds != nil && !definesClip {
			shadowExtent = getBoxShadowExtent(computedStyle) + cullMargin
		}
		isCulled := func(area box) bool {
			return bounds != nil && !definesClip &&
				isOutside(bounds, area.left, area.top, area.width, area.height, shadowExtent)
		}
		isBoxCulled := isCulled(b)
		// With a layout finer than pixels, boxes are drawn at whole pixels like
		// in browsers, but their content isn't moved, see snapToPixels.
		paintBox := snapToPixels(b, c.pointScaleFactor)
		args := rectArgs{
			id: id, left: paintBox.left, top: paintBox.top, width: paintBox.width, height: paintBox.height,
			isInheritingTransform: isInheritingTransform, debug: c.debug, opacity: rectOpacity,
		}

		// Generate the rendered markup for the current node.
		base := ""
		switch {
		case (typ == "img" || typ == "svg") && isBoxCulled:
			// Not drawn, see above.
		case typ == "img":
			args.src = computedStyle.Str("__src")
			base = rect(c.env, args, computedStyle, newInheritableStyle)
		case typ == "svg":
			// An <svg> is drawn as an <img> with the SVG as a data URL.
			// `var()` in its attributes uses the variables of the element.
			variables := obj()
			for _, key := range computedStyle.Keys() {
				if strings.HasPrefix(key, "--") {
					variables.Set(key, str(computedStyle.Get(key)))
				}
			}
			fontStyle := "normal"
			if v := computedStyle.Get("fontStyle"); !isNullish(v) {
				fontStyle = str(v)
			}
			args.src = svgNodeToImage(c.env, el, computedStyle.Str("color"), variables,
				// Text in the SVG inherits the font of the element.
				&svgTextContext{font: font, locale: newLocale, style: svgTextStyle{
					fontFamily:       stringList(computedStyle.Get("fontFamily")),
					fontSize:         computedStyle.NumOr("fontSize", 16),
					fontWeight:       parseFontWeight(computedStyle.Get("fontWeight"), 400),
					fontStyle:        fontStyle,
					letterSpacing:    computedStyle.NumOr("letterSpacing", 0),
					textAnchor:       "start",
					dominantBaseline: "auto",
					fill:             "black",
				}})
			// Like in browsers, the viewBox is fitted in the box by the
			// `preserveAspectRatio` of the SVG, which the image applies to it.
			// Like in Satori 0.29, it can be stretched instead.
			args.svgAspectRatio = "xMidYMid meet"
			if c.legacy.SVGAspectRatio == "stretch" {
				args.svgAspectRatio = "none"
			} else if ratio := jsTrim(props.Str("preserveAspectRatio")); ratio != "" {
				args.svgAspectRatio = ratio
			}
			base = rect(c.env, args, computedStyle, newInheritableStyle)
		case inline != nil:
			// Each line has a fragment of the box. The edges are only drawn
			// where the box starts and ends.
			drawn.shapes = false
			for index, fragment := range inline.fragments {
				fragmentStyle := computedStyle.Clone()
				// The fragments are clipped by the text of the whole box.
				fragmentStyle.Set("_backgroundClipTextId", id)
				if !fragment.first {
					for _, prop := range []string{"borderLeftWidth", "paddingLeft", "borderTopLeftRadius", "borderBottomLeftRadius"} {
						fragmentStyle.Set(prop, 0.0)
					}
				}
				if !fragment.last {
					for _, prop := range []string{"borderRightWidth", "paddingRight", "borderTopRightRadius", "borderBottomRightRadius"} {
						fragmentStyle.Set(prop, 0.0)
					}
				}
				area := snapToPixels(fragmentRect(inline, fragment, b.left, b.top), c.pointScaleFactor)
				if isCulled(area) {
					continue
				}
				fragmentDrawn := &drawnFlags{shapes: true}
				base += rect(c.env, rectArgs{
					id: id + "-" + strconv.Itoa(index), left: area.left, top: area.top, width: area.width, height: area.height,
					isInheritingTransform: isInheritingTransform, debug: c.debug, opacity: rectOpacity, drawn: fragmentDrawn,
				}, fragmentStyle, newInheritableStyle)
				drawn.shapes = drawn.shapes || fragmentDrawn.shapes
			}
		case !isBoxCulled:
			args.drawn = drawn
			base = rect(c.env, args, computedStyle, newInheritableStyle)
		}

		// If the element only has text, the text is drawn with the opacity,
		// which can avoid a group for a single path.
		if groupOpacity < 1 && !drawn.shapes && len(normalized) == 1 {
			if _, ok := normalized[0].(string); ok {
				computedStyle.Set("_textOpacity", groupOpacity)
				groupOpacity = 1
			}
		}

		// Generate the rendered markup for the children. Flex and grid items are
		// painted in `order`, like they're laid out.
		paintOrder := make([]int, len(iters))
		for i := range paintOrder {
			paintOrder[i] = i
		}
		if hasOrder && childParent == node && (node.style.display == "flex" || node.style.display == "grid") {
			slices.SortStableFunc(paintOrder, func(a, b int) int { return compareFloat(childOrders[a], childOrders[b]) })
		}
		var rendered strings.Builder
		for _, index := range paintOrder {
			rendered.WriteString(iters[index].render(b.left, b.top))
		}

		// The outline is drawn over the element and its in-flow descendants, and
		// under positioned ones. Outlines of inline boxes aren't drawn.
		if inline == nil && computedStyle.Str("visibility") != "hidden" &&
			(bounds == nil || !isOutside(bounds, b.left, b.top, b.width, b.height, getOutlineExtent(computedStyle)+cullMargin)) {
			rendered.WriteString(outline(id, paintBox, isInheritingTransform, computedStyle))
		}

		// An extra pass to generate the special background-clip shape collected
		// from children.
		deps := ""
		if ref, ok := computedStyle.Get("_inheritedBackgroundClipTextPath").(*strRef); ok {
			deps = xmlString("clipPath", obj(
				"id", "satori_bct-"+id,
				"clip-path", urlReference(computedStyle.Get("_inheritedClipPathId")),
			), ref.value)
		}

		// Children in the same 3D rendering context were added to `planes` and
		// returned nothing, so this is the element's own plane, including the
		// descendants flattened onto it. An element without a box draws nothing,
		// including its descendants.
		result := ""
		if !isHidden && opacity != 0 && node.style.display != "none" {
			content := rendered.String()
			if isStackingContext {
				content = paintStackingContext(stacking.layers, content)
			}
			result = deps + base + content
		}
		if limit := c.env.limits.MaxOutputBytes; limit > 0 && len(result) > limit {
			abort(&LimitError{Limit: "MaxOutputBytes", Max: int64(limit), Path: el.Path})
		}

		ownMatrix := func() string {
			if !truthy(computedStyle.Get("transform")) {
				return ""
			}
			return buildTransform(b, transformOf(), isInheritingTransform)
		}

		// `--satori-warp`, a Satori extension, deforms what the element and its
		// descendants draw, in the element's coordinates, before its filter.
		if result != "" && truthy(warpValue) {
			functions := parseWarp(str(warpValue), computedStyle.NumOr("fontSize", 16), computedStyle)
			if len(functions) > 0 {
				elementMatrix := matrix2d{1, 0, 0, 1, 0, 0}
				if values := layoutMatrixNumbers.FindAllString(ownMatrix(), -1); len(values) == 6 {
					for i, v := range values {
						elementMatrix[i] = toNumber(v)
					}
				}
				result = warpSVG(result, functions, b, elementMatrix)
			}
		}

		// The filter applies to the element and its descendants as a group, then
		// its own clip path clips the filtered result, e.g. the edges of a blur.
		// https://drafts.fxtf.org/filter-effects-1/#placement
		if result != "" && len(filters) > 0 && !layoutMissesFilter(filters, c.svgFilters) {
			result = layoutApplyFilters(c, id, b, computedStyle, filters, ownMatrix, result)
			if hasClipPath && isInheritingTransform {
				result = xmlString("g", obj("clip-path", "url(#satori_cp-"+id+")"), result)
			}
		}

		if result != "" && hoisted {
			result = xmlString("g", obj(
				"clip-path", urlReference(hoistedClipID),
				"mask", urlReference(hoistedMaskID),
			), result)
		}

		if result != "" && state.projection != nil && !isInheritingTransform {
			result = projectPlane(result, projectedElement{
				matrix: state.projection, node: node, left: b.left, top: b.top, style: computedStyle, id: id,
			})
		}

		// The root stacking context is isolated by the SVG itself.
		isolate := isStackingContext && stacking.hasBlending && c.stackingContext != nil
		if result != "" && (mixBlendMode != "" || isolate || groupOpacity < 1) {
			attrs := obj("opacity", nil, "style", nil)
			if groupOpacity < 1 {
				attrs.Set("opacity", groupOpacity)
			}
			var styles []string
			if mixBlendMode != "" {
				styles = append(styles, "mix-blend-mode:"+mixBlendMode)
			}
			if isolate {
				styles = append(styles, "isolation:isolate")
			}
			attrs.Set("style", orUndef(strings.Join(styles, ";")))
			result = xmlString("g", attrs, result)
		}

		// An element that `element()` refers to is in a group that's drawn again.
		if hasID && c.elements != nil && c.elements.referenced[elementID] && c.elements.nodes[elementID] == node {
			c.elements.positions[elementID] = [2]float64{b.left, b.top}
			result = xmlString("g", obj("id", getElementGroupId(elementID)), result)
		}

		if ownPlane != nil {
			ownPlane.svg = result
			// The element establishing the 3D rendering context draws all of
			// them.
			if c.planes != nil {
				return ""
			}
			slices.SortStableFunc(ownPlanes.list, func(a, b *plane) int { return compareFloat(a.depth, b.depth) })
			var all strings.Builder
			for _, p := range ownPlanes.list {
				all.WriteString(p.svg)
			}
			result = all.String()
		}

		if layer != nil {
			layer.svg = result
			return ""
		}
		return result
	}
	return &layoutIter{missing: missing, prepare: prepare, render: render}
}

// layoutVerticalWriting handles a vertical `writing-mode`: the content is laid
// out horizontally in a box of its own, turned by 90°, and the element takes
// the turned size, from the first pass, where it's auto. It returns the
// children.
func layoutVerticalWriting(c *layoutContext, id string, node *LayoutNode, style, computedStyle *Obj, children any) any {
	writingMode := computedStyle.Str("writingMode")
	if !layoutWritingMode.MatchString(writingMode) || c.vertical == nil || isNullish(children) {
		return children
	}
	isAuto := func(v any) bool { return !truthy(v) || sameValue(v, "auto") }
	autoWidth, autoHeight := isAuto(style.Get("width")), isAuto(style.Get("height"))
	// A height in px is known now, so the content wraps in it in the first pass
	// too, and the element gets the right width.
	var inlineSize any
	if height, ok := computedStyle.Num("height"); ok {
		if computedStyle.Str("boxSizing") == "border-box" {
			height -= computedStyle.NumOr("paddingTop", 0) + computedStyle.NumOr("paddingBottom", 0) +
				computedStyle.NumOr("borderTopWidth", 0) + computedStyle.NumOr("borderBottomWidth", 0)
		}
		inlineSize = height
	}
	optional := func(v *float64) any {
		if v == nil {
			return nil
		}
		return *v
	}
	if sizes := c.vertical.sizes[id]; sizes != nil {
		if autoWidth {
			node.style.width = optional(sizes.width)
		}
		if autoHeight {
			node.style.height = optional(sizes.height)
		}
		if inlineSize == nil {
			inlineSize = optional(sizes.inlineSize)
		}
	}
	if inlineSize == nil {
		inlineSize = "max-content"
	}
	if p := computedStyle.Get("position"); !truthy(p) || sameValue(p, "static") {
		computedStyle.Set("position", "relative")
	}
	inner := obj("display", "flex")
	for _, prop := range []string{"display", "flexDirection", "flexWrap", "alignItems", "alignContent", "justifyContent", "gap", "rowGap", "columnGap"} {
		if v := style.Get(prop); v != nil {
			inner.Set(prop, v)
		}
	}
	// `sideways-lr` reads from the bottom up; the others from the top down, with
	// the lines from the right.
	transform := "rotate(90deg) translateY(-100%)"
	if writingMode == "sideways-lr" {
		transform = "rotate(-90deg) translateX(-100%)"
	}
	inner.Assign(obj(
		// The content is horizontal, in the turned box.
		"writingMode", "horizontal-tb",
		"position", "absolute",
		// At the content box.
		"left", computedStyle.NumOr("paddingLeft", 0),
		"top", computedStyle.NumOr("paddingTop", 0),
		// The inline size is the element's height.
		"width", inlineSize,
		"transformOrigin", "0 0",
		"transform", transform,
	))
	c.vertical.elements[id] = &verticalElement{node: node, autoWidth: autoWidth, autoHeight: autoHeight}
	return newElement("div", obj(verticalProp, id, "style", inner, "children", children))
}

// layoutMissesFilter tells whether a filter refers to an SVG filter that
// doesn't exist, which makes the whole list ignored like in browsers.
func layoutMissesFilter(filters []*cssFilter, svgFilters map[string]*Element) bool {
	return slices.ContainsFunc(filters, func(f *cssFilter) bool { return f.typ == "url" && svgFilters[f.id] == nil })
}

// layoutApplyFilters wraps what an element draws in its filters. Filter
// functions are applied together, and SVG filters by themselves, in order.
func layoutApplyFilters(c *layoutContext, id string, b box, style *Obj, filters []*cssFilter, ownMatrix func() string, result string) string {
	count := 0
	filterID := func() string {
		name := "satori_f-" + id
		if count > 0 {
			name += "-" + strconv.Itoa(count)
		}
		count++
		return name
	}
	var functions []*cssFilter
	applyFunctions := func() {
		if len(functions) == 0 {
			return
		}
		// Descendants can be drawn anywhere, so the filter region is the image,
		// and what the filter draws into it from outside.
		name := filterID()
		expansion := getExpansion(functions)
		viewportSize := func(prop string) float64 {
			if n, ok := style.Num(prop); ok {
				return n
			}
			return math.NaN()
		}
		region := filterArea{
			x: -expansion.left, y: -expansion.top,
			width:  viewportSize("_viewportWidth") + expansion.left + expansion.right,
			height: viewportSize("_viewportHeight") + expansion.top + expansion.bottom,
		}
		// Gradients of filter functions, e.g. vignettes, span the element's
		// border box, where it's drawn: its transform is already applied to
		// what's filtered.
		t := transformedBox(filterArea{b.left, b.top, b.width, b.height}, ownMatrix())
		placement := &filterPlacement{region: region, box: filterArea{t.x, t.y, t.width, t.height}}
		var primitives strings.Builder
		for i, f := range functions {
			input := "SourceGraphic"
			if i > 0 {
				input = name + "-" + strconv.Itoa(i-1)
			}
			primitives.WriteString(buildFilterPrimitive(f, input, name+"-"+strconv.Itoa(i), false, placement))
		}
		result = xmlString("filter", obj(
			"id", name,
			"x", region.x, "y", region.y, "width", region.width, "height", region.height,
			"filterUnits", "userSpaceOnUse",
			"color-interpolation-filters", "sRGB",
		), primitives.String()) + xmlString("g", obj("filter", "url(#"+name+")"), result)
		functions = nil
	}
	for _, f := range filters {
		if f.typ != "url" {
			functions = append(functions, f)
			continue
		}
		applyFunctions()
		name := filterID()
		// Like in browsers, the bounding box of the filter, e.g. for its default
		// region, is at least the border box of the element.
		borderBox := xmlString("rect", obj(
			"x", b.left, "y", b.top, "width", b.width, "height", b.height,
			"fill", "none", "transform", orUndef(ownMatrix()),
		), "")
		result = serializeSVGFilter(c.svgFilters[f.id], name, style.Str("color"), c.env.convertColors) +
			xmlString("g", obj("filter", "url(#"+name+")"), borderBox+result)
	}
	applyFunctions()
	return result
}

// urlReference is `url(#id)`, or nil without an id.
func urlReference(id any) any {
	if !truthy(id) {
		return nil
	}
	return "url(#" + str(id) + ")"
}

// stringList is [].concat(v) for a string or a list of strings.
func stringList(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []string:
		return v
	case []any:
		list := make([]string, len(v))
		for i, item := range v {
			list[i] = str(item)
		}
		return list
	}
	return nil
}

// flattenOnce is [].concat(children ?? []).flat().
func flattenOnce(children any) []any {
	if isNullish(children) {
		return nil
	}
	list, ok := children.([]any)
	if !ok {
		return []any{children}
	}
	flat := make([]any, 0, len(list))
	for _, child := range list {
		if inner, ok := child.([]any); ok {
			flat = append(flat, inner...)
		} else {
			flat = append(flat, child)
		}
	}
	return flat
}

// layoutIsTransparent tells whether a computed color is fully transparent.
func layoutIsTransparent(color string) bool {
	value := strings.ToLower(jsTrim(color))
	return value == "transparent" || layoutTransparentFn.MatchString(value) || layoutTransparentHx.MatchString(value)
}

// snapToPixels returns the box that is drawn for a box of the layout, which is
// finer than device pixels: like in browsers, its edges are at device pixels so
// that they're sharp, see toLayoutScale.
func snapToPixels(b box, pointScaleFactor float64) box {
	if pointScaleFactor == 0 {
		return b
	}
	left, top := snapToDevicePixels(b.left, pointScaleFactor), snapToDevicePixels(b.top, pointScaleFactor)
	return box{
		left: left, top: top,
		width:  snapToDevicePixels(b.left+b.width, pointScaleFactor) - left,
		height: snapToDevicePixels(b.top+b.height, pointScaleFactor) - top,
	}
}
