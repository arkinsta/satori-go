// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/mask-image.ts.

package engine

import (
	"regexp"
	"strconv"
	"strings"
)

// maskAlphaFilter paints with white, keeping the alpha. SVG masks use the
// luminance, but the images of CSS masks use their alpha, unless `mask-mode` is
// `luminance`. Gradients are already drawn with white for masks.
const maskAlphaFilter = "0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 1 0"

func buildAlphaFilter(id string) string {
	return xmlString("filter", obj("id", id, "color-interpolation-filters", "sRGB"),
		xmlString("feColorMatrix", obj("type", "matrix", "values", maskAlphaFilter), ""))
}

// maskToBox: boxes that SVG and HTML elements share, others are the border box.
func maskToBox(name string) string {
	if name == "padding-box" || name == "content-box" {
		return name
	}
	return "border-box"
}

var maskURLStart = regexp.MustCompile(`(?i)^url\(`)

// buildMaskImage returns the id of the mask, or "" without one, and its
// definition.
func buildMaskImage(env *renderEnv, id string, b box, style, inheritedStyle *Obj) (string, string) {
	maskImage, _ := style.Get("maskImage").([]*maskProperty)
	miID := "satori_mi-" + id

	// Layers with their boxes, from the bottom one.
	type layer struct{ def, shape, composite string }
	var layers []layer
	size := 0
	for i, m := range maskImage {
		if m == nil {
			continue
		}
		layerID := miID + "-" + strconv.Itoa(i)
		origin := b
		if name := maskToBox(m.origin); name != "border-box" {
			origin = getBoxArea(b, style, name)
		}
		imageID, def := backgroundImage(env, backgroundImageArgs{
			id:       layerID,
			box:      b,
			origin:   origin,
			image:    m.image,
			size:     m.size,
			position: m.position,
			repeat:   m.repeat,
			asMask:   true,
		}, inheritedStyle)
		// A `none` layer doesn't mask the element.
		if imageID == "" {
			continue
		}
		area := b
		if name := maskToBox(m.clip); name != "border-box" {
			area = getBoxArea(b, style, name)
		}

		var filter any
		if maskURLStart.MatchString(jsTrim(m.image)) && m.mode != "luminance" {
			def += buildAlphaFilter(layerID + "-alpha")
			filter = "url(#" + layerID + "-alpha)"
		}
		layers = append(layers, layer{
			def: def,
			shape: xmlString("rect", obj(
				"x", area.left,
				"y", area.top,
				"width", area.width,
				"height", area.height,
				"fill", "url(#"+imageID+")",
				"filter", filter,
			), ""),
			composite: m.composite,
		})
		size += len(def)
		paintCheckSize(env, size)
	}

	if len(layers) == 0 {
		return "", ""
	}
	if len(layers) == 1 {
		return miID, xmlString("mask", obj("id", miID), layers[0].def+layers[0].shape)
	}

	// Layers are composited with masks, which renderers support better than
	// blending in masks. Each layer is a mask, and so is each result of
	// compositing it with the layers below. Inside them, white masked by
	// another mask paints that mask.
	rectOf := func(fill string, mask any) string {
		return xmlString("rect", obj("x", b.left, "y", b.top, "width", b.width, "height", b.height, "fill", fill, "mask", mask), "")
	}
	paint := func(maskID string) string { return rectOf("#fff", "url(#"+maskID+")") }
	masked := func(maskID, content string) string {
		return xmlString("g", obj("mask", "url(#"+maskID+")"), content)
	}

	var masks strings.Builder
	inverses := map[string]bool{}
	inverse := func(maskID string) string {
		inverseID := maskID + "-inverse"
		if !inverses[maskID] {
			inverses[maskID] = true
			masks.WriteString(xmlString("mask", obj("id", inverseID),
				rectOf("#fff", nil)+rectOf("#000", "url(#"+maskID+")")))
		}
		return inverseID
	}

	below := ""
	for i, l := range layers {
		layerID := miID + "-layer-" + strconv.Itoa(i)
		masks.WriteString(xmlString("mask", obj("id", layerID), l.def+l.shape))
		if i == 0 {
			below = layerID
			continue
		}

		var content string
		switch l.composite {
		case "intersect":
			content = masked(layerID, paint(below))
		case "subtract":
			content = masked(inverse(below), paint(layerID))
		case "exclude":
			// The two parts only overlap where layers are partly transparent, so
			// this is exact for opaque layers.
			content = masked(inverse(below), paint(layerID))
			content += masked(inverse(layerID), paint(below))
		default:
			content = paint(below) + paint(layerID)
		}
		resultID := miID
		if i != len(layers)-1 {
			resultID += "-" + strconv.Itoa(i)
		}
		masks.WriteString(xmlString("mask", obj("id", resultID), content))
		below = resultID
	}
	return miID, masks.String()
}
