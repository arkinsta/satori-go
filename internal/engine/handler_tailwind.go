// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/tailwind.ts, and getTwStyles of
// src/satori.ts.

package engine

import (
	"math"
	"regexp"
)

var twShadowColor = regexp.MustCompile(`rgba?\([^)]+\)`)

// getTw returns a function from Tailwind classes to a style. width and height
// are nil when they aren't set. unknown is called for classes that aren't
// supported.
func getTw(width, height *float64, config *Obj, unknown func(class string)) func(classes string, style *Obj) *Obj {
	dimension := func(size *float64) float64 {
		if size == nil {
			return math.NaN()
		}
		return *size
	}
	var tw *tailwind
	return func(classes string, style *Obj) *Obj {
		if tw == nil {
			tw = newTailwind(config, dimension(width), dimension(height), unknown)
		}
		twStyles := tw.style(classes).Clone()
		if lineHeight, ok := twStyles.Num("lineHeight"); ok {
			fontSize := twStyles.Get("fontSize")
			if size := toNumber(fontSize); truthy(size) {
				fontSize = size
			} else if fontSize = style.Get("fontSize"); !truthy(fontSize) {
				fontSize = 16.0
			}
			twStyles.Set("lineHeight", lineHeight/toNumber(fontSize))
		}
		shadowColor, boxShadow := twStyles.Get("shadowColor"), twStyles.Str("boxShadow")
		if truthy(shadowColor) && boxShadow != "" {
			if m := twShadowColor.FindStringIndex(boxShadow); m != nil {
				twStyles.Set("boxShadow", boxShadow[:m[0]]+str(shadowColor)+boxShadow[m[1]:])
			}
		}
		return twStyles
	}
}
