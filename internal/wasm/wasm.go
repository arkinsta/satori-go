// SPDX-License-Identifier: MPL-2.0

// Package wasm embeds the WebAssembly modules built from wasm/.
package wasm

import _ "embed"

// Layout is Taffy, cssparser, wuff and HarfRust, see wasm/layout. It imports
// only two callbacks.
//
//go:embed layout.wasm
var Layout []byte

// Raster is resvg, see wasm/raster. It has no imports.
//
//go:embed raster.wasm
var Raster []byte
