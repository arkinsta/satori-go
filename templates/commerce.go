// SPDX-License-Identifier: MPL-2.0

package templates

import (
	"fmt"
	"strings"

	"github.com/arkinsta/satori-go"
)

// This file has the templates for courses and shops.

// Certificate is for courses and awards: Title is the name of the person, Text
// what they did, and Author and Role who signs it.
func Certificate(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#0e2a22", Text: "#f7f1df", Muted: "#a9bcae", Accent: "#e5b95c"})
	_, far := sides(p.Title)
	// A rosette of turned ellipses, like on banknotes.
	var lines []any
	const turns = 24
	for i := range turns {
		for _, r := range [][2]int{{300, 118}, {214, 84}} {
			lines = append(lines, satori.El("ellipse", satori.Props{
				"cx": 310, "cy": 310, "rx": r[0], "ry": r[1], "transform": fmt.Sprintf("rotate(%g 310 310)", float64(i)*180/turns),
			}))
		}
	}
	rosette := satori.El("svg", satori.Props{
		"width": 620, "height": 620, "viewBox": "0 0 620 620", "fill": "none", "stroke": blend(t.Accent, 62, t.Background), "strokeWidth": 1.5,
		"style": style{"position": "absolute", "top": 5, far: -150},
	}, append(lines,
		satori.El("circle", satori.Props{"cx": 310, "cy": 310, "r": 78, "fill": t.Accent, "stroke": "none"}),
		satori.El("path", satori.Props{"d": "M276 312l24 24 46-50", "stroke": on(t.Accent), "strokeWidth": 7, "strokeLinecap": "round", "strokeLinejoin": "round"}))...)
	signature := func(top, bottom string) any {
		if top == "" && bottom == "" {
			return nil
		}
		return div(style{"display": "flex", "flexDirection": "column", "width": 300, "paddingTop": 16, "borderTop": "2px solid " + blend(t.Text, 45, t.Background), "fontSize": 24, "lineHeight": 1.35},
			text(top, clamp(1, style{"fontWeight": 500})), text(bottom, clamp(1, style{"color": t.Muted})))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		rosette,
		div(style{"position": "relative", "display": "flex"}, orEmpty(brandIn(p.Site, p.Logo, 30, 520))),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column", "width": 680},
			text(p.Label, clamp(1, style{"color": t.label(), "fontWeight": 500, "marginBottom": 14})),
			div(heading(t, p.Title, low(p.Title, 104, 40, 680, 170), 40, 680, 3), p.Title),
			text(p.Text, balanced(p.Text, 2, 28, 640, style{"marginTop": 20, "color": t.Muted}))),
		div(style{"position": "relative", "display": "flex", "gap": 40}, signature(p.Author, p.Role), signature(p.Date, "")),
	)
}

// Receipt is for orders and payments. Text has an item in each line, with its
// price after a "|", like "Flat white | £3.20". Price is the total.
func Receipt(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#c9e2ff", Text: "#0c1c3a", Muted: "#3f5478", Accent: "#2356e8"})
	_, far := sides(p.Title)
	const ink, soft, paper, width = "#17191d", "#60656e", "#ffffff", 500
	const most = 5
	var rows []any
	row := func(name, price, color string) {
		rows = append(rows, div(style{"display": "flex", "justifyContent": "space-between", "gap": 20, "color": color, "lineHeight": 1.3},
			div(clamp(1, style{"flex": "1 1 0", "minWidth": 0}), name),
			text(price, clamp(1, style{"maxWidth": 200, "fontVariantNumeric": "tabular-nums"}))))
	}
	var items []string
	for line := range strings.Lines(p.Text) {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, line)
		}
	}
	for i, line := range items {
		if i == most-1 && len(items) > most {
			row(fmt.Sprintf("+ %d", len(items)-i), "", soft)
			break
		}
		name, price := line, ""
		if at := strings.LastIndex(line, "|"); at >= 0 {
			name, price = strings.TrimSpace(line[:at]), strings.TrimSpace(line[at+1:])
		}
		row(name, price, ink)
	}
	if rows == nil {
		// Lines that stand for the items.
		for _, w := range [][2]int{{190, 60}, {240, 44}, {150, 60}} {
			bar := func(w int) *satori.Node {
				return div(style{"width": w, "height": 14, "borderRadius": 7, "backgroundColor": "#e3e6ea"})
			}
			rows = append(rows, div(style{"display": "flex", "justifyContent": "space-between", "alignItems": "center", "height": 38}, bar(w[0]), bar(w[1])))
		}
	}
	// The paper is torn off below.
	const teeth = 20
	edge := "M0 0H500V2"
	for i := range teeth {
		x := width - float64(i)*width/teeth
		edge += fmt.Sprintf("L%g 18L%g 2", x-width/teeth/2.0, x-width/teeth)
	}
	rule := div(style{"borderTop": "3px dashed #c5cad1", "margin": "26px 0"})
	var head, total any
	if p.Label != "" || p.Date != "" {
		head = div(style{"display": "flex", "flexDirection": "column"},
			div(style{"display": "flex", "justifyContent": "space-between", "gap": 20, "fontSize": 24, "color": soft},
				orEmpty(text(p.Label, clamp(1, style{"maxWidth": 196}))), text(p.Date, clamp(1, style{"maxWidth": 196}))),
			rule)
	}
	if p.Price != "" {
		total = div(style{"display": "flex", "flexDirection": "column"}, rule,
			div(style{"display": "flex", "justifyContent": "space-between", "alignItems": "center"},
				div(style{"display": "flex", "alignItems": "center", "justifyContent": "center", "width": 52, "height": 52, "borderRadius": "50%", "backgroundColor": t.Accent},
					satori.El("svg", satori.Props{"width": 28, "height": 28, "viewBox": "0 0 24 24", "fill": "none", "stroke": on(t.Accent), "strokeWidth": 2.6, "strokeLinecap": "round", "strokeLinejoin": "round"},
						satori.El("path", satori.Props{"d": "M5 12.5l5 5 9-10.5"}))),
				div(heading(t, p.Price, 72, 26, 330, 1), p.Price)))
	}
	return canvas(t, p.Title, style{"justifyContent": "space-between"},
		div(style{"position": "absolute", "top": 0, far: 72, "width": width, "display": "flex", "flexDirection": "column"},
			div(style{"display": "flex", "flexDirection": "column", "boxSizing": "border-box", "width": width, "padding": "60px 44px 30px", "backgroundColor": paper, "color": ink, "fontSize": 29},
				head, div(style{"display": "flex", "flexDirection": "column", "gap": 14}, rows...), total),
			satori.El("svg", satori.Props{"width": width, "height": 18, "viewBox": "0 0 500 18", "style": style{"marginTop": -1}}, satori.El("path", satori.Props{"d": edge + "Z", "fill": paper}))),
		div(style{"position": "relative", "display": "flex", "flexDirection": "column", "width": 490},
			div(heading(t, p.Title, low(p.Title, 96, 40, 490, 330), 40, 490, 5), p.Title),
			text(p.Place, clamp(2, style{"marginTop": 24, "color": t.Muted}))),
		div(style{"position": "relative", "display": "flex"}, brandIn(p.Site, p.Logo, 32, 440)),
	)
}

// Product is for something that's for sale, with its price on a sticker.
func Product(p Content) *satori.Node {
	t := p.Theme.or(Theme{Background: "#eef3dc", Text: "#1c2611", Muted: "#58644a", Accent: "#ff5a2a"})
	near, _ := sides(p.Title)
	const width = 540
	box := style{"position": "absolute", "top": 0, near: 0, "width": width, "height": Height, "overflow": "hidden", "backgroundColor": blend(t.Text, 16, t.Background)}
	var stage *satori.Node
	if has(p.Image) {
		stage = div(box, picture(p.Image, style{"width": "100%", "height": "100%", "objectFit": "cover"}))
	} else {
		// A ball on a pedestal.
		stage = div(box, satori.El("svg", satori.Props{"width": width, "height": Height, "viewBox": "0 0 540 630"},
			satori.El("path", satori.Props{"d": "M90 630V430h360v200z", "fill": blend(t.Text, 30, t.Background)}),
			satori.El("ellipse", satori.Props{"cx": 270, "cy": 430, "rx": 180, "ry": 44, "fill": blend(t.Text, 6, t.Background)}),
			satori.El("ellipse", satori.Props{"cx": 278, "cy": 436, "rx": 92, "ry": 20, "fill": blend(t.Text, 30, t.Background)}),
			satori.El("circle", satori.Props{"cx": 270, "cy": 300, "r": 138, "fill": blend(t.Text, 84, t.Background)})))
	}
	var sticker any
	if p.Price != "" {
		sticker = div(style{
			"position": "absolute", "top": 44, near: width - 164, "width": 208, "height": 208, "borderRadius": "50%", "backgroundColor": t.Accent, "color": on(t.Accent),
			"display": "flex", "alignItems": "center", "justifyContent": "center", "textAlign": "center", "transform": "rotate(-8deg)",
		}, div(heading(t, p.Price, 64, 24, 168, 2), p.Price))
	}
	var action any
	if p.Action != "" {
		action = div(style{"display": "flex", "marginTop": 30, "padding": "15px 30px", "borderRadius": 36, "backgroundColor": t.Text, "color": t.Background, "fontSize": 26, "fontWeight": 500, "alignSelf": "flex-start"},
			text(p.Action, clamp(1, style{"maxWidth": 380})))
	}
	s := style{"justifyContent": "space-between"}
	s["padding"+strings.ToUpper(near[:1])+near[1:]] = width + 64
	return canvas(t, p.Title, s,
		stage, sticker,
		div(style{"position": "relative", "display": "flex", "flexDirection": "column", "width": 532},
			text(p.Label, clamp(1, style{"color": t.label(), "fontWeight": 500, "marginBottom": 12})),
			div(heading(t, p.Title, low(p.Title, 84, 36, 532, 180), 36, 532, 4), p.Title),
			text(p.Text, clamp(2, style{"marginTop": 18, "color": t.Muted})),
			action),
		div(style{"position": "relative", "display": "flex"}, brandIn(p.Site, p.Logo, 28, 440)),
	)
}
