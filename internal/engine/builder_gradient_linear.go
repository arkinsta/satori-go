// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/builder/gradient/linear.ts.

package engine

import (
	"math"
	"strings"
)

// linearPoints are the ends of the gradient line, relative to the image.
type linearPoints struct{ x1, y1, x2, y2 float64 }

func buildLinearGradient(a *gradientArgs, image string) (string, string) {
	gradient, method := extractInterpolationMethod(image)
	var mathFunctions []string
	parsed := parseLinearGradient(expandColorStops(gradient, &mathFunctions))
	imageWidth, imageHeight := a.dimensions[0], a.dimensions[1]
	repeating := strings.HasPrefix(image, "repeating")

	// Calculate the direction.
	var points linearPoints
	var length float64
	if parsed.orientationType == "directional" {
		points = linearFromDirection(parsed.orientationValue)
		dx := (points.x2 - points.x1) * imageWidth
		dy := (points.y2 - points.y1) * imageHeight
		length = math.Sqrt(float64(dx*dx) + float64(dy*dy))
	} else {
		points, length = linearFromAngle((calcDegree(parsed.angle.value+parsed.angle.unit)/180)*math.Pi, imageWidth, imageHeight)
	}

	colorStops := resolveMathPositions(parsed.stops, mathFunctions, length, a.style)
	totalLength := length
	if repeating {
		points = linearRepeatingPoints(colorStops, length, points, a.style)
		if n := len(colorStops); n > 0 && colorStops[n-1].offset != nil {
			offset := colorStops[n-1].offset
			totalLength = toNumber(offset.value)
			if offset.unit == "%" {
				totalLength = (totalLength / 100) * length
			}
		}
	}
	stops := normalizeStops(a, totalLength, colorStops, repeating, method)

	gradientID := "satori_bi" + a.id
	var content strings.Builder
	for _, stop := range stops {
		content.WriteString(xmlString("stop", obj("offset", numStr(stop.offset*100)+"%", "stop-color", stop.color), ""))
	}
	return a.pattern("satori_pattern_"+a.id, xmlString("linearGradient", obj(
		"id", gradientID,
		"x1", points.x1,
		"y1", points.y1,
		"x2", points.x2,
		"y2", points.y2,
		"spreadMethod", ternary(repeating, "repeat", "pad"),
	), content.String())+xmlString("rect", obj(
		"x", 0.0,
		"y", 0.0,
		"width", imageWidth,
		"height", imageHeight,
		"fill", "url(#"+gradientID+")",
	), ""))
}

func linearFromDirection(dir string) (p linearPoints) {
	if strings.Contains(dir, "top") {
		p.y1 = 1
	} else if strings.Contains(dir, "bottom") {
		p.y2 = 1
	}
	if strings.Contains(dir, "left") {
		p.x1 = 1
	} else if strings.Contains(dir, "right") {
		p.x2 = 1
	}
	if p == (linearPoints{}) {
		p.y1 = 1
	}
	return p
}

// linearFromAngle calculates the start point and end point of a linear gradient.
func linearFromAngle(v, w, h float64) (linearPoints, float64) {
	r := math.Pow(h/w, 2)
	pi := float64(math.Pi)

	// make sure angle is 0 <= angle <= 360
	v = math.Mod(math.Mod(v, pi*2)+pi*2, pi*2)

	// The original leaves these undefined for an invalid angle.
	nan := math.NaN()
	p, length := linearPoints{nan, nan, nan, nan}, nan
	distance := func(a, b float64) float64 {
		dx, dy := w/2-a, h/2-b
		return 2 * math.Sqrt(float64(dx*dx)+float64(dy*dy))
	}
	flip := v >= pi
	if flip {
		v -= pi
	}
	tan := paintTan(v)
	switch {
	case v == 0:
		p, length = linearPoints{0, h, 0, 0}, h
	case v == pi/2:
		p, length = linearPoints{0, 0, w, 0}, w
	case v > 0 && v < pi/2:
		p.x1 = ((r*w)/2/tan - h/2) / (tan + r/tan)
		p.y1 = float64(tan*p.x1) + h
		p.x2 = math.Abs(w/2-p.x1) + w/2
		p.y2 = h/2 - math.Abs(p.y1-h/2)
		// y = -1 / tan * x = h / 2 +1 / tan * w/2
		// y = tan * x + h
		a := (w/2/tan - h/2) / (tan + 1/tan)
		length = distance(a, float64(tan*a)+h)
	case v > pi/2 && v < pi:
		p.x1 = (h/2 + (r*w)/2/tan) / (tan + r/tan)
		p.y1 = float64(tan * p.x1)
		p.x2 = math.Abs(w/2-p.x1) + w/2
		p.y2 = h/2 + math.Abs(p.y1-h/2)
		// y = -1 / tan * x + h / 2 + 1 / tan * w / 2
		// y = tan * x
		a := (w/2/tan + h/2) / (tan + 1/tan)
		length = distance(a, float64(tan*a))
	}
	if flip {
		p = linearPoints{p.x2, p.y2, p.x1, p.y1}
	}
	return linearPoints{p.x1 / w, p.y1 / h, p.x2 / w, p.y2 / h}, length
}

// linearRepeatingPoints are the ends of a cycle of a repeating gradient.
func linearRepeatingPoints(stops []colorStop, length float64, p linearPoints, style *Obj) linearPoints {
	if len(stops) == 0 {
		throw("Cannot read properties of undefined (reading 'offset')")
	}
	resolve := func(offset *lengthUnit, fallback float64) float64 {
		switch {
		case offset == nil:
			return fallback
		case offset.unit == "%":
			return toNumber(offset.value) / 100
		}
		return paintLength(offset.value+offset.unit, length, style) / length
	}
	p1 := resolve(stops[0].offset, 0)
	p2 := resolve(stops[len(stops)-1].offset, 1)
	dx, dy := p.x2-p.x1, p.y2-p.y1
	return linearPoints{
		x1: float64(dx*p1) + p.x1,
		y1: float64(dy*p1) + p.y1,
		x2: float64(dx*p2) + p.x1,
		y2: float64(dy*p2) + p.y1,
	}
}
