#!/usr/bin/env bash
# sources.sh <outdir of build.sh>: puts the source code of everything in the machine that isn't
# ours into machine-sources.tar: Alpine's recipe and patches for each package and the files they
# start from, and the same for the BIOS and the emulator. Needs Docker. About 200 MB.
set -euo pipefail
out=$(cd "$1" && pwd)
docker run --rm -i -e OWNER="$(id -u):$(id -g)" -v "$out:/out" alpine:3.23 sh -s <<'IN'
set -e
apk add -q abuild curl
# Files that have left the place their recipe names are still in the archive Alpine built from.
export DISTFILES_MIRROR=https://distfiles.alpinelinux.org/distfiles/v3.23
mkdir -p /sources
cd /sources
while read -r origin version commit; do
  curl -fsSL "https://gitlab.alpinelinux.org/alpine/aports/-/archive/$commit/a.tar.gz?path=main/$origin" | tar xz
  mv "aports-$commit-main-$origin/main/$origin" "$origin-$version" 2>/dev/null || mv a*/main/"$origin" "$origin-$version"
  rm -rf aports-* a-*
  (cd "$origin-$version" && SRCDEST=$PWD abuild -F fetch verify >/dev/null 2>/tmp/log) || { cat /tmp/log; exit 1; }
  echo "$origin $version"
done </out/packages.txt
curl -fsSL -o v86-0.5.530.tar.gz https://github.com/copy/v86/archive/d7a5364d4c760cd9f758a3b5fe6654180f3c1e80.tar.gz
curl -fsSL -o seabios-1.16.2.tar.gz https://github.com/coreboot/seabios/archive/refs/tags/rel-1.16.2.tar.gz
cp /out/packages.txt .
tar cf /out/machine-sources.tar -C / sources
chown "$OWNER" /out/machine-sources.tar
IN
ls -l "$out/machine-sources.tar"
