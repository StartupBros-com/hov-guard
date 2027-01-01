# hov-guard in Crush: crush plugin install StartupBros-com/hov-guard
# Made by release/crush.sh from plugin/hooks: change it there. Crush runs this when it starts.
hov_guard() {
  local data="${XDG_DATA_HOME:-$HOME/.local/share}/hov-guard" system machine had=
  local at="$data/crush"
  local version=0.1.37
  [ ! -r "$at/VERSION" ] || read -r had <"$at/VERSION"
  if [ "$had" != "$version" ]; then
    mkdir -p "$at/hooks" && unpack "$at" || {
      [ -f "$at/VERSION" ] || { echo "hov-guard is not checking commands: it could not write to $at" >&2; return 0; }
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
cat >"$at/hooks/run.sh.$$" <<'END_OF_FILE' && mv -f "$at/hooks/run.sh.$$" "$at/hooks/run.sh" || return 1
#!/bin/sh
# Hands a hook event to hov-guard's program. The program is not in the plugin: the first
# session after an install or an update downloads the one for this system from the
# plugin's release and checks it against the hash in programs.sha256.
# --after is the hook after a command: it tells what the command took, and never downloads.
# A second word names the agent, for the ones that do not run the hooks of Claude Code, or the
# PowerShell tool.
if [ "${2-}" = posit ]; then
  # Posit Assistant leaves out a hook with a field it does not know (onFailure), so it has its own.
  # What another agent runs here is not for it.
  case ${CLAUDE_PLUGIN_DATA-} in *[/\\].posit[/\\]*) ;; *) cat >/dev/null; exit 0 ;; esac
fi
# Reasonix runs the hooks of Claude Code and names no data folder. One that is set comes from an
# agent that it was started in.
if [ -n "${REASONIX_PLUGIN_ROOT-}" ] && [ "$REASONIX_PLUGIN_ROOT" = "${CLAUDE_PLUGIN_ROOT-}" ]; then
  unset REASONIX_PLUGIN_ROOT # or this script, which starts itself below, would end up here each time
  set -- "$1" reasonix
fi
case ${2-}:${CLAUDE_PLUGIN_DATA-} in : | powershell:)
  # VS Code's own agent runs the hooks of a plugin that is installed in Copilot CLI, and names no
  # data folder. It runs every hook for every tool, so what is not for this one goes.
  export CLAUDE_PLUGIN_DATA="${XDG_DATA_HOME:-$HOME/.local/share}/hov-guard"
  if [ "$1" = --hook ]; then
    input=$(cat)
    case ${2-}:$input in
      :*'"tool_name":"run_in_terminal"'* | :*'"tool_name":"send_to_terminal"'* | :*'"tool_name":"create_and_run_task"'* | :*'"tool_name":"apply_patch"'*) set -- "$1" vscode ;;
      :*'"tool_name":"Bash"'* | :*'"tool_name": "Bash"'* | powershell:*'"tool_name":"PowerShell"'*) ;;
      *) exit 0 ;;
    esac
    printf '%s' "$input" | sh "$0" "$@"
    exit
  fi
  set -- "$1" vscode
  ;;
esac
vscode="in VS Code's Command Palette, choose Chat: Open Customizations, then Plugins, hov-guard, Disable Globally"
posit='press Ctrl+G in Posit Assistant and disable hov-guard'
if [ "${2-}" = agy ]; then
  # agy lets a command through when its hook fails, so this always answers. It names no data
  # folder; one that is set comes from another agent that agy was started in.
  unset PLUGIN_DATA
  export HOV_GUARD_AGENT=agy CLAUDE_PLUGIN_DATA="${XDG_DATA_HOME:-$HOME/.local/share}/hov-guard"
  if answer=$(sh "$0" "$1"); then
    [ -n "$answer" ] || answer='{}'
    printf '%s\n' "$answer"
  elif [ "$1" = --hook ]; then
    echo '{"decision": "deny", "reason": "hov-guard could not check this command: the check itself failed. Tell the user. To turn the guard off: agy plugin disable hov-guard"}'
  else
    echo '{}'
  fi
  exit 0
fi
case ${2-} in gemini | crush | vscode | muse | reasonix) # which name no data folder either, but for Muse Code
  unset PLUGIN_DATA COPILOT_PLUGIN_DATA GROK_PLUGIN_DATA
  [ "$2" = muse ] || export CLAUDE_PLUGIN_DATA="${XDG_DATA_HOME:-$HOME/.local/share}/hov-guard"
  export HOV_GUARD_AGENT="$2"
  [ "$1" = --hook ] || exec sh "$0" "$1"
  ;;
esac
case ${1-}:${2-} in --hook:powershell | --hook:gemini | --hook:crush | --hook:vscode | --hook:posit | --hook:muse | --hook:reasonix)
  # A failure of this hook does not block, as it does for Bash in Claude Code: on Windows without
  # Git Bash it can never start, and Gemini CLI lets the command through. Where it does start, a
  # check that breaks or hangs says no itself.
  limit= off='claude plugin disable hov-guard'
  case $2 in
    gemini) off='gemini extensions disable hov-guard' ;;
    crush) off='crush plugin uninstall StartupBros-com/hov-guard' ;;
    vscode) off=$vscode ;;
    posit) off=$posit ;;
    muse) off='muse plugins disable hov-guard' ;;
    reasonix) off='reasonix plugin disable hov-guard' ;;
  esac
  [ ! -x /usr/bin/timeout ] || limit='/usr/bin/timeout 25' # hooks.json gives up after 30
  code=0
  $limit sh "$0" "$1" || code=$?
  case $code in 0 | 2) exit "$code" ;; esac
  echo "hov-guard could not check this command: the check itself failed. Tell the user. To turn the guard off: $off" >&2
  exit 2
  ;;
esac
mode=$1 after=
[ "$mode" != --after ] || mode=--hook after=1
here=${0%/*}
data=${CLAUDE_PLUGIN_DATA:?} exe=
case ${OSTYPE-} in msys | cygwin) exe=.exe ;; esac # Git Bash, on Windows
read -r version <"$here/../VERSION"

# A Mac and a Linux container can share one home folder, so each has a program of its own.
# Asking which processor this is takes a third of the time a check does, so a check only
# asks where this home folder has been used on two.
if [ "$mode" = --hook ]; then
  if [ -n "$exe" ]; then system=windows; elif [ -d /proc/self ]; then system=linux; else system=darwin; fi
  set -- "$data/$version-$system"-*/
  [ $# -ne 1 ] || [ ! -x "$1hov-guard$exe" ] || exec "$1hov-guard$exe" "$mode"
fi
system=$(uname -s) machine=$(uname -m)
case $system in Linux) system=linux ;; Darwin) system=darwin ;; esac
if [ -n "$exe" ]; then
  system=windows machine=amd64 # which Windows runs on an ARM processor too
  data=$(cygpath -m "$data")   # C:/a: a backslash would have to be escaped in what this prints
fi
case $machine in x86_64 | amd64) machine=amd64 ;; aarch64 | arm64) machine=arm64 ;; esac
folder=$data/$version-$system-$machine
program=$folder/hov-guard$exe
[ ! -x "$program" ] || exec "$program" "$mode"

agent=${HOV_GUARD_AGENT-}
# These run the hooks of Claude Code, and name the data folder a second time. Codex and Posit
# Assistant have the same name for it.
case $CLAUDE_PLUGIN_DATA in *[/\\].posit[/\\]*) agent=${agent:-posit} ;; esac
[ "$agent" != '' ] || [ "${PLUGIN_DATA-}" != "$CLAUDE_PLUGIN_DATA" ] || agent=codex
[ "$agent" != '' ] || [ "${COPILOT_PLUGIN_DATA-}" != "$CLAUDE_PLUGIN_DATA" ] || agent=copilot
[ "$agent" != '' ] || [ "${GROK_PLUGIN_DATA-}" != "$CLAUDE_PLUGIN_DATA" ] || agent=grok
older() { # the program an earlier version of the plugin left here
  found=
  for earlier in "$data"/*-"$system-$machine/hov-guard$exe"; do
    [ ! -x "$earlier" ] || found=$earlier
  done
  [ -n "$found" ] || return 1
  case $agent in gemini | grok | crush | vscode | posit | muse | reasonix) # one from before it knew this agent lets everything through
    "$found" --knows "$agent" </dev/null >/dev/null 2>&1 || return 1 ;;
  esac
  program=$found
}
if [ -n "$after" ]; then
  older || exit 0
  exec "$program" "$mode"
fi

input=$(cat)
name=hov-guard-$system-$machine
want=$(sed -n "s/^\([0-9a-f]\{64\}\)  $name\$/\1/p" "$here/programs.sha256")
# Plugins are kept in a folder with the name of the marketplace they came from.
market=hov-guard from=$(printf '%s' "$here" | tr '\\' /) # Windows hands over C:\Users\...
case $from in
  */cache/plugins/*___hov-guard___*) from=${from##*/cache/plugins/} market=${from%%___*} ;; # omp
  */installed-plugins/*/hov-guard/*) from=${from##*/installed-plugins/} market=${from%%/*} ;; # Copilot CLI
  */plugins/cache/*/hov-guard/*) from=${from%/hov-guard/*} market=${from##*/} ;;
esac
off='To turn the guard off: '
case $agent in
  agy) off=$off'agy plugin disable hov-guard' ;;
  codex) off=$off"codex plugin remove hov-guard@$market" ;;
  crush) off=$off'crush plugin uninstall StartupBros-com/hov-guard' ;;
  copilot) off=$off"copilot plugin disable hov-guard@$market" ;;
  grok) # which also runs what is installed in Claude Code
    case $from in
      */installed-plugins/*) off=$off'grok plugin disable hov-guard' ;;
      *) off=$off"claude plugin disable hov-guard@$market" ;;
    esac
    ;;
  gemini) off=$off'gemini extensions disable hov-guard' ;;
  hermes) off=$off'hermes plugins disable hov-guard' ;;
  muse) off=$off'muse plugins disable hov-guard' ;;
  omp) off=$off"omp plugin uninstall hov-guard@$market" ;;
  opencode) off="${off}take hov-guard out of the plugin list in ~/.config/opencode/opencode.json" ;;
  vscode) off=$off$vscode ;;
  posit) off=$off$posit ;;
  reasonix) off=$off'reasonix plugin disable hov-guard' ;;
  pi) off=$off'pi remove git:github.com/StartupBros-com/hov-guard@stable' ;;
  *) off=$off"claude plugin disable hov-guard@$market" ;;
esac

say() { # event, message: to the person and to the agent
  [ "$agent" != agy ] || exit 0 # it shows nobody what these two hooks say
  if [ "$agent" = copilot ]; then # where the agent only gets what stands outside
    printf '{"systemMessage": "%s", "additionalContext": "%s"}\n' "$2" "$2"
    exit 0
  fi
  printf '{"systemMessage": "%s", "hookSpecificOutput": {"hookEventName": "%s", "additionalContext": "%s"}}\n' "$2" "$1" "$2"
  exit 0
}
unchecked() { say SessionStart "hov-guard is not checking commands: $1"; }

if [ -z "$want" ]; then
  [ "$mode" = --hook ] || unchecked "it has no program for $system on $machine. $off"
  exit 0
fi

fetch() { # seconds it may take
  from=${HOV_GUARD_DOWNLOADS:-https://github.com/StartupBros-com/hov-guard/releases/download/v$version}/$name.gz
  mkdir -p "$folder" && new=$(mktemp "$folder/new.XXXXXX") || return 1
  if command -v curl >/dev/null; then
    curl -fsSL --connect-timeout 5 --max-time "$1" "$from"
  else
    timeout "$1" wget -q -O - "$from"
  fi 2>/dev/null | gzip -dc >"$new" 2>/dev/null
  got=$( (sha256sum "$new" || shasum -a 256 "$new") 2>/dev/null)
  # Another session can be first, and Windows lets nobody write over a program that runs.
  if [ "${got%% *}" = "$want" ] && chmod 755 "$new"; then
    ln "$new" "$program" 2>/dev/null || [ -x "$program" ] || mv -f "$new" "$program"
  fi
  rm -f "$new"
  [ -x "$program" ]
}
deletes() { # what the agent typed looks like a delete; its words about the command are not read
  typed=${input#*'"tool_input"'}
  printf '%s' "${typed#*'"CommandLine"'}" | sed -E 's/"(description|explanation|goal)": *"(\\.|[^"\\])*"//g' |
    grep -Eiq '(^|[^a-z0-9_]|\\[nrt])(rm|dd|mkfs[a-z0-9.]*|[sc]?fdisk|sgdisk|parted|blkdiscard|deletion|pg_dropcluster|no-backup|shred|wipefs|truncate|rmtree|rmsync|unlink|dir_delete|[lpv][gv]remove|(delete|destroy|drop|purge|prune|remove|reset|clean|terminate|uninstall|flush)[a-z]*|down|rb|push|checkout|restore|(terraform|tofu|pulumi)[^;&|]* (apply|up)|repo edit|(rmdir|rd|del|erase) [^;&|]*/[sq]|(rmdir|rd|del|erase|ri) ([^;&|]* )?-r[a-z]*|(clear|format|initialize)-(disk|volume)|diskpart)([^a-z0-9_]|$)|>[^;&|]*(\.ssh/|/dev/([shv]d|xvd|nvme|disk|mapper))'
}

arrives() { # the program, which the start of this session is downloading: not every agent waits for that
  # A file of the last minute: find rounds its age up on a Mac, and down elsewhere.
  left=20
  while [ $left -gt 0 ] && [ -n "$(find "$folder" -name 'new.*' -mmin -2 2>/dev/null)" ]; do
    sleep 1
    left=$((left - 1))
  done
  [ -x "$program" ]
}

if [ "$mode" != --hook ]; then
  fetch 45 || older || unchecked "its program could not be downloaded from GitHub and saved in $data. The next session tries again. Until then, commands that look like a delete are refused. $off"
elif older; then
  : # the next session tries the download again
elif deletes; then
  fetch 20 || {
    why="hov-guard could not check this command, which looks like a delete: its program is not here yet, and it could not be downloaded from GitHub and saved in $data. Tell the user. $off"
    [ "$agent" != agy ] || { printf '{"decision": "deny", "reason": "%s"}\n' "$why"; exit 0; }
    echo "$why" >&2
    exit 2
  }
  answer=$(printf '%s' "$input" | "$program" "$mode") || exit
  [ -z "$answer" ] || { printf '%s\n' "$answer"; exit 0; }
  on='hov-guard is on from this command, for what is typed here.'
  [ -n "$agent" ] || on="$on What a script calls is checked from the next new session."
  say PreToolUse "$on"
else
  arrives || exit 0
fi
printf '%s' "$input" | "$program" "$mode"
END_OF_FILE
cat >"$at/hooks/programs.sha256.$$" <<'END_OF_FILE' && mv -f "$at/hooks/programs.sha256.$$" "$at/hooks/programs.sha256" || return 1
# Built by release/build.sh. CI builds them again before it publishes them.
6ea454397062a1fde3b7bb49881afc4f025c36f0b3c71a567c1d2b0606fe79b0  hov-guard-darwin-amd64
ce82a654c93f1e4f981533bb14ccb79af5183e9dada862c24596ebb73069a2b4  hov-guard-darwin-arm64
411e55662ffdc2189584a1907b5711788bf3d81168ea4a07000c50cd4a29e199  hov-guard-linux-amd64
58e83e9b03ddcb8cc0e8afcd598701268fe71ce45f028fae7319db81d4e873ec  hov-guard-linux-arm64
38f069a89939277e1c654a53b5d23924cbb8ec2f7e58eb30c96c389ef62291c8  hov-guard-windows-amd64
END_OF_FILE
cat >"$at/VERSION.$$" <<'END_OF_FILE' && mv -f "$at/VERSION.$$" "$at/VERSION" || return 1
0.1.37
END_OF_FILE
}
hov_guard
unset -f hov_guard unpack
