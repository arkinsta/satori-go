// SPDX-License-Identifier: MPL-2.0

package templates

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arkinsta/satori-go"
)

// Article is for posts, news and pages of documentation: a title at the bottom,
// below rings in the accent color.
func Article(p Content) *satori.Node {
	t := p.Theme.or(Light)
	x := 1200
	if isRTL(p.Title) {
		x = 0
	}
	lines := 3
	if p.Text == "" {
		lines = 4
	}
	var footer any
	if p.Author != "" || p.Date != "" || has(p.Avatar) {
		footer = div(style{"display": "flex", "alignItems": "center", "gap": 18, "marginTop": 36, "fontSize": 26, "lineHeight": 1.3},
			avatar(p.Avatar, 56),
			text(p.Author, clamp(1, style{"fontWeight": 500, "maxWidth": 640})),
			text(p.Date, clamp(1, style{"color": t.Muted, "maxWidth": 360})))
	}
	rings := fmt.Sprintf("repeating-radial-gradient(circle at %dpx 0px, transparent 0px, transparent 42px, %s 43px, %s 45px, transparent 46px)", x, t.Accent, t.Accent)
	fade := fmt.Sprintf("radial-gradient(circle at %dpx 0px, black 0px, transparent 470px)", x)
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		div(style{"position": "absolute", "top": 0, "left": 0, "width": "100%", "height": "100%", "backgroundImage": rings, "maskImage": fade}),
		div(style{"position": "relative", "display": "flex", "alignItems": "center", "gap": 20, "minHeight": 44},
			brand(p.Site, p.Logo, 28),
			separator(p.Label != "" && (p.Site != "" || has(p.Logo)), t),
			text(p.Label, clamp(1, style{"color": t.Muted, "maxWidth": 420}))),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column"},
			div(heading(t, p.Title, 96, 48, 1040, lines), p.Title),
			text(p.Text, clamp(2, style{"marginTop": 24, "fontSize": 30, "color": t.Muted, "maxWidth": 960})),
			footer),
	)
}

func separator(show bool, t Theme) any {
	if !show {
		return nil
	}
	return div(style{"width": 10, "height": 10, "borderRadius": "50%", "backgroundColor": t.Accent})
}

// Launch is for a product, a release or a home page: a name in the middle of a
// blend of colors around the accent color.
func Launch(p Content) *satori.Node {
	t := p.Theme.or(Light)
	glow := func(x, y, size int, color string) string {
		return fmt.Sprintf("radial-gradient(circle at %d%% %d%%, %s, %s %d%%)", x, y, color, mix(color, 0, "transparent"), size)
	}
	dark := !isLight(t.Background)
	lift := 0.12
	if dark {
		lift = -0.04
	}
	hue := cooler(t.Accent)
	return canvas(t, p.Title, style{
		"alignItems": "center", "justifyContent": "center", "textAlign": "center",
		"backgroundImage": strings.Join([]string{
			glow(8, 104, 52, t.Accent),
			glow(52, 122, 58, shift(t.Accent, lift, 0.9, 28)),
			glow(100, 88, 50, shift(t.Accent, lift, 0.9, 38*hue)),
			glow(94, -14, 38, shift(t.Accent, lift, 0.8, 75*hue)),
		}, ", "),
	},
		div(style{"display": "flex", "flexDirection": "column", "alignItems": "center"},
			brandAbove(p.Site, p.Logo),
			div(heading(t, p.Title, 148, 56, 1040, 2), p.Title),
			text(p.Text, balanced(p.Text, 2, 34, 820, style{"marginTop": 28, "lineHeight": 1.35}))),
	)
}

func brandAbove(site string, logo any) any {
	b := brand(site, logo, 32)
	if b == nil {
		return nil
	}
	return div(style{"display": "flex", "marginBottom": 36}, b)
}

// Showcase is for something to look at: a title next to a picture that runs off
// the edge.
func Showcase(p Content) *satori.Node {
	t := p.Theme.or(Light)
	near, far := "left", "right"
	if isRTL(p.Title) {
		near, far = far, near
	}
	frame := style{
		"position": "absolute", "top": 88, near: 600, "width": 720, "height": 640, "overflow": "hidden",
		"borderRadius": 28, "backgroundColor": mix(t.Accent, 30, t.Background),
		"boxShadow": "0 30px 80px rgba(0, 0, 0, .28)",
	}
	content := picture(p.Image, style{"width": "100%", "height": "100%", "objectFit": "cover", "objectPosition": near + " top"})
	if content == nil {
		// Without a picture, two shapes.
		content = satori.Fragment(
			div(style{"position": "absolute", "top": 120, near: 90, "width": 520, "height": 520, "borderRadius": "50%", "backgroundColor": t.Accent}),
			div(style{"position": "absolute", "top": 300, near: 330, "width": 420, "height": 420, "backgroundColor": shift(t.Accent, 0.1, 0.8, 50*cooler(t.Accent))}))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		// A block of color behind the picture.
		div(style{"position": "absolute", "top": 0, far: 0, "width": 360, "height": "100%", "backgroundColor": t.Accent}),
		div(frame, content),
		div(style{"display": "flex", "flexDirection": "column", "width": 490},
			div(heading(t, p.Title, low(p.Title, 76, 40, 490, 290), 40, 490, 5), p.Title),
			text(p.Text, clamp(3, style{"marginTop": 24, "color": t.Muted}))),
		div(style{"display": "flex", "width": 490}, brandIn(p.Site, p.Logo, 32, 400)),
	)
}

// Event is for conferences, meetups and streams: a big name, the facts in
// columns, and arches in colors around the accent color.
func Event(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#1b1464", Accent: "#ff7a59"})
	far := "right"
	if isRTL(p.Title) {
		far = "left"
	}
	// One big line, or two smaller ones that leave room for the arches.
	base := 416
	title := heading(t, p.Title, 168, 104, 1072, 1)
	if size, _ := title["fontSize"].(float64); size <= 104 {
		title = heading(t, p.Title, 100, 56, 1072, 2)
		base = 260
		if hasJoining(p.Title) {
			title = heading(t, p.Title, 84, 56, 1072, 2)
		}
	}
	var arches []any
	for i, color := range []string{t.Accent, shift(t.Accent, 0.1, 0.8, 50), shift(t.Accent, 0.02, 0.9, 130), t.Background} {
		size := base - i*base*3/13
		arches = append(arches, div(style{
			"position": "absolute", "bottom": -size / 2, far: 272 - size/2, "width": size, "height": size,
			"borderRadius": "50%", "backgroundColor": color,
		}))
	}
	var facts []any
	for i, fact := range []string{p.Date, p.Place, p.Action} {
		if fact == "" {
			continue
		}
		s := clamp(2, style{"width": 320, "fontSize": 28, "lineHeight": 1.3, "fontWeight": 500})
		if i == 2 {
			s["textDecoration"], s["textUnderlineOffset"], s["lineClamp"] = "underline", 6, 1
		}
		facts = append(facts, div(s, fact))
	}
	var columns any
	if len(facts) > 0 {
		columns = div(style{"display": "flex", "gap": 36, "marginTop": 32, "paddingTop": 24, "borderTop": "3px solid " + t.Text}, facts...)
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		satori.Fragment(arches...),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column"},
			div(title, p.Title),
			text(p.Text, clamp(1, style{"marginTop": 16, "fontSize": 32, "color": t.Muted})),
			columns),
		div(style{"position": "relative", "display": "flex"}, brand(p.Site, p.Logo, 32)),
	)
}

// Statement is for quotes, numbers, and introductions of people: a text that
// fills the card. *Words* in asterisks stand out, and the others are muted.
func Statement(p Content) *satori.Node {
	t := p.Theme.or(Light)
	parts := emphasis(p.Title)
	plain := strings.Join(parts, "")
	// As large as fits in the height.
	const height = 390.0
	lineHeight := 1.14
	if hasJoining(plain) {
		lineHeight = joinedLineHeight
	}
	lines, size := 1, 0.0
	for n := 1; float64(n)*40*lineHeight <= height; n++ {
		if s := fit(plain, min(height/lineHeight/float64(n), 240), 40, 1072, n); s >= size {
			lines, size = n, s
		}
	}
	s := heading(t, plain, size, size, 1072, lines)
	s["lineHeight"] = lineHeight
	if len(parts) > 1 {
		// Lines with elements in them can't be clamped, so the text is.
		delete(s, "lineClamp")
		parts = shorten(parts, size, 1072, lines)
	}
	var content []any
	if len(parts) == 1 {
		content = []any{parts[0]}
	} else {
		s["color"] = faded(t.Text, 42, t.Background, 3)
		for i, part := range parts {
			if i%2 == 1 {
				content = append(content, satori.El("span", satori.Props{"style": style{"color": t.Text}}, part))
			} else if part != "" {
				content = append(content, part)
			}
		}
	}
	var author any
	if p.Author != "" || p.Role != "" || has(p.Avatar) {
		author = div(style{"display": "flex", "alignItems": "center", "gap": 20, "lineHeight": 1.3},
			avatar(p.Avatar, 72),
			div(style{"display": "flex", "flexDirection": "column"},
				text(p.Author, clamp(1, style{"fontWeight": 500, "maxWidth": 560})),
				text(p.Role, clamp(1, style{"fontSize": 24, "color": t.Muted, "maxWidth": 560}))))
	} else {
		author = div(nil)
	}
	return canvas(t, plain, style{"justifyContent": "space-between"},
		div(s, content...),
		div(style{"display": "flex", "alignItems": "center", "justifyContent": "space-between"}, author, brand(p.Site, p.Logo, 28)),
	)
}

// shorten cuts parts of a text off where it doesn't fit.
func shorten(parts []string, size, width float64, lines int) []string {
	fits := func(s string) bool { return lineCount(words(s), size, width) <= lines }
	if fits(strings.Join(parts, "")) {
		return parts
	}
	before := ""
	for i, part := range parts {
		if fits(before + part + "…") {
			before += part
			continue
		}
		list := []rune(part)
		n := sort.Search(len(list), func(n int) bool { return !fits(before + string(list[:n+1]) + "…") })
		return append(parts[:i:i], strings.TrimRight(string(list[:n]), " ,.;:")+"…")
	}
	return parts
}

// emphasis splits a text at pairs of asterisks: the parts with an odd index were
// between them.
func emphasis(s string) []string {
	parts := strings.Split(s, "*")
	if len(parts)%2 == 0 {
		// The last asterisk has no other one.
		n := len(parts)
		parts = append(parts[:n-2:n-2], parts[n-2]+"*"+parts[n-1])
	}
	return parts
}
