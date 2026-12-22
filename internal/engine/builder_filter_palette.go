// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/backdrop-filter.ts.

package engine

import (
	"math"
	"slices"
	"strings"
)

type paletteColor = [3]float64

// paletteTransform converts colors to luma and two color differences, Y, B − Y
// and R − Y, with the differences weighted less, so grays snap to grays before
// they snap to pale colors. The transform is linear, so which of two colors is
// nearer is still a side of a plane.
var paletteTransform = func() [3]paletteColor {
	y := paletteColor{0.299, 0.587, 0.114}
	c := math.Sqrt(0.7)
	return [3]paletteColor{
		y,
		{-y[0] * c, -y[1] * c, (1 - y[2]) * c},
		{(1 - y[0]) * c, -y[1] * c, -y[2] * c},
	}
}()

func paletteToSpace(color paletteColor) (result paletteColor) {
	for i, row := range paletteTransform {
		for k, v := range row {
			result[i] += float64(v * color[k])
		}
	}
	return result
}

func paletteDistance(a, b paletteColor) float64 {
	sum := 0.0
	for k, v := range a {
		sum += float64((v - b[k]) * (v - b[k]))
	}
	return sum
}

// paletteNeighbors returns the pairs of colors that are the nearest and second
// nearest of some color, in the order they're found.
func paletteNeighbors(space []paletteColor) [][]int {
	neighbors := make([][]int, len(space))
	add := func(i, j int) {
		if !slices.Contains(neighbors[i], j) {
			neighbors[i] = append(neighbors[i], j)
		}
	}
	const steps = 16
	for r := range steps + 1 {
		for g := range steps + 1 {
			for b := range steps + 1 {
				p := paletteToSpace(paletteColor{float64(r) / steps, float64(g) / steps, float64(b) / steps})
				first, second := -1, -1
				nearest, next := 0.0, 0.0
				for i, c := range space {
					d := paletteDistance(p, c)
					if first == -1 || d < nearest {
						second, next = first, nearest
						first, nearest = i, d
					} else if second == -1 || d < next {
						second, next = i, d
					}
				}
				if second != -1 {
					add(first, second)
					add(second, first)
				}
			}
		}
	}
	return neighbors
}

// palette snaps the element's colors to the nearest color of the palette, by
// distances in the space of paletteTransform.
//
// Which of two colors is nearer is a linear function of the color: the side of
// the plane halfway between them. So each palette color is a mask, the
// intersection of the sides facing it of the planes between it and its
// neighbors, each a steep `feColorMatrix` into alpha, multiplied by `in`
// composites. Neighbors are found by sampling colors, so only planes that bound
// a color's region are drawn. The colors are added up in their masks, so the
// antialiased edges between them blend exactly, and the element's alpha is kept.
// With dither, a Bayer matrix offsets the colors before they're snapped, by
// about the distance between palette colors.
func (b *filterBuilder) palette(requested []paletteColor, dither float64) {
	n := b.name
	// Repeated colors, such as those shared by two palettes, would split their
	// region between them, with a plane between equal colors.
	var colors, unit, space []paletteColor
	for _, c := range requested {
		if slices.Contains(colors, c) {
			continue
		}
		u := paletteColor{c[0] / 255, c[1] / 255, c[2] / 255}
		colors = append(colors, c)
		unit = append(unit, u)
		space = append(space, paletteToSpace(u))
	}
	neighbors := paletteNeighbors(space)

	// The colors without their alpha, opaque.
	source := n("opaque")
	b.matrix(b.input, filterStraightColors, source)
	if !shapesUnset(dither) {
		// Offsets of ±spread / 2 by the Bayer matrix, stored around 0.5.
		nearest := 0.0
		for i, c := range unit {
			d := math.Inf(1)
			for j, o := range unit {
				if i != j {
					d = min(d, shapesHypot(c[0]-o[0], c[1]-o[1], c[2]-o[2]))
				}
			}
			nearest += d / float64(len(unit))
		}
		spread := shapesRound(min(1, nearest/math.Sqrt(3)), 4)
		b.bayerField(filterDitherCell(dither), n("field"))
		// From the inverted thresholds f, the offset spread · (0.5 − f), plus 0.5,
		// in every channel. The field is gray, so every channel reads its red.
		row := shapesCat(-spread, " 0 0 0 ", shapesRound(0.5+spread/2, 4))
		b.matrix(n("field"), filterOpaqueMatrix(row), n("offset"))
		b.arithmetic(n("opaque"), n("offset"), n("dithered"), "k2", 1.0, "k3", 1.0, "k4", -0.5)
		source = n("dithered")
	}

	sum := ""
	for i, color := range colors {
		index := numStr(float64(i))
		mask := ""
		for _, j := range neighbors[i] {
			pair := index + "-" + numStr(float64(j))
			side := n("side" + pair)
			b.matrix(source, paletteSide(space[i], space[j]), side)
			if mask == "" {
				mask = side
				continue
			}
			b.composite(side, mask, "in", n("mask"+pair))
			mask = n("mask" + pair)
		}
		layer := n("layer" + index)
		b.flood(shapesCat("rgb(", jsRound(color[0]), ",", jsRound(color[1]), ",", jsRound(color[2]), ")"), n("color"+index))
		if mask != "" {
			b.composite(n("color"+index), mask, "in", layer)
		} else {
			b.add("feOffset", obj("in", n("color"+index), "result", layer))
		}
		if sum == "" {
			sum = layer
		} else {
			b.arithmetic(sum, layer, n("sum"+index), "k2", 1.0, "k3", 1.0)
			sum = n("sum" + index)
		}
	}
	b.composite(sum, b.input, "in", b.result)
}

// paletteSide is a color matrix that writes the side of the plane between colors
// p and q that's nearer to p into alpha: steep, so it's all or nothing but
// within a 255th of the plane.
func paletteSide(p, q paletteColor) string {
	// With q = Mp, d(q, b) − d(q, a) = 2q · (a − b) + |b|² − |a|², positive nearer
	// to a, which is 2 Mᵀ(a − b) · p + |b|² − |a|².
	var coefficients paletteColor
	constant := 0.0
	for m, row := range paletteTransform {
		for k := range coefficients {
			coefficients[k] += float64(2 * row[k] * (p[m] - q[m]))
		}
		constant = constant + float64(q[m]*q[m]) - float64(p[m]*p[m])
	}
	scale := 255 / max(1e-6, shapesHypot(coefficients[0], coefficients[1], coefficients[2]))
	var b strings.Builder
	b.WriteString("0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 ")
	for _, c := range coefficients {
		b.WriteString(numStr(shapesRound(c*scale, 4)))
		b.WriteByte(' ')
	}
	b.WriteString("0 ")
	b.WriteString(numStr(shapesRound(float64(constant*scale)+0.5, 4)))
	return b.String()
}
