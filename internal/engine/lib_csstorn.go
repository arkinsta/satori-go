// SPDX-License-Identifier: MPL-2.0
// Derived from the npm packages css-to-react-native 3.2.0 (MIT, (c) 2016 Jacob Parker and
// Maximilian Stoiber) and camelize 1.0.1 (MIT, (c) James Halliday).

package engine

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

var cssToRNCamel = regexp.MustCompile(`[_.\-](?:\w|$)`)

// getPropertyName converts the name of a property to camel case, except for
// custom properties.
func getPropertyName(prop string) string {
	if len(prop) > 2 && prop[0] == '-' && prop[1] == '-' && valuesIsWord(prop[2]) {
		return prop
	}
	if !strings.ContainsAny(prop, "_.-") {
		return prop
	}
	return cssToRNCamel.ReplaceAllStringFunc(prop, func(m string) string { return strings.ToUpper(m[1:]) })
}

// Token types.

// cssToRNToken returns the value of a node if it matches, or else nil.
type cssToRNToken func(node *cssNode) any

// cssToRNWord matches words with a pattern, and returns the first group.
func cssToRNWord(pattern string, transform func(string) any) cssToRNToken {
	re := regexp.MustCompile(pattern)
	return func(node *cssNode) any {
		if node.typ != "word" {
			return nil
		}
		m := re.FindStringSubmatch(node.value)
		if m == nil {
			return nil
		}
		if transform != nil {
			return transform(m[1])
		}
		return m[1]
	}
}

func cssToRNDiv(value string) cssToRNToken {
	return func(node *cssNode) any {
		if node.typ == "div" && node.value == value {
			return "<token>"
		}
		return nil
	}
}

const cssToRNNumberPattern = `[+-]?(?:\d*\.)?\d+(?:[eE][+-]?\d+)?`

var (
	cssToRNHexColor      = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3,4}){1,2}$`)
	cssToRNColorFunction = regexp.MustCompile(`^(?:rgba?|hsla?|hwb|lab|lch|gray|color)$`)

	cssToRNNone    = cssToRNWord(`^(`+valuesFold("none")+`)$`, nil)
	cssToRNAuto    = cssToRNWord(`^(`+valuesFold("auto")+`)$`, nil)
	cssToRNIdent   = cssToRNWord(`(^-?[_a-zA-Z][_a-zA-Z0-9-]*$)`, nil)
	cssToRNNumber  = cssToRNWord(`^(`+cssToRNNumberPattern+`)$`, func(s string) any { return toNumber(s) })
	cssToRNPercent = cssToRNWord(`^(`+cssToRNNumberPattern+`%)$`, nil)
	cssToRNAngle   = cssToRNWord(`^(`+cssToRNNumberPattern+`(?:`+valuesFold("deg")+`|`+valuesFold("rad")+`))$`,
		func(s string) any { return strings.ToLower(s) })
	// Lengths other than 0 need a unit.
	cssToRNLength = cssToRNWord(`^(0|`+cssToRNNumberPattern+valuesFold("px")+`)$`, func(s string) any {
		return toNumber(strings.TrimRight(s, "pxPX"))
	})
	cssToRNUnsupportedLength = cssToRNWord(`^(`+cssToRNNumberPattern+`(?:`+
		valuesFold("ch|em|ex|rem|vh|vw|vmin|vmax|cm|mm|in|pc|pt")+`))$`, nil)
	cssToRNLine = cssToRNWord(`^(`+valuesFold("none|underline|line-through")+`)$`, nil)

	cssToRNSlash = cssToRNDiv("/")
	cssToRNComma = cssToRNDiv(",")

	cssToRNBorderStyle     = cssToRNWord(`^(solid|dashed|dotted)$`, nil)
	cssToRNDecorationStyle = cssToRNWord(`^(solid|double|dotted|dashed)$`, nil)
	// These aren't anchored, e.g. the value of `wrap-reverse` is `wrap`.
	cssToRNFlexWrap       = cssToRNWord(`(nowrap|wrap|wrap-reverse)`, nil)
	cssToRNFlexDirection  = cssToRNWord(`(row|row-reverse|column|column-reverse)`, nil)
	cssToRNAlignContent   = cssToRNWord(`(flex-(?:start|end)|center|stretch|space-(?:between|around))`, nil)
	cssToRNJustifyContent = cssToRNWord(`(flex-(?:start|end)|center|space-(?:between|around|evenly))`, nil)
	cssToRNFontNormal     = cssToRNWord(`^(normal)$`, nil)
	cssToRNFontStyle      = cssToRNWord(`^(italic)$`, nil)
	cssToRNFontWeight     = cssToRNWord(`^([1-9]00|bold)$`, nil)
	cssToRNFontVariant    = cssToRNWord(`^(small-caps)$`, nil)
)

func cssToRNSpace(node *cssNode) any {
	if node.typ == "space" {
		return "<token>"
	}
	return nil
}

func cssToRNAnyWord(node *cssNode) any {
	if node.typ == "word" {
		return node.value
	}
	return nil
}

func cssToRNColor(node *cssNode) any {
	switch node.typ {
	case "word":
		if cssToRNHexColor.MatchString(node.value) || node.value == "transparent" {
			return node.value
		}
		// css-color-keywords is color-name without two of the names, and `in`
		// also finds the properties of Object.prototype.
		if _, ok := colorNames[node.value]; ok && node.value != "cyan" && node.value != "magenta" {
			return node.value
		}
		switch node.value {
		case "constructor", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable", "toLocaleString",
			"toString", "valueOf", "__proto__", "__defineGetter__", "__defineSetter__", "__lookupGetter__",
			"__lookupSetter__":
			return node.value
		}
	case "function":
		if cssToRNColorFunction.MatchString(node.value) {
			return stringifyValue(node)
		}
	}
	return nil
}

func cssToRNString(node *cssNode) any {
	if node.typ != "string" {
		return nil
	}
	s := node.value
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	// Escapes are UTF-16 code units.
	var units []uint16
	flush := func() {
		b.WriteString(string(utf16.Decode(units)))
		units = units[:0]
	}
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			flush()
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i + 1
		for j < len(s) && j < i+7 && strings.IndexByte("0123456789abcdefABCDEF", s[j]) >= 0 {
			j++
		}
		space := valuesSpaceAt(s, j)
		if j > i+1 && (j == len(s) || space > 0) {
			code, _ := strconv.ParseUint(s[i+1:j], 16, 32)
			units = append(units, uint16(code))
			i = j + space
			continue
		}
		i++ // Other backslashes are removed.
	}
	flush()
	// A backslash that was itself escaped is removed as well.
	return strings.ReplaceAll(b.String(), `\`, "")
}

// Token streams.

type cssToRNStream struct {
	index, rewindIndex int
	nodes              []*cssNode
	functionName       string
	lastValue          any
}

func (s *cssToRNStream) hasTokens() bool { return s.index < len(s.nodes) }

func (s *cssToRNStream) match(tokens ...cssToRNToken) any {
	if !s.hasTokens() {
		return nil
	}
	for _, token := range tokens {
		if value := token(s.nodes[s.index]); value != nil {
			s.index++
			s.lastValue = value
			return value
		}
	}
	return nil
}

func (s *cssToRNStream) matches(tokens ...cssToRNToken) bool { return s.match(tokens...) != nil }

func (s *cssToRNStream) expect(tokens ...cssToRNToken) any {
	value := s.match(tokens...)
	if value == nil {
		s.throw()
	}
	return value
}

func (s *cssToRNStream) expectFunction() *cssToRNStream {
	if !s.hasTokens() || s.nodes[s.index].typ != "function" {
		s.throw()
	}
	node := s.nodes[s.index]
	s.index++
	s.lastValue = nil
	return &cssToRNStream{nodes: node.nodes, functionName: node.value}
}

func (s *cssToRNStream) expectEmpty() {
	if s.hasTokens() {
		s.throw()
	}
}

// throw reports an unexpected token. Callers replace the message.
func (s *cssToRNStream) throw() {
	if !s.hasTokens() {
		throw("Unexpected end")
	}
	throw("Unexpected token type: %s", s.nodes[s.index].typ)
}

func (s *cssToRNStream) saveRewindPoint() { s.rewindIndex = s.index }

func (s *cssToRNStream) rewind() {
	s.index = s.rewindIndex
	s.lastValue = nil
}

// Transforms of shorthands.

var cssToRNTransforms = map[string]func(*cssToRNStream) *Obj{
	"aspectRatio": func(s *cssToRNStream) *Obj {
		ratio := s.expect(cssToRNNumber).(float64)
		if s.hasTokens() {
			s.expect(cssToRNSlash)
			ratio /= s.expect(cssToRNNumber).(float64)
		}
		return obj("aspectRatio", ratio)
	},
	"background": func(s *cssToRNStream) *Obj {
		return obj("backgroundColor", s.expect(cssToRNColor))
	},
	"border":       cssToRNBorder,
	"borderColor":  cssToRNDirections("border", "Color", cssToRNSides, cssToRNColor),
	"borderRadius": cssToRNDirections("border", "Radius", [4]string{"TopLeft", "TopRight", "BottomRight", "BottomLeft"}, cssToRNLengths...),
	"borderWidth":  cssToRNDirections("border", "Width", cssToRNSides, cssToRNLengths...),
	"boxShadow": func(s *cssToRNStream) *Obj {
		offset, radius, color := cssToRNShadow(s)
		return obj("shadowOffset", offset, "shadowRadius", radius, "shadowColor", color, "shadowOpacity", 1.0)
	},
	"flex":       cssToRNFlex,
	"flexFlow":   cssToRNFlexFlow,
	"font":       cssToRNFont,
	"fontFamily": func(s *cssToRNStream) *Obj { return obj("fontFamily", cssToRNFontFamily(s)) },
	"fontVariant": func(s *cssToRNStream) *Obj {
		values := []any{s.expect(cssToRNIdent)}
		for s.hasTokens() {
			s.expect(cssToRNSpace)
			values = append(values, s.expect(cssToRNIdent))
		}
		return obj("fontVariant", values)
	},
	"fontWeight": func(s *cssToRNStream) *Obj { return obj("fontWeight", s.expect(cssToRNAnyWord)) },
	"margin":     cssToRNDirections("margin", "", cssToRNSides, cssToRNLength, cssToRNUnsupportedLength, cssToRNPercent, cssToRNAuto),
	"padding":    cssToRNDirections("padding", "", cssToRNSides, cssToRNLengths...),
	"placeContent": func(s *cssToRNStream) *Obj {
		align := s.expect(cssToRNAlignContent)
		var justify any = "stretch"
		if s.hasTokens() {
			s.expect(cssToRNSpace)
			justify = s.expect(cssToRNJustifyContent)
		}
		s.expectEmpty()
		return obj("alignContent", align, "justifyContent", justify)
	},
	"shadowOffset": func(s *cssToRNStream) *Obj { return obj("shadowOffset", cssToRNShadowOffset(s)) },
	"textShadow": func(s *cssToRNStream) *Obj {
		offset, radius, color := cssToRNShadow(s)
		return obj("textShadowOffset", offset, "textShadowRadius", radius, "textShadowColor", color)
	},
	"textShadowOffset": func(s *cssToRNStream) *Obj { return obj("textShadowOffset", cssToRNShadowOffset(s)) },
	"textDecoration":   cssToRNTextDecoration,
	"textDecorationLine": func(s *cssToRNStream) *Obj {
		var lines []string
		for s.hasTokens() {
			if len(lines) > 0 {
				s.expect(cssToRNSpace)
			}
			lines = append(lines, strings.ToLower(s.expect(cssToRNLine).(string)))
		}
		return obj("textDecorationLine", cssToRNJoinLines(lines))
	},
	"transform": cssToRNTransform,
}

var (
	cssToRNSides   = [4]string{"Top", "Right", "Bottom", "Left"}
	cssToRNLengths = []cssToRNToken{cssToRNLength, cssToRNUnsupportedLength, cssToRNPercent}
)

func cssToRNDirections(prefix, suffix string, directions [4]string, types ...cssToRNToken) func(*cssToRNStream) *Obj {
	return func(s *cssToRNStream) *Obj {
		values := []any{s.expect(types...)}
		for len(values) < 4 && s.hasTokens() {
			s.expect(cssToRNSpace)
			values = append(values, s.expect(types...))
		}
		s.expectEmpty()
		for i := len(values); i < 4; i++ {
			values = append(values, values[max(i-2, 0)])
		}
		result := obj()
		for i, direction := range directions {
			result.Set(prefix+direction+suffix, values[i])
		}
		return result
	}
}

// cssToRNJoinLines sorts text decoration lines, with underline before
// line-through.
func cssToRNJoinLines(lines []string) string {
	slices.Sort(lines)
	slices.Reverse(lines)
	return strings.Join(lines, " ")
}

// cssToRNOr is `value !== undefined ? value : fallback`.
func cssToRNOr(value, fallback any) any {
	if value == nil {
		return fallback
	}
	return value
}

func cssToRNBorder(s *cssToRNStream) *Obj {
	if s.matches(cssToRNNone) {
		s.expectEmpty()
		return obj("borderWidth", 0.0, "borderColor", "black", "borderStyle", "solid")
	}
	var width, color, style any
	for parts := 0; parts < 3 && s.hasTokens(); parts++ {
		if parts != 0 {
			s.expect(cssToRNSpace)
		}
		if width == nil && s.matches(cssToRNLength, cssToRNUnsupportedLength) {
			width = s.lastValue
		} else if color == nil && s.matches(cssToRNColor) {
			color = s.lastValue
		} else if style == nil && s.matches(cssToRNBorderStyle) {
			style = s.lastValue
		} else {
			s.throw()
		}
	}
	s.expectEmpty()
	return obj("borderWidth", cssToRNOr(width, 1.0), "borderColor", cssToRNOr(color, "black"), "borderStyle", cssToRNOr(style, "solid"))
}

func cssToRNFlex(s *cssToRNStream) *Obj {
	if s.matches(cssToRNNone) {
		s.expectEmpty()
		return obj("flexGrow", 0.0, "flexShrink", 0.0, "flexBasis", "auto")
	}
	s.saveRewindPoint()
	if s.matches(cssToRNAuto) && !s.hasTokens() {
		return obj("flexGrow", 1.0, "flexShrink", 1.0, "flexBasis", "auto")
	}
	s.rewind()

	var grow, shrink, basis any
	for parts := 0; parts < 2 && s.hasTokens(); parts++ {
		if parts != 0 {
			s.expect(cssToRNSpace)
		}
		if grow == nil && s.matches(cssToRNNumber) {
			grow = s.lastValue
			s.saveRewindPoint()
			if s.matches(cssToRNSpace) && s.matches(cssToRNNumber) {
				shrink = s.lastValue
			} else {
				s.rewind()
			}
		} else if basis == nil && s.matches(cssToRNLengths...) {
			basis = s.lastValue
		} else if basis == nil && s.matches(cssToRNAuto) {
			basis = "auto"
		} else {
			s.throw()
		}
	}
	s.expectEmpty()
	return obj("flexGrow", cssToRNOr(grow, 1.0), "flexShrink", cssToRNOr(shrink, 1.0), "flexBasis", cssToRNOr(basis, 0.0))
}

func cssToRNFlexFlow(s *cssToRNStream) *Obj {
	var wrap, direction any
	for parts := 0; parts < 2 && s.hasTokens(); parts++ {
		if parts != 0 {
			s.expect(cssToRNSpace)
		}
		if wrap == nil && s.matches(cssToRNFlexWrap) {
			wrap = s.lastValue
		} else if direction == nil && s.matches(cssToRNFlexDirection) {
			direction = s.lastValue
		} else {
			s.throw()
		}
	}
	s.expectEmpty()
	return obj("flexWrap", cssToRNOr(wrap, "nowrap"), "flexDirection", cssToRNOr(direction, "row"))
}

func cssToRNFont(s *cssToRNStream) *Obj {
	var style, weight, lineHeight any
	var variant []any
	for matched := 0; matched < 3 && s.hasTokens(); matched++ {
		if s.matches(cssToRNFontNormal) {
			// Sets nothing.
		} else if style == nil && s.matches(cssToRNFontStyle) {
			style = s.lastValue
		} else if weight == nil && s.matches(cssToRNFontWeight) {
			weight = s.lastValue
		} else if variant == nil && s.matches(cssToRNFontVariant) {
			variant = []any{s.lastValue}
		} else {
			break
		}
		s.expect(cssToRNSpace)
	}
	size := s.expect(cssToRNLength, cssToRNUnsupportedLength)
	if s.matches(cssToRNSlash) {
		lineHeight = s.expect(cssToRNLength, cssToRNUnsupportedLength)
	}
	s.expect(cssToRNSpace)
	family := cssToRNFontFamily(s)
	if variant == nil {
		variant = []any{}
	}
	out := obj("fontStyle", cssToRNOr(style, "normal"), "fontWeight", cssToRNOr(weight, "normal"),
		"fontVariant", variant, "fontSize", size, "fontFamily", family)
	if lineHeight != nil {
		out.Set("lineHeight", lineHeight)
	}
	return out
}

func cssToRNFontFamily(s *cssToRNStream) string {
	var family string
	if s.matches(cssToRNString) {
		family = s.lastValue.(string)
	} else {
		words := []string{s.expect(cssToRNIdent).(string)}
		for s.hasTokens() {
			s.expect(cssToRNSpace)
			words = append(words, s.expect(cssToRNIdent).(string))
		}
		family = strings.Join(words, " ")
	}
	s.expectEmpty()
	return family
}

func cssToRNShadowOffset(s *cssToRNStream) *Obj {
	width := s.expect(cssToRNLength)
	height := width
	if s.matches(cssToRNSpace) {
		height = s.expect(cssToRNLength)
	}
	s.expectEmpty()
	return obj("width", width, "height", height)
}

func cssToRNShadow(s *cssToRNStream) (offset *Obj, radius, color any) {
	if s.matches(cssToRNNone) {
		s.expectEmpty()
		return obj("width", 0.0, "height", 0.0), 0.0, "black"
	}
	var x, y any
	for first := true; s.hasTokens(); first = false {
		if !first {
			s.expect(cssToRNSpace)
		}
		if x == nil && s.matches(cssToRNLength, cssToRNUnsupportedLength) {
			x = s.lastValue
			s.expect(cssToRNSpace)
			y = s.expect(cssToRNLength, cssToRNUnsupportedLength)
			s.saveRewindPoint()
			if s.matches(cssToRNSpace) && s.matches(cssToRNLength, cssToRNUnsupportedLength) {
				radius = s.lastValue
			} else {
				s.rewind()
			}
		} else if color == nil && s.matches(cssToRNColor) {
			color = s.lastValue
		} else {
			s.throw()
		}
	}
	if x == nil {
		s.throw()
	}
	return obj("width", x, "height", y), cssToRNOr(radius, 0.0), cssToRNOr(color, "black")
}

func cssToRNTextDecoration(s *cssToRNStream) *Obj {
	var line, style, color any
	for first := true; s.hasTokens(); first = false {
		if !first {
			s.expect(cssToRNSpace)
		}
		if line == nil && s.matches(cssToRNLine) {
			lines := []string{strings.ToLower(s.lastValue.(string))}
			s.saveRewindPoint()
			if lines[0] != "none" && s.matches(cssToRNSpace) && s.matches(cssToRNLine) {
				lines = append(lines, strings.ToLower(s.lastValue.(string)))
			} else {
				s.rewind()
			}
			line = cssToRNJoinLines(lines)
		} else if style == nil && s.matches(cssToRNDecorationStyle) {
			style = s.lastValue
		} else if color == nil && s.matches(cssToRNColor) {
			color = s.lastValue
		} else {
			s.throw()
		}
	}
	return obj("textDecorationLine", cssToRNOr(line, "none"), "textDecorationColor", cssToRNOr(color, "black"),
		"textDecorationStyle", cssToRNOr(style, "solid"))
}

func cssToRNTransform(s *cssToRNStream) *Obj {
	var functions [][]any
	for s.hasTokens() {
		if len(functions) > 0 {
			s.expect(cssToRNSpace)
		}
		f := s.expectFunction()
		name := f.functionName
		var x, y any
		switch name {
		case "perspective", "scaleX", "scaleY":
			x = f.expect(cssToRNNumber)
		case "translateX", "translateY":
			x = f.expect(cssToRNLength)
		case "rotate", "rotateX", "rotateY", "rotateZ", "skewX", "skewY":
			x = f.expect(cssToRNAngle)
		case "scale", "translate", "skew":
			token := cssToRNNumber
			if name == "translate" {
				token, y = cssToRNLength, 0.0
			} else if name == "skew" {
				token, y = cssToRNAngle, "0deg"
			}
			x = f.expect(token)
			if f.hasTokens() {
				f.expect(cssToRNComma)
				y = f.expect(token)
			}
		default:
			throw("Unexpected function: %s", name)
		}
		f.expectEmpty()
		if y == nil {
			functions = append(functions, []any{obj(name, x)})
		} else {
			functions = append(functions, []any{obj(name+"Y", y), obj(name+"X", x)})
		}
	}
	slices.Reverse(functions)
	transforms := []any{}
	for _, f := range functions {
		transforms = append(transforms, f...)
	}
	return obj("transform", transforms)
}

var cssToRNNumberOrLength = regexp.MustCompile(`^(` + cssToRNNumberPattern + `)(?:` + valuesFold("px") + `)?$`)

// cssToRNRawValue returns a float64, bool, jsNull, nil for undefined, or the
// value.
func cssToRNRawValue(value string) any {
	if m := cssToRNNumberOrLength.FindStringSubmatch(value); m != nil {
		return toNumber(m[1])
	}
	// The pattern is /^true|false$/i: starts with true, or ends with false.
	if len(value) >= 4 && valuesEqualFold(value[:4], "true") {
		return true
	}
	if len(value) >= 5 && valuesEqualFold(value[len(value)-5:], "false") {
		return false
	}
	if valuesEqualFold(value, "null") {
		return jsNull
	}
	if valuesEqualFold(value, "undefined") {
		return nil
	}
	return value
}

// getStylesForProperty parses a value, and expands shorthands. Values are
// float64, string, bool, jsNull, nil, []any, and *Obj for offsets, with width
// and height. It throws for invalid shorthands, with the message of builds that
// aren't for production, and without their warnings.
func getStylesForProperty(name, value string, allowShorthand bool) *Obj {
	value = jsTrim(value)
	transform := cssToRNTransforms[name]
	if !allowShorthand || transform == nil {
		return obj(name, cssToRNRawValue(value))
	}
	var result *Obj
	if err := tryCatch(func() { result = transform(&cssToRNStream{nodes: parseValue(value)}) }); err != nil {
		throw("Failed to parse declaration \"%s: %s\"", name, value)
	}
	return result
}
