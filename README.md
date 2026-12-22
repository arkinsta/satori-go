# satori-go

[![CI](https://github.com/arkinsta/satori-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/arkinsta/satori-go/actions/workflows/ci.yml?query=branch%3Amain)

![satori-go by arkinsta: beautiful images, straight from Go](examples/output/banner.png)

Make images from HTML and CSS in Go: Open Graph cards, social posts, certificates, receipts and more, as PNG or SVG. Start from a [template](#templates), or design your own.

- **27 templates** that cope with long titles, missing details and right-to-left text
- **The CSS you know**: flexbox, grid, gradients, shadows, transforms, masks, filters, and [Tailwind](#tailwind)
- **Good text**: your own fonts, ligatures, emoji, and scripts such as Arabic and Japanese
- **Safe on a server**: limits on everything, no network by default, sanitized output
- **Clear warnings**: `The CSS property "font-szie" isn't supported, so it's ignored. Did you mean "font-size"?`
- **Made for AI agents** too, with a [skill](#ai-agents) that teaches them to use it

It's a port of Vercel's [Satori](https://github.com/vercel/satori), and draws [99.2% of recorded designs](docs/internals.md#how-close-it-is-to-satori) exactly the same.

[Install](#install) · [Quick start](#quick-start) · [Templates](#templates) · [Fonts](#fonts) · [Emoji](#emoji) · [Images](#images) · [Tailwind](#tailwind) · [Options](#options) · [Command line](#command-line) · [AI agents](#ai-agents) · [CSS](#supported-css) · [Security](#security) · [Performance](#performance)

## Install

```
go get github.com/arkinsta/satori-go
```

It needs Go 1.26. Older versions of Go, from 1.21, download it automatically.

## Quick start

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/arkinsta/satori-go"
	"github.com/arkinsta/satori-go/fonts/geist"
)

func main() {
	// Make one renderer and share it. It's safe for concurrent use.
	r, err := satori.New(satori.Config{Fonts: geist.Fonts()})
	if err != nil {
		log.Fatal(err)
	}
	card := satori.El("div", satori.Props{
		"style": satori.CSS("display: flex; align-items: center; justify-content: center; width: 100%; height: 100%; font-size: 96px; color: white; background: linear-gradient(135deg, #4338ca, #db2777)"),
	}, "Hello, world")
	png, err := r.PNG(context.Background(), card, satori.Options{Width: 1200, Height: 630})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("card.png", png, 0o644); err != nil {
		log.Fatal(err)
	}
}
```

[examples](examples) has more, such as an [HTTP server](examples/server/main.go) for Open Graph images.

### HTML and JSON

A design can also be HTML with `<style>` elements, or the JSON that Satori takes:

```go
card, err := r.ParseHTML(`<div style="display: flex; font-size: 64px">Hello</div>`, satori.HTMLOptions{})
card, err := r.ParseJSON([]byte(`{"type": "div", "props": {"style": {"fontSize": 64}, "children": "Hello"}}`))
```

### Output

| Function | Returns |
| --- | --- |
| `r.PNG` | A PNG |
| `r.RenderPNG` | A PNG with its warnings. Use it while you design |
| `r.SVG` | An SVG with its warnings |
| `r.Image` | An `image.Image` with its warnings |

Problems in the input return errors, not panics:

| Error | Meaning |
| --- | --- |
| `*satori.NodeError` | Something is wrong with an element. It has the path, such as `div > p[1]` |
| `*satori.LimitError` | The input is over a [limit](#security) |
| `*satori.InternalError` | A bug in satori-go. Please report it |

## Templates

The [templates](templates) package has 27 ready-made cards, for articles, launches, events, quotes, charts, certificates, receipts, products and more. Draw them at 1200 × 630, and use `Options.Scale` for more pixels:

```go
card := templates.Article(templates.Content{
	Title: "How we cut image rendering to 12 ms", Site: "Northwind", Author: "Emma Clarke", Theme: templates.Dark,
})
png, err := r.PNG(ctx, card, satori.Options{Width: templates.Width, Height: templates.Height})
```

| | | |
| --- | --- | --- |
| ![article](templates/testdata/article.png) `Article`: posts, news, documentation | ![launch](templates/testdata/launch.png) `Launch`: products and releases, on a blend of colors | ![showcase](templates/testdata/showcase.png) `Showcase`: a picture that runs off the edge |
| ![event](templates/testdata/event.png) `Event`: conferences and meetups, with the facts in columns | ![statement](templates/testdata/statement.png) `Statement`: quotes, with *words* that stand out | ![ticket](templates/testdata/ticket.png) `Ticket`: a personal ticket or badge |
| ![book](templates/testdata/book.png) `Book`: books, papers, reports, with a cover | ![browser](templates/testdata/browser.png) `Browser`: a website or web app in a window | ![phone](templates/testdata/phone.png) `Phone`: a mobile app on a phone |
| ![tiles](templates/testdata/tiles.png) `Tiles`: design systems and suites, amid tiles | ![poster](templates/testdata/poster.png) `Poster`: one huge word | ![photo](templates/testdata/photo.png) `Photo`: a title on a photo |
| ![inset](templates/testdata/inset.png) `Inset`: a photo in a field of color | ![prompt](templates/testdata/prompt.png) `Prompt`: assistants and search, with an input | ![contour](templates/testdata/contour.png) `Contour`: a name amid lines |
| ![confetti](templates/testdata/confetti.png) `Confetti`: a name amid shapes | ![pixels](templates/testdata/pixels.png) `Pixels`: a title above rising pixels | ![corners](templates/testdata/corners.png) `Corners`: two phrases in opposite corners |
| ![stack](templates/testdata/stack.png) `Stack`: issues, collections, layers | ![chart](templates/testdata/chart.png) `Chart`: a number and its bars | ![code](templates/testdata/code.png) `Code`: libraries and tools, with a snippet |
| ![frame](templates/testdata/frame.png) `Frame`: a title in a fine frame, with details at the corners | ![beam](templates/testdata/beam.png) `Beam`: a title beside rays of light | ![profile](templates/testdata/profile.png) `Profile`: a person |
| ![certificate](templates/testdata/certificate.png) `Certificate`: courses and awards, with a seal | ![receipt](templates/testdata/receipt.png) `Receipt`: orders and payments, with the items | ![product](templates/testdata/product.png) `Product`: something for sale, with its price |

- They all take the same `templates.Content`, and use the fields they have a place for. `templates.All()` lists them with their fields. Only the title is needed.
- Each has its own colors. Change them with `Theme`: `templates.Light`, `templates.Dark`, or `templates.Solid("#4338ca")` for a theme from one color. `Accent` is the color of your brand.
- Long titles get smaller, then end with an ellipsis. Cards are mirrored for right-to-left scripts, which need a font of yours.
- `Receipt` takes an item in each line of `Text`, with its price after a `|`, like `Flat white | £3.40`. Prices, totals and dates are written as given; nothing is added up.
- For `Code`, add the font of `fonts/geistmono` to the renderer, and set `CodeFont: "Geist Mono"`.
- The designs may change between versions before 1.0. To keep one as it is, copy its code.

## Fonts

`geist.Fonts()` is the typeface Geist, which comes with satori-go. Pass your own files instead, or as well:

```go
inter, err := os.ReadFile("Inter.ttf")
r, err := satori.New(satori.Config{Fonts: append([]satori.Font{{Data: inter}}, geist.Fonts()...)})
```

| Question | Answer |
| --- | --- |
| Which files work? | TTF, OTF, WOFF and WOFF2, also variable fonts |
| What are they called? | The name, weight and style are read from the file. Set `Name`, `Weight` or `Style` to change them |
| Which one is used? | The first, unless the design has a `font-family` |
| What if it doesn't have a character? | The next font that does is used. If none does, there's a warning |
| Are installed fonts used? | No, only those that you pass |

### Other languages

Geist has Latin and Cyrillic letters. For other scripts, add a font that has them, and tell the renderer its language if several share characters, as Chinese and Japanese do:

```go
satori.Font{Data: notoSansJP, Lang: "ja-JP"}
```

Set the language of a text with `lang`, as in `<div lang="ja-JP">骨</div>`. To load large fonts only when a text needs them, use `Config.LoadAdditionalAsset`, as for emoji below.

## Emoji

Emoji are drawn as images, from a set that you choose. If you know which ones you need, name them:

```go
satori.Options{GraphemeImages: map[string]string{
	"🎉": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(party),
}}
```

For any emoji, load them when a text has one. This uses a folder of SVG files named like those of [Twemoji](https://github.com/jdecked/twemoji), such as `1f389.svg`:

```go
satori.Config{
	Fonts: geist.Fonts(),
	LoadAdditionalAsset: func(ctx context.Context, code, segment string) (satori.Asset, error) {
		if code != "emoji" {
			return satori.Asset{}, nil // Or return Fonts for the language in code.
		}
		var name []string
		for _, c := range segment {
			if c != 0xfe0f || strings.Contains(segment, "\u200d") {
				name = append(name, strconv.FormatInt(int64(c), 16))
			}
		}
		svg, err := os.ReadFile("emoji/" + strings.Join(name, "-") + ".svg")
		if err != nil {
			return satori.Asset{}, nil // There's a warning about the missing character.
		}
		return satori.Asset{Image: "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svg)}, nil
	},
}
```

It's called for each render, so keep what it loads in memory on a busy server.

## Images

PNG, JPEG, GIF, WebP and SVG work. Give an `img` a `width` and `height`:

```go
satori.El("img", satori.Props{"src": photo, "width": 400, "height": 300})
```

| `src` | |
| --- | --- |
| `[]byte` | The content of a file. Best for images that you have |
| `"data:image/png;base64,..."` | The same, for HTML and JSON |
| `"https://..."` | Loaded for each render, only if you allow it |

To allow URLs, set `Config.Remote`. Name the hosts, or whoever controls the input can make your server fetch any public address:

```go
satori.Config{Remote: &satori.RemotePolicy{AllowHosts: []string{"images.example.com"}}}
```

## Tailwind

There are two ways to use [Tailwind](https://tailwindcss.com):

| | `tw` | Tailwind's own CSS |
| --- | --- | --- |
| Classes | A part of Tailwind 3: spacing, sizes, flexbox, typography, colors, borders, radius, shadows, opacity | Those of your version of Tailwind, with your theme, variants and plugins |
| Setup | None | Run Tailwind when you build |
| Good for | Simple cards, and designs made for Satori | Everything else |

**`tw`** works right away, in HTML, JSON and Go:

```go
satori.El("div", satori.Props{"tw": "flex p-8 text-6xl bg-blue-600 text-white"}, "Hello")
```

`Config.TailwindConfig` sets its theme. To use `class` attributes of HTML instead of `tw`, set `satori.HTMLOptions{TailwindClasses: true}`. Classes it doesn't know are ignored with a warning.

**For all of Tailwind**, let it generate the CSS, and give that to the renderer. Use `class`, not `tw`:

```
npx @tailwindcss/cli -i input.css -o tailwind.css --minify
```

Tailwind also has a [standalone program](https://github.com/tailwindlabs/tailwindcss/releases) for this, if you don't use npm.

```go
//go:embed tailwind.css
var css string

r, err := satori.New(satori.Config{Fonts: geist.Fonts(), Stylesheet: css})
```

![A card made with Tailwind classes](examples/output/tailwind-css.png)

This is [examples/tailwind](examples/tailwind). It's worth knowing that:

- Tailwind only includes the classes that it finds in your files. Write them out in full, also in Go code, instead of joining parts of names.
- `--minify` matters: without it, a few classes such as `-rotate-6` and `flex-1/2` are ignored. For `-z-10`, write `z-[-10]`.
- Tables, multiple columns, background blending and `-safe` alignment aren't supported. Classes for interaction, such as `hover:`, and animations have no effect on an image.
- Tailwind resets some default styles, which changes a few [templates](#templates). Draw those with a renderer of their own.

## Options

`satori.Config` is for the renderer:

| Config | |
| --- | --- |
| `Fonts` | The [fonts](#fonts). The first one is the default |
| `Limits` | What an input may use, see [Security](#security) |
| `Remote` | Allows [images](#images) from the network |
| `LoadAdditionalAsset` | Loads [emoji](#emoji) and fonts when a text needs them |
| `Stylesheet` | CSS for all images, such as what [Tailwind](#tailwind) generates |
| `TailwindConfig` | The theme of `tw` classes, like in `tailwind.config.js` |
| `Strict` | Fails on invalid styles, instead of a warning |

`satori.Options` is for one image:

| Option | |
| --- | --- |
| `Width`, `Height` | The size in CSS px. Without one of them, it's the size of the content |
| `Scale` | More pixels for each CSS px in a PNG, e.g. 2 for sharp screens |
| `Background` | A color behind a PNG, which is transparent otherwise |
| `GraphemeImages` | Images for some [emoji](#emoji) or other characters |
| `Debug` | Outlines boxes and text, to find layout problems |
| `OnNode` | Is called with the position and size of each element |
| `TextElements` | Keeps text as `<text>` in an SVG. The viewer then needs the fonts |
| `KeepColors` | Keeps colors like `oklch()` in an SVG, instead of converting them to `rgb()` |
| `UnroundedLayout` | Doesn't snap boxes and text to pixels |
| `ExactPerspective` | Draws 3D perspective exactly. It's slower, and SVGs get larger |
| `Legacy` | Restores defaults of older versions of Satori |

## Command line

```
go install github.com/arkinsta/satori-go/cmd/satori@latest
```

```
satori -o card.png examples/og-card.json
satori -width 800 -height 400 -scale 2 -o card.png page.html
cat page.html | satori -font Inter.ttf -font Inter-Bold.ttf -tailwind - > card.svg
satori -css tailwind.css -o card.png page.html
satori -allow-host images.example.com -o card.png page.html
satori -template event -set title="Harbour Conf" -set date="8 October" -accent "#ff7a59" -o card.png
```

`satori -help` lists the flags. Warnings go to standard error.

## AI agents

[skills/satori-go](skills/satori-go/SKILL.md) teaches coding agents to use satori-go: complete programs, templates, rules, and what goes wrong. In a project that uses satori-go, this copies the skill of the installed version for Claude Code. For other agents, change the folder:

```
mkdir -p .claude/skills && cp -R "$(go list -m -f '{{.Dir}}' github.com/arkinsta/satori-go)/skills/satori-go" .claude/skills/ && chmod -R u+w .claude/skills/satori-go
```

Or add this to the `AGENTS.md` of your project:

```
Images are drawn with github.com/arkinsta/satori-go. Before changing them, read
skills/satori-go/SKILL.md in the folder that this command prints:
go list -m -f '{{.Dir}}' github.com/arkinsta/satori-go
After changing them, render a PNG, fix all warnings, and look at the image.
```

[llms.txt](llms.txt) links to the docs.

## Supported CSS

The defaults are those of CSS, as in Satori since 0.42: `display: block` for a `<div>`, `box-sizing: content-box`, and so on. For templates that were made for older versions, where everything was `flex` and `border-box`, set `Options.Legacy`.

| Group | Supported |
| --- | --- |
| Layout | `display` (block, flex, grid, inline, their `inline-*` forms, flow-root, list-item, contents, none), `position` (also fixed and sticky), `float`, `clear`, `inset`, `z-index`, `width`, `height`, `min-*`, `max-*`, `aspect-ratio`, `box-sizing`, `margin`, `padding`, `overflow`, logical properties |
| Flexbox and grid | `flex-*`, `align-*`, `justify-*`, `place-*`, `gap`, `order`, `grid-template-*`, `grid-auto-*`, `grid-area`, `grid-row`, `grid-column` |
| Text | `font-*`, `line-height`, `letter-spacing`, `word-spacing`, `text-align`, `text-indent`, `text-transform`, `text-decoration-*`, `text-underline-offset`, `text-shadow`, `text-overflow`, `line-clamp`, `text-wrap` (balance, pretty), `white-space`, `word-break`, `overflow-wrap`, `vertical-align`, `tab-size`, `direction`, `writing-mode`, `text-fit`, `-webkit-text-stroke`, `-webkit-text-fill-color` |
| Boxes | `background-*` with several layers, `border-*` (solid, dashed, dotted, double and 3D styles), `border-radius`, `corner-shape`, `outline`, `box-shadow`, `opacity`, `visibility` |
| Images and gradients | `linear-gradient`, `radial-gradient`, `conic-gradient` and their repeating forms, `url()` with PNG, JPEG, GIF, WebP and SVG, `object-fit`, `object-position` |
| Effects | `transform` (2D and 3D), `translate`, `rotate`, `scale`, `perspective`, `transform-origin`, `clip-path`, `mask-*`, `filter`, `backdrop-filter`, `mix-blend-mode`, `isolation` |
| Lists and content | `list-style`, counters, and in stylesheets `::before` and `::after` with `content` |
| Values | `calc()`, `min()`, `max()`, `clamp()` and other math, `var()`, `px`, `%`, `em`, `rem`, `vw`, `vh`, `ch` and others, all CSS color syntax with `color-mix()` and relative colors |
| Stylesheets | Selectors, specificity, `!important`, nesting, `@media`, `@container`, `@supports`, `@layer`, `@property` |

Properties that aren't supported are ignored with a warning. Not supported: tables, animations, multiple columns, scrolling, hyphenation, `@font-face`, `mask-mode`, `subgrid`, and `url()` in `clip-path`. [Satori's documentation](https://github.com/vercel/satori#css) lists smaller differences between it and browsers, which apply here too.

`tw` props take the same classes as in Satori. For the others, such as `rotate-45` or `grid-cols-2`, see [Tailwind](#tailwind).

## Security

satori-go is made for input that you don't control. The tree, the styles, and the HTML or JSON may come from an attacker. The configuration may not: fonts are parsed safely, but `Config` and `Options` are yours.

- **Resources.** Every input is bounded by `Config.Limits`. The defaults:

  | Limit | Default | | Limit | Default |
  | --- | --- | --- | --- | --- |
  | `Timeout` | 15 s | | `MaxImages` | 64 |
  | `MaxInputBytes` | 10 MB | | `MaxImageBytes` | 10 MB each |
  | `MaxDimension` | 16,384 px | | `MaxImagePixels` | 33.5 million each |
  | `MaxPixels` | 16.8 million | | `MaxSVGBytes` | 2 MB each |
  | `MaxNodes` | 5,000 | | `MaxFonts` | 64 |
  | `MaxDepth` | 100 | | `MaxFontBytes` | 40 MB each |
  | `MaxPropsPerNode` | 500 | | `MaxOutputBytes` | 64 MB |
  | `MaxTextLength` | 100,000 bytes | | `MaxRasterMemory` | 512 MB |
  | `MaxStyleBytes` | 2 MB | | `MaxWarnings` | 100 |

  Text that stylesheets add with `content` counts too, and so does the total of inherited styles.

  Lower them for a public endpoint: a card needs far less. Also bound how many renders run at once, because these limits are for each render. With the defaults, inputs made to waste memory took about 500 MB each in tests.
- **Network.** Off by default. Images that aren't allowed are left out with a warning, or fail the render with `Config.Strict`. With `Config.Remote`, only https is allowed, and loopback, private, link-local, carrier-grade NAT and cloud metadata addresses are blocked. The address is checked when connecting, so DNS rebinding doesn't get around it, and again for each redirect. Set `AllowHosts`: without it, anyone who controls the input can make your server send GET requests to any public website.
- **Files.** Nothing in the input can read a local file.
- **Output.** Text and attributes are escaped. Scripts, event handlers, external references, `foreignObject`, animations and entities are removed from embedded and inline SVGs. Serve SVGs that come from untrusted input with `Content-Security-Policy: sandbox` anyway.
- **Isolation.** Layout, text shaping and drawing are Rust compiled to WebAssembly, and run in [wazero](https://wazero.io) with a memory limit and without access to files, the network, the clock or the environment.
- **HTML.** Values must still be escaped when you insert them into HTML. Use `html/template`, or build the tree with `El`.

This was tested with hostile documents, fuzzers for CSS, JSON, HTML, fonts and SVG (a minute each, with more for single parsers), the race detector, and `govulncheck`. It hasn't had an independent security review.

## Performance

This [card](examples/og-card.json), 1200 × 630, on an Apple M1 Pro:

| Image | Time |
| --- | --- |
| SVG | 5 ms; 12 ms with Satori |
| PNG | 210 ms, mostly for drawing; 28 ms per image with 8 at once |
| Simpler cards, as in [examples/server](examples/server) | about 100 ms |

The first render in a process takes about a second longer, to compile the WebAssembly. Keep one `Renderer`, and draw one image at startup if that matters.

### Caching

satori-go doesn't cache the images it draws, so keep them where it suits you: in memory, in a store or on a CDN. `PNG` returns bytes, and `SVG` a string. The same input gives the same image, unless a remote image changed.

| What | How |
| --- | --- |
| The renderer | Make one at startup and share it. It holds the parsed fonts, and is safe for concurrent use |
| HTTP | A `Cache-Control` header lets browsers and CDNs keep images, as in [examples/server](examples/server/main.go) |
| Your own cache | Make the key from all that changes the image: the content, the template, the theme, the size, the scale, and a version that you raise with a new design, new fonts or a new satori-go. Limit its size if visitors choose the text |
| Failed images | A remote image that didn't load is left out with a warning. Don't cache a result that has one for long, or it stays that way |
| Remote images | They're loaded again for each render. Load a logo that you use often once, and pass its bytes |

## Differences from Satori

[How it was compared](docs/internals.md#how-close-it-is-to-satori), with the results.

### Differences on purpose

- An invalid style is ignored with a warning, like in browsers, instead of failing the render. `Config.Strict` restores that. Colors that aren't valid are invalid styles too, while Satori writes them to the SVG.
- Remote images are off by default, and SVG images are sanitized.
- PNGs have smoother pictures than resvg draws by itself: each pixel of a picture that's shown smaller is the average of all that it covers.
- JSX and React components don't exist. Use Go functions that return elements.
- `Config.Stylesheet` and full [Tailwind](#tailwind) are additions.
- A canvas drawn with WebGL isn't supported.
- Error messages have the path of the element, and some have other words.

### Known gaps

- Words are found without a dictionary, unlike in Satori. Chinese, Japanese, Thai, Lao, Khmer and Burmese text can wrap at other places with `word-break: keep-all`. Normal wrapping isn't affected.
- `<canvas>` elements, plugins and functions in Tailwind configs, and TTC font collections aren't supported.
- `Options.TextElements` only applies to SVG.
- Characters that are new in Unicode 16 can be segmented or capitalized differently.

## Development

[docs/internals.md](docs/internals.md) explains how it works and how to test it. Agents and people who change satori-go follow [AGENTS.md](AGENTS.md).

## License

[MPL-2.0](LICENSE), like Satori, because it's derived from it. You can use it in proprietary software; changes to its files must stay under the MPL. Other software in it is listed in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt). Geist is under the [SIL Open Font License](fonts/geist/OFL.txt).
