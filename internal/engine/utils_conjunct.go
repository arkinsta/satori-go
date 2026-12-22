// SPDX-License-Identifier: MPL-2.0

package engine

import "unicode"

// Rule GB9c of Unicode 15.1, which github.com/rivo/uniseg doesn't have: the
// consonants of a conjunct of Indic scripts, joined by a virama, are one
// grapheme cluster. https://www.unicode.org/reports/tr29/#GB9c

var conjunctConsonants = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x915, Hi: 0x939, Stride: 1}, {Lo: 0x958, Hi: 0x95f, Stride: 1}, {Lo: 0x978, Hi: 0x97f, Stride: 1},
	{Lo: 0x995, Hi: 0x9a8, Stride: 1}, {Lo: 0x9aa, Hi: 0x9b0, Stride: 1}, {Lo: 0x9b2, Hi: 0x9b2, Stride: 1},
	{Lo: 0x9b6, Hi: 0x9b9, Stride: 1}, {Lo: 0x9dc, Hi: 0x9dd, Stride: 1}, {Lo: 0x9df, Hi: 0x9df, Stride: 1},
	{Lo: 0x9f0, Hi: 0x9f1, Stride: 1},
	{Lo: 0xa95, Hi: 0xaa8, Stride: 1}, {Lo: 0xaaa, Hi: 0xab0, Stride: 1}, {Lo: 0xab2, Hi: 0xab3, Stride: 1},
	{Lo: 0xab5, Hi: 0xab9, Stride: 1}, {Lo: 0xaf9, Hi: 0xaf9, Stride: 1},
	{Lo: 0xb15, Hi: 0xb28, Stride: 1}, {Lo: 0xb2a, Hi: 0xb30, Stride: 1}, {Lo: 0xb32, Hi: 0xb33, Stride: 1},
	{Lo: 0xb35, Hi: 0xb39, Stride: 1}, {Lo: 0xb5c, Hi: 0xb5d, Stride: 1}, {Lo: 0xb5f, Hi: 0xb5f, Stride: 1},
	{Lo: 0xb71, Hi: 0xb71, Stride: 1},
	{Lo: 0xc15, Hi: 0xc28, Stride: 1}, {Lo: 0xc2a, Hi: 0xc39, Stride: 1}, {Lo: 0xc58, Hi: 0xc5a, Stride: 1},
	{Lo: 0xd15, Hi: 0xd3a, Stride: 1},
}}

// conjunctExtenders are characters besides nonspacing and enclosing marks that
// can be between the consonants and viramas.
var conjunctExtenders = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x9be, Hi: 0x9be, Stride: 1}, {Lo: 0x9d7, Hi: 0x9d7, Stride: 1}, {Lo: 0xb3e, Hi: 0xb3e, Stride: 1},
		{Lo: 0xb57, Hi: 0xb57, Stride: 1}, {Lo: 0xd3e, Hi: 0xd3e, Stride: 1}, {Lo: 0xd57, Hi: 0xd57, Stride: 1},
		{Lo: 0x200d, Hi: 0x200d, Stride: 1},
	},
}

func isConjunctConsonant(r rune) bool { return r >= 0x915 && unicode.Is(conjunctConsonants, r) }

// endsInConjunctLinker tells whether a cluster ends in a consonant that a
// virama joins with the next one.
func endsInConjunctLinker(cluster string) bool {
	consonant, linker := false, false
	for _, r := range cluster {
		switch {
		case r < 0x300:
			consonant, linker = false, false
		case isConjunctConsonant(r):
			consonant, linker = true, false
		case !consonant:
		case r == 0x94d || r == 0x9cd || r == 0xacd || r == 0xb4d || r == 0xc4d || r == 0xd4d:
			linker = true
		case !unicode.In(r, unicode.Mn, unicode.Me, conjunctExtenders):
			consonant, linker = false, false
		}
	}
	return linker
}
