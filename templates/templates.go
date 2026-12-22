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
// from an untrusted source.
//
// The designs may change between versions before 1.0. To keep one as it is, copy
// its code.
package templates

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/arkinsta/satori-go"
)

// Width and Height are the size the templates are designed for, in px. Use
// satori.Options.Scale for more pixels.
const (
	Width  = 1200
	Height = 630
)

// Content is what a card shows. Images are a URL, a data URI, or a []byte.
type Content struct {
	Title string
	// Text is a sentence below the title, or e.g. the code in Code.
	Text string
	// Label is a word or two, e.g. a category.
	Label string
	// Action is e.g. "Get a ticket".
	Author, Role, Date, Place, Action string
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

// Solid is a theme with a color as the background, e.g. "#1d3fe0", and text that
// is readable on it.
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
	if t.Text == "" {
		t.Text = on(t.Background)
	}
	if t.Muted == "" {
		t.Muted = mix(t.Text, 72, t.Background)
	}
	return t
}

// on is the color of text on a color.
func on(color string) string {
	if isLight(color) {
		return "#111111"
	}
	return "#ffffff"
}

// isLight tells whether black text has more contrast than white on a hex color.
// Other colors count as dark.
func isLight(color string) bool {
	r, g, b, ok := parseHex(color)
	if !ok {
		return false
	}
	linear := func(c float64) float64 {
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	luminance := 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	// A bit above the point of equal contrast, 0.18, because white looks better
	// on saturated colors.
	return luminance > 0.3
}

// parseHex parses a color like #f80 or #ff8800, with channels from 0 to 1.
func parseHex(color string) (r, g, b float64, ok bool) {
	h, found := strings.CutPrefix(color, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if !found || err != nil || len(h) != 6 {
		return 0, 0, 0, false
	}
	return float64(n>>16) / 255, float64(n>>8&255) / 255, float64(n&255) / 255, true
}

// cooler is the direction, 1 or -1, in which the hue of a color gets to purple
// first. Blends in the other one can get muddy.
func cooler(color string) int {
	r, g, b, _ := parseHex(color)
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
	s := style{
		"display": "block", "fontSize": fit(text, largest, smallest, width, lines), "fontWeight": 700,
		"lineHeight": 1.06, "letterSpacing": "-0.035em", "lineClamp": lines, "overflowWrap": "anywhere", "textWrap": "balance",
		"maxWidth": width,
	}
	if hasJoining(text) {
		// Spacing would tear joined letters apart, and they're taller.
		s["letterSpacing"], s["lineHeight"] = 0, 1.25
	}
	if t.HeadingFont != "" {
		s["fontFamily"] = t.HeadingFont
	}
	return s
}

func hasJoining(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.In(r, unicode.Arabic, unicode.Syriac, unicode.Devanagari, unicode.Bengali, unicode.Thai)
	})
}

// fit estimates the largest font size at which a text fits.
func fit(text string, largest, smallest, width float64, lines int) float64 {
	// The widths of the words, in em. Spaces are 0.
	var words []float64
	word := 0.0
	flush := func() {
		if word > 0 {
			words = append(words, word)
		}
		word = 0
	}
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			flush()
			if n := len(words); n > 0 && words[n-1] != 0 {
				words = append(words, 0)
			}
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			flush()
			words = append(words, 1)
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
	fits := func(size float64) bool {
		x, line := 0.0, 1
		for _, w := range words {
			if w == 0 {
				x += 0.24 * size
				continue
			}
			if w *= size; w > width {
				return false
			}
			if x += w; x > width {
				x = w
				line++
			}
		}
		return line <= lines
	}
	size := largest
	for size > smallest && !fits(size) {
		size -= 4
	}
	return max(size, smallest)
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
func brand(site string, logo any, size float64) any {
	if site == "" && !has(logo) {
		return nil
	}
	return div(style{"display": "flex", "alignItems": "center", "gap": size * 0.4, "fontSize": size, "fontWeight": 700, "letterSpacing": "-0.02em", "lineHeight": 1.2},
		picture(logo, style{"height": size * 1.5, "maxWidth": size * 8, "objectFit": "contain"}),
		text(site, clamp(1, style{"maxWidth": 560})))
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
