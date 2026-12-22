// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/font.ts.

package engine

import (
	"container/list"
	"errors"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	fontMaxShapedRunCacheEntries = 256
	fontSuffixWhenLangNotSet     = "unknown"

	// fontSyntheticSkew slants synthetic italic glyphs by a quarter, like in
	// Chrome.
	fontSyntheticSkew = 0.25

	// fontMaxBandWork limits the segments times the samples of the boxes of a
	// glyph, for huge underlines.
	fontMaxBandWork = 1 << 20
)

// FontFile is a font as passed by the user.
type FontFile struct {
	Name   string
	Data   []byte
	Weight int    // 0 = not set
	Style  string // "" = not set
	Lang   string
	// Describe fills in the weight and style from the font.
	Describe bool
	parsed   *parsedFont
}

// fontParseMutex guards the parsed field of fonts that are added during a
// render, as others may be adding the same one.
var fontParseMutex sync.Mutex

func (f *FontFile) parse(e *layoutEngine, maxBytes int64) (*parsedFont, error) {
	fontParseMutex.Lock()
	defer fontParseMutex.Unlock()
	if f.parsed == nil {
		parsed, err := parseFontFile(e, f.Data, maxBytes)
		if err != nil {
			return nil, err
		}
		f.parsed = parsed
	}
	return f.parsed, nil
}

// fontIsSpace is whether a string is a single whitespace character: /^\s$/.
func fontIsSpace(s string) bool {
	r, size := utf8.DecodeRuneInString(s)
	return size > 0 && size == len(s) && strings.ContainsRune(jsSpaces, r) && r != utf8.RuneError
}

type fontSegment struct {
	text string
	font *parsedFont
}

// splitByFont splits content into segments where each segment uses the same
// font.
//
// Whitespace characters are kept with the preceding segment's font when
// possible. This ensures proper spacing within text runs and prevents the shaper
// from shaping whitespace separately, which can cause spacing issues.
func splitByFont(content string, resolveFont func(word string) *parsedFont) []fontSegment {
	if content == "" {
		return nil
	}
	var result []fontSegment
	var current strings.Builder
	var currentFont *parsedFont
	for _, grapheme := range segmentGraphemes(content) {
		var font *parsedFont
		if currentFont != nil && fontIsSpace(grapheme) && currentFont.charToGlyphIndex(grapheme) != 0 {
			font = currentFont
		} else {
			font = resolveFont(grapheme)
		}
		if currentFont != nil && font != currentFont {
			result = append(result, fontSegment{current.String(), currentFont})
			current.Reset()
		}
		currentFont = font
		current.WriteString(grapheme)
	}
	if current.Len() > 0 && currentFont != nil {
		result = append(result, fontSegment{current.String(), currentFont})
	}
	return result
}

// glyphBox is GlyphBox.
type glyphBox struct{ x1, x2, y1, y2 float64 }

// glyphPaths is GlyphPaths. Synthetic bold glyphs are in boldPath, which is
// stroked to embolden them, see getSyntheticBoldWidth.
type glyphPaths struct {
	path, boldPath string
	boxes          []glyphBox // nil = none
}

type measureStyle struct {
	fontSize, letterSpacing, wordSpacing float64
	fontFeatureSettings                  string
}

type glyphStyle struct {
	measureStyle
	top, left float64
	direction string // the shaping direction: "" to guess it, ltr or rtl
}

type skipInkBand struct{ underlineY, strokeWidth float64 }

// getSyntheticBoldWidth returns the width of the stroke that emboldens synthetic
// bold glyphs, like the fake bold of Skia, which Chrome uses: 1/24 of the font
// size at 9px and smaller, and 1/32 at 36px and larger. Their advances don't
// change.
func getSyntheticBoldWidth(fontSize float64) float64 {
	t := min(1, max(0, (fontSize-9)/(36-9)))
	small, large := 1.0/24, 1.0/32
	return float64(fontSize * (small + float64((large-small)*t)))
}

var fontObliqueRegexp = regexp.MustCompile(`^oblique(?:[` + jsSpaces + `]+(-?[0-9.]+)deg)?$`)

// fontIsSlanted is whether a font style is italic or oblique enough to be
// slanted. Like in Chrome, oblique angles smaller than 11deg aren't.
// https://www.w3.org/TR/css-fonts-4/#font-style-matching
func fontIsSlanted(fontStyle string) bool {
	if fontStyle == "italic" {
		return true
	}
	oblique := fontObliqueRegexp.FindStringSubmatch(jsTrim(fontStyle))
	if oblique == nil {
		return false
	}
	return oblique[1] == "" || toNumber(oblique[1]) >= 11
}

// fontAllowsSynthesis is whether the bold and italic of a font are synthesized
// when it's missing, from fontSynthesis and its longhands, which are both on by
// default.
func fontAllowsSynthesis(style *Obj) (weight, italic bool) {
	shorthand := "weight style"
	if v := style.Get("fontSynthesis"); !isNullish(v) {
		shorthand = str(v)
	}
	keywords := strings.FieldsFunc(shorthand, func(r rune) bool { return strings.ContainsRune(jsSpaces, r) })
	longhand := func(key, keyword string) bool {
		if value := style.Get(key); value != nil {
			s, ok := value.(string)
			return !ok || s != "none"
		}
		return slices.Contains(keywords, keyword)
	}
	return longhand("fontSynthesisWeight", "weight"), longhand("fontSynthesisStyle", "style")
}

// fontIsWordSeparator is whether word-spacing is added to a character.
// https://www.w3.org/TR/css-text-3/#word-separator
func fontIsWordSeparator(r rune) bool {
	switch r {
	case ' ', 0xa0, 0x1361, 0x10100, 0x10101, 0x1039f, 0x1091f:
		return true
	}
	return false
}

// fontCompare is compareFont: whether the next font is a better match than the
// matched one. A weight of 0 and an empty style aren't set.
func fontCompare(weight float64, style string, matched, next *fontFace) bool {
	if matchedWeight, nextWeight := matched.weight, next.weight; matchedWeight != nextWeight {
		// Put the defined weight first.
		if matchedWeight == 0 {
			return true
		}
		if nextWeight == 0 {
			return false
		}

		// Exact match.
		if matchedWeight == weight {
			return false
		}
		if nextWeight == weight {
			return true
		}

		// 400 and 500.
		if weight == 400 && matchedWeight == 500 || weight == 500 && matchedWeight == 400 {
			return false
		}
		if weight == 400 && nextWeight == 500 || weight == 500 && nextWeight == 400 {
			return true
		}

		// Less than 400.
		if weight < 400 {
			if matchedWeight < weight && nextWeight < weight {
				return nextWeight-matchedWeight > 0
			}
			if matchedWeight < weight {
				return false
			}
			if nextWeight < weight {
				return true
			}
			return matchedWeight-nextWeight > 0
		}

		// Greater than 500.
		if weight < matchedWeight && weight < nextWeight {
			return matchedWeight-nextWeight > 0
		}
		if weight < matchedWeight {
			return false
		}
		if weight < nextWeight {
			return true
		}
		return nextWeight-matchedWeight > 0
	}

	// Exact match.
	return matched.style != next.style && matched.style != style && next.style == style
}

type fontFace struct {
	font   *parsedFont
	weight float64
	style  string
}

type shapedRun struct {
	text   string
	font   *parsedFont
	glyphs []shapedGlyph
}

type shapedRunEntry struct {
	key  string
	runs []shapedRun
}

// fontLoader has the fonts of a render, by name and language.
type fontLoader struct {
	env   *renderEnv
	names []string // in the order they were added
	faces map[string][]*fontFace
	count int

	// Text is shaped both to measure and to draw it, so the last results are
	// kept, by the inputs that affect which fonts are used and shaping.
	shapedRuns      map[string]*list.Element
	shapedRunsOrder list.List // of *shapedRunEntry, the oldest first
	chRatios        map[string]float64

	// missingGlyphs are the characters that were drawn and that no font has.
	missingGlyphs map[rune]bool
}

// missingCharacters returns the characters that were drawn and that no font has,
// in order.
func (l *fontLoader) missingCharacters() []rune {
	return slices.Sorted(maps.Keys(l.missingGlyphs))
}

// newFontLoader makes the loader of one render. It isn't shared between
// goroutines, so its caches need no locks. FontFile.parsed is set.
func newFontLoader(env *renderEnv, fonts []*FontFile) *fontLoader {
	l := &fontLoader{
		env:           env,
		faces:         map[string][]*fontFace{},
		shapedRuns:    map[string]*list.Element{},
		chRatios:      map[string]float64{},
		missingGlyphs: map[rune]bool{},
	}
	for _, font := range fonts {
		if parsed := font.parsed; parsed != nil {
			l.addFont(font, parsed)
		} else {
			l.addFonts([]*FontFile{font})
		}
	}
	return l
}

// addFonts adds fonts, and parses those that aren't yet.
func (l *fontLoader) addFonts(fonts []*FontFile) {
	// Adding fonts can change how text resolves across the font list, so
	// previously shaped runs may no longer be correct.
	if len(fonts) > 0 && len(l.names) > 0 {
		clear(l.shapedRuns)
		l.shapedRunsOrder.Init()
		clear(l.chRatios)
	}
	for _, font := range fonts {
		if font == nil {
			throw("A font is nil.")
		}
		fontCheckLang(font.Lang)
		var engine *layoutEngine
		var maxBytes int64
		if l.env != nil {
			engine, maxBytes = l.env.engine, l.env.limits.MaxFontBytes
		}
		parsed, err := font.parse(engine, maxBytes)
		if errors.Is(err, errWOFF2) {
			throw("Failed to decode the WOFF2 font \"%s\".", font.Name)
		} else if limit := (*LimitError)(nil); errors.As(err, &limit) {
			abort(limit)
		} else if err != nil {
			throw("Failed to parse the font \"%s\": %v", font.Name, err)
		}
		l.addFont(font, parsed)
	}
}

func fontCheckLang(lang string) {
	if lang != "" && !isValidLocale(lang) {
		throw("Invalid value for props `lang`: \"%s\". The value must be one of the following: %s.",
			lang, strings.Join(locales, ", "))
	}
}

func (l *fontLoader) addFont(font *FontFile, parsed *parsedFont) {
	if l.env != nil && l.env.limits.MaxFonts > 0 && l.count >= l.env.limits.MaxFonts {
		abort(&LimitError{Limit: "MaxFonts", Max: int64(l.env.limits.MaxFonts)})
	}
	fontCheckLang(font.Lang)
	lang := font.Lang
	if lang == "" {
		lang = fontSuffixWhenLangNotSet
	}
	name := strings.ToLower(font.Name) + "_" + lang
	if _, ok := l.faces[name]; !ok {
		l.names = append(l.names, name)
	}
	l.faces[name] = append(l.faces[name], &fontFace{parsed, float64(font.Weight), font.Style})
	l.count++
}

// empty is !fonts.size.
func (l *fontLoader) empty() bool { return l == nil || len(l.names) == 0 }

// get returns a font by name and weight, or nil. weight is a number or string.
func (l *fontLoader) get(name string, weight any, style string) *parsedFont {
	fonts := l.faces[name]
	if len(fonts) == 0 {
		return nil
	}
	var w float64
	switch v := weight.(type) {
	case float64:
		w = v
	case string:
		switch v {
		case "normal":
			w = 400
		case "bold":
			w = 700
		default:
			w = parseInt(v)
		}
	default:
		w = toNumber(v)
	}

	// Fallback to the closest weight and style according to the strategy here:
	// https://developer.mozilla.org/en-US/docs/Web/CSS/font-weight#fallback_weights
	matched := fonts[0]
	for _, font := range fonts[1:] {
		if fontCompare(w, style, matched, font) {
			matched = font
		}
	}
	return matched.font
}

// fontFamilies returns a fontFamily as a list, without changing its case.
func fontFamilies(v any) []string {
	switch v := v.(type) {
	case nil, nullType:
		return nil
	case []string:
		return v
	case []any:
		families := make([]string, len(v))
		for i, item := range v {
			families[i] = str(item)
		}
		return families
	}
	return []string{str(v)}
}

// getChRatio returns the width of `0` relative to the font size, for the ch
// unit, or nil without fonts.
func (l *fontLoader) getChRatio(style *Obj) *float64 {
	if l.empty() {
		return nil
	}
	key := strings.Join(fontFamilies(style.Get("fontFamily")), ",")
	for _, name := range []string{"fontWeight", "fontStyle"} {
		key += "|"
		if v := style.Get(name); !isNullish(v) {
			key += str(v)
		}
	}
	ratio, ok := l.chRatios[key]
	if !ok {
		ratio = l.getEngine(1, "normal", style, "").measure("0", measureStyle{fontSize: 1})
		l.chRatios[key] = ratio
	}
	return &ratio
}

// getAverageCharRatio returns the average width of characters relative to the
// font size, for the width of text inputs, or nil without fonts. Like in Chrome,
// it's from the first font of the family, or the width of `0`.
func (l *fontLoader) getAverageCharRatio(style *Obj) *float64 {
	if l.empty() {
		return nil
	}
	var weight any = 400.0
	if v := style.Get("fontWeight"); !isNullish(v) {
		weight = v
	}
	fontStyle := "normal"
	if v := style.Get("fontStyle"); !isNullish(v) {
		fontStyle = str(v)
	}
	var font *parsedFont
	for _, family := range fontFamilies(style.Get("fontFamily")) {
		name := strings.ToLower(family)
		font = l.get(name, weight, fontStyle)
		if font == nil {
			font = l.get(name+"_unknown", weight, fontStyle)
		}
		if font != nil {
			break
		}
	}
	if font == nil {
		font = l.get(l.names[0], weight, fontStyle)
	}
	if font != nil && font.os2 != nil && font.os2.xAvgCharWidth > 0 {
		return ptr(font.os2.xAvgCharWidth / font.unitsPerEm)
	}
	return l.getChRatio(style)
}

// fontLangFromName returns the language a font was added with, or "".
func fontLangFromName(name string) string {
	lang := name[strings.LastIndexByte(name, '_')+1:]
	if lang == fontSuffixWhenLangNotSet {
		return ""
	}
	return lang
}

// fontEngine measures and draws text with a style.
type fontEngine struct {
	loader     *fontLoader
	fontSize   float64
	lineHeight any
	key        string // of the shaped runs

	fonts []*parsedFont // of the font family
	// all are the fonts to try, in order. The last of them, from requested, are
	// for other languages than the one that's asked for.
	all       []*parsedFont
	requested int
	resolved  map[int]*parsedFont

	bold, italic bool // whether they're synthesized if the font isn't
}

// getEngine: lineHeight is a float64 or "normal". style has fontFamily (string
// or []string), fontWeight, fontStyle and fontSynthesis*.
func (l *fontLoader) getEngine(fontSize float64, lineHeight any, style *Obj, locale string) *fontEngine {
	if l.empty() {
		throw("No fonts are loaded. At least one font is required to calculate the layout.")
	}
	if lineHeight == nil {
		lineHeight = "normal"
	}
	families := []string{"sans-serif"}
	if v := style.Get("fontFamily"); v != nil {
		families = slices.Clone(fontFamilies(v))
	}
	for i := range families {
		families[i] = strings.ToLower(families[i])
	}
	fontWeight := style.Get("fontWeight")
	if fontWeight == nil {
		fontWeight = 400.0
	}
	fontStyle := "normal"
	if v := style.Get("fontStyle"); v != nil {
		fontStyle = str(v)
	}

	e := &fontEngine{loader: l, fontSize: fontSize, lineHeight: lineHeight, resolved: map[int]*parsedFont{}}
	for _, face := range families {
		if font := l.get(face, fontWeight, fontStyle); font != nil {
			e.fonts = append(e.fonts, font)
		} else if font := l.get(face+"_unknown", fontWeight, fontStyle); font != nil {
			e.fonts = append(e.fonts, font)
		}
	}

	// Add additional fonts as the fallback.
	var specifiedLang, nonSpecifiedLang, additional []*parsedFont
	for _, name := range l.names {
		if slices.Contains(families, name) {
			continue
		}
		font := l.get(name, fontWeight, fontStyle)
		lang := fontLangFromName(name)
		switch {
		case locale == "" || lang == "":
			additional = append(additional, font)
		case lang == locale:
			specifiedLang = append(specifiedLang, font)
		default:
			nonSpecifiedLang = append(nonSpecifiedLang, font)
		}
	}
	e.all = slices.Concat(e.fonts, additional, specifiedLang, nonSpecifiedLang)
	e.requested = len(e.all) - len(nonSpecifiedLang)

	// Like in Chrome, bold is synthesized when the weight is at least 600 and
	// the font isn't bold, and italic when the style is italic or oblique and
	// the font isn't italic. They're found from the font itself.
	var requestedWeight float64
	switch fontWeight {
	case "bold":
		requestedWeight = 700
	case "normal":
		requestedWeight = 400
	default:
		requestedWeight = toNumber(fontWeight)
		if !truthy(requestedWeight) {
			requestedWeight = 400
		}
	}
	allowsWeight, allowsStyle := fontAllowsSynthesis(style)
	e.bold = allowsWeight && requestedWeight >= 600
	e.italic = allowsStyle && fontIsSlanted(fontStyle)

	e.key = strings.Join(families, ",") + "|" + str(fontWeight) + "|" + fontStyle + "|" + locale + "\x00"
	return e
}

// fontCharCode is word.charCodeAt(0), or -1 without characters. Fonts are cached
// by it, so characters with the same leading surrogate use the font of the
// first of them, like in the original.
func fontCharCode(word string) int {
	for _, r := range word {
		if r >= 0x10000 {
			return 0xd800 + int(r-0x10000)>>10
		}
		return int(r)
	}
	return -1
}

// resolveFont returns the first font that has a character. With fallback, it's
// the last font if there's none, or else nil.
func (e *fontEngine) resolveFont(word string, fallback bool) *parsedFont {
	code := fontCharCode(word)
	if font := e.resolved[code]; font != nil {
		return font
	}
	fonts := e.all
	if !fallback {
		fonts = e.all[:e.requested]
	}
	for i, font := range fonts {
		if font.charToGlyphIndex(word) != 0 || fallback && i == len(fonts)-1 {
			e.resolved[code] = font
			return font
		}
	}
	return nil
}

// fontOf returns the font of a character, or the first font of the family.
func (e *fontEngine) fontOf(s string) *parsedFont {
	if s != "" {
		return e.resolveFont(s, true)
	}
	if len(e.fonts) == 0 {
		return nil
	}
	return e.fonts[0]
}

func (e *fontEngine) ascender(font *parsedFont) float64 {
	if font == nil {
		throw("Cannot read properties of undefined (reading 'ascender')")
	}
	return float64((font.ascender / font.unitsPerEm) * e.fontSize)
}

func (e *fontEngine) descender(font *parsedFont) float64 {
	if font == nil {
		throw("Cannot read properties of undefined (reading 'descender')")
	}
	return float64((font.descender / font.unitsPerEm) * e.fontSize)
}

func (e *fontEngine) lineHeightOf(font *parsedFont) float64 {
	switch lineHeight := e.lineHeight.(type) {
	case float64:
		return float64(e.fontSize * lineHeight)
	case string:
		if lineHeight == "normal" {
			if font == nil {
				throw("Cannot read properties of undefined (reading 'tables')")
			}
			// Like in Chrome, the ascent, descent and line gap of the font are
			// rounded to pixels.
			height := jsRound(e.ascender(font)) + jsRound(-e.descender(font))
			return height + max(0, jsRound(float64((font.lineGap/font.unitsPerEm)*e.fontSize)))
		}
	}
	return math.NaN()
}

// has is whether a font has all characters of the text.
func (e *fontEngine) has(s string) bool {
	if s == "\n" {
		return true
	}
	// Characters followed by U+FE0F or a keycap (U+20E3) are emojis, even if a
	// font has them, like digits and the copyright sign.
	if strings.ContainsAny(s, "\uFE0F\u20E3") {
		return false
	}
	font := e.resolveFont(s, false)
	if font == nil {
		return false
	}
	for _, char := range segmentGraphemes(s) {
		if font.charToGlyphIndex(char) == 0 {
			return false
		}
	}
	return true
}

// baseline is from the top of the line. s is a character, whose font is used, or
// "" for the first font of the family.
func (e *fontEngine) baseline(s string) float64 {
	font := e.fontOf(s)
	// Like in Chrome, the ascent and descent are rounded to pixels, and half of
	// the leading is floored.
	asc := jsRound(e.ascender(font))
	desc := jsRound(-e.descender(font))
	return asc + math.Floor((e.lineHeightOf(font)-asc-desc)/2)
}

func (e *fontEngine) height(s string) float64 { return e.lineHeightOf(e.fontOf(s)) }

// ascent and descent are those of the content area, without the leading.
func (e *fontEngine) ascent(s string) float64  { return e.ascender(e.fontOf(s)) }
func (e *fontEngine) descent(s string) float64 { return -e.descender(e.fontOf(s)) }

// xHeight is the x-height of the first font, or half the font size without it.
func (e *fontEngine) xHeight() float64 {
	if len(e.fonts) > 0 {
		if font := e.fonts[0]; font.os2 != nil && font.os2.sxHeight != 0 {
			return float64((font.os2.sxHeight / font.unitsPerEm) * e.fontSize)
		}
	}
	return e.fontSize / 2
}

// getShapedRuns splits content by font, and shapes it.
func (e *fontEngine) getShapedRuns(content, features, direction string) []shapedRun {
	l := e.loader
	content = strings.ToValidUTF8(content, "\uFFFD")
	key := e.key + features + "\x00" + direction + "\x00" + content
	if element, ok := l.shapedRuns[key]; ok {
		l.shapedRunsOrder.MoveToBack(element)
		return element.Value.(*shapedRunEntry).runs
	}

	segments := splitByFont(content, func(word string) *parsedFont { return e.resolveFont(word, true) })
	runs := make([]shapedRun, len(segments))
	for i, segment := range segments {
		runs[i] = shapedRun{segment.text, segment.font, l.shapeText(segment.font, segment.text, features, direction)}
	}

	if len(l.shapedRuns) >= fontMaxShapedRunCacheEntries {
		if oldest := l.shapedRunsOrder.Front(); oldest != nil {
			delete(l.shapedRuns, l.shapedRunsOrder.Remove(oldest).(*shapedRunEntry).key)
		}
	}
	l.shapedRuns[key] = l.shapedRunsOrder.PushBack(&shapedRunEntry{key, runs})
	return runs
}

func (e *fontEngine) measure(s string, style measureStyle) float64 {
	totalWidth := 0.0
	clusterCount := 0
	for _, run := range e.getShapedRuns(s, style.fontFeatureSettings, "") {
		segmentWidth := 0.0
		for i := range run.glyphs {
			segmentWidth += run.glyphs[i].ax
			if i+1 == len(run.glyphs) || run.glyphs[i+1].cl != run.glyphs[i].cl {
				clusterCount++
			}
		}
		totalWidth += float64((segmentWidth / run.font.unitsPerEm) * style.fontSize)
	}

	// Like in browsers, letter spacing is added after every character, including
	// the last one, and a ligature is one character.
	spacingWidth := float64(style.letterSpacing * float64(clusterCount))
	separators := 0
	if truthy(style.wordSpacing) {
		for _, r := range s {
			if fontIsWordSeparator(r) {
				separators++
			}
		}
	}
	return totalWidth + spacingWidth + float64(float64(separators)*style.wordSpacing)
}

// getSVG returns the paths of text. With a band, it also returns the boxes where
// the glyphs cross the underline.
func (e *fontEngine) getSVG(s string, style glyphStyle, band *skipInkBand) glyphPaths {
	if style.fontSize == 0 {
		return glyphPaths{}
	}
	fontSize := style.fontSize
	runs := e.getShapedRuns(strings.ReplaceAll(s, "\n", ""), style.fontFeatureSettings, style.direction)
	// The glyphs of each run are in visual order, and so are the runs of
	// right-to-left text when they're reversed.
	if style.direction == "rtl" {
		runs = slices.Clone(runs)
		slices.Reverse(runs)
	}

	var boxes []glyphBox
	cursorX := style.left
	cursorY := style.top
	var path, boldPath []byte
	env := e.loader.env

	for _, run := range runs {
		font, glyphs := run.font, run.glyphs
		scale := fontSize / font.unitsPerEm
		out := &path
		if e.bold && (font.os2 == nil || font.os2.usWeightClass == 0 || font.os2.usWeightClass < 600) {
			out = &boldPath
		}
		skew := 0.0
		if e.italic && (font.os2 == nil || font.os2.fsSelection&1 == 0) && font.macStyle&2 == 0 {
			skew = fontSyntheticSkew
		}

		for i := range glyphs {
			glyph := &glyphs[i]
			env.tick()
			if glyph.g == 0 {
				e.reportMissing(run, i)
			}
			outline := font.outline(glyph.g)

			gX := cursorX + float64(glyph.dx*scale)
			gY := cursorY + float64(glyph.dy*scale)
			*out = appendGlyphPath(*out, outline, gX, gY, scale, skew)
			if env != nil {
				if limit := env.limits.MaxOutputBytes; limit > 0 && len(path)+len(boldPath) > limit {
					abort(&LimitError{Limit: "MaxOutputBytes", Max: int64(limit)})
				}
			}

			// Compute band boxes for text decoration skip-ink.
			if band != nil {
				segments := fontFlattenOutline(outline, gX, gY, float64((1/font.unitsPerEm)*fontSize), skew)
				boxes = append(boxes, fontBandBoxes(segments, band)...)
			}

			// Advance cursor by the shaped advance.
			cursorX += float64(glyph.ax * scale)

			// Letter spacing is added after the last glyph of every character,
			// and word spacing after the last glyph of a word separator.
			if i+1 == len(glyphs) || glyphs[i+1].cl != glyph.cl {
				cursorX += style.letterSpacing
				if truthy(style.wordSpacing) && glyph.cl >= 0 && glyph.cl < len(run.text) {
					if r, _ := utf8.DecodeRuneInString(run.text[glyph.cl:]); fontIsWordSeparator(r) {
						cursorX += style.wordSpacing
					}
				}
			}
		}
	}
	return glyphPaths{string(path), string(boldPath), boxes}
}

// reportMissing records the characters of a cluster that's drawn with the
// missing glyph, if none of the fonts have them.
func (e *fontEngine) reportMissing(run shapedRun, i int) {
	start := run.glyphs[i].cl
	if start < 0 || start >= len(run.text) {
		return
	}
	// Clusters are in visual order.
	end := len(run.text)
	for j := i + 1; j < len(run.glyphs); j++ {
		if cl := run.glyphs[j].cl; cl != start {
			if cl > start {
				end = min(end, cl)
			}
			break
		}
	}
	for j := i - 1; j >= 0; j-- {
		if cl := run.glyphs[j].cl; cl != start {
			if cl > start {
				end = min(end, cl)
			}
			break
		}
	}
characters:
	for _, r := range run.text[start:end] {
		if e.loader.missingGlyphs[r] || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) {
			continue
		}
		for _, font := range e.all {
			if font.cmap.lookup(r) != 0 {
				continue characters
			}
		}
		e.loader.missingGlyphs[r] = true
	}
}

// appendGlyphPath appends the SVG path data of a glyph, positioned at the
// baseline and scaled to px, with coordinates rounded to 0.1px. skew slants it,
// by how far it moves points to the right for each unit above the baseline.
func appendGlyphPath(data []byte, o *glyphOutline, x, y, scale, skew float64) []byte {
	coords := o.coords
	for _, op := range o.ops {
		data = append(data, op)
		n := glyphOpCoords(op)
		if n > len(coords) {
			break
		}
		for i := 0; i < n; i += 2 {
			if i > 0 {
				data = append(data, ' ')
			}
			cx, cy := coords[i], coords[i+1]
			data = appendGlyphCoordinate(data, x+float64((cx+float64(skew*cy))*scale))
			data = append(data, ' ')
			data = appendGlyphCoordinate(data, y-float64(cy*scale))
		}
		coords = coords[n:]
	}
	return data
}

// glyphOpCoords is the number of coordinates of a path command.
func glyphOpCoords(op byte) int {
	switch op {
	case 'M', 'L':
		return 2
	case 'Q':
		return 4
	case 'C':
		return 6
	}
	return 0
}

// appendGlyphCoordinate rounds to 0.1px, half away from zero like
// `toPathData(1)` of opentype.js.
func appendGlyphCoordinate(data []byte, value float64) []byte {
	// The conversion prevents fusing the product with the subtraction of jsRound.
	tenths := jsRound(float64(math.Abs(value) * 10))
	if !(tenths < 1e15) {
		return append(data, numStr(math.Copysign(tenths, value)/10)...)
	}
	if tenths == 0 {
		return append(data, '0')
	}
	if value < 0 {
		data = append(data, '-')
	}
	n := int64(tenths)
	data = strconv.AppendInt(data, n/10, 10)
	if n%10 != 0 {
		data = append(data, '.', '0'+byte(n%10))
	}
	return data
}

type fontLineSegment struct{ x1, y1, x2, y2 float64 }

// fontFlattenOutline is flattenPath(), of a glyph positioned like getPath() and
// skewCommands() do.
func fontFlattenOutline(o *glyphOutline, x, y, scale, skew float64) []fontLineSegment {
	var segments []fontLineSegment
	var startX, startY, currentX, currentY float64
	coords := o.coords
	for _, op := range o.ops {
		n := glyphOpCoords(op)
		if n > len(coords) {
			break
		}
		// The point before, and those of the command.
		points := [4][2]float64{{currentX, currentY}}
		for i := 0; i < n; i += 2 {
			px := x + float64(coords[i]*scale)
			py := y + float64(-coords[i+1]*scale)
			if skew != 0 {
				px += float64(skew * (y - py))
			}
			points[i/2+1] = [2]float64{px, py}
		}
		coords = coords[n:]
		end := points[n/2]

		switch op {
		case 'M':
			startX, startY = end[0], end[1]
		case 'L':
			segments = append(segments, fontLineSegment{currentX, currentY, end[0], end[1]})
		case 'Q', 'C':
			steps := 12
			if op == 'C' {
				steps = 16
			}
			prevX, prevY := currentX, currentY
			for i := 1; i <= steps; i++ {
				next := fontEvaluateBezier(points, n/2, float64(i)/float64(steps))
				segments = append(segments, fontLineSegment{prevX, prevY, next[0], next[1]})
				prevX, prevY = next[0], next[1]
			}
		case 'Z':
			segments = append(segments, fontLineSegment{currentX, currentY, startX, startY})
			end = [2]float64{startX, startY}
		}
		currentX, currentY = end[0], end[1]
	}
	return segments
}

func fontEvaluateBezier(points [4][2]float64, degree int, t float64) [2]float64 {
	for ; degree > 0; degree-- {
		for i := range degree {
			points[i][0] += float64((points[i+1][0] - points[i][0]) * t)
			points[i][1] += float64((points[i+1][1] - points[i][1]) * t)
		}
	}
	return points[0]
}

// fontBandBoxes is computeBandBox(): the boxes where a glyph crosses the band of
// an underline.
func fontBandBoxes(segments []fontLineSegment, band *skipInkBand) []glyphBox {
	strokeWidth := band.strokeWidth
	bandMin := band.underlineY - float64(strokeWidth*0.25)
	bandMax := band.underlineY + float64(strokeWidth*2.5)

	// Only segments that cross the band matter.
	low, high := min(bandMin, bandMax), max(bandMin, bandMax)
	crossing := segments[:0:0]
	for _, s := range segments {
		if s.y1 != s.y2 && !(max(s.y1, s.y2) < low) && !(min(s.y1, s.y2) > high) {
			crossing = append(crossing, s)
		}
	}
	if len(crossing) == 0 {
		return nil
	}

	bandHeight := bandMax - bandMin
	samples := max(12, math.Ceil(bandHeight/0.25))
	if samples != samples {
		return nil
	}
	if limit := float64(fontMaxBandWork / len(crossing)); samples > limit {
		samples = max(12, limit)
	}
	yStep := bandHeight / samples
	yStart := bandMin + yStep/2

	// The columns of pixels with ink, as ranges.
	var columns [][2]float64
	var intersections []float64
	for i := range int(samples) {
		y := yStart + float64(yStep*float64(i))
		intersections = intersections[:0]
		for _, s := range crossing {
			if y < min(s.y1, s.y2) || y >= max(s.y1, s.y2) {
				continue
			}
			t := (y - s.y1) / (s.y2 - s.y1)
			intersections = append(intersections, s.x1+float64((s.x2-s.x1)*t))
		}
		slices.Sort(intersections)
		for j := 0; j+1 < len(intersections); j += 2 {
			start, end := math.Floor(intersections[j]), math.Ceil(intersections[j+1])
			if !(start < end) {
				continue
			}
			// Most samples have the same columns as the one before.
			if k := len(columns) - 1; k >= 0 && start >= columns[k][0] && end <= columns[k][1] {
				continue
			}
			columns = append(columns, [2]float64{start, end})
		}
	}
	if len(columns) == 0 {
		return nil
	}

	slices.SortFunc(columns, func(a, b [2]float64) int {
		if a[0] < b[0] {
			return -1
		} else if a[0] > b[0] {
			return 1
		}
		return 0
	})
	ranges := columns[:1]
	for _, column := range columns[1:] {
		if last := &ranges[len(ranges)-1]; column[0] > last[1] {
			ranges = append(ranges, column)
		} else {
			last[1] = max(last[1], column[1])
		}
	}

	// Each range is widened to the whole glyph, like in the original.
	bleed := float64(strokeWidth * 0.6)
	box := glyphBox{x1: ranges[0][0] - bleed, x2: ranges[len(ranges)-1][1] + bleed, y1: bandMin, y2: bandMax}
	return slices.Repeat([]glyphBox{box}, len(ranges))
}
