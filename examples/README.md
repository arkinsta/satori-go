# Examples

| | |
| --- | --- |
| [basic](basic/main.go) | A card made with the builder. `go run ./examples/basic` writes `card.png` |
| [server](server/main.go) | An HTTP server for Open Graph images, with tight limits |
| [banner](banner/main.go) | The banner of the README, made of the images of the templates |
| [og-card.json](og-card.json) | Gradients, inline SVG, clamped text |
| [pricing.json](pricing.json) | Grid, shadows, transforms, borders |
| [tailwind.json](tailwind.json) | `tw` props |
| [article.html](article.html) | HTML with a stylesheet |

Draw the last four with `go run ./cmd/satori -o card.png examples/og-card.json`. The results are in [output](output).
