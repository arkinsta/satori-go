// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/inline.ts.

// Inline layout: text, inline boxes and atomic inlines, e.g. images and
// `inline-block` elements, flow together in lines in a block container.
// https://www.w3.org/TR/css-inline-3/
//
// The inline content of a block container is split into paragraphs at its
// block-level children. Each paragraph is laid out as a leaf, like an
// anonymous block box.

package engine

import (
	"math"
	"slices"
	"strings"
)

type inlineEnv struct {
	env              *renderEnv
	font             *fontLoader
	embedFont, debug bool
	graphemeImages   map[string]string
	// pointScaleFactor is the scale that layouts are rounded at, see
	// roundUpToLayout().
	pointScaleFactor float64
	// computeLayout lays out a tree, used for atomic inlines.
	computeLayout computeLayoutFunc
}

// computeLayoutFunc: width is nil, a float64 or "min-content"; height is nil or a float64.
type computeLayoutFunc func(root *LayoutNode, width, height any)

// inlineBox is the box of an inline element, which is split into fragments by
// lines.
type inlineBox struct {
	style *Obj
	// fragments is set when the paragraphs are finalized.
	fragments []*inlineBoxFragment
	// paragraphs has the paragraphs the box is in, split by block-level
	// elements.
	paragraphs []*paragraph
	// ancestors has the inline boxes the box is in, from the outermost.
	ancestors []*inlineBox
}

// inlineBoxFragment is a fragment of an inline box, relative to its paragraph.
type inlineBoxFragment struct {
	paragraph                *paragraph
	left, top, width, height float64
	// first and last are whether the fragment starts or ends the box, with its
	// edges drawn.
	first, last bool
}

// relativeOffset returns how far `position: relative` moves the content of
// inline boxes, the boxes from the outermost. Percentages are of the width of
// the paragraph.
func relativeOffset(boxes []*inlineBox, width float64) (dx, dy float64) {
	for _, b := range boxes {
		style := b.style
		if style.Get("position") != "relative" {
			continue
		}
		inset := func(start, end string) float64 {
			if value := style.Get(start); value != nil && value != "auto" {
				return inlineToNumber(value, style, width)
			}
			if value := style.Get(end); value != nil && value != "auto" {
				return -inlineToNumber(value, style, width)
			}
			return 0
		}
		dx += inset("left", "right")
		dy += inset("top", "bottom")
	}
	return dx, dy
}

type inlineTextRun struct {
	content string
	// style is the style of the element the text is in.
	style          *Obj
	inheritedStyle *Obj
	locale         string
	id             string
	// boxes has the inline boxes the text is in, from the outermost.
	boxes []*inlineBox
}

// atomicInline is an `inline-block` element or a replaced element, laid out on
// its own.
type atomicInline struct {
	node      *LayoutNode
	style     *Obj
	paragraph *paragraph

	// layouts are the layouts with each width, for deeply nested ones, see
	// layoutAtomic().
	layouts map[float64]inlineAtomicLayout
	// nodeWidth is the width that the node was laid out for last, NaN before.
	nodeWidth float64
}

type inlineItemKind uint8

const (
	inlineText inlineItemKind = iota
	inlineOpen
	inlineClose
	inlineAtomic
	inlineBreak
)

type inlineItem struct {
	kind   inlineItemKind
	run    *inlineTextRun
	box    *inlineBox
	atomic *atomicInline
	// continued is set for the start and end of boxes that were split by a
	// block-level element: `continuation` and `continued`.
	continued bool
}

type inlineSegment struct {
	item *inlineItem
	// text is the text of a text segment, without forced line breaks.
	text  string
	width float64
	// x is set by flow().
	x float64
}

func (s *inlineSegment) isTab() bool { return strings.HasPrefix(s.text, charTab) }

type inlineWord struct {
	segments []*inlineSegment
	// forceBreak is a forced line break before the word.
	forceBreak bool
	// canBreakAfter is whether lines can be wrapped after the word.
	canBreakAfter bool
	width         float64
	// trailing is the width of collapsible spaces at the end, which hang at a
	// line end.
	trailing float64
}

type inlineLine struct {
	words    []*inlineWord
	width    float64
	trailing float64
	top      float64
	// left is where the line starts, beside floats on the left.
	left float64
	// available is the width for the content of the line, beside floats and the
	// indent.
	available float64
	// baseline is the distance of the baseline from the top.
	baseline float64
	height   float64
	// scale is the scale of the font size with `text-fit`.
	scale float64
}

type inlineAtomicLayout struct {
	marginBoxWidth  float64
	marginBoxHeight float64
	// ascent is the distance of the baseline from the top of the margin box.
	ascent float64
}

type inlineRunState struct {
	engine   *fontEngine
	measurer *textMeasurer
	// shift is the distance the baseline is raised by `vertical-align`.
	shift float64
	// engines are the engines at the scaled font sizes of fitted lines.
	engines map[float64]*fontEngine
	pieces  []inlinePiece
}

type inlinePiece struct {
	text               string
	x, width, baseline float64
	line               int
}

// inlineHasBoxEdges returns whether a box has margins, padding or borders on any
// side.
func inlineHasBoxEdges(style *Obj) bool {
	isZero := func(value any) bool {
		return value == nil || value == 0.0 || value == "0" || value == "0px"
	}
	for _, side := range []string{"Top", "Right", "Bottom", "Left"} {
		if !isZero(style.Get("margin"+side)) || !isZero(style.Get("padding"+side)) {
			return true
		}
		if !isZero(style.Get("border" + side + "Width")) {
			switch style.Get("border" + side + "Style") {
			case "none", "hidden", nil:
			default:
				return true
			}
		}
	}
	return false
}

const inlineObjectReplacement = "\uFFFC"

// inlineStrut: metrics of the first available font are those of a space.
const inlineStrut = " "

func inlineToNumber(value any, style *Obj, percentageBase float64) float64 {
	switch value := value.(type) {
	case float64:
		return value
	case string:
		if value == "auto" {
			return 0
		}
		n := lengthToNumber(value, style.NumOr("fontSize", math.NaN()), percentageBase, style, true)
		if n != nil && *n == *n {
			return *n
		}
	}
	return 0
}

// inlineFormatting collects the inline content of a block container into
// paragraphs, in tree order with its block-level children.
type inlineFormatting struct {
	container *LayoutNode
	style     *Obj
	env       *inlineEnv
	paragraph *paragraph
	// open has the inline boxes that are open, from the outermost.
	open []*inlineBox
}

func newInlineFormatting(container *LayoutNode, style *Obj, env *inlineEnv) *inlineFormatting {
	return &inlineFormatting{container: container, style: style, env: env}
}

func (f *inlineFormatting) current() *paragraph {
	if f.paragraph == nil {
		f.paragraph = newParagraph(f.style, f.env)
		f.container.insertChild(f.paragraph.node)
		// Boxes split by a block-level element continue in the paragraph.
		for _, b := range f.open {
			f.paragraph.push(inlineItem{kind: inlineOpen, box: b, continued: true})
			b.paragraphs = append(b.paragraphs, f.paragraph)
		}
	}
	return f.paragraph
}

func (f *inlineFormatting) addText(run *inlineTextRun) *paragraph {
	run.boxes = slices.Clone(f.open)
	p := f.current()
	p.push(inlineItem{kind: inlineText, run: run})
	return p
}

func (f *inlineFormatting) openBox(b *inlineBox) {
	b.ancestors = slices.Clone(f.open)
	p := f.current()
	p.push(inlineItem{kind: inlineOpen, box: b})
	b.paragraphs = append(b.paragraphs, p)
	f.open = append(f.open, b)
}

func (f *inlineFormatting) closeBox(b *inlineBox) {
	if len(f.open) > 0 {
		f.open = f.open[:len(f.open)-1]
	}
	if f.paragraph != nil {
		f.paragraph.push(inlineItem{kind: inlineClose, box: b})
	}
}

func (f *inlineFormatting) addAtomic(a *atomicInline) {
	p := f.current()
	a.paragraph = p
	a.nodeWidth = math.NaN()
	p.push(inlineItem{kind: inlineAtomic, atomic: a})
}

func (f *inlineFormatting) addBreak() {
	f.current().push(inlineItem{kind: inlineBreak})
}

// addFloat adds a float, which is laid out before the paragraph it's in, so the
// paragraph wraps around it.
func (f *inlineFormatting) addFloat(node *LayoutNode) {
	index := -1
	if f.paragraph != nil {
		f.paragraph.nearFloats = true
		// The paragraph is the last child, or close to it.
		for i := len(f.container.children) - 1; i >= 0; i-- {
			if f.container.children[i] == f.paragraph.node {
				index = i
				break
			}
		}
	}
	if index == -1 {
		f.container.insertChild(node)
	} else {
		f.container.insertChildAt(node, index)
	}
}

// breakForBlock ends the paragraph at a block-level element.
func (f *inlineFormatting) breakForBlock() {
	if f.paragraph == nil {
		return
	}
	for i := len(f.open) - 1; i >= 0; i-- {
		f.paragraph.push(inlineItem{kind: inlineClose, box: f.open[i], continued: true})
	}
	f.removeIfCollapsed()
	f.paragraph = nil
}

// end is the end of the content of the container.
func (f *inlineFormatting) end() { f.removeIfCollapsed() }

// removeIfCollapsed: like in browsers, a paragraph of white space that collapses
// away has no line boxes, e.g. between block-level elements, so it's removed. It
// would also separate the margins of the elements around it.
func (f *inlineFormatting) removeIfCollapsed() {
	if f.paragraph != nil && f.paragraph.collapsesAway() {
		f.container.removeChild(f.paragraph.node)
	}
}

// inlineSimpleText is set when the paragraph is only text of the container.
type inlineSimpleText struct {
	first    *inlineTextRun
	delegate *layoutIter
}

type paragraph struct {
	// node is an anonymous block box of the lines, which wraps around floats.
	node  *LayoutNode
	items []*inlineItem
	style *Obj
	env   *inlineEnv

	prepared bool
	words    []*inlineWord
	lines    []*inlineLine
	runs     map[*inlineTextRun]*inlineRunState
	// atomicLayouts are the layouts of atomic inlines with atomicWidth.
	atomicLayouts map[*atomicInline]inlineAtomicLayout
	atomicWidth   float64
	finalized     bool
	// exclusions are the floats of the last measurement, which is the final one.
	exclusions []floatExclusion
	// nearFloats is whether a float is in the paragraph or before it, which it
	// may wrap around.
	nearFloats bool
	// boxShifts are the distances the baselines of inline boxes with text are
	// raised.
	boxShifts map[*inlineBox]float64
	// checkedSimple is whether simple was determined.
	checkedSimple bool
	simple        *inlineSimpleText
}

func newParagraph(style *Obj, env *inlineEnv) *paragraph {
	p := &paragraph{
		node:          newLayoutNode(LayoutStyle{display: "block"}),
		style:         style,
		env:           env,
		runs:          map[*inlineTextRun]*inlineRunState{},
		atomicLayouts: map[*atomicInline]inlineAtomicLayout{},
		atomicWidth:   math.NaN(),
	}
	p.node.measure = func(width, _ float64, exclusions []floatExclusion, minContent bool) measureResult {
		return p.measure(width, exclusions, minContent)
	}
	p.node.lastBaseline = func(width float64) *float64 {
		p.flow(width, nil, false)
		return p.lastLineBaseline()
	}
	return p
}

func (p *paragraph) lastLineBaseline() *float64 {
	if len(p.lines) == 0 {
		return nil
	}
	last := p.lines[len(p.lines)-1]
	return ptr(last.top + last.baseline)
}

func (p *paragraph) push(item inlineItem) { p.items = append(p.items, &item) }

// collapsesAway returns whether the paragraph only has white space that
// collapses, in inline boxes without margins, padding or borders.
func (p *paragraph) collapsesAway() bool {
	for _, item := range p.items {
		switch item.kind {
		case inlineOpen, inlineClose:
			if inlineHasBoxEdges(item.box.style) {
				return false
			}
		case inlineText:
			whiteSpace := "normal"
			if value := item.run.style.Get("whiteSpace"); !isNullish(value) {
				whiteSpace = str(value)
			}
			if !isCollapsibleWhiteSpace(whiteSpace) {
				return false
			}
			// Preserved line breaks are forced breaks.
			collapsible := " \t\n\r\f"
			if preservesLineBreaks(whiteSpace) {
				collapsible = " \t"
			}
			if strings.Trim(item.run.content, collapsible) != "" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// isSimple returns whether the paragraph is only text directly in the container.
func (p *paragraph) isSimple() bool {
	if !p.checkedSimple {
		p.checkedSimple = true
		simple := len(p.items) > 0
		for _, item := range p.items {
			if item.kind != inlineText || item.run.style != p.style {
				simple = false
				break
			}
		}
		if simple {
			p.simple = &inlineSimpleText{first: p.items[0].run}
		}
	}
	return p.simple != nil
}

// text returns the text of a simple paragraph.
func (p *paragraph) text() string {
	if len(p.items) == 1 && p.items[0].kind == inlineText {
		return p.items[0].run.content
	}
	var b strings.Builder
	for _, item := range p.items {
		if item.kind == inlineText {
			b.WriteString(item.run.content)
		}
	}
	return b.String()
}

func (p *paragraph) engine(style *Obj, locale string, scale float64) *fontEngine {
	return p.env.font.getEngine(
		float64(style.NumOr("fontSize", 16)*scale),
		textLineHeight(style),
		style,
		locale,
	)
}

// runEngine returns the engine of a run at the scaled font size of a fitted
// line.
func (p *paragraph) runEngine(run *inlineTextRun, scale float64) *fontEngine {
	state := p.runState(run)
	if scale == 1 {
		return state.engine
	}
	engine := state.engines[scale]
	if engine == nil {
		if state.engines == nil {
			state.engines = map[float64]*fontEngine{}
		}
		engine = p.engine(run.style, run.locale, scale)
		state.engines[scale] = engine
	}
	return engine
}

func (p *paragraph) runState(run *inlineTextRun) *inlineRunState {
	state := p.runs[run]
	if state == nil {
		engine := p.engine(run.style, run.locale, 1)
		state = &inlineRunState{
			engine: engine,
			measurer: newTextMeasurer(
				engine,
				p.env.graphemeImages,
				textMeasureStyle(run.style, run.style.NumOr("fontSize", 16)),
			),
		}
		parentStyle := p.style
		for _, b := range run.boxes {
			state.shift += inlineVerticalShift(b.style, parentStyle)
			parentStyle = b.style
		}
		p.runs[run] = state
	}
	return state
}

// prepare collapses white space across the text of the paragraph, and splits it
// into words at line break opportunities.
func (p *paragraph) prepare() []*inlineWord {
	if p.prepared {
		return p.words
	}
	tick := p.env.env.tick

	var content []byte
	// The item of each byte.
	var owners []int32
	// The open and close items at each offset.
	markers := map[int][]int{}
	push := func(s string, index int) {
		content = append(content, s...)
		for range len(s) {
			owners = append(owners, int32(index))
		}
	}
	removeTrailingSpace := func() {
		last := len(content) - 1
		if last < 0 || content[last] != ' ' {
			return
		}
		item := p.items[owners[last]]
		if item.kind == inlineText && isCollapsibleWhiteSpace(item.run.style.Str("whiteSpace")) {
			content = content[:last]
			owners = owners[:last]
		}
	}

	// Spaces are collapsed across inline boxes, and removed at the start.
	afterCollapsibleSpace := true
	for index, item := range p.items {
		tick()
		switch item.kind {
		case inlineText:
			style := item.run.style
			whiteSpace := style.Str("whiteSpace")
			collapse := isCollapsibleWhiteSpace(whiteSpace)
			text := processTextTransform(item.run.content, style.Get("textTransform"), item.run.locale)
			if !preservesLineBreaks(whiteSpace) {
				text = strings.ReplaceAll(text, "\n", " ")
			}
			if collapse {
				text = inlineTrimAroundBreaks(collapseTabsAndSpaces(text))
			}
			for i := 0; i < len(text); i++ {
				char := text[i]
				if collapse && char == ' ' && afterCollapsibleSpace {
					continue
				}
				if char == '\n' {
					removeTrailingSpace()
				}
				content = append(content, char)
				owners = append(owners, int32(index))
				afterCollapsibleSpace = (collapse && char == ' ') || char == '\n'
			}
		case inlineAtomic:
			push(inlineObjectReplacement, index)
			afterCollapsibleSpace = false
		case inlineBreak:
			removeTrailingSpace()
			push("\n", index)
			afterCollapsibleSpace = true
		default:
			markers[len(content)] = append(markers[len(content)], index)
		}
	}
	removeTrailingSpace()

	// Markers after the removed spaces are at the end. Only one space was
	// removed at the end, so they're all at the same offset.
	if moved := markers[len(content)+1]; moved != nil {
		delete(markers, len(content)+1)
		markers[len(content)] = append(markers[len(content)], moved...)
	}

	// Empty boxes are opened and closed at the same offset.
	isEmpty := make([]bool, len(p.items))
	for _, here := range markers {
		opened := map[*inlineBox]int{}
		for _, index := range here {
			item := p.items[index]
			if item.kind == inlineOpen {
				opened[item.box] = index
			} else if start, ok := opened[item.box]; ok {
				isEmpty[start] = true
				isEmpty[index] = true
			}
		}
	}

	text := string(content)
	var texts []string
	var requiredBreaks []bool
	if text != "" {
		texts, requiredBreaks = splitByBreakOpportunities(text, p.style.Str("wordBreak"))
	}
	if len(texts) == 0 {
		// Only empty inline boxes.
		texts = []string{""}
	}

	offset := 0
	p.words = make([]*inlineWord, len(texts))
	for index, wordText := range texts {
		tick()
		start := offset
		end := min(offset+len(wordText), len(text))
		offset = end
		isFirst := index == 0
		isLast := index == len(texts)-1
		var segments []*inlineSegment
		// The offsets of the text of the last segment.
		textStart, textEnd := 0, -1

		for at := start; at <= end; at++ {
			for _, markerIndex := range markers[at] {
				item := p.items[markerIndex]
				// Boxes end in the word before them, and start in the word after.
				// Empty boxes, opened and closed at the same offset, stay in the
				// word before them, like in browsers.
				var belongs bool
				if item.kind == inlineClose || isEmpty[markerIndex] {
					belongs = at > start || isFirst
				} else {
					belongs = at < end || (isLast && at == end)
				}
				if belongs {
					segments = append(segments, &inlineSegment{item: item})
				}
			}
			if at == end {
				break
			}

			char := text[at]
			item := p.items[owners[at]]
			if item.kind == inlineText {
				if char == '\n' {
					continue
				}
				var last *inlineSegment
				if len(segments) > 0 {
					last = segments[len(segments)-1]
				}
				// Tabs are in segments of their own, see placeTabs().
				if last != nil && last.item == item && last.isTab() == (char == '\t') {
					if textEnd == at {
						last.text = text[textStart : at+1]
						textEnd = at + 1
					} else {
						last.text += string(text[at : at+1])
					}
				} else {
					segments = append(segments, &inlineSegment{item: item, text: text[at : at+1]})
					textStart, textEnd = at, at+1
				}
			} else if item.kind == inlineAtomic && (at == 0 || owners[at-1] != owners[at]) {
				segments = append(segments, &inlineSegment{item: item})
			}
		}

		// Whether the text before the break opportunity can wrap.
		whiteSpace := p.style.Str("whiteSpace")
		if end > 0 {
			if lastItem := p.items[owners[end-1]]; lastItem.kind == inlineText {
				whiteSpace = lastItem.run.style.Str("whiteSpace")
			}
		}

		p.words[index] = &inlineWord{
			segments:      segments,
			forceBreak:    processorBreakAt(requiredBreaks, index),
			canBreakAfter: !preventsSoftWrap(whiteSpace),
		}
	}
	p.prepared = true
	return p.words
}

// inlineTrimAroundBreaks is s.replace(/ ?\n ?/g, '\n').
func inlineTrimAroundBreaks(s string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' && i+1 < len(s) && s[i+1] == '\n' {
			continue
		}
		b.WriteByte(s[i])
		if s[i] == '\n' && i+1 < len(s) && s[i+1] == ' ' {
			i++
		}
	}
	return b.String()
}

// containerHeight returns the content height of the container, if its height is a
// length, or nil.
func (p *paragraph) containerHeight() any {
	height, ok := p.style.Num("height")
	if !ok {
		return nil
	}
	if p.style.Get("boxSizing") == "content-box" {
		return height
	}
	return max(
		0,
		height-
			p.style.NumOr("paddingTop", 0)-
			p.style.NumOr("paddingBottom", 0)-
			p.style.NumOr("borderTopWidth", 0)-
			p.style.NumOr("borderBottomWidth", 0),
	)
}

func inlineAnyPercentage(values ...any) bool {
	for _, value := range values {
		if s, ok := value.(string); ok && strings.HasSuffix(s, "%") {
			return true
		}
	}
	return false
}

// inlineMaxRepeatedLayouts is how deep inline-blocks may be nested in others for
// all of their layouts to be repeated.
const inlineMaxRepeatedLayouts = 4

// layoutAtomic lays out an atomic inline, which shrinks to fit the width.
//
// Each layout measures the paragraphs in it with several widths, and lays out
// their atomic inlines again for every one, which takes exponential time when
// they're nested. So deeply nested ones aren't laid out twice with the same
// width. Then their node may have the layout of another width, which finalize()
// corrects.
func (p *paragraph) layoutAtomic(atomic *atomicInline, width float64) inlineAtomicLayout {
	if cached, ok := p.atomicLayouts[atomic]; ok && p.atomicWidth == width {
		return cached
	}
	var result inlineAtomicLayout
	ok := false
	if engine := p.env.env.engine; engine != nil && len(engine.trees) > inlineMaxRepeatedLayouts {
		result, ok = atomic.layouts[width]
	}
	if !ok {
		result = p.computeAtomic(atomic, width)
	}
	p.atomicLayouts[atomic] = result
	return result
}

func (p *paragraph) computeAtomic(atomic *atomicInline, width float64) inlineAtomicLayout {
	p.env.env.tick()

	node := atomic.node
	// Percentages of heights are of the height of the container, if it's
	// definite.
	var height any
	if inlineAnyPercentage(node.style.height, node.style.minHeight, node.style.maxHeight) {
		height = p.containerHeight()
	}
	computeLayout := func(width any) { p.env.computeLayout(node, width, height) }
	margins := func() float64 { return node.layout.margin.left + node.layout.margin.right }
	marginWidth := func() float64 {
		return node.layout.width + node.layout.margin.left + node.layout.margin.right
	}
	hasWidth := isFinite(width)
	insets := func() float64 {
		if node.style.boxSizing != "content-box" {
			return 0
		}
		l := &node.layout
		return l.padding.left + l.padding.right + l.border.left + l.border.right
	}
	// Laid out on its own, the box ignores sizing keywords, so they're
	// resolved here.
	size := node.style.width
	// Lays the box out with a border box width.
	layoutWithWidth := func(borderBoxWidth float64) {
		node.style.width = max(0, borderBoxWidth-insets())
		computeLayout(nil)
		node.style.width = size
	}
	fit, isFitContent := size.(*fitContent)
	if size == "min-content" {
		computeLayout("min-content")
	} else if size == "stretch" && hasWidth {
		computeLayout(nil)
		layoutWithWidth(width - margins())
	} else if isFitContent && fit != nil {
		// The limit, clamped between the min-content and max-content widths.
		computeLayout(nil)
		maxContent := node.layout.width
		computeLayout("min-content")
		minContent := node.layout.width
		limit := math.Inf(1)
		switch value := fit.limit.(type) {
		case float64:
			limit = value
		case string:
			if hasWidth {
				limit = float64(parseFloat(value) / 100 * width)
			}
		}
		layoutWithWidth(min(maxContent, max(minContent, limit+insets())))
	} else {
		// Percentages are of the width of the paragraph.
		isPercentage := inlineAnyPercentage(node.style.width, node.style.minWidth, node.style.maxWidth)
		if isPercentage && hasWidth {
			computeLayout(width)
		} else {
			computeLayout(nil)
		}
		// Except for `max-content`, boxes shrink to fit the width.
		if size != "max-content" && !isPercentage && hasWidth && marginWidth() > width {
			computeLayout(max(0, width-margins()))
		}
	}

	layout := &node.layout
	result := inlineAtomicLayout{
		marginBoxWidth:  marginWidth(),
		marginBoxHeight: layout.height + layout.margin.top + layout.margin.bottom,
	}
	// The baseline of the last line, or the bottom margin edge.
	result.ascent = result.marginBoxHeight
	if atomic.style.Get("overflow") != "hidden" {
		if baseline := inlineFindBaseline(node); baseline != nil {
			result.ascent = layout.margin.top + *baseline
		}
	}
	if atomic.layouts == nil {
		atomic.layouts = map[float64]inlineAtomicLayout{}
	}
	atomic.layouts[width] = result
	atomic.nodeWidth = width
	return result
}

// flow breaks the paragraph into lines that fit the width, beside floats, and
// balances them with `text-wrap: balance`, like plain text.
func (p *paragraph) flow(width float64, exclusions []floatExclusion, minContent bool) (measuredWidth, height float64) {
	inf := math.Inf(1)
	measuredWidth, height = p.breakLines(width, exclusions, minContent, inf)
	count := len(p.lines)
	if p.style.Get("textWrap") != "balance" || minContent || count < 2 || !isFinite(width) ||
		// Like in Chrome, only short paragraphs are balanced.
		count > maxBalancedLines {
		return measuredWidth, height
	}
	// The narrowest lines that don't make the paragraph longer, still aligned
	// in the available width.
	low := 0.0
	high := width
	for high-low > 0.5 {
		limit := (low + high) / 2
		if limit <= low || limit >= high {
			break
		}
		p.breakLines(width, exclusions, false, limit)
		if len(p.lines) > count {
			low = limit
		} else {
			high = limit
		}
	}
	// Like Chrome, the lines are as even as possible: of the breaks between
	// that and the available width, the ones with the least squared space
	// left at the ends of the lines.
	limit := pickBalancedLimit(high, width, func(candidate float64) []float64 {
		p.breakLines(width, exclusions, false, candidate)
		if len(p.lines) != count {
			return nil
		}
		widths := make([]float64, len(p.lines))
		for i, line := range p.lines {
			widths[i] = line.width - line.trailing
		}
		return widths
	})
	return p.breakLines(width, exclusions, false, limit)
}

// inlineEdgeWidth returns the width of the margin, border and padding at the start or
// end of an inline box.
func inlineEdgeWidth(style *Obj, side string, containerWidth float64) float64 {
	return inlineToNumber(style.Get("margin"+side), style, containerWidth) +
		style.NumOr("border"+side+"Width", 0) +
		inlineToNumber(style.Get("padding"+side), style, containerWidth)
}

func (p *paragraph) measureWord(word *inlineWord, width, containerWidth float64) {
	word.width = 0
	word.trailing = 0
	for _, segment := range word.segments {
		item := segment.item
		switch item.kind {
		case inlineText:
			measurer := p.runState(item.run).measurer
			segment.width = measurer.measureText(segment.text)
			word.trailing = 0
			if isCollapsibleWhiteSpace(item.run.style.Str("whiteSpace")) {
				if trimmed := textTrimEnd(segment.text); trimmed != segment.text {
					word.trailing = segment.width - measurer.measureText(trimmed)
				}
			}
		case inlineOpen:
			segment.width = 0
			if !item.continued {
				segment.width = inlineEdgeWidth(item.box.style, "Left", containerWidth)
			}
		case inlineClose:
			segment.width = 0
			if !item.continued {
				segment.width = inlineEdgeWidth(item.box.style, "Right", containerWidth)
			}
		case inlineAtomic:
			segment.width = p.layoutAtomic(item.atomic, width).marginBoxWidth
			word.trailing = 0
		}
		word.width += segment.width
	}
}

// placeTabs moves tabs to the next tab stop, from the start of the line at x.
func (p *paragraph) placeTabs(word *inlineWord, x float64) {
	if !slices.ContainsFunc(word.segments, (*inlineSegment).isTab) {
		return
	}
	word.width = 0
	for _, segment := range word.segments {
		if segment.isTab() {
			run := segment.item.run
			spaceWidth := p.runState(run).measurer.measureText(" ")
			segment.width = getTabAdvance(
				x+word.width,
				len(segment.text),
				getTabWidth(run.style, spaceWidth),
				spaceWidth,
			)
		}
		word.width += segment.width
	}
}

// inlineLineAligned is an atomic inline aligned to the top or bottom of the line
// box.
type inlineLineAligned struct {
	height float64
	top    bool
}

// breakLines breaks the paragraph into lines that fit the width, beside floats,
// and aligns them. Lines are at most limit wide, but still aligned in the
// available width.
func (p *paragraph) breakLines(width float64, exclusions []floatExclusion, minContent bool, limit float64) (measuredWidth, height float64) {
	tick := p.env.env.tick
	words := p.prepare()
	if p.atomicWidth != width {
		clear(p.atomicLayouts)
		p.atomicWidth = width
	}

	containerWidth := 0.0
	if isFinite(width) {
		containerWidth = width
	}
	for _, word := range words {
		tick()
		p.measureWord(word, width, containerWidth)
	}

	allowBreakWord, inMinContent := canBreakWords(p.style.Str("wordBreak"), p.style.Str("overflowWrap"))
	if minContent {
		allowBreakWord = inMinContent
	}
	// The first line is shorter by the indent.
	indent := inlineToNumber(p.style.Get("textIndent"), p.style, containerWidth)

	// Line heights include the strut of the container.
	layoutScale := toLayoutScale(p.env.pointScaleFactor)
	strut := p.engine(p.style, "", 1)
	strutAscent := roundToLayout(strut.baseline(inlineStrut), layoutScale)
	strutDescent := roundToLayout(strut.height(inlineStrut), layoutScale) - strutAscent
	// `start` and `end` follow `direction`. Lines with inline boxes or atomic
	// inlines are aligned, but their content isn't reordered with `rtl` yet.
	textAlign := resolveTextAlign(p.style.Get("textAlign"), p.style.Get("direction"))

	var lines []*inlineLine
	var line *inlineLine
	top := 0.0
	wrapped := false
	canBreak := false

	// Lines are shortened by the floats beside them. A line that is at least
	// as tall as the strut is beside the floats from its top to there.
	placeLine := func(line *inlineLine, top float64) {
		left := 0.0
		right := 0.0
		for i := range exclusions {
			exclusion := &exclusions[i]
			if exclusion.top < top+strutAscent+strutDescent && exclusion.bottom > top {
				left = max(left, exclusion.left)
				right = max(right, exclusion.right)
			}
		}
		line.top = top
		line.left = left
		line.available = width - left - right
		if len(lines) == 1 {
			line.available -= indent
		}
	}
	// The next position below top where floats end.
	nextFloatBottom := func(top float64) float64 {
		next := math.Inf(1)
		for i := range exclusions {
			if bottom := exclusions[i].bottom; bottom > top {
				next = min(next, bottom)
			}
		}
		return next
	}

	// Lays out the words of a line vertically, and moves below it.
	finishLine := func(current *inlineLine) {
		ascent := strutAscent
		descent := strutDescent
		if current.scale != 1 {
			ascent = roundToLayout(float64(strutAscent*current.scale), layoutScale)
			descent = roundToLayout(float64(strutDescent*current.scale), layoutScale)
		}
		var lineAligned []inlineLineAligned
		for _, word := range current.words {
			tick()
			for _, segment := range word.segments {
				item := segment.item
				if item.kind == inlineText && segment.text != "" {
					shift := p.runState(item.run).shift
					engine := p.runEngine(item.run, current.scale)
					a := roundToLayout(engine.baseline(segment.text), layoutScale)
					d := roundToLayout(engine.height(segment.text), layoutScale) - a
					ascent = max(ascent, a+shift)
					descent = max(descent, d-shift)
				} else if item.kind == inlineAtomic {
					atomic := p.layoutAtomic(item.atomic, width)
					align := p.atomicAlignment(item.atomic, atomic, strut)
					if align.lineRelative != "" {
						lineAligned = append(lineAligned, inlineLineAligned{
							height: atomic.marginBoxHeight,
							top:    align.lineRelative == "top",
						})
					} else {
						ascent = max(ascent, align.ascent)
						descent = max(descent, align.descent)
					}
				}
			}
		}
		for _, aligned := range lineAligned {
			if aligned.height > ascent+descent {
				if aligned.top {
					descent = aligned.height - ascent
				} else {
					ascent = aligned.height - descent
				}
			}
		}
		current.baseline = ascent
		current.height = ascent + descent
		top = current.top + current.height
	}

	newLine := func() *inlineLine {
		if line != nil {
			finishLine(line)
		}
		created := &inlineLine{available: width, scale: 1}
		lines = append(lines, created)
		placeLine(created, top)
		return created
	}
	firstIndent := func() float64 {
		if len(lines) == 1 {
			return indent
		}
		return 0
	}

	// The words are the ones of the paragraph, but a broken word is replaced by
	// its parts: next is the index of the next word, after the ones in parts.
	next := 0
	var parts []*inlineWord
	for i := 0; ; i++ {
		tick()
		var word *inlineWord
		isPart := len(parts) > 0
		if isPart {
			word = parts[0]
			parts = parts[1:]
		} else if next < len(words) {
			word = words[next]
			next++
		} else {
			break
		}

		if line == nil || (i > 0 && word.forceBreak) {
			line = newLine()
		} else {
			p.placeTabs(word, line.width+firstIndent())
			if len(line.words) > 0 && canBreak &&
				line.width+word.width-word.trailing > min(line.available, limit)+1e-3 {
				line = newLine()
				wrapped = true
			}
		}
		if len(line.words) == 0 {
			p.placeTabs(word, firstIndent())
		}

		// A line that doesn't fit beside floats moves down until it does.
		for len(line.words) == 0 && word.width-word.trailing > line.available+1e-3 {
			tick()
			bottom := nextFloatBottom(line.top)
			if !(bottom < math.Inf(1)) {
				break
			}
			placeLine(line, bottom)
		}

		// Break a word that doesn't fit on a line between its characters.
		if allowBreakWord && !isPart && len(line.words) == 0 &&
			word.width-word.trailing > line.available+1e-3 {
			if split := inlineSplitWord(word); len(split) > 1 {
				for _, part := range split {
					tick()
					p.measureWord(part, width, containerWidth)
				}
				parts = split
				i--
				continue
			}
		}

		line.words = append(line.words, word)
		line.width += word.width
		line.trailing = word.trailing
		canBreak = word.canBreakAfter
	}
	if line != nil {
		finishLine(line)
	}

	// With `text-fit`, the lines are scaled to fill their line boxes after
	// wrapping, and stacked again at their new heights. Like in browsers,
	// lines beside floats aren't scaled.
	fit := parseTextFit(p.style.Get("textFit"))
	if fit != nil && !minContent && isFinite(width) && width > 0 && len(exclusions) == 0 && len(lines) > 0 {
		if p.fitLines(fit, lines) {
			top = 0
			for _, current := range lines {
				current.top = top
				finishLine(current)
			}
		}
	}

	maxWidth := 0.0
	for index, current := range lines {
		// Align the line.
		lineWidth := current.width - current.trailing
		lineIndent := 0.0
		if index == 0 {
			lineIndent = indent
		}
		maxWidth = max(maxWidth, current.left+lineWidth+lineIndent)
		x := current.left + lineIndent
		gap := 0.0
		if isFinite(width) {
			remaining := current.available - lineWidth
			switch textAlign {
			case "right":
				x += remaining
			case "center":
				x += remaining / 2
			case "justify":
				if index < len(lines)-1 && !lines[index+1].startsAfterBreak() && len(current.words) > 1 {
					gap = remaining / float64(len(current.words)-1)
				}
			}
			if p.env.embedFont {
				x = jsRound(x)
			}
		}
		for wordIndex, word := range current.words {
			for _, segment := range word.segments {
				segment.x = x
				x += segment.width
			}
			if wordIndex < len(current.words)-1 {
				x += gap
			}
		}
	}

	p.lines = lines
	if wrapped {
		maxWidth = max(maxWidth, width)
	}
	return maxWidth, top
}

func (l *inlineLine) startsAfterBreak() bool {
	return len(l.words) > 0 && l.words[0].forceBreak
}

// fitLines scales the text of each line with `text-fit`, and returns whether any
// line was scaled. Fixed letter and word spacing, tabs, the indent, the edges of
// inline boxes and atomic inlines aren't scaled.
func (p *paragraph) fitLines(fit *textFitValue, lines []*inlineLine) bool {
	spacingOf := func(text string, style *Obj) float64 {
		return textSpacing(text, style.NumOr("letterSpacing", 0), style.NumOr("wordSpacing", 0))
	}
	fixedOf := func(segment *inlineSegment) float64 {
		p.env.env.tick()
		if segment.item.kind != inlineText || segment.text == "" || segment.isTab() {
			return segment.width
		}
		return min(segment.width, spacingOf(segment.text, segment.item.run.style))
	}
	// The fixed part of the white space that hangs at the end of a word.
	trailingFixedOf := func(word *inlineWord) float64 {
		if word.trailing == 0 || word.trailing != word.trailing {
			return 0
		}
		for k := len(word.segments) - 1; k >= 0; k-- {
			segment := word.segments[k]
			if segment.item.kind != inlineText {
				continue
			}
			hanging := segment.text[len(textTrimEnd(segment.text)):]
			return min(word.trailing, spacingOf(hanging, segment.item.run.style))
		}
		return 0
	}
	data := make([]fitLine, len(lines))
	for index, line := range lines {
		scalable := 0.0
		for _, word := range line.words {
			for _, segment := range word.segments {
				scalable += segment.width - fixedOf(segment)
			}
		}
		if len(line.words) > 0 {
			scalable -= line.trailing - trailingFixedOf(line.words[len(line.words)-1])
		}
		data[index] = fitLine{
			scalable: max(0, scalable),
			// A little less than the exact space, so rounding doesn't overflow.
			remaining:   line.available - (line.width - line.trailing) - 0.01,
			forcedBreak: index+1 < len(lines) && lines[index+1].startsAfterBreak(),
		}
	}
	scales := getLineScales(fit, data)
	if len(scales) < len(lines) || textIsUnscaled(scales) {
		return false
	}
	for index, line := range lines {
		scale := scales[index]
		line.scale = scale
		if scale == 1 {
			continue
		}
		line.width = 0
		for _, word := range line.words {
			trailingFixed := trailingFixedOf(word)
			word.width = 0
			for _, segment := range word.segments {
				fixed := fixedOf(segment)
				segment.width = fixed + float64((segment.width-fixed)*scale)
				word.width += segment.width
			}
			word.trailing = trailingFixed + float64((word.trailing-trailingFixed)*scale)
			line.width += word.width
		}
		line.trailing = 0
		if len(line.words) > 0 {
			line.trailing = line.words[len(line.words)-1].trailing
		}
	}
	return true
}

type inlineAlignment struct {
	ascent, descent float64
	lineRelative    string // "", top or bottom
}

// atomicAlignment returns the vertical position of an atomic inline relative to
// the baseline.
func (p *paragraph) atomicAlignment(atomic *atomicInline, layout inlineAtomicLayout, strut *fontEngine) inlineAlignment {
	ascent, height := layout.ascent, layout.marginBoxHeight
	switch align := atomic.style.Get("verticalAlign"); align {
	case "middle":
		// The middle is aligned to the baseline plus half the x-height.
		middle := float64(p.style.NumOr("fontSize", 16) * 0.25)
		return inlineAlignment{ascent: height/2 + middle, descent: height/2 - middle}
	case "text-top":
		a := strut.ascent(inlineStrut)
		return inlineAlignment{ascent: a, descent: height - a}
	case "text-bottom":
		d := strut.descent(inlineStrut)
		return inlineAlignment{ascent: height - d, descent: d}
	case "top", "bottom":
		return inlineAlignment{ascent: ascent, descent: height - ascent, lineRelative: align.(string)}
	}
	shift := inlineVerticalShift(atomic.style, p.style)
	return inlineAlignment{ascent: ascent + shift, descent: height - ascent - shift}
}

func (p *paragraph) measure(width float64, exclusions []floatExclusion, minContent bool) measureResult {
	if p.simple != nil && p.simple.delegate != nil {
		// Measured by the delegate.
		return measureResult{}
	}
	p.exclusions = slices.Clone(exclusions)
	measuredWidth, height := p.flow(width, exclusions, minContent)
	result := measureResult{
		width:        roundUpToLayout(measuredWidth, toLayoutScale(p.env.pointScaleFactor), 1e-3),
		height:       height,
		lastBaseline: p.lastLineBaseline(),
	}
	if len(p.lines) > 0 {
		result.firstBaseline = ptr(p.lines[0].top + p.lines[0].baseline)
	}
	return result
}

// finalize lays out the paragraph with its final width, and positions its
// pieces, inline box fragments and atomic inlines.
func (p *paragraph) finalize() {
	if p.finalized {
		return
	}
	p.finalized = true

	width := p.node.layout.width
	p.flow(width, p.exclusions, false)

	type fragmentStart struct {
		x     float64
		first bool
	}
	var open []*inlineBox
	fragmentStarts := map[*inlineBox]fragmentStart{}
	containerWidth := width

	addFragment := func(b *inlineBox, line *inlineLine, right float64, last bool) {
		p.env.env.tick()
		start := fragmentStarts[b]
		style := b.style
		engine := p.engine(style, "", line.scale)
		ascent := engine.ascent(inlineStrut)
		descent := engine.descent(inlineStrut)
		baseline := line.top + line.baseline - p.boxShift(b)
		paddingTop := inlineToNumber(style.Get("paddingTop"), style, containerWidth)
		paddingBottom := inlineToNumber(style.Get("paddingBottom"), style, containerWidth)
		top := baseline - ascent - paddingTop - style.NumOr("borderTopWidth", 0)
		bottom := baseline + descent + paddingBottom + style.NumOr("borderBottomWidth", 0)
		b.fragments = append(b.fragments, &inlineBoxFragment{
			paragraph: p,
			left:      start.x,
			top:       top,
			width:     max(0, right-start.x),
			height:    bottom - top,
			first:     start.first,
			last:      last,
		})
	}

	var strut *fontEngine
	for lineIndex, line := range p.lines {
		lineStart := 0.0
		if len(line.words) > 0 && len(line.words[0].segments) > 0 {
			lineStart = line.words[0].segments[0].x
		}
		for _, b := range open {
			fragmentStarts[b] = fragmentStart{x: lineStart}
		}
		x := lineStart

		// Spaces at the end of the line hang after the edges of the boxes that
		// start or end there, which are moved before them.
		var lastWord *inlineWord
		lastText := math.MaxInt
		if len(line.words) > 0 {
			lastWord = line.words[len(line.words)-1]
			if line.trailing != 0 && line.trailing == line.trailing {
				lastText = len(lastWord.segments) - 1
				for lastText >= 0 {
					segment := lastWord.segments[lastText]
					if segment.item.kind == inlineText && segment.text != "" {
						break
					}
					lastText--
				}
			}
		}
		edge := func(word *inlineWord, index int) float64 {
			if word == lastWord && index > lastText {
				return word.segments[index].x - line.trailing
			}
			return word.segments[index].x
		}

		for _, word := range line.words {
			for index, segment := range word.segments {
				item := segment.item
				switch {
				case item.kind == inlineOpen:
					open = append(open, item.box)
					start := edge(word, index)
					if !item.continued {
						start += inlineToNumber(item.box.style.Get("marginLeft"), item.box.style, containerWidth)
					}
					fragmentStarts[item.box] = fragmentStart{x: start, first: !item.continued}
				case item.kind == inlineClose:
					end := edge(word, index) + segment.width
					if !item.continued {
						end -= inlineToNumber(item.box.style.Get("marginRight"), item.box.style, containerWidth)
					}
					addFragment(item.box, line, end, !item.continued)
					for i := len(open) - 1; i >= 0; i-- {
						if open[i] == item.box {
							open = slices.Delete(open, i, i+1)
							break
						}
					}
				case item.kind == inlineText && segment.text != "" && !segment.isTab():
					state := p.runState(item.run)
					state.pieces = append(state.pieces, inlinePiece{
						text:     segment.text,
						x:        segment.x,
						width:    segment.width,
						line:     lineIndex,
						baseline: line.top + line.baseline - state.shift,
					})
				case item.kind == inlineAtomic:
					atomic := p.layoutAtomic(item.atomic, width)
					if item.atomic.nodeWidth != width {
						p.computeAtomic(item.atomic, width)
					}
					if strut == nil {
						strut = p.engine(p.style, "", 1)
					}
					align := p.atomicAlignment(item.atomic, atomic, strut)
					var marginTop float64
					switch align.lineRelative {
					case "top":
						marginTop = line.top
					case "bottom":
						marginTop = line.top + line.height - atomic.marginBoxHeight
					default:
						marginTop = line.top + line.baseline - align.ascent
					}
					layout := &item.atomic.node.layout
					dx, dy := relativeOffset(open, width)
					layout.left = p.node.layout.left + segment.x + layout.margin.left + dx
					layout.top = p.node.layout.top + marginTop + layout.margin.top + dy
				}
				x = segment.x + segment.width
			}
		}

		// Boxes that continue on the next line.
		for _, b := range open {
			addFragment(b, line, x-line.trailing, false)
		}
	}
}

// boxShift returns the distance the baseline of an inline box is raised.
func (p *paragraph) boxShift(b *inlineBox) float64 {
	if p.boxShifts == nil {
		p.boxShifts = map[*inlineBox]float64{}
		for _, item := range p.items {
			if item.kind != inlineText {
				continue
			}
			// The shift of the box itself, without the boxes inside it.
			shift := 0.0
			parentStyle := p.style
			for _, runBox := range item.run.boxes {
				shift += inlineVerticalShift(runBox.style, parentStyle)
				parentStyle = runBox.style
				p.boxShifts[runBox] = shift
			}
		}
	}
	return p.boxShifts[b]
}

// inlineMergedPiece has the pieces of a line that are drawn together.
type inlineMergedPiece struct {
	inlinePiece
	texts []string
}

type inlineDecoration struct {
	left, right, top, ascender float64
	glyphBoxes                 []glyphBox
}

// renderRun draws the text of a run, with the offset of the container.
func (p *paragraph) renderRun(run *inlineTextRun, x, y float64) string {
	p.finalize()
	style := run.style
	state := p.runState(run)
	// Hidden text takes up space, but isn't drawn.
	if len(state.pieces) == 0 || style.Get("visibility") == "hidden" {
		return ""
	}

	inheritedStyle, id := run.inheritedStyle, run.id
	embedFont, debug, graphemeImages := p.env.embedFont, p.env.debug, p.env.graphemeImages
	isImage := state.measurer.isImage
	layout := &p.node.layout
	dx, dy := relativeOffset(run.boxes, layout.width)
	left := x + layout.left + dx
	top := y + layout.top + dy
	measure := state.measurer.style
	fontSize := measure.fontSize
	clipPathId, _ := inheritedStyle.Get("_inheritedClipPathId").(string)
	maskId := inheritedStyle.Get("_inheritedMaskId")
	fillColor := getTextFillColor(style)
	matrix := buildTransformedContainer(
		box{left: layout.left, top: layout.top, width: layout.width, height: layout.height},
		true,
		style,
	)

	transparentFill := textIsFullyTransparent(fillColor)
	filter := buildTextShadow(id, layout.width, layout.height, style, transparentFill)

	decorationLines := getDecorationLines(style)
	skipInk := textUsesSkipInk(style, decorationLines)
	thickness := getDecorationThickness(style)

	// The paths of synthetic bold glyphs, which are emboldened, are apart.
	var pathBuilder, boldPathBuilder, elements strings.Builder
	var decorations []*inlineDecoration

	// Pieces on the same line are drawn together, for kerning.
	var merged []*inlineMergedPiece
	for _, piece := range state.pieces {
		if len(merged) > 0 {
			last := merged[len(merged)-1]
			if last.line == piece.line && math.Abs(last.x+last.width-piece.x) < 1e-3 {
				last.texts = append(last.texts, piece.text)
				last.width += piece.width
				continue
			}
		}
		merged = append(merged, &inlineMergedPiece{piece, []string{piece.text}})
	}

	for _, piece := range merged {
		p.env.env.tick()
		text := strings.Join(piece.texts, "")
		// Lines fitted with `text-fit` are drawn at their scaled font size.
		scale := 1.0
		if piece.line < len(p.lines) {
			scale = p.lines[piece.line].scale
		}
		engine := p.runEngine(run, scale)
		pieceMeasure := measure
		pieceMeasure.fontSize = float64(fontSize * scale)
		pieceStyle := style
		if scale != 1 {
			pieceStyle = style.Clone()
			pieceStyle.Set("fontSize", pieceMeasure.fontSize)
		}
		baseline := top + piece.baseline
		ascender := engine.baseline(text)
		glyphTop := baseline - ascender
		var band *skipInkBand
		if skipInk {
			band = &skipInkBand{
				underlineY:  glyphTop + getUnderlineY(style, ascender, thickness),
				strokeWidth: thickness,
			}
		}

		var glyphBoxes []glyphBox
		pieceX := left + piece.x
		// Images of graphemes, e.g. emoji, are drawn as images.
		for _, part := range p.pieceParts(text, isImage) {
			p.env.env.tick()
			partIsImage := isImage(part)
			partWidth := pieceMeasure.fontSize
			if !partIsImage {
				partWidth = engine.measure(part, pieceMeasure)
			}
			if partIsImage || !embedFont {
				if partIsImage || jsTrim(part) != "" {
					args := textArgs{
						content:    part,
						filter:     filter,
						id:         id,
						left:       pieceX,
						top:        glyphTop,
						width:      partWidth,
						height:     engine.height(part),
						matrix:     matrix,
						clipPathId: clipPathId,
						debug:      debug,
					}
					if partIsImage {
						args.image = graphemeImages[part]
					} else {
						args.top = glyphTop + ascender
					}
					element, _ := buildText(args, pieceStyle)
					elements.WriteString(element)
				}
			} else {
				svg := engine.getSVG(part, glyphStyle{
					measureStyle: pieceMeasure,
					left:         pieceX,
					top:          snapToDevicePixels(baseline, p.env.pointScaleFactor),
				}, band)
				pathBuilder.WriteString(svg.path)
				pathBuilder.WriteByte(' ')
				boldPathBuilder.WriteString(svg.boldPath)
				if band != nil {
					glyphBoxes = append(glyphBoxes, svg.boxes...)
				}
			}
			// Widths include the letter spacing after each character.
			pieceX += partWidth
		}

		if len(decorationLines) > 0 {
			var last *inlineDecoration
			if len(decorations) > 0 {
				last = decorations[len(decorations)-1]
			}
			if last != nil && math.Abs(last.right-(left+piece.x)) < 1e-3 && last.top == glyphTop {
				last.right = left + piece.x + piece.width
				last.glyphBoxes = append(last.glyphBoxes, glyphBoxes...)
			} else {
				decorations = append(decorations, &inlineDecoration{
					left:       left + piece.x,
					right:      left + piece.x + piece.width,
					top:        glyphTop,
					ascender:   ascender,
					glyphBoxes: glyphBoxes,
				})
			}
		}
	}

	var decorationShape strings.Builder
	for _, decoration := range decorations {
		p.env.env.tick()
		decorationShape.WriteString(buildDecoration(decorationArgs{
			left:       decoration.left,
			top:        decoration.top,
			width:      decoration.right - decoration.left,
			ascender:   decoration.ascender,
			clipPathId: clipPathId,
			matrix:     matrix,
			glyphBoxes: decoration.glyphBoxes,
		}, style))
	}

	path, boldPath := pathBuilder.String(), boldPathBuilder.String()
	hasPath := path != "" || boldPath != ""
	strokeAttributes := getTextStrokeAttributes(style)
	shape := ""
	if hasPath && (!transparentFill || truthy(strokeAttributes.Get("stroke")) || filter != "") {
		fill := fillColor
		if filter != "" && transparentFill {
			fill = "black"
		}
		shape = buildGlyphPaths(
			path, boldPath,
			obj("fill", fill, "transform", orUndef(matrix)).Assign(strokeAttributes),
			getSyntheticBoldWidth(fontSize),
			id,
		)
	}
	// `--satori-long-shadow`, a Satori extension, is cast by the glyph
	// outlines, behind them.
	if hasPath {
		if longShadow := buildTextLongShadow(path+boldPath, fontSize, style, id); longShadow != "" {
			shape = xmlString("g", obj("transform", orUndef(matrix)), longShadow) + shape
		}
	}
	var mask any
	if truthy(maskId) {
		mask = textURL(str(maskId))
	}
	result := xmlString("g", obj("mask", mask, "clip-path", textURL(clipPathId)), shape) +
		elements.String() +
		decorationShape.String()
	result = textFiltered(filter, id, result)

	if textOpacity := style.NumOr("_textOpacity", 1); textOpacity < 1 {
		result = xmlString("g", obj("opacity", textOpacity), result)
	}

	// The text clips the background of an element with `background-clip:
	// text`.
	if clipText, _ := style.Get("_inheritedBackgroundClipTextPath").(*strRef); clipText != nil && hasPath {
		clipText.value += xmlString("path", obj(
			"d", path+boldPath,
			"transform", orUndef(matrix),
		), "")
	}
	return result
}

// pieceParts splits the text of a piece into images and the text between them,
// which is split into words when the font isn't embedded.
func (p *paragraph) pieceParts(text string, isImage func(string) bool) []string {
	hasImages := len(p.env.graphemeImages) > 0
	if !hasImages && p.env.embedFont {
		return []string{text}
	}
	words := segmentWords(text, "")
	if !hasImages {
		return words
	}
	// Images in words, e.g. consecutive keycaps, are drawn apart.
	var parts []string
	var run strings.Builder
	flush := func() {
		if run.Len() > 0 {
			parts = append(parts, run.String())
			run.Reset()
		}
	}
	for _, s := range words {
		for _, word := range splitImages(s, isImage) {
			if isImage(word) || !p.env.embedFont {
				flush()
				parts = append(parts, word)
			} else {
				run.WriteString(word)
			}
		}
	}
	flush()
	return parts
}

// inlineVerticalShift returns the distance `vertical-align` raises the baseline
// of an inline box, for values relative to the parent's baseline.
func inlineVerticalShift(style, parentStyle *Obj) float64 {
	parentFontSize := parentStyle.NumOr("fontSize", 16)
	switch align := style.Get("verticalAlign").(type) {
	case float64:
		return align
	case string:
		switch align {
		case "sub":
			return float64(-parentFontSize * 0.2)
		case "super":
			return float64(parentFontSize * 0.34)
		}
		// Values that start with a number.
		if rest := strings.TrimPrefix(align, "-"); rest != "" && (rest[0] == '.' || rest[0] >= '0' && rest[0] <= '9') {
			fontSize := style.NumOr("fontSize", 16)
			factor, ok := style.Num("lineHeight")
			if !ok {
				factor = 1.2
			}
			return inlineToNumber(align, style, float64(factor*fontSize))
		}
	}
	return 0
}

// inlineSplitWord splits a word into its graphemes, keeping the inline box
// boundaries.
func inlineSplitWord(word *inlineWord) []*inlineWord {
	var words []*inlineWord
	var current []*inlineSegment
	flush := func() {
		if len(current) > 0 {
			words = append(words, &inlineWord{segments: current, canBreakAfter: true})
			current = nil
		}
	}
	for _, segment := range word.segments {
		switch segment.item.kind {
		case inlineText:
			for _, grapheme := range segmentGraphemes(segment.text) {
				current = append(current, &inlineSegment{item: segment.item, text: grapheme})
				flush()
			}
		case inlineOpen:
			current = append(current, ptr(*segment))
		default:
			// Close markers and atomic inlines stay with the previous grapheme.
			if segment.item.kind == inlineClose && len(words) > 0 && len(current) == 0 {
				last := words[len(words)-1]
				last.segments = append(last.segments, ptr(*segment))
			} else {
				current = append(current, ptr(*segment))
				if segment.item.kind == inlineAtomic {
					flush()
				}
			}
		}
	}
	flush()
	if len(words) > 0 {
		words[0].forceBreak = word.forceBreak
		words[len(words)-1].canBreakAfter = word.canBreakAfter
	}
	return words
}

// inlineFindBaseline returns the baseline of the last line box in the normal
// flow of a node, relative to its top, if it has one.
func inlineFindBaseline(node *LayoutNode) *float64 {
	if node.lastBaseline != nil {
		return node.lastBaseline(node.layout.width)
	}
	for i := len(node.children) - 1; i >= 0; i-- {
		child := node.children[i]
		if child.style.position == "absolute" || child.style.display == "none" || child.style.display == "contents" {
			continue
		}
		if baseline := inlineFindBaseline(child); baseline != nil {
			return ptr(child.layout.top + *baseline)
		}
	}
	return nil
}

// buildInlineText lays out text in a block container. It's drawn by its
// paragraph, or by the text engine for paragraphs of the container's text only.
func buildInlineText(content string, context *layoutContext) *layoutIter {
	style := context.parentStyle
	run := &inlineTextRun{
		content:        content,
		style:          style,
		inheritedStyle: context.inheritedStyle,
		locale:         context.locale,
		id:             context.id,
	}
	p := context.inline.addText(run)
	if context.floats != nil && context.floats.found {
		p.nearFloats = true
	}

	iter := &layoutIter{}
	// Segments that are missing a font.
	engine := context.font.getEngine(style.NumOr("fontSize", 16), textLineHeight(style), style, context.locale)
	if context.canLoadAdditionalAssets {
		processed := processWhiteSpace(
			processTextTransform(content, style.Get("textTransform"), context.locale),
			style.Str("whiteSpace"),
		)
		iter.missing = getMissingSegments(context.env, processed.processedContent, engine, context.locale)
	}

	// A paragraph of the container's text only is laid out by the text engine,
	// which doesn't wrap text around floats.
	var delegate *layoutIter
	iter.prepare = func() {
		if p.isSimple() && p.simple.first == run && !p.nearFloats {
			delegated := *context
			delegated.parent = context.inline.container
			delegated.textNode = p.node
			delegated.blockParagraph = true
			delegate = buildTextNodes(p.text(), &delegated)
			p.simple.delegate = delegate
			delegate.prepare()
		}
	}

	iter.render = func(x, y float64) string {
		if p.simple != nil && p.simple.delegate != nil {
			if delegate != nil {
				return delegate.render(x, y)
			}
			return ""
		}
		return p.renderRun(run, x, y)
	}
	return iter
}
