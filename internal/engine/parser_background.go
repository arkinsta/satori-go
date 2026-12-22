// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/background.ts.

package engine

import (
	"regexp"
	"slices"
	"strings"
)

var (
	layerImageFunction  = regexp.MustCompile(`^(?:` + valuesFold("url|(repeating-)?(linear|radial|conic)-gradient") + `)$`)
	layerLength         = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:` + valuesFold("px|em|rem|vw|vh|vmin|vmax|%") + `)?$`)
	layerRepeatKeywords = []string{"repeat", "space", "round", "no-repeat"}
	backgroundBoxes     = []string{"border-box", "padding-box", "content-box"}
)

// layerParser parses a layer of `background` or `mask`, whose components are
// common except for parse and boxes.
type layerParser struct {
	image, position, size, repeat string // "" when unset
	boxes                         []string

	nodes []*cssNode
	index int
	// invalid throws.
	invalid func()
}

// wordAt returns the keyword at an index, or an empty string.
func (p *layerParser) wordAt(i int) string {
	if i < len(p.nodes) && p.nodes[i].typ == "word" {
		return valuesLower(p.nodes[i].value)
	}
	return ""
}

func layerIsPosition(word string) bool {
	switch word {
	case "left", "right", "top", "bottom", "center":
		return true
	}
	return layerLength.MatchString(word)
}

func layerIsSize(word string) bool {
	return word == "auto" || word == "cover" || word == "contain" || layerLength.MatchString(word)
}

// parseImageOrRepeat parses an image or a repeat style at the index.
func (p *layerParser) parseImageOrRepeat() bool {
	node, word := p.nodes[p.index], p.wordAt(p.index)
	switch {
	case p.image == "" && (node.typ == "function" && layerImageFunction.MatchString(node.value) || word == "none"):
		p.image = stringifyValue(node)
	case p.repeat == "" && (word == "repeat-x" || word == "repeat-y"):
		p.repeat = word
	case p.repeat == "" && slices.Contains(layerRepeatKeywords, word):
		p.repeat = word
		if next := p.wordAt(p.index + 1); slices.Contains(layerRepeatKeywords, next) {
			p.repeat += " " + next
			p.index++
		}
	default:
		return false
	}
	return true
}

// parsePosition parses `<position> [ / <bg-size> ]?` at the index.
func (p *layerParser) parsePosition() bool {
	if p.position != "" || !layerIsPosition(p.wordAt(p.index)) {
		return false
	}
	take := func(tokens []string, limit int, matches func(string) bool) string {
		for len(tokens) < limit && matches(p.wordAt(p.index+1)) {
			p.index++
			tokens = append(tokens, p.wordAt(p.index))
		}
		return strings.Join(tokens, " ")
	}
	p.position = take([]string{p.wordAt(p.index)}, 4, layerIsPosition)
	if p.index+1 < len(p.nodes) && colorIsSlash(p.nodes[p.index+1]) {
		p.index++
		p.size = take(nil, 2, layerIsSize)
		if p.size == "" {
			p.invalid()
		}
	}
	return true
}

// layerSplit splits the nodes of a value into layers. An empty layer is invalid.
func layerSplit(value string, invalid func()) [][]*cssNode {
	layers := [][]*cssNode{nil}
	for _, node := range parseValue(value) {
		if colorIsComma(node) {
			layers = append(layers, nil)
		} else if node.typ != "space" && node.typ != "comment" {
			layers[len(layers)-1] = append(layers[len(layers)-1], node)
		}
	}
	for _, nodes := range layers {
		if len(nodes) == 0 {
			invalid()
		}
	}
	return layers
}

// layerOr is `value ?? fallback`.
func layerOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// origin and clip return the boxes of a layer.
func (p *layerParser) origin(initial string) string {
	if len(p.boxes) > 0 {
		return p.boxes[0]
	}
	return initial
}

func (p *layerParser) clip() string {
	if len(p.boxes) > 0 {
		return p.boxes[len(p.boxes)-1]
	}
	return "border-box"
}

// expandBackground expands the `background` shorthand into its longhands:
// https://www.w3.org/TR/css-backgrounds-3/#background
// Like other shorthands, omitted longhands are reset, which leaves them
// undefined here.
func expandBackground(value string) *Obj {
	invalid := func() { throw("Invalid `background` value: \"%s\".", value) }
	layerNodes := layerSplit(value, invalid)
	layers := make([]*layerParser, len(layerNodes))
	hasImage := false
	color := ""
	for i, nodes := range layerNodes {
		isFinal := i == len(layerNodes)-1
		p := &layerParser{nodes: nodes, invalid: invalid}
		attachment := false
		for ; p.index < len(nodes); p.index++ {
			node, word := nodes[p.index], p.wordAt(p.index)
			switch {
			case p.parseImageOrRepeat():
			case !attachment && (word == "scroll" || word == "fixed" || word == "local"):
				attachment = true
			case len(p.boxes) < 2 && (slices.Contains(backgroundBoxes, word) || isFinal && word == "text"):
				p.boxes = append(p.boxes, word)
			case p.parsePosition():
			case isFinal && color == "" && (node.typ == "word" || node.typ == "function") &&
				(word == "transparent" || cssColorParse(stringifyValue(node)) != nil):
				color = stringifyValue(node)
			default:
				invalid()
			}
		}
		if layerOr(p.image, "none") != "none" {
			hasImage = true
		}
		layers[i] = p
	}

	list := func(get func(p *layerParser) string) any {
		if !hasImage {
			return nil
		}
		values := make([]string, len(layers))
		for i, layer := range layers {
			values[i] = get(layer)
		}
		return strings.Join(values, ", ")
	}
	var clip any
	if c := layers[len(layers)-1].clip(); c != "border-box" {
		clip = c
	}
	return obj(
		"backgroundColor", orUndef(color),
		"backgroundImage", list(func(p *layerParser) string { return layerOr(p.image, "none") }),
		"backgroundPosition", list(func(p *layerParser) string { return layerOr(p.position, "0% 0%") }),
		"backgroundSize", list(func(p *layerParser) string { return layerOr(p.size, "auto") }),
		"backgroundRepeat", list(func(p *layerParser) string { return layerOr(p.repeat, "repeat") }),
		"backgroundOrigin", list(func(p *layerParser) string { return p.origin("padding-box") }),
		"backgroundClip", clip,
	)
}
