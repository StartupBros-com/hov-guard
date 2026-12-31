#!/usr/bin/env bash
# build.sh <outdir>: builds the computer that runs in the browser on houseofvibe.ai/hov-guard,
# with the hov-guard of this checkout on it. Needs Docker, Go, Node and zstd.
set -euo pipefail
out=$(mkdir -p "$1" && cd "$1" && pwd)
cd "$(dirname "$0")"
alpine=i386/alpine:3.23
bios=https://raw.githubusercontent.com/copy/v86/d7a5364d4c760cd9f758a3b5fe6654180f3c1e80/bios
[ -d node_modules ] || npm install --no-audit --no-fund --silent
(cd .. && CGO_ENABLED=0 GOOS=linux GOARCH=386 go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$out/hov-guard" ./cmd/hov-guard)
(cd .. && GOOS=js GOARCH=wasm go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$out/checker.wasm" ./cmd/hov-guard)
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/"
for name in seabios.bin vgabios.bin; do [ -s "$out/$name" ] || curl -fsSL -o "$out/$name" "$bios/$name"; done
docker run --rm -e OWNER="$(id -u):$(id -g)" -v "$PWD:/machine:ro" -v "$out/hov-guard:/hov-guard:ro" -v "$out:/out" "$alpine" sh /machine/image.sh
node save.mjs "$out"
zstd -q -f --ultra -22 -T0 "$out/machine.bin" -o "$out/machine.bin.zst"
ls -l "$out" | awk 'NR > 1 {print $5, $9}'
