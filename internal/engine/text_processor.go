// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/processor.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// processedText is the result of preprocess().
type processedText struct {
	words []string
	// requiredBreaks may be shorter than words, see processorBreakAt().
	requiredBreaks              []bool
	allowSoftWrap               bool
	allowBreakWord              bool
	allowBreakWordInMinContent  bool
	processedContent            string
	shouldCollapseTabsAndSpaces bool
	// lineLimit is +Inf without a limit. Then blockEllipsis isn't set.
	lineLimit     float64
	blockEllipsis string
}

func preprocessText(content string, style *Obj, locale string) processedText {
	p := processWhiteSpace(
		processTextTransform(content, style.Get("textTransform"), locale),
		style.Str("whiteSpace"),
	)

	wordBreak := style.Str("wordBreak")
	p.allowBreakWord, p.allowBreakWordInMinContent = canBreakWords(wordBreak, style.Str("overflowWrap"))
	p.words, p.requiredBreaks = splitByBreakOpportunities(p.processedContent, wordBreak)

	p.lineLimit, p.blockEllipsis = processTextOverflow(style, p.allowSoftWrap)
	return p
}

// processorBreakAt is requiredBreaks[i].
func processorBreakAt(requiredBreaks []bool, i int) bool {
	return i < len(requiredBreaks) && requiredBreaks[i]
}

// The full-width forms of characters: the inverse of the <wide> decompositions
// of fullwidth forms, and the <narrow> decompositions of halfwidth forms.
var processorFullWidthForms = func() map[rune]rune {
	from, to := []rune(processorFullWidthFrom), []rune(processorFullWidthTo)
	forms := make(map[rune]rune, len(from))
	for i, r := range from {
		forms[r] = to[i]
	}
	return forms
}()

var processorKana = func() map[rune]rune {
	pairs := []rune(processorFullSizeKana)
	kana := make(map[rune]rune, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		kana[pairs[i]] = pairs[i+1]
	}
	return kana
}()

func processorMapCharacters(content string, forms map[rune]rune) string {
	return strings.Map(func(r rune) rune {
		if form, ok := forms[r]; ok {
			return form
		}
		return r
	}, content)
}

// processorUpper is s.toUpperCase(). None of the supported locales has mappings
// of its own.
func processorUpper(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToUpper(s)
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		if special, ok := processorSpecialUpper[r]; ok {
			b.WriteString(special)
		} else {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

// processorLower is s.toLowerCase(), with the final form of sigma.
func processorLower(s string) string {
	if !strings.ContainsAny(s, "\u0130\u03a3") {
		return strings.ToLower(s)
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	// Whether the last character that isn't case-ignorable is cased.
	afterCased := false
	// The same for the next ones, for a run of case-ignorable characters that
	// was already scanned.
	scannedTo, beforeCased := -1, false
	for i, r := range s {
		switch r {
		case '\u0130':
			b.WriteString("i\u0307")
		case '\u03a3':
			if afterCased && i >= scannedTo {
				beforeCased = false
				scannedTo = len(s)
				for j, next := range s[i+2:] {
					if !processorCaseIgnorable(next) {
						beforeCased = processorCased(next)
						scannedTo = i + 2 + j
						break
					}
				}
			}
			if afterCased && !beforeCased {
				b.WriteRune('\u03c2')
			} else {
				b.WriteRune('\u03c3')
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
		if !processorCaseIgnorable(r) {
			afterCased = processorCased(r)
		}
	}
	return b.String()
}

func processorCased(r rune) bool {
	return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

func processorCaseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', '\u00b7', '\u0387', '\u055f', '\u05f4', '\u2018', '\u2019', '\u2024',
		'\u2027', '\ufe13', '\ufe52', '\ufe55', '\uff07', '\uff0e', '\uff1a':
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// processorFields is s.split(/\s+/), without empty strings.
func processorFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(jsSpaces, r) })
}

// processTextTransform transforms the case of the text, then puts it in
// full-width forms, then makes small kana full-size, by the keywords of
// textTransform.
//
// https://www.w3.org/TR/css-text-3/#text-transform-property
func processTextTransform(content string, textTransform any, locale string) string {
	value, _ := textTransform.(string)
	if value == "" || value == "none" {
		return content
	}
	keywords := processorFields(value)
	if slices.Contains(keywords, "uppercase") {
		content = processorUpper(content)
	} else if slices.Contains(keywords, "lowercase") {
		content = processorLower(content)
	} else if slices.Contains(keywords, "capitalize") {
		var b strings.Builder
		b.Grow(len(content))
		// For each word...
		for _, word := range segmentWords(content, locale) {
			// ...split into graphemes...
			for i, grapheme := range segmentGraphemes(word) {
				// ...and make the first grapheme uppercase
				if i == 0 {
					grapheme = processorUpper(grapheme)
				}
				b.WriteString(grapheme)
			}
		}
		content = b.String()
	}
	if slices.Contains(keywords, "full-width") {
		content = processorMapCharacters(content, processorFullWidthForms)
	}
	if slices.Contains(keywords, "full-size-kana") {
		content = processorMapCharacters(content, processorKana)
	}
	return content
}

func processTextOverflow(style *Obj, allowSoftWrap bool) (float64, string) {
	display := style.Str("display")

	if lineClamp := style.Get("lineClamp"); display == "block" && truthy(lineClamp) {
		lineLimit, blockEllipsis, hasEllipsis := parseLineClamp(lineClamp)
		if !hasEllipsis {
			blockEllipsis = charHorizontalEllipsis
		}
		if lineLimit != 0 && lineLimit == lineLimit {
			return lineLimit, blockEllipsis
		}
	}

	// Like in browsers, `-webkit-line-clamp` always ends in an ellipsis.
	if display == "-webkit-box" && style.Str("WebkitBoxOrient") == "vertical" {
		if limit := toNumber(style.Get("WebkitLineClamp")); limit > 0 {
			return limit, charHorizontalEllipsis
		}
	}

	if style.Str("textOverflow") == "ellipsis" && style.Str("overflow") == "hidden" && !allowSoftWrap {
		return 1, charHorizontalEllipsis
	}

	return math.Inf(1), ""
}

// canBreakWords returns whether words that don't fit are broken, and whether
// they're broken when measuring the min-content size, which
// `overflowWrap: break-word` doesn't do.
func canBreakWords(wordBreak, overflowWrap string) (allowBreakWord, inMinContent bool) {
	inMinContent = wordBreak == "break-all" || wordBreak == "break-word" || overflowWrap == "anywhere"
	return inMinContent || overflowWrap == "break-word", inMinContent
}

// isCollapsibleWhiteSpace, preservesLineBreaks and preventsSoftWrap are the
// lists of `white-space` values that both text engines use.
func isCollapsibleWhiteSpace(whiteSpace string) bool {
	return whiteSpace == "normal" || whiteSpace == "nowrap" || whiteSpace == "pre-line"
}

func preservesLineBreaks(whiteSpace string) bool {
	return whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "pre-line"
}

func preventsSoftWrap(whiteSpace string) bool {
	return whiteSpace == "pre" || whiteSpace == "nowrap"
}

// collapseTabsAndSpaces is s.replace(/[ \t]+/g, ' ').
func collapseTabsAndSpaces(s string) string {
	if !strings.Contains(s, "\t") && !strings.Contains(s, "  ") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' {
			if !inSpace {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteByte(s[i])
	}
	return b.String()
}

func processWhiteSpace(content, whiteSpace string) processedText {
	p := processedText{
		shouldCollapseTabsAndSpaces: isCollapsibleWhiteSpace(whiteSpace),
		allowSoftWrap:               !preventsSoftWrap(whiteSpace),
	}
	if !preservesLineBreaks(whiteSpace) {
		content = strings.ReplaceAll(content, "\n", charSpace)
	}
	if p.shouldCollapseTabsAndSpaces {
		content = collapseTabsAndSpaces(content)
		content = strings.TrimPrefix(content, " ")
		content = strings.TrimSuffix(content, " ")
	}
	p.processedContent = content
	return p
}

// JavaScript's `.` doesn't match line terminators.
var (
	lineClampDoubleQuoted = regexp.MustCompile(`^(\d+)[` + jsSpaces + `]*"([^\n\r\x{2028}\x{2029}]*)"$`)
	lineClampSingleQuoted = regexp.MustCompile(`^(\d+)[` + jsSpaces + `]*'([^\n\r\x{2028}\x{2029}]*)'$`)
)

// parseLineClamp returns NaN when there's no number.
func parseLineClamp(input any) (limit float64, ellipsis string, hasEllipsis bool) {
	switch input := input.(type) {
	case float64:
		return input, "", false
	case string:
		match := lineClampDoubleQuoted.FindStringSubmatch(input)
		if match == nil {
			match = lineClampSingleQuoted.FindStringSubmatch(input)
		}
		if match != nil {
			return parseFloat(match[1]), match[2], true
		}
	}
	return math.NaN(), "", false
}

// resolveTextAlign returns the physical alignment of lines. `start` and `end`,
// and the initial value, follow the base direction.
func resolveTextAlign(textAlign, direction any) string {
	rtl := direction == "rtl"
	switch textAlign {
	case "left", "right", "center", "justify":
		return textAlign.(string)
	case "end":
		return ternary(rtl, "left", "right")
	}
	return ternary(rtl, "right", "left")
}

// getTabWidth returns the distance between tab stops, from tabSize. It's NaN
// for an invalid length.
func getTabWidth(style *Obj, spaceWidth float64) float64 {
	tabSize := style.Get("tabSize")
	if isNullish(tabSize) {
		tabSize = 8.0
	}
	if length, ok := tabSize.(string); ok {
		if width := lengthToNumber(length, style.NumOr("fontSize", math.NaN()), 1, style, false); width != nil {
			return *width
		}
		return math.NaN()
	}
	return spaceWidth * toNumber(tabSize)
}

// getTabAdvance returns the advance of count tabs at x from the start of the
// line, which move to the next tab stop. Like in browsers, the first one moves
// to the stop after the next when it's closer than half a space.
// https://drafts.csswg.org/css-text-3/#tab-size-property
func getTabAdvance(x float64, count int, tabWidth, spaceWidth float64) float64 {
	if !(tabWidth > 0) {
		return 0
	}
	advance := float64((math.Floor(x/tabWidth)+1)*tabWidth) - x
	if advance < spaceWidth/2 {
		advance += tabWidth
	}
	return advance + float64(float64(count-1)*tabWidth)
}
