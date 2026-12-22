# Working on satori-go

These are the rules for changing this repository. **To use satori-go in another project, read [skills/satori-go/SKILL.md](skills/satori-go/SKILL.md) instead.**

satori-go is a Go port of Vercel's Satori 0.67.1. Being the same as Satori is the main requirement: 99% of recorded designs give the same SVG, byte for byte.

## Where things are

| | |
| --- | --- |
| `satori.go`, `element.go` | The public API |
| `internal/engine` | The port. Most files match a TypeScript file of Satori |
| `internal/raster`, `internal/fetch` | Drawing PNGs, and loading remote images safely |
| `internal/wasm` | Compiled Rust. Don't edit; it's built from `wasm/` |
| `templates` | The cards. `list.go` says which fields each one uses |
| `cmd/satori` | The command line |
| `fonts` | Embedded fonts |
| `parity` | Comparison with recordings of the real Satori |
| `docs/internals.md` | How it works, its dependencies, and how close it is to Satori |
| `skills`, `llms.txt` | Docs for agents that use the library |

## Commands

Run these before you say that a change is done:

```
go vet ./...
go test ./...
go test -race ./...
```

- `go test ./parity` compares with Satori. `go run ./parity -run <regexp> -out <folder>` shows the differences as images.
- `go test -run Golden -update .` and `go test ./templates -run Cards -update` rewrite the expected images. Do it only after an intended change, and **look at the new images**. An update that makes a test pass proves nothing.
- After changing the look of templates, run `go run ./examples/banner`.
- The Rust build (`wasm/build.sh`) is only needed after changing `wasm/`.

## Rules

- **Odd output isn't always a bug.** If Satori does the same, keep it, and work around it in the design. The README lists the differences on purpose; add new ones there.
- **All input is hostile**, except for `Config` and `Options`. New work that grows with the input needs a limit, and long loops must stop when the context ends. Escape everything that gets into the SVG.
- **Never panic to callers.** Return an error with the path of the element.
- **Ignored input needs a warning** that says what to do instead.
- **No cgo, and no new dependencies** without a strong reason. New ones go in `THIRD_PARTY_NOTICES.txt`.
- Go files start with `// SPDX-License-Identifier: MPL-2.0`.
- Comments say what the code can't: why, and what would surprise. They're short, in plain English.

## Templates

- They take `templates.Content`. Don't add a type for one template.
- Add new ones to `list.go`, the tests, the README and `skills/satori-go/templates.md`. Tests check that the fields are listed correctly.
- Titles have weight 400 and details 500. Don't use bold.
- Each must look right with a very long title, only a title, right-to-left text, and `Light`, `Dark` and `Solid` themes.
- Designs are original. Don't copy cards, logos or names of others.
