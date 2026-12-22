// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/vendor/parse-css-dimension (MIT, (c) 2015 Jed Mao).

package engine

import (
	"strings"
	"unicode/utf8"
)

// cssDimensionTypes are the units by their type.
var cssDimensionTypes = map[string]string{
	"": "number", "%": "percentage",
	"deg": "angle", "grad": "angle", "rad": "angle", "turn": "angle",
	"Hz": "frequency", "kHz": "frequency",
	"dpi": "resolution", "dpcm": "resolution", "dppx": "resolution",
	"s": "time", "ms": "time",
	"em": "length", "ex": "length", "ch": "length", "rem": "length", "vh": "length", "vw": "length",
	"vmin": "length", "vmax": "length", "px": "length", "mm": "length", "cm": "length", "in": "length",
	"pt": "length", "pc": "length", "mozmm": "length",
}

// parseCSSDimension throws for invalid values. The unit is "" for numbers.
func parseCSSDimension(s string) (value float64, unit string) {
	// /\.\D?$/
	last, size := utf8.DecodeLastRuneInString(s)
	if strings.HasSuffix(s, ".") || last < 0x10000 && strings.HasSuffix(s[:len(s)-size], ".") && (last < '0' || last > '9') {
		throw("The dot should be followed by a number")
	}
	sign := func(i int) bool { return i < len(s) && (s[i] == '+' || s[i] == '-') }
	if sign(0) && sign(1) {
		throw("Only one leading +/- is allowed")
	}
	if strings.Count(s, ".") > 1 {
		throw("Only one dot is allowed")
	}
	number := func(s string) float64 {
		n := parseFloat(s)
		if n != n {
			throw("Invalid number: %s", s)
		}
		return n
	}
	if strings.HasSuffix(s, "%") {
		return number(s), "%"
	}
	unit = s[strings.LastIndexAny(s, "0123456789")+1:]
	if unit != "" && cssDimensionTypes[unit] == "" {
		throw("Invalid unit: %s", unit)
	}
	return number(s[:len(s)-len(unit)]), unit
}
