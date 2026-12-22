// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/transform.ts.

package engine

import "math"

// transformFunction is a CSS transform function. Its arguments are strings from
// parseTransform, and from resolveTransform lengths in px, angles in degrees, and
// plain numbers. Percentages of the element's size, only allowed for the X and Y
// translations, are kept as strings such as "50%", or as *calcLength.
type transformFunction struct {
	name string
	args []any
}

type transformKind byte

const (
	transformLength transformKind = iota
	transformLengthOrPercentage
	transformNumber
	transformScale
	transformAngle
)

// transformDefinition has the argument kinds of a function. Those after minArgs
// are optional.
type transformDefinition struct {
	name    string
	minArgs int
	kinds   []transformKind
}

// transformDefinitions are the functions by their name in lower case, which is
// case-insensitive.
var transformDefinitions = transformNewDefinitions()

func transformNewDefinitions() map[string]*transformDefinition {
	const (
		L  = transformLength
		LP = transformLengthOrPercentage
		N  = transformNumber
		S  = transformScale
		A  = transformAngle
	)
	definitions := map[string]*transformDefinition{}
	for _, d := range []transformDefinition{
		{"matrix", 6, []transformKind{N, N, N, N, N, N}},
		{"matrix3d", 16, []transformKind{N, N, N, N, N, N, N, N, N, N, N, N, N, N, N, N}},
		{"translate", 1, []transformKind{LP, LP}},
		{"translateX", 1, []transformKind{LP}},
		{"translateY", 1, []transformKind{LP}},
		{"translateZ", 1, []transformKind{L}},
		{"translate3d", 3, []transformKind{LP, LP, L}},
		{"scale", 1, []transformKind{S, S}},
		{"scaleX", 1, []transformKind{S}},
		{"scaleY", 1, []transformKind{S}},
		{"scaleZ", 1, []transformKind{S}},
		{"scale3d", 3, []transformKind{S, S, S}},
		{"rotate", 1, []transformKind{A}},
		{"rotateX", 1, []transformKind{A}},
		{"rotateY", 1, []transformKind{A}},
		{"rotateZ", 1, []transformKind{A}},
		{"rotate3d", 4, []transformKind{N, N, N, A}},
		{"skew", 1, []transformKind{A, A}},
		{"skewX", 1, []transformKind{A}},
		{"skewY", 1, []transformKind{A}},
		{"perspective", 1, []transformKind{L}},
	} {
		definitions[valuesLower(d.name)] = &d
	}
	return definitions
}

// parseTransform splits a `transform` value into functions with their raw
// arguments. https://drafts.csswg.org/css-transforms-2/#transform-functions
func parseTransform(value string) []transformFunction {
	functions := []transformFunction{}
	nodes := colorSignificant(parseValue(value))
	if len(nodes) == 1 && colorIsWord(nodes[0], "none") {
		return functions
	}

	for _, node := range nodes {
		var definition *transformDefinition
		if node.typ == "function" {
			definition = transformDefinitions[valuesLower(node.value)]
		}
		if definition == nil {
			throw("Invalid transform function: \"%s\".", stringifyValue(node))
		}

		var args []any
		expectsArgument := true
		for _, arg := range node.nodes {
			if arg.typ == "space" || arg.typ == "comment" {
				continue
			}
			if colorIsComma(arg) && !expectsArgument {
				expectsArgument = true
				continue
			}
			text := stringifyValue(arg)
			if !expectsArgument || arg.typ != "word" && !(arg.typ == "function" && mathFunction.MatchString(text)) {
				throw("Invalid arguments in transform function \"%s\".", stringifyValue(node))
			}
			args = append(args, text)
			expectsArgument = false
		}
		if len(args) < definition.minArgs || len(args) > len(definition.kinds) {
			throw("Invalid number of arguments in transform function \"%s\".", stringifyValue(node))
		}
		functions = append(functions, transformFunction{definition.name, args})
	}
	return functions
}

// transformResolveArgument returns nil if the argument is invalid.
func transformResolveArgument(arg string, kind transformKind, toPixels func(length string) *float64) any {
	if mathFunction.MatchString(arg) {
		value := parseMath(arg, toPixels)
		if value == nil {
			return nil
		}
		// Scales can be percentages, like `calc(100% * -1)`, which are of 1, but
		// can't have lengths: those would add to the result without a basis.
		if kind == transformScale && value.percentage {
			if value.typ == "length" && value.evaluate(0) == 0 {
				return value.evaluate(1)
			}
			return nil
		}
		// Percentages are of the element's size.
		if value.percentage {
			if kind == transformLengthOrPercentage {
				return &calcLength{value.evaluate}
			}
			return nil
		}
		expected := "length"
		if kind == transformNumber || kind == transformScale {
			expected = "number"
		}
		if value.typ == expected || kind == transformAngle {
			return value.evaluate(0)
		}
		return nil
	}

	var number float64
	var unit string
	if tryCatch(func() { number, unit = parseCSSDimension(arg) }) != nil {
		return nil
	}
	typ := cssDimensionTypes[unit]
	switch kind {
	case transformNumber:
		if typ == "number" {
			return number
		}
	case transformScale:
		if typ == "number" {
			return number
		} else if typ == "percentage" {
			return number / 100
		}
	case transformAngle:
		if typ == "angle" {
			return calcDegree(arg)
		} else if typ == "number" && number == 0 {
			return 0.0
		}
	default:
		if typ == "percentage" && kind == transformLengthOrPercentage {
			return arg
		} else if typ == "length" {
			if pixels := toPixels(arg); pixels != nil {
				return *pixels
			}
		} else if typ == "number" && number == 0 {
			return 0.0
		}
	}
	return nil
}

// resolveTransform resolves the arguments of parsed transform functions to
// numbers. Lengths are converted to px with toPixels, which returns nil if
// they're invalid.
func resolveTransform(functions []transformFunction, toPixels func(length string) *float64) []transformFunction {
	result := make([]transformFunction, len(functions))
	for i, function := range functions {
		definition := transformDefinitions[valuesLower(function.name)]
		if definition == nil || len(function.args) > len(definition.kinds) {
			throw("Invalid transform function: \"%s\".", function.name)
		}
		args := make([]any, len(function.args))
		for j, arg := range function.args {
			raw, ok := arg.(string)
			if !ok {
				args[j] = arg
				continue
			}
			// Units are case-insensitive.
			lower := valuesLower(raw)
			// `perspective(none)` is the identity transform.
			if function.name == "perspective" && lower == "none" {
				args[j] = math.Inf(1)
				continue
			}
			args[j] = transformResolveArgument(lower, definition.kinds[j], toPixels)
			if args[j] == nil {
				throw("Invalid value \"%s\" in transform function %s().", raw, function.name)
			}
		}
		result[i] = transformFunction{function.name, args}
	}
	return result
}
