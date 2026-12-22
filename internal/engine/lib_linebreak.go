// SPDX-License-Identifier: MIT
// Derived from the npm package linebreak 1.1.0 (MIT, Copyright (c) 2014-present
// Devon Govett).

package engine

import (
	"sort"
	"unicode/utf8"
)

// The classes the algorithm handles outside of the pair table.
const (
	linebreakHY  = 16
	linebreakBA  = 17
	linebreakHL  = 13
	linebreakWJ  = 22
	linebreakRI  = 28
	linebreakZWJ = 31
	linebreakBK  = 34
	linebreakCR  = 36
	linebreakLF  = 37
	linebreakNL  = 38
	linebreakSP  = 41
)

// lineBreak is an opportunity to break a line before position, which is a byte
// index, or a required break.
type lineBreak struct {
	position int
	required bool
}

func linebreakClass(r rune) int {
	c := uint32(r)
	i := sort.Search(len(linebreakRanges), func(i int) bool { return linebreakRanges[i]>>8 > c })
	if i == 0 {
		return 0
	}
	return int(linebreakRanges[i-1] & 0xff)
}

func linebreakMapFirst(class int) int {
	switch class {
	case linebreakLF, linebreakNL:
		return linebreakBK
	case linebreakSP:
		return linebreakWJ
	}
	return class
}

// lineBreaks returns all line breaks of a string, the last of which is at its end.
func lineBreaks(s string) []lineBreak {
	if s == "" {
		return nil
	}
	var breaks []lineBreak
	r, pos := utf8.DecodeRuneInString(s)
	next := linebreakClass(r)
	cur := linebreakMapFirst(next)
	lb8a := next == linebreakZWJ
	lb21a := false
	lb30a := 0

	for pos < len(s) {
		lastPos := pos
		last := next
		r, size := utf8.DecodeRuneInString(s[pos:])
		pos += size
		next = linebreakClass(r)

		// An explicit newline.
		if cur == linebreakBK || cur == linebreakCR && next != linebreakLF {
			cur = linebreakMapFirst(next)
			breaks = append(breaks, lineBreak{lastPos, true})
			continue // without LB8a
		}

		shouldBreak := false
		switch next {
		case linebreakSP:
		case linebreakBK, linebreakLF, linebreakNL:
			cur = linebreakBK
		case linebreakCR:
			cur = linebreakCR
		default:
			shouldBreak = linebreakPair(&cur, next, last, lb8a, &lb21a, &lb30a)
		}

		// Rule LB8a.
		lb8a = next == linebreakZWJ
		if shouldBreak {
			breaks = append(breaks, lineBreak{lastPos, false})
		}
	}
	return append(breaks, lineBreak{len(s), false})
}

func linebreakPair(cur *int, next, last int, lb8a bool, lb21a *bool, lb30a *int) bool {
	if *cur >= len(linebreakPairs) || next >= len(linebreakPairs[*cur]) {
		*cur = next
		return false
	}
	shouldBreak := false
	switch linebreakPairs[*cur][next] {
	case '0':
		shouldBreak = true
	case '1':
		shouldBreak = last == linebreakSP
	case '2':
		shouldBreak = last == linebreakSP
		if !shouldBreak {
			return false
		}
	case '3':
		if last != linebreakSP {
			return false
		}
	}

	if lb8a {
		shouldBreak = false
	}

	// Rule LB21a.
	if *lb21a && (*cur == linebreakHY || *cur == linebreakBA) {
		shouldBreak = false
		*lb21a = false
	} else {
		*lb21a = *cur == linebreakHL
	}

	// Rule LB30a.
	if *cur == linebreakRI {
		*lb30a++
		if *lb30a == 2 && next == linebreakRI {
			shouldBreak = true
			*lb30a = 0
		}
	} else {
		*lb30a = 0
	}

	*cur = next
	return shouldBreak
}
