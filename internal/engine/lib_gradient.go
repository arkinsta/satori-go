// SPDX-License-Identifier: MPL-2.0
// Derived from the npm package css-gradient-parser 0.0.17 (MIT, (c) 2023 Lynnnnnnxx).

package engine

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

type colorStop struct {
	color  string
	offset *lengthUnit // nil when not set
	hint   *lengthUnit
}

// lengthUnit is a length. Like the undefined that css-gradient-parser returns,
// an invalid value is "undefined", which is NaN as a number.
type lengthUnit struct{ value, unit string }

type linearGradient struct {
	orientationType  string // angular | directional
	orientationValue string // directional, without "to "
	angle            lengthUnit
	repeating        bool
	stops            []colorStop
}

type radialGradient struct {
	shape     string
	repeating bool
	size      []gradientSize
	position  gradientPosition
	stops     []colorStop
}

// gradientSize has the type keyword or length.
type gradientSize struct {
	typ, keyword string
	length       lengthUnit
}
type gradientPosition struct{ x, y gradientCoord }

// gradientCoord has the type keyword or length.
type gradientCoord struct {
	typ, keyword string
	length       lengthUnit
}

type conicGradient struct {
	angle     string
	position  string
	repeating bool
	stops     []conicStop
	// colorSpace and colorMethod are color.space and color.method, or "".
	colorSpace, colorMethod string
}

// conicStop is as css-gradient-parser returns it.
type conicStop struct {
	color  string
	offset *lengthUnit
	hint   *lengthUnit
}

const gradientAny = `([^\n\r\x{2028}\x{2029}]+)`

var (
	gradientLength     = regexp.MustCompile(`^(-?\d+\.?\d*)(%|vw|vh|px|em|rem|deg|rad|grad|turn|ch|vmin|vmax)?$`)
	gradientLinear     = regexp.MustCompile(`(repeating-)?linear-gradient\(` + gradientAny + `\)`)
	gradientRadial     = regexp.MustCompile(`(repeating-)?radial-gradient\(` + gradientAny + `\)`)
	gradientConic      = regexp.MustCompile(`(repeating-)?conic-gradient\(` + gradientAny + `\)`)
	gradientShape      = regexp.MustCompile(`circle|ellipse`)
	gradientRadialSize = regexp.MustCompile(`-?\d+\.?\d*(?:vw|vh|px|em|rem|%|rad|grad|turn|deg)?|closest-corner|closest-side|farthest-corner|farthest-side`)
)

// gradientSplit splits at commas, or whitespace, outside of parentheses.
func gradientSplit(input string, whitespace bool) []string {
	var result []string
	start, parens := 0, 0
	for i := 0; i < len(input); {
		size := 1
		switch input[i] {
		case '(':
			parens++
		case ')':
			parens--
		}
		separator := 0
		if whitespace {
			separator = valuesSpaceAt(input, i)
		} else if input[i] == ',' {
			separator = 1
		}
		if separator == 0 && input[i] >= utf8.RuneSelf {
			_, size = utf8.DecodeRuneInString(input[i:])
		}
		if parens == 0 && separator > 0 {
			result = append(result, jsTrim(input[start:i]))
			start = i + separator
		}
		i += max(size, separator)
	}
	return append(result, jsTrim(input[start:]))
}

func gradientResolveLength(v string) *lengthUnit {
	if v == "" {
		return nil
	}
	length := &lengthUnit{"undefined", "px"}
	if m := gradientLength.FindStringSubmatch(jsTrim(v)); m != nil {
		length.value = m[1]
		if m[2] != "" {
			length.unit = m[2]
		}
	}
	return length
}

func gradientResolveStops(v []string) []colorStop {
	stops := make([]colorStop, 0, len(v))
	for i := 0; i < len(v); i++ {
		parts := gradientSplit(v[i], true)
		stop := colorStop{color: parts[0]}
		if len(parts) > 1 {
			stop.offset = gradientResolveLength(parts[1])
		}
		if i+1 < len(v) && gradientLength.MatchString(v[i+1]) {
			stop.hint = gradientResolveLength(v[i+1])
			i++
		}
		stops = append(stops, stop)
	}
	return stops
}

// gradientArguments returns the arguments of a gradient.
func gradientArguments(input string, pattern *regexp.Regexp) (repeating bool, args []string) {
	m := pattern.FindStringSubmatch(input)
	if m == nil {
		// The TypeError of destructuring null.
		throw("%s", "object null is not iterable (cannot read property Symbol(Symbol.iterator))")
	}
	return m[1] != "", gradientSplit(m[2], false)
}

func gradientInvalid(input string) { throw("could not find syntax for this item: %s", input) }

func parseLinearGradient(s string) linearGradient {
	if !strings.HasPrefix(strings.TrimPrefix(s, "repeating-"), "linear-gradient") {
		gradientInvalid(s)
	}
	repeating, args := gradientArguments(s, gradientLinear)
	result := linearGradient{orientationType: "directional", orientationValue: "bottom", repeating: repeating}
	first := args[0]
	if direction, ok := strings.CutPrefix(first, "to "); ok {
		result.orientationValue = direction
		args = args[1:]
	} else if strings.HasSuffix(first, "turn") || strings.HasSuffix(first, "deg") || strings.HasSuffix(first, "rad") {
		result.orientationType, result.orientationValue = "angular", ""
		result.angle = *gradientResolveLength(first)
		args = args[1:]
	}
	result.stops = gradientResolveStops(args)
	return result
}

func gradientIsExtent(v string) bool {
	return v == "closest-corner" || v == "closest-side" || v == "farthest-corner" || v == "farthest-side"
}

func gradientParseCoord(v string) gradientCoord {
	switch v {
	case "":
		return gradientCoord{typ: "keyword", keyword: "center"}
	case "center", "left", "top", "right", "bottom":
		return gradientCoord{typ: "keyword", keyword: v}
	}
	length := gradientResolveLength(v)
	return gradientCoord{typ: "length", length: *length}
}

// gradientStartsWithColor is whether the first argument is a color stop.
func gradientStartsWithColor(v string) bool {
	if v == "" || strings.Contains(v, "circle") || strings.Contains(v, "ellipse") || strings.Contains(v, "at") {
		return false
	}
	c := v[0]
	return c == '#' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func parseRadialGradient(s string) radialGradient {
	if !strings.Contains(s, "radial-gradient") {
		gradientInvalid(s)
	}
	repeating, args := gradientArguments(s, gradientRadial)
	result := radialGradient{
		shape:     "ellipse",
		repeating: repeating,
		size:      []gradientSize{{typ: "keyword", keyword: "farthest-corner"}},
		position:  gradientPosition{gradientParseCoord(""), gradientParseCoord("")},
	}
	if gradientStartsWithColor(args[0]) {
		result.stops = gradientResolveStops(args)
		return result
	}

	prefix := strings.Split(args[0], "at")
	head := jsTrim(prefix[0])
	sizes := gradientRadialSize.FindAllString(head, -1)
	if shape := gradientShape.FindString(head); shape != "" {
		result.shape = shape
	} else if len(sizes) == 1 && !gradientIsExtent(sizes[0]) {
		result.shape = "circle"
	}
	if len(sizes) > 0 {
		result.size = make([]gradientSize, len(sizes))
		for i, size := range sizes {
			if gradientIsExtent(size) {
				result.size[i] = gradientSize{typ: "keyword", keyword: size}
			} else {
				result.size[i] = gradientSize{typ: "length", length: *gradientResolveLength(size)}
			}
		}
	}
	if len(prefix) > 1 {
		x, rest, _ := strings.Cut(jsTrim(prefix[1]), " ")
		y, _, _ := strings.Cut(rest, " ")
		result.position = gradientPosition{gradientParseCoord(x), gradientParseCoord(y)}
	}
	result.stops = gradientResolveStops(args[1:])
	return result
}

func parseConicGradient(s string) conicGradient {
	if !strings.Contains(s, "conic-gradient") {
		gradientInvalid(s)
	}
	repeating, args := gradientArguments(s, gradientConic)
	result := conicGradient{angle: "0deg", position: "center", repeating: repeating}

	prefix := gradientSplit(args[0], true)
	keyword, start := "", 0
	set := func(end int) {
		values := prefix[start:end]
		switch keyword {
		case "from":
			result.angle = strings.Join(values, " ")
		case "at":
			result.position = strings.Join(values, " ")
		case "in":
			result.colorSpace, result.colorMethod = "", ""
			if len(values) > 0 {
				result.colorSpace = values[0]
				result.colorMethod = strings.Join(values[1:], " ")
			}
		}
	}
	for i, token := range prefix {
		if token == "from" || token == "in" || token == "at" {
			set(i)
			keyword, start = token, i+1
		}
	}
	if keyword != "" {
		set(len(prefix))
		args = args[1:]
	}
	stops := gradientResolveStops(args)
	result.stops = make([]conicStop, len(stops))
	for i, stop := range stops {
		result.stops[i] = conicStop(stop)
	}
	return result
}
