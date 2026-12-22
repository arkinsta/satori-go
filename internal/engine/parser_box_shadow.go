// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/parser/box-shadow.ts.

package engine

import "regexp"

// boxShadowValue fields are nil, float64 or string. color is "" when undefined.
type boxShadowValue struct {
	inset                                      bool
	offsetX, offsetY, blurRadius, spreadRadius any
	color                                      string
}

var (
	boxShadowLength = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?([a-zA-Z]+|%)?$`)
	boxShadowPixels = regexp.MustCompile(valuesFold("px") + `$|^[+-]?[\d.]+$`)
)

func boxShadowIsLength(token string) bool {
	if m := boxShadowLength.FindStringSubmatch(token); m != nil && (m[1] != "" || parseFloat(token) == 0) {
		return true
	}
	return mathFunction.MatchString(token)
}

// boxShadowToLength returns lengths in px as numbers. Others are resolved later.
func boxShadowToLength(token string) any {
	if boxShadowPixels.MatchString(token) {
		return parseFloat(token)
	}
	return token
}

// parseBoxShadow parses `box-shadow`. Like in browsers, the color and `inset`
// can be before or after the lengths, e.g. `rgba(0, 0, 0, 0.1) 0 1px 2px` as
// browsers serialize it.
func parseBoxShadow(value string) []*boxShadowValue {
	if valuesEqualFold(jsTrim(value), "none") {
		return nil
	}
	parts := splitEffects(value, nil)
	shadows := make([]*boxShadowValue, len(parts))
	for i, part := range parts {
		shadow := &boxShadowValue{}
		var lengths []any
		for _, token := range gradientSplit(part, true) {
			switch {
			case token == "":
			case valuesEqualFold(token, "inset"):
				shadow.inset = true
			case boxShadowIsLength(token):
				lengths = append(lengths, boxShadowToLength(token))
			default:
				shadow.color = token
			}
		}
		// The blur radius is 0 by default.
		shadow.blurRadius = 0.0
		for j, field := range [...]*any{&shadow.offsetX, &shadow.offsetY, &shadow.blurRadius, &shadow.spreadRadius} {
			if j < len(lengths) {
				*field = lengths[j]
			}
		}
		shadows[i] = shadow
	}
	return shadows
}
