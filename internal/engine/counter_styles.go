// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/counter-styles.ts.

package engine

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// The predefined counter styles of CSS Counter Styles, used by list markers.
// https://www.w3.org/TR/css-counter-styles-3/#predefined-counters

type counterSystem int

const (
	counterCyclic counterSystem = iota
	counterNumeric
	counterAlphabetic
	counterAdditive
)

type counterSymbol struct {
	weight float64
	symbol string
}

type counterStyle struct {
	system   counterSystem
	symbols  []string
	additive []counterSymbol
	// low and high are the range of additive styles.
	low, high float64
	suffix    string
	// pad is the minimum length, padded with the first symbol.
	pad int
}

func counterChars(value string) []string { return strings.Split(value, "") }

// counterPairs parses additive symbols from a list of `weight symbol` pairs.
func counterPairs(pairs string) []counterSymbol {
	tokens := strings.Fields(pairs)
	symbols := make([]counterSymbol, 0, len(tokens)/2)
	for i := 0; i+1 < len(tokens); i += 2 {
		symbols = append(symbols, counterSymbol{toNumber(tokens[i]), tokens[i+1]})
	}
	return symbols
}

var counterStyles = map[string]*counterStyle{
	"disc":                 {system: counterCyclic, symbols: []string{"•"}, suffix: " "},
	"circle":               {system: counterCyclic, symbols: []string{"◦"}, suffix: " "},
	"square":               {system: counterCyclic, symbols: []string{"▪"}, suffix: " "},
	"disclosure-open":      {system: counterCyclic, symbols: []string{"▾"}, suffix: " "},
	"disclosure-closed":    {system: counterCyclic, symbols: []string{"▸"}, suffix: " "},
	"decimal":              {system: counterNumeric, symbols: counterChars("0123456789"), suffix: ". "},
	"decimal-leading-zero": {system: counterNumeric, symbols: counterChars("0123456789"), suffix: ". ", pad: 2},
	"arabic-indic":         {system: counterNumeric, symbols: counterChars("٠١٢٣٤٥٦٧٨٩"), suffix: ". "},
	"bengali":              {system: counterNumeric, symbols: counterChars("০১২৩৪৫৬৭৮৯"), suffix: ". "},
	"cambodian":            {system: counterNumeric, symbols: counterChars("០១២៣៤៥៦៧៨៩"), suffix: ". "},
	"khmer":                {system: counterNumeric, symbols: counterChars("០១២៣៤៥៦៧៨៩"), suffix: ". "},
	"cjk-decimal":          {system: counterNumeric, symbols: counterChars("〇一二三四五六七八九"), suffix: "、"},
	"devanagari":           {system: counterNumeric, symbols: counterChars("०१२३४५६७८९"), suffix: ". "},
	"gujarati":             {system: counterNumeric, symbols: counterChars("૦૧૨૩૪૫૬૭૮૯"), suffix: ". "},
	"gurmukhi":             {system: counterNumeric, symbols: counterChars("੦੧੨੩੪੫੬੭੮੯"), suffix: ". "},
	"kannada":              {system: counterNumeric, symbols: counterChars("೦೧೨೩೪೫೬೭೮೯"), suffix: ". "},
	"lao":                  {system: counterNumeric, symbols: counterChars("໐໑໒໓໔໕໖໗໘໙"), suffix: ". "},
	"malayalam":            {system: counterNumeric, symbols: counterChars("൦൧൨൩൪൫൬൭൮൯"), suffix: ". "},
	"mongolian":            {system: counterNumeric, symbols: counterChars("᠐᠑᠒᠓᠔᠕᠖᠗᠘᠙"), suffix: ". "},
	"myanmar":              {system: counterNumeric, symbols: counterChars("၀၁၂၃၄၅၆၇၈၉"), suffix: ". "},
	"oriya":                {system: counterNumeric, symbols: counterChars("୦୧୨୩୪୫୬୭୮୯"), suffix: ". "},
	"persian":              {system: counterNumeric, symbols: counterChars("۰۱۲۳۴۵۶۷۸۹"), suffix: ". "},
	"tamil":                {system: counterNumeric, symbols: counterChars("௦௧௨௩௪௫௬௭௮௯"), suffix: ". "},
	"telugu":               {system: counterNumeric, symbols: counterChars("౦౧౨౩౪౫౬౭౮౯"), suffix: ". "},
	"thai":                 {system: counterNumeric, symbols: counterChars("๐๑๒๓๔๕๖๗๘๙"), suffix: ". "},
	"tibetan":              {system: counterNumeric, symbols: counterChars("༠༡༢༣༤༥༦༧༨༩"), suffix: ". "},
	"lower-alpha":          {system: counterAlphabetic, symbols: counterChars("abcdefghijklmnopqrstuvwxyz"), suffix: ". "},
	"lower-latin":          {system: counterAlphabetic, symbols: counterChars("abcdefghijklmnopqrstuvwxyz"), suffix: ". "},
	"upper-alpha":          {system: counterAlphabetic, symbols: counterChars("ABCDEFGHIJKLMNOPQRSTUVWXYZ"), suffix: ". "},
	"upper-latin":          {system: counterAlphabetic, symbols: counterChars("ABCDEFGHIJKLMNOPQRSTUVWXYZ"), suffix: ". "},
	"lower-greek":          {system: counterAlphabetic, symbols: counterChars("αβγδεζηθικλμνξοπρστυφχψω"), suffix: ". "},
	"hiragana":             {system: counterAlphabetic, symbols: counterChars("あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわゐゑをん"), suffix: "、"},
	"hiragana-iroha":       {system: counterAlphabetic, symbols: counterChars("いろはにほへとちりぬるをわかよたれそつねならむうゐのおくやまけふこえてあさきゆめみしゑひもせす"), suffix: "、"},
	"katakana":             {system: counterAlphabetic, symbols: counterChars("アイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワヰヱヲン"), suffix: "、"},
	"katakana-iroha":       {system: counterAlphabetic, symbols: counterChars("イロハニホヘトチリヌルヲワカヨタレソツネナラムウヰノオクヤマケフコエテアサキユメミシヱヒモセス"), suffix: "、"},
	"cjk-earthly-branch":   {system: counterAlphabetic, symbols: counterChars("子丑寅卯辰巳午未申酉戌亥"), suffix: "、"},
	"cjk-heavenly-stem":    {system: counterAlphabetic, symbols: counterChars("甲乙丙丁戊己庚辛壬癸"), suffix: "、"},
	"lower-roman":          {system: counterAdditive, additive: counterPairs("1000 m 900 cm 500 d 400 cd 100 c 90 xc 50 l 40 xl 10 x 9 ix 5 v 4 iv 1 i"), low: 1, high: 3999, suffix: ". "},
	"upper-roman":          {system: counterAdditive, additive: counterPairs("1000 M 900 CM 500 D 400 CD 100 C 90 XC 50 L 40 XL 10 X 9 IX 5 V 4 IV 1 I"), low: 1, high: 3999, suffix: ". "},
	"armenian":             {system: counterAdditive, additive: counterPairs("9000 Ք 8000 Փ 7000 Ւ 6000 Ց 5000 Ր 4000 Տ 3000 Վ 2000 Ս 1000 Ռ 900 Ջ 800 Պ 700 Չ 600 Ո 500 Շ 400 Ն 300 Յ 200 Մ 100 Ճ 90 Ղ 80 Ձ 70 Հ 60 Կ 50 Ծ 40 Խ 30 Լ 20 Ի 10 Ժ 9 Թ 8 Ը 7 Է 6 Զ 5 Ե 4 Դ 3 Գ 2 Բ 1 Ա"), low: 1, high: 9999, suffix: ". "},
	"upper-armenian":       {system: counterAdditive, additive: counterPairs("9000 Ք 8000 Փ 7000 Ւ 6000 Ց 5000 Ր 4000 Տ 3000 Վ 2000 Ս 1000 Ռ 900 Ջ 800 Պ 700 Չ 600 Ո 500 Շ 400 Ն 300 Յ 200 Մ 100 Ճ 90 Ղ 80 Ձ 70 Հ 60 Կ 50 Ծ 40 Խ 30 Լ 20 Ի 10 Ժ 9 Թ 8 Ը 7 Է 6 Զ 5 Ե 4 Դ 3 Գ 2 Բ 1 Ա"), low: 1, high: 9999, suffix: ". "},
	"lower-armenian":       {system: counterAdditive, additive: counterPairs("9000 ք 8000 փ 7000 ւ 6000 ց 5000 ր 4000 տ 3000 վ 2000 ս 1000 ռ 900 ջ 800 պ 700 չ 600 ո 500 շ 400 ն 300 յ 200 մ 100 ճ 90 ղ 80 ձ 70 հ 60 կ 50 ծ 40 խ 30 լ 20 ի 10 ժ 9 թ 8 ը 7 է 6 զ 5 ե 4 դ 3 գ 2 բ 1 ա"), low: 1, high: 9999, suffix: ". "},
	"georgian":             {system: counterAdditive, additive: counterPairs("10000 ჵ 9000 ჰ 8000 ჯ 7000 ჴ 6000 ხ 5000 ჭ 4000 წ 3000 ძ 2000 ც 1000 ჩ 900 შ 800 ყ 700 ღ 600 ქ 500 ფ 400 ჳ 300 ტ 200 ს 100 რ 90 ჟ 80 პ 70 ო 60 ჲ 50 ნ 40 მ 30 ლ 20 კ 10 ი 9 თ 8 ჱ 7 ზ 6 ვ 5 ე 4 დ 3 გ 2 ბ 1 ა"), low: 1, high: 19999, suffix: ". "},
	"hebrew":               {system: counterAdditive, additive: counterPairs("10000 י׳ 9000 ט׳ 8000 ח׳ 7000 ז׳ 6000 ו׳ 5000 ה׳ 4000 ד׳ 3000 ג׳ 2000 ב׳ 1000 א׳ 400 ת 300 ש 200 ר 100 ק 90 צ 80 פ 70 ע 60 ס 50 נ 40 מ 30 ל 20 כ 19 יט 18 יח 17 יז 16 טז 15 טו 10 י 9 ט 8 ח 7 ז 6 ו 5 ה 4 ד 3 ג 2 ב 1 א"), low: 1, high: 10999, suffix: ". "},
}

// symbolMarkers are drawn as shapes, like in browsers.
var symbolMarkers = treeSet("disc", "circle", "square", "disclosure-open", "disclosure-closed")

func representCounter(value float64, style *counterStyle) (string, bool) {
	n := float64(len(style.symbols))
	switch style.system {
	case counterCyclic:
		i := math.Mod(math.Mod(value-1, n)+n, n)
		return style.symbols[int(i)], true
	case counterNumeric:
		rest := math.Abs(value)
		if rest == 0 {
			return style.symbols[0], true
		}
		return counterDigits(func() (int, bool) {
			if rest <= 0 {
				return 0, false
			}
			digit := int(math.Mod(rest, n))
			rest = math.Floor(rest / n)
			return digit, true
		}, style.symbols), true
	case counterAlphabetic:
		if value < 1 {
			return "", false
		}
		rest := value
		return counterDigits(func() (int, bool) {
			if rest <= 0 {
				return 0, false
			}
			rest--
			digit := int(math.Mod(rest, n))
			rest = math.Floor(rest / n)
			return digit, true
		}, style.symbols), true
	}
	if value < style.low || value > style.high {
		return "", false
	}
	var b strings.Builder
	for _, s := range style.additive {
		for value >= s.weight {
			b.WriteString(s.symbol)
			value -= s.weight
		}
	}
	return b.String(), value == 0
}

// counterDigits joins digits that next returns from the last one.
func counterDigits(next func() (int, bool), symbols []string) string {
	var digits []string
	for digit, ok := next(); ok; digit, ok = next() {
		digits = append(digits, symbols[digit])
	}
	slices.Reverse(digits)
	return strings.Join(digits, "")
}

// getMarkerText returns the text of a list marker: the counter value in a counter
// style with its suffix, or a string. Unknown counter styles are `decimal`.
func getMarkerText(value float64, listStyleType string) string {
	if n := len(listStyleType); n >= 2 && (listStyleType[0] == '"' || listStyleType[0] == '\'') && listStyleType[n-1] == listStyleType[0] {
		return listStyleType[1 : n-1]
	}
	style := counterStyles[strings.ToLower(listStyleType)]
	if style == nil {
		style = counterStyles["decimal"]
	}
	return formatCounter(value, listStyleType) + style.suffix
}

// formatCounter returns a counter value in a counter style, without the suffix of
// markers, e.g. for `counter()`. Unknown counter styles are `decimal`, and `none`
// is empty.
func formatCounter(value float64, counterStyle string) string {
	name := strings.ToLower(counterStyle)
	if name == "none" {
		return ""
	}
	if !isFinite(value) {
		return numStr(value)
	}
	decimal := counterStyles["decimal"]
	style := counterStyles[name]
	if style == nil {
		style = decimal
	}
	text, ok := representCounter(value, style)
	if !ok {
		// Values out of the range of a counter style fall back to `decimal`.
		style = decimal
		text, _ = representCounter(value, decimal)
	}
	if style.system == counterNumeric {
		if length := utf8.RuneCountInString(text); length < style.pad {
			text = strings.Repeat(style.symbols[0], style.pad-length) + text
		}
		if value < 0 {
			text = "-" + text
		}
	}
	return text
}
