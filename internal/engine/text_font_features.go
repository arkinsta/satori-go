// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/font-features.ts.

package engine

import "strings"

// The OpenType features of `fontKerning` and the `fontVariant` longhands.
// https://www.w3.org/TR/css-fonts-4/#font-feature-resolution

var fontVariantLonghands = []string{
	"fontVariantLigatures", "fontVariantCaps", "fontVariantNumeric", "fontVariantEastAsian",
	"fontVariantPosition", "fontVariantAlternates", "fontVariantEmoji",
}

// fontVariantFeatures has the features of each keyword of the longhands.
var fontVariantFeatures = map[string]map[string]string{
	"fontVariantLigatures": {
		"none":                       `"liga" 0, "clig" 0, "dlig" 0, "hlig" 0, "calt" 0`,
		"common-ligatures":           `"liga" 1, "clig" 1`,
		"no-common-ligatures":        `"liga" 0, "clig" 0`,
		"discretionary-ligatures":    `"dlig" 1`,
		"no-discretionary-ligatures": `"dlig" 0`,
		"historical-ligatures":       `"hlig" 1`,
		"no-historical-ligatures":    `"hlig" 0`,
		"contextual":                 `"calt" 1`,
		"no-contextual":              `"calt" 0`,
	},
	"fontVariantCaps": {
		"small-caps":      `"smcp"`,
		"all-small-caps":  `"c2sc", "smcp"`,
		"petite-caps":     `"pcap"`,
		"all-petite-caps": `"c2pc", "pcap"`,
		"unicase":         `"unic"`,
		"titling-caps":    `"titl"`,
	},
	"fontVariantNumeric": {
		"lining-nums":        `"lnum"`,
		"oldstyle-nums":      `"onum"`,
		"proportional-nums":  `"pnum"`,
		"tabular-nums":       `"tnum"`,
		"diagonal-fractions": `"frac"`,
		"stacked-fractions":  `"afrc"`,
		"ordinal":            `"ordn"`,
		"slashed-zero":       `"zero"`,
	},
	"fontVariantEastAsian": {
		"jis78":              `"jp78"`,
		"jis83":              `"jp83"`,
		"jis90":              `"jp90"`,
		"jis04":              `"jp04"`,
		"simplified":         `"smpl"`,
		"traditional":        `"trad"`,
		"full-width":         `"fwid"`,
		"proportional-width": `"pwid"`,
		"ruby":               `"ruby"`,
	},
	"fontVariantPosition": {
		"sub":   `"subs"`,
		"super": `"sups"`,
	},
	"fontVariantAlternates": {
		"historical-forms": `"hist"`,
	},
	// Valid, but without features, since the presentation of emoji isn't chosen.
	"fontVariantEmoji": {
		"text":    "",
		"emoji":   "",
		"unicode": "",
	},
}

// isFontVariantProperty tells whether a property is `fontKerning` or a
// `fontVariant` longhand.
func isFontVariantProperty(name string) bool {
	return name == "fontKerning" || fontVariantFeatures[name] != nil
}

func fontVariantKeywords(value any) []string {
	return splitJSSpaces(strings.ToLower(jsTrim(str(value))))
}

// parseFontVariant validates a `fontVariant` longhand, or `fontKerning`, and
// returns its keywords, lowercased.
func parseFontVariant(name string, value any) string {
	keywords := fontVariantKeywords(value)
	valid := true
	if name == "fontKerning" {
		valid = len(keywords) == 1 && (keywords[0] == "auto" || keywords[0] == "normal" || keywords[0] == "none")
	} else {
		for _, keyword := range keywords {
			// `normal` and `none` can't be combined with others, except that `none` is
			// also in the features of the ligatures.
			if keyword == "normal" && len(keywords) == 1 {
				continue
			}
			if _, ok := fontVariantFeatures[name][keyword]; !ok {
				valid = false
				break
			}
		}
	}
	if !valid {
		throw("Invalid `%s` value.", name)
	}
	return strings.Join(keywords, " ")
}

// expandFontVariant splits the `fontVariant` shorthand into its longhands,
// which it resets.
func expandFontVariant(value any) *Obj {
	keywords := fontVariantKeywords(value)
	longhands := map[string][]string{}
	if len(keywords) == 1 && (keywords[0] == "none" || keywords[0] == "normal") {
		if keywords[0] == "none" {
			longhands["fontVariantLigatures"] = []string{"none"}
		}
	} else {
		for _, keyword := range keywords {
			found := false
			for _, name := range fontVariantLonghands {
				if _, ok := fontVariantFeatures[name][keyword]; ok {
					longhands[name] = append(longhands[name], keyword)
					found = true
					break
				}
			}
			if !found {
				throw("Invalid `fontVariant` value.")
			}
		}
	}
	result := &Obj{}
	for _, name := range fontVariantLonghands {
		if len(longhands[name]) > 0 {
			result.Set(name, strings.Join(longhands[name], " "))
		} else {
			result.Set(name, "normal")
		}
	}
	return result
}

// getFontFeatureSettings returns the features of `fontKerning` and the
// `fontVariant` longhands, followed by `fontFeatureSettings`, which takes
// precedence, as a `fontFeatureSettings` value, or "" without any.
func getFontFeatureSettings(style *Obj) string {
	var features []string
	if style.Str("fontKerning") == "none" {
		features = append(features, `"kern" 0`)
	}
	for _, name := range fontVariantLonghands {
		value := style.Str(name)
		if value == "" {
			continue
		}
		for _, keyword := range strings.Split(value, " ") {
			if feature := fontVariantFeatures[name][keyword]; feature != "" {
				features = append(features, feature)
			}
		}
	}
	// Like in browsers, optional ligatures aren't used with letter spacing, unless
	// `fontFeatureSettings` turns them on.
	// https://www.w3.org/TR/css-text-3/#letter-spacing-property
	if spacing, ok := style.Num("letterSpacing"); ok && spacing != 0 {
		features = append(features, `"liga" 0, "clig" 0`)
	}
	if settings := style.Str("fontFeatureSettings"); settings != "" && settings != "normal" {
		features = append(features, settings)
	}
	return strings.Join(features, ", ")
}
