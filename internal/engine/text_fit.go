// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/text/fit.ts.

package engine

import (
	"math"
	"regexp"
)

// `text-fit` from CSS Text Level 5: scales the used font size of each line of a
// block container so its contents fill the line box.
// https://drafts.csswg.org/css-text-5/#text-fit-property
//
// Fitting happens after wrapping: lines are broken at the computed font size,
// then each line's scalable contents (glyphs, but not fixed letter or word
// spacing, indents or atomic inlines) are scaled by `(A + B) / A`, where A is
// their size and B the space left in the line box.

type textFitValue struct {
	mode string // grow or shrink
	// method: `consistent` scales every line by the smallest factor, `per-line`
	// scales each line by its own except the last line and lines that end in a
	// forced break, and `per-line-all` scales every line by its own.
	method string
	// limit is the largest factor with `grow`, and the smallest with `shrink`.
	limit *float64
}

var textFitPercentage = regexp.MustCompile(`^(?:\d+(?:\.\d+)?|\.\d+)%$`)

// parseTextFit returns the value of `text-fit`, or nil for `none`. It throws if
// it's invalid.
func parseTextFit(value any) *textFitValue {
	if isNullish(value) {
		return nil
	}
	text := jsTrim(str(value))
	if text == "" {
		return nil
	}
	words := splitJSSpaces(text)
	invalid := func() { throw(`Invalid value for CSS property "textFit": "%s".`, text) }
	mode, rest := words[0], words[1:]
	if mode == "none" {
		if len(rest) > 0 {
			invalid()
		}
		return nil
	}
	if mode != "grow" && mode != "shrink" {
		invalid()
	}
	fit := &textFitValue{mode: mode, method: "consistent"}
	sawMethod, sawPercentage := false, false
	// The grammar is ordered: the method comes before the percentage.
	for _, word := range rest {
		if (word == "consistent" || word == "per-line" || word == "per-line-all") && !sawMethod && !sawPercentage {
			fit.method = word
			sawMethod = true
		} else if !sawPercentage && textFitPercentage.MatchString(word) {
			sawPercentage = true
			// Only a limit in the direction of the mode applies.
			percentage := parseFloat(word) / 100
			if mode == "grow" && percentage >= 1 || mode == "shrink" && percentage <= 1 {
				fit.limit = ptr(percentage)
			}
		} else {
			invalid()
		}
	}
	return fit
}

type fitLine struct {
	// scalable is the size of the line's scalable contents.
	scalable float64
	// remaining is the space left in the line box, negative if the contents
	// overflow.
	remaining float64
	// forcedBreak tells whether the line ends in a forced break.
	forcedBreak bool
}

// getLineScales returns the scale of each line, 1 for lines that aren't scaled.
func getLineScales(fit *textFitValue, lines []fitLine) []float64 {
	scales := make([]float64, len(lines))
	limited := func(factor float64) float64 {
		if !isFinite(factor) || factor <= 0 {
			return 1
		}
		if fit.mode == "grow" {
			scale := math.Max(factor, 1)
			if fit.limit != nil {
				scale = math.Min(scale, *fit.limit)
			}
			return scale
		}
		scale := math.Min(factor, 1)
		if fit.limit != nil {
			scale = math.Max(scale, *fit.limit)
		}
		return scale
	}
	if fit.method == "consistent" {
		smallest := math.Inf(1)
		for _, line := range lines {
			if line.scalable > 0 {
				smallest = math.Min(smallest, (line.scalable+line.remaining)/line.scalable)
			}
		}
		scale := limited(smallest)
		for i, line := range lines {
			scales[i] = ternary(line.scalable > 0, scale, 1)
		}
		return scales
	}
	for i, line := range lines {
		if !(line.scalable > 0) || fit.method == "per-line" && (i == len(lines)-1 || line.forcedBreak) {
			scales[i] = 1
			continue
		}
		scales[i] = limited((line.scalable + line.remaining) / line.scalable)
	}
	return scales
}
