// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/mask.ts.

package engine

import (
	"slices"
	"strings"
)

type maskProperty struct {
	image, position, size, repeat, origin, clip string
	// composite is how the layer is composited with the layers below it.
	composite string
	// mode is whether the alpha or the luminance of the image masks.
	mode string
}

var (
	maskBoxes              = []string{"border-box", "padding-box", "content-box", "margin-box", "fill-box", "stroke-box", "view-box"}
	maskCompositeOperators = []string{"add", "subtract", "intersect", "exclude"}
	maskModes              = []string{"alpha", "luminance", "match-source"}
	// maskWebkitOperators are the operators of `-webkit-mask-composite` that
	// have standard ones.
	maskWebkitOperators = map[string]string{
		"source-over": "add",
		"source-in":   "intersect",
		"source-out":  "subtract",
		"xor":         "exclude",
	}
)

// expandMask expands the `mask` shorthand into its longhands, as lists of the
// values of each layer: https://drafts.fxtf.org/css-masking/#the-mask
func expandMask(value string) *Obj {
	invalid := func() { throw("Invalid `mask` value: \"%s\".", value) }
	var layers []maskProperty
	for _, nodes := range layerSplit(value, invalid) {
		p := &layerParser{nodes: nodes, invalid: invalid}
		composite, mode := "", ""
		for ; p.index < len(nodes); p.index++ {
			word := p.wordAt(p.index)
			switch {
			case p.parseImageOrRepeat():
			case len(p.boxes) < 2 && (slices.Contains(maskBoxes, word) || len(p.boxes) == 1 && word == "no-clip"):
				p.boxes = append(p.boxes, word)
			case composite == "" && slices.Contains(maskCompositeOperators, word):
				composite = word
			case mode == "" && slices.Contains(maskModes, word):
				mode = word
			case p.parsePosition():
			default:
				invalid()
			}
		}
		layers = append(layers, maskProperty{
			image:     layerOr(p.image, "none"),
			position:  layerOr(p.position, "0% 0%"),
			size:      layerOr(p.size, "auto"),
			repeat:    layerOr(p.repeat, "repeat"),
			origin:    p.origin("border-box"),
			clip:      p.clip(),
			composite: layerOr(composite, "add"),
			mode:      layerOr(mode, "match-source"),
		})
	}
	list := func(get func(m *maskProperty) string) string {
		values := make([]string, len(layers))
		for i := range layers {
			values[i] = get(&layers[i])
		}
		return strings.Join(values, ", ")
	}
	return obj(
		"maskImage", list(func(m *maskProperty) string { return m.image }),
		"maskPosition", list(func(m *maskProperty) string { return m.position }),
		"maskSize", list(func(m *maskProperty) string { return m.size }),
		"maskRepeat", list(func(m *maskProperty) string { return m.repeat }),
		"maskOrigin", list(func(m *maskProperty) string { return m.origin }),
		"maskClip", list(func(m *maskProperty) string { return m.clip }),
		"maskComposite", list(func(m *maskProperty) string { return m.composite }),
		"maskMode", list(func(m *maskProperty) string { return m.mode }),
	)
}

// parseMask returns the layers of a mask, from the bottom one. Like in CSS,
// lists of values are repeated for layers that they're too short for.
func parseMask(style *Obj) []*maskProperty {
	get := func(name string) string {
		value := style.Get("mask" + name)
		if !truthy(value) {
			value = style.Get("WebkitMask" + name)
		}
		if !truthy(value) {
			return ""
		}
		return str(value)
	}
	values := func(name, initial string) func(i int) string {
		value := get(name)
		if value == "" {
			return func(int) string { return initial }
		}
		list := splitEffects(value, nil)
		return func(i int) string { return jsTrim(list[i%len(list)]) }
	}
	position := values("Position", "0% 0%")
	size := values("Size", "auto")
	repeat := values("Repeat", "repeat")
	origin := values("Origin", "border-box")
	clip := values("Clip", "border-box")
	composite := values("Composite", "add")
	mode := values("Mode", "match-source")

	var masks []*maskProperty
	for i, image := range splitEffects(get("Image"), nil) {
		if image == "" || image == "none" {
			continue
		}
		operator := valuesLower(composite(i))
		if standard, ok := maskWebkitOperators[operator]; ok {
			operator = standard
		}
		masks = append(masks, &maskProperty{
			image:     image,
			position:  position(i),
			size:      size(i),
			repeat:    repeat(i),
			origin:    origin(i),
			clip:      clip(i),
			composite: operator,
			mode:      valuesLower(mode(i)),
		})
	}
	slices.Reverse(masks)
	return masks
}
