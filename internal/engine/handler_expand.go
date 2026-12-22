// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/expand.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// This file expands the CSS properties to get rid of shorthands, as well as
// cleaning up some properties.

// expandNotAFunction throws the TypeError of a value that isn't a string.
func expandNotAFunction(name string) { throw("%s is not a function", name) }

func isCSSWideKeyword(s string) bool {
	switch strings.ToLower(s) {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

var expandAnchorFunction = regexp.MustCompile(`(?i)anchor(-size)?\(`)

// resolveAnchorFunctions replaces `anchor()` and `anchor-size()` by their
// fallback: elements don't have anchors, so they behave like in browsers without
// an anchor. Without a fallback, the value is invalid at computed-value time,
// and nil is returned.
// https://drafts.csswg.org/css-anchor-position-1/#anchor-valid
func resolveAnchorFunctions(value any) any {
	s, ok := value.(string)
	if !ok || strings.IndexByte(s, '(') < 0 || !expandAnchorFunction.MatchString(s) {
		return value
	}
	valid := true
	parsed := parseValue(s)
	walkValue(parsed, func(node *cssNode, _ int, _ []*cssNode) bool {
		if node.typ != "function" {
			return true
		}
		if name := strings.ToLower(node.value); name != "anchor" && name != "anchor-size" {
			return true
		}
		comma := slices.IndexFunc(node.nodes, func(child *cssNode) bool {
			return child.typ == "div" && child.value == ","
		})
		fallback := ""
		if comma < 0 {
			valid = false
		} else if f, ok := resolveAnchorFunctions(jsTrim(stringifyValue(node.nodes[comma+1:]...))).(string); ok {
			fallback = f
		} else {
			valid = false
		}
		// The function is replaced by its fallback.
		node.typ, node.value, node.nodes = "word", fallback, nil
		return false
	})
	if !valid {
		return nil
	}
	return stringifyValue(parsed...)
}

// isUnitless tells whether numbers of a property aren't in px:
// https://react-cn.github.io/react/tips/style-props-value-px.html
func isUnitless(name string) bool {
	switch name {
	case "flex", "flexGrow", "flexShrink", "flexBasis", "fontWeight", "lineHeight", "opacity",
		"scale", "scaleX", "scaleY":
		return true
	}
	return false
}

var (
	textDecorationLines  = []string{"underline", "overline", "line-through", "blink"}
	textDecorationStyles = []string{"solid", "double", "dotted", "dashed", "wavy"}
)

func hasDuplicates(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if seen[value] {
			return true
		}
		seen[value] = true
	}
	return false
}

// parseTextDecorationLine parses `none`, or any of the lines. `blink` is valid,
// but not drawn.
func parseTextDecorationLine(lines []string) string {
	if slices.Contains(lines, "none") {
		if len(lines) > 1 {
			throw("Invalid `textDecorationLine` value.")
		}
		return "none"
	}
	if len(lines) == 0 || hasDuplicates(lines) {
		throw("Invalid `textDecorationLine` value.")
	}
	var drawn []string
	for _, line := range lines {
		if !slices.Contains(textDecorationLines, line) {
			throw("Invalid `textDecorationLine` value.")
		}
		if line != "blink" {
			drawn = append(drawn, line)
		}
	}
	if len(drawn) == 0 {
		return "none"
	}
	return strings.Join(drawn, " ")
}

var (
	expandDecorationLength = regexp.MustCompile(`^[+-]?(\d+(?:\.\d*)?|\.\d+)(px|em|rem|vw|vh|%)?$`)
	expandUnitlessWidth    = regexp.MustCompile(`^\+?(\d+(?:\.\d*)?|\.\d+)$`)
	expandLineWidth        = regexp.MustCompile(`^\+?(\d+(?:\.\d*)?|\.\d+)(px|em|rem|vw|vh|vmin|vmax)$`)
)

// isTextDecorationLength tests values of `text-decoration-thickness` and
// `text-underline-offset`: `auto`, `from-font` (only the thickness), a length or
// a percentage.
func isTextDecorationLength(value string) bool {
	return value == "auto" || value == "from-font" || expandDecorationLength.MatchString(value)
}

// parseLineWidth parses a `<line-width>`, or returns "" if it isn't one.
func parseLineWidth(value string) string {
	normalized := strings.ToLower(value)
	switch {
	case normalized == "thin":
		return "1px"
	case normalized == "medium":
		return "3px"
	case normalized == "thick":
		return "5px"
	case expandUnitlessWidth.MatchString(normalized):
		return normalized + "px"
	case expandLineWidth.MatchString(normalized):
		return normalized
	}
	return ""
}

// parseLineWidthOrMath also accepts math functions.
func parseLineWidthOrMath(value string) string {
	if width := parseLineWidth(value); width != "" {
		return width
	}
	if isMathFunction(value) {
		return value
	}
	return ""
}

func isBorderStyle(style string) bool {
	switch style {
	case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func isOutlineStyle(style string) bool {
	return style == "auto" || style != "hidden" && isBorderStyle(style)
}

func checkLineWidth(value any) string {
	switch value := value.(type) {
	case float64:
		if value < 0 {
			break
		}
		return numStr(value) + "px"
	case string:
		if width := parseLineWidthOrMath(value); width != "" {
			return width
		}
	default:
		expandNotAFunction("value.toLowerCase")
	}
	throw(`Invalid line width: "%s".`, str(value))
	return ""
}

func checkLineStyle(value any, isStyle func(string) bool) string {
	style := strings.ToLower(jsTrim(str(value)))
	if !isStyle(style) {
		throw(`Invalid line style: "%s".`, str(value))
	}
	return style
}

// parseLineShorthand parses `<line-width> || <line-style> || <color>`, the
// values of `border` and `outline` in any order. Omitted ones are "".
func parseLineShorthand(value any, isStyle func(string) bool) (width, style, color string) {
	if number, ok := value.(float64); ok {
		return checkLineWidth(number), "", ""
	}
	for _, token := range expandSplitValues(value) {
		lower := strings.ToLower(token)
		if lineWidth := parseLineWidthOrMath(token); width == "" && lineWidth != "" {
			width = lineWidth
		} else if style == "" && isStyle(lower) {
			style = lower
		} else if color == "" && isColor(token) {
			color = token
		} else {
			throw(`Invalid value: "%s".`, str(value))
		}
	}
	return width, style, color
}

// expandToNumber is Number(value), also for arrays.
func expandToNumber(value any) float64 {
	switch value.(type) {
	case []any, []string:
		return toNumber(str(value))
	}
	return toNumber(value)
}

func purify(name string, value any) any {
	num := expandToNumber(value)
	switch {
	case num != num:
		return value
	case !isUnitless(name):
		return numStr(num) + "px"
	case name == "lineHeight":
		return num
	}
	return str(value)
}

// counterChange is a counter of `counter-reset`, `counter-increment` or
// `counter-set`. value is nil for `reversed()` counters without one.
type counterChange struct {
	name     string
	value    *float64
	reversed bool
}

var (
	expandReversedCounter = regexp.MustCompile(`(?i)^reversed\([` + jsSpaceClass + `]*([^()` + jsSpaceClass + `]+)[` + jsSpaceClass + `]*\)$`)
	expandInteger         = regexp.MustCompile(`^[+-]?\d+$`)
	expandCounterName     = regexp.MustCompile(`^-?[_a-zA-Z][\w-]*$`)
)

// parseCounters parses `none` or `[<counter-name> <integer>?]+`, where
// `counter-reset` also accepts `reversed(<counter-name>)`.
func parseCounters(name string, value any) []counterChange {
	tokens := splitJSSpaces(jsTrim(str(value)))
	counters := []counterChange{}
	if len(tokens) == 1 && strings.ToLower(tokens[0]) == "none" {
		return counters
	}
	invalid := func() { throw("Invalid `%s` value: \"%s\".", name, str(value)) }
	// Whether the last counter can be followed by its value.
	canTakeValue := false
	for _, token := range tokens {
		if expandInteger.MatchString(token) {
			if !canTakeValue {
				invalid()
			}
			counters[len(counters)-1].value = ptr(parseInt(token))
			canTakeValue = false
		} else if reversed := expandReversedCounter.FindStringSubmatch(token); reversed != nil && name == "counterReset" {
			counters = append(counters, counterChange{name: reversed[1], reversed: true})
			canTakeValue = true
		} else if expandCounterName.MatchString(token) && token != "none" {
			counters = append(counters, counterChange{
				name:  token,
				value: ptr(ternary(name == "counterIncrement", 1.0, 0.0)),
			})
			canTakeValue = true
		} else {
			invalid()
		}
	}
	return counters
}

// parseListStyle parses `list-style`: a position, an image and a type in any
// order. `none` sets the type, and the image unless one is given.
func parseListStyle(value string) *Obj {
	var position, image, typ string
	nones := 0
	for _, token := range expandSplitValues(value) {
		lower := strings.ToLower(token)
		switch {
		case lower == "none":
			nones++
		case (lower == "inside" || lower == "outside") && position == "":
			position = lower
		case strings.HasPrefix(lower, "url(") && image == "":
			image = token
		case typ == "":
			typ = token
		default:
			throw("Invalid `listStyle` value: \"%s\".", value)
		}
	}
	if nones > ternary(image != "", 0, 1)+ternary(typ != "", 0, 1) {
		throw("Invalid `listStyle` value: \"%s\".", value)
	}
	if nones > 0 && typ == "" {
		typ = "none"
	}
	return obj(
		"listStylePosition", expandOr(position, "outside"),
		"listStyleImage", expandOr(image, "none"),
		"listStyleType", expandOr(typ, "disc"),
	)
}

// expandOr is `s ?? fallback`, where "" is undefined.
func expandOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

var expandAngle = regexp.MustCompile(`(?i)^[+-]?(\d+(?:\.\d*)?|\.\d+)(deg|rad|grad|turn)$|^0$`)

// parseIndividualTransform parses `translate`, `rotate` and `scale` into
// transform functions.
// https://www.w3.org/TR/css-transforms-2/#individual-transforms
func parseIndividualTransform(name string, value any) []transformFunction {
	invalid := func() { throw("Invalid `%s` value: \"%s\".", name, str(value)) }
	if number, ok := value.(float64); ok {
		if name == "rotate" && number != 0 {
			invalid()
		}
		value = numStr(number) + ternary(name == "translate", "px", "")
	}
	parts := expandSplitValues(value)
	if len(parts) == 1 && strings.ToLower(parts[0]) == "none" {
		return nil
	}
	if len(parts) == 0 {
		invalid()
	}
	if name == "translate" || name == "scale" {
		if len(parts) > 3 {
			invalid()
		}
		fn := name
		if len(parts) == 3 {
			fn += "3d"
		}
		return parseTransform(fn + "(" + strings.Join(parts, ", ") + ")")
	}
	// `[x | y | z | <number>{3}] && <angle>`
	angleIndex := slices.IndexFunc(parts, expandAngle.MatchString)
	if angleIndex == -1 {
		invalid()
	}
	angle := parts[angleIndex]
	axis := slices.Concat(parts[:angleIndex], parts[angleIndex+1:])
	if len(axis) == 0 {
		return parseTransform("rotate(" + angle + ")")
	}
	if angleIndex != 0 && angleIndex != len(parts)-1 {
		invalid()
	}
	if len(axis) == 1 {
		if upper := strings.ToUpper(axis[0]); upper == "X" || upper == "Y" || upper == "Z" {
			return parseTransform("rotate" + upper + "(" + angle + ")")
		}
	}
	if len(axis) != 3 {
		invalid()
	}
	return parseTransform("rotate3d(" + strings.Join(axis, ", ") + ", " + angle + ")")
}

// resolveLineHeight returns a line height as a multiple of the font size.
// Lengths and percentages are of the font size, also in math functions, where
// unitless values are multiples, e.g. Tailwind's `calc(1.25 / .875)`.
func resolveLineHeight(value string, fontSize float64, inheritedStyle *Obj) float64 {
	if isMathFunction(value) {
		m := parseMath(value, func(length string) *float64 {
			return lengthToNumber(length, fontSize, 0, inheritedStyle, false)
		})
		if m != nil {
			if m.typ == "number" {
				return m.evaluate(0)
			}
			return m.evaluate(fontSize) / fontSize
		}
	}
	if length := lengthToNumber(value, fontSize, fontSize, inheritedStyle, true); length != nil {
		return *length / fontSize
	}
	return math.NaN()
}

// expandSplitValues splits a string at the spaces that aren't in parentheses.
func expandSplitValues(value any) []string {
	s, ok := value.(string)
	if !ok {
		expandNotAFunction("value.trim")
	}
	s = jsTrim(s)
	var values []string
	depth, start := 0, 0
	for i, char := range s {
		switch {
		case char == '(':
			depth++
		case char == ')':
			depth--
		case depth == 0 && isJSSpaceRune(char):
			if i > start {
				values = append(values, s[start:i])
			}
			start = i + len(string(char))
		}
	}
	if start < len(s) {
		values = append(values, s[start:])
	}
	return values
}

// expandEdges expands 1 to 4 values to the top, right, bottom and left.
func expandEdges(value any, top, right, bottom, left string) *Obj {
	var values []any
	if number, ok := value.(float64); ok {
		values = []any{number}
	} else {
		for _, v := range expandSplitValues(value) {
			values = append(values, v)
		}
	}
	if len(values) == 0 || len(values) > 4 {
		throw(`Invalid value: "%s".`, str(value))
	}
	t := values[0]
	r, b := t, t
	if len(values) > 1 {
		r = values[1]
	}
	if len(values) > 2 {
		b = values[2]
	}
	l := r
	if len(values) > 3 {
		l = values[3]
	}
	return obj(top, t, right, r, bottom, b, left, l)
}

// splitAlignmentValues splits the values of a `place-*` shorthand. Some keywords
// are combined with the next one, e.g. `first baseline` and `safe center`.
func splitAlignmentValues(value string) []string {
	tokens := splitJSSpaces(strings.ToLower(jsTrim(value)))
	var values []string
	for i := 0; i < len(tokens); i++ {
		switch tokens[i] {
		case "first", "last", "safe", "unsafe":
			if i+1 < len(tokens) {
				values = append(values, tokens[i]+" "+tokens[i+1])
				i++
				continue
			}
		}
		values = append(values, tokens[i])
	}
	if values[0] == "" || len(values) > 2 {
		throw(`Invalid value: "%s".`, value)
	}
	return values
}

var expandRatio = regexp.MustCompile(`^((?:\d+(?:\.\d+)?|\.\d+)(?:e[+-]?\d+)?)(?: */ *((?:\d+(?:\.\d+)?|\.\d+)(?:e[+-]?\d+)?))?$`)

// parseAspectRatio parses `aspect-ratio`: `auto`, a ratio, or both. A ratio with
// a zero is degenerate and behaves as `auto`.
// https://drafts.csswg.org/css-sizing-4/#aspect-ratio
func parseAspectRatio(value any) *Obj {
	invalid := func() { throw(`Invalid aspect ratio: "%s".`, str(value)) }
	if number, ok := value.(float64); ok {
		if number < 0 {
			invalid()
		}
		if number > 0 {
			return obj("aspectRatio", number)
		}
		return obj("aspectRatio", "auto")
	}
	s, ok := value.(string)
	if !ok {
		expandNotAFunction("value.trim")
	}
	tokens := splitJSSpaces(strings.ToLower(jsTrim(s)))
	auto := slices.Contains(tokens, "auto")
	ratioTokens := slices.DeleteFunc(slices.Clone(tokens), func(token string) bool { return token == "auto" })
	ratio := strings.Join(ratioTokens, " ")
	if ratio == "" && auto && len(tokens) == 1 {
		return obj("aspectRatio", "auto")
	}
	match := expandRatio.FindStringSubmatch(ratio)
	if match == nil || len(tokens)-ternary(auto, 1, 0) > 3 {
		invalid()
	}
	width, height := toNumber(match[1]), 1.0
	if match[2] != "" {
		height = toNumber(match[2])
	}
	result := &Obj{}
	if width > 0 && height > 0 {
		result.Set("aspectRatio", width/height)
	} else {
		result.Set("aspectRatio", "auto")
	}
	if auto {
		// With `auto`, elements with a natural ratio keep it, see compute.
		result.Set("_aspectRatioAuto", true)
	}
	return result
}

// expandStringify returns the values of a declaration, without the spaces
// between them.
func expandStringify(value any) []string {
	var parts []string
	for _, node := range parseValue(str(value)) {
		if node.typ != "space" {
			parts = append(parts, stringifyValue(node))
		}
	}
	return parts
}

var (
	expandOverflowKeywords = obj("visible", 1.0, "hidden", 1.0, "clip", 1.0, "scroll", 1.0, "auto", 1.0)
	expandBlendModes       = expandKeywords("normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn", "hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity")
	expandMixBlendModes    = expandBlendModes.Clone().Assign(expandKeywords("plus-lighter"))
	expandIsolations       = expandKeywords("auto", "isolate")
	expandDecorationStyles = expandKeywords(textDecorationStyles...)
	expandCornerRadius     = regexp.MustCompile(`^border(Top|Bottom)(Left|Right)Radius$`)
	expandCornerShape      = regexp.MustCompile(`^corner(TopLeft|TopRight|BottomRight|BottomLeft)Shape$`)
	expandCornerSides      = map[string][2]string{
		"cornerTopShape":    {"cornerTopLeftShape", "cornerTopRightShape"},
		"cornerRightShape":  {"cornerTopRightShape", "cornerBottomRightShape"},
		"cornerBottomShape": {"cornerBottomLeftShape", "cornerBottomRightShape"},
		"cornerLeftShape":   {"cornerTopLeftShape", "cornerBottomLeftShape"},
	}
)

// expandKeywords returns an object with keywords as keys and values.
func expandKeywords(keywords ...string) *Obj {
	o := &Obj{}
	for _, keyword := range keywords {
		o.Set(keyword, keyword)
	}
	return o
}

// expandSpecialCase expands properties that css-to-react-native doesn't, or nil.
func expandSpecialCase(name string, value any, currentColor string, inheritedStyle *Obj) *Obj {
	switch name {
	case "inset":
		return expandEdges(value, "top", "right", "bottom", "left")

	case "textFit":
		// Checked here so an invalid value is a style error, not one of the layout.
		parseTextFit(value)
		return obj(name, jsTrim(str(value)))

	case "letterSpacing", "wordSpacing":
		// `normal` spacing is no extra spacing.
		if strings.ToLower(jsTrim(str(value))) == "normal" {
			return obj(name, 0.0)
		}

	case "font":
		// The longhands of `font` are handled like when they're set by themselves.
		longhands := &Obj{}
		for _, e := range parseFontShorthand(str(value)).entries {
			expanded := expandSpecialCase(e.key, e.val, currentColor, inheritedStyle)
			if expanded == nil {
				expanded = expandRawProperty(e.key, e.val)
			}
			longhands.Assign(expanded)
		}
		return longhands

	case "placeContent", "placeItems", "placeSelf":
		// These set the alignment on both axes. Without a second value,
		// `justify-content` can't be `baseline`, so it's `start`.
		// https://drafts.csswg.org/css-align-3/#place-content
		values := splitAlignmentValues(str(value))
		align, justify := values[0], values[0]
		if len(values) > 1 {
			justify = values[1]
		} else if name == "placeContent" && strings.HasSuffix(align, "baseline") {
			justify = "start"
		}
		subject := name[len("place"):]
		return obj("align"+subject, align, "justify"+subject, justify)

	case "aspectRatio":
		return parseAspectRatio(value)

	case "overflow":
		values := expandSplitValues(str(value))
		if len(values) > 2 {
			throw(`Invalid value: "%s".`, str(value))
		}
		for _, keyword := range values {
			checkValue(keyword, expandOverflowKeywords, "", "overflow")
		}
		switch len(values) {
		case 0:
			return obj("overflowX", nil, "overflowY", nil)
		case 1:
			return obj("overflowX", values[0], "overflowY", values[0])
		}
		return obj("overflowX", values[0], "overflowY", values[1])

	case "overflowClipMargin":
		// `<visual-box> || <length>`
		box := ""
		var margin any
		if number, ok := value.(float64); ok {
			margin = number
		} else {
			for _, token := range expandSplitValues(value) {
				if box == "" && (token == "content-box" || token == "padding-box" || token == "border-box") {
					box = token
				} else if margin == nil {
					margin = token
				} else {
					throw(`Invalid value: "%s".`, str(value))
				}
			}
		}
		if margin == nil {
			margin = 0.0
		}
		return obj(name, margin, "_overflowClipBox", expandOr(box, "padding-box"))

	case "margin", "padding":
		// Shorthands with math functions, which aren't parsed by
		// css-to-react-native.
		if s, ok := value.(string); ok && strings.Contains(s, "(") {
			return expandEdges(value, name+"Top", name+"Right", name+"Bottom", name+"Left")
		}

	case "gap":
		// `<row-gap> <column-gap>?`
		if s, ok := value.(string); ok && strings.Contains(s, "(") {
			values := expandSplitValues(s)
			switch len(values) {
			case 0:
				return obj("rowGap", nil, "columnGap", nil)
			case 1:
				return obj("rowGap", values[0], "columnGap", values[0])
			}
			return obj("rowGap", values[0], "columnGap", values[1])
		}
		values := splitJSSpaces(str(value))
		if len(values) > 2 {
			throw("Invalid `gap` value.")
		}
		return obj("rowGap", purify("rowGap", values[0]), "columnGap", purify("columnGap", values[len(values)-1]))

	case "zIndex":
		normalized := strings.ToLower(jsTrim(str(value)))
		if normalized == "auto" {
			return obj(name, "auto")
		}
		if !expandInteger.MatchString(normalized) {
			throw("Invalid `zIndex` value: \"%s\". Expected an integer or \"auto\".", str(value))
		}
		return obj(name, toNumber(normalized))

	case "lineHeight":
		return obj(name, purify(name, value))

	case "tabSize":
		// A length isn't converted to a number, which would be a number of spaces.
		if number, ok := value.(float64); ok {
			return obj(name, number)
		}
		return obj(name, jsTrim(str(value)))

	case "fontFamily":
		switch families := value.(type) {
		case []any, []string:
			// List markers have the parsed families of their list items.
			return obj(name, expandStrings(families))
		case string:
			parsed := strings.Split(families, ",")
			for i, family := range parsed {
				family = jsTrim(family)
				if family != "" && (family[0] == '\'' || family[0] == '"') {
					family = family[1:]
				}
				if n := len(family); n > 0 && (family[n-1] == '\'' || family[n-1] == '"') {
					family = family[:n-1]
				}
				parsed[i] = strings.ToLower(family)
			}
			return obj(name, parsed)
		}
		expandNotAFunction("value.split")

	case "borderRadius":
		// Radii can have math functions, and different vertical radii, e.g.
		// `border-radius: calc(1rem - 4px) / 8px`.
		if s, ok := value.(string); ok {
			return expandBorderRadius(s)
		}

	case "cornerShape":
		s, ok := value.(string)
		if !ok {
			throw("Invalid `cornerShape` value: \"%s\".", str(value))
		}
		values := splitCornerShapeValues(s, 4)
		if len(values) == 0 {
			throw("Invalid `cornerShape` value: \"%s\".", s)
		}
		topLeft := values[0]
		topRight, bottomRight := topLeft, topLeft
		if len(values) > 1 {
			topRight = expandOr(values[1], topLeft)
		}
		if len(values) > 2 {
			bottomRight = expandOr(values[2], topLeft)
		}
		bottomLeft := topRight
		if len(values) > 3 {
			bottomLeft = expandOr(values[3], topRight)
		}
		return obj("cornerTopLeftShape", topLeft, "cornerTopRightShape", topRight,
			"cornerBottomRightShape", bottomRight, "cornerBottomLeftShape", bottomLeft)

	case "cornerTopShape", "cornerRightShape", "cornerBottomShape", "cornerLeftShape":
		s, ok := value.(string)
		if !ok {
			throw("Invalid `%s` value: \"%s\".", name, str(value))
		}
		values := splitCornerShapeValues(s, 2)
		if len(values) == 0 {
			throw("Invalid `%s` value: \"%s\".", name, s)
		}
		second := values[0]
		if len(values) > 1 {
			second = expandOr(values[1], second)
		}
		properties := expandCornerSides[name]
		return obj(properties[0], values[0], properties[1], second)

	// https://drafts.csswg.org/css-backgrounds-3/#border-shorthands
	case "border", "borderTop", "borderRight", "borderBottom", "borderLeft", "outline":
		isOutline := name == "outline"
		width, style, color := parseLineShorthand(value, ternary(isOutline, isOutlineStyle, isBorderStyle))
		// The initial values: a `medium` width, no style and the current color.
		// Borders without a style are left undefined, which is `none` unless
		// LegacyOptions.BorderStyle is `solid`, see compute.
		if isOutline {
			style = expandOr(style, "none")
		}
		sides := []string{name}
		if name == "border" {
			sides = []string{"borderTop", "borderRight", "borderBottom", "borderLeft"}
		}
		full := &Obj{}
		for _, side := range sides {
			full.Set(side+"Width", expandOr(width, "3px"))
			full.Set(side+"Style", orUndef(style))
			full.Set(side+"Color", expandOr(color, currentColor))
		}
		return full

	case "borderWidth", "borderStyle":
		property := name[len("border"):]
		sides := expandEdges(value, "borderTop"+property, "borderRight"+property,
			"borderBottom"+property, "borderLeft"+property)
		for i := range sides.entries {
			e := &sides.entries[i]
			if property == "Width" {
				e.val = checkLineWidth(e.val)
			} else {
				e.val = checkLineStyle(e.val, isBorderStyle)
			}
		}
		return sides

	case "borderTopWidth", "borderRightWidth", "borderBottomWidth", "borderLeftWidth", "outlineWidth":
		return obj(name, checkLineWidth(value))

	case "borderTopStyle", "borderRightStyle", "borderBottomStyle", "borderLeftStyle":
		return obj(name, checkLineStyle(value, isBorderStyle))

	case "outlineStyle":
		return obj(name, checkLineStyle(value, isOutlineStyle))

	case "boxShadow":
		s, ok := value.(string)
		if !ok || s == "" {
			throw("Invalid `boxShadow` value: \"%s\".", str(value))
		}
		shadows := parseBoxShadow(s)
		// `none` has no shadows.
		if len(shadows) == 0 {
			return obj(name, nil)
		}
		return obj(name, shadows)

	case "filter":
		return obj(name, value, "_filters", parseBackdropFilter(value, inheritedStyle, currentColor, "filter"))

	case "backdropFilter", "WebkitBackdropFilter":
		return obj("_backdropFilters", parseBackdropFilter(value, inheritedStyle, currentColor, "backdropFilter"))

	case "grid", "gridTemplate":
		s, ok := value.(string)
		if !ok {
			throw("Invalid `%s` value.", name)
		}
		if name == "grid" {
			return expandGrid(s)
		}
		return expandGridTemplate(s, "gridTemplate")

	case "listStyle":
		return parseListStyle(str(value))

	case "listStylePosition":
		position := strings.ToLower(jsTrim(str(value)))
		if position != "inside" && position != "outside" {
			throw("Invalid `listStylePosition` value: \"%s\".", str(value))
		}
		return obj(name, position)

	case "counterReset", "counterIncrement", "counterSet":
		return obj(name, parseCounters(name, value))

	case "translate", "rotate", "scale":
		return obj(name, parseIndividualTransform(name, value))

	case "transform":
		s, ok := value.(string)
		if !ok {
			throw("Invalid `transform` value.")
		}
		// Lengths are resolved later, once the font size is known.
		return obj(name, parseTransform(s))

	case "background":
		return expandBackground(jsTrim(str(value)))

	case "mask", "WebkitMask":
		return expandMask(jsTrim(str(value)))

	case "backgroundPosition", "backgroundSize", "backgroundRepeat", "backgroundOrigin":
		// Parsed by css-background-parser as lists of strings.
		if number, ok := value.(float64); ok {
			return obj(name, numStr(number)+"px")
		}
		return obj(name, str(value))

	case "textShadow":
		// Handle multiple text shadows if provided.
		result := &Obj{}
		for _, shadow := range splitEffects(jsTrim(str(value)), nil) {
			for _, e := range getStylesForProperty(name, shadow, true).entries {
				values, _ := result.Get(e.key).([]any)
				result.Set(e.key, append(values, e.val))
			}
		}
		return result

	case "WebkitTextStroke":
		// `<line-width> || <color>` in any order. Like other shorthands, omitted
		// values are reset to their initial values.
		parts := expandStringify(value)
		var width, color string
		for _, part := range parts {
			lineWidth := parseLineWidth(part)
			if lineWidth != "" && width == "" {
				width = lineWidth
			} else if lineWidth == "" && color == "" {
				color = part
			} else {
				throw("Invalid `WebkitTextStroke` value.")
			}
		}
		if len(parts) == 0 {
			throw("Invalid `WebkitTextStroke` value.")
		}
		result := obj("WebkitTextStrokeWidth", 0.0, "WebkitTextStrokeColor", expandOr(color, currentColor))
		if width != "" {
			result.Set("WebkitTextStrokeWidth", width)
		}
		return result

	case "WebkitTextStrokeWidth":
		width := parseLineWidth(jsTrim(str(value)))
		if width == "" {
			throw("Invalid `WebkitTextStrokeWidth` value.")
		}
		return obj(name, width)

	case "WebkitBackgroundClip":
		return obj("backgroundClip", value)

	case "fontVariant":
		return expandFontVariant(value)

	case "overflowWrap", "wordWrap":
		// `wordWrap` is a legacy name of `overflowWrap`.
		normalized := strings.ToLower(jsTrim(str(value)))
		if normalized != "normal" && normalized != "break-word" && normalized != "anywhere" {
			throw("Invalid `%s` value.", name)
		}
		return obj("overflowWrap", normalized)

	case "paintOrder":
		// `normal | [ fill || stroke || markers ]`
		normalized := strings.ToLower(jsTrim(str(value)))
		keywords := splitJSSpaces(normalized)
		if normalized != "normal" && (len(keywords) > 3 || hasDuplicates(keywords) ||
			slices.ContainsFunc(keywords, func(k string) bool { return k != "fill" && k != "stroke" && k != "markers" })) {
			throw("Invalid `paintOrder` value.")
		}
		// Omitted keywords are painted after the others, in the default order.
		switch joined := strings.Join(keywords, " "); joined {
		case "fill", "fill stroke", "fill stroke markers":
			return obj(name, "normal")
		default:
			return obj(name, joined)
		}

	case "mixBlendMode":
		return obj(name, checkValue(jsTrim(str(value)), expandMixBlendModes, "normal", name))

	case "backgroundBlendMode":
		// A blend mode for each background layer.
		modes := strings.Split(str(value), ",")
		for i, mode := range modes {
			modes[i] = strings.ToLower(jsTrim(mode))
			if !expandBlendModes.Has(modes[i]) {
				throw("Invalid `backgroundBlendMode` value.")
			}
		}
		return obj(name, strings.Join(modes, ","))

	case "isolation":
		return obj(name, checkValue(jsTrim(str(value)), expandIsolations, "auto", name))

	case "gridRow", "gridColumn", "gridArea":
		return expandGridPlacement(name, value)

	case "gridTemplateColumns", "gridTemplateRows", "gridTemplateAreas", "gridAutoColumns", "gridAutoRows",
		"gridAutoFlow", "gridRowStart", "gridRowEnd", "gridColumnStart", "gridColumnEnd":
		// Parsed by compute, which resolves lengths in track lists.
		return obj(name, value)

	case "textDecoration":
		// `<line> || <style> || <color> || <thickness>`. Like other shorthands,
		// omitted values are reset to their initial values.
		var lines []string
		var style, color, thickness string
		for _, part := range expandStringify(value) {
			keyword := strings.ToLower(part)
			if (keyword == "none" || slices.Contains(textDecorationLines, keyword)) && !slices.Contains(lines, keyword) {
				lines = append(lines, keyword)
			} else if style == "" && slices.Contains(textDecorationStyles, keyword) {
				style = keyword
			} else if thickness == "" && isTextDecorationLength(keyword) {
				thickness = keyword
			} else if color == "" && isColor(part) {
				color = part
			} else {
				throw("Invalid `textDecoration` value.")
			}
		}
		// Without a line, e.g. `red` or `wavy blue`, it's reset to `none`.
		line := "none"
		if len(lines) > 0 {
			line = parseTextDecorationLine(lines)
		}
		return obj(
			"textDecorationLine", line,
			"textDecorationStyle", expandOr(style, "solid"),
			"textDecorationColor", expandOr(color, currentColor),
			"textDecorationThickness", expandOr(thickness, "auto"),
		)

	case "textDecorationLine":
		return obj(name, parseTextDecorationLine(splitJSSpaces(strings.ToLower(jsTrim(str(value))))))

	case "textDecorationStyle":
		return obj(name, checkValue(strings.ToLower(jsTrim(str(value))), expandDecorationStyles, "solid", name))

	case "textDecorationThickness", "textUnderlineOffset":
		normalized := str(purify(name, strings.ToLower(jsTrim(str(value)))))
		if !isTextDecorationLength(normalized) || name == "textUnderlineOffset" && normalized == "from-font" {
			throw("Invalid `%s` value.", name)
		}
		return obj(name, normalized)

	case "textDecorationSkipInk":
		normalized := strings.ToLower(jsTrim(str(value)))
		if normalized != "auto" && normalized != "none" && normalized != "all" {
			throw("Invalid `textDecorationSkipInk` value.")
		}
		return obj(name, normalized)
	}

	if s, ok := value.(string); ok && expandCornerRadius.MatchString(name) {
		radii := splitRadius(s)
		if len(radii) == 0 || len(radii) > 2 ||
			slices.ContainsFunc(radii, func(radius string) bool { return !isRadius(radius) }) {
			throw(`Invalid value for CSS property "%s": "%s".`, name, s)
		}
		return obj(name, strings.Join(radii, " "))
	}
	if expandCornerShape.MatchString(name) {
		s, ok := value.(string)
		if !ok || len(splitCornerShapeValues(s, 1)) != 1 {
			throw("Invalid `%s` value: \"%s\".", name, str(value))
		}
		return obj(name, s)
	}
	if isFontVariantProperty(name) {
		return obj(name, parseFontVariant(name, value))
	}
	return nil
}

// expandStrings returns the strings of an array.
func expandStrings(value any) []string {
	switch value := value.(type) {
	case []string:
		return value
	case []any:
		values := make([]string, len(value))
		for i, item := range value {
			values[i] = str(item)
		}
		return values
	case nil:
		return nil
	}
	return []string{str(value)}
}

// expandRawProperty expands a property with css-to-react-native.
func expandRawProperty(name string, value any) *Obj {
	s, ok := purify(name, value).(string)
	if !ok {
		expandNotAFunction("inputValue.trim")
	}
	return getStylesForProperty(name, s, true)
}

// mapStyleStrings replaces the strings in a parsed value, also in arrays and
// objects.
func mapStyleStrings(value any, f func(string) string) any {
	each := func(fields ...*string) {
		for _, field := range fields {
			if *field != "" {
				*field = f(*field)
			}
		}
	}
	switch value := value.(type) {
	case string:
		return f(value)
	case []string:
		mapped := make([]string, len(value))
		for i, item := range value {
			mapped[i] = f(item)
		}
		return mapped
	case []any:
		mapped := make([]any, len(value))
		for i, item := range value {
			mapped[i] = mapStyleStrings(item, f)
		}
		return mapped
	case *Obj:
		mapped := value.Clone()
		for i := range mapped.entries {
			mapped.entries[i].val = mapStyleStrings(mapped.entries[i].val, f)
		}
		return mapped
	case []*background:
		for _, b := range value {
			each(&b.color, &b.image, &b.attachment, &b.clip, &b.origin, &b.position, &b.size, &b.repeat, &b.blendMode)
		}
	case []*maskProperty:
		for _, m := range value {
			each(&m.image, &m.position, &m.size, &m.repeat, &m.origin, &m.clip, &m.composite, &m.mode)
		}
	case []*boxShadowValue:
		for _, s := range value {
			each(&s.color)
			for _, length := range []*any{&s.offsetX, &s.offsetY, &s.blurRadius, &s.spreadRadius} {
				*length = mapStyleStrings(*length, f)
			}
		}
	case []*cssFilter:
		for _, c := range value {
			each(&c.color, &c.id, &c.ramp)
		}
	}
	return value
}

var expandRGBSlash = regexp.MustCompile(`rgb\((\d+)[` + jsSpaceClass + `]+(\d+)[` + jsSpaceClass + `]+(\d+)[` + jsSpaceClass + `]*/[` + jsSpaceClass + `]*([.\d]+)\)`)

// normalizeColor converts e.g. rgb(255 122 127 / .2) to
// rgba(255, 122, 127, .2).
func normalizeColor(value string) string {
	if !strings.Contains(value, "rgb(") {
		return value
	}
	trimmed := jsTrim(value)
	m := expandRGBSlash.FindStringSubmatchIndex(trimmed)
	if m == nil {
		return value
	}
	return trimmed[:m[0]] + "rgba(" + trimmed[m[2]:m[3]] + ", " + trimmed[m[4]:m[5]] + ", " +
		trimmed[m[6]:m[7]] + ", " + trimmed[m[8]:m[9]] + ")" + trimmed[m[1]:]
}

// isExpandSize tells whether a property is a size, which can be a sizing keyword
// and `fit-content()`.
func isExpandSize(prop string) bool {
	switch prop {
	case "width", "height", "minWidth", "minHeight", "maxWidth", "maxHeight", "flexBasis":
		return true
	}
	return false
}

// isCalcLength tells whether a property is a length that can have percentages in
// `calc()`.
func isCalcLength(prop string) bool {
	switch prop {
	case "marginTop", "marginRight", "marginBottom", "marginLeft",
		"paddingTop", "paddingRight", "paddingBottom", "paddingLeft",
		"top", "right", "bottom", "left", "gap", "rowGap", "columnGap":
		return true
	}
	return isExpandSize(prop)
}

var (
	expandValidImage = regexp.MustCompile(`(?is)^(none|url\(.*\)|element\([` + jsSpaceClass + `]*#[^)` + jsSpaceClass + `]+[` + jsSpaceClass + `]*\)|(repeating-)?(linear|radial|conic)-gradient\(.*\))$`)
	expandFitContent = regexp.MustCompile(`(?i)^fit-content\((.+)\)$`)
)

// expandStyle is the default export of expand.ts. Besides strings, numbers and
// booleans, values are of these types:
//   - transform: *transformList with the functions only, new for each style
//   - transformOrigin, perspectiveOrigin: *transformOrigin
//   - backgroundImage: []*background, maskImage: []*maskProperty
//   - boxShadow: []*boxShadowValue
//   - _filters, _backdropFilters: []*cssFilter
//   - counterReset, counterIncrement, counterSet: []counterChange
//   - textShadowOffset: []shadowOffset, textShadowColor: []string,
//     textShadowRadius: []float64
//   - fontFamily: []string
//   - lengths with percentages in math functions: *calcLength
func expandStyle(style, inheritedStyle *Obj, onStyleError func(error), convert bool) *Obj {
	serialized := &Obj{}

	// Extract inherited CSS variables.
	inheritedVariables := &Obj{}
	if inheritedStyle != nil {
		for _, e := range inheritedStyle.entries {
			if strings.HasPrefix(e.key, "--") {
				inheritedVariables.Set(e.key, str(e.val))
			}
		}
	}

	// Extract CSS variables from the current style, which override inherited ones.
	currentVariables, processable := extractCustomProperties(style)
	variables := mergeVariables(inheritedVariables, currentVariables)

	// Store merged variables in the serialized style for inheritance.
	serialized.Assign(variables)

	report := func(err error) {
		if onStyleError == nil {
			throwErr(err)
		}
		onStyleError(err)
	}

	if style != nil {
		// Resolve CSS variables in the color property before processing. A color that
		// is invalid at computed-value time is inherited.
		inheritedColor := str(inheritedStyle.Get("color"))
		resolvedColor := ""
		if color := processable.Get("color"); truthy(color) {
			if color = resolveVariables(color, variables); color != nil && jsTrim(str(color)) != "" {
				resolvedColor = str(color)
			}
		}
		// Satori writes invalid colors to the SVG as they are. Besides being
		// useless, `url()` would load another document.
		if resolvedColor != "" && !isPaintableColor(resolvedColor) {
			report(&jsError{`Invalid color: "` + shorten(resolvedColor) + `"` + "\n  in CSS rule `color: " + shorten(resolvedColor) + "`."})
			resolvedColor = ""
		}
		// `currentColor` in `color` is the inherited color.
		if resolvedColor != "" && strings.ToLower(resolvedColor) != "currentcolor" {
			if convert {
				resolvedColor = convertColors(resolvedColor, inheritedColor, nil)
			} else {
				resolvedColor = replaceCurrentColor(resolvedColor, inheritedColor)
			}
		}

		currentColor := refineHSL(inheritedColor)
		if resolvedColor != "" && strings.ToLower(resolvedColor) != "currentcolor" {
			currentColor = refineHSL(resolvedColor)
		}
		serialized.Set("color", currentColor)

		for _, e := range processable.entries {
			prop, original := e.key, e.val
			if strings.HasPrefix(prop, "_") {
				report(&jsError{"Invalid style property: " + jsonQuote(prop)})
				continue
			}

			// Like in React, `undefined` and `null` values are ignored.
			if prop == "color" || isNullish(original) {
				continue
			}

			name := getPropertyName(prop)
			// Resolve CSS variables before preprocessing, and anchor functions, which
			// don't have an anchor.
			resolved := resolveAnchorFunctions(resolveVariables(original, variables))
			// Like in browsers, a declaration that is invalid at computed-value time,
			// or empty after var() is resolved, behaves as `unset`: inherited
			// properties keep the inherited value, and others their initial value.
			// CSS-wide keywords from var(), like `var(--a, unset)`, are resolved after
			// the others, so they're `unset` too, as `inherit` is for properties that
			// aren't inherited.
			s, isString := resolved.(string)
			if isString {
				trimmed := jsTrim(s)
				if source, ok := original.(string); trimmed == "" && !(ok && s == source) || isCSSWideKeyword(trimmed) {
					resolved = nil
				}
			}
			if resolved == nil {
				// It also overrides earlier values, like the margins of the preset of
				// paragraphs.
				for _, key := range serialized.Keys() {
					if isLonghandOf(key, name) {
						serialized.Delete(key)
					}
				}
				continue
			}
			// Colors are converted to be parsed. When they're kept, the converted ones
			// are replaced by the original ones afterwards.
			var kept *Obj
			value := resolved
			if isString {
				s = replaceCurrentColor(s, currentColor)
				if convert {
					s = convertColors(s, currentColor, nil)
				} else {
					kept = &Obj{}
					s = convertColors(s, currentColor, func(converted, original string) { kept.Set(converted, original) })
				}
				value = normalizeColorKeywords(name, s, convert)
			}

			err := tryCatch(func() {
				resolvedStyle := expandSpecialCase(name, value, currentColor, inheritedStyle)
				if resolvedStyle == nil {
					resolvedStyle = expandRawProperty(name, value)
				}
				checkColors(name, resolvedStyle)
				if kept.Len() > 0 {
					resolvedStyle = restoreColors(resolvedStyle, kept)
				}
				serialized.Assign(resolvedStyle)
			})
			if err != nil {
				// Attach the rule itself if it's not included in the error message.
				message, valueText := err.Error(), str(value)
				if !strings.Contains(message, valueText) {
					message += "\n  in CSS rule `" + name + ": " + valueText + "`."
				}
				report(&jsError{message})
			}
		}
	}

	// Parse background images. A declaration with an invalid image is ignored with
	// onStyleError.
	invalidImage := func(property, image string) bool {
		if expandValidImage.MatchString(jsTrim(image)) {
			return false
		}
		report(&jsError{`Invalid background image: "` + image + `"`})
		serialized.Delete(property)
		return true
	}
	if truthy(serialized.Get("backgroundImage")) {
		backgrounds := parseElementStyle(serialized)
		if !slices.ContainsFunc(backgrounds, func(b *background) bool { return invalidImage("backgroundImage", b.image) }) {
			// Blend modes are repeated for the layers, like other lists.
			if modes := serialized.Str("backgroundBlendMode"); modes != "" {
				list := strings.Split(modes, ",")
				for i, b := range backgrounds {
					b.blendMode = list[i%len(list)]
				}
			}
			serialized.Set("backgroundImage", backgrounds)
		}
	}
	if truthy(serialized.Get("maskImage")) || truthy(serialized.Get("WebkitMaskImage")) {
		masks := parseMask(serialized)
		if slices.ContainsFunc(masks, func(m *maskProperty) bool { return invalidImage("maskImage", m.image) }) {
			serialized.Delete("WebkitMaskImage")
		} else {
			serialized.Set("maskImage", masks)
		}
	}

	// Calculate the base font size.
	baseFontSize := calcBaseFontSize(serialized.Get("fontSize"), inheritedStyle.NumOr("fontSize", math.NaN()), inheritedStyle)
	if serialized.Get("fontSize") != nil {
		serialized.Set("fontSize", baseFontSize)
	}

	parseOrigin := func(prop string) {
		if value := serialized.Get(prop); truthy(value) {
			if origin := parseTransformOrigin(value, baseFontSize); origin != nil {
				serialized.Set(prop, origin)
			} else {
				serialized.Set(prop, nil)
			}
		}
	}
	parseOrigin("transformOrigin")

	// `translate`, `rotate` and `scale` are applied before `transform`, in this
	// order.
	var individual []transformFunction
	for _, prop := range []string{"translate", "rotate", "scale"} {
		functions, _ := serialized.Get(prop).([]transformFunction)
		serialized.Delete(prop)
		individual = append(individual, functions...)
	}
	if len(individual) > 0 {
		functions, _ := serialized.Get("transform").([]transformFunction)
		serialized.Set("transform", append(individual, functions...))
	}

	parseOrigin("perspectiveOrigin")

	resolveLength := func(length string) *float64 {
		return lengthToNumber(length, baseFontSize, baseFontSize, inheritedStyle, false)
	}
	resolveShadowLength := func(length any) float64 {
		if n := lengthToNumber(length, baseFontSize, 0, inheritedStyle, false); n != nil {
			return *n
		}
		return math.NaN()
	}

	for _, prop := range serialized.Keys() {
		// Custom properties are kept as they are, to be resolved where var() uses
		// them.
		if strings.HasPrefix(prop, "--") {
			continue
		}
		value := serialized.Get(prop)
		if value == nil {
			continue
		}

		// Line height needs to be relative.
		if prop == "lineHeight" {
			if s, ok := value.(string); ok && s != "normal" {
				serialized.Set(prop, resolveLineHeight(s, baseFontSize, inheritedStyle))
			}
			continue
		}

		if s, ok := value.(string); ok {
			value = expandLength(prop, s, baseFontSize, inheritedStyle)
		}
		if s, ok := value.(string); ok {
			if color := normalizeColor(s); color != "" {
				value = color
			}
		} else if value != nil {
			value = mapStyleStrings(value, normalizeColor)
		}
		serialized.Set(prop, value)

		switch prop {
		case "letterSpacing", "wordSpacing":
			// Satori writes other values to the SVG as they are.
			if s, ok := value.(string); ok && s != "normal" && math.IsNaN(toNumber(strings.TrimSuffix(s, "%"))) {
				report(&jsError{"Invalid value for CSS property \"" + prop + "\": \"" + shorten(s) + "\""})
				serialized.Delete(prop)
			}

		case "opacity":
			if opacity, ok := value.(float64); ok {
				serialized.Set(prop, math.Min(math.Max(opacity, 0), 1))
			}

		case "transform":
			// Convert em, rem, vw, vh values to px (number), but keep % values. An
			// invalid argument is reported like other invalid values.
			functions, _ := value.([]transformFunction)
			err := tryCatch(func() {
				serialized.Set(prop, &transformList{functions: resolveTransform(functions, resolveLength)})
			})
			if err != nil {
				report(err)
				serialized.Delete(prop)
			}

		case "textShadowColor":
			serialized.Set(prop, expandStrings(value))

		case "textShadowRadius":
			radii, ok := value.([]any)
			if !ok {
				expandNotAFunction("textShadowRadius.map")
			}
			resolved := make([]float64, len(radii))
			for i, radius := range radii {
				resolved[i] = resolveShadowLength(radius)
			}
			serialized.Set(prop, resolved)

		case "textShadowOffset":
			offsets, ok := value.([]any)
			if !ok {
				expandNotAFunction("textShadowOffset.map")
			}
			resolved := make([]shadowOffset, len(offsets))
			for i, item := range offsets {
				offset, _ := item.(*Obj)
				resolved[i] = shadowOffset{
					width:  resolveShadowLength(offset.Get("width")),
					height: resolveShadowLength(offset.Get("height")),
				}
			}
			serialized.Set(prop, resolved)
		}
	}

	return serialized
}

// expandLength resolves math functions and lengths, or returns the value.
func expandLength(prop, value string, baseFontSize float64, inheritedStyle *Obj) any {
	// Math functions are resolved, except for percentages of lengths that are only
	// known in the layout.
	if isMathFunction(value) {
		m := parseMath(value, func(length string) *float64 {
			return lengthToNumber(length, baseFontSize, 0, inheritedStyle, false)
		})
		if m != nil && !m.percentage {
			return m.evaluate(0)
		} else if m != nil && isCalcLength(prop) {
			return &calcLength{m.evaluate}
		}
	}

	// The limit of `fit-content()` sizes is converted to px.
	if isExpandSize(prop) && strings.IndexByte(value, '(') > 0 {
		if m := expandFitContent.FindStringSubmatch(jsTrim(value)); m != nil {
			if size := jsTrim(m[1]); !strings.HasSuffix(size, "%") {
				if limit := lengthToNumber(size, baseFontSize, baseFontSize, inheritedStyle, false); limit != nil {
					value = "fit-content(" + numStr(*limit) + "px)"
				}
			}
		}
	}

	// `tabSize` is a number of spaces, or a length that is kept in px.
	if prop == "tabSize" {
		if spaces := toNumber(value); spaces == spaces {
			return spaces
		}
		if length := lengthToNumber(value, baseFontSize, baseFontSize, inheritedStyle, false); length != nil {
			return numStr(*length) + "px"
		}
		return value
	}
	// Convert em and rem values to px (number).
	if length := lengthToNumber(value, baseFontSize, baseFontSize, inheritedStyle, false); length != nil {
		return *length
	}
	return value
}

func calcBaseFontSize(size any, inheritedSize float64, inheritedStyle *Obj) float64 {
	if number, ok := size.(float64); ok {
		return number
	}
	s, ok := size.(string)
	if !ok {
		return inheritedSize
	}
	switch strings.ToLower(jsTrim(s)) {
	// https://www.w3.org/TR/css-fonts-4/#absolute-size-mapping
	case "xx-small":
		return 9
	case "x-small":
		return 10
	case "small":
		return 13
	case "medium":
		return 16
	case "large":
		return 18
	case "x-large":
		return 24
	case "xx-large":
		return 32
	case "xxx-large":
		return 48
	// Relative sizes scale by 1.2: https://www.w3.org/TR/css-fonts-4/#relative-size-value
	case "larger":
		return inheritedSize * 1.2
	case "smaller":
		return inheritedSize / 1.2
	}

	// `em` and percentages are relative to the inherited font size.
	m := parseMath(s, func(length string) *float64 {
		return lengthToNumber(length, inheritedSize, 0, inheritedStyle, false)
	})
	if m != nil && m.typ == "length" {
		return m.evaluate(inheritedSize)
	}
	if length := lengthToNumber(s, inheritedSize, inheritedSize, inheritedStyle, true); length != nil {
		return *length
	}
	return inheritedSize
}

// refineHSL works around https://github.com/RazrFalcon/resvg/issues/579.
func refineHSL(color string) string {
	if !strings.HasPrefix(color, "hsl") {
		return color
	}
	t := cssColorParse(color)
	if t == nil {
		throw("Cannot read properties of null (reading 'values')")
	}
	refined := "hsl(" + numStr(t.values[0]) + "," + numStr(t.values[1]) + "%," + numStr(t.values[2]) + "%"
	if t.alpha != 1 {
		refined += "," + numStr(t.alpha)
	}
	return refined + ")"
}

// maxReplacedColorBytes bounds what replacing colors can add to a value.
const maxReplacedColorBytes = 1 << 20

var expandCurrentColor = regexp.MustCompile(`(?i)currentcolor`)

func replaceCurrentColor(value, currentColor string) string {
	matches := expandCurrentColor.FindAllStringIndex(value, -1)
	if len(matches) == 0 {
		return value
	}
	if len(matches)*len(currentColor) > maxReplacedColorBytes {
		throw("The value of `currentColor` is too long.")
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		b.WriteString(value[last:m[0]])
		b.WriteString(currentColor)
		last = m[1]
	}
	b.WriteString(value[last:])
	return b.String()
}

// isPaintableColor tells whether a value of `color` can be written to the SVG.
func isPaintableColor(value string) bool {
	switch lower := strings.ToLower(jsTrim(value)); lower {
	case "transparent", "currentcolor", "none":
		return true
	default:
		return isColor(value) || isCSSWideKeyword(lower)
	}
}

func shorten(value string) string {
	if len(value) > 200 {
		return strings.ToValidUTF8(value[:200], "") + "…"
	}
	return value
}

// checkColors throws for expanded values of a property that aren't colors.
func checkColors(name string, style *Obj) {
	check := func(value string) {
		if value != "" && !isPaintableColor(value) {
			throw("Invalid color for \"" + name + "\": \"" + shorten(value) + "\"")
		}
	}
	for _, e := range style.entries {
		if shadows, ok := e.val.([]*boxShadowValue); ok {
			for _, s := range shadows {
				check(s.color)
				if s.offsetX == nil || s.offsetY == nil {
					throw("Invalid value for CSS property \"" + name + "\"")
				}
			}
			continue
		}
		if !strings.HasSuffix(e.key, "Color") {
			continue
		}
		switch v := e.val.(type) {
		case string:
			check(v)
		case []string:
			for _, item := range v {
				check(item)
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok {
					check(s)
				}
			}
		}
	}
}

// isColorProperty tells whether values of a property can have color keywords.
func isColorProperty(name string) bool {
	switch name {
	case "color", "background", "textShadow", "boxShadow", "textDecoration", "WebkitTextStroke",
		"border", "borderTop", "borderRight", "borderBottom", "borderLeft", "outline":
		return true
	}
	return strings.HasSuffix(name, "Color")
}

// normalizeColorKeywords lowercases and aliases color keywords in values with
// colors: they are case-insensitive, and some aren't supported by
// css-to-react-native.
func normalizeColorKeywords(name, value string, convert bool) string {
	if !isColorProperty(name) {
		return value
	}
	parsed := parseValue(value)
	changed := false
	walkValue(parsed, func(node *cssNode, _ int, _ []*cssNode) bool {
		if node.typ == "function" {
			return strings.ToLower(node.value) != "url"
		}
		if node.typ != "word" || node.value == "" {
			return true
		}
		for i := 0; i < len(node.value); i++ {
			if c := node.value[i] | 0x20; c < 'a' || c > 'z' {
				return true
			}
		}
		lower := strings.ToLower(node.value)
		keyword, alias := lower, true
		switch {
		case lower == "cyan":
			keyword = "aqua"
		case lower == "magenta":
			keyword = "fuchsia"
		default:
			alias = false
			// `rebeccapurple` was added in CSS Color 4.
			if convert && lower == "rebeccapurple" {
				keyword = "#663399"
			}
		}
		if keyword != node.value && (alias || isColor(lower)) {
			node.value = keyword
			changed = true
		}
		return true
	})
	if !changed {
		return value
	}
	return stringifyValue(parsed...)
}

// restoreColors replaces converted colors in parsed styles by their original
// values.
func restoreColors(style, kept *Obj) *Obj {
	added := 0
	restored := &Obj{}
	for _, e := range style.entries {
		restored.Set(e.key, mapStyleStrings(e.val, func(s string) string {
			for _, color := range kept.entries {
				converted, original := color.key, str(color.val)
				count := 0
				if converted != "" {
					count = strings.Count(s, converted)
				}
				if count == 0 {
					continue
				}
				if added += count * len(original); added > maxReplacedColorBytes {
					throw("The colors are too long.")
				}
				s = strings.ReplaceAll(s, converted, original)
			}
			return s
		}))
	}
	return restored
}
