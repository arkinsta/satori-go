// SPDX-License-Identifier: MPL-2.0

package templates

import (
	"fmt"
	"hash/fnv"
	"math"

	"github.com/arkinsta/satori-go"
)

// This file has the templates with a pattern, or with type alone.

// seeded returns a function for numbers below n that look random. They're the
// same for the same text, so that a page keeps its image.
func seeded(text string) func(n int) int {
	h := fnv.New64a()
	h.Write([]byte(text))
	state := h.Sum64()
	return func(n int) int {
		state = state*6364136223846793005 + 1442695040888963407
		return int(state >> 33 % uint64(n))
	}
}

// centered has a logo, a title and a sentence in the middle.
func centered(t Theme, p Content, largest, width float64) *satori.Node {
	lines := 2
	if has(p.Logo) {
		lines = 1
	}
	return div(style{"position": "relative", "display": "flex", "flexDirection": "column", "alignItems": "center", "textAlign": "center"},
		picture(p.Logo, style{"height": 84, "maxWidth": 300, "objectFit": "contain", "marginBottom": 28}),
		div(heading(t, p.Title, largest, 44, width, 2), p.Title),
		text(p.Text, balanced(p.Text, lines, 30, width*0.9, style{"marginTop": 20, "color": t.Muted})))
}

var middle = style{"alignItems": "center", "justifyContent": "center"}

// Tiles is for design systems and suites of products: a title amid tiles.
func Tiles(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#ffffff", Text: "#101418", Muted: "#66707a", Accent: "#2f6bff"})
	hue := cooler(t.Accent)
	second, third := shift(t.Accent, 0.08, 0.9, 50*hue), shift(t.Accent, 0.12, 0.9, 110*hue)
	line := mix(t.Text, 12, t.Background)
	tile := func(x, y, w, h int, color string, children ...any) *satori.Node {
		return div(style{
			"position": "absolute", "left": x, "top": y, "width": w, "height": h, "boxSizing": "border-box", "borderRadius": 24, "overflow": "hidden",
			"border": "2px solid " + line, "backgroundColor": color, "display": "flex", "alignItems": "center", "justifyContent": "center", "gap": 14,
		}, children...)
	}
	shape := func(w, h int, radius any, color string) *satori.Node {
		return div(style{"width": w, "height": h, "borderRadius": radius, "backgroundColor": color, "flexShrink": 0})
	}
	pale := func(color string) string { return mix(color, 16, t.Background) }
	return canvas(t, p.Title, middle,
		tile(-40, -40, 260, 210, t.Accent, div(style{"width": 90, "height": 90, "borderRadius": "50%", "border": "16px solid " + on(t.Accent)})),
		tile(236, -40, 300, 150, t.Background, shape(96, 52, 26, t.Accent), shape(52, 52, "50%", line)),
		tile(552, -40, 400, 150, pale(second), shape(260, 16, 8, second)),
		tile(968, -40, 272, 250, t.Background, shape(54, 54, 14, t.Accent), shape(54, 54, 14, second), shape(54, 54, 14, third)),
		tile(-40, 186, 180, 250, pale(third), div(style{"width": 130, "height": 130, "borderRadius": "0 130px 0 0", "backgroundColor": third})),
		tile(1060, 226, 180, 230, second, shape(76, 76, 18, on(t.Accent))),
		tile(-40, 452, 330, 220, t.Background, bars(t, line)),
		tile(306, 520, 280, 150, t.Accent, shape(150, 20, 10, on(t.Accent))),
		tile(602, 520, 300, 150, t.Background, shape(44, 44, "50%", third), shape(150, 14, 7, line)),
		tile(918, 472, 320, 200, pale(t.Accent), div(style{"width": 180, "height": 90, "borderRadius": "90px 90px 0 0", "backgroundColor": t.Accent})),
		centered(t, p, 92, 820),
	)
}

func bars(t Theme, other string) *satori.Node {
	var list []any
	for i, h := range []int{40, 70, 54, 100, 82} {
		color := other
		if i == 3 {
			color = t.Accent
		}
		list = append(list, div(style{"width": 26, "height": h, "borderRadius": 8, "backgroundColor": color}))
	}
	return div(style{"display": "flex", "alignItems": "flex-end", "gap": 12}, list...)
}

// Poster is one word, as large as possible.
func Poster(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#ff5533", Text: "#1a0703", Accent: "#ffd1e3"})
	_, far := sides(p.Title)
	title := heading(t, p.Title, 420, 200, 1100, 1)
	if size, _ := title["fontSize"].(float64); size <= 200 {
		title = heading(t, p.Title, 190, 72, 1100, 2)
	}
	title["letterSpacing"], title["lineHeight"] = "-0.055em", 0.95
	if hasJoining(p.Title) {
		title["letterSpacing"], title["lineHeight"] = 0, 1.2
	}
	// The text can run over the circle.
	accent := t.Accent
	if contrast(t.Text, accent) < 4.5 {
		accent = blend(accent, 25, t.Background)
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between", "padding": "52px 50px"},
		div(style{"position": "absolute", far: 70, "bottom": -150, "width": 420, "height": 420, "borderRadius": "50%", "backgroundColor": accent}),
		div(style{"position": "relative", "display": "flex", "justifyContent": "space-between", "alignItems": "center", "fontWeight": 500},
			orEmpty(brand(p.Site, p.Logo, 30)), text(p.Date, clamp(1, style{"maxWidth": 460}))),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column"},
			div(title, p.Title),
			text(p.Text, clamp(2, style{"marginTop": 30, "fontSize": 32, "lineHeight": 1.3, "fontWeight": 500, "maxWidth": 620}))),
	)
}

func orEmpty(node any) any {
	if node == nil {
		return div(nil)
	}
	return node
}

// Prompt is for assistants and search. Text is in an input, in a glow.
func Prompt(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#0a0a12", Text: "#ffffff", Muted: "#a5a5b8", Accent: "#4d6bff"})
	hue := cooler(t.Accent)
	glow := func(w, h, y int, color string) string {
		return fmt.Sprintf("radial-gradient(%dpx %dpx at 600px %dpx, %s, %s 100%%)", w, h, y, color, mix(color, 0, "transparent"))
	}
	return canvas(t, p.Title, style{
		"alignItems": "center", "justifyContent": "space-between", "textAlign": "center", "paddingTop": 72,
		"backgroundImage": glow(560, 210, 610, shift(t.Accent, 0.2, 0.8, 80*hue)) + ", " + glow(860, 360, 640, t.Accent),
	},
		div(style{"display": "flex", "flexDirection": "column", "alignItems": "center"},
			brandAbove(p.Site, p.Logo), div(heading(t, p.Title, 92, 48, 1000, 2), p.Title)),
		div(style{
			"display": "flex", "alignItems": "center", "justifyContent": "space-between", "width": 860, "height": 116, "boxSizing": "border-box", "padding": "0 26px 0 38px",
			"borderRadius": 34, "backgroundColor": mix(t.Background, 92, t.Text), "border": "2px solid " + mix(t.Text, 22, t.Background), "marginBottom": 20,
			"boxShadow": "0 20px 60px rgba(0, 0, 0, .35)",
		},
			div(style{"display": "flex", "alignItems": "center", "gap": 6},
				text(p.Text, clamp(1, style{"fontSize": 30, "maxWidth": 670})),
				div(style{"width": 3, "height": 38, "backgroundColor": t.Accent})),
			div(style{"display": "flex", "alignItems": "center", "justifyContent": "center", "width": 64, "height": 64, "borderRadius": "50%", "backgroundColor": t.Accent},
				satori.El("svg", satori.Props{"width": 30, "height": 30, "viewBox": "0 0 24 24", "fill": "none", "stroke": on(t.Accent), "strokeWidth": 2.6, "strokeLinecap": "round", "strokeLinejoin": "round"},
					satori.El("path", satori.Props{"d": "M12 20V4M5 11l7-7 7 7"})))),
	)
}

// Contour is a name amid lines that spread out from it.
func Contour(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#eef1ee", Text: "#15201a", Muted: "#5d6b63", Accent: "#1c7c54"})
	// The first line goes around the text.
	first := 250
	if lineCount(words(p.Title), fit(p.Title, 104, 44, 640, 2), 640) > 1 {
		first += 100
	}
	if has(p.Logo) {
		first += 100
	}
	var lines []any
	for i := range 13 {
		w, h := 720+i*92, first+i*84
		lines = append(lines, div(style{
			"position": "absolute", "left": (Width - w) / 2, "top": (Height - h) / 2, "width": w, "height": h, "boxSizing": "border-box",
			"borderRadius": 125 + i*26, "border": "2px solid " + mix(t.Accent, max(14, 78-i*6), t.Background),
			"transform": fmt.Sprintf("rotate(%gdeg)", -1.6*float64(i)),
		}))
	}
	return canvas(t, p.Title, middle, satori.Fragment(lines...), centered(t, p, 104, 640))
}

// Confetti is a name amid shapes. Each title has its own.
func Confetti(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#fffdf8", Text: "#17120a", Muted: "#6f6656", Accent: "#ff5c8a"})
	random := seeded(p.Title)
	hue := cooler(t.Accent)
	colors := []string{t.Accent, shift(t.Accent, 0.08, 0.95, 50*hue), shift(t.Accent, 0.1, 0.9, 120*hue), shift(t.Accent, 0.16, 0.9, -60*hue), t.Text}
	var shapes []any
	for i, at := range [][3]int{
		{40, 50, 120}, {250, 20, 70}, {430, 70, 54}, {640, 14, 84}, {850, 60, 60}, {1010, 24, 130}, {60, 270, 76}, {1080, 260, 84},
		{24, 440, 140}, {250, 520, 72}, {430, 500, 100}, {650, 540, 60}, {800, 490, 84}, {980, 440, 150},
	} {
		x, y, size := at[0]+random(36)-18, at[1]+random(24)-12, at[2]
		color := colors[(i+random(2))%len(colors)]
		s := style{"position": "absolute", "left": x, "top": y, "width": size, "height": size, "boxSizing": "border-box", "transform": fmt.Sprintf("rotate(%ddeg)", random(90)-45)}
		switch (i*3 + random(2)) % 6 {
		case 0:
			s["borderRadius"], s["backgroundColor"] = "50%", color
		case 1:
			s["borderRadius"], s["border"] = "50%", fmt.Sprintf("%dpx solid %s", size/5, color)
		case 2:
			s["borderRadius"], s["backgroundColor"] = size/6, color
		case 3:
			s["height"], s["borderRadius"], s["backgroundColor"] = size/2, fmt.Sprintf("%dpx %dpx 0 0", size, size), color
		case 4:
			s["clipPath"], s["backgroundColor"] = "polygon(50% 6%, 100% 94%, 0 94%)", color
		case 5:
			s["height"], s["borderRadius"], s["backgroundColor"] = size/3, size, color
		}
		shapes = append(shapes, div(s))
	}
	return canvas(t, p.Title, middle, satori.Fragment(shapes...), centered(t, p, 112, 800))
}

// Pixels is a title above pixels that rise from the bottom. Each title has its
// own.
func Pixels(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#1b1033", Text: "#f6f0ff", Muted: "#b6a5dc", Accent: "#b6ff3c"})
	random := seeded(p.Title)
	hue := cooler(t.Accent)
	colors := []string{t.Accent, t.Accent, shift(t.Accent, -0.05, 0.9, 50*hue), shift(t.Accent, 0, 0.8, 130*hue)}
	const size = 30
	var pixels []any
	for x := range Width / size {
		// Higher towards the end, in waves.
		height := 1.5 + 6*float64(x)/40 + 1.6*math.Sin(float64(x)/3+float64(random(3)))
		column := x
		if isRTL(p.Title) {
			column = Width/size - 1 - x
		}
		for y := range 10 {
			if chance := 100 - int(100*float64(y)/height); random(100) < chance {
				pixels = append(pixels, div(style{"position": "absolute", "left": column * size, "top": Height - (y+1)*size, "width": size, "height": size, "backgroundColor": colors[random(len(colors))]}))
			}
		}
	}
	return canvas(t, p.Title, nil,
		satori.Fragment(pixels...),
		div(style{"position": "relative", "display": "flex", "marginBottom": 30}, brand(p.Site, p.Logo, 32)),
		column(t, p, 92, 900, 2),
	)
}

// Corners is two phrases, Title and Text, in opposite corners.
func Corners(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#dfe7ff", Text: "#1c2bd0", Muted: "#1c2bd0", Accent: "#1c2bd0"})
	near, far := sides(p.Title)
	size := min(fit(p.Title, 112, 44, 780, 2), fit(p.Text, 112, 44, 780, 2))
	phrase := func(s string, side style) any {
		st := heading(t, s, size, size, 780, 2)
		for key, value := range side {
			st[key] = value
		}
		return text(s, st)
	}
	line := mix(t.Accent, 22, t.Background)
	grid := fmt.Sprintf("linear-gradient(90deg, %s 2px, transparent 2px), linear-gradient(%s 2px, transparent 2px)", line, line)
	return canvas(t, p.Title, style{"justifyContent": "space-between", "backgroundImage": grid, "backgroundSize": "120px 126px"},
		div(style{"position": "absolute", far: 0, "top": 0, "width": 362, "height": 254, "backgroundColor": t.Accent}),
		div(style{"position": "absolute", near: 0, "bottom": 0, "width": 242, "height": 254, "backgroundColor": mix(t.Accent, 40, t.Background)}),
		div(style{"position": "absolute", far: 0, "top": 0, "width": 362, "height": 254, "display": "flex", "alignItems": "center", "justifyContent": "center"},
			orEmpty(picture(p.Logo, style{"height": 110, "maxWidth": 260, "objectFit": "contain"}))),
		div(style{"position": "relative", "display": "flex"}, phrase(p.Title, style{"maxWidth": 720})),
		div(style{"position": "relative", "display": "flex", "justifyContent": "flex-end"}, phrase(p.Text, style{"textAlign": "end"})),
	)
}

// Chart is a number, and the bars of Values, of which the last one stands out.
func Chart(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#101613", Text: "#f1f7f3", Muted: "#8fa398", Accent: "#3ddc84"})
	values := p.Values[max(0, len(p.Values)-48):]
	largest := 0.0
	for _, v := range values {
		if v > largest && !math.IsInf(v, 0) {
			largest = v
		}
	}
	var list []any
	for i, v := range values {
		h := 6.0
		if largest > 0 && v > 0 {
			h = max(h, 250*min(v/largest, 1))
		}
		color := mix(t.Accent, 26, t.Background)
		if i == len(values)-1 {
			color = t.Accent
		}
		list = append(list, div(style{"flexGrow": 1, "flexBasis": 0, "height": h, "borderRadius": "8px 8px 0 0", "backgroundColor": color}))
	}
	var chart any
	if len(list) > 0 {
		chart = div(style{"position": "absolute", "left": margin, "bottom": 0, "width": Width - 2*margin, "display": "flex", "alignItems": "flex-end", "gap": max(4, 16-len(list)/3)}, list...)
	}
	title := heading(t, p.Title, 190, 72, 720, 1)
	if lineCount(words(p.Title), 72, 720) > 1 {
		// Not a number.
		title = heading(t, p.Title, 80, 44, 720, 2)
	}
	return canvas(t, p.Title, nil,
		chart,
		div(style{"position": "relative", "display": "flex", "justifyContent": "space-between", "alignItems": "center"},
			orEmpty(text(p.Label, clamp(1, style{"fontSize": 32, "color": t.Muted, "maxWidth": 640}))), brand(p.Site, p.Logo, 28)),
		div(style{"position": "relative", "display": "flex", "alignItems": "flex-end", "gap": 32, "marginTop": 12},
			div(title, p.Title),
			text(p.Text, clamp(3, style{"fontSize": 28, "color": t.label(), "fontWeight": 500, "lineHeight": 1.3, "maxWidth": 320, "marginBottom": 26}))),
	)
}

// Frame is a title in a fine frame, with details at its corners.
func Frame(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#0a0a0a", Text: "#f5f5f4", Muted: "#a3a3a0", Accent: "#ff4f1f"})
	line := mix(t.Text, 26, t.Background)
	const inset = 40
	var marks []any
	for _, x := range []int{inset, Width - inset} {
		for _, y := range []int{inset, Height - inset} {
			marks = append(marks,
				div(style{"position": "absolute", "left": x - 12, "top": y - 1, "width": 24, "height": 3, "backgroundColor": t.Accent}),
				div(style{"position": "absolute", "left": x - 1, "top": y - 12, "width": 3, "height": 24, "backgroundColor": t.Accent}))
		}
	}
	detail := clamp(1, style{"color": t.Muted, "fontSize": 24, "maxWidth": 480})
	row := func(a, b any) *satori.Node {
		return div(style{"display": "flex", "justifyContent": "space-between", "alignItems": "center", "width": "100%", "height": 44}, orEmpty(a), orEmpty(b))
	}
	plain := p
	plain.Logo = nil
	return canvas(t, p.Title, style{"padding": "72px 80px", "alignItems": "center", "justifyContent": "space-between"},
		div(style{"position": "absolute", "left": inset, "top": inset, "width": Width - 2*inset, "height": Height - 2*inset, "boxSizing": "border-box", "border": "1px solid " + line}),
		satori.Fragment(marks...),
		row(brand(p.Site, p.Logo, 26), text(p.Label, detail)),
		centered(t, plain, 124, 960),
		row(text(p.Date, detail), text(p.Place, detail)),
	)
}

// Beam is a title beside rays of light.
func Beam(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#050507", Text: "#ffffff", Muted: "#a9a9b4", Accent: "#ff4d3d"})
	_, far := sides(p.Title)
	lean := 1
	if far == "left" {
		lean = -1
	}
	var rays []any
	for i := range 6 {
		color := shift(t.Accent, 0.1, 0.95, i*46)
		rays = append(rays, div(style{
			"position": "absolute", "top": -180, far: 60 + i*66, "width": 67, "height": 1000, "transform": fmt.Sprintf("rotate(%ddeg)", 24*lean),
			"backgroundImage": fmt.Sprintf("linear-gradient(%s 12%%, %s 82%%)", color, mix(color, 0, "transparent")),
		}))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		satori.Fragment(rays...),
		brandRow(p),
		column(t, p, 96, 600, 4),
	)
}
