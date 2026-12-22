# Comparing with Satori

`go run ./parity` renders fixtures that were recorded from the real Satori, and compares. It needs no Node.js.

For each fixture it reports the first of these that applies:

- **identical**: the SVG is the same, byte for byte
- **rounding**: the SVG has the same structure, and its numbers differ by a rounding error
- **pixels**: both SVGs are drawn with the same rasterizer, and the share of pixels that visibly differ is measured
- **failed**: one of the two returned an error and the other didn't

Useful flags: `-run <regexp>` for some fixtures, `-out <folder>` for side-by-side images of the differences, `-json <file>` for all results, `-min 0.99` to fail below a share.

## Recording fixtures

Only needed for a new version of Satori. The library itself never needs Node.js.

```
cd parity && npm install --legacy-peer-deps
git clone https://github.com/vercel/satori /tmp/satori   # the tests, at the tag of the version in package.json
export SATORI_DIR=/tmp/satori EXAMPLES_DIR=$PWD/../examples SATORI_CAPTURE_DIR=/tmp/corpus
npx vitest run --config capture/vitest.config.mjs --root $SATORI_DIR   # Satori's own tests
node --experimental-strip-types capture/websites.ts                    # its website sections
node capture/extra.mjs                                                 # Tailwind, cards, random trees
cd .. && go run ./parity -corpus /tmp/corpus -fonts /tmp/corpus/fonts
```

The committed `corpus.jsonl.gz` is a subset: `-pack parity/corpus.jsonl.gz -skip <regexp>` leaves out designs of other websites, fonts without a clear license, and large fixtures. `go test ./parity` checks that it still matches.

`capture/recorder.mjs` replaces the import of Satori in its tests, calls the published package, and saves the input, the loaded assets and the output.
