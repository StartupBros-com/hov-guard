#!/usr/bin/env bash
# prepare.sh <version>: makes this checkout the one that version is released from. It writes
# the version and the hashes of the five programs into the plugin. Write what is new to
# docs/release-notes/v<version>.md first, and commit everything in one pull request: CI
# publishes the release when that lands on main.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: prepare.sh <version>}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "not a version: $version" >&2; exit 2; }
[ -s "docs/release-notes/v$version.md" ] || { echo "Write docs/release-notes/v$version.md first." >&2; exit 1; }
out=$(mktemp -d) || exit 1
trap 'rm -rf "${out:?}"' EXIT
bash release/build.sh "$out"
echo "$version" >plugin/VERSION
for file in plugin/.claude-plugin/plugin.json plugin/.muse-plugin/plugin.json gemini-extension.json package.json; do
  manifest=$(jq --arg v "$version" '.version = $v' "$file")
  printf '%s\n' "$manifest" >"$file"
done
# VS Code finds an update only when the marketplace names a version. It and Copilot CLI read this file first.
jq --arg v "$version" '.plugins[0].version = $v' .claude-plugin/marketplace.json >.github/plugin/marketplace.json
yaml=$(sed "s/^version: .*/version: \"$version\"/" plugin/plugin.yaml)
printf '%s\n' "$yaml" >plugin/plugin.yaml
{ echo '# Built by release/build.sh. CI builds them again before it publishes them.'; cat "$out/SHA256SUMS"; } >plugin/hooks/programs.sha256
bash release/crush.sh >hov-guard.sh
bash release/check.sh
