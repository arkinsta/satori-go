// SPDX-License-Identifier: MPL-2.0
// Derived from the npm packages parse-css-color 0.2.1 (MIT, (c) Noel Delgado) and
// hex-rgb 4.3.0 (MIT, (c) Sindre Sorhus).

package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type parsedColor struct {
	typ    string // rgb or hsl
	values [3]float64
	alpha  float64
}

const (
	cssColorHue     = `(-?\d*(?:\.\d+)?(?:deg|rad|turn)?)`
	cssColorNumber  = `(-?\d*(?:\.\d+)?)`
	cssColorPercent = `(-?\d*(?:\.\d+)?%)`
	cssColorEither  = `(-?\d*(?:\.\d+)?%?)`
)

func cssColorPattern(name, first, others string, commas bool) *regexp.Regexp {
	const s = valuesSpace + `*`
	pattern := `^` + name + `a?\(` + s + first
	if commas {
		pattern += s + `,` + s + others + s + `,` + s + others + s + `(?:,` + s + cssColorEither + s + `)?\)$`
	} else {
		pattern += s + valuesSpace + `+` + others + valuesSpace + `+` + others + s + `(?:` + s + `/` + s + cssColorEither + s + `)?\)$`
	}
	return regexp.MustCompile(pattern)
}

var (
	cssColorHSL = []*regexp.Regexp{
		cssColorPattern("hsl", cssColorHue, cssColorPercent, false),
		cssColorPattern("hsl", cssColorHue, cssColorPercent, true),
	}
	cssColorRGB = []*regexp.Regexp{
		cssColorPattern("rgb", cssColorNumber, cssColorNumber, false),
		cssColorPattern("rgb", cssColorPercent, cssColorPercent, false),
		cssColorPattern("rgb", cssColorNumber, cssColorNumber, true),
		cssColorPattern("rgb", cssColorPercent, cssColorPercent, true),
	}
)

func cssColorClamp(num, low, high float64) float64 { return min(max(low, num), high) }

func cssColorAlpha(a string) float64 {
	n := parseFloat(a)
	if strings.HasSuffix(a, "%") {
		n /= 100
	}
	return cssColorClamp(n, 0, 1)
}

// cssColorMatch returns the three channels and the alpha of the first pattern
// that matches.
func cssColorMatch(value string, patterns []*regexp.Regexp) (channels [3]string, alpha float64, ok bool) {
	for _, pattern := range patterns {
		m := pattern.FindStringSubmatchIndex(value)
		if m == nil {
			continue
		}
		for i := range channels {
			channels[i] = value[m[2*i+2]:m[2*i+3]]
		}
		alpha = 1
		if m[8] >= 0 {
			alpha = cssColorAlpha(value[m[8]:m[9]])
		}
		return channels, alpha, true
	}
	return
}

func cssColorHex(hex string) *parsedColor {
	switch len(hex) {
	case 3, 4, 6, 8:
	default:
		return nil
	}
	for i := 0; i < len(hex); i++ {
		if c := hex[i] | 0x20; !(c >= 'a' && c <= 'f' || hex[i] >= '0' && hex[i] <= '9') {
			return nil
		}
	}
	if len(hex) <= 4 {
		long := make([]byte, 0, 8)
		for i := 0; i < len(hex); i++ {
			long = append(long, hex[i], hex[i])
		}
		hex = string(long)
	}
	n, _ := strconv.ParseUint(hex, 16, 64)
	alpha := 1.0
	if len(hex) == 8 {
		alpha = float64(n&255) / 255
		n >>= 8
	}
	return &parsedColor{"rgb", [3]float64{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)}, alpha}
}

// cssColorParse returns nil if the value isn't a color. The names of
// properties of JavaScript's Object.prototype aren't colors, for which the
// original throws a TypeError.
func cssColorParse(value string) *parsedColor {
	if value == "" {
		return nil
	}
	switch value[0] {
	case '#':
		return cssColorHex(value[1:])
	case 'h':
		if v, alpha, ok := cssColorMatch(value, cssColorHSL); ok {
			hue := parseFloat(v[0])
			if strings.HasSuffix(v[0], "turn") {
				hue *= 360
			} else if strings.HasSuffix(v[0], "rad") {
				hue = jsRound(hue * 180 / math.Pi)
			}
			percentage := func(s string) float64 { return cssColorClamp(parseFloat(s), 0, 100) }
			return &parsedColor{"hsl", [3]float64{hue, percentage(v[1]), percentage(v[2])}, alpha}
		}
	case 'r':
		if v, alpha, ok := cssColorMatch(value, cssColorRGB); ok {
			color := &parsedColor{typ: "rgb", alpha: alpha}
			for i, s := range v {
				n := parseFloat(s)
				if strings.HasSuffix(s, "%") {
					n = n * 255 / 100
				}
				color.values[i] = cssColorClamp(jsRound(n), 0, 255)
			}
			return color
		}
	}
	if len(value) > 24 {
		return nil // Longer than all names.
	}
	lower := valuesLower(value)
	if lower == "transparent" {
		return &parsedColor{typ: "rgb"}
	}
	if rgb, ok := colorNames[lower]; ok {
		return &parsedColor{"rgb", rgb, 1}
	}
	return nil
}
