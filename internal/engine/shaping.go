// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/shaping.ts.

package engine

// shapeText shapes text into glyphs positioned in font units, with the features
// of a font-feature-settings value, e.g. `"liga" off, "smcp"`. direction is ""
// to guess it from the text. It throws if the font or the text is invalid.
func (l *fontLoader) shapeText(font *parsedFont, text, features, direction string) []shapedGlyph {
	if text == "" {
		return nil
	}
	glyphs := l.env.engine.shape(font, text, features, direction)
	if glyphs == nil {
		throw("Failed to shape text")
	}
	return glyphs
}
