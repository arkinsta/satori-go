// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/ascii-font.ts.

package engine

import (
	"math"
	"regexp"
)

// The characters of `--satori-ascii()`, drawn in the element's own font: each
// glyph's outline fitted into a cell, and its ink measured as the share of the
// cell it covers.

// asciiRamp is the default ramp of `--satori-ascii()`, light to dark.
const asciiRamp = " .:-=+*#%@"

type asciiGlyph struct {
	path string  // in a cell from (0, 0)
	ink  float64 // the share of the cell inked, from 0 to 1
}

// asciiEngine is what's used of a fontEngine.
type asciiEngine interface {
	measure(s string, style measureStyle) float64
	getSVG(s string, style glyphStyle, band *skipInkBand) glyphPaths
}

// asciiProbe is the size of the measuring font, and asciiSamplesX and
// asciiSamplesY are the samples across a cell for ink.
const (
	asciiProbe    = 100
	asciiSamplesX = 24
	asciiSamplesY = 32
)

// buildAsciiGlyphs returns the glyphs of the ramp's characters in cells of
// width × height. All share one size and baseline: the largest at which every
// glyph of the ramp fits the cell, from the top of the tallest to the bottom of
// the lowest, and each is centered across its cell.
func buildAsciiGlyphs(ramp string, width, height float64, engine *fontEngine) map[string]asciiGlyph {
	return asciiBuildGlyphs(ramp, width, height, engine)
}

func asciiBuildGlyphs(ramp string, width, height float64, engine asciiEngine) map[string]asciiGlyph {
	glyphs := map[string]asciiGlyph{}
	var chars []string
	for _, r := range ramp {
		char := string(r)
		if _, ok := glyphs[char]; !ok {
			glyphs[char] = asciiGlyph{}
			chars = append(chars, char)
		}
	}
	top, bottom, widest := math.Inf(1), math.Inf(-1), 0.0
	for _, char := range chars {
		widest = max(widest, asciiAdvance(engine, char, asciiProbe))
		for _, polygon := range asciiPolygons(asciiOutline(engine, char, asciiProbe, 0, 0)) {
			for _, p := range polygon {
				top = min(top, p[1])
				bottom = max(bottom, p[1])
			}
		}
	}
	if !(bottom > top) || shapesUnset(widest) {
		return glyphs
	}
	scale := min(width/widest, height/(bottom-top))
	fontSize := asciiProbe * scale
	baseline := (height-float64((bottom-top)*scale))/2 - float64(top*scale)
	for _, char := range chars {
		left := (width - asciiAdvance(engine, char, fontSize)) / 2
		path := asciiOutline(engine, char, fontSize, left, baseline)
		glyphs[char] = asciiGlyph{path, asciiInk(asciiPolygons(path), width, height)}
	}
	return glyphs
}

func asciiAdvance(engine asciiEngine, char string, fontSize float64) float64 {
	return engine.measure(char, measureStyle{fontSize: fontSize})
}

func asciiOutline(engine asciiEngine, char string, fontSize, left, top float64) string {
	if jsTrim(char) == "" {
		return ""
	}
	svg := engine.getSVG(char, glyphStyle{measureStyle: measureStyle{fontSize: fontSize}, left: left, top: top}, nil)
	return svg.path + svg.boldPath
}

// asciiInk returns the share of a cell inside the outline by the nonzero rule,
// sampled on a grid, so overlapping contours (as in variable fonts) count once.
func asciiInk(shapes [][]point, width, height float64) float64 {
	if len(shapes) == 0 {
		return 0
	}
	inside := 0
	for j := range asciiSamplesY {
		y := float64(((float64(j) + 0.5) / asciiSamplesY) * height)
		for i := range asciiSamplesX {
			x := float64(((float64(i) + 0.5) / asciiSamplesX) * width)
			winding := 0
			for _, polygon := range shapes {
				for k, p := range polygon {
					q := polygon[(k+1)%len(polygon)]
					if p[1] <= y && q[1] > y || !(p[1] <= y) && q[1] <= y {
						crossing := p[0] + float64(((y-p[1])/(q[1]-p[1]))*(q[0]-p[0]))
						if crossing > x {
							if q[1] > p[1] {
								winding++
							} else {
								winding--
							}
						}
					}
				}
			}
			if winding != 0 {
				inside++
			}
		}
	}
	return float64(inside) / (asciiSamplesX * asciiSamplesY)
}

var asciiPathPattern = regexp.MustCompile(`[MLQCZ]|-?\d*\.?\d+(?:e-?\d+)?`)

// asciiPolygons returns the contours of path data of absolute M, L, Q, C and Z
// commands.
func asciiPolygons(d string) [][]point {
	tokens := asciiPathPattern.FindAllString(d, -1)
	var result [][]point
	var contour []point
	var current point
	i := 0
	num := func() float64 {
		i++
		if i > len(tokens) {
			return math.NaN()
		}
		return toNumber(tokens[i-1])
	}
	pt := func() point {
		x := num()
		y := num()
		return point{x, y}
	}
	finish := func() {
		if len(contour) > 2 {
			result = append(result, contour)
		}
		contour = nil
	}
	const steps = 8
	for i < len(tokens) {
		i++
		switch tokens[i-1] {
		case "M":
			finish()
			current = pt()
			contour = append(contour, current)
		case "L":
			current = pt()
			contour = append(contour, current)
		case "Q":
			p1 := pt()
			p2 := pt()
			for k := 1; k <= steps; k++ {
				contour = append(contour, pathQuadraticAt(current, p1, p2, float64(k)/steps))
			}
			current = p2
		case "C":
			p1 := pt()
			p2 := pt()
			p3 := pt()
			for k := 1; k <= steps; k++ {
				contour = append(contour, pathCubicAt(current, p1, p2, p3, float64(k)/steps))
			}
			current = p3
		case "Z":
			finish()
		}
	}
	finish()
	return result
}
