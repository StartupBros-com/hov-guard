#!/usr/bin/env bash
# publish.sh: publishes the version in plugin/VERSION if it is not released yet, then moves
# the branch `stable` to it, which every install follows. In that order nobody gets a version
# whose programs cannot be downloaded. CI runs it on main; it can be run again.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat plugin/VERSION) tag=v$(cat plugin/VERSION)
if ! gh release view "$tag" >/dev/null 2>&1; then
  out=$(mktemp -d) || exit 1
  trap 'rm -rf "${out:?}"' EXIT
  bash release/check.sh "$out"
  gh release create "$tag" --target "$(git rev-parse HEAD)" --title "hov-guard $version" \
    --notes-file "docs/release-notes/$tag.md" "$out"/hov-guard-*.gz
  git fetch -q origin "refs/tags/$tag:refs/tags/$tag"
fi
git push origin "refs/tags/$tag^{commit}:refs/heads/stable"
