// SPDX-License-Identifier: MPL-2.0

// Command basic draws a card with the builder, and writes it to card.png.
package main

import (
	"context"
	"log"
	"os"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
)

func badge(text, color string) *satori.Node {
	return satori.El("div", satori.Props{
		"style": satori.Style{"padding": "8px 20px", "borderRadius": 999, "fontSize": 24, "color": "white", "backgroundColor": color},
	}, text)
}

func main() {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		log.Fatal(err)
	}
	card := satori.El("div", satori.Props{
		"style": satori.CSS("box-sizing: border-box; display: flex; flex-direction: column; justify-content: center; gap: 32px; width: 100%; height: 100%; padding: 80px; background: linear-gradient(120deg, #fdf2f8, #e0f2fe)"),
	},
		satori.El("div", satori.Props{"style": satori.CSS("font-size: 84px; font-weight: 700; line-height: 1.1")}, "Hello from Go"),
		satori.El("div", satori.Props{"style": satori.CSS("display: flex; gap: 16px")},
			badge("no browser", "#db2777"), badge("no Node.js", "#0284c7"), badge("no cgo", "#111827")),
	)
	png, result, err := r.RenderPNG(context.Background(), card, satori.Options{Width: 1200, Height: 630})
	if err != nil {
		log.Fatal(err)
	}
	for _, w := range result.Warnings {
		log.Printf("%s: %s %s", w.Path, w.Message, w.Suggestion)
	}
	if err := os.WriteFile("card.png", png, 0o644); err != nil {
		log.Fatal(err)
	}
}
