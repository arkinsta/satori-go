// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/measurer.ts.

package engine

import (
	"strings"
	"unicode/utf8"
)

// textMeasurer is what genMeasurer() returns. Graphemes in images are drawn as
// images, so they're as wide as the font size.
type textMeasurer struct {
	engine *fontEngine
	images map[string]string
	style  measureStyle
	cache  map[string]float64
	// texts caches the widths of texts with images.
	texts map[string]float64
}

func newTextMeasurer(engine *fontEngine, images map[string]string, style measureStyle) *textMeasurer {
	return &textMeasurer{engine: engine, images: images, style: style, cache: map[string]float64{}}
}

func (m *textMeasurer) isImage(s string) bool { return m.images[s] != "" }

func (m *textMeasurer) measureGrapheme(text string) float64 {
	width, ok := m.cache[text]
	if !ok {
		width = m.engine.measure(text, m.style)
		m.cache[text] = width
	}
	return width
}

func (m *textMeasurer) measureGraphemeArray(graphemes []string) float64 {
	width := 0.0
	var run strings.Builder
	flush := func() {
		if run.Len() > 0 {
			width += m.measureGrapheme(run.String())
			run.Reset()
		}
	}
	for _, grapheme := range graphemes {
		if m.isImage(grapheme) {
			flush()
			width += m.style.fontSize
		} else {
			run.WriteString(grapheme)
		}
	}
	flush()
	return width
}

func (m *textMeasurer) measureText(text string) float64 {
	if text == "" {
		return 0
	}
	if len(m.images) == 0 {
		// The graphemes are measured together.
		return m.measureGrapheme(text)
	}
	width, ok := m.texts[text]
	if !ok {
		width = m.measureGraphemeArray(segmentGraphemes(text))
		if m.texts == nil {
			m.texts = map[string]float64{}
		}
		m.texts[text] = width
	}
	return width
}

// textMeasureStyle returns the style that a text is measured with.
func textMeasureStyle(style *Obj, fontSize float64) measureStyle {
	return measureStyle{
		fontSize:            fontSize,
		letterSpacing:       style.NumOr("letterSpacing", 0),
		wordSpacing:         style.NumOr("wordSpacing", 0),
		fontFeatureSettings: getFontFeatureSettings(style),
	}
}

// textTrimEnd is s.trimEnd().
func textTrimEnd(s string) string { return strings.TrimRight(s, jsSpaces) }

// textIsLong returns whether s.length > 1, in UTF-16 code units.
func textIsLong(s string) bool {
	switch len(s) {
	case 0, 1:
		return false
	case 2, 3:
		_, size := utf8.DecodeRuneInString(s)
		return size < len(s)
	}
	return true
}
