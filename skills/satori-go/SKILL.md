---
name: satori-go
description: Generate images in Go with github.com/arkinsta/satori-go - Open Graph images, social cards, banners, badges, certificates, receipts, product cards - from templates, Go elements, HTML and CSS, or JSON. Covers the 27 ready-made templates, the API, fonts, supported CSS and its gotchas, serving images over HTTP, the command line, and safe use with untrusted input. Use when a Go project needs to draw a PNG or SVG from text and styles, when code imports satori-go, or when such an image looks wrong.
---

# satori-go

satori-go lays out HTML and CSS and draws SVG or PNG images, in Go. It's a port of Vercel's Satori, not a browser: no scripts, no page, and only the fonts it's given.

Most mistakes don't return an error. Text is cut off, overflows or has boxes for characters, and it only shows in the image. So **read the warnings, then open the PNG and look at it.**

## Workflow

1. **Try a template first.** 27 cards cover articles, launches, events, quotes, charts, certificates, receipts, products and more. They handle long titles, missing fields and right-to-left text. See [templates.md](templates.md).
2. **Otherwise build a tree** with `satori.El`, or write HTML. Prefer `El` when text comes from users: it needs no escaping.
3. **Render with `RenderPNG`** while developing, and fix every warning. `PNG` doesn't return them.
4. **Look at the image**, with the longest and the shortest text it will get.

## Start

```
go get github.com/arkinsta/satori-go
```

A complete program:

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
	"github.com/arkinsta/satori-go/templates"
)

func main() {
	// Make one Renderer and keep it. It's safe for concurrent use.
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		log.Fatal(err)
	}
	card := templates.Article(templates.Content{
		Title:  "How we cut image rendering to 12 ms",
		Author: "Emma Clarke",
		Site:   "Northwind",
	})
	png, result, err := r.RenderPNG(context.Background(), card, satori.Options{Width: templates.Width, Height: templates.Height})
	if err != nil {
		log.Fatal(err)
	}
	for _, w := range result.Warnings {
		log.Print(w.Path, ": ", w.Message, " ", w.Suggestion)
	}
	if err := os.WriteFile("card.png", png, 0o644); err != nil {
		log.Fatal(err)
	}
}
```

## A design of your own

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
)

func card(title, author string) *satori.Node {
	return satori.El("div", satori.Props{
		"style": satori.CSS("box-sizing: border-box; display: flex; flex-direction: column; justify-content: space-between; width: 100%; height: 100%; padding: 72px; background: #0e0f12; color: white"),
	},
		satori.El("div", satori.Props{
			"style": satori.CSS("display: block; font-size: 84px; line-height: 1.1; line-clamp: 3; overflow-wrap: anywhere"),
		}, title),
		satori.El("div", satori.Props{"style": satori.Style{"fontSize": 32, "opacity": 0.7}}, author),
	)
}

func main() {
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		log.Fatal(err)
	}
	png, result, err := r.RenderPNG(context.Background(), card("Slow bread, explained", "Emma Clarke"), satori.Options{Width: 1200, Height: 630})
	if err != nil {
		log.Fatal(err)
	}
	if len(result.Warnings) > 0 {
		log.Print(result.Warnings)
	}
	if err := os.WriteFile("card.png", png, 0o644); err != nil {
		log.Fatal(err)
	}
}
```

- `satori.CSS("...")` is inline CSS. `satori.Style{"fontSize": 32}` has names like in React, and numbers are px.
- Children are `*satori.Node`, strings, numbers, slices of them, or `nil`, which draws nothing.
- `r.ParseHTML(source, satori.HTMLOptions{})` takes HTML with `<style>` elements. `r.ParseJSON(data)` takes `{"type": "div", "props": {"style": {}, "children": []}}`.

## Rules

- **Full-size elements with padding need `box-sizing: border-box`.** The default is `content-box`, like in browsers, so they overflow without it.
- **A `div` is `display: block`** by default. Set `display: flex` or `grid` where you need it.
- **Reuse the `Renderer`.** The first render in a process compiles WebAssembly, which takes about a second. Draw one image at startup if that matters.
- **Pass the request's context**, so that a render stops when the client leaves.
- **Bound concurrency** on servers: limits are for each render. [examples/server](https://github.com/arkinsta/satori-go/blob/main/examples/server/main.go) shows how.
- **Lower `Config.Limits`** when the text or tree comes from users.
- **Don't build HTML from strings with user text.** Use `El` or `html/template`.
- **Don't set `AllowPrivateNetworks`** with untrusted input.

## Fonts

`geist.Fonts()` has Geist in weights 400, 500 and 700. `geistmono.Fonts()`, from `fonts/geistmono`, has Geist Mono for code. For others, pass the file:

```
data, err := os.ReadFile("Inter.ttf")
satori.Config{Fonts: []satori.Font{{Data: data}}}
```

- TTF, OTF, WOFF and WOFF2 work. The name, weight and style are read from the file.
- The first font is the default. Text falls back to the others for characters it doesn't have.
- Fonts installed on the computer aren't used, and there's no `@font-face`.
- Geist covers Latin and Cyrillic, but not Greek, Arabic, Hebrew, Chinese, Japanese, Korean, or emoji. A warning with the code `missing-glyph` lists the characters. Add a font for them, or return fonts and emoji images from `Config.LoadAdditionalAsset`.

## Images

`src` of an `img` is a `[]byte`, a data URI, or a URL. Give it a `width` and `height`. Large photos are smoothed when they're shown smaller, but take longer: about a second for 12 megapixels. Resize them first if they're used often.

URLs aren't loaded, with a warning, unless you set `Config.Remote`. Name the hosts, or anyone who controls the input can make the server fetch any public address:

```
satori.Config{Remote: &satori.RemotePolicy{AllowHosts: []string{"images.example.com"}}}
```

## Caching

- Drawing a PNG takes about 100 to 200 ms, and satori-go doesn't cache results. Cache the bytes in the project: with a `Cache-Control` header for a CDN, or in its own store.
- Make the key from everything that changes the image: content, template, theme, size, scale, and a version to raise when the design, fonts or satori-go change.
- Limit the size of the cache if visitors choose the text.
- Don't cache a result for long if it has an `image-load-failed` warning: the image is missing in it.
- Remote images are loaded for every render. For a logo, load it once and pass the bytes.

## CSS that behaves unexpectedly

- `line-clamp` needs `display: block`, and text without elements such as `span` in it.
- In `radial-gradient`, px color stops are measured against the width of the whole background area. Use percentages with `background-size`.
- `overflow: hidden` on an ancestor can cut the borders of rotated elements at the wrong place. The image is cut at its edges anyway, so the root doesn't need it.
- Not supported: tables, animations, columns, scrolling, hyphenation, `mask-mode`, `subgrid`. Such properties are ignored with a warning. A `<table>` has no rows and columns, and no warning says so: use `display: grid`.
- `tw` takes Tailwind 3 classes for spacing, sizes, flexbox, typography, colors, borders, radius, shadows and opacity. Others are ignored with a warning.
- For all Tailwind classes, generate CSS with `npx @tailwindcss/cli -i input.css -o tailwind.css --minify`, set `Config.Stylesheet` to it (command line: `-css`), and use `class` instead of `tw`. Write class names in full, and generate the CSS again after changing them. Keep templates on a renderer without it.

The [README](https://github.com/arkinsta/satori-go#supported-css) lists all of the supported CSS.

## When it looks wrong

| Symptom | Cause |
| --- | --- |
| Content runs off the right or bottom edge | Padding without `box-sizing: border-box` |
| Boxes instead of characters | No font has them, see the `missing-glyph` warning |
| A style has no effect | It was ignored. Read `result.Warnings`, or set `Config.Strict` to fail instead |
| Transparent background | Set a background on the root, or `Options.Background` |
| Blurry on phones | `Options.Scale: 2`. Don't double the sizes |
| Not clear which box is which | `Options.Debug` outlines them, and `Options.OnNode` reports their positions |

Errors: `*satori.LimitError` means the input is too large, so answer with 400. `*satori.NodeError` has the path of the element. `*satori.InternalError` is a bug in satori-go, please report it.

## Command line

To try designs without writing Go:

```
go install github.com/arkinsta/satori-go/cmd/satori@latest
satori -o card.png card.html
satori -template event -set title="Harbour Conf" -set date="8 October" -o card.png
satori -template event
```

The last one lists the fields of the template. Warnings go to standard error, and `-strict` turns them into errors.
