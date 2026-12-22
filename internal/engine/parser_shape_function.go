// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/shape-function.ts.

package engine

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

func shapeHorizontalKeyword(token string) (float64, bool) {
	switch token {
	case "left", "x-start":
		return 0, true
	case "center":
		return 0.5, true
	case "right", "x-end":
		return 1, true
	}
	return 0, false
}

func shapeVerticalKeyword(token string) (float64, bool) {
	switch token {
	case "top", "y-start":
		return 0, true
	case "center":
		return 0.5, true
	case "bottom", "y-end":
		return 1, true
	}
	return 0, false
}

func shapeIsKeyword(token string) bool {
	_, horizontal := shapeHorizontalKeyword(token)
	_, vertical := shapeVerticalKeyword(token)
	return horizontal || vertical
}

func shapeFormat(value float64) string { return numStr(jsRound(value*1000) / 1000) }

func shapePoint(p point) string { return shapeFormat(p[0]) + "," + shapeFormat(p[1]) }

var shapeStartPattern = regexp.MustCompile(`^(?:(nonzero|evenodd)` + shapesSpace + `+)?from` + shapesSpace + `+(` + shapesDot + `+)$`)

// shapeContext is what lengths of a `shape()` are relative to.
type shapeContext struct {
	width, height  float64
	inheritedStyle *Obj
}

// parseShapeFunction converts `shape()` to a path, or returns nil for other
// values.
func parseShapeFunction(value string, width, height float64, inheritedStyle *Obj) *Obj {
	args, ok := strings.CutPrefix(value, "shape(")
	if !ok || !strings.HasSuffix(args, ")") {
		return nil
	}
	parts := splitEffects(args[:len(args)-1], nil)
	if len(parts) == 0 || parts[0] == "" {
		throw("Invalid `shape()` value.")
	}
	startMatch := shapeStartPattern.FindStringSubmatch(parts[0])
	if startMatch == nil {
		throw("Invalid `shape()` starting point.")
	}
	fillRule := startMatch[1]
	if fillRule == "" {
		fillRule = "nonzero"
	}

	c := shapeContext{width, height, inheritedStyle}
	current := c.position(shapeTokenize(startMatch[2]), false)
	subpathStart := current
	var path strings.Builder
	add := func(parts ...string) {
		for _, part := range parts {
			path.WriteString(part)
		}
	}
	add("M", shapePoint(current))

	for _, part := range parts[1:] {
		tokens := shapeTokenize(part)
		command := "undefined"
		if len(tokens) > 0 {
			command = tokens[0]
			tokens = tokens[1:]
		}

		switch command {
		case "close":
			if len(tokens) > 0 {
				throw("Invalid `close` command in `shape()`.")
			}
			add(" Z")
			current = subpathStart

		case "move", "line":
			current = c.endpoint(tokens, current)
			if command == "move" {
				add(" M", shapePoint(current))
				subpathStart = current
			} else {
				add(" L", shapePoint(current))
			}

		case "hline", "vline":
			if len(tokens) != 2 || tokens[0] != "to" && tokens[0] != "by" {
				throw("Invalid `%s` command in `shape()`.", command)
			}
			axis, letter, base, keyword := 0, " H", width, shapeHorizontalKeyword
			if command == "vline" {
				axis, letter, base, keyword = 1, " V", height, shapeVerticalKeyword
			}
			if tokens[0] == "by" {
				current[axis] += c.length(tokens[1], base)
			} else if share, ok := keyword(tokens[1]); ok {
				current[axis] = share * base
			} else {
				current[axis] = c.length(tokens[1], base)
			}
			add(letter, shapeFormat(current[axis]))

		case "curve", "smooth":
			endpointTokens, controlTokens := tokens, []string(nil)
			withIndex := slices.Index(tokens, "with")
			if withIndex != -1 {
				endpointTokens, controlTokens = tokens[:withIndex], tokens[withIndex+1:]
			}
			endpoint := c.endpoint(endpointTokens, current)
			if command == "curve" && withIndex == -1 {
				throw("A `curve` command requires a control point.")
			}
			var controls []string
			if len(controlTokens) > 0 {
				if slash := slices.Index(controlTokens, "/"); slash == -1 {
					controls = []string{shapePoint(c.controlPoint(controlTokens, current, endpoint))}
				} else {
					controls = []string{
						shapePoint(c.controlPoint(controlTokens[:slash], current, endpoint)),
						shapePoint(c.controlPoint(controlTokens[slash+1:], current, endpoint)),
					}
				}
			}
			end := shapePoint(endpoint)
			switch {
			case command == "curve" && len(controls) == 1:
				add(" Q", controls[0], " ", end)
			case command == "curve" && len(controls) == 2:
				add(" C", controls[0], " ", controls[1], " ", end)
			case command == "curve":
				throw("A `curve` command accepts one or two control points.")
			case len(controls) == 0:
				add(" T", end)
			case len(controls) == 1:
				add(" S", controls[0], " ", end)
			default:
				throw("A `smooth` command accepts at most one control point.")
			}
			current = endpoint

		case "arc":
			current = c.arc(tokens, current, add)

		default:
			throw("%s", "Unsupported `"+command+"` command in `shape()`.")
		}
	}
	return obj("type", "path", "d", path.String(), "fill-rule", fillRule)
}

func (c shapeContext) arc(tokens []string, current point, add func(parts ...string)) point {
	isOption := func(token string) bool {
		switch token {
		case "cw", "ccw", "large", "small", "rotate":
			return true
		}
		return false
	}
	endpointTokens, options := tokens, []string(nil)
	if i := slices.IndexFunc(tokens, func(token string) bool { return token == "of" || isOption(token) }); i != -1 {
		endpointTokens, options = tokens[:i], tokens[i:]
	}
	endpoint := c.endpoint(endpointTokens, current)
	rx, ry, rotation := 0.0, 0.0, 0.0
	large, sweep := "0", "0"
	for i := 0; i < len(options); i++ {
		switch option := options[i]; option {
		case "of":
			i++
			first := shapesAt(options, i)
			if first == "" {
				throw("Invalid `arc` radius in `shape()`.")
			}
			if second := shapesAt(options, i+1); second != "" && !isOption(second) {
				i++
				rx = c.length(first, c.width)
				ry = c.length(second, c.height)
			} else {
				base := math.Sqrt(float64(c.width*c.width)+float64(c.height*c.height)) / math.Sqrt2
				rx = c.length(first, base)
				ry = rx
			}
		case "cw":
			sweep = "1"
		case "ccw":
			sweep = "0"
		case "large":
			large = "1"
		case "small":
			large = "0"
		case "rotate":
			i++
			angle := shapesAt(options, i)
			if angle == "" {
				throw("Invalid `arc` rotation in `shape()`.")
			}
			degrees, ok := shapesDegree(angle)
			if !ok {
				throw("Invalid `arc` rotation in `shape()`.")
			}
			rotation = degrees
		default:
			throw("Invalid `arc` option in `shape()`.")
		}
	}
	add(" A", shapePoint(point{math.Abs(rx), math.Abs(ry)}), " ", shapeFormat(rotation), " ", large, " ", sweep, " ", shapePoint(endpoint))
	return endpoint
}

func shapeTokenize(value string) []string {
	return shapesFields(strings.ReplaceAll(value, "/", " / "))
}

func (c shapeContext) endpoint(tokens []string, current point) point {
	mode := shapesAt(tokens, 0)
	if mode != "to" && mode != "by" {
		throw("A `shape()` command must use `to` or `by`.")
	}
	p := c.position(tokens[1:], false)
	if mode == "by" {
		return point{current[0] + p[0], current[1] + p[1]}
	}
	return p
}

func (c shapeContext) controlPoint(tokens []string, start, end point) point {
	pointTokens, reference := tokens, ""
	if from := slices.Index(tokens, "from"); from != -1 {
		if from+2 != len(tokens) {
			throw("Invalid control point reference in `shape()`.")
		}
		pointTokens, reference = tokens[:from], tokens[from+1]
	}
	p := c.position(pointTokens, true)
	if reference == "start" || reference == "" && !slices.ContainsFunc(tokens, shapeIsKeyword) {
		return point{start[0] + p[0], start[1] + p[1]}
	}
	if reference == "end" {
		return point{end[0] + p[0], end[1] + p[1]}
	}
	return p
}

func (c shapeContext) position(tokens []string, isControlPoint bool) point {
	if len(tokens) == 0 || len(tokens) > 4 {
		throw("Invalid position in `shape()`.")
	}
	var p point
	var set [2]bool
	size := point{c.width, c.height}
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		axis := -1
		switch token {
		case "left", "right", "x-start", "x-end":
			axis = 0
		case "top", "bottom", "y-start", "y-end":
			axis = 1
		case "center":
			switch {
			case !set[0]:
				p[0], set[0] = c.width/2, true
			case !set[1]:
				p[1], set[1] = c.height/2, true
			default:
				throw("Invalid position in `shape()`.")
			}
			continue
		default:
			switch {
			case !set[0]:
				p[0], set[0] = c.length(token, c.width), true
			case !set[1]:
				p[1], set[1] = c.length(token, c.height), true
			default:
				throw("Invalid position in `shape()`.")
			}
			continue
		}
		set[axis] = true
		atStart := token == "left" || token == "x-start" || token == "top" || token == "y-start"
		if next := shapesAt(tokens, i+1); next != "" && !shapeIsKeyword(next) {
			offset := c.length(next, size[axis])
			if atStart {
				p[axis] = offset
			} else {
				p[axis] = size[axis] - offset
			}
			i++
		} else if atStart {
			p[axis] = 0
		} else {
			p[axis] = size[axis]
		}
	}
	for axis := range p {
		if !set[axis] && !isControlPoint {
			p[axis] = size[axis] / 2
		}
	}
	return p
}

func (c shapeContext) length(value string, base float64) float64 {
	resolved := lengthToNumber(value, shapesFontSize(c.inheritedStyle), base, c.inheritedStyle, true)
	if resolved == nil {
		throw("%s", "Invalid length `"+value+"` in `shape()`.")
	}
	return *resolved
}
