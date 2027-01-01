#!/usr/bin/env bash
# plugin/hooks/run.sh with a stand-in for the program and for the release it comes from.
set -euo pipefail
cd "$(dirname "$0")/../plugin"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "${tmp:?}"' EXIT
version=$(cat VERSION)
failed=0
check() { # name, wanted, got
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1"; printf '  wanted: %s\n  got:    %s\n' "$2" "$3"; failed=1; fi
}

os=$(uname -s | tr '[:upper:]' '[:lower:]') exe=
files=file://$tmp
case $os in mingw* | msys*)
  os=windows exe=.exe files=file:///$(cygpath -m "$tmp")
  jq() { command jq --binary "$@"; } # or each line ends as Windows ends one
  ;;
esac
case $(uname -m) in x86_64 | amd64) arch=amd64 ;; *) arch=arm64 ;; esac
name=hov-guard-$os-$arch
mkdir -p "$tmp/plugin" "$tmp/release" "$tmp/empty"
cp -R hooks VERSION "$tmp/plugin/"
printf '#!/bin/sh\necho "$1: $(cat)"\n' >"$tmp/release/$name"
hash=$( (sha256sum "$tmp/release/$name" 2>/dev/null || shasum -a 256 "$tmp/release/$name") | cut -d' ' -f1)
gzip -n "$tmp/release/$name"
printf '# made up\n%s  %s\n' "$hash" "$name" >"$tmp/plugin/hooks/programs.sha256"

# run <data folder> <release folder> <mode> <input>: what the hook prints, then its exit code
run() {
  local code=0
  printf '%s' "$4" | CLAUDE_PLUGIN_DATA="$tmp/$1" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/run.sh" "$3" 2>&1 || code=$?
  echo "exit $code"
}
typed() { jq -cn --arg c "$1" --arg d "${2:-Remove nothing}" '{tool_name: "Bash", tool_input: {command: $c, description: $d}}'; }

check 'the first session downloads the program and runs it' $'--session-start: {"a":1}\nexit 0' "$(run data release --session-start '{"a":1}')"
check 'it is kept for the version and the system' "$version-$os-$arch/hov-guard$exe" "$(cd "$tmp/data" && find . -type f | sed 's|^\./||')"
check 'later calls need no download' $'--hook: {"a":2}\nexit 0' "$(run data empty --hook '{"a":2}')"
check 'after a command too' $'--hook: {"a":3}\nexit 0' "$(run data empty --after '{"a":3}')"
check 'which never downloads, and never complains' 'exit 0' "$(run none release --after "$(typed 'rm -rf x')")"
check 'a hook can be the first to download it' "--hook: $(typed 'rm -rf x')"$'\nexit 0' "$(run late release --hook "$(typed 'rm -rf x')")"
for session in 1 2 3 4 5 6 7 8 9 10 11 12; do run crowd release --hook "$(typed 'rm -rf x')" >"$tmp/started-$session" & done
wait
check 'many sessions can be first at once' 12 "$(cat "$tmp"/started-* | grep -c '^exit 0$')"
check 'and leave one program' "$version-$os-$arch/hov-guard$exe" "$(cd "$tmp/crowd" && find . -type f | sed 's|^\./||')"
# Here the other session is done while this one still downloads. It may be running its program by now.
mkdir "$tmp/bin"
cat >"$tmp/bin/curl" <<EOF
#!/bin/sh
printf '#!/bin/sh\necho "theirs: \$(cat)"\n' >"$tmp/overtaken/$version-$os-$arch/hov-guard$exe"
chmod +x "$tmp/overtaken/$version-$os-$arch/hov-guard$exe"
cat "$tmp/release/$name.gz"
EOF
chmod +x "$tmp/bin/curl"
check 'the program another session has put there meanwhile stays' "theirs: $(typed 'rm -rf x')"$'\nexit 0' \
  "$(PATH="$tmp/bin:$PATH" run overtaken release --hook "$(typed 'rm -rf x')")"

# Not every agent waits for the start of its session, so a first command can come while that downloads.
mkdir "$tmp/slow"
printf '#!/bin/sh\nsleep 2\ncat "%s"\n' "$tmp/release/$name.gz" >"$tmp/slow/curl"
chmod +x "$tmp/slow/curl"
PATH="$tmp/slow:$PATH" run arriving release --session-start '{}' >/dev/null &
while ! ls "$tmp/arriving/$version-$os-$arch"/new.* >/dev/null 2>&1; do sleep 0.1; done
check 'a command waits for the program that its session is downloading' "--hook: $(typed 'cp a .env')"$'\nexit 0' "$(run arriving empty --hook "$(typed 'cp a .env')")"
wait
mkdir -p "$tmp/cut-off/$version-$os-$arch"
touch -t 202601010000 "$tmp/cut-off/$version-$os-$arch/new.a1b2c3"
check 'and not for one that was cut off' 'exit 0' "$(run cut-off empty --hook "$(typed 'cp a .env')")"

# What this home folder holds from other machines and from other versions
other=darwin; [ "$os" = linux ] || other=linux
mkdir -p "$tmp/shared/$version-$other-$arch" "$tmp/shared/$version-$os-other"
for folder in "$tmp/shared"/*; do printf 'not for this system' >"$folder/hov-guard$exe"; chmod +x "$folder/hov-guard$exe"; done
check 'a program for another system is not run' $'--session-start: {}\nexit 0' "$(run shared release --session-start '{}')"
check 'nor when two processors share the folder' $'--hook: {}\nexit 0' "$(run shared empty --hook '{}')"
mkdir -p "$tmp/updated/0.0.1-$os-$arch"
printf '#!/bin/sh\necho "earlier $1: $(cat)"\n' >"$tmp/updated/0.0.1-$os-$arch/hov-guard$exe"
chmod +x "$tmp/updated/0.0.1-$os-$arch/hov-guard$exe"
check 'an update that cannot be downloaded yet leaves the earlier version on' $'earlier --session-start: {}\nexit 0' "$(run updated empty --session-start '{}')"
check 'and it checks commands' "earlier --hook: $(typed 'rm -rf x')"$'\nexit 0' "$(run updated empty --hook "$(typed 'rm -rf x')")"
check 'before and after' $'earlier --hook: {"a":4}\nexit 0' "$(run updated empty --after '{"a":4}')"
check 'until the next session has the new one' $'--session-start: {}\nexit 0' "$(run updated release --session-start '{}')"

told=$(run none empty --session-start '{}')
check 'without a download the person and the agent are told' true \
  "$(sed '$d' <<<"$told" | jq '(.systemMessage | test("not checking commands.*downloaded")) and .hookSpecificOutput.hookEventName == "SessionStart" and .hookSpecificOutput.additionalContext == .systemMessage')"
check 'and the session starts' 'exit 0' "$(tail -n 1 <<<"$told")"
for command in 'git status --short' 'ls -la' 'npm test' 'terraform plan' 'echo form' 'cat ~/.ssh/config' 'gh repo view' 'make 2>/dev/null' 'lsblk /dev/sda' 'rmdir a/src' 'rmdir my-repo' 'cat docs/ri -n'; do
  check "it lets run: $command" 'exit 0' "$(run none empty --hook "$(typed "$command")")"
done
for command in 'rm -rf ./build' 'hcloud server delete web' 'cd x && terraform destroy' $'cd x\nrm -rf y' 'psql -c "DROP TABLE a"' 'find . -delete' 'git reset --hard' 'mkfs.ext4 /dev/sdb' \
  'terraform apply -auto-approve' 'sudo lvremove -y vg/data' 'echo x > ~/.ssh/id_rsa' 'gh repo edit --visibility public' 'sudo fdisk /dev/sdb' 'cat x >/dev/nvme0n1' 'aws kms schedule-key-deletion --key-id a' 'echo "a \"description\": \"" && rm -rf y' \
  'rmdir /s /q build' 'rmdir build -Recurse -Force' 'rd -r -fo build' 'cmd //c "rd //s //q build"' 'ri -r -fo build' 'Remove-Item -Recurse build' 'Clear-Disk -Number 1' 'Format-Volume -DriveLetter D'; do
  check "it refuses: ${command//$'\n'/\\n}" 'exit 2' "$(run none empty --hook "$(typed "$command")" | tail -n 1)"
done

# A program that says nothing, as the real one does about a command it lets run
mkdir "$tmp/quiet"
printf '#!/bin/sh\ncat >/dev/null\n' >"$tmp/quiet/$name"
quiet=$( (sha256sum "$tmp/quiet/$name" 2>/dev/null || shasum -a 256 "$tmp/quiet/$name") | cut -d' ' -f1)
gzip -n "$tmp/quiet/$name"
cp "$tmp/plugin/hooks/programs.sha256" "$tmp/pins"
printf '%s  %s\n' "$quiet" "$name" >"$tmp/plugin/hooks/programs.sha256"
check 'a download in the middle of a session says what is not checked yet' true \
  "$(run midway quiet --hook "$(typed 'git clean -n')" | sed '$d' | jq '.hookSpecificOutput.hookEventName == "PreToolUse" and (.systemMessage | test("next new session"))')"
check 'once' 'exit 0' "$(run midway quiet --hook "$(typed 'git clean -n')")"
mv "$tmp/pins" "$tmp/plugin/hooks/programs.sha256"

# Codex and omp
turnoff() { sed -n 's/.*To turn the guard off: \([^"]*\).*/\1/p' | head -n 1; }
check 'in Claude Code it says how to turn it off there' 'claude plugin disable hov-guard@hov-guard' "$(run none empty --session-start '{}' | turnoff)"
check 'in Codex' 'codex plugin remove hov-guard@hov-guard' "$(PLUGIN_DATA="$tmp/none" run none empty --session-start '{}' | turnoff)"
for market in hov claude-community; do # as Codex and Claude Code keep them
  mkdir -p "$tmp/plugins/cache/$market/hov-guard" && cp -R "$tmp/plugin" "$tmp/plugins/cache/$market/hov-guard/1"
done
check 'in Codex, from the marketplace of hov-stack' 'codex plugin remove hov-guard@hov' \
  "$(CLAUDE_PLUGIN_DATA="$tmp/none" PLUGIN_DATA="$tmp/none" HOV_GUARD_DOWNLOADS="$files/empty" sh "$tmp/plugins/cache/hov/hov-guard/1/hooks/run.sh" --session-start </dev/null | turnoff)"
check 'in Claude Code, from another marketplace' 'claude plugin disable hov-guard@claude-community' \
  "$(CLAUDE_PLUGIN_DATA="$tmp/none" HOV_GUARD_DOWNLOADS="$files/empty" sh "$tmp/plugins/cache/claude-community/hov-guard/1/hooks/run.sh" --session-start </dev/null | turnoff)"
check 'in omp' 'omp plugin uninstall hov-guard@hov-guard' "$(HOV_GUARD_AGENT=omp run none empty --session-start '{}' | turnoff)"
mkdir -p "$tmp/omp/cache/plugins" && cp -R "$tmp/plugin" "$tmp/omp/cache/plugins/hov___hov-guard___0.1.27"
check 'in omp, from the marketplace of hov-stack' 'omp plugin uninstall hov-guard@hov' \
  "$(CLAUDE_PLUGIN_DATA="$tmp/none" HOV_GUARD_AGENT=omp HOV_GUARD_DOWNLOADS="$files/empty" sh "$tmp/omp/cache/plugins/hov___hov-guard___0.1.27/hooks/run.sh" --session-start </dev/null | turnoff)"
check 'in OpenCode' 'take hov-guard out of the plugin list in ~/.config/opencode/opencode.json' "$(HOV_GUARD_AGENT=opencode run none empty --session-start '{}' | turnoff)"
check 'in Pi' 'pi remove git:github.com/StartupBros-com/hov-guard@stable' "$(HOV_GUARD_AGENT=pi run none empty --session-start '{}' | turnoff)"
copilot=$tmp/installed-plugins/hov/hov-guard
mkdir -p "$copilot" && cp -R "$tmp/plugin/." "$copilot/"
told=$(CLAUDE_PLUGIN_DATA="$tmp/none" COPILOT_PLUGIN_DATA="$tmp/none" HOV_GUARD_DOWNLOADS="$files/empty" sh "$copilot/hooks/run.sh" --session-start </dev/null)
check 'in Copilot CLI' 'copilot plugin disable hov-guard@hov' "$(turnoff <<<"$told")"
check 'which reads what the agent is told in one place only' true "$(jq '.additionalContext == .systemMessage' <<<"$told")"
check 'and what a refusal says too' 'codex plugin remove hov-guard@hov-guard' "$(PLUGIN_DATA="$tmp/none" run none empty --hook "$(typed 'rm -rf x')" | turnoff)"

# agy, which runs a command when its hook fails or says nothing that is JSON
agy() { # <share folder> <release folder> <mode> <input>, with what an agent around it has set
  local code=0
  printf '%s' "$4" | XDG_DATA_HOME="$tmp/$1" PLUGIN_DATA="$tmp/data" CLAUDE_PLUGIN_DATA="$tmp/data" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/run.sh" "$3" agy 2>/dev/null || code=$?
  echo "exit $code"
}
called() { jq -cn --arg c "$1" '{hookEventName: "PreToolUse", toolCall: {name: "run_command", args: {CommandLine: $c}}}'; }
check 'agy: with no program a harmless command runs' $'{}\nexit 0' "$(agy no-agy empty --hook "$(called 'git status')")"
refusal=$(agy no-agy empty --hook "$(called 'rm -rf x')")
check 'agy: and one that looks like a delete is denied' true "$(sed '$d' <<<"$refusal" | jq '.decision == "deny" and (.reason | test("agy plugin disable hov-guard"))')"
check 'agy: in an answer, not with a failure' 'exit 0' "$(tail -n 1 <<<"$refusal")"
check 'agy: nothing else is said that it cannot read' $'{}\nexit 0 {}\nexit 0' "$(agy no-agy empty --session-start '{}') $(agy no-agy empty --after '{}')"
check 'agy: the program is kept in a folder of its own' $'--session-start: {}\nexit 0' "$(agy with-agy release --session-start '{}')"
check 'agy: whatever folder is set' "with-agy/hov-guard/$version-$os-$arch/hov-guard$exe" "$(cd "$tmp" && find with-agy -type f)"
printf '#!/bin/sh\nexit 1\n' >"$tmp/with-agy/hov-guard/$version-$os-$arch/hov-guard$exe"
broken=$(agy with-agy release --hook "$(called ls)")
check 'agy: a check that breaks denies the command' 'deny exit 0' "$(sed '$d' <<<"$broken" | jq -r .decision) $(tail -n 1 <<<"$broken")"

# Gemini CLI, which runs a command when its hook fails with anything but 2, and takes text for a word to the user
gemini() { # <share folder> <release folder> <mode> <input>
  local code=0
  printf '%s' "$4" | XDG_DATA_HOME="$tmp/$1" CLAUDE_PLUGIN_DATA="$tmp/data" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/run.sh" "$3" gemini 2>&1 || code=$?
  echo "exit $code"
}
check 'Gemini: the program is kept where agy has it' $'--session-start: {}\nexit 0' "$(gemini with-gemini release --session-start '{}')"
check 'Gemini: and answers' $'--hook: {"a":5}\nexit 0 --hook: {"a":6}\nexit 0' "$(gemini with-gemini empty --hook '{"a":5}') $(gemini with-gemini empty --after '{"a":6}')"
check 'Gemini: with no program a harmless command runs' 'exit 0' "$(gemini no-gemini empty --hook "$(typed 'git status')")"
earlier=$tmp/with-old/hov-guard/0.0.1-$os-$arch/hov-guard$exe
mkdir -p "${earlier%/*}"
printf '#!/bin/sh\n[ "$1" != --knows ] || exit 2\necho "earlier $1"\n' >"$earlier" && chmod +x "$earlier"
check 'Gemini: an earlier program that does not know it is not asked' 'exit 2' "$(gemini with-old empty --hook "$(typed 'rm -rf x')" | tail -n 1)"
check 'Gemini: and the session is told' true "$(gemini with-old empty --session-start '{}' | sed '$d' | jq '.systemMessage | test("not checking commands")')"
printf '#!/bin/sh\n[ "$*" != "--knows gemini" ] || exit 0\necho "earlier $1"\n' >"$earlier"
check 'Gemini: one that does is' $'earlier --hook\nexit 0' "$(gemini with-old empty --hook "$(typed 'rm -rf x')")"
check 'Gemini: and one that looks like a delete is refused' 'gemini extensions disable hov-guard exit 2' "$(gemini no-gemini empty --hook "$(typed 'rm -rf x')" | tee "$tmp/refusal" | turnoff) $(tail -n 1 "$tmp/refusal")"
printf '#!/bin/sh\nexit 1\n' >"$tmp/with-gemini/hov-guard/$version-$os-$arch/hov-guard$exe"
check 'Gemini: a check that breaks refuses the command' 'the check itself failed exit 2' \
  "$(gemini with-gemini release --hook "$(typed ls)" | grep -o 'the check itself failed\|^exit 2' | xargs)"

# Posit Assistant, which has hooks of its own in hooks.json and names the same data folder twice
posit() { # <data folder> <release folder> <mode> <input> [posit]
  local code=0
  printf '%s' "$4" | CLAUDE_PLUGIN_DATA="$tmp/$1" PLUGIN_DATA="$tmp/$1" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/run.sh" "$3" ${5+"$5"} 2>&1 || code=$?
  echo "exit $code"
}
theirs=.posit/assistant/plugins/data/hov-guard/hov-guard
check 'Posit: its first session downloads the program' $'--session-start: {}\nexit 0' "$(posit $theirs release --session-start '{}')"
check 'Posit: a command is checked' "--hook: $(typed ls)"$'\nexit 0' "$(posit $theirs empty --hook "$(typed ls)" posit)"
check 'Posit: after a command too' $'--hook: {"a":8}\nexit 0' "$(posit $theirs empty --after '{"a":8}' posit)"
check 'Posit: its hooks are for no other agent' 'exit 0 exit 0' "$(posit data empty --hook "$(typed 'rm -rf x')" posit) $(posit data empty --after '{}' posit)"
check 'Posit: with no program one that looks like a delete is refused' 'press Ctrl+G in Posit Assistant and disable hov-guard exit 2' \
  "$(posit none/$theirs empty --hook "$(typed 'rm -rf x')" posit | tee "$tmp/refusal" | turnoff) $(tail -n 1 "$tmp/refusal")"
printf '#!/bin/sh\nexit 1\n' >"$tmp/$theirs/$version-$os-$arch/hov-guard$exe"
r='{"tool_name":"executeCode","tool_input":{"code":"unlink(\"~\", recursive=TRUE)"}}'
check 'Posit: and so is R code that looks like one' 'exit 2' "$(posit none/$theirs empty --hook "$r" posit | tail -n 1)"
check 'Posit: a check that breaks refuses the command' 'the check itself failed exit 2' \
  "$(posit $theirs release --hook "$(typed ls)" posit | grep -o 'the check itself failed\|^exit 2' | xargs)"

# Muse Code, which has a file for each hook, starts the one before a tool for every tool, and runs a
# command when a hook fails with anything but 2
muse() { # <data folder> <release folder> <file> <input>
  local code=0
  printf '%s' "$4" | CLAUDE_PLUGIN_DATA="$tmp/$1" PLUGIN_DATA="$tmp/$1" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/muse-$3.sh" 2>&1 || code=$?
  echo "exit $code"
}
bash='{"tool_name":"bash","tool_input":{"command":"ls"}}'
check 'Muse: its first session downloads the program' $'--session-start: {}\nexit 0' "$(muse with-muse release session '{}')"
check 'Muse: into the folder it names' "with-muse/$version-$os-$arch/hov-guard$exe" "$(cd "$tmp" && find with-muse -type f)"
check 'Muse: a command is checked' "--hook: $bash"$'\nexit 0' "$(muse with-muse empty before "$bash")"
check 'Muse: another tool is not' 'exit 0' "$(muse with-muse empty before '{"tool_name":"read_file","tool_input":{"path":"a"}}')"
check 'Muse: after a command too, also one that failed' $'--hook: {"a":9}\nexit 0 --hook: {"a":10}\nexit 0' "$(muse with-muse empty after '{"a":9}') $(muse with-muse empty failed '{"a":10}')"
check 'Muse: with no program one that looks like a delete is refused' 'muse plugins disable hov-guard exit 2' \
  "$(muse no-muse empty before '{"tool_name":"bash","tool_input":{"command":"rm -rf x"}}' | tee "$tmp/refusal" | turnoff) $(tail -n 1 "$tmp/refusal")"
printf '#!/bin/sh\nexit 1\n' >"$tmp/with-muse/$version-$os-$arch/hov-guard$exe"
check 'Muse: a check that breaks refuses the command' 'the check itself failed exit 2' \
  "$(muse with-muse release before "$bash" | grep -o 'the check itself failed\|^exit 2' | xargs)"
check 'Muse: the plugin names files that are there' 'hooks/muse-session.sh hooks/muse-before.sh hooks/muse-after.sh hooks/muse-failed.sh' \
  "$(jq -r '.capabilities.hooks[].command[1]' .muse-plugin/plugin.json | while read -r file; do ls "$file"; done | xargs)"
# Codex and Muse Code read the same marketplace file. Codex takes the first entry, as it is in the one
# of Claude Code, and Muse Code the one that it can use.
check 'Codex and Muse: each finds its own plugin' 'plugin@stable ./plugin true' \
  "$(jq -r --slurpfile claude ../.claude-plugin/marketplace.json '.plugins | "\(.[0].source | .path + "@" + .ref) \(.[1].source.path) \(.[0].source == $claude[0].plugins[0].source)"' ../.agents/plugins/marketplace.json)"
# After a change here Muse Code runs none of the hooks, without a word, until each user approves the plugin again.
approved=$({ cat hooks/muse-after.sh hooks/muse-before.sh hooks/muse-failed.sh hooks/muse-session.sh; jq -cS .capabilities.hooks .muse-plugin/plugin.json; } | { sha256sum 2>/dev/null || shasum -a 256; } | cut -d' ' -f1)
check 'Muse: what a user approved is as it was' 0bbcbd207963130c90c0d1b93d9e100305bec628d49438a3a594772ea5d6bd51 "$approved"

# VS Code's own agent, which names no data folder and runs every hook for every tool
code() { # <share folder> <release folder> <mode> <input> [powershell]
  local code=0
  printf '%s' "$4" | env -u CLAUDE_PLUGIN_DATA XDG_DATA_HOME="$tmp/$1" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/run.sh" "$3" ${5+"$5"} 2>&1 || code=$?
  echo "exit $code"
}
terminal() { jq -cn --arg c "$1" --arg t "${2:-run_in_terminal}" '{tool_name: $t, tool_input: {command: $c, explanation: "Remove nothing"}}'; }
check 'VS Code: its first session downloads the program' $'--session-start: {}\nexit 0' "$(code with-code release --session-start '{}')"
check 'VS Code: a command is checked' "--hook: $(terminal ls)"$'\nexit 0' "$(code with-code empty --hook "$(terminal ls)")"
check 'VS Code: once' 'exit 0' "$(code with-code empty --hook "$(terminal ls)" powershell)"
check 'VS Code: a tool that runs nothing is not held up' 'exit 0 exit 0' "$(code with-code empty --hook "$(terminal 'rm -rf x' read_file)") $(code no-code empty --hook "$(terminal 'rm -rf x' create_file)")"
check 'VS Code: after a command too' $'--hook: {"a":7}\nexit 0' "$(code with-code empty --after '{"a":7}')"
check 'VS Code: with no program a harmless command runs' 'exit 0' "$(code no-code empty --hook "$(terminal 'git status')")"
check 'VS Code: and one that looks like a delete is refused' 'Plugins, hov-guard, Disable Globally exit 2' \
  "$(code no-code empty --hook "$(terminal 'rm -rf x')" | tee "$tmp/refusal" | grep -o 'Plugins, hov-guard.*') $(tail -n 1 "$tmp/refusal")"
check 'an agent like Claude Code with no data folder is checked too' "--hook: $(typed ls)"$'\nexit 0' "$(code with-code empty --hook "$(typed ls)")"
printf '#!/bin/sh\nexit 1\n' >"$tmp/with-code/hov-guard/$version-$os-$arch/hov-guard$exe"
check 'VS Code: a check that breaks refuses the command' 'the check itself failed exit 2' \
  "$(code with-code release --hook "$(terminal ls)" | grep -o 'the check itself failed\|^exit 2' | xargs)"

# Reasonix, which runs the hooks of Claude Code and names the plugin's folder a second time
reasonix() { REASONIX_PLUGIN_ROOT=/a CLAUDE_PLUGIN_ROOT=/a code "$@"; }
check 'Reasonix: its first session downloads the program' $'--session-start: {}\nexit 0' "$(reasonix with-reasonix release --session-start '{}')"
check 'Reasonix: a command is checked' "--hook: $(typed ls)"$'\nexit 0' "$(reasonix with-reasonix empty --hook "$(typed ls)")"
check 'Reasonix: after a command too' $'--hook: {"a":6}\nexit 0' "$(reasonix with-reasonix empty --after '{"a":6}')"
check 'Reasonix: with no program one that looks like a delete is refused' 'reasonix plugin disable hov-guard exit 2' \
  "$(reasonix no-reasonix empty --hook "$(typed 'rm -rf x')" | tee "$tmp/refusal" | grep -o 'reasonix plugin disable hov-guard') $(tail -n 1 "$tmp/refusal")"
printf '#!/bin/sh\nexit 1\n' >"$tmp/with-reasonix/hov-guard/$version-$os-$arch/hov-guard$exe"
check 'Reasonix: a check that breaks refuses the command' 'the check itself failed exit 2' \
  "$(reasonix with-reasonix release --hook "$(typed ls)" | grep -o 'the check itself failed\|^exit 2' | xargs)"

# Crush, which runs hov-guard.sh when it starts and gives it a command, hook
crush() { # <share folder>: the hooks it is given and the PATH it is left with
  (
    hook() { echo "$*" | sed -n "s/^add \([A-Za-z]*\) .*--command sh '\(.*\)' \(--[a-z-]* crush\).*/\1 \2 \3/p" | sed "s|$tmp/||"; }
    XDG_DATA_HOME="$tmp/$1" PATH=/usr/bin:/bin
    . "../hov-guard.sh"
    echo "${PATH#"$tmp/"}"
  )
}
wanted="PreToolUse with-crush/hov-guard/crush/hooks/run.sh --hook crush
PostToolUse with-crush/hov-guard/crush/hooks/run.sh --after crush
PostToolUseFailure with-crush/hov-guard/crush/hooks/run.sh --after crush
SessionStart with-crush/hov-guard/crush/hooks/run.sh --session-start crush"
[ -n "$exe" ] || {
  check 'Crush: its hooks and its PATH' "$wanted"$'\n'"with-crush/hov-guard/sessions/shared-$os-$arch/bin:/usr/bin:/bin" "$(crush with-crush)"
  check 'Crush: what it runs is what the plugin has' '' "$(diff -r "hooks/run.sh" "$tmp/with-crush/hov-guard/crush/hooks/run.sh"; diff "VERSION" "$tmp/with-crush/hov-guard/crush/VERSION"; diff "hooks/programs.sha256" "$tmp/with-crush/hov-guard/crush/hooks/programs.sha256")"
  echo 0.0.1 >"$tmp/with-crush/hov-guard/crush/VERSION"; echo old >"$tmp/with-crush/hov-guard/crush/hooks/run.sh"
  crush with-crush >/dev/null
  check 'Crush: an update replaces it' '' "$(diff "hooks/run.sh" "$tmp/with-crush/hov-guard/crush/hooks/run.sh")"
  echo 0.0.1 >"$tmp/with-crush/hov-guard/crush/VERSION"; mkdir "$tmp/with-crush/hov-guard/crush/VERSION.$$"
  check 'Crush: with an update that fails the version from before goes on' "$wanted" "$(crush with-crush 2>/dev/null | grep -v ^with-crush)"
  check 'Crush: and that is said' "hov-guard could not update: it could not write to $tmp/with-crush/hov-guard/crush. The version from before goes on working" "$(crush with-crush 2>&1 | grep 'could not update')"
  mkdir -p "$tmp/half-crush/hov-guard/crush/hooks/programs.sha256.$$" # after run.sh, and before VERSION
  check 'Crush: what could not be written is said, and tried again' "hov-guard is not checking commands: it could not write to $tmp/half-crush/hov-guard/crush"$'\n'"/usr/bin:/bin" "$(crush half-crush 2>&1 | grep -v 'Is a directory')"
  check 'Crush: and not taken for done' 'no VERSION' "$([ -e "$tmp/half-crush/hov-guard/crush/VERSION" ] || echo no VERSION)"
}

# PowerShell, where Claude Code runs the command when the hook fails with anything but 2
powershell() { # <data folder> <release folder> <input>
  local code=0
  printf '%s' "$3" | CLAUDE_PLUGIN_DATA="$tmp/$1" HOV_GUARD_DOWNLOADS="$files/$2" sh "$tmp/plugin/hooks/run.sh" --hook powershell 2>&1 || code=$?
  echo "exit $code"
}
check 'PowerShell: the program answers' $'--hook: {"a":4}\nexit 0' "$(powershell data empty '{"a":4}')"
check 'PowerShell: with no program one that looks like a delete is refused' 'exit 2' "$(powershell none empty "$(typed 'Remove-Item -Recurse x')" | tail -n 1)"
mkdir -p "$tmp/broken/$version-$os-$arch"
printf '#!/bin/sh\nexit 1\n' >"$tmp/broken/$version-$os-$arch/hov-guard$exe"
chmod +x "$tmp/broken/$version-$os-$arch/hov-guard$exe"
check 'PowerShell: a check that breaks refuses the command' 'the check itself failed exit 2' \
  "$(powershell broken release "$(typed ls)" | grep -o 'the check itself failed\|^exit 2' | xargs)"

mkdir "$tmp/wrong"
echo 'echo something else' | gzip -n >"$tmp/wrong/$name.gz"
check 'a program with another hash is not run' 'exit 2' "$(run bad wrong --hook "$(typed 'rm -rf x')" | tail -n 1)"
check 'and is not kept' '' "$(find "$tmp/bad" -type f)"

echo '# none' >"$tmp/plugin/hooks/programs.sha256"
check 'a system it has no program for is told' true "$(run other release --session-start '{}' | sed '$d' | jq '.systemMessage | test("no program for")')"
check 'and is left alone' 'exit 0' "$(run other release --hook "$(typed 'rm -rf x')")"

check 'all five programs are named' 'darwin-amd64 darwin-arm64 linux-amd64 linux-arm64 windows-amd64' \
  "$(sed -n 's/^[0-9a-f]\{64\}  hov-guard-//p' hooks/programs.sha256 | sort | xargs)"
exit "$failed"
