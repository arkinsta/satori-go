// SPDX-License-Identifier: MPL-2.0

// Package templates has ready-made Open Graph cards:
//
//	card := templates.Article(templates.Content{
//		Title: "How we cut image rendering to 12 ms",
//		Site:  "Northwind",
//		Theme: templates.Dark,
//	})
//	png, err := r.PNG(ctx, card, satori.Options{Width: templates.Width, Height: templates.Height})
//
// Every template takes the same Content, and uses the fields it has a place for.
// Only the title is needed, and what's missing leaves no gap. Titles get smaller as they get longer, and are cut off with an ellipsis
// at last. Text starts at the right in right-to-left scripts. All text may come
// from an untrusted source. An image that can't be loaded or decoded fails the
// render, so check those of users first, or draw the card again without it.
//
// The designs may change between versions before 1.0. To keep one as it is, copy
// its code.
package templates

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/internal/engine"
)

// Width and Height are the size to draw templates at, in px. Others aren't
// supported. For more pixels, use satori.Options.Scale.
const (
	Width  = 1200
	Height = 630
)

// Content is what a card shows. Images are a URL, a data URI, or a []byte.
type Content struct {
	Title string
	// Text is a sentence below the title, the code in Code, or the items in
	// Receipt.
	Text string
	// Label is a word or two, e.g. a category.
	Label string
	// Action is e.g. "Get a ticket".
	Author, Role, Date, Place, Action string
	// Price is written as given, like "£24".
	Price string
	// Site is the name of the site or product.
	Site                string
	Logo, Avatar, Image any
	// Values are the bars of Chart.
	Values []float64
	Theme  Theme
}

// Theme is the look of a template. What's empty is up to the template.
type Theme struct {
	// Colors are CSS colors. With a Background but without Text and Muted, they're black or white,
	// depending on Background.
	Background, Text, Muted, Accent string
	// Font is the family of the text, and HeadingFont of titles. By default,
	// they're the first font of the renderer.
	Font, HeadingFont string
	// CodeFont is the family of the snippet in Code, e.g. "Geist Mono" from
	// fonts/geistmono.
	CodeFont string
}

// Themes to start from. Change their Accent to the color of your brand.
var (
	Light = Theme{Background: "#fbfaf7", Text: "#16150f", Muted: "#6d6a5f", Accent: "#e4572e"}
	Dark  = Theme{Background: "#0e0f12", Text: "#f6f6f4", Muted: "#8d9099", Accent: "#7dd3a8"}
)

// Solid is a theme with a CSS color as the background, e.g. "#1d3fe0", and text
// that is readable on it.
func Solid(color string) Theme { return Theme{Background: color, Accent: color} }

// or fills in what's missing from the theme of a template.
func (t Theme) or(d Theme) Theme {
	if t.Background == "" {
		t.Background = d.Background
		if t.Text == "" {
			t.Text = d.Text
		}
		if t.Muted == "" {
			t.Muted = d.Muted
		}
	}
	if t.Accent == "" {
		t.Accent = d.Accent
	}
	t.Background, t.Accent = opaque(t.Background), opaque(t.Accent)
	if t.Text == "" {
		t.Text = on(t.Background)
	}
	if t.Accent == t.Background {
		// Visible, with a hint of the color.
		t.Accent = blend(t.Text, 74, t.Background)
	}
	if t.Muted == "" {
		t.Muted = faded(t.Text, 72, t.Background, 4.5)
	}
	return t
}

// label is the accent color for text: with more of the color of the text, until
// it's readable.
func (t Theme) label() string {
	color := t.Accent
	for percent := 10; contrast(color, t.Background) < 4.5 && percent <= 100; percent += 10 {
		color = blend(t.Text, percent, t.Accent)
	}
	return color
}

// faded is a mix of a text color with the background that keeps some contrast.
func faded(text string, percent int, background string, least float64) string {
	color := blend(text, percent, background)
	for contrast(color, background) < least && percent < 100 {
		percent = min(percent+4, 100)
		color = blend(text, percent, background)
	}
	return color
}

// on is the color of text on a color: black or white, whichever has more
// contrast.
func on(color string) string {
	if isLight(color) {
		return "#111111"
	}
	return "#ffffff"
}

// isLight tells whether black text has more contrast than white on a color. An
// invalid one counts as light, because it isn't drawn.
func isLight(color string) bool {
	return contrast("#111111", color) >= contrast("#ffffff", color)
}

// contrast is the ratio of WCAG, from 1 to 21.
func contrast(a, b string) float64 {
	luminance := func(color string) float64 {
		linear := func(c float64) float64 {
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		r, g, b := channels(color)
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// channels are red, green and blue from 0 to 1, on white if the color is
// transparent. An invalid color is white.
func channels(color string) (r, g, b float64) {
	r, g, b, a, ok := engine.ParseColor(color)
	if !ok {
		return 1, 1, 1
	}
	over := func(c float64) float64 { return min(max(c*a+1-a, 0), 1) }
	return over(r), over(g), over(b)
}

// opaque is a color as hex. Invalid ones stay, so that there's a warning.
func opaque(color string) string {
	if _, _, _, _, ok := engine.ParseColor(color); !ok {
		return color
	}
	return blend(color, 100, color)
}

// blend is a color with a percentage of a, and the rest of b, as hex.
func blend(a string, percent int, b string) string {
	r1, g1, b1 := channels(a)
	r2, g2, b2 := channels(b)
	mixed := func(x, y float64) int { return int(math.Round((x*float64(percent) + y*float64(100-percent)) * 2.55)) }
	return fmt.Sprintf("#%02x%02x%02x", mixed(r1, r2), mixed(g1, g2), mixed(b1, b2))
}

// cooler is the direction, 1 or -1, in which the hue of a color gets to purple
// first. Blends in the other one can get muddy.
func cooler(color string) int {
	r, g, b := channels(color)
	hue := math.Atan2(math.Sqrt(3)*(g-b), 2*r-g-b) * 180 / math.Pi
	if hue > 110 || hue < -70 && hue > -180 {
		return 1
	}
	return -1
}

// mix is a color with a percentage of a, and the rest of b.
func mix(a string, percent int, b string) string {
	return fmt.Sprintf("color-mix(in srgb, %s %d%%, %s)", a, percent, b)
}

// shift is a color with another lightness, chroma and hue.
func shift(color string, lightness, chroma float64, hue int) string {
	return fmt.Sprintf("oklch(from %s calc(l + %g) calc(c * %g) calc(h + %d))", color, lightness, chroma, hue)
}

type style = satori.Style

func div(s style, children ...any) *satori.Node {
	return satori.El("div", satori.Props{"style": s}, children...)
}

// canvas is the root of a card. Its direction is the one of the main text.
func canvas(t Theme, text string, s style, children ...any) *satori.Node {
	// No overflow: hidden, which would also cut the borders of rotated elements.
	root := style{
		"position": "relative", "display": "flex", "flexDirection": "column", "boxSizing": "border-box",
		"width": "100%", "height": "100%", "padding": margin,
		"backgroundColor": t.Background, "color": t.Text, "fontSize": 28, "lineHeight": 1.4,
	}
	if t.Font != "" {
		root["fontFamily"] = t.Font
	}
	for key, value := range s {
		root[key] = value
	}
	props := satori.Props{"style": root}
	if isRTL(text) {
		props["dir"] = "rtl"
	}
	return satori.El("div", props, children...)
}

const margin = 64

// isRTL tells whether the first letter is of a right-to-left script.
func isRTL(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko, unicode.Adlam)
		}
	}
	return false
}

// heading is the style of a title that fits in a width and a number of lines.
func heading(t Theme, text string, largest, smallest, width float64, lines int) style {
	size := fit(text, largest, smallest, width, lines)
	s := style{
		"display": "block", "fontSize": size, "fontWeight": 400, "lineHeight": 1.06, "letterSpacing": "-0.04em", "lineClamp": lines, "maxWidth": width,
	}
	wrap(s, text, size, width)
	if hasJoining(text) {
		// Spacing would tear joined letters apart, and they're taller.
		s["letterSpacing"], s["lineHeight"] = 0, joinedLineHeight
	}
	if t.HeadingFont != "" {
		s["fontFamily"] = t.HeadingFont
	}
	return s
}

const joinedLineHeight = 1.25

// wrap balances lines, or lets words break if one is too long. Both at once
// would also break words that fit.
func wrap(s style, text string, size, width float64) {
	if slices.Max(append(words(text), 0))*size > 0.9*width {
		s["overflowWrap"] = "anywhere"
	} else {
		delete(s, "overflowWrap")
		s["textWrap"] = "balance"
	}
}

// balanced is the style of a sentence that isn't a title.
func balanced(text string, lines int, size, width float64, s style) style {
	result := clamp(lines, s)
	result["fontSize"], result["maxWidth"] = size, width
	wrap(result, text, size, width)
	return result
}

func hasJoining(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.In(r, unicode.Arabic, unicode.Syriac, unicode.Devanagari, unicode.Bengali, unicode.Thai)
	})
}

// words estimates the widths of words, in em. Spaces are 0.
func words(text string) []float64 {
	var list []float64
	word := 0.0
	flush := func() {
		if word > 0 {
			list = append(list, word)
		}
		word = 0
	}
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			flush()
			if n := len(list); n > 0 && list[n-1] != 0 {
				list = append(list, 0)
			}
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			flush()
			list = append(list, 1)
		case strings.ContainsRune("ilIjtf.,:;'’!|()[]", r):
			word += 0.3
		case unicode.IsUpper(r) || r == 'm' || r == 'w' || r == '%':
			word += 0.7
		default:
			word += 0.55
			if r == '-' {
				flush()
			}
		}
	}
	flush()
	return list
}

// lineCount estimates how many lines words take up.
func lineCount(words []float64, size, width float64) int {
	x, line := 0.0, 1
	for _, w := range words {
		if w == 0 {
			x += 0.24 * size
			continue
		}
		w *= size
		if x > 0 && x+w > width {
			x = 0
			line++
		}
		if x += w; x > width {
			// A word that breaks.
			line += int(x / width)
			x = math.Mod(x, width)
		}
	}
	return line
}

// fit estimates the largest font size at which a text fits, without breaking a
// word.
func fit(text string, largest, smallest, width float64, lines int) float64 {
	list := words(text)
	longest := slices.Max(append(list, 0))
	size := largest
	for size > smallest && (longest*size > width || lineCount(list, size, width) > lines) {
		size -= 4
	}
	return max(size, smallest)
}

// low is a largest font size, reduced for a text that would be taller than a
// height.
func low(text string, largest, smallest, width, height float64) float64 {
	lineHeight := 1.06
	if hasJoining(text) {
		lineHeight = joinedLineHeight
	}
	list := words(text)
	for largest > smallest && float64(lineCount(list, largest, width))*largest*lineHeight > height {
		largest -= 4
	}
	return max(largest, smallest)
}

// clamp is the style of a text that isn't a title.
func clamp(lines int, s style) style {
	result := style{"display": "block", "lineClamp": lines, "overflowWrap": "anywhere"}
	for key, value := range s {
		result[key] = value
	}
	return result
}

// brand is a logo and a name, or nil.
func brand(site string, logo any, size float64) any { return brandIn(site, logo, size, 560) }

func brandIn(site string, logo any, size, width float64) any {
	if site == "" && !has(logo) {
		return nil
	}
	return div(style{"display": "flex", "alignItems": "center", "gap": size * 0.4, "fontSize": size, "fontWeight": 500, "letterSpacing": "-0.02em", "lineHeight": 1.2},
		picture(logo, style{"height": size * 1.5, "maxWidth": size * 8, "objectFit": "contain"}),
		text(site, clamp(1, style{"maxWidth": width})))
}

func text(s string, st style) any {
	if s == "" {
		return nil
	}
	return div(st, s)
}

// has tells whether there's an image: a URL, a data URI, or the bytes.
func has(image any) bool {
	switch v := image.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case []byte:
		return len(v) > 0
	}
	return true
}

func picture(source any, s style) any {
	if !has(source) {
		return nil
	}
	return satori.El("img", satori.Props{"src": source, "style": s})
}

func avatar(source any, size float64) any {
	return picture(source, style{"width": size, "height": size, "borderRadius": "50%", "objectFit": "cover"})
}
