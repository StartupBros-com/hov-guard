#!/usr/bin/env bash
# crush.sh: prints hov-guard.sh, which is hov-guard in Crush. Crush takes nothing of a
# repository but the .sh files at its root and runs each one when it starts, so the parts of the
# plugin that it needs are packed into this one. prepare.sh writes it, and check.sh compares.
set -euo pipefail
cd "$(dirname "$0")/.."
# Two of them can start at once, so each writes a file of its own and moves it into place. VERSION
# is the last, and says that the others are there.
packed() { printf "cat >\"\$at/%s.\$\$\" <<'END_OF_FILE' && mv -f \"\$at/%s.\$\$\" \"\$at/%s\" || return 1\n" "$1" "$1" "$1"; cat "plugin/$1"; echo END_OF_FILE; }
cat <<'HEAD'
# hov-guard in Crush: crush plugin install StartupBros-com/hov-guard
# Made by release/crush.sh from plugin/hooks: change it there. Crush runs this when it starts.
hov_guard() {
  local data="${XDG_DATA_HOME:-$HOME/.local/share}/hov-guard" system machine had=
  local at="$data/crush"
HEAD
echo "  local version=$(cat plugin/VERSION)"
cat <<'BODY'
  [ ! -r "$at/VERSION" ] || read -r had <"$at/VERSION"
  if [ "$had" != "$version" ]; then
    mkdir -p "$at/hooks" && unpack "$at" || {
      [ -f "$at/hooks/run.sh" ] || { echo "hov-guard is not checking commands: it could not write to $at" >&2; return 0; }
      echo "hov-guard could not update: it could not write to $at. The version from before goes on working" >&2
    }
  fi
  local run="sh '${at//\'/\'\\\'\'}/hooks/run.sh'"
  hook add PreToolUse --name hov-guard --matcher '^bash$' --command "$run --hook crush" --timeout 30 --on-error deny
  hook add PostToolUse --name hov-guard --matcher '^(bash|edit|multiedit|write)$' --command "$run --after crush" --timeout 30
  hook add PostToolUseFailure --name hov-guard --matcher '^bash$' --command "$run --after crush" --timeout 30
  hook add SessionStart --name hov-guard --command "$run --session-start crush" --timeout 60
  # What a script calls is checked too: rm, git, terraform and the like are looked up in our folder first.
  system=$(uname -s | tr A-Z a-z) machine=$(uname -m)
  case $machine in x86_64) machine=amd64 ;; aarch64) machine=arm64 ;; esac
  [ "${HOV_GUARD_RM-}" = off ] || export PATH="$data/sessions/shared-$system-$machine/bin:$PATH"
}
unpack() {
  local at="$1"
BODY
packed hooks/run.sh
packed hooks/programs.sha256
packed VERSION
cat <<'TAIL'
}
hov_guard
unset -f hov_guard unpack
TAIL
