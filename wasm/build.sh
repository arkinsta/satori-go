#!/bin/sh
# Rebuilds internal/wasm/*.wasm. Only needed after changing wasm/; the binaries
# are committed, so using or building satori-go doesn't need Rust.
# Needs: cargo with the wasm32-unknown-unknown target, go, curl, tar, patch, and
# Binaryen (wasm-opt, wasm-dis and wasm-as).
set -eu
cd "$(dirname "$0")"
TAFFY=0.14.0
TAFFY_SHA256=${TAFFY_SHA256:-639627c87f43b9181c811f40a6296409e093a17bc761214cba3c15df74f86b99}
rm -rf vendor && mkdir -p vendor/taffy
curl -sSfL -o vendor/taffy.crate "https://static.crates.io/crates/taffy/taffy-$TAFFY.crate"
echo "$TAFFY_SHA256  vendor/taffy.crate" | shasum -a 256 -c - >/dev/null
tar -xzf vendor/taffy.crate -C vendor/taffy --strip-components=1
for p in layout/patches/*.patch; do patch -s -p1 -d vendor/taffy < "$p"; done
FLAGS="--remap-path-prefix=$(pwd)=. --remap-path-prefix=${CARGO_HOME:-$HOME/.cargo}=cargo"
for m in layout raster; do
  # Drawing is several times faster with SIMD. Layout wouldn't use it.
  if [ $m = raster ]; then FLAGS="$FLAGS -C target-feature=+simd128"; fi
  RUSTFLAGS=$FLAGS cargo build --release --target wasm32-unknown-unknown --target-dir target/$m -p satori-go-$m
  src=target/$m/wasm32-unknown-unknown/release/satori_go_$m.wasm
  features="--enable-bulk-memory --enable-nontrapping-float-to-int --enable-sign-ext --enable-mutable-globals --enable-multivalue --enable-reference-types --enable-simd"
  # shellcheck disable=SC2086
  wasm-opt "$src" -O3 $features --strip-debug --strip-producers -o target/$m.wasm
  # Works around a bug of wazero on amd64, see fixselect/main.go.
  wasm-dis $features target/$m.wasm | go run ./fixselect > target/$m.wat
  wasm-as $features target/$m.wat -o ../internal/wasm/$m.wasm
done
ls -l ../internal/wasm/*.wasm
