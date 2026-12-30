#!/usr/bin/env bash
# publish.sh: publishes the version in plugin/VERSION if it is not released yet, then moves
# the branch `stable` to it, which every install follows. In that order nobody gets a version
# whose programs cannot be downloaded. CI runs it on main; it can be run again.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat plugin/VERSION) tag=v$(cat plugin/VERSION)
found=0
git ls-remote --exit-code --heads origin stable >/dev/null || found=$?
[ "$found" = 0 ] || [ "$found" = 2 ] || exit 1 # 2: there is no such branch yet
if [ "$found" = 0 ]; then
  git fetch -q origin stable
  now=$(git show FETCH_HEAD:plugin/VERSION)
  [ "$(printf '%s\n' "$now" "$version" | sort -V | tail -n 1)" = "$version" ] || {
    echo "stable is at $now already, and $version is lower." >&2
    exit 1
  }
fi
draft=$(gh release view "$tag" --json isDraft --jq .isDraft 2>/dev/null) || draft=none
if [ "$draft" != false ]; then
  out=$(mktemp -d) || exit 1
  trap 'rm -rf "${out:?}"' EXIT
  bash release/check.sh "$out"
  [ "$draft" != true ] || gh release delete "$tag" --yes # an upload that was cut off left it
  gh release create "$tag" --target "$(git rev-parse HEAD)" --title "hov-guard $version" \
    --notes-file "docs/release-notes/$tag.md" "$out"/hov-guard-*.gz
  git fetch -q origin "refs/tags/$tag:refs/tags/$tag"
fi
git push origin "refs/tags/$tag^{commit}:refs/heads/stable"
