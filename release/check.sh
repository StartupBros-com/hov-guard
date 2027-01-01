#!/usr/bin/env bash
# check.sh [<outdir>]: is what the plugin says of its version true? With a folder, the five
# programs of an unreleased version are left there, packed, for the release to carry.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat plugin/VERSION)
for file in plugin/.claude-plugin/plugin.json plugin/.muse-plugin/plugin.json gemini-extension.json package.json; do
  manifest=$(jq -r .version "$file")
  [ "$manifest" = "$version" ] || { echo "plugin/VERSION says $version and $file $manifest. Run release/prepare.sh." >&2; exit 1; }
done

grep -qx "version: \"$version\"" plugin/plugin.yaml || { echo "plugin/plugin.yaml has another version than plugin/VERSION, $version. Run release/prepare.sh." >&2; exit 1; }

jq --arg v "$version" '.plugins[0].version = $v' .claude-plugin/marketplace.json | cmp -s - .github/plugin/marketplace.json || { echo ".github/plugin/marketplace.json is not .claude-plugin/marketplace.json with the version $version. Run: jq --arg v $version '.plugins[0].version = \$v' .claude-plugin/marketplace.json >.github/plugin/marketplace.json" >&2; exit 1; }

bash release/crush.sh | cmp -s - hov-guard.sh || { echo "hov-guard.sh is not what release/crush.sh makes. Run: bash release/crush.sh >hov-guard.sh" >&2; exit 1; }

if git rev-parse -q --verify "refs/tags/v$version" >/dev/null; then
  # Released. The sources may be ahead of it, but the hashes are the ones of its programs.
  git diff --quiet "v$version" -- plugin/hooks/programs.sha256 || {
    echo "The hashes changed and the version did not: $version is released. Run release/prepare.sh with the next one." >&2
    exit 1
  }
  [ -n "${1-}" ] || { echo "ok   $version is released, and nothing here changes it" && exit; }
fi

[ -s "docs/release-notes/v$version.md" ] || { echo "docs/release-notes/v$version.md is missing." >&2; exit 1; }
work=$(mktemp -d) || exit 1
trap 'rm -rf "${work:?}"' EXIT
bash release/build.sh "$work"
diff <(grep -v '^#' plugin/hooks/programs.sha256) "$work/SHA256SUMS" || {
  echo "The sources make other programs than the plugin names. Run release/prepare.sh $version again." >&2
  exit 1
}
echo "ok   the sources make the programs that $version names"
[ -z "${1-}" ] || { gzip -9n "$work"/hov-guard-* && cp "$work"/hov-guard-*.gz "$1"; }
