// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/inheritable.ts.

package engine

import "strings"

// notInheritedExtensions are Satori's extensions that aren't inherited.
var notInheritedExtensions = map[string]bool{
	"--satori-warp":              true,
	"--satori-text-path":         true,
	"--satori-text-path-start":   true,
	"--satori-text-path-side":    true,
	"--satori-text-path-corners": true,
	"--satori-text-path-offset":  true,
}

var inheritedProperties = map[string]bool{
	"color":                   true,
	"font":                    true,
	"fontFamily":              true,
	"fontSize":                true,
	"fontStyle":               true,
	"fontWeight":              true,
	"fontFeatureSettings":     true,
	"fontSynthesis":           true,
	"fontSynthesisWeight":     true,
	"fontSynthesisStyle":      true,
	"fontKerning":             true,
	"fontVariantLigatures":    true,
	"fontVariantCaps":         true,
	"fontVariantNumeric":      true,
	"fontVariantEastAsian":    true,
	"fontVariantPosition":     true,
	"fontVariantAlternates":   true,
	"letterSpacing":           true,
	"wordSpacing":             true,
	"listStyleType":           true,
	"listStylePosition":       true,
	"listStyleImage":          true,
	"lineHeight":              true,
	"textAlign":               true,
	"textIndent":              true,
	"textFit":                 true,
	"textTransform":           true,
	"textShadowOffset":        true,
	"textShadowColor":         true,
	"textShadowRadius":        true,
	"WebkitTextStrokeWidth":   true,
	"WebkitTextStrokeColor":   true,
	"WebkitTextFillColor":     true,
	"paintOrder":              true,
	"textDecorationLine":      true,
	"textDecorationStyle":     true,
	"textDecorationColor":     true,
	"textDecorationSkipInk":   true,
	"textDecorationThickness": true,
	"textUnderlineOffset":     true,
	"whiteSpace":              true,
	"textWrap":                true,
	"transform":               true,
	"wordBreak":               true,
	"overflowWrap":            true,
	"tabSize":                 true,
	"visibility":              true,
	"direction":               true,

	// Special properties of Satori:
	"_viewportWidth":                            true,
	"_viewportHeight":                           true,
	"_chRatio":                                  true,
	"_inheritedClipPathId":                      true,
	"_inheritedMaskId":                          true,
	"_inheritedBackgroundClipTextPath":          true,
	"_inheritedBackgroundClipTextHasBackground": true,
	"_alwaysDrawn":                              true,
	"_cullMargin":                               true,
}

// isInherited tells whether a property, or the longhands of a shorthand, are
// inherited. Satori passes `transform` down for its own use, but it isn't
// inherited.
func isInherited(prop string) bool {
	if prop == "transform" {
		return false
	}
	if inheritedProperties[prop] {
		return true
	}
	for longhand := range longhandSets[prop] {
		if inheritedProperties[longhand] {
			return true
		}
	}
	return false
}

func inheritable(style *Obj) *Obj {
	inherited := &Obj{}
	if style == nil {
		return inherited
	}
	for _, e := range style.entries {
		// CSS custom properties (--*) always inherit, except the Satori extensions
		// that apply to an element as a whole, which would apply again to each
		// descendant.
		if inheritedProperties[e.key] || strings.HasPrefix(e.key, "--") && !notInheritedExtensions[e.key] {
			inherited.Set(e.key, e.val)
		}
	}
	return inherited
}
