// SPDX-License-Identifier: MPL-2.0

package templates

import (
	"strings"

	"github.com/arkinsta/satori-go"
)

// This file has the templates with an object: a ticket, a book, a phone...

// sides are the sides where lines start and end.
func sides(text string) (near, far string) {
	if isRTL(text) {
		return "right", "left"
	}
	return "left", "right"
}

// column has a title and what's below it, in a given width.
func column(t Theme, p Content, largest, width float64, lines int) *satori.Node {
	return div(style{"position": "relative", "display": "flex", "flexDirection": "column", "width": width},
		div(heading(t, p.Title, largest, 38, width, lines), p.Title),
		text(p.Text, clamp(3, style{"marginTop": 22, "color": t.Muted})))
}

func brandRow(p Content) *satori.Node {
	return div(style{"position": "relative", "display": "flex"}, brand(p.Site, p.Logo, 32))
}

// visual is a box with an image, or with shapes when there's none.
func visual(t Theme, image any, s style) *satori.Node {
	box := style{"overflow": "hidden", "backgroundColor": mix(t.Accent, 30, "#ffffff")}
	for key, value := range s {
		box[key] = value
	}
	if box["position"] == nil {
		box["position"] = "relative"
	}
	if has(image) {
		return div(box, picture(image, style{"width": "100%", "height": "100%", "objectFit": "cover", "objectPosition": "center top"}))
	}
	hue := cooler(t.Accent)
	return div(box,
		div(style{"position": "absolute", "left": "18%", "top": "16%", "width": "46%", "aspectRatio": "1", "borderRadius": "50%", "backgroundColor": shift(t.Accent, 0.08, 0.9, 45*hue)}),
		div(style{"position": "absolute", "left": "-20%", "top": "52%", "width": "110%", "aspectRatio": "1", "borderRadius": "50%", "backgroundColor": t.Accent}),
		div(style{"position": "absolute", "left": "46%", "top": "66%", "width": "100%", "aspectRatio": "1", "borderRadius": "50%", "backgroundColor": shift(t.Accent, -0.15, 0.9, 20*hue)}))
}

// Ticket is a personal ticket or badge, e.g. for a conference.
func Ticket(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#0c1f17", Accent: "#b8f34a"})
	_, far := sides(p.Title)
	ink := on(t.Accent)
	soft := faded(ink, 70, t.Accent, 4.5)
	var bars []any
	random := seeded(p.Author + p.Title)
	for width := 0; width < 270; {
		w := 2 + random(7)
		bars = append(bars, div(style{"width": w, "height": 64, "marginRight": 4, "flexShrink": 0, "backgroundColor": ink}))
		width += w + 4
	}
	notch := func(side string) *satori.Node {
		return div(style{"position": "absolute", "top": 346, side: -20, "width": 40, "height": 40, "borderRadius": "50%", "backgroundColor": t.Background})
	}
	name := p.Author
	if name == "" {
		name = p.Title
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		div(style{
			"position": "absolute", "top": 60, far: 96, "width": 380, "height": 510, "borderRadius": 30, "backgroundColor": t.Accent, "color": ink,
			"transform": "rotate(5deg)", "display": "flex", "flexDirection": "column", "padding": 36, "boxSizing": "border-box", "overflow": "hidden",
		},
			div(style{"display": "flex", "justifyContent": "space-between", "alignItems": "center", "height": 64, "fontSize": 22, "fontWeight": 500},
				text(p.Label, clamp(1, style{"maxWidth": 220})), avatar(p.Avatar, 64)),
			div(style{"display": "flex", "flexDirection": "column", "justifyContent": "flex-end", "height": 220},
				div(heading(t, name, 60, 32, 308, 3), name),
				text(p.Role, clamp(1, style{"marginTop": 10, "fontSize": 22, "color": soft}))),
			div(style{"position": "absolute", "top": 365, "left": 32, "width": 316, "borderTop": "3px dashed " + soft}),
			notch("left"), notch("right"),
			div(style{"position": "absolute", "left": 36, "bottom": 36, "width": 308, "display": "flex", "overflow": "hidden"}, bars...)),
		column(t, p, low(p.Title, 84, 38, 560, 230), 560, 3),
		div(style{"display": "flex", "flexDirection": "column", "gap": 20, "width": 560},
			facts(p.Date, p.Place), brand(p.Site, p.Logo, 28)),
	)
}

func facts(list ...string) any {
	var nodes []any
	for _, s := range list {
		if s != "" {
			nodes = append(nodes, div(clamp(2, style{"maxWidth": 270, "fontWeight": 500, "fontSize": 26, "lineHeight": 1.3}), s))
		}
	}
	if nodes == nil {
		return nil
	}
	return div(style{"display": "flex", "gap": 32}, nodes...)
}

// Book is for books, papers and reports. Image is the cover. Without one, the
// title is on a plain cover.
func Book(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#efe9dd", Text: "#221d14", Muted: "#6c6352", Accent: "#1f4d3a"})
	near, _ := sides(p.Title)
	ink := on(t.Accent)
	cover := style{
		"position": "relative", "width": 330, "height": 482, "flexShrink": 0, "borderRadius": 8, "overflow": "hidden", "backgroundColor": t.Accent,
		"boxShadow": "0 2px 4px rgba(0, 0, 0, .3), 0 40px 60px -10px rgba(0, 0, 0, .45)", "color": ink,
	}
	var inside any
	if has(p.Image) {
		inside = picture(p.Image, style{"width": "100%", "height": "100%", "objectFit": "cover"})
	} else {
		inside = div(style{"display": "flex", "flexDirection": "column", "justifyContent": "space-between", "height": "100%", "boxSizing": "border-box", "padding": "40px 32px 36px 44px"},
			div(heading(t, p.Title, low(p.Title, 46, 26, 254, 160), 26, 254, 5), p.Title),
			div(style{"position": "absolute", "left": 70, "top": 212, "width": 190, "height": 190, "borderRadius": "50%", "border": "2px solid " + mix(ink, 45, t.Accent)}),
			div(style{"position": "absolute", "left": 110, "top": 252, "width": 110, "height": 110, "borderRadius": "50%", "backgroundColor": mix(ink, 85, t.Accent)}),
			text(p.Author, clamp(1, style{"fontSize": 20, "maxWidth": 254})))
	}
	return canvas(t, p.Title, style{"flexDirection": "row", "alignItems": "center", "gap": 84, "padding": "0 64px 0 96px"},
		div(cover, inside,
			// The fold.
			div(style{"position": "absolute", "top": 0, near: 0, "width": 26, "height": "100%", "backgroundImage": "linear-gradient(90deg, rgba(255, 255, 255, .18), rgba(0, 0, 0, .22) 75%, rgba(0, 0, 0, 0))"})),
		div(style{"display": "flex", "flexDirection": "column", "width": 620},
			text(p.Label, clamp(1, style{"color": t.label(), "fontWeight": 500, "marginBottom": 18})),
			div(heading(t, p.Title, 72, 38, 620, 4), p.Title),
			text(p.Text, clamp(3, style{"marginTop": 22, "color": t.Muted})),
			text(joined(p.Author, p.Date), clamp(1, style{"marginTop": 28, "fontWeight": 500})),
			spaced(brand(p.Site, p.Logo, 26), 36)),
	)
}

func spaced(node any, top int) any {
	if node == nil {
		return nil
	}
	return div(style{"display": "flex", "marginTop": top}, node)
}

func joined(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + " · " + b
}

// Browser is for websites and web apps: Image is a screenshot.
func Browser(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#f3f1fb", Text: "#1a1433", Muted: "#6a6385", Accent: "#6d4aff"})
	dot := func(color string) *satori.Node {
		return div(style{"width": 14, "height": 14, "borderRadius": "50%", "backgroundColor": color})
	}
	return canvas(t, p.Title, style{
		"alignItems": "center", "textAlign": "center", "paddingTop": 56,
		"backgroundImage": "radial-gradient(circle at 2px 2px, " + mix(t.Accent, 28, t.Background) + " 5%, transparent 6.5%)", "backgroundSize": "30px 30px",
	},
		div(heading(t, p.Title, 72, 40, 1000, 2), p.Title),
		text(p.Text, clamp(1, style{"marginTop": 14, "color": t.Muted, "maxWidth": 900})),
		div(style{
			"marginTop": 36, "width": 980, "height": 520, "flexShrink": 0, "borderRadius": 20, "overflow": "hidden", "display": "flex", "flexDirection": "column",
			"backgroundColor": "#ffffff", "boxShadow": "0 0 0 1px rgba(0, 0, 0, .1), 0 30px 80px rgba(0, 0, 0, .28)",
		},
			div(style{"position": "relative", "display": "flex", "alignItems": "center", "justifyContent": "center", "height": 52, "backgroundColor": "#ececf0"},
				div(style{"position": "absolute", "left": 22, "display": "flex", "gap": 9}, dot("#ff6159"), dot("#ffbd2e"), dot("#28c941")),
				text(p.Site, clamp(1, style{"backgroundColor": "#ffffff", "color": "#55555f", "borderRadius": 8, "fontSize": 17, "padding": "4px 40px", "maxWidth": 420}))),
			visual(t, p.Image, style{"width": 980, "height": 468})),
	)
}

// Phone is for mobile apps: Image is a screenshot in portrait format.
func Phone(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#ffd84d", Text: "#1c1600", Muted: "#6b5b14", Accent: "#ff5a36"})
	_, far := sides(p.Title)
	var button any
	if p.Action != "" {
		button = div(style{"display": "flex", "marginTop": 32}, div(clamp(1, style{"backgroundColor": t.Text, "color": t.Background, "borderRadius": 40, "padding": "14px 32px", "fontWeight": 500, "fontSize": 26, "maxWidth": 400}), p.Action))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		div(style{"position": "absolute", far: -110, "top": -40, "width": 710, "height": 710, "borderRadius": "50%", "backgroundColor": mix(t.Accent, 90, t.Background)}),
		div(style{
			"position": "absolute", "top": 56, far: 104, "width": 334, "height": 700, "boxSizing": "border-box", "borderRadius": 56, "backgroundColor": "#101012", "padding": 12,
			"transform": "rotate(7deg)", "boxShadow": "0 40px 70px rgba(0, 0, 0, .4)", "display": "flex",
		},
			visual(t, p.Image, style{"width": 310, "height": 676, "borderRadius": 45}),
			div(style{"position": "absolute", "top": 26, "left": 117, "width": 100, "height": 28, "borderRadius": 14, "backgroundColor": "#101012"})),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column"}, column(t, p, low(p.Title, 84, 38, 510, 200), 510, 4), button),
		brandRow(p),
	)
}

// Inset is a title in a field of color, with a photo set into it.
func Inset(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#0b6e4f", Text: "#ffffff", Accent: "#3a9c78"})
	_, far := sides(p.Title)
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		visual(t, p.Image, style{"position": "absolute", "top": 28, far: 28, "width": 520, "height": 574, "borderRadius": 28}),
		column(t, p, low(p.Title, 80, 38, 530, 290), 530, 5),
		brandRow(p),
	)
}

// Photo is a title on a photo that fills the card. Without one, it's on hills at
// dusk.
func Photo(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#1d1a3a", Text: "#ffffff", Muted: "#e4dfee", Accent: "#ff8a5c"})
	back := picture(p.Image, style{"position": "absolute", "top": 0, "left": 0, "width": Width, "height": Height, "objectFit": "cover"})
	// For contrast, also on light photos.
	shade := strings.Join([]string{
		mix(t.Background, 82, "transparent"), mix(t.Background, 50, "transparent") + " 30%", mix(t.Background, 74, "transparent") + " 55%", mix(t.Background, 94, "transparent"),
	}, ", ")
	if back == nil {
		shade = mix(t.Background, 0, "transparent") + " 45%, " + mix(t.Background, 70, "transparent")
		hill := func(left, top, w, h int, percent int) *satori.Node {
			return div(style{"position": "absolute", "left": left, "top": top, "width": w, "height": h, "borderRadius": "50%", "backgroundColor": mix(t.Accent, percent, t.Background)})
		}
		back = div(style{"position": "absolute", "top": 0, "left": 0, "width": "100%", "height": "100%", "overflow": "hidden", "backgroundImage": "linear-gradient(" + t.Background + " -10%, " + t.Accent + " 75%)"},
			div(style{"position": "absolute", "left": 780, "top": 130, "width": 170, "height": 170, "borderRadius": "50%", "backgroundColor": mix("#ffffff", 75, t.Accent)}),
			hill(420, 270, 1100, 700, 62), hill(-300, 330, 1200, 700, 40), hill(300, 440, 1300, 600, 18))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		back,
		div(style{"position": "absolute", "top": 0, "left": 0, "width": "100%", "height": "100%", "backgroundImage": "linear-gradient(" + shade + ")"}),
		brandRow(p),
		column(t, p, 92, 1000, 3),
	)
}

// Stack is for magazines, collections and anything in layers: sheets that float
// above each other. Image is on the top one.
func Stack(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#ece7f6", Text: "#1f1637", Muted: "#6c6285", Accent: "#5b3df5"})
	near, _ := sides(p.Title)
	var sheets []any
	hue := cooler(t.Accent)
	for i := range 5 {
		s := style{
			"position": "absolute", "top": 330 - i*78, near: 120, "width": 300, "height": 300, "borderRadius": 18,
			"transform": "scaleY(0.56) rotate(45deg)", "boxShadow": "18px 18px 36px rgba(0, 0, 0, .3)",
		}
		if i == 4 {
			sheets = append(sheets, visual(t, p.Image, s))
			continue
		}
		s["backgroundColor"] = shift(t.Accent, 0.04*float64(i), 0.95, hue*(4-i)*24)
		sheets = append(sheets, div(s))
	}
	return canvas(t, p.Title, style{"justifyContent": "center"},
		satori.Fragment(sheets...),
		div(style{"display": "flex", "flexDirection": "column", "width": 540, "marginInlineStart": 532},
			text(p.Label, clamp(1, style{"color": t.label(), "fontWeight": 500, "marginBottom": 16})),
			column(t, p, 80, 540, 4),
			spaced(brand(p.Site, p.Logo, 28), 40)),
	)
}

// Code is for libraries and tools. Text is a snippet, of which nine lines are
// shown.
func Code(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#0b1020", Text: "#f3f5ff", Muted: "#8f9abf", Accent: "#5ce1e6"})
	near, _ := sides(p.Title)
	code := strings.Split(strings.ReplaceAll(strings.TrimRight(p.Text, "\n"), "\t", "  "), "\n")
	code = code[:min(len(code), 9)]
	var lines []any
	for i, line := range code {
		if line == "" {
			line = " "
		}
		s := style{"display": "block", "whiteSpace": "pre", "color": t.Text, "fontVariantLigatures": "none"}
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
			s["color"] = t.Muted
		}
		if t.CodeFont != "" {
			s["fontFamily"] = t.CodeFont
		}
		lines = append(lines, div(style{"display": "flex", "gap": 24},
			div(style{"width": 22, "flexShrink": 0, "textAlign": "right", "color": mix(t.Muted, 55, t.Background)}, i+1), div(s, line)))
	}
	var window any
	if p.Text != "" {
		window = div(style{
			"position": "absolute", "top": 84, near: 560, "width": 720, "height": 640, "boxSizing": "border-box", "borderRadius": 22, "overflow": "hidden",
			"border": "2px solid " + mix(t.Accent, 45, t.Background), "backgroundColor": mix(t.Text, 6, t.Background), "boxShadow": "0 0 120px " + mix(t.Accent, 28, "transparent"),
		},
			div(style{"display": "flex", "gap": 10, "padding": "22px 26px", "borderBottom": "2px solid " + mix(t.Accent, 20, t.Background)},
				ring(t), ring(t), ring(t)),
			div(style{"direction": "ltr", "display": "flex", "flexDirection": "column", "padding": "26px 24px", "fontSize": 25, "lineHeight": 1.72}, lines...))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		window,
		div(style{"display": "flex", "flexDirection": "column", "width": 450},
			text(p.Label, clamp(1, style{"color": t.label(), "fontWeight": 500, "marginBottom": 16})),
			div(heading(t, p.Title, 72, 38, 450, 6), p.Title)),
		div(style{"position": "relative", "display": "flex"}, brandIn(p.Site, p.Logo, 32, 380)),
	)
}

func ring(t Theme) *satori.Node {
	return div(style{"width": 14, "height": 14, "boxSizing": "border-box", "borderRadius": "50%", "border": "2px solid " + mix(t.Accent, 60, t.Background)})
}

// Profile is for a person: Title is the name.
func Profile(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#f7ede2", Text: "#2a1a1f", Muted: "#7d646b", Accent: "#d6336c"})
	_, far := sides(p.Title)
	portrait := picture(p.Avatar, style{"width": "100%", "height": "100%", "objectFit": "cover"})
	if portrait == nil {
		initials := ""
		for _, word := range strings.Fields(p.Title) {
			if r := []rune(word); len([]rune(initials)) < 2 {
				initials += string(r[0])
			}
		}
		portrait = div(style{"fontSize": 170, "fontWeight": 400, "letterSpacing": "-0.04em", "color": on(t.Accent), "lineHeight": 1}, initials)
	}
	circle := func(size int, s style) style {
		s["position"], s["top"], s[far] = "absolute", (Height-size)/2, 290-size/2
		s["width"], s["height"], s["borderRadius"] = size, size, "50%"
		return s
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		div(circle(620, style{"backgroundColor": mix(t.Accent, 14, t.Background)})),
		div(circle(510, style{"backgroundColor": mix(t.Accent, 32, t.Background)})),
		div(circle(400, style{"backgroundColor": t.Accent, "overflow": "hidden", "display": "flex", "alignItems": "center", "justifyContent": "center"}), portrait),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column", "width": 540},
			div(heading(t, p.Title, 100, 36, 540, 3), p.Title),
			text(p.Role, clamp(2, style{"marginTop": 20, "fontSize": 32, "fontWeight": 500, "color": t.label(), "lineHeight": 1.3})),
			text(p.Text, clamp(3, style{"marginTop": 14, "color": t.Muted}))),
		brandRow(p),
	)
}
