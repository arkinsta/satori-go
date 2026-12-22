// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/bidi.ts.

package engine

import (
	"math"
	"unicode"
)

// A simplified Unicode Bidirectional Algorithm. It resolves the levels of the
// pieces of text that lines are made of, e.g. words and spaces, instead of
// characters, and doesn't support explicit embeddings, isolates or bracket
// pairs. The classes are L, R, EN, AN and N, for left-to-right, right-to-left,
// European or Arabic numbers, and neutral.
// https://www.unicode.org/reports/tr9/

// bidiIsRTL is whether a character is in the blocks of right-to-left scripts,
// e.g. Hebrew, Arabic, Syriac, Thaana, N'Ko and Adlam.
func bidiIsRTL(r rune) bool {
	if r < 0x590 {
		return false
	}
	return r <= 0x8ff ||
		r >= 0xfb1d && r <= 0xfdff ||
		r >= 0xfe70 && r <= 0xfeff ||
		r >= 0x10800 && r <= 0x10fff ||
		r >= 0x1e800 && r <= 0x1efff
}

// bidiNewLetters and bidiNewNumbers are what Unicode 16, which V8 has, adds to
// \p{L} and \p{Nd} of Unicode 15.
var bidiNewLetters = &unicode.RangeTable{
	R16: []unicode.Range16{{0x1c89, 0x1c8a, 1}, {0xa7cb, 0xa7cd, 1}, {0xa7da, 0xa7dc, 1}},
	R32: []unicode.Range32{
		{0x105c0, 0x105f3, 1}, {0x10d4a, 0x10d65, 1}, {0x10d6f, 0x10d85, 1}, {0x10ec2, 0x10ec4, 1},
		{0x11380, 0x11389, 1}, {0x1138b, 0x1138b, 1}, {0x1138e, 0x1138e, 1}, {0x11390, 0x113b5, 1},
		{0x113b7, 0x113b7, 1}, {0x113d1, 0x113d1, 1}, {0x113d3, 0x113d3, 1}, {0x11bc0, 0x11be0, 1},
		{0x13460, 0x143fa, 1}, {0x16100, 0x1611d, 1}, {0x16d40, 0x16d6c, 1}, {0x18cff, 0x18cff, 1},
		{0x1e5d0, 0x1e5ed, 1}, {0x1e5f0, 0x1e5f0, 1}, {0x2ebf0, 0x2ee5d, 1},
	},
}

var bidiNewNumbers = &unicode.RangeTable{
	R32: []unicode.Range32{
		{0x10d40, 0x10d49, 1}, {0x116d0, 0x116e3, 1}, {0x11bf0, 0x11bf9, 1}, {0x16130, 0x16139, 1},
		{0x16d70, 0x16d79, 1}, {0x1ccf0, 0x1ccf9, 1}, {0x1e5f1, 0x1e5fa, 1},
	},
}

// hasRTL is whether the text has characters of right-to-left scripts, so it's
// reordered even in left-to-right text.
func hasRTL(text string) bool {
	for _, r := range text {
		if r == '\u200f' || r == '\u061c' || bidiIsRTL(r) {
			return true
		}
	}
	return false
}

// getBidiClass returns the class of the first strong character, or of the
// numbers in the text.
func getBidiClass(text string) string {
	number := "N"
	for _, r := range text {
		switch {
		// The left-to-right, right-to-left and Arabic letter marks.
		case r == '\u200e':
			return "L"
		case r == '\u200f' || r == '\u061c':
			return "R"
		case unicode.IsLetter(r) || unicode.Is(bidiNewLetters, r):
			if bidiIsRTL(r) {
				return "R"
			}
			return "L"
		case number != "N":
		case r >= 0x660 && r <= 0x669 || r == 0x66b || r == 0x66c || r == 0x8e2:
			number = "AN"
		case unicode.Is(unicode.Nd, r) || unicode.Is(bidiNewNumbers, r):
			number = "EN"
		}
	}
	return number
}

// splitByDirection splits a piece of text with right-to-left characters where
// the class of its graphemes changes, e.g. between Latin and Arabic letters or
// numbers, so each part has one direction. Neutral graphemes stay with the part
// before them.
func splitByDirection(text string) []string {
	if !hasRTL(text) {
		return []string{text}
	}
	var parts []string
	var part []byte
	partClass := "N"
	for _, grapheme := range segmentGraphemes(text) {
		class := getBidiClass(grapheme)
		if class != "N" {
			if partClass != "N" && class != partClass {
				parts = append(parts, string(part))
				part = part[:0]
			}
			partClass = class
		}
		part = append(part, grapheme...)
	}
	if len(part) > 0 {
		parts = append(parts, string(part))
	}
	return parts
}

// resolveLevels returns the embedding levels of pieces of a paragraph with a
// base level of 0 for left-to-right text, or 1 for right-to-left text.
// Right-to-left pieces are at an odd level, and left-to-right ones and numbers
// at an even one, which is higher than the base level for numbers.
func resolveLevels(classes []string, baseLevel int) []int {
	base := "L"
	if baseLevel == 1 {
		base = "R"
	}
	types := append([]string(nil), classes...)

	// W7: European numbers after left-to-right text are left-to-right.
	lastStrong := base
	for i, t := range types {
		if t == "L" || t == "R" {
			lastStrong = t
		} else if t == "EN" && lastStrong == "L" {
			types[i] = "L"
		}
	}

	// N1 and N2: neutrals between pieces of the same direction have it, and
	// numbers count as right-to-left. Other neutrals have the base direction.
	direction := func(t string) string {
		if t == "L" {
			return "L"
		}
		return "R"
	}
	for i := 0; i < len(types); {
		if types[i] != "N" {
			i++
			continue
		}
		end := i
		for end < len(types) && types[end] == "N" {
			end++
		}
		before, after := base, base
		if i > 0 {
			before = direction(types[i-1])
		}
		if end < len(types) {
			after = direction(types[end])
		}
		if before != after {
			before = base
		}
		for ; i < end; i++ {
			types[i] = before
		}
	}

	// I1 and I2.
	levels := make([]int, len(types))
	for i, t := range types {
		switch {
		case t == "R":
			levels[i] = 1
		case baseLevel == 1 || t != "L":
			levels[i] = 2
		}
	}
	return levels
}

type bidiPiece struct{ x, width float64 }

// reorderLine positions the pieces of a line, which are in logical order with
// their x from the start of the line, by their levels. Like rule L2, from the
// highest level to the lowest odd level, each run of pieces at that level or
// higher is reversed, by mirroring it within its extent. It returns the left of
// each piece, with the line from 0 to lineWidth, which spaces at the end of a
// right-to-left line hang past on the left.
func reorderLine(pieces []bidiPiece, levels []int, lineWidth float64) []float64 {
	lefts := make([]float64, len(pieces))
	highest := 0
	for i, p := range pieces {
		lefts[i] = p.x
		if i < len(levels) {
			highest = max(highest, levels[i])
		}
	}
	n := min(len(pieces), len(levels))
	for level := highest; level >= 1; level-- {
		for start := 0; start < n; {
			if levels[start] < level {
				start++
				continue
			}
			end := start
			runLeft := math.Inf(1)
			runRight := math.Inf(-1)
			for ; end < n && levels[end] >= level; end++ {
				runLeft = min(runLeft, lefts[end])
				runRight = max(runRight, lefts[end]+pieces[end].width)
			}
			runRight = min(runRight, lineWidth)
			for i := start; i < end; i++ {
				lefts[i] = runLeft + runRight - lefts[i] - pieces[i].width
			}
			start = end
		}
	}
	return lefts
}
