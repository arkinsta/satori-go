// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Helpers of the parsers and builders of shapes, filters and geometry.

// shapesPi is Math.PI, typed, so that constant expressions with it are rounded
// like in JavaScript.
const shapesPi float64 = math.Pi

// Parts of regular expressions: JavaScript's \s, and `.` without the s flag.
const (
	shapesSpace   = `[\t-\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`
	shapesNoSpace = `[^\t-\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`
	shapesDot     = `[^\n\r\x{2028}\x{2029}]`
)

// shapesSpaceLen returns the length of the whitespace character at s[i:], or
// 0. It's JavaScript's /\s/.
func shapesSpaceLen(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	if s[i] < utf8.RuneSelf {
		if isJSSpace(s[i]) {
			return 1
		}
		return 0
	}
	r, n := utf8.DecodeRuneInString(s[i:])
	if shapesIsSpace(r) {
		return n
	}
	return 0
}

func shapesIsSpace(r rune) bool {
	if r < utf8.RuneSelf {
		return r == ' ' || r >= '\t' && r <= '\r'
	}
	return r != utf8.RuneError && strings.ContainsRune(jsSpaces, r)
}

// shapesFields is s.split(/\s+/).filter(Boolean).
func shapesFields(s string) []string { return strings.FieldsFunc(s, shapesIsSpace) }

// shapesWords is s.trim().split(/\s+/), which has at least one item.
func shapesWords(s string) []string {
	if words := shapesFields(s); len(words) > 0 {
		return words
	}
	return []string{""}
}

var shapesSeparatorPattern = regexp.MustCompile(`[,\t-\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+`)

// shapesNumbers is s.trim().split(/[\s,]+/).map(Number). Unlike with
// shapesFields, commas at the ends make empty items, which are 0.
func shapesNumbers(s string) []float64 {
	items := shapesSeparatorPattern.Split(jsTrim(s), -1)
	values := make([]float64, len(items))
	for i, item := range items {
		values[i] = toNumber(item)
	}
	return values
}

// shapesSplit is splitEffects(s, /\s/).filter(Boolean).
func shapesSplit(s string) []string {
	return shapesNonEmpty(splitEffects(s, isJSSpace))
}

// shapesSplitCommas is splitEffects(s, ',').map(trim).filter(Boolean).
func shapesSplitCommas(s string) []string {
	return shapesNonEmpty(splitEffects(s, nil))
}

func shapesNonEmpty(items []string) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item = jsTrim(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}

// shapesAt returns an item, or "" (undefined) if there's none. Items that were
// filtered are never empty.
func shapesAt(items []string, i int) string {
	if i >= 0 && i < len(items) {
		return items[i]
	}
	return ""
}

// shapesFunction parses `name(args)`, where name has letters, and dashes if
// they're allowed. Unless multiline is set, args can't have line breaks, like
// with `.` in a regular expression.
func shapesFunction(s string, dashes, multiline bool) (name, args string, ok bool) {
	i := 0
	for i < len(s) && (s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z' || dashes && s[i] == '-') {
		i++
	}
	if i == 0 || i+1 >= len(s) || s[i] != '(' || s[len(s)-1] != ')' {
		return "", "", false
	}
	name, args = s[:i], s[i+1:len(s)-1]
	if !multiline && strings.ContainsAny(args, "\n\r\u2028\u2029") {
		return "", "", false
	}
	return name, args, true
}

// shapesRound is +value.toFixed(digits).
func shapesRound(value float64, digits int) float64 {
	if value != value || math.Abs(value) >= 1e21 {
		return value
	}
	f, _ := strconv.ParseFloat(toFixed(value, digits), 64)
	return f
}

// shapesHypot is Math.hypot as V8 computes it: normalized to the largest
// number, with a Kahan summation.
func shapesHypot(values ...float64) float64 {
	largest := 0.0
	nan := false
	for _, v := range values {
		if math.IsInf(v, 0) {
			return math.Inf(1)
		}
		if v != v {
			nan = true
		}
		largest = math.Max(largest, math.Abs(v))
	}
	if nan {
		return math.NaN()
	}
	if largest == 0 {
		return 0
	}
	sum, compensation := 0.0, 0.0
	for _, v := range values {
		n := float64(math.Abs(v) / largest)
		summand := float64(n*n) - compensation
		preliminary := float64(sum + summand)
		compensation = float64(preliminary-sum) - summand
		sum = preliminary
	}
	return math.Sqrt(sum) * largest
}

func shapesDistance(a, b point) float64 { return shapesHypot(b[0]-a[0], b[1]-a[1]) }

// shapesCat joins strings and numbers, like a template string.
func shapesCat(parts ...any) string {
	var b strings.Builder
	for _, part := range parts {
		if s, ok := part.(string); ok {
			b.WriteString(s)
		} else {
			b.WriteString(str(part))
		}
	}
	return b.String()
}

// shapesFmt formats a coordinate with up to two decimals.
func shapesFmt(n float64) string { return numStr(jsRound(n*100) / 100) }

// shapesUnset is !n for a number: 0 or NaN.
func shapesUnset(n float64) bool { return n == 0 || n != n }

// shapesFontSize is style.fontSize, or NaN.
func shapesFontSize(style *Obj) float64 {
	if n, ok := style.Num("fontSize"); ok {
		return n
	}
	return math.NaN()
}

// shapesDegree is calcDegree(), without a result for units that aren't angles.
func shapesDegree(value string) (float64, bool) {
	degrees := calcDegree(value)
	return degrees, degrees == degrees
}

// shapesAny returns the number as a value of an object, or nil.
func shapesAny(n *float64) any {
	if n == nil {
		return nil
	}
	return *n
}

// shapesMatrixNumbers returns the numbers of an SVG `matrix()`, if it has six.
func shapesMatrixNumbers(matrix string) (m matrix2d, ok bool) {
	count := 0
	for i := 0; i < len(matrix); {
		// -?[\d.]+(?:e[-+]?\d+)?
		start := i
		if matrix[i] == '-' {
			i++
		}
		digits := i
		for i < len(matrix) && (matrix[i] >= '0' && matrix[i] <= '9' || matrix[i] == '.') {
			i++
		}
		if i == digits {
			i = start + 1
			continue
		}
		if i < len(matrix) && matrix[i] == 'e' {
			j := i + 1
			if j < len(matrix) && (matrix[j] == '-' || matrix[j] == '+') {
				j++
			}
			k := j
			for k < len(matrix) && matrix[k] >= '0' && matrix[k] <= '9' {
				k++
			}
			if k > j {
				i = k
			}
		}
		if count == 6 {
			return m, false
		}
		m[count] = toNumber(matrix[start:i])
		count++
	}
	return m, count == 6
}
