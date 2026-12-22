# How satori-go works

For people who change satori-go, or want to know what it's made of. To use it, read the [README](../README.md).

## Steps of a render

A render goes through the same steps as in Satori. `internal/engine` has a Go file for most of its TypeScript files, so that changes there can be ported.

1. `Prepare` checks the limits and gives each element its path.
2. Styles are resolved: stylesheets, Tailwind, shorthands, inheritance and units.
3. [Taffy](https://github.com/DioxusLabs/taffy) computes the layout, and calls back to measure text.
4. Each box and line of text becomes SVG. Text is drawn as the outlines of its glyphs.
5. [resvg](https://github.com/linebender/resvg) draws the SVG.

## Dependencies

| | |
| --- | --- |
| Taffy with Satori's patches, [HarfRust](https://github.com/harfbuzz/harfrust), cssparser and wuff, in `internal/wasm/layout.wasm` | Satori itself uses these. The same code gives the same layout, and Go has no library with grid, block and flexbox layout |
| [resvg](https://github.com/linebender/resvg) with [a patch](../wasm/raster/patches), in `internal/wasm/raster.wasm` | Satori's own tests use it. There's no Go library for all of the SVG it needs, such as filters and masks |
| [wazero](https://github.com/tetratelabs/wazero) | Runs WebAssembly without cgo |
| [golang.org/x/net/html](https://pkg.go.dev/golang.org/x/net/html) | Parses HTML like browsers do |
| [uniseg](https://github.com/rivo/uniseg) | Finds graphemes and words |

Version 1.12.0 of wazero has a bug on amd64 that gave boxes the wrong size. The build of the modules works around it, see [wasm/fixselect](../wasm/fixselect/main.go).

## Other ports

Existing ports were considered first. [ogre](https://github.com/Macawls/ogre) is the most complete one. It has its own flexbox layout and rasterizer, and at version 3.4.1 it doesn't take Satori's JSON, a context or resource limits, and fetches any URL in the input, including private addresses.

## How close it is to Satori

Version 0.67.1 of Satori was recorded on 2,011 inputs: its own tests, 35 sections of real websites, Tailwind classes, example cards and random designs. satori-go was compared with that, with both SVGs drawn by the same rasterizer:

| | Fixtures | |
| --- | --- | --- |
| The same SVG, byte for byte | 1,995 | 99.2% |
| Only rounding errors in the last digits | 12 | 0.6% |
| At most 0.05% of the pixels differ | 1 | |
| Visible difference | 1 | Chinese with `word-break: keep-all` |
| Other error behavior | 2 | Satori crashes on `tw="leading-6"`, and draws an invalid color; both are [on purpose](../README.md#differences-on-purpose) |

Of 6,000 more random designs, 5,867 were the same, 131 had rounding errors, and 2 differed in at most 0.05% of the pixels. The results are the same on arm64 and amd64 (amd64 was tested with Rosetta).

This compares with Satori, not with browsers. [parity](../parity) has the tool and 1,607 of the fixtures, which `go test` checks.

## Testing

```
go test ./...
go test -run Golden -update .          # after an intended change; look at examples/output
go run ./parity                        # compare with Satori, see parity/README.md
GOARCH=amd64 go test ./...             # on a Mac with Apple silicon; compiled WebAssembly differs
go test -fuzz FuzzCSS -fuzztime 60s .  # also FuzzJSON, FuzzHTML, FuzzFont and FuzzSVGImage
./wasm/build.sh                        # after changing wasm/; needs Rust
```
