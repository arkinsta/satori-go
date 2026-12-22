// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/utils.ts.

package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// jsSpaceClass is the inside of a character class that matches what \s does in
// JavaScript.
const jsSpaceClass = `\t-\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

func isJSSpaceRune(r rune) bool {
	if r < utf8.RuneSelf {
		return r == ' ' || r >= '\t' && r <= '\r'
	}
	return strings.ContainsRune(jsSpaces, r)
}

// splitJSSpaces is s.trim().split(/\s+/): an empty string has one empty part.
func splitJSSpaces(s string) []string {
	parts := strings.FieldsFunc(s, isJSSpaceRune)
	if len(parts) == 0 {
		return []string{""}
	}
	return parts
}

// jsonQuote is JSON.stringify(s).
func jsonQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte("01"[r>>4])
			b.WriteByte("0123456789abcdef"[r&15])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func isReactElement(node any) (*Element, bool) {
	e, ok := node.(*Element)
	return e, ok && e != nil
}

// maxChildrenNesting bounds the nesting of arrays and fragments of children.
const maxChildrenNesting = 1000

// normalizeChildren flattens children, and joins texts next to each other. The
// result has strings and elements only.
func normalizeChildren(children any) []any {
	var res []any
	var texts []string
	flush := func() {
		if len(texts) > 0 {
			res = append(res, strings.Join(texts, ""))
			texts = texts[:0]
		}
	}
	var walk func(value any, depth int)
	walk = func(value any, depth int) {
		if depth > maxChildrenNesting {
			throw("The children are nested too deeply.")
		}
		switch value := value.(type) {
		case string:
			texts = append(texts, value)
		case float64, int:
			texts = append(texts, str(value))
		case []any:
			for _, item := range value {
				walk(item, depth+1)
			}
		case *Element:
			if value == nil {
				return
			}
			// Fragments are replaced by their children.
			if value.Type == fragmentType {
				walk(value.Props.Get("children"), depth+1)
				return
			}
			flush()
			res = append(res, value)
		}
	}
	walk(children, 0)
	flush()
	return res
}

// splitDimension splits a number with an optional unit, e.g. `10px`, `-.5em` or
// `50%`. The unit is lowercase.
func splitDimension(s string) (value float64, unit string, ok bool) {
	n := numberPrefix(s)
	if n == 0 {
		return 0, "", false
	}
	unit = s[n:]
	if unit != "%" {
		for i := 0; i < len(unit); i++ {
			if c := unit[i] | 0x20; c < 'a' || c > 'z' {
				return 0, "", false
			}
		}
		unit = strings.ToLower(unit)
	}
	return parseFloat(s[:n]), unit, true
}

// isMathFunction is MATH_FUNCTION.test(s).
func isMathFunction(s string) bool {
	return strings.IndexByte(s, '(') > 0 && mathFunction.MatchString(s)
}

// lengthToNumber converts a length to px, or an angle to degrees. Percentages
// are of baseLength if percentage is set, also in math functions like calc().
// It returns nil for other values.
func lengthToNumber(length any, baseFontSize, baseLength float64, inheritedStyle *Obj, percentage bool) *float64 {
	var s string
	switch length := length.(type) {
	case float64:
		return ptr(length)
	case string:
		s = jsTrim(length)
	default:
		return nil
	}

	if isMathFunction(s) {
		m := parseMath(s, func(part string) *float64 {
			return lengthToNumber(part, baseFontSize, baseLength, inheritedStyle, false)
		})
		if m == nil || m.typ != "length" || m.percentage && !percentage {
			return nil
		}
		if value := m.evaluate(baseLength); isFinite(value) {
			return ptr(value)
		}
		return nil
	}

	value, unit, ok := splitDimension(s)
	if !ok {
		return nil
	}
	switch unit {
	case "", "px":
		return ptr(value)
	case "in":
		return ptr(value * 96)
	case "cm":
		return ptr(value * cssCentimeter)
	case "mm":
		return ptr(value * cssMillimeter)
	case "q":
		return ptr(value * cssQuarterMillimeter)
	case "pt":
		return ptr(value * cssPoint)
	case "pc":
		return ptr(value * 16)
	}

	viewportWidth := inheritedStyle.NumOr("_viewportWidth", math.NaN())
	viewportHeight := inheritedStyle.NumOr("_viewportHeight", math.NaN())
	switch unit {
	case "em":
		return ptr(value * baseFontSize)
	case "rem":
		return ptr(value * 16)
	case "ch":
		// The width of `0` in the font, see fontLoader.getChRatio.
		ratio := inheritedStyle.NumOr("_chRatio", 0)
		if ratio == 0 {
			ratio = 0.5
		}
		return ptr(value * baseFontSize * ratio)
	case "ex":
		// The x-height is about half the font size.
		return ptr(value * baseFontSize * 0.5)
	// The small, large and dynamic viewports of an image are the same. Container
	// units are of the viewport without a query container.
	case "vw", "cqw", "cqi", "svw", "lvw", "dvw", "vi", "svi", "lvi", "dvi":
		return ptr(truncInt(value * viewportWidth / 100))
	case "vh", "cqh", "cqb", "svh", "lvh", "dvh", "vb", "svb", "lvb", "dvb":
		return ptr(truncInt(value * viewportHeight / 100))
	case "vmin", "cqmin", "svmin", "lvmin", "dvmin":
		return ptr(truncInt(value * math.Min(viewportWidth, viewportHeight) / 100))
	case "vmax", "cqmax", "svmax", "lvmax", "dvmax":
		return ptr(truncInt(value * math.Max(viewportWidth, viewportHeight) / 100))
	case "lh":
		// The line height of the element, as it's inherited. `normal` is about 1.2
		// times the font size.
		lineHeight, ok := inheritedStyle.Num("lineHeight")
		if !ok {
			lineHeight = 1.2
		}
		return ptr(value * lineHeight * baseFontSize)
	case "rlh":
		return ptr(value * 1.2 * 16)
	case "%":
		if percentage {
			return ptr(value / 100 * baseLength)
		}
		return nil
	case "deg", "rad", "turn", "grad":
		return ptr(calcDegree(numStr(value) + unit))
	}
	return nil
}

// Absolute lengths in px, rounded like JavaScript does:
// https://www.w3.org/TR/css-values-4/#absolute-lengths
var (
	cssCentimeter        = float64Div(96, 2.54)
	cssMillimeter        = float64Div(96, 25.4)
	cssQuarterMillimeter = float64Div(96, 101.6)
	cssPoint             = float64Div(96, 72)
)

// float64Div divides at run time: constant expressions are exact in Go.
func float64Div(a, b float64) float64 { return a / b }

func calcDegree(deg string) float64 {
	value, unit := parseCSSDimension(deg)
	switch unit {
	case "deg":
		return value
	case "rad":
		return value * 180 / math.Pi
	case "turn":
		return value * 360
	case "grad":
		return 0.9 * value
	}
	return math.NaN()
}

// checkValue returns the value of a field in m, or the fallback. It throws for
// other values when there's a property. Null values are returned as jsNull.
func checkValue(field any, m *Obj, fallback any, property string) any {
	if field != nil {
		if value := m.Get(str(field)); value != nil {
			return value
		}
		if property != "" {
			keys := m.Keys()
			for i, key := range keys {
				keys[i] = `"` + key + `"`
			}
			throw(`Invalid value for CSS property "%s". Allowed values: %s. Received: "%s".`,
				property, strings.Join(keys, " | "), str(field))
		}
	}
	return fallback
}

// wordSeparators are the separators of words:
// https://drafts.csswg.org/css-text/#word-separator
var wordSeparators = map[string]bool{
	"\u0020": true, "\u00a0": true, "\u1361": true, "\U00010100": true,
	"\U00010101": true, "\u1039": true, "\u1091": true, "\n": true,
}

// segmentWords splits text into words, like Intl.Segmenter. Words around a
// non-breaking space are joined.
func segmentWords(content, _ string) []string {
	var output []string
	state := -1
	rest := content
	start, end := 0, 0 // the last word is content[start:end]
	joinNext := false
	for len(rest) > 0 {
		var word string
		word, rest, state = uniseg.FirstWordInString(rest, state)
		next := end + len(word)
		switch {
		case joinNext:
			joinNext = false
		case word == "\u00a0":
			joinNext = true
		default:
			if end > start {
				output = append(output, content[start:end])
			}
			start = end
		}
		end = next
	}
	if end > start {
		output = append(output, content[start:end])
	}
	return output
}

// segmentGraphemes splits text into grapheme clusters, like Intl.Segmenter.
func segmentGraphemes(content string) []string {
	if content == "" {
		return nil
	}
	if isPlainASCII(content) {
		output := make([]string, len(content))
		for i := range content {
			output[i] = content[i : i+1]
		}
		return output
	}
	output := make([]string, 0, len(content)/2+1)
	state := -1
	rest := content
	start, end := 0, 0
	conjunct := false // whether the last cluster ends in a consonant and a linker
	for len(rest) > 0 {
		var cluster string
		cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
		if end > start {
			if first, _ := utf8.DecodeRuneInString(cluster); !conjunct || !isConjunctConsonant(first) {
				output = append(output, content[start:end])
				start = end
			}
		}
		end += len(cluster)
		conjunct = endsInConjunctLinker(cluster)
	}
	return append(output, content[start:end])
}

func isPlainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf || s[i] == '\r' {
			return false
		}
	}
	return true
}

// splitImages splits the graphemes that are drawn as images, like emojis, from
// the text around them. Words can have them, e.g. consecutive keycaps are one
// word.
func splitImages(text string, isImage func(grapheme string) bool) []string {
	graphemes := segmentGraphemes(text)
	var parts []string
	found := false
	start, end := 0, 0
	for _, grapheme := range graphemes {
		if isImage(grapheme) {
			found = true
			if end > start {
				parts = append(parts, text[start:end])
			}
			parts = append(parts, grapheme)
			start = end + len(grapheme)
		}
		end += len(grapheme)
	}
	if !found {
		return []string{text}
	}
	if end > start {
		parts = append(parts, text[start:end])
	}
	return parts
}

// xmlString builds safe SVG markup from element names, attributes, and
// serialized children.
func xmlString(typ string, attrs *Obj, children string) string {
	assertValidXMLName(typ, "element")
	var b strings.Builder
	b.Grow(len(children) + 2*len(typ) + 32*attrs.Len() + 8)
	b.WriteByte('<')
	b.WriteString(typ)
	if attrs != nil {
		for _, e := range attrs.entries {
			if e.val == nil {
				continue
			}
			assertValidXMLName(e.key, "attribute")
			b.WriteByte(' ')
			b.WriteString(e.key)
			b.WriteString(`="`)
			b.WriteString(escapeXML(e.val))
			b.WriteByte('"')
		}
	}
	if children == "" {
		b.WriteString("/>")
		return b.String()
	}
	b.WriteByte('>')
	b.WriteString(children)
	b.WriteString("</")
	b.WriteString(typ)
	b.WriteByte('>')
	return b.String()
}

func isXMLNameStart(r rune) bool {
	switch {
	case r < utf8.RuneSelf:
		return r == ':' || r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z'
	case r < 0x370:
		return r >= 0xc0 && r != 0xd7 && r != 0xf7 && r <= 0x2ff
	case r <= 0x1fff:
		return r != 0x37e
	}
	return r == 0x200c || r == 0x200d || r >= 0x2070 && r <= 0x218f ||
		r >= 0x2c00 && r <= 0x2fef || r >= 0x3001 && r <= 0xd7ff ||
		r >= 0xf900 && r <= 0xfdcf || r >= 0xfdf0 && r <= 0xfffd
}

// assertValidXMLName throws for names that can't be escaped, like React.
func assertValidXMLName(name, kind string) {
	valid := name != "" && utf8.ValidString(name)
	for i, r := range name {
		if !isXMLNameStart(r) && (i == 0 || !(r == '-' || r == '.' || r >= '0' && r <= '9' ||
			r == 0xb7 || r >= 0x300 && r <= 0x36f || r == 0x203f || r == 0x2040)) {
			valid = false
			break
		}
	}
	if !valid {
		throw("Invalid XML %s name: %s", kind, jsonQuote(name))
	}
}

var xmlEscaper = strings.NewReplacer(`"`, "&quot;", "&", "&amp;", "'", "&#39;", "<", "&lt;", ">", "&gt;")

// escapeXML is escapeXMLAttribute and escapeXMLText.
func escapeXML(value any) string {
	switch value := value.(type) {
	case float64:
		return numStr(value)
	case int:
		return strconv.Itoa(value)
	case bool:
		return strconv.FormatBool(value)
	}
	s := str(value)
	if !strings.ContainsAny(s, `"&'<>`) {
		return s
	}
	return xmlEscaper.Replace(s)
}

func parseViewBox(viewBox string) []float64 {
	if viewBox == "" {
		return nil
	}
	values := []float64{}
	for _, part := range strings.FieldsFunc(viewBox, func(r rune) bool { return r == ',' || r == ' ' }) {
		values = append(values, toNumber(part))
	}
	return values
}

func reportInvalidLength(x any, property, expected string, onError func(error)) {
	if onError == nil {
		return
	}
	forProperty := ""
	if property != "" {
		forProperty = ` for "` + property + `"`
	}
	onError(&jsError{`Invalid value "` + str(x) + `"` + forProperty + ". Expected " + expected + "."})
}

func asPointPercentageLength(x any, property string, onError func(error)) any {
	return asLength(x, property, "a number or a percentage value (e.g., \"50%\")", onError)
}

func asPointAutoPercentageLength(x any, property string, onError func(error)) any {
	// Keywords are case-insensitive.
	if s, ok := x.(string); ok && strings.ToLower(jsTrim(s)) == "auto" {
		return "auto"
	}
	return asLength(x, property, "a number, \"auto\", or a percentage value (e.g., \"50%\")", onError)
}

func asLength(x any, property, expected string, onError func(error)) any {
	switch x := x.(type) {
	case nil, nullType:
		return nil
	case float64, *calcLength, *fitContent:
		return x
	case string:
		if strings.HasSuffix(x, "%") {
			if percentage := parseFloat(x[:len(x)-1]); percentage == percentage {
				return numStr(percentage) + "%"
			}
			expected = "a percentage value (e.g., \"50%\")"
		}
	}
	reportInvalidLength(x, property, expected, onError)
	return nil
}

var sizingKeywords = map[string]string{
	"min-content": "min-content",
	"max-content": "max-content",
	"fit-content": "fit-content",
	"stretch":     "stretch",
	// Prefixed aliases, like in Chrome.
	"-webkit-min-content":    "min-content",
	"-webkit-max-content":    "max-content",
	"-webkit-fit-content":    "fit-content",
	"-webkit-fill-available": "stretch",
}

var fitContentSize = regexp.MustCompile(`^fit-content\([` + jsSpaceClass + `]*([\d.]+)(px|%)[` + jsSpaceClass + `]*\)$`)

// asSize is a size of `width`, `height`, their minimums and maximums, or
// `flexBasis`: a length, or a sizing keyword. `content` is only a flex basis,
// and `auto` isn't a minimum or maximum.
func asSize(x any, property string, onError func(error)) any {
	isMin, isMax := strings.HasPrefix(property, "min"), strings.HasPrefix(property, "max")
	if s, ok := x.(string); ok {
		value := strings.ToLower(jsTrim(s))
		if keyword, ok := sizingKeywords[value]; ok {
			return keyword
		}
		if value == "content" && property == "flexBasis" {
			return "content"
		}
		if m := fitContentSize.FindStringSubmatch(value); m != nil {
			limit := parseFloat(m[1])
			if m[2] == "%" {
				return &fitContent{numStr(limit) + "%"}
			}
			return &fitContent{limit}
		}
		// Maximums without a limit, and `auto`, the initial minimum, are unset.
		if value == "none" && isMax || value == "auto" && isMin {
			return nil
		}
	}
	if isMin || isMax {
		return asPointPercentageLength(x, property, onError)
	}
	return asPointAutoPercentageLength(x, property, onError)
}

func splitByBreakOpportunities(content, wordBreak string) (words []string, requiredBreaks []bool) {
	switch wordBreak {
	case "break-all":
		return segmentGraphemes(content), nil
	case "keep-all":
		return segmentWords(content, ""), nil
	}
	last := 0
	requiredBreaks = []bool{false}
	for _, bk := range lineBreaks(content) {
		words = append(words, content[last:bk.position])
		requiredBreaks = append(requiredBreaks, bk.required)
		last = bk.position
	}
	return words, requiredBreaks
}

// midline converts camel case to kebab case.
func midline(s string) string {
	i := strings.IndexFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	b.WriteString(s[:i])
	for ; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b.WriteByte('-')
			b.WriteByte(c + 'a' - 'A')
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// splitEffects splits a value at the separators outside of parentheses.
func splitEffects(input string, isSeparator func(c byte) bool) []string {
	var result []string
	l, parenCount := 0, 0
	for i := 0; i < len(input); i++ {
		c := input[i]
		if c == '(' {
			parenCount++
		} else if c == ')' {
			parenCount--
		}
		if parenCount == 0 && (isSeparator == nil && c == ',' || isSeparator != nil && isSeparator(c)) {
			result = append(result, jsTrim(input[l:i]))
			l = i + 1
		}
	}
	return append(result, jsTrim(input[l:]))
}

// maxBalancedLines: like in Chrome, paragraphs with more lines aren't balanced.
const maxBalancedLines = 6

// pickBalancedLimit returns the width limit that balances the lines of a
// paragraph, from the narrowest one that doesn't add a line to the available
// width. Like the score-based line breaker of Chrome, the lines with the least
// sum of squared space left at their ends win, and the narrower limit on ties.
// layout returns the widths of the lines with a limit, or nil if the number of
// lines changes.
func pickBalancedLimit(narrowest, available float64, layout func(limit float64) []float64) float64 {
	best := narrowest
	bestScore := math.Inf(1)
	steps := math.Min(64, math.Max(1, math.Ceil(available-narrowest)))
	for i := 0.0; i <= steps; i++ {
		limit := narrowest + float64((available-narrowest)*i)/steps
		widths := layout(limit)
		if widths == nil {
			continue
		}
		score := 0.0
		for _, w := range widths {
			score += float64((available - w) * (available - w))
		}
		if score < bestScore-1e-6 {
			bestScore = score
			best = limit
		}
	}
	return best
}

// roundToLayout rounds a value of the layout, e.g. the height of a line, to a
// multiple of 1 / layoutScale, or not with 0, see toLayoutScale.
func roundToLayout(value, layoutScale float64) float64 {
	if layoutScale == 0 || layoutScale != layoutScale {
		return value
	}
	return jsRound(value*layoutScale) / layoutScale
}

// toLayoutScale is the scale that layouts are rounded at: like in browsers,
// they're finer than device pixels, at 1/64 px, which keeps text where it is,
// and boxes are drawn at device pixels instead, see snapToDevicePixels. Layouts
// aren't rounded with 0.
func toLayoutScale(pointScaleFactor float64) float64 {
	if pointScaleFactor == 0 {
		return 0
	}
	return math.Max(64, pointScaleFactor)
}

// snapToDevicePixels rounds a position to device pixels, multiples of
// 1 / pointScaleFactor, or not with 0. Like in browsers, the edges of boxes and
// the baselines of text are drawn at device pixels, but text isn't horizontally.
func snapToDevicePixels(value, pointScaleFactor float64) float64 {
	if pointScaleFactor == 0 {
		return value
	}
	return jsRound(value*pointScaleFactor) / pointScaleFactor
}

// roundUpToLayout rounds a size up to a multiple of 1 / layoutScale, so that
// rounding the layout to it doesn't make text wrap. Layouts that aren't rounded,
// with 0, are computed with 32-bit floats, so a small margin keeps them from
// making it smaller. epsilon absorbs floating point errors.
func roundUpToLayout(value, layoutScale, epsilon float64) float64 {
	if layoutScale == 0 || layoutScale != layoutScale {
		return value + 1e-3
	}
	return math.Ceil(float64(value*layoutScale)-epsilon) / layoutScale
}
