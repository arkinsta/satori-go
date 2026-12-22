// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/border-radius.ts.

package engine

import "regexp"

var borderRadiusLength = regexp.MustCompile(`^(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?(?:[a-zA-Z]+|%)?$`)

// splitRadius returns the components of a value, split at whitespace outside of
// functions.
func splitRadius(value string) []string {
	components := []string{}
	for _, node := range parseValue(value) {
		if node.typ != "space" && node.typ != "comment" {
			components = append(components, stringifyValue(node))
		}
	}
	return components
}

// isRadius is whether a component is a non-negative length or percentage.
func isRadius(component string) bool {
	return borderRadiusLength.MatchString(component) || mathFunction.MatchString(component)
}

// expandBorderRadius returns the radii of the corners, from the top left one. A
// corner with different horizontal and vertical radii has both, separated by a
// space. https://drafts.csswg.org/css-backgrounds-3/#border-radius
func expandBorderRadius(value string) *Obj {
	invalid := func() { throw("Invalid value for CSS property \"borderRadius\": \"%s\".", value) }
	// The vertical radii come after a slash.
	parts := [][]string{nil}
	for _, node := range parseValue(value) {
		if colorIsSlash(node) {
			parts = append(parts, nil)
		} else if node.typ == "div" {
			invalid()
		} else if node.typ != "space" && node.typ != "comment" {
			parts[len(parts)-1] = append(parts[len(parts)-1], stringifyValue(node))
		}
	}
	if len(parts) > 2 {
		invalid()
	}
	for i, radii := range parts {
		if len(radii) == 0 || len(radii) > 4 {
			invalid()
		}
		for _, radius := range radii {
			if !isRadius(radius) {
				invalid()
			}
		}
		for j := len(radii); j < 4; j++ {
			radii = append(radii, radii[max(j-2, 0)])
		}
		parts[i] = radii
	}
	result := obj()
	for i, corner := range [...]string{"borderTopLeftRadius", "borderTopRightRadius", "borderBottomRightRadius", "borderBottomLeftRadius"} {
		radius := parts[0][i]
		if len(parts) == 2 {
			radius += " " + parts[1][i]
		}
		result.Set(corner, radius)
	}
	return result
}
