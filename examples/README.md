# Examples

| | |
| --- | --- |
| [basic](basic/main.go) | A card made with the builder. `go run ./examples/basic` writes `card.png` |
| [server](server/main.go) | An HTTP server for Open Graph images, with tight limits |
| [banner](banner/main.go) | The banner of the README, made of the images of the templates |
| [og-card.json](og-card.json) | Gradients, inline SVG, clamped text |
| [pricing.json](pricing.json) | Grid, shadows, transforms, borders |
| [tailwind.json](tailwind.json) | `tw` props |
| [tailwind](tailwind) | A card with any Tailwind classes, with the CSS that Tailwind 4 made for it. `go run ./cmd/satori -css examples/tailwind/tailwind.css -o card.png examples/tailwind/card.html` |
| [article.html](article.html) | HTML with a stylesheet |

Draw the JSON and HTML files with `go run ./cmd/satori -o card.png examples/og-card.json`. The results are in [output](output).
