// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"math"
	"strings"
)

// Helpers shared by the files of builder/.

// paintCheckSize aborts the render if a string being built is over the limit.
func paintCheckSize(env *renderEnv, size int) {
	if env != nil && env.limits.MaxSVGBytes > 0 && size > env.limits.MaxSVGBytes {
		abort(&LimitError{Limit: "MaxSVGBytes", Max: int64(env.limits.MaxSVGBytes)})
	}
}

// paintFixedNum is +n.toFixed(digits).
func paintFixedNum(n float64, digits int) float64 { return toNumber(toFixed(n, digits)) }

// paintHypot is Math.hypot() as V8 computes it.
func paintHypot(values ...float64) float64 {
	largest := 0.0
	isNaN := false
	for _, v := range values {
		if v != v {
			isNaN = true
		} else {
			largest = max(largest, math.Abs(v))
		}
	}
	switch {
	case math.IsInf(largest, 1):
		return largest
	case isNaN:
		return math.NaN()
	case largest == 0:
		return 0
	}
	var sum, compensation float64
	for _, v := range values {
		n := math.Abs(v) / largest
		summand := float64(n*n) - compensation
		preliminary := sum + summand
		compensation = (preliminary - sum) - summand
		sum = preliminary
	}
	return float64(math.Sqrt(sum) * largest)
}

// paintNum is `style[key] || 0` for a number.
func paintNum(style *Obj, key string) float64 { return style.NumOr(key, 0) }

// paintFontSize is `style.fontSize as number`.
func paintFontSize(style *Obj) float64 { return style.NumOr("fontSize", math.NaN()) }

// paintLength is lengthToNumber() with percentages, and NaN for undefined.
func paintLength(value any, base float64, style *Obj) float64 {
	return paintDeref(lengthToNumber(value, paintFontSize(style), base, style, true), math.NaN())
}

// paintDeref returns the value of an optional number, or a fallback.
func paintDeref(v *float64, fallback float64) float64 {
	if v == nil {
		return fallback
	}
	return *v
}

// paintURL is `url(#id)`, or undefined without an id.
func paintURL(id any) any {
	if !truthy(id) {
		return nil
	}
	return "url(#" + str(id) + ")"
}

// paintTransform is style.transform, or nil.
func paintTransform(style *Obj) *transformList {
	list, _ := style.Get("transform").(*transformList)
	return list
}

// paintFields is value.trim().split(/\s+/): it has at least one item.
func paintFields(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(jsSpaces, r) })
	if len(fields) == 0 {
		return []string{""}
	}
	return fields
}

// paintStrictEqual is a === b for style values.
func paintStrictEqual(a, b any) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case string:
		b, ok := b.(string)
		return ok && a == b
	case float64:
		b, ok := b.(float64)
		return ok && a == b
	case bool:
		b, ok := b.(bool)
		return ok && a == b
	case nullType:
		_, ok := b.(nullType)
		return ok
	}
	return false
}

func paintAll(sides []bool) bool {
	for _, side := range sides {
		if !side {
			return false
		}
	}
	return true
}

func paintAny(sides []bool) bool {
	for _, side := range sides {
		if side {
			return true
		}
	}
	return false
}

var paintSides = [4]string{"Top", "Right", "Bottom", "Left"}

// paintRectPath is the path of a rectangle.
func paintRectPath(x, y, w, h float64) string {
	return "M" + numStr(x) + "," + numStr(y) + "h" + numStr(w) + "v" + numStr(h) + "h" + numStr(-w) + "z"
}
