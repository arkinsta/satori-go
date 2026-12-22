#!/bin/sh
# Rebuilds internal/wasm/*.wasm. Only needed after changing wasm/; the binaries
# are committed, so using or building satori-go doesn't need Rust.
# Needs: cargo with the wasm32-unknown-unknown target, go, curl, tar, patch, and
# Binaryen (wasm-opt, wasm-dis and wasm-as).
set -eu
cd "$(dirname "$0")"
rm -rf vendor && mkdir vendor
# Unpacks a crate, and applies our patches to it.
vendor() { # name version sha256 module
  mkdir "vendor/$1"
  curl -sSfL -o "vendor/$1.crate" "https://static.crates.io/crates/$1/$1-$2.crate"
  echo "$3  vendor/$1.crate" | shasum -a 256 -c - >/dev/null
  tar -xzf "vendor/$1.crate" -C "vendor/$1" --strip-components=1
  for p in "$4"/patches/*.patch; do patch -s -p1 -d "vendor/$1" < "$p"; done
}
vendor taffy 0.14.0 639627c87f43b9181c811f40a6296409e093a17bc761214cba3c15df74f86b99 layout
vendor resvg 0.51.0 30b1d5d388d99fc4d575e4bb7c649638990e4468b1f4ac17ac6a92f974f96851 raster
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
