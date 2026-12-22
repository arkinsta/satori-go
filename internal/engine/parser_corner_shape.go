// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/corner-shape.ts.

package engine

import (
	"math"
	"regexp"
	"strings"
)

var (
	cornerSuperellipsePattern = regexp.MustCompile(`^superellipse\(` + shapesSpace + `*(-?infinity|[-+]?(?:\d*\.)?\d+(?:e[-+]?\d+)?)` + shapesSpace + `*\)$`)
	cornerShapesPattern       = regexp.MustCompile(`(?i:superellipse)\([^)]*\)|` + shapesNoSpace + `+`)
)

func cornerShapeInvalid(value string) {
	throw("%s", `Invalid corner shape value: "`+value+`".`)
}

// parseCornerShapeValue returns the exponent of a corner shape, which can be
// infinite. Like upstream, it throws if the value is invalid, and so never
// returns nil.
func parseCornerShapeValue(value string) *float64 {
	normalized := strings.ToLower(jsTrim(value))
	switch normalized {
	case "round":
		return ptr(1.0)
	case "squircle":
		return ptr(2.0)
	case "square":
		return ptr(math.Inf(1))
	case "bevel":
		return ptr(0.0)
	case "scoop":
		return ptr(-1.0)
	case "notch":
		return ptr(math.Inf(-1))
	}
	match := cornerSuperellipsePattern.FindStringSubmatch(normalized)
	if match == nil {
		cornerShapeInvalid(value)
	}
	switch match[1] {
	case "infinity":
		return ptr(math.Inf(1))
	case "-infinity":
		return ptr(math.Inf(-1))
	}
	shape := toNumber(match[1])
	if !isFinite(shape) {
		cornerShapeInvalid(value)
	}
	return &shape
}

// splitCornerShapeValues splits and checks a list of corner shapes.
func splitCornerShapeValues(value string, maxValues int) []string {
	values := cornerShapesPattern.FindAllString(value, -1)
	if len(values) < 1 || len(values) > maxValues {
		cornerShapeInvalid(value)
	}
	for _, shape := range values {
		parseCornerShapeValue(shape)
	}
	return values
}
