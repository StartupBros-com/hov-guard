#!/usr/bin/env bash
# build.sh <outdir>: puts together hov-guard as Anthropic's plugin directory lists
# it. That edition is for Claude Code alone, carries its programs where the plugin in
# plugin/ downloads them, and never approves or changes a command. The programs are built from
# this checkout. To submit it, check out the tag of a release first.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
plugin=$(cd "$here/../plugin" && pwd)
mkdir "$1" && out=$(cd "$1" && pwd)
mkdir "$out/.claude-plugin" "$out/hooks" "$out/programs"
bash "$here/../release/build.sh" "$out/programs"
gzip -9n "$out/programs"/hov-guard-*
cp "$plugin/LICENSE" "$plugin/VERSION" "$here/README.md" "$out/"
cp "$plugin/.claude-plugin/icon.png" "$out/.claude-plugin/"
cp "$here/hooks.json" "$here/run.sh" "$out/hooks/"
chmod 755 "$out/hooks/run.sh"
# Claude Code finds hooks/hooks.json by itself, and the other agents are not served here.
jq 'del(.hooks) | .keywords -= ["codex", "omp", "antigravity"]' \
  "$plugin/.claude-plugin/plugin.json" >"$out/.claude-plugin/plugin.json"
