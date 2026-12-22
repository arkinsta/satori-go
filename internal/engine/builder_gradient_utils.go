// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/gradient/utils.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

var gradientPositionPattern = regexp.MustCompile(`(?i)^[+-]?(\d+(?:\.\d*)?|\.\d+)(px|em|rem|vw|vh|%|deg|turn|rad|grad)?$`)

// The placeholder lengths of math functions start here, see below.
const gradientMathPosition = 1e9

// gradientMaxStops bounds how many stops are added to approximate transitions.
// The original has no limit. Past it, transitions are interpolated by SVG.
const gradientMaxStops = 20000

// gradientFunction returns the function of a gradient, or nil.
func gradientFunction(gradient string) *cssNode {
	nodes := parseValue(gradient)
	if len(nodes) == 0 || nodes[0].typ != "function" {
		return nil
	}
	return nodes[0]
}

// expandColorStops expands color stops with two positions, e.g. `red 0 50%`,
// into two stops with the color, which is how they're defined and the only form
// css-gradient-parser supports.
//
// With math, math functions in the positions of color stops and hints, which
// css-gradient-parser drops, are replaced by placeholder lengths and added to
// it, see resolveMathPositions.
func expandColorStops(gradient string, math *[]string) string {
	fn := gradientFunction(gradient)
	if fn == nil {
		return gradient
	}

	args := [][]string{nil}
	for _, node := range fn.nodes {
		if node.typ == "div" && node.value == "," {
			args = append(args, nil)
		} else if node.typ != "space" && node.typ != "comment" {
			args[len(args)-1] = append(args[len(args)-1], stringifyValue(node))
		}
	}
	changed := false
	if math != nil {
		for index, tokens := range args {
			// The first argument can be the direction or shape instead.
			if index == 0 && (len(tokens) == 0 || !isColor(tokens[0])) {
				continue
			}
			for i, token := range tokens {
				if mathFunction.MatchString(token) {
					tokens[i] = numStr(gradientMathPosition+float64(len(*math))) + "px"
					*math = append(*math, token)
					changed = true
				}
			}
		}
	}
	expanded := make([]string, len(args))
	for i, tokens := range args {
		if len(tokens) == 3 && gradientPositionPattern.MatchString(tokens[1]) &&
			gradientPositionPattern.MatchString(tokens[2]) && isColor(tokens[0]) {
			changed = true
			expanded[i] = tokens[0] + " " + tokens[1] + ", " + tokens[0] + " " + tokens[2]
		} else {
			expanded[i] = strings.Join(tokens, " ")
		}
	}
	if !changed {
		return gradient
	}
	return fn.value + "(" + strings.Join(expanded, ", ") + ")"
}

var gradientIn = regexp.MustCompile(`(?i)\bin\b`)

// extractInterpolationMethod removes the color interpolation method of a
// gradient, `in <space> [<hue> hue]` in its first argument, which
// css-gradient-parser doesn't support.
func extractInterpolationMethod(gradient string) (string, *interpolationMethod) {
	if !gradientIn.MatchString(gradient) {
		return gradient, nil
	}
	fn := gradientFunction(gradient)
	if fn == nil {
		return gradient, nil
	}
	comma, index := -1, -1
	var first []string
	for i, node := range fn.nodes {
		if node.typ == "div" && node.value == "," {
			comma = i
			break
		}
		if node.typ != "space" && node.typ != "comment" {
			token := stringifyValue(node)
			if index == -1 && strings.ToLower(token) == "in" {
				index = len(first)
			}
			first = append(first, token)
		}
	}
	if comma == -1 || index == -1 {
		return gradient, nil
	}
	var end int
	var method *interpolationMethod
	for _, length := range [2]int{4, 2} {
		end = min(index+length, len(first))
		if method = parseInterpolationMethod(first[index:end:end]); method != nil {
			break
		}
	}
	if method == nil {
		return gradient, nil
	}
	first = append(first[:index:index], first[end:]...)
	result := fn.value + "("
	if len(first) > 0 {
		result += strings.Join(first, " ") + ", "
	}
	return result + jsTrim(stringifyValue(fn.nodes[comma+1:]...)) + ")", method
}

// gradientApplyHint moves the middle of the transition between two colors to a
// hint.
func gradientApplyHint(t, hint float64) float64 {
	if hint <= 0 {
		return 1
	}
	if hint >= 1 {
		return 0
	}
	return paintPow(t, math.Log(0.5)/math.Log(hint))
}

// gradientSubdivide adds stops between t0 and t1 until SVG's interpolation in
// sRGB without premultiplied alpha is within a level of each channel.
func gradientSubdivide(colorAt func(t float64) rgba, t0 float64, c0 rgba, t1 float64, c1 rgba, add func(t float64, color rgba), depth int) {
	t := (t0 + t1) / 2
	color := colorAt(t)
	var drawn rgba
	for i := range drawn {
		drawn[i] = (c0[i] + c1[i]) / 2
	}
	deviation := math.Abs(float64(color[3]*255) - float64(drawn[3]*255))
	for i := 0; i < 3; i++ {
		deviation = max(deviation, math.Abs(float64(color[i]*color[3])-float64(drawn[i]*drawn[3])))
	}
	if deviation <= 1 || depth >= 6 {
		return
	}
	gradientSubdivide(colorAt, t0, c0, t, color, add, depth+1)
	add(t, color)
	gradientSubdivide(colorAt, t, color, t1, c1, add, depth+1)
}

// gradientStop is a stop. hint is the position of the interpolation hint after
// it, or nil.
type gradientStop struct {
	color  string
	offset float64
	hint   *float64
}

// gradientSameColor is whether two parsed colors are the same, as compared by
// their JSON.
func gradientSameColor(a, b *cssColor) bool {
	same := func(a, b *float64) bool {
		isNull := func(n *float64) bool { return n == nil || !isFinite(*n) }
		if isNull(a) || isNull(b) {
			return isNull(a) && isNull(b)
		}
		return *a == *b
	}
	return a.space == b.space && same(a.alpha, b.alpha) &&
		same(a.coords[0], b.coords[0]) && same(a.coords[1], b.coords[1]) && same(a.coords[2], b.coords[2])
}

// gradientInterpolateStops: SVG interpolates gradients in sRGB without
// premultiplied alpha. Transitions in other color spaces, with hints, or between
// colors with different alpha are approximated with stops in between. Colors that
// SVG renderers may not support are converted.
func gradientInterpolateStops(env *renderEnv, stops []gradientStop, method *interpolationMethod, currentColor string) []gradientStop {
	result := make([]gradientStop, 0, len(stops))
	added := 0
	for i, a := range stops {
		env.tick()
		result = append(result, gradientStop{color: convertColors(a.color, currentColor, nil), offset: a.offset})
		if i+1 >= len(stops) {
			break
		}
		b := stops[i+1]
		length := b.offset - a.offset
		if !(length > 0) || added > gradientMaxStops {
			continue
		}
		from := parseCSSColor(a.color, currentColor)
		to := parseCSSColor(b.color, currentColor)
		if from == nil || to == nil {
			continue
		}
		rgbaA, rgbaB := toRGBA(*from), toRGBA(*to)
		if gradientSameColor(from, to) ||
			method == nil && (rgbaA == rgbaB || a.hint == nil && rgbaA[3] == rgbaB[3]) {
			continue
		}
		hint := 0.0
		if a.hint != nil {
			hint = (min(max(*a.hint, a.offset), b.offset) - a.offset) / length
		}
		colorAt := func(t float64) rgba {
			if a.hint != nil {
				t = gradientApplyHint(t, hint)
			}
			return mixColors(*from, *to, t, method)
		}
		add := func(t float64, color rgba) {
			added++
			result = append(result, gradientStop{color: serializeColor(color), offset: a.offset + float64(length*t)})
		}
		// Starts from quarters, so curves with the same middle are subdivided.
		previous := rgbaA
		for quarter := 1; quarter <= 4; quarter++ {
			t := float64(quarter) / 4
			color := rgbaB
			if quarter < 4 {
				color = colorAt(t)
			}
			gradientSubdivide(colorAt, t-0.25, previous, t, color, add, 0)
			if quarter < 4 {
				add(t, color)
			}
			previous = color
		}
	}
	return result
}

// resolveMathPositions resolves the math functions of expandColorStops to
// lengths, with percentages of the length of the gradient line.
func resolveMathPositions(stops []colorStop, math []string, length float64, inheritedStyle *Obj) []colorStop {
	if len(math) == 0 {
		return stops
	}
	resolve := func(position *lengthUnit) *lengthUnit {
		if position == nil || position.unit != "px" {
			return position
		}
		index := toNumber(position.value) - gradientMathPosition
		if !(index >= 0 && index < float64(len(math))) || index != float64(int(index)) {
			return position
		}
		fn := parseMath(math[int(index)], func(part string) *float64 {
			return lengthToNumber(part, paintFontSize(inheritedStyle), length, inheritedStyle, true)
		})
		// An invalid position is left out, like an omitted one.
		if fn == nil {
			return nil
		}
		value := fn.evaluate(length)
		if !isFinite(value) {
			return nil
		}
		return &lengthUnit{value: numStr(value), unit: "px"}
	}
	result := make([]colorStop, len(stops))
	for i, stop := range stops {
		result[i] = colorStop{color: stop.color, offset: resolve(stop.offset), hint: resolve(stop.hint)}
	}
	return result
}

// normalizeStops resolves the color stops based on the spec:
// https://drafts.csswg.org/css-images/#color-stop-syntax
func normalizeStops(a *gradientArgs, totalLength float64, colorStops []colorStop, repeating bool, method *interpolationMethod) []gradientStop {
	totalPercentage := 100.0
	if n := len(colorStops); n > 0 && repeating {
		if last := colorStops[n-1].offset; last != nil && last.unit == "%" {
			totalPercentage = toNumber(last.value)
		}
	}
	// All offsets are relative values (0-1) in SVG.
	resolve := func(position *lengthUnit) *float64 {
		if position == nil {
			return nil
		}
		if position.unit == "%" {
			return ptr(toNumber(position.value) / totalPercentage)
		}
		return ptr(paintLength(position.value+position.unit, totalLength, a.style) / totalLength)
	}

	stops := make([]gradientStop, 0, len(colorStops)+2)
	hasOffset := make([]bool, 0, len(colorStops)+2)
	push := func(color string, offset, hint *float64) {
		stops = append(stops, gradientStop{color: color, offset: paintDeref(offset, 0), hint: hint})
		hasOffset = append(hasOffset, offset != nil)
	}
	for i, stop := range colorStops {
		hint := resolve(stop.hint)
		if i == 0 {
			// First stop, ensure it's at the start.
			push(stop.color, ptr(0.0), hint)
			if stop.offset == nil || stop.offset.value == "0" {
				continue
			}
		}
		push(stop.color, resolve(stop.offset), hint)
	}
	if len(stops) == 0 {
		push("transparent", ptr(0.0), nil)
	}
	// Last stop, ensure it's at the end.
	last := len(stops) - 1
	if !hasOffset[last] {
		stops[last].offset = 1
		hasOffset[last] = true
	} else if stops[last].offset != 1 {
		if repeating {
			stops[last] = gradientStop{color: stops[last].color, offset: 1}
		} else {
			push(stops[last].color, ptr(1.0), nil)
		}
	}

	previousStop, nextStop := 0, 1
	// Evenly distribute the missing stop offsets.
	for i := range stops {
		if hasOffset[i] {
			previousStop = i
			continue
		}
		// Find the next stop that has an offset. The last one does.
		nextStop = max(nextStop, i)
		for !hasOffset[nextStop] {
			nextStop++
		}
		previous := stops[previousStop].offset
		stops[i].offset = float64(((stops[nextStop].offset-previous)/float64(nextStop-previousStop))*float64(i-previousStop)) + previous
	}

	interpolated := gradientInterpolateStops(a.env, stops, method, str(a.style.Get("color")))
	if a.asMask {
		for i, stop := range interpolated {
			if color := parseColor(stop.color, ""); color != nil {
				interpolated[i].color = "rgba(255, 255, 255, " + numStr(color[3]) + ")"
			}
		}
	}
	return interpolated
}
