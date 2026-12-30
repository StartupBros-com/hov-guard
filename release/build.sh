#!/usr/bin/env bash
# build.sh <outdir>: builds the plugin's five programs from this checkout, with a file
# SHA256SUMS beside them. The same sources give the same bytes on any machine.
set -euo pipefail
out=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
export CGO_ENABLED=0 GOTOOLCHAIN=go1.27.3 GOFLAGS=-mod=readonly GOAMD64=v1 GOARM64=v8.0 GOEXPERIMENT='' GOWORK=off
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  GOOS=${target%/*} GOARCH=${target#*/} go build -trimpath -buildvcs=false -ldflags='-s -w' \
    -o "$out/hov-guard-${target%/*}-${target#*/}" ./cmd/hov-guard
done
cd "$out"
for program in hov-guard-*; do
  printf '%s  %s\n' "$( (sha256sum "$program" 2>/dev/null || shasum -a 256 "$program") | cut -d' ' -f1)" "$program"
done >SHA256SUMS
