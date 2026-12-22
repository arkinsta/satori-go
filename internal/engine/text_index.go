// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/index.ts.

package engine

import (
	"math"
	"slices"
	"sort"
	"strings"
)

// layoutIter is the async generator of layout.ts, text/index.ts and
// text/inline.ts, with a function for each step: creating it runs up to the
// first yield, prepare to the second, and render to the end.
type layoutIter struct {
	missing []missingSegment
	prepare func()
	render  func(x, y float64) string
}

type missingSegment struct{ word, locale string }

func textIsFullyTransparent(color any) bool {
	value := str(color)
	if value == "transparent" {
		return true
	}
	parsed := cssColorParse(value)
	return parsed != nil && parsed.alpha == 0
}

func textIsOpaqueWhite(color any) bool {
	if !truthy(color) {
		return false
	}
	parsed := cssColorParse(str(color))
	return parsed != nil && parsed.values == [3]float64{255, 255, 255}
}

// getMissingSegments returns the graphemes of a text that have no font.
func getMissingSegments(env *renderEnv, content string, engine *fontEngine, locale string) []missingSegment {
	var missing []missingSegment
	for _, grapheme := range segmentGraphemes(content) {
		env.tick()
		if grapheme != charTab && !engine.has(grapheme) {
			missing = append(missing, missingSegment{grapheme, locale})
		}
	}
	return missing
}

// textNumAt is list[i] for numbers, or NaN when it's undefined.
func textNumAt(list []float64, i int) float64 {
	if i < 0 || i >= len(list) {
		return math.NaN()
	}
	return list[i]
}

// textLineHeight returns the line height of a style for getEngine().
func textLineHeight(style *Obj) any {
	if lineHeight := style.Get("lineHeight"); lineHeight != nil {
		return lineHeight
	}
	return "normal"
}

// textExactPrefixes is how many prefixes of a text textLongestPrefix() measures
// one by one.
const textExactPrefixes = 1000

// textLongestPrefix returns how many of n graphemes to keep: those before the
// first one that exceeds. Every prefix has to be shaped, so with many graphemes
// it assumes that longer ones are wider, to not take quadratic time.
func textLongestPrefix(n int, exceeds func(count int) bool) int {
	for count := 1; count <= min(n, textExactPrefixes); count++ {
		if exceeds(count) {
			return count - 1
		}
	}
	if n <= textExactPrefixes {
		return n
	}
	return textExactPrefixes + sort.Search(n-textExactPrefixes, func(i int) bool {
		return exceeds(textExactPrefixes + i + 1)
	})
}

// textWord caches what the layout needs of a word, which doesn't depend on
// where it is.
type textWord struct {
	text       string
	hasTab     bool
	measured   bool
	width      float64 // without tabs only
	trimWidth  float64 // of the word without spaces at the end
	trimmed    bool    // whether it ends in spaces
	hasMetrics bool
	height     float64
	baseline   float64
	graphemes  []string
	pieces     []textWordPiece
}

type textWordPiece struct {
	text    string
	isImage bool
	isTab   bool
	width   float64
}

// textPiece is an item of wordPositionInLayout.
type textPiece struct {
	x, y, width float64
	line        int
	lineIndex   int
	isImage     bool
	// justifyShift is how far `justify` moves the piece, with bidi.
	justifyShift    float64
	hasJustifyShift bool
}

type textMeasurement struct {
	width, height               float64
	firstBaseline, lastBaseline *float64
}

type textLayout struct {
	context       *layoutContext
	env           *renderEnv
	style         *Obj // parentStyle
	embedFont     bool
	layoutScale   float64
	fontSize      float64
	lineHeight    any
	letterSpacing float64
	wordSpacing   float64
	textAlign     any
	textIndent    any
	processed     processedText
	isRTL         bool
	align         string
	needsBidi     bool
	engine        *fontEngine
	hasImages     bool
	measurer      *textMeasurer
	tabWidth      float64
	container     *LayoutNode
	textFit       *textFitValue

	words     []*textWord
	wordCache map[string]*textWord

	// The state of the last flow().
	lineWidths        []float64
	baselines         []float64
	lineHeights       []float64
	lineForcedBreaks  []bool
	lineScales        []float64 // nil when no line is scaled
	lastBaseline      *float64
	lineSegmentNumber []int
	texts             []string
	pieces            []textPiece // wordPositionInLayout
	// measuringMinContent is whether the min-content size is measured, see
	// canBreakWords().
	measuringMinContent bool

	measuredWidth, measuredHeight float64

	scaledEngines map[float64]*fontEngine
	measureCache  map[float64]*textMeasurement
	flowedWidth   float64 // NaN = undefined
}

// buildTextNodes lays out a text on its own.
func buildTextNodes(content string, context *layoutContext) *layoutIter {
	style := context.parentStyle
	t := &textLayout{
		context:       context,
		env:           context.env,
		style:         style,
		embedFont:     context.embedFont,
		layoutScale:   toLayoutScale(context.pointScaleFactor),
		fontSize:      style.NumOr("fontSize", 16),
		lineHeight:    textLineHeight(style),
		letterSpacing: style.NumOr("letterSpacing", 0),
		wordSpacing:   style.NumOr("wordSpacing", 0),
		textAlign:     style.Get("textAlign"),
		textIndent:    style.Get("textIndent"),
		wordCache:     map[string]*textWord{},
		flowedWidth:   math.NaN(),
	}

	t.processed = preprocessText(content, style, context.locale)

	checkValue(
		t.textAlign,
		obj(
			"left", true,
			"right", true,
			"center", true,
			"justify", true,
			// We don't have other writing modes yet.
			"start", true,
			"end", true,
		),
		true,
		"textAlign",
	)

	// Lines start at the right with `rtl`. Their pieces are reordered with the
	// bidi algorithm with `rtl`, or when they have right-to-left text, see
	// reorderLines().
	t.isRTL = style.Get("direction") == "rtl"
	t.align = resolveTextAlign(t.textAlign, style.Get("direction"))
	t.needsBidi = t.isRTL || hasRTL(t.processed.processedContent)

	// Like the anonymous flex item around text in CSS, or the paragraph of a
	// block container.
	t.container = context.textNode
	if t.container == nil {
		layoutStyle := LayoutStyle{flexShrink: ptr(1.0)}
		if context.legacy.MinSizeZero {
			layoutStyle.minWidth = 0.0
			layoutStyle.minHeight = 0.0
		}
		t.container = newLayoutNode(layoutStyle)
		context.parent.insertChild(t.container)
	}

	// Get the correct font according to the container style.
	// https://www.w3.org/TR/CSS2/visudet.html
	t.engine = context.font.getEngine(t.fontSize, t.lineHeight, style, context.locale)

	iter := &layoutIter{}

	// Segments that are missing a font.
	if context.canLoadAdditionalAssets {
		iter.missing = getMissingSegments(t.env, t.processed.processedContent, t.engine, context.locale)
	}

	iter.prepare = func() { t.prepare(len(iter.missing) > 0) }
	iter.render = t.render
	return iter
}

// prepare is the part of the generator between the first and second yield.
func (t *textLayout) prepare(reload bool) {
	context, style := t.context, t.style
	if reload {
		// Reload the engine with additional fonts.
		t.engine = context.font.getEngine(t.fontSize, t.lineHeight, style, context.locale)
	}

	t.hasImages = len(context.graphemeImages) > 0
	t.measurer = newTextMeasurer(t.engine, context.graphemeImages, textMeasureStyle(style, t.fontSize))
	t.tabWidth = getTabWidth(style, t.measurer.measureGrapheme(charSpace))
	t.textFit = parseTextFit(style.Get("textFit"))

	t.words = make([]*textWord, len(t.processed.words))
	for i, word := range t.processed.words {
		t.words[i] = t.word(word)
	}

	t.measureCache = map[float64]*textMeasurement{}
	t.container.measure = func(width, _ float64, _ []floatExclusion, minContent bool) measureResult {
		m := t.measure(width, minContent)
		return measureResult{
			width:         m.width,
			height:        m.height,
			firstBaseline: m.firstBaseline,
			lastBaseline:  m.lastBaseline,
		}
	}
	t.container.lastBaseline = func(width float64) *float64 {
		return t.measure(width, false).lastBaseline
	}
}

// getIndent returns the indent of the first line, at its start. Percentages are
// of the width the text is laid out in, and of 0 for its max-content size.
func (t *textLayout) getIndent(width float64) float64 {
	indent := math.NaN()
	switch value := t.textIndent.(type) {
	case string:
		if n := lengthToNumber(value, t.fontSize, width, t.style, true); n != nil {
			indent = *n
		}
	case float64:
		indent = value
	}
	if !isFinite(indent) {
		return 0
	}
	return indent
}

func (t *textLayout) word(text string) *textWord {
	w := t.wordCache[text]
	if w == nil {
		w = &textWord{text: text, hasTab: strings.Contains(text, charTab)}
		t.wordCache[text] = w
	}
	return w
}

func (t *textLayout) tabAdvance(x float64, count int) float64 {
	return getTabAdvance(x, count, t.tabWidth, t.measurer.measureGrapheme(charSpace))
}

// calc returns the width of a word, and of the spaces at its end.
func (t *textLayout) calc(w *textWord, currentWidth float64) (originWidth, endingSpacesWidth float64) {
	if w.text == "" {
		return 0, 0
	}
	if w.hasTab {
		// Tabs move to the next tab stop, from the start of the line.
		x := currentWidth
		for rest := w.text; rest != ""; {
			end := strings.IndexByte(rest, '\t')
			if end == 0 {
				end = len(rest) - len(strings.TrimLeft(rest, charTab))
				x += t.tabAdvance(x, end)
			} else {
				if end < 0 {
					end = len(rest)
				}
				x += t.measurer.measureText(rest[:end])
			}
			rest = rest[end:]
		}
		originWidth = x - currentWidth
	}
	if !w.measured {
		w.measured = true
		if !w.hasTab {
			w.width = t.measurer.measureText(w.text)
		}
		if trimmed := textTrimEnd(w.text); trimmed != w.text {
			w.trimmed = true
			w.trimWidth = t.measurer.measureText(trimmed)
		}
	}
	if !w.hasTab {
		originWidth = w.width
	}
	afterTrimEndWidth := originWidth
	if w.trimmed {
		afterTrimEndWidth = w.trimWidth
	}
	return originWidth, originWidth - afterTrimEndWidth
}

// metrics returns the rounded height and baseline of a word.
func (t *textLayout) metrics(w *textWord) (height, baseline float64) {
	if !w.hasMetrics {
		w.hasMetrics = true
		w.height = roundToLayout(t.engine.height(w.text), t.layoutScale)
		w.baseline = roundToLayout(t.engine.baseline(w.text), t.layoutScale)
	}
	return w.height, w.baseline
}

// wordPieces returns the parts of a word that are positioned on their own.
func (t *textLayout) wordPieces(w *textWord) []textWordPiece {
	if w.pieces != nil {
		return w.pieces
	}
	texts := segmentWords(w.text, "")
	// Images in words, e.g. consecutive keycaps, are drawn apart.
	if t.hasImages {
		var parts []string
		for _, s := range texts {
			parts = append(parts, splitImages(s, t.measurer.isImage)...)
		}
		texts = parts
	}
	// Parts of words in different directions are reordered separately.
	if t.needsBidi {
		var parts []string
		for _, s := range texts {
			parts = append(parts, splitByDirection(s)...)
		}
		texts = parts
	}

	w.pieces = make([]textWordPiece, len(texts))
	for i, text := range texts {
		piece := textWordPiece{text: text}
		switch {
		case t.measurer.isImage(text):
			piece.width = t.fontSize
			piece.isImage = true
		case strings.HasPrefix(text, charTab):
			piece.isTab = true
		case !t.embedFont && textIsLong(text):
			// When embedFont is false, use measureText for multi-character strings
			// to ensure consistency with how currentWidth is accumulated (sum of
			// grapheme widths). measureGrapheme uses getAdvanceWidth which includes
			// kerning, causing position mismatches between consecutive <text> elements.
			piece.width = t.measurer.measureText(text)
		default:
			piece.width = t.measurer.measureGrapheme(text)
		}
		w.pieces[i] = piece
	}
	return w.pieces
}

func (t *textLayout) pushLine(width, baseline, height float64, forcedBreak bool) {
	t.lineWidths = append(t.lineWidths, width)
	t.baselines = append(t.baselines, baseline)
	t.lineHeights = append(t.lineHeights, height)
	t.lineForcedBreaks = append(t.lineForcedBreaks, forcedBreak)
}

// flow computes the text layout with the given container width.
func (t *textLayout) flow(width float64) (maxWidth, height float64) {
	lines := 0
	lineIndex := -1
	currentWidth := 0.0
	currentLineHeight := 0.0
	currentBaselineOffset := 0.0

	t.lineWidths = t.lineWidths[:0]
	t.baselines = t.baselines[:0]
	t.lineHeights = t.lineHeights[:0]
	t.lineForcedBreaks = t.lineForcedBreaks[:0]
	t.lineScales = nil
	t.lineSegmentNumber = append(t.lineSegmentNumber[:0], 0)
	t.texts = t.texts[:0]
	t.pieces = t.pieces[:0]

	// The first line is shorter by the indent. Tab stops are from the start
	// of the container, before the indent.
	indent := t.getIndent(width)
	lineIndent := func() float64 {
		if lines == 0 {
			return indent
		}
		return 0
	}

	allowBreakWord := t.processed.allowBreakWord
	if t.measuringMinContent {
		allowBreakWord = t.processed.allowBreakWordInMinContent
	}
	allowedToJustify := t.textAlign == "justify"

	// We naively implement the width calculation without proper kerning.
	prevLineEndingSpacesWidth := 0.0
	// The words are t.words, but a broken word is replaced by its graphemes:
	// next is the index of the next one of t.words, after the ones in broken.
	// The first grapheme is after a forced break if the word is.
	next := 0
	var broken []string
	brokenForceBreak := false
	for i := 0; float64(lines) < t.processed.lineLimit; {
		t.env.tick()
		var word *textWord
		forceBreak := false
		isBroken := len(broken) > 0
		if isBroken {
			word = t.word(broken[0])
			forceBreak = brokenForceBreak
		} else if next < len(t.words) {
			word = t.words[next]
			forceBreak = processorBreakAt(t.processed.requiredBreaks, next)
		} else {
			break
		}

		w, lineEndingSpacesWidth := t.calc(word, currentWidth+lineIndent())

		// When starting a new line from an empty line, we should push one extra
		// line height.
		if forceBreak && currentLineHeight == 0 {
			currentLineHeight = t.engine.height(word.text)
		}

		// When determining whether a line break is necessary, the width of the
		// trailing spaces is not included in the calculation, as the end boundary
		// can be closely adjacent to the last non-space character.
		// e.g.
		// 'aaa bbb ccc'
		// When the break line happens at the end of the `bbb`, what we see looks like this
		// |aaa bbb|
		// |ccc    |
		willWrap := i > 0 &&
			currentWidth+w > width-lineIndent()+lineEndingSpacesWidth &&
			t.processed.allowSoftWrap

		// Need to break the word if:
		// - we have break-word
		// - the word is wider than the container width
		// - the word will be put at the beginning of the line
		// A single grapheme can't be broken, even if it's wider than the
		// container, e.g. when measuring the min-content width.
		needToBreakWord := allowBreakWord && !isBroken &&
			w > width-lineIndent() &&
			(currentWidth == 0 || willWrap || forceBreak)

		if needToBreakWord {
			if word.graphemes == nil {
				word.graphemes = segmentGraphemes(word.text)
			}
			if len(word.graphemes) > 1 {
				// Break the word into multiple segments and continue the loop.
				broken = word.graphemes
				brokenForceBreak = forceBreak
				next++
				if currentWidth > 0 {
					// Start a new line, spaces can be ignored.
					t.pushLine(currentWidth-prevLineEndingSpacesWidth, currentBaselineOffset, currentLineHeight, false)
					lines++
					height += currentLineHeight
					currentWidth = 0
					currentLineHeight = 0
					currentBaselineOffset = 0
					t.lineSegmentNumber = append(t.lineSegmentNumber, 1)
					lineIndex = -1
				}
				prevLineEndingSpacesWidth = lineEndingSpacesWidth
				continue
			}
		}
		if forceBreak || willWrap {
			// Start a new line, spaces can be ignored.
			if t.processed.shouldCollapseTabsAndSpaces && word.text == charSpace {
				w = 0
			} else if word.hasTab {
				w, _ = t.calc(word, 0)
			}

			t.pushLine(currentWidth-prevLineEndingSpacesWidth, currentBaselineOffset, currentLineHeight, forceBreak)
			lines++
			height += currentLineHeight
			currentWidth = w
			currentLineHeight = 0
			currentBaselineOffset = 0
			if w != 0 && w == w {
				currentLineHeight, currentBaselineOffset = t.metrics(word)
			}
			t.lineSegmentNumber = append(t.lineSegmentNumber, 1)
			lineIndex = -1

			// If it's naturally broken, we update the max width.
			// Since if there are multiple lines, the width should fit the
			// container.
			if !forceBreak {
				maxWidth = max(maxWidth, width)
			}
		} else {
			// It fits into the current line.
			currentWidth += w
			glyphHeight, baseline := t.metrics(word)
			if glyphHeight > currentLineHeight {
				// Use the baseline of the highest segment as the baseline of the line.
				currentLineHeight = glyphHeight
				currentBaselineOffset = baseline
			}
			if allowedToJustify {
				t.lineSegmentNumber[len(t.lineSegmentNumber)-1]++
			}
		}

		if allowedToJustify {
			lineIndex++
		}

		maxWidth = max(maxWidth, currentWidth+lineIndent())

		x := currentWidth - w

		if w == 0 {
			t.pieces = append(t.pieces, textPiece{y: height, x: x, line: lines, lineIndex: lineIndex})
		} else {
			for _, piece := range t.wordPieces(word) {
				pieceWidth := piece.width
				if piece.isTab {
					pieceWidth = t.tabAdvance(x+lineIndent(), len(piece.text))
				}

				t.texts = append(t.texts, piece.text)
				t.pieces = append(t.pieces, textPiece{
					y:         height,
					x:         x,
					width:     pieceWidth,
					line:      lines,
					lineIndex: lineIndex,
					isImage:   piece.isImage,
				})

				// Widths include the letter spacing after each character, so they
				// add up to the width of the word.
				x += pieceWidth
			}
		}

		i++
		if isBroken {
			broken = broken[1:]
			brokenForceBreak = false
		} else {
			next++
		}
		prevLineEndingSpacesWidth = lineEndingSpacesWidth
	}

	if currentWidth != 0 && currentWidth == currentWidth {
		added := 0.0
		if float64(lines) < t.processed.lineLimit {
			added = currentLineHeight
		}
		height += added
		lines++
		t.pushLine(currentWidth, currentBaselineOffset, added, false)
		t.lastBaseline = ptr(height - currentLineHeight + currentBaselineOffset)
	} else if lines > 0 {
		t.lastBaseline = ptr(height)
	} else {
		t.lastBaseline = nil
	}

	return maxWidth, height
}

// lastLineWords counts the words on the last line.
func (t *textLayout) lastLineWords() int {
	last := len(t.lineWidths) - 1
	count := 0
	for j := min(len(t.texts), len(t.pieces)) - 1; j >= 0 && t.pieces[j].line >= last; j-- {
		if t.pieces[j].line == last && jsTrim(t.texts[j]) != "" {
			count++
		}
	}
	return count
}

func (t *textLayout) wrapText(containerWidth float64) (measuredWidth, height float64) {
	width, height := t.flow(containerWidth)

	switch t.style.Get("textWrap") {
	case "balance":
		// When doing `text-wrap: balance`, we reflow the text multiple times
		// using binary search to find the best width.
		// https://www.w3.org/TR/css-text-4/#valdef-text-wrap-balance
		if len(t.lineWidths) > 1 && len(t.lineWidths) <= maxBalancedLines {
			lineCount := len(t.lineWidths)
			l := width / 2
			r := width
			for l+1 < r {
				m := (l + r) / 2
				if m <= l || m >= r {
					break
				}
				if _, mHeight := t.flow(m); mHeight > height {
					l = m
				} else {
					r = m
				}
			}
			// Like Chrome, the lines are as even as possible, see
			// pickBalancedLimit().
			limit := pickBalancedLimit(r, width, func(candidate float64) []float64 {
				t.flow(candidate)
				if len(t.lineWidths) == lineCount {
					return slices.Clone(t.lineWidths)
				}
				return nil
			})
			// The lines are balanced, but like in browsers, the size of the text
			// doesn't change.
			t.flow(limit)
		}

	case "pretty":
		// With `text-wrap: pretty`, like in Chrome, the last line doesn't have a
		// single word if the lines can be narrower without adding a line: they
		// are as wide as possible with at least two words on the last line. Like
		// with `balance`, the size of the text doesn't change.
		// https://www.w3.org/TR/css-text-4/#valdef-text-wrap-pretty
		if len(t.lineWidths) > 1 && t.lastLineWords() == 1 {
			lineCount := len(t.lineWidths)
			l := width / 2
			r := width
			best := width
			for r-l > 0.5 {
				// Narrower lines move words to the last line, until they add one.
				m := (l + r) / 2
				if m <= l || m >= r {
					break
				}
				t.flow(m)
				sameLines, lastWords := len(t.lineWidths) == lineCount, t.lastLineWords()
				if sameLines && lastWords > 1 {
					best = m
				}
				if sameLines && lastWords == 1 {
					r = m
				} else {
					l = m
				}
			}
			t.flow(best)
		}
	}

	measuredWidth = roundUpToLayout(width, t.layoutScale, 0)
	t.measuredWidth, t.measuredHeight = measuredWidth, height
	return measuredWidth, height
}

// textSpacing returns the letter and word spacing in a text, which `text-fit`
// doesn't scale.
func textSpacing(text string, letterSpacing, wordSpacing float64) float64 {
	spacing := 0.0
	for _, char := range segmentGraphemes(text) {
		spacing += letterSpacing
		if char == charSpace {
			spacing += wordSpacing
		}
	}
	return spacing
}

func (t *textLayout) textAt(i int) string {
	if i < len(t.texts) {
		return t.texts[i]
	}
	return ""
}

// fitLines scales the font size of each line with `text-fit` (CSS Text Level
// 5), after the lines are broken at the computed one, so its contents fill the
// line box.
func (t *textLayout) fitLines(containerWidth, sizeWidth, sizeHeight float64) (width, height float64) {
	if t.textFit == nil || t.measuringMinContent || !isFinite(containerWidth) || containerWidth <= 0 || len(t.lineWidths) == 0 {
		return sizeWidth, sizeHeight
	}
	indent := t.getIndent(containerWidth)
	// The pieces of each line, and which of them are trailing white space.
	pieces := make([][]int, len(t.lineWidths))
	for i, piece := range t.pieces {
		if piece.line < len(pieces) {
			pieces[piece.line] = append(pieces[piece.line], i)
		}
	}
	trailing := make([]bool, len(t.pieces))
	for _, line := range pieces {
		for k := len(line) - 1; k >= 0; k-- {
			i := line[k]
			if jsTrim(t.textAt(i)) != "" || t.pieces[i].isImage {
				break
			}
			trailing[i] = true
		}
	}
	// Fixed letter and word spacing, tabs and the indent aren't scaled.
	fixed := make([]float64, len(t.pieces))
	for _, line := range pieces {
		for _, i := range line {
			t.env.tick()
			layout := &t.pieces[i]
			text := t.textAt(i)
			switch {
			case layout.isImage:
			case strings.HasPrefix(text, charTab):
				fixed[i] = layout.width
			default:
				fixed[i] = min(layout.width, textSpacing(text, t.letterSpacing, t.wordSpacing))
			}
		}
	}
	data := make([]fitLine, len(pieces))
	for l, line := range pieces {
		scalable := 0.0
		used := 0.0
		for _, i := range line {
			if trailing[i] {
				continue
			}
			layout := &t.pieces[i]
			scalable += layout.width - fixed[i]
			used = max(used, layout.x+layout.width)
		}
		lineBox := containerWidth
		if l == 0 {
			lineBox -= indent
		}
		data[l] = fitLine{
			scalable: scalable,
			// A little less than the exact factor, so rounding doesn't overflow.
			remaining:   lineBox - used - 0.01,
			forcedBreak: t.lineForcedBreaks[l],
		}
	}
	scales := getLineScales(t.textFit, data)
	if len(scales) < len(pieces) || textIsUnscaled(scales) {
		return sizeWidth, sizeHeight
	}

	// Place the pieces of each line again at their scaled widths, and the
	// lines at their scaled heights.
	top := 0.0
	maxWidth := 0.0
	tops := make([]float64, len(pieces))
	for l, line := range pieces {
		scale := scales[l]
		tops[l] = top
		x := 0.0
		right := 0.0
		for _, i := range line {
			layout := &t.pieces[i]
			layout.x = x
			layout.width = float64((layout.width-fixed[i])*scale) + fixed[i]
			x += layout.width
			if !trailing[i] {
				right = x
			}
			// Also of empty pieces at forced breaks.
			layout.y = tops[l]
		}
		t.lineWidths[l] = right
		if l == 0 {
			maxWidth = max(maxWidth, right+indent)
		} else {
			maxWidth = max(maxWidth, right)
		}
		t.baselines[l] = roundToLayout(float64(t.baselines[l]*scale), t.layoutScale)
		t.lineHeights[l] = roundToLayout(float64(t.lineHeights[l]*scale), t.layoutScale)
		top += t.lineHeights[l]
	}
	last := len(t.lineWidths) - 1
	t.lastBaseline = ptr(tops[last] + t.baselines[last])
	t.lineScales = scales
	width = roundUpToLayout(max(maxWidth, min(sizeWidth, containerWidth)), t.layoutScale, 0)
	t.measuredWidth, t.measuredHeight = width, top
	return width, top
}

// textIsUnscaled returns whether no line is scaled by `text-fit`.
func textIsUnscaled(scales []float64) bool {
	for _, scale := range scales {
		if !(math.Abs(scale-1) < 1e-6) {
			return false
		}
	}
	return true
}

func (t *textLayout) layoutText(containerWidth float64) (width, height float64) {
	width, height = t.wrapText(containerWidth)
	return t.fitLines(containerWidth, width, height)
}

// engineAt returns the engine at the scaled font size of a fitted line.
func (t *textLayout) engineAt(scale float64) *fontEngine {
	if scale == 1 {
		return t.engine
	}
	engine := t.scaledEngines[scale]
	if engine == nil {
		if t.scaledEngines == nil {
			t.scaledEngines = map[float64]*fontEngine{}
		}
		engine = t.context.font.getEngine(float64(t.fontSize*scale), t.lineHeight, t.style, t.context.locale)
		t.scaledEngines[scale] = engine
	}
	return engine
}

// measure returns the size with a width. The layout engine measures the text
// several times, often with the same width. The size only depends on the width,
// so it's cached. flowedWidth is the width that the line state, e.g. lineWidths,
// was computed for.
func (t *textLayout) measure(containerWidth float64, minContent bool) *textMeasurement {
	// The min-content size may break fewer words than a width of 0.
	key := containerWidth
	if minContent {
		key = -1
	}
	if cached := t.measureCache[key]; cached != nil {
		return cached
	}
	t.measuringMinContent = minContent
	m := &textMeasurement{}
	m.width, m.height = t.layoutText(containerWidth)
	m.lastBaseline = t.lastBaseline
	// The first line starts at the top. Without baselines, the layout would
	// align the text by its bottom, e.g. with `alignItems: baseline`.
	if len(t.baselines) > 0 {
		m.firstBaseline = ptr(t.baselines[0])
	}
	t.measuringMinContent = false
	t.flowedWidth = containerWidth
	if minContent {
		t.flowedWidth = math.NaN()
	}
	if key == key {
		t.measureCache[key] = m
	}
	return m
}

// textEllipsis is how the line that ends in an ellipsis is cut, with bidi.
type textEllipsis struct {
	line   int
	hidden map[int]bool
	// truncated is the index of the piece that's truncated, or -1.
	truncated     int
	truncatedText string
	truncatedLeft float64
	text          string
	width         float64
	end, left     float64
}

type textDecorationLine struct {
	left, top, ascender, width float64
	glyphBoxes                 []glyphBox
}

// textRenderer is the state of render().
type textRenderer struct {
	*textLayout
	containerWidth            float64
	textIndent                float64
	parentContainerInnerWidth float64
	levels                    []int // nil without bidi
}

// reorderLines positions the pieces of each line by their bidi levels, which are
// also the directions they're shaped in. Lines are from the right with `rtl`.
func (t *textRenderer) reorderLines() []int {
	baseLevel := 0
	if t.isRTL {
		baseLevel = 1
	}
	classes := make([]string, len(t.pieces))
	for i := range classes {
		classes[i] = getBidiClass(t.textAt(i))
	}
	pieceLevels := resolveLevels(classes, baseLevel)
	for start := 0; start < len(t.pieces); {
		t.env.tick()
		line := t.pieces[start].line
		end := start + 1
		for end < len(t.pieces) && t.pieces[end].line == line {
			end++
		}
		pieces := t.pieces[start:end]

		// L1: spaces at the end of a line have the base level.
		for i := end - 1; i >= start && jsTrim(t.textAt(i)) == ""; i-- {
			pieceLevels[i] = baseLevel
		}
		lineWidth := 0.0
		if line < len(t.lineWidths) {
			lineWidth = t.lineWidths[line]
		}
		positions := make([]bidiPiece, len(pieces))
		for i := range pieces {
			positions[i] = bidiPiece{x: pieces[i].x, width: pieces[i].width}
		}
		for i, left := range reorderLine(positions, pieceLevels[start:end], lineWidth) {
			pieces[i].x = left
		}

		// Justified lines are widened between pieces of different words, from
		// the left.
		if t.align == "justify" && line < len(t.lineWidths)-1 {
			order := make([]int, len(pieces))
			for i := range order {
				order[i] = i
			}
			slices.SortStableFunc(order, func(a, b int) int {
				return textCompare(pieces[a].x, pieces[b].x)
			})
			isGap := func(k int) bool {
				return k > 0 && pieces[order[k]].lineIndex != pieces[order[k-1]].lineIndex
			}
			gaps := 0
			for k := range order {
				if isGap(k) {
					gaps++
				}
			}
			remainingWidth := t.containerWidth - t.lineWidths[line]
			if line == 0 {
				remainingWidth -= t.textIndent
			}
			gutter := 0.0
			if gaps > 0 {
				gutter = remainingWidth / float64(gaps)
			}
			count := 0
			for k, index := range order {
				if isGap(k) {
					count++
				}
				pieces[index].justifyShift = float64(gutter * float64(count))
				pieces[index].hasJustifyShift = true
			}
		}
		start = end
	}
	return pieceLevels
}

// textCompare compares numbers by their difference, for sorting.
func textCompare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

type placedPiece struct {
	leftOffset, lineLeft float64
	extendedWidth        bool
}

// placePiece returns where a piece is drawn in the container, after its line is
// indented and aligned, and the left of its line. The first line is aligned
// beside its indent.
func (t *textRenderer) placePiece(layout *textPiece) placedPiece {
	line := layout.line
	indent := 0.0
	if line == 0 {
		indent = t.textIndent
	}
	remainingWidth := t.containerWidth - textNumAt(t.lineWidths, line) - indent
	isJustified := t.align == "justify" && line < len(t.lineWidths)-1

	if t.isRTL {
		// Lines are aligned even when the container is as wide as their text,
		// so they're at the right of a wider container. The indent is on the
		// right. The last line of justified text is aligned to the start.
		lineLeft := 0.0
		if t.align == "right" || (t.align == "justify" && !isJustified) {
			lineLeft = remainingWidth
		} else if t.align == "center" {
			lineLeft = remainingWidth / 2
		}
		leftOffset := layout.x + lineLeft
		if isJustified {
			leftOffset += layout.justifyShift
		}
		if t.embedFont {
			leftOffset = jsRound(leftOffset)
			lineLeft = jsRound(lineLeft)
		}
		return placedPiece{leftOffset, lineLeft, isJustified}
	}

	leftOffset := layout.x
	lineLeft := indent
	extendedWidth := false
	if indent != 0 {
		leftOffset += indent
	}
	if len(t.lineWidths) > 1 || (t.context.blockParagraph && (t.align == "right" || t.align == "center")) {
		// A flex item around text is as wide as a single line, but a paragraph
		// of a block container fills its width.
		if t.align == "right" {
			leftOffset += remainingWidth
			lineLeft += remainingWidth
		} else if t.align == "center" {
			leftOffset += remainingWidth / 2
			lineLeft += remainingWidth / 2
		} else if isJustified {
			if layout.hasJustifyShift {
				leftOffset += layout.justifyShift
			} else {
				gutter := 0.0
				if line < len(t.lineSegmentNumber) && t.lineSegmentNumber[line] > 1 {
					gutter = remainingWidth / float64(t.lineSegmentNumber[line]-1)
				}
				leftOffset += float64(gutter * float64(layout.lineIndex))
			}
			extendedWidth = true
		}

		// Only round for embedded fonts (paths benefit from pixel alignment).
		// For non-embedded fonts (<text> elements), keep fractional positions
		// to maintain consistent spacing between consecutive elements.
		if t.embedFont {
			leftOffset = jsRound(leftOffset)
			lineLeft = jsRound(lineLeft)
		}
	}
	return placedPiece{leftOffset, lineLeft, extendedWidth}
}

// ellipsisThatFits returns the ellipsis at the end of the last line, and its
// width.
func (t *textRenderer) ellipsisThatFits() (string, float64) {
	text := t.processed.blockEllipsis
	width := t.measurer.measureGrapheme(text)
	if width > t.parentContainerInnerWidth {
		text = charHorizontalEllipsis
		width = t.measurer.measureGrapheme(text)
	}
	return text, width
}

// planEllipsis cuts the line that ends in an ellipsis with bidi, in visual
// order: the pieces past its end edge, on the right or on the left with `rtl`,
// are hidden, and the ellipsis is drawn after the others.
// https://drafts.csswg.org/css-overflow/#text-overflow
func (t *textRenderer) planEllipsis(lineNumber float64) *textEllipsis {
	line := int(lineNumber)
	if lineNumber < 0 || float64(line) != lineNumber ||
		line >= len(t.lineWidths) ||
		(line == len(t.lineWidths)-1 && t.lineWidths[line] <= t.parentContainerInnerWidth) {
		return nil
	}
	plan := &textEllipsis{line: line, hidden: map[int]bool{}, truncated: -1}
	plan.text, plan.width = t.ellipsisThatFits()

	// Distances from the start edge of the container.
	limit := t.parentContainerInnerWidth - plan.width
	type linePiece struct {
		index            int
		left, width, pos float64
	}
	var pieces []linePiece
	for i := range t.pieces {
		layout := &t.pieces[i]
		if layout.line != line {
			continue
		}
		left := t.placePiece(layout).leftOffset
		near := left
		if t.isRTL {
			near = t.containerWidth - left - layout.width
		}
		pieces = append(pieces, linePiece{i, left, layout.width, near})
	}
	slices.SortStableFunc(pieces, func(a, b linePiece) int { return textCompare(a.pos, b.pos) })

	// The edge of the text that's kept, without spaces, on the side of the
	// end edge.
	hasEnd := false
	for _, piece := range pieces {
		pieceText := t.textAt(piece.index)
		if len(plan.hidden) > 0 || plan.truncated >= 0 {
			plan.hidden[piece.index] = true
		} else if piece.pos+piece.width <= limit {
			if jsTrim(pieceText) != "" {
				hasEnd = true
				plan.end = piece.left
				if !t.isRTL {
					plan.end = piece.left + piece.width
				}
			}
		} else {
			// The graphemes of the piece on the side of the start edge are kept,
			// which is its start if it's in the direction of the line. Like in
			// browsers, the first one of the line is always kept.
			keepsStart := (t.levels[piece.index]%2 == 1) == t.isRTL
			trimmed := jsTrim(pieceText)
			graphemes := segmentGraphemes(trimmed)
			ends := make([]int, len(graphemes)+1)
			for i := range graphemes {
				grapheme := graphemes[i]
				if !keepsStart {
					grapheme = graphemes[len(graphemes)-1-i]
				}
				ends[i+1] = ends[i] + len(grapheme)
			}
			keep := func(count int) string {
				if keepsStart {
					return trimmed[:ends[count]]
				}
				return trimmed[len(trimmed)-ends[count]:]
			}
			count := textLongestPrefix(len(graphemes), func(count int) bool {
				return (count > 1 || hasEnd) && piece.pos+t.measurePart(keep(count)) > limit
			})
			if count > 0 {
				kept := keep(count)
				keptWidth := t.measurePart(kept)
				keptLeft := piece.left
				if t.isRTL {
					keptLeft = piece.left + piece.width - keptWidth
				}
				if t.embedFont {
					keptLeft = jsRound(keptLeft)
				}
				plan.truncated, plan.truncatedText, plan.truncatedLeft = piece.index, kept, keptLeft
				hasEnd = true
				plan.end = keptLeft
				if !t.isRTL {
					plan.end = keptLeft + keptWidth
				}
			} else {
				plan.hidden[piece.index] = true
			}
		}
	}
	if !hasEnd && t.isRTL {
		plan.end = t.containerWidth
	}
	plan.left = plan.end
	if t.isRTL {
		plan.left = plan.end - plan.width
	}
	return plan
}

// measurePart measures a part of a word like an array of one grapheme, without
// caching its width, as many parts may be measured.
func (t *textLayout) measurePart(text string) float64 {
	t.env.tick()
	if text == "" {
		return 0
	}
	if t.measurer.isImage(text) {
		return t.fontSize
	}
	if width, ok := t.measurer.cache[text]; ok {
		return width
	}
	return t.engine.measure(text, t.measurer.style)
}

// textUsesSkipInk returns whether underlines skip the glyphs of a text.
func textUsesSkipInk(style *Obj, decorationLines []string) bool {
	return slices.Contains(decorationLines, "underline") && style.Get("textDecorationSkipInk") != "none"
}

// render is the part of the generator after the second yield.
func (l *textLayout) render(x, y float64) string {
	context, style := l.context, l.style
	parent := context.parent
	inheritedStyle := context.inheritedStyle
	id, debug, embedFont := context.id, context.debug, l.embedFont
	pointScaleFactor := context.pointScaleFactor

	clipPathId, _ := inheritedStyle.Get("_inheritedClipPathId").(string)
	overflowMaskId := inheritedStyle.Get("_inheritedMaskId")
	fillColor := getTextFillColor(style)

	containerLeft, containerTop := l.container.layout.left, l.container.layout.top
	containerWidth, containerHeight := l.container.layout.width, l.container.layout.height

	// The layout engine may have measured the text with other widths last, so
	// lay it out again with the final width.
	if l.flowedWidth != containerWidth {
		l.layoutText(containerWidth)
	}

	t := &textRenderer{
		textLayout:                l,
		containerWidth:            containerWidth,
		textIndent:                l.getIndent(containerWidth),
		parentContainerInnerWidth: parent.contentWidth(),
	}
	if t.needsBidi {
		t.levels = t.reorderLines()
	}

	lineLimit := t.processed.lineLimit
	hasLineLimit := !math.IsInf(lineLimit, 1)
	var ellipsisPlan *textEllipsis
	if t.needsBidi && hasLineLimit {
		ellipsisPlan = t.planEllipsis(lineLimit - 1)
	}

	// Attach offset to the current node.
	left := x + containerLeft
	top := y + containerTop

	matrix := buildTransformedContainer(
		box{left: containerLeft, top: containerTop, width: containerWidth, height: containerHeight},
		context.isInheritingTransform,
		style,
	)

	clipText, _ := style.Get("_inheritedBackgroundClipTextPath").(*strRef)
	transparentFill := textIsFullyTransparent(fillColor) ||
		(truthy(style.Get("_inheritedBackgroundClipTextHasBackground")) && textIsOpaqueWhite(fillColor))
	filter := buildTextShadow(id, t.measuredWidth, t.measuredHeight, style, transparentFill)

	var result, backgroundClipDef, extra strings.Builder
	// The paths of synthetic bold glyphs, which are emboldened, are apart.
	var mergedPathBuilder, mergedBoldPathBuilder strings.Builder
	skippedLine := -1
	decorations := map[int]*textDecorationLine{}
	var wordBuffer strings.Builder
	hasWordBuffer := false
	bufferedOffset := 0.0
	bufferedRight := 0.0

	// Lines entirely above or below the image aren't drawn. The margin includes
	// the baseline of the line, glyphs drawn outside of their lines,
	// decorations and strokes. Lines are checked as a whole, as words are only
	// drawn together on the same line.
	lineBounds := context.paintBounds
	if truthy(inheritedStyle.Get("_alwaysDrawn")) ||
		truthy(style.Get("textShadowOffset")) ||
		truthy(style.Get(longShadowProp)) ||
		truthy(style.Get(textPathProp)) {
		lineBounds = nil
	}
	lineMargin := 2*t.fontSize + style.NumOr("WebkitTextStrokeWidth", 0) + inheritedStyle.NumOr("_cullMargin", 0)

	decorationLines := getDecorationLines(style)
	shouldCollectDecorationBoxes := textUsesSkipInk(style, decorationLines)
	features := t.measurer.style.fontFeatureSettings
	glyphStyleAt := func(fontSize, left, top float64, direction string) glyphStyle {
		return glyphStyle{
			measureStyle: measureStyle{
				fontSize:            fontSize,
				letterSpacing:       t.letterSpacing,
				wordSpacing:         t.wordSpacing,
				fontFeatureSettings: features,
			},
			left:      left,
			top:       top,
			direction: direction,
		}
	}

	var blockEllipsis string
	var ellipsisWidth float64
	if hasLineLimit && ellipsisPlan == nil {
		blockEllipsis, ellipsisWidth = t.ellipsisThatFits()
	}

	for i := 0; i < len(t.texts) && i < len(t.pieces); i++ {
		t.env.tick()
		layout := &t.pieces[i]
		text := t.texts[i]
		isLastDisplayedBeforeEllipsis := false

		image := context.graphemeImages[text]

		topOffset := layout.y
		width := layout.width
		line := layout.line

		if line == skippedLine {
			continue
		}
		if ellipsisPlan != nil && (line > ellipsisPlan.line || ellipsisPlan.hidden[i]) {
			continue
		}
		baselineOfLine := textNumAt(t.baselines, line)
		if lineBounds != nil {
			lineBaseline := 0.0
			if baselineOfLine == baselineOfLine {
				lineBaseline = math.Abs(baselineOfLine)
			}
			if isOutside(lineBounds, 0, top+layout.y, lineBounds.width, 0, lineMargin+lineBaseline) {
				continue
			}
		}

		// With `text-fit`, each line has its own used font size.
		lineScale := 1.0
		if line < len(t.lineScales) {
			lineScale = t.lineScales[line]
		}
		lineEngine := t.engineAt(lineScale)
		lineFontSize := float64(t.fontSize * lineScale)

		// With `justify`, the line is as wide as the container beside the indent.
		placed := t.placePiece(layout)
		leftOffset := placed.leftOffset

		baselineOfWord := lineEngine.baseline(text)
		heightOfWord := lineEngine.height(text)
		baselineDelta := baselineOfLine - baselineOfWord

		buildUnderlineBand := func(offset float64) *skipInkBand {
			if !shouldCollectDecorationBoxes {
				return nil
			}
			strokeWidth := getDecorationThickness(style)
			return &skipInkBand{
				underlineY:  top + offset + baselineDelta + getUnderlineY(style, baselineOfWord, strokeWidth),
				strokeWidth: strokeWidth,
			}
		}

		decoration := decorations[line]
		if decoration == nil {
			decoration = &textDecorationLine{
				left:     leftOffset,
				top:      top + topOffset + baselineDelta,
				ascender: baselineOfWord,
				width:    textNumAt(t.lineWidths, line),
			}
			if t.levels != nil {
				// With bidi, the first piece may not be on the left of the line.
				decoration.left = placed.lineLeft
			}
			if placed.extendedWidth {
				decoration.width = containerWidth
				if line == 0 {
					decoration.width -= t.textIndent
				}
			}
			decorations[line] = decoration
		}

		// The shaping direction of the piece, guessed from its text without bidi.
		direction := ""
		if t.levels != nil {
			direction = ternary(t.levels[i]%2 == 1, "rtl", "ltr")
		}

		if ellipsisPlan != nil && ellipsisPlan.truncated == i {
			text = ellipsisPlan.truncatedText
			leftOffset = ellipsisPlan.truncatedLeft
		}

		if hasLineLimit && ellipsisPlan == nil {
			isNotLastLine := line < len(t.lineWidths)-1
			isLastAllowedLine := float64(line+1) == lineLimit

			if isLastAllowedLine && (isNotLastLine || textNumAt(t.lineWidths, line) > t.parentContainerInnerWidth) {
				// Like in browsers, the last line keeps its words, and characters are
				// only removed when the ellipsis doesn't fit after them.
				// https://drafts.csswg.org/css-overflow-4/#block-ellipsis
				if leftOffset+width+ellipsisWidth > t.parentContainerInnerWidth ||
					(i+1 < len(t.pieces) && t.pieces[i+1].line != line) {
					// Spaces at the end of the line aren't drawn before the ellipsis.
					subset, resolvedWidth := t.calcEllipsis(leftOffset, textTrimEnd(text), layout.x, ellipsisWidth)

					text = subset + blockEllipsis
					skippedLine = line
					decoration.width = max(0, resolvedWidth-decoration.left)
					isLastDisplayedBeforeEllipsis = true
				}
			}
		}

		if image == "" && embedFont {
			// If the current word and the next word are on the same line, we try to
			// merge them together to better handle the kerning.
			if !strings.Contains(text, charTab) &&
				!wordSeparators[text] &&
				i+1 < len(t.texts) && t.texts[i+1] != "" &&
				i+1 < len(t.pieces) &&
				!t.pieces[i+1].isImage &&
				topOffset == t.pieces[i+1].y &&
				!isLastDisplayedBeforeEllipsis &&
				// Text is only shaped together in one direction, and not with pieces
				// hidden by the ellipsis.
				(t.levels == nil ||
					(t.levels[i] == t.levels[i+1] && !(ellipsisPlan != nil && ellipsisPlan.hidden[i+1]))) {
				if !hasWordBuffer {
					bufferedOffset = leftOffset
					bufferedRight = leftOffset + layout.width
				} else if t.levels != nil {
					// Right-to-left pieces are drawn from the left of the last one.
					bufferedOffset = min(bufferedOffset, leftOffset)
					bufferedRight = max(bufferedRight, leftOffset+layout.width)
				}
				hasWordBuffer = true
				wordBuffer.WriteString(text)
				continue
			}

			finalizedSegment := text
			finalizedLeftOffset := leftOffset
			if hasWordBuffer {
				wordBuffer.WriteString(text)
				finalizedSegment = wordBuffer.String()
				finalizedLeftOffset = bufferedOffset
			}
			finalizedWidth := layout.width + leftOffset - finalizedLeftOffset
			if t.levels != nil && hasWordBuffer {
				finalizedLeftOffset = min(bufferedOffset, leftOffset)
				finalizedWidth = max(bufferedRight, leftOffset+layout.width) - finalizedLeftOffset
			}

			svg := lineEngine.getSVG(
				strings.ReplaceAll(finalizedSegment, charTab, ""),
				glyphStyleAt(
					lineFontSize,
					left+finalizedLeftOffset,
					// Since we need to pass the baseline position, add the ascender to the top.
					snapToDevicePixels(top+topOffset+baselineOfWord+baselineDelta, pointScaleFactor),
					direction,
				),
				buildUnderlineBand(topOffset),
			)

			mergedBoldPathBuilder.WriteString(svg.boldPath)

			if shouldCollectDecorationBoxes {
				decoration.glyphBoxes = append(decoration.glyphBoxes, svg.boxes...)
			}

			hasWordBuffer = false
			wordBuffer.Reset()

			if debug {
				// Glyph
				extra.WriteString(xmlString("rect", obj(
					"x", left+finalizedLeftOffset,
					"y", top+topOffset+baselineDelta,
					"width", finalizedWidth,
					"height", heightOfWord,
					"fill", "transparent",
					"stroke", "#575eff",
					"stroke-width", 1.0,
					"transform", orUndef(matrix),
					"clip-path", textURL(clipPathId),
				), ""))
				// Baseline
				extra.WriteString(xmlString("line", obj(
					"x1", left+leftOffset,
					"x2", left+leftOffset+layout.width,
					"y1", top+topOffset+baselineDelta+baselineOfWord,
					"y2", top+topOffset+baselineDelta+baselineOfWord,
					"stroke", "#14c000",
					"stroke-width", 1.0,
					"transform", orUndef(matrix),
					"clip-path", textURL(clipPathId),
				), ""))
			}

			mergedPathBuilder.WriteString(svg.path)
			mergedPathBuilder.WriteByte(' ')
		} else {
			// For images, we remove the baseline offset.
			if image == "" {
				// We need manually add the font ascender height to ensure it starts
				// at the baseline because <text>'s alignment baseline is set to `hanging`
				// by default and supported to change in SVG 1.1.
				topOffset += baselineOfWord + baselineDelta

				if shouldCollectDecorationBoxes {
					svg := lineEngine.getSVG(
						strings.ReplaceAll(text, charTab, ""),
						glyphStyleAt(
							lineFontSize,
							left+leftOffset,
							snapToDevicePixels(top+topOffset, pointScaleFactor),
							direction,
						),
						buildUnderlineBand(topOffset),
					)
					decoration.glyphBoxes = append(decoration.glyphBoxes, svg.boxes...)
				}
			}

			textStyle := style
			if lineScale != 1 {
				textStyle = style.Clone()
				textStyle.Set("fontSize", lineFontSize)
			}
			markup, shape := buildText(textArgs{
				content:    text,
				filter:     filter,
				id:         id,
				left:       left + leftOffset,
				top:        top + topOffset,
				width:      width,
				height:     heightOfWord,
				matrix:     matrix,
				image:      image,
				clipPathId: clipPathId,
				debug:      debug,
				shape:      clipText != nil,
			}, textStyle)
			result.WriteString(markup)
			backgroundClipDef.WriteString(shape)
		}

		if isLastDisplayedBeforeEllipsis {
			break
		}
	}

	if ellipsisPlan != nil {
		line := ellipsisPlan.line
		// At the baseline of the line, in the direction of the line.
		baselineTop := top + textNumAt(t.baselines, line)
		for i := range t.pieces {
			if t.pieces[i].line == line {
				baselineTop = top + t.pieces[i].y + textNumAt(t.baselines, line)
				break
			}
		}
		if embedFont {
			svg := t.engine.getSVG(ellipsisPlan.text, glyphStyleAt(
				t.fontSize,
				left+ellipsisPlan.left,
				snapToDevicePixels(baselineTop, pointScaleFactor),
				ternary(t.isRTL, "rtl", "ltr"),
			), nil)
			mergedPathBuilder.WriteString(svg.path)
			mergedPathBuilder.WriteByte(' ')
			mergedBoldPathBuilder.WriteString(svg.boldPath)
		} else {
			markup, shape := buildText(textArgs{
				content:    ellipsisPlan.text,
				filter:     filter,
				id:         id,
				left:       left + ellipsisPlan.left,
				top:        baselineTop,
				width:      ellipsisPlan.width,
				height:     t.engine.height(ellipsisPlan.text),
				matrix:     matrix,
				clipPathId: clipPathId,
				debug:      debug,
				shape:      clipText != nil,
			}, style)
			result.WriteString(markup)
			backgroundClipDef.WriteString(shape)
		}

		// The decoration ends with the text before the ellipsis.
		if decoration := decorations[line]; decoration != nil {
			right := decoration.left + decoration.width
			end := ellipsisPlan.end
			if t.isRTL {
				decoration.left = min(end, right)
				end = right
			}
			decoration.width = max(0, end-decoration.left)
		}
	}

	decorationShape := ""
	if len(decorationLines) > 0 {
		lines := make([]int, 0, len(decorations))
		for line := range decorations {
			lines = append(lines, line)
		}
		slices.Sort(lines)
		var b strings.Builder
		for _, line := range lines {
			t.env.tick()
			decoration := decorations[line]
			b.WriteString(buildDecoration(decorationArgs{
				left:       left + decoration.left,
				top:        decoration.top,
				width:      decoration.width,
				ascender:   decoration.ascender,
				clipPathId: clipPathId,
				matrix:     matrix,
				glyphBoxes: decoration.glyphBoxes,
			}, style))
		}
		decorationShape = b.String()
	}

	mergedPath, mergedBoldPath := mergedPathBuilder.String(), mergedBoldPathBuilder.String()
	strokeAttributes := getTextStrokeAttributes(style)

	// The opacity of the parent if it only has this text, see layout(). A
	// single path without stroke or filters is one fill operation, so
	// `fill-opacity` looks the same as drawing it as a group with `opacity`,
	// and avoids the compositing surface of a group in rasterizers.
	textOpacity := style.NumOr("_textOpacity", 1)
	var fillOpacity any
	if textOpacity < 1 &&
		result.Len() == 0 &&
		filter == "" &&
		!truthy(style.Get("filter")) &&
		decorationShape == "" &&
		mergedBoldPath == "" &&
		!truthy(strokeAttributes.Get("stroke")) {
		fillOpacity = textOpacity
	}

	// `--satori-text-path`, a Satori extension, sets the glyphs along a curve.
	textPathValue := style.Get(textPathProp)
	if truthy(textPathValue) && (mergedPath != "" || mergedBoldPath != "") {
		// The element's border box, the reference box of `clip-path` shapes.
		b := box{left: x, top: y, width: parent.layout.width, height: parent.layout.height}
		curve := parseTextPathShape(str(textPathValue), b, t.fontSize, style, context.outlines)
		if curve != "" {
			var lineBaselines []float64
			lastLine := -1
			for i := range t.pieces {
				layout := &t.pieces[i]
				if layout.line > lastLine {
					lastLine = layout.line
					lineBaselines = append(lineBaselines, top+layout.y+textNumAt(t.baselines, layout.line))
				}
			}
			property := func(name, fallback string) string {
				if value := style.Get(name); !isNullish(value) {
					return str(value)
				}
				return fallback
			}
			options := textPathOptions{
				curve:   curve,
				start:   property(textPathStartProp, "0"),
				side:    property(textPathSideProp, "left"),
				corners: property(textPathCornersProp, "normal"),
				// Words are found in all the glyphs, so that both outlines move them
				// the same way past corners.
				words:     mergedPath + mergedBoldPath,
				anchorX:   left,
				baselines: lineBaselines,
				fontSize:  t.fontSize,
				style:     style,
			}
			if offset := lengthToNumber(property(textPathOffsetProp, "0"), t.fontSize, 0, style, true); offset != nil && *offset == *offset {
				options.offset = *offset
			}
			switch t.align {
			case "center":
				options.anchorX = left + containerWidth/2
			case "right":
				options.anchorX = left + containerWidth
			}
			mergedPath = setOnPath(mergedPath, options)
			mergedBoldPath = setOnPath(mergedBoldPath, options)
		}
	}

	// The outlines of an element with an `id`, for `outline()` of
	// `--satori-text-path` in elements drawn after it.
	if context.elementId != "" && context.outlines != nil && (mergedPath != "" || mergedBoldPath != "") {
		context.outlines[context.elementId] += mergedPath + mergedBoldPath
	}

	clipDef := backgroundClipDef.String()

	// Embed the font as path.
	if mergedPath != "" || mergedBoldPath != "" {
		path := ""
		if !textIsFullyTransparent(fillColor) || truthy(strokeAttributes.Get("stroke")) || filter != "" {
			fill := fillColor
			if filter != "" && transparentFill {
				fill = "black"
			}
			path = buildGlyphPaths(
				mergedPath, mergedBoldPath,
				obj(
					"fill", fill,
					"transform", orUndef(matrix),
					"fill-opacity", fillOpacity,
				).Assign(strokeAttributes),
				getSyntheticBoldWidth(t.fontSize),
				id,
			)
		}
		// `--satori-long-shadow`, a Satori extension, is cast by the glyph
		// outlines, behind them.
		longShadow := buildTextLongShadow(mergedPath+mergedBoldPath, t.fontSize, style, id)
		p := ""
		if path != "" || longShadow != "" {
			if longShadow != "" {
				longShadow = xmlString("g", obj("transform", orUndef(matrix)), longShadow)
			}
			var mask any
			if truthy(overflowMaskId) {
				mask = textURL(str(overflowMaskId))
			}
			p = xmlString("g", obj("mask", mask, "clip-path", textURL(clipPathId)), longShadow+path)
		}

		if clipText != nil {
			clipDef = xmlString("path", obj(
				"d", mergedPath+mergedBoldPath,
				"transform", orUndef(matrix),
			), "")
		}

		result.WriteString(textFiltered(filter, id, p+decorationShape))
		result.WriteString(extra.String())
	} else if decorationShape != "" {
		if filter != "" {
			result.WriteString(xmlString("g", obj("filter", "url(#satori_s-"+id+")"), decorationShape))
		} else {
			result.WriteString(decorationShape)
		}
	}

	// Hidden text takes up space, but isn't drawn.
	if style.Get("visibility") == "hidden" {
		return ""
	}

	// Attach information to the parent node.
	if clipText != nil {
		clipText.value += clipDef
	}

	if textOpacity < 1 && fillOpacity == nil && result.Len() > 0 {
		return xmlString("g", obj("opacity", textOpacity), result.String())
	}
	return result.String()
}

// calcEllipsis returns the start of a text that fits before an ellipsis, and
// where it ends.
func (t *textRenderer) calcEllipsis(baseWidth float64, text string, x, ellipsisWidth float64) (subset string, resolvedWidth float64) {
	graphemes := segmentGraphemes(text)
	ends := make([]int, len(graphemes)+1)
	for i, grapheme := range graphemes {
		ends[i+1] = ends[i] + len(grapheme)
	}
	count := textLongestPrefix(len(graphemes), func(count int) bool {
		// Keep at least one character at the start of the line:
		// > The first character or atomic inline-level element on a line
		// must be clipped rather than ellipsed.
		// https://drafts.csswg.org/css-overflow/#text-overflow
		return (count > 1 || x > 0) &&
			baseWidth+t.measurePart(text[:ends[count]])+ellipsisWidth > t.parentContainerInnerWidth
	})
	if count == 0 {
		return "", 0
	}
	subset = text[:ends[count]]
	return subset, baseWidth + t.measurePart(subset)
}

// buildTextLongShadow returns the shadows of `--satori-long-shadow`, or "".
func buildTextLongShadow(outline string, fontSize float64, style *Obj, id string) string {
	value := style.Get(longShadowProp)
	if !truthy(value) {
		return ""
	}
	return buildLongShadows(outline, parseLongShadow(str(value), fontSize, style, style.Str("color")), id)
}
