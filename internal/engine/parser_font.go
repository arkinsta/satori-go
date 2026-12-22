// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/font.ts.

package engine

import (
	"regexp"
	"strings"
)

const fontShorthandPattern = `^[+-]?(?:\d+(?:\.\d*)?|\.\d+)`

var (
	fontShorthandNumber = regexp.MustCompile(fontShorthandPattern + `(?:[eE][+-]?\d+)?$`)
	fontShorthandLength = regexp.MustCompile(fontShorthandPattern + `(?:[eE][+-]?\d+)?(?:[a-zA-Z]+|%)$`)
	fontShorthandAngle  = regexp.MustCompile(fontShorthandPattern + `(?:` + valuesFold("deg|grad|rad|turn") + `)$`)
)

// fontReadComponent reads a component of the value from start, until whitespace
// or `/` outside of functions and strings. It returns where it ends.
func fontReadComponent(value string, start int) int {
	depth := 0
	var quote byte
	i := start
	for ; i < len(value); i++ {
		char := value[i]
		if quote != 0 {
			if char == '\\' {
				i++
			} else if char == quote {
				quote = 0
			}
			continue
		}
		switch {
		case char == '"' || char == '\'':
			quote = char
		case char == '(':
			depth++
		case char == ')':
			depth = max(depth-1, 0)
		case depth == 0 && (char == '/' || valuesSpaceAt(value, i) > 0):
			return i
		}
	}
	return min(i, len(value))
}

func fontSkipWhitespace(value string, start int) int {
	for {
		size := valuesSpaceAt(value, start)
		if size == 0 {
			return start
		}
		start += size
	}
}

func fontIsSize(component string) bool {
	switch valuesLower(component) {
	case "0", "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "larger", "smaller", "math":
		return true
	}
	return fontShorthandLength.MatchString(component) || mathFunction.MatchString(component)
}

// parseFontShorthand parses the `font` shorthand into the longhands it sets.
// Like in browsers, the longhands that aren't given are reset.
// https://drafts.csswg.org/css-fonts-4/#font-prop
func parseFontShorthand(value string) *Obj {
	invalid := func() { throw("Invalid value for CSS property \"font\": \"%s\".", value) }
	var style, variant, weight, stretch, size string

	i := fontSkipWhitespace(value, 0)
	// Up to four keywords of the style, variant, weight and width come first, in
	// any order, and `normal` for any of them.
	for count := 0; i < len(value); count++ {
		end := fontReadComponent(value, i)
		component := value[i:end]
		if fontIsSize(component) {
			size = component
			i = end
			break
		}
		if count >= 4 || end < len(value) && value[end] == '/' {
			invalid()
		}
		next := fontSkipWhitespace(value, end)
		lower := valuesLower(component)
		number := 0.0
		if fontShorthandNumber.MatchString(component) {
			number = toNumber(component)
		}
		switch {
		case lower == "normal":
			// Sets nothing that isn't reset.
		case style == "" && (lower == "italic" || lower == "oblique"):
			style = lower
			// `oblique` can be followed by an angle.
			angleEnd := fontReadComponent(value, next)
			if angle := value[next:angleEnd]; lower == "oblique" && fontShorthandAngle.MatchString(angle) {
				style += " " + angle
				next = fontSkipWhitespace(value, angleEnd)
			}
		case variant == "" && lower == "small-caps":
			variant = lower
		case weight == "" && (lower == "bold" || lower == "bolder" || lower == "lighter" || number >= 1 && number <= 1000):
			weight = lower
		case stretch == "" && fontIsStretch(lower):
			stretch = lower
		default:
			invalid()
		}
		i = next
	}
	if size == "" {
		invalid()
	}

	// The line height comes after a slash.
	lineHeight := "normal"
	i = fontSkipWhitespace(value, i)
	if i < len(value) && value[i] == '/' {
		i = fontSkipWhitespace(value, i+1)
		end := fontReadComponent(value, i)
		lineHeight = value[i:end]
		if lineHeight == "" {
			invalid()
		}
		i = end
	}

	// The families are the rest.
	family := jsTrim(value[i:])
	if family == "" || strings.HasPrefix(family, "/") {
		invalid()
	}

	return obj(
		"fontStyle", layerOr(style, "normal"),
		"fontVariant", layerOr(variant, "normal"),
		"fontWeight", layerOr(weight, "normal"),
		"fontStretch", layerOr(stretch, "normal"),
		"fontSize", size,
		"lineHeight", lineHeight,
		"fontFamily", family,
	)
}

func fontIsStretch(word string) bool {
	switch word {
	case "ultra-condensed", "extra-condensed", "condensed", "semi-condensed",
		"semi-expanded", "expanded", "extra-expanded", "ultra-expanded":
		return true
	}
	return false
}
