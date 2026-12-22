// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/language.ts.

package engine

import (
	"slices"
	"strings"
	"unicode"
)

// This guesses the human language (writing system) of a text from the scripts of
// its characters.
//
// - https://en.wikipedia.org/wiki/Script_(Unicode)
// - https://unicode.org/reports/tr18/#General_Category_Property

type languageCode struct {
	code   string
	tables []*unicode.RangeTable
}

// languageCodes are the supported languages. The order matters. Usually, this is
// only for "special cases" like CJKV languages, as Latin characters are usually
// included in the base font, and can safely fall back to the Noto Sans font. A list
// of special cases can be found here (sort by popularity):
// - https://fonts.google.com/noto/fonts?sort=popularity&noto.query=sans
//
// We can't tell if a hanzi (kanji) is Chinese or Japanese from the characters.
// - https://unicode.org/faq/han_cjk.html
var languageCodes = []languageCode{
	{"ja-JP", []*unicode.RangeTable{languageScriptHira, languageScriptKana, languageScriptHan, {
		R16: []unicode.Range16{{0x3000, 0x3000, 1}, {0xff00, 0xffef, 1}},
	}}},
	{"ko-KR", []*unicode.RangeTable{languageScriptHangul}},
	{"zh-CN", []*unicode.RangeTable{languageScriptHan}},
	{"zh-TW", []*unicode.RangeTable{languageScriptHan}},
	{"zh-HK", []*unicode.RangeTable{languageScriptHan}},
	{"th-TH", []*unicode.RangeTable{languageScriptThai}},
	{"bn-IN", []*unicode.RangeTable{languageScriptBengali}},
	{"ar-AR", []*unicode.RangeTable{languageScriptArabic}},
	{"ta-IN", []*unicode.RangeTable{languageScriptTamil}},
	{"ml-IN", []*unicode.RangeTable{languageScriptMalayalam}},
	{"he-IL", []*unicode.RangeTable{languageScriptHebrew}},
	{"te-IN", []*unicode.RangeTable{languageScriptTelugu}},
	{"devanagari", []*unicode.RangeTable{languageScriptDevanagari}},
	{"kannada", []*unicode.RangeTable{languageScriptKannada}},
}

// locales are the codes of languageCodes, then the special ones.
var locales = func() []string {
	var codes []string
	for _, l := range languageCodes {
		codes = append(codes, l.code)
	}
	return append(codes, "emoji", "symbol", "math")
}()

func isValidLocale(x string) bool { return slices.Contains(locales, x) }

func languageHas(s string, tables ...*unicode.RangeTable) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.In(r, tables...) }) >= 0
}

// detectLanguageCode returns the languages a text may be in, starting with locale
// if it's one of them, or a special code, or "unknown".
func detectLanguageCode(segment, locale string) []string {
	// U+FE0E asks for a character that is text by default, like a heart, to be
	// drawn as text. Characters that are emojis by default stay emojis, which is
	// how browsers draw them when no font has them as text.
	isTextPresentation := strings.Contains(segment, "\ufe0e") && !languageHas(segment, languageEmojiPresentation)
	switch {
	case !isTextPresentation && containsEmoji(segment):
		return []string{"emoji"}
	case languageHas(segment, languageSymbol):
		return []string{"symbol"}
	case languageHas(segment, languageMath):
		return []string{"math"}
	}

	var languages []string
	for _, l := range languageCodes {
		if languageHas(segment, l.tables...) {
			languages = append(languages, l.code)
		}
	}
	if len(languages) == 0 {
		return []string{"unknown"}
	}
	if index := slices.Index(languages, locale); locale != "" && index >= 0 {
		languages = slices.Insert(slices.Delete(languages, index, index+1), 0, locale)
	}
	return languages
}

// normalizeLocale returns the supported locale that a language is a prefix of, e.g.
// "ja" of "ja-JP", or "".
func normalizeLocale(locale any) string {
	if !truthy(locale) {
		return ""
	}
	prefix := strings.ToLower(str(locale))
	for _, l := range locales {
		if strings.HasPrefix(strings.ToLower(l), prefix) {
			return l
		}
	}
	return ""
}
