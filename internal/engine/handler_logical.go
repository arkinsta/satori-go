// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/logical.ts.

package engine

import (
	"regexp"
	"strings"
)

var (
	logicalBoxSide = regexp.MustCompile(`^(margin|padding|inset|border)(Inline|Block)(Start|End)?(Width|Style|Color)?$`)
	logicalSize    = regexp.MustCompile(`^(?:(min|max)(Inline|Block)|(inline|block))Size$`)
	logicalRadius  = regexp.MustCompile(`^border(Start|End)(Start|End)Radius$`)
)

// mayBeLogical is a cheap test that all logical properties pass.
func mayBeLogical(property string) bool {
	return strings.Contains(property, "nline") || strings.Contains(property, "lock") ||
		strings.HasPrefix(property, "borderStart") || strings.HasPrefix(property, "borderEnd")
}

func isLogicalProperty(property string) bool {
	return mayBeLogical(property) &&
		(logicalBoxSide.MatchString(property) || logicalSize.MatchString(property) || logicalRadius.MatchString(property))
}

// logicalSplitValues returns the values of a declaration, separated by
// whitespace outside functions.
func logicalSplitValues(value any) []any {
	s, ok := value.(string)
	if !ok {
		return []any{value}
	}
	var values []any
	for _, node := range parseValue(s) {
		if node.typ != "space" {
			values = append(values, stringifyValue(node))
		}
	}
	return values
}

// toPhysicalProperties returns the style with logical properties replaced by
// physical ones, for the horizontal writing mode of Satori: the inline axis is
// horizontal, and its start is the left side, or the right side with
// `direction: rtl`. They keep their position, so that later declarations still
// override earlier ones.
func toPhysicalProperties(style *Obj, direction string) *Obj {
	hasLogical := false
	for _, property := range style.Keys() {
		if isLogicalProperty(property) {
			hasLogical = true
			break
		}
	}
	if !hasLogical {
		return style
	}

	inlineStart, inlineEnd := "Left", "Right"
	if direction == "rtl" {
		inlineStart, inlineEnd = "Right", "Left"
	}

	result := &Obj{}
	set := func(property string, value any) {
		result.Delete(property)
		result.Set(property, value)
	}

	for _, e := range style.entries {
		property, value := e.key, e.val
		if !isLogicalProperty(property) {
			set(property, value)
			continue
		}
		if box := logicalBoxSide.FindStringSubmatch(property); box != nil {
			kind, axis, edge, part := box[1], box[2], box[3], box[4]
			start, end := "Top", "Bottom"
			if axis == "Inline" {
				start, end = inlineStart, inlineEnd
			}
			name := func(side string) string {
				if kind == "inset" {
					return strings.ToLower(side)
				}
				return kind + side + part
			}
			switch {
			case edge == "Start":
				set(name(start), value)
			case edge != "":
				set(name(end), value)
			case kind == "border" && part == "":
				// `border-inline` sets both sides to the same border.
				set(name(start), value)
				set(name(end), value)
			default:
				// Shorthands have the start value, and the end value if it differs.
				var first, second any
				if values := logicalSplitValues(value); len(values) > 1 {
					first, second = values[0], values[1]
				} else if len(values) == 1 {
					first, second = values[0], values[0]
				}
				set(name(start), first)
				set(name(end), second)
			}
		} else if size := logicalSize.FindStringSubmatch(property); size != nil {
			limit := size[1]
			dimension := "Height"
			if size[2] == "Inline" || size[3] == "inline" {
				dimension = "Width"
			}
			if limit == "" {
				dimension = strings.ToLower(dimension)
			}
			set(limit+dimension, value)
		} else if radius := logicalRadius.FindStringSubmatch(property); radius != nil {
			// The first edge is of the block axis, and the second of the inline axis.
			set("border"+ternary(radius[1] == "Start", "Top", "Bottom")+
				ternary(radius[2] == "Start", inlineStart, inlineEnd)+"Radius", value)
		}
	}
	return result
}
