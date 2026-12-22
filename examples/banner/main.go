// SPDX-License-Identifier: MPL-2.0

// Command banner draws the banner of the README from the images of the
// templates. Run it at the root of the repository.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
)

// The size of a card, and the space between two.
const width, height, gap = 270, 142, 15

// The empty places in the middle are for the name.
var wall = [8][8]string{
	{"photo", "chart", "frame", "tiles", "poster", "ticket", "inset", "stack"},
	{"corners", "statement", "browser", "contour", "photo", "showcase", "book", "launch"},
	{"tiles", "launch", "event", "chart", "phone", "stack", "corners", "receipt"},
	{"beam", "inset", "poster", "", "", "tiles", "prompt", "event"},
	{"certificate", "product", "confetti", "", "", "pixels", "article", "phone"},
	{"chart", "ticket", "book", "certificate", "receipt", "profile", "beam", "product"},
	{"stack", "code", "prompt", "statement", "frame", "launch", "event", "contour"},
	{"poster", "inset", "tiles", "phone", "corners", "chart", "photo", "book"},
}

// The size of the wall. It's drawn at a part of it, to show more cards.
const (
	wallWidth, wallHeight = len(wall[0])*(width+gap) - gap, len(wall)*(height+gap) - gap
	zoom                  = 0.8
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts(), Strict: true})
	if err != nil {
		return err
	}
	div := func(css string, children ...any) *satori.Node {
		return satori.El("div", satori.Props{"style": satori.CSS(css)}, children...)
	}
	var cards []any
	for y, row := range wall {
		for x, name := range row {
			if name == "" {
				continue
			}
			data, err := os.ReadFile("templates/testdata/" + name + ".png")
			if err != nil {
				return err
			}
			cards = append(cards, satori.El("img", satori.Props{"src": data, "style": satori.Style{
				"position": "absolute", "left": x * (width + gap), "top": y * (height + gap), "width": width, "height": height, "borderRadius": 12,
			}}))
		}
	}
	name := satori.El("div", satori.Props{"style": satori.Style{
		"position": "absolute", "left": 3 * (width + gap), "top": 3 * (height + gap), "width": 2*width + gap, "height": 2*height + gap,
		"display": "flex", "flexDirection": "column", "justifyContent": "space-between", "boxSizing": "border-box", "padding": "30px 36px",
		"borderRadius": 20, "backgroundColor": "#00add8", "color": "#04161c",
	}},
		div("font-size: 24px; font-weight: 500", "arkinsta"),
		div("display: flex; flex-direction: column",
			div("font-size: 112px; line-height: 1; letter-spacing: -0.055em", "satori-go"),
			div("font-size: 25px; margin-top: 12px", "Beautiful images, straight from Go.")))

	// The wall has the same center as the image.
	banner := div("display: flex; position: relative; width: 100%; height: 100%; background: #0b0d10",
		satori.El("div", satori.Props{"style": satori.Style{
			"display": "flex", "position": "absolute", "left": (1200 - wallWidth) / 2, "top": (630 - wallHeight) / 2, "width": wallWidth, "height": wallHeight,
			"transform": fmt.Sprintf("rotate(-7deg) scale(%g)", zoom),
		}}, satori.Fragment(cards...), name))
	png, err := r.PNG(context.Background(), banner, satori.Options{Width: 1200, Height: 630, Scale: 2})
	if err != nil {
		return err
	}
	return os.WriteFile("examples/output/banner.png", png, 0o644)
}
