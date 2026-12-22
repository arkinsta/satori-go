# satori-go

[![CI](https://github.com/arkinsta/satori-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/arkinsta/satori-go/actions/workflows/ci.yml?query=branch%3Amain)

![satori-go by arkinsta: beautiful images, straight from Go](examples/output/banner.png)

HTML and CSS to SVG and PNG images in Go, without Node.js, a browser or cgo. It's a port of Vercel's [Satori](https://github.com/vercel/satori), made for Open Graph cards and other images that a server generates.

- Flexbox, grid, block and inline layout, with the same layout and text-shaping engines as Satori 0.67
- Gradients, shadows, borders, transforms, masks, clip paths, filters, inline SVG, emoji, right-to-left text
- Input as Go values, JSON (`{type, props}`), or HTML with stylesheets; styles as CSS or Tailwind classes
- Made for untrusted input: limits on everything, no network by default, sanitized output
- Warnings that explain what was ignored, e.g. `The CSS property "font-szie" isn't supported, so it's ignored. Did you mean "font-size"?`

## Install

```
go get github.com/arkinsta/satori-go
go install github.com/arkinsta/satori-go/cmd/satori@latest
```

It needs Go 1.26. Older versions of Go, from 1.21, download it automatically.

## Use

```go
r, err := satori.New(satori.Config{Fonts: geist.Fonts()}) // once; it's safe for concurrent use
if err != nil {
	return err
}
png, err := r.PNG(ctx, satori.El("div", satori.Props{
	"style": satori.CSS("display: flex; width: 100%; height: 100%; font-size: 64px; background: white"),
}, "Hello, world"), satori.Options{Width: 1200, Height: 630})
```

`geist.Fonts()` is from `github.com/arkinsta/satori-go/fonts/geist`, which embeds a default typeface. Use your own with `satori.Font{Data: data}`; the name, weight and style are read from the file. TTF, OTF, WOFF and WOFF2 work, also variable fonts.

| | |
| --- | --- |
| `r.PNG`, `r.RenderPNG`, `r.Image` | Draw a PNG, also with the warnings, or an `image.Image` |
| `r.SVG` | Draw an SVG |
| `satori.El`, `satori.Fragment` | Build a tree. Styles are `satori.CSS("...")` or `satori.Style{"fontSize": 20}` |
| `r.ParseJSON` | Parse `{"type": "div", "props": {"style": {...}, "children": [...]}}` |
| `r.ParseHTML` | Parse HTML with inline styles, `<style>` elements and `tw` attributes |
| `Config.LoadAdditionalAsset` | Load emoji images and fonts for other languages when a text needs them |
| `Config.Remote` | Allow images from the network |
| `Config.Strict` | Fail on invalid styles, like Satori does by default |
| `Options.Scale` | More pixels per CSS px for PNG images |
| `Options.OnNode` | The position and size of every element |

Errors of an element are a `*satori.NodeError` with its path, such as `div > p[1]`. Inputs over a limit return a `*satori.LimitError`. An `*satori.InternalError` is a bug, and is returned instead of a panic.

Complete programs are in [examples](examples).

## Templates

The [templates](templates) package has 24 ready-made cards. Draw them at 1200 × 630, and use `Options.Scale` for more pixels:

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

- They all take the same `templates.Content`, and use the fields they have a place for. `templates.All()` lists them with their fields. Only the title is needed.
- Each has its own colors. Change them with `Theme`: `templates.Light`, `templates.Dark`, or `templates.Solid("#4338ca")` for a theme from one color. `Accent` is the color of your brand.
- Long titles get smaller, then end with an ellipsis. Cards are mirrored for right-to-left scripts, which need a font of yours.
- For `Code`, add the font of `fonts/geistmono` to the renderer, and set `CodeFont: "Geist Mono"`.
- The designs may change between versions before 1.0. To keep one as it is, copy its code.

## Command line

```
satori -o card.png examples/og-card.json
satori -width 800 -height 400 -scale 2 -o card.png page.html
cat page.html | satori -font Inter.ttf -font Inter-Bold.ttf -tailwind - > card.svg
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

[llms.txt](llms.txt) links to the docs. Agents that change satori-go itself follow [AGENTS.md](AGENTS.md).

## Supported CSS

The defaults are those of CSS, as in Satori since 0.42: `display: block` for a `<div>`, `box-sizing: content-box`, and so on. For templates that were made for older versions, where everything was `flex` and `border-box`, set `Options.Legacy`.

| | |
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

`tw` props take the same classes as in Satori, a subset of Tailwind 3 that covers spacing, sizes, flexbox, typography, colors, borders, radius, shadows and opacity. Others, such as `rotate-45` or `grid-cols-2`, are ignored with a warning.

## Security

The tree, the styles, and the HTML or JSON may come from an attacker. The configuration may not: fonts are parsed safely, but `Config` and `Options` are yours.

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

## How close it is to Satori

Version 0.67.1 of Satori was recorded on 2,011 inputs: its own tests, 35 sections of real websites, Tailwind classes, example cards and random designs. satori-go was compared with that, with both SVGs drawn by the same rasterizer:

| | Fixtures | |
| --- | --- | --- |
| The same SVG, byte for byte | 1,995 | 99.2% |
| Only rounding errors in the last digits | 12 | 0.6% |
| At most 0.05% of the pixels differ | 1 | |
| Visible difference | 1 | Chinese with `word-break: keep-all`, see below |
| Other error behavior | 2 | Satori crashes on `tw="leading-6"`, and draws an invalid color; both on purpose |

Of 6,000 more random designs, 5,867 were the same, 131 had rounding errors, and 2 differed in at most 0.05% of the pixels. The results are the same on arm64 and amd64 (amd64 was tested with Rosetta).

This compares with Satori, not with browsers. [parity](parity) has the tool and 1,607 of the fixtures, which `go test` checks.

### Differences on purpose

- An invalid style is ignored with a warning, like in browsers, instead of failing the render. `Config.Strict` restores that. Colors that aren't valid are invalid styles too, while Satori writes them to the SVG.
- Remote images are off by default, and SVG images are sanitized.
- JSX and React components don't exist. Use Go functions that return elements.
- A canvas drawn with WebGL isn't supported.
- Error messages have the path of the element, and some have other words.

### Known gaps

- Words are found without a dictionary, unlike in Node.js. Chinese, Japanese, Thai, Lao, Khmer and Burmese text can wrap at other places with `word-break: keep-all`. Normal wrapping isn't affected.
- `<canvas>` elements, plugins and functions in Tailwind configs, and TTC font collections aren't supported.
- `Options.TextElements` only applies to SVG.
- Characters that are new in Unicode 16 can be segmented or capitalized differently.

## Performance

This [card](examples/og-card.json), 1200 × 630, on an Apple M1 Pro:

| | |
| --- | --- |
| SVG | 5 ms (Satori in Node.js: 12 ms) |
| PNG | 210 ms, mostly for drawing; 28 ms per image with 8 at once |
| Simpler cards, as in [examples/server](examples/server) | about 100 ms |

The first render in a process takes about a second longer, to compile the WebAssembly. Keep one `Renderer`, and draw one image at startup if that matters.

### Caching

satori-go doesn't cache the images it draws, so keep them where it suits you: in memory, in a store or on a CDN. `PNG` returns bytes, and `SVG` a string. The same input gives the same image, unless a remote image changed.

- **Renderer.** Make one at startup and share it. It holds the parsed fonts, and is safe for concurrent use.
- **HTTP.** A `Cache-Control` header lets browsers and CDNs keep images, as in [examples/server](examples/server/main.go).
- **Your own cache.** Make the key from all that changes the image: the content, the template, the theme, the size, the scale, and a version that you raise with a new design, new fonts or a new satori-go. Limit the size of the cache if visitors choose the text.
- **Failed images.** A remote image that didn't load is left out with a warning. Don't cache a result that has one for long, or it stays that way.
- **Remote images.** They're loaded again for each render. Load a logo that you use often once, and pass its bytes as the image.

## Design

A render goes through the same steps as in Satori. `internal/engine` has a Go file for most of its TypeScript files, so that changes there can be ported.

1. `Prepare` checks the limits and gives each element its path.
2. Styles are resolved: stylesheets, Tailwind, shorthands, inheritance and units.
3. [Taffy](https://github.com/DioxusLabs/taffy) computes the layout, and calls back to measure text.
4. Each box and line of text becomes SVG. Text is drawn as the outlines of its glyphs.
5. [resvg](https://github.com/linebender/resvg) draws the SVG.

Dependencies, and why:

| | |
| --- | --- |
| Taffy with Satori's patches, [HarfRust](https://github.com/harfbuzz/harfrust), cssparser and wuff, in `internal/wasm/layout.wasm` | Satori itself uses these. The same code gives the same layout, and Go has no library with grid, block and flexbox layout |
| [resvg](https://github.com/linebender/resvg), in `internal/wasm/raster.wasm` | Satori's own tests use it. There's no Go library for all of the SVG it needs, such as filters and masks |
| [wazero](https://github.com/tetratelabs/wazero) | Runs WebAssembly without cgo |
| [golang.org/x/net/html](https://pkg.go.dev/golang.org/x/net/html) | Parses HTML like browsers do |
| [uniseg](https://github.com/rivo/uniseg) | Finds graphemes and words |

Existing ports were considered first. [ogre](https://github.com/Macawls/ogre) is the most complete one. It has its own flexbox layout and rasterizer, and at version 3.4.1 it doesn't take Satori's JSON, a context or resource limits, and fetches any URL in the input, including private addresses.

Version 1.12.0 of wazero has a bug on amd64 that gave boxes the wrong size. The build of the modules works around it, see [wasm/fixselect](wasm/fixselect/main.go).

## Development

```
go test ./...
go test -run Golden -update .          # after an intended change; look at examples/output
go run ./parity                        # compare with Satori, see parity/README.md
GOARCH=amd64 go test ./...             # on a Mac with Apple silicon; compiled WebAssembly differs
go test -fuzz FuzzCSS -fuzztime 60s .  # also FuzzJSON, FuzzHTML, FuzzFont and FuzzSVGImage
./wasm/build.sh                        # after changing wasm/; needs Rust
```

## License

[MPL-2.0](LICENSE), like Satori, because it's derived from it. You can use it in proprietary software; changes to its files must stay under the MPL. Other software in it is listed in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt). Geist is under the [SIL Open Font License](fonts/geist/OFL.txt).
