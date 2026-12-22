// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/transform-origin.ts.

package engine

import (
	"regexp"
	"slices"
)

// transformOrigin has the origin relative in % and absolute in px. If a
// direction is missing, the default is 50%, and 0 for the depth.
type transformOrigin struct{ xRelative, yRelative, xAbsolute, yAbsolute, zAbsolute *float64 }

var transformOriginZero = regexp.MustCompile(`^[+-]?0*\.?0+$`)

// transformOriginUnit parses a relative length in % or an absolute one in px.
// Both are nil if it's invalid.
func transformOriginUnit(word string, baseFontSize float64) (relative, absolute *float64) {
	// Zero doesn't need a unit.
	if transformOriginZero.MatchString(word) {
		return nil, ptr(0.0)
	}
	var value float64
	var unit string
	if tryCatch(func() { value, unit = parseCSSDimension(word) }) != nil {
		return nil, nil
	}
	switch unit {
	case "px":
		return nil, &value
	case "em":
		return nil, ptr(value * baseFontSize)
	case "rem":
		return nil, ptr(value * 16)
	case "%":
		return &value, nil
	}
	return nil, nil
}

func (o *transformOrigin) setWord(word string, baseFontSize float64, horizontal bool) {
	switch word {
	case "top":
		o.yRelative = ptr(0.0)
	case "left":
		o.xRelative = ptr(0.0)
	case "right":
		o.xRelative = ptr(100.0)
	case "bottom":
		o.yRelative = ptr(100.0)
	case "center":
	default:
		relative, absolute := transformOriginUnit(word, baseFontSize)
		switch {
		case absolute != nil && horizontal:
			o.xAbsolute = absolute
		case absolute != nil:
			o.yAbsolute = absolute
		case relative != nil && horizontal:
			o.xRelative = relative
		case relative != nil:
			o.yRelative = relative
		}
	}
}

func parseTransformOrigin(value any, baseFontSize float64) *transformOrigin {
	origin := &transformOrigin{}
	// If it's a single value and a number, then it's horizontal.
	if number, ok := value.(float64); ok {
		origin.xAbsolute = &number
		return origin
	}
	text, ok := value.(string)
	if !ok {
		return origin
	}
	var words []string
	if tryCatch(func() {
		for _, node := range parseValue(text) {
			if node.typ == "word" {
				words = append(words, node.value)
			}
		}
	}) != nil {
		return origin
	}

	switch len(words) {
	case 1:
		origin.setWord(words[0], baseFontSize, true)
	case 2, 3:
		// The optional third value is the depth, which must be a length.
		if len(words) == 3 {
			relative, absolute := transformOriginUnit(words[2], baseFontSize)
			if relative != nil {
				return origin
			}
			if absolute != nil && truthy(*absolute) {
				origin.zAbsolute = absolute
			}
			words = words[:2]
		}
		// Make words to be [horizontal, vertical].
		if words[0] == "top" || words[0] == "bottom" || words[1] == "left" || words[1] == "right" {
			slices.Reverse(words)
		}
		origin.setWord(words[0], baseFontSize, true)
		origin.setWord(words[1], baseFontSize, false)
	}
	return origin
}
