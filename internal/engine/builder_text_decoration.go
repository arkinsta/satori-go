// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/text-decoration.ts.

package engine

import (
	"math"
	"strings"
)

func decorationSkipInkSegments(start, end float64, glyphBoxes []glyphBox, y, strokeWidth, baseline float64) [][2]float64 {
	halfStroke := strokeWidth / 2
	bleed := max(halfStroke, float64(strokeWidth*1.25))
	var skipRanges [][2]float64

	for _, b := range glyphBoxes {
		// Only skip glyphs that actually cross the underline position and extend below the baseline.
		if b.y2 < baseline+halfStroke || b.y1 > y+halfStroke {
			continue
		}

		from := max(start, b.x1-bleed)
		to := min(end, b.x2+bleed)

		if from >= to {
			continue
		}
		if len(skipRanges) == 0 {
			skipRanges = append(skipRanges, [2]float64{from, to})
			continue
		}

		last := &skipRanges[len(skipRanges)-1]
		if from <= last[1] {
			last[1] = max(last[1], to)
		} else {
			skipRanges = append(skipRanges, [2]float64{from, to})
		}
	}

	if len(skipRanges) == 0 {
		return [][2]float64{{start, end}}
	}

	var segments [][2]float64
	cursor := start

	for _, r := range skipRanges {
		if r[0] > cursor {
			segments = append(segments, [2]float64{cursor, r[0]})
		}
		cursor = max(cursor, r[1])
		if cursor >= end {
			break
		}
	}

	if cursor < end {
		segments = append(segments, [2]float64{cursor, end})
	}

	return segments
}

// getDecorationLines returns the lines of `text-decoration-line`.
func getDecorationLines(style *Obj) []string {
	line := style.Get("textDecorationLine")
	if !truthy(line) || line == "none" {
		return nil
	}
	return strings.Split(str(line), " ")
}

// resolveDecorationLength resolves a percentage of the font size or a length.
// ok is false for undefined.
func resolveDecorationLength(value any, fontSize float64) (length float64, ok bool) {
	switch value := value.(type) {
	case float64:
		return value, true
	case string:
		if strings.HasSuffix(value, "%") {
			return float64(parseFloat(value) / 100 * fontSize), true
		}
	}
	return 0, false
}

// getDecorationThickness returns the thickness of decoration lines.
func getDecorationThickness(style *Obj) float64 {
	fontSize := style.NumOr("fontSize", math.NaN())
	thickness, ok := resolveDecorationLength(style.Get("textDecorationThickness"), fontSize)
	// The UA should use such font-based information when choosing auto line thicknesses wherever appropriate.
	// https://drafts.csswg.org/css-text-decor-4/#text-decoration-thickness
	if !ok {
		return max(1, float64(fontSize*0.1))
	}
	return max(0, thickness)
}

// getUnderlineY returns the distance of the underline's center from the top of
// the text. A `text-underline-offset` is the distance of its top edge from the
// baseline.
func getUnderlineY(style *Obj, ascender, thickness float64) float64 {
	offset, ok := resolveDecorationLength(style.Get("textUnderlineOffset"), style.NumOr("fontSize", math.NaN()))
	if !ok {
		return float64(ascender * 1.1)
	}
	return ascender + offset + thickness/2
}

// decorationMaxWaves bounds the curves of a wavy line. Longer lines, of over
// 16,000px, are drawn straight.
const decorationMaxWaves = 8192

// decorationWavyPath returns a wavy line along a segment, starting and ending at
// its center.
func decorationWavyPath(x1, x2, y, thickness float64) string {
	amplitude := max(1, thickness)
	period := max(4, thickness*4)
	var d strings.Builder
	d.WriteString("M" + numStr(x1) + " " + numStr(y))
	if (x2-x1)/(period/2) > decorationMaxWaves {
		d.WriteString("L" + numStr(x2) + " " + numStr(y))
		return d.String()
	}
	for x := x1; x < x2; x += period / 2 {
		half := min(period/2, x2-x)
		direction := -1.0
		if math.Mod(jsRound((x-x1)/(period/2)), 2) != 0 {
			direction = 1
		}
		d.WriteString(" q" + numStr(half/2) + " " + numStr(direction*amplitude*2) + " " + numStr(half) + " 0")
		if x+period/2 == x {
			break
		}
	}
	return d.String()
}

type decorationArgs struct {
	width, left, top, ascender float64
	clipPathId                 string // "" = undefined
	matrix                     string
	glyphBoxes                 []glyphBox
}

func buildDecoration(a decorationArgs, style *Obj) string {
	height := getDecorationThickness(style)
	if height == 0 || height != height {
		return ""
	}

	decorationStyle := style.Get("textDecorationStyle")
	color := style.Get("textDecorationColor")
	if !truthy(color) {
		color = style.Get("color")
	}
	var dasharray any
	switch decorationStyle {
	case "dashed":
		dasharray = numStr(height*1.2) + " " + numStr(height*2)
	case "dotted":
		dasharray = "0 " + numStr(height*2)
	}
	lineCap := ternary(decorationStyle == "dotted", "round", "square")
	skipInk := style.Get("textDecorationSkipInk") != "none"

	var content strings.Builder
	buildLine := func(line string, y float64) {
		segments := [][2]float64{{a.left, a.left + a.width}}
		if line == "underline" && skipInk && len(a.glyphBoxes) > 0 {
			segments = decorationSkipInkSegments(a.left, a.left+a.width, a.glyphBoxes, y, height, a.top+a.ascender)
		}

		if decorationStyle == "wavy" {
			for _, s := range segments {
				content.WriteString(xmlString("path", obj(
					"d", decorationWavyPath(s[0], s[1], y, height),
					"fill", "none",
					"stroke", color,
					"stroke-width", height,
					"transform", a.matrix,
				), ""))
			}
			return
		}

		draw := func(y float64) {
			for _, s := range segments {
				content.WriteString(xmlString("line", obj(
					"x1", s[0],
					"y1", y,
					"x2", s[1],
					"y2", y,
					"stroke", color,
					"stroke-width", height,
					"stroke-dasharray", dasharray,
					"stroke-linecap", lineCap,
					"transform", a.matrix,
				), ""))
			}
		}
		draw(y)
		// https://www.w3.org/TR/css-backgrounds-3/#valdef-line-style-double
		if decorationStyle == "double" {
			draw(y + height + 1)
		}
	}

	for _, line := range getDecorationLines(style) {
		switch line {
		case "line-through":
			buildLine(line, a.top+float64(a.ascender*0.7))
		case "underline":
			buildLine(line, a.top+getUnderlineY(style, a.ascender, height))
		default:
			buildLine(line, a.top-height/2)
		}
	}

	if a.clipPathId != "" && content.Len() > 0 {
		return xmlString("g", obj("clip-path", "url(#"+a.clipPathId+")"), content.String())
	}
	return content.String()
}
