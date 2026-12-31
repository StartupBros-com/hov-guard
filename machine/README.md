# The computer on houseofvibe.ai/hov-guard

[The hov-guard page](https://houseofvibe.ai/hov-guard) has a computer you can try to break. It is
a real one: a small Alpine Linux that runs in your browser tab, in the
[v86](https://github.com/copy/v86) emulator, with this repository's hov-guard on it. This folder
builds it.

It has an invented home folder and an invented shop project. The project has a half-done edit,
notes and a `.env` that Git doesn't hold, a commit that isn't pushed, and a remote where a
colleague pushed one in the meantime.

A small loop on it (`root/usr/local/lib/agent`) does with each command what Claude Code does. It
asks hov-guard's hook, runs the command unless the hook refused it, then hands the hook what the
command printed. With hov-guard switched off it only runs the command. After each one,
`root/usr/local/lib/scan` looks at what is left. It looks for what was in the files, so something
moved, stashed or committed doesn't count as lost.

`hcloud`, `terraform` and `psql` there are one stand-in script (`root/usr/local/lib/cloud`) that
deletes a file named after the server or the table. Nothing on the machine can reach the network.

## The answer that doesn't wait

Starting the computer takes a download of 13 MB. hov-guard's check of a typed command doesn't need
it, so `build.sh` also builds hov-guard itself for the browser (`checker.wasm`, about 2 MB
compressed) and writes down the machine's files (`files.json`). `checker.mjs` hands both to the
same hook. When it refuses a command, nothing runs, so that is the whole answer. When it lets one
through, only the machine can show what the command does, and what its scripts do.

## Build it

You need Docker, Go, Node 22 or later and zstd, on Linux.

```sh
./build.sh /tmp/machine                                     # about 40 seconds
node record.mjs /tmp/machine/machine.bin.zst recorded.json  # about 40 seconds
node same.mjs /tmp/machine                                  # about 15 seconds
```

`build.sh` starts the machine once, waits until it answers, and saves its memory, so a browser
continues from there in under a second. `record.mjs` runs every task in `scenes.json` on a fresh
machine, with hov-guard on and off. It fails if something else is lost than the file says, or if
the way back hov-guard prints doesn't bring everything back. The page plays those recordings, and
starts the machine itself when somebody types a command. `same.mjs` asks the machine and
`checker.mjs` about every command in `commands.txt`, and fails when an answer differs.

## Licences

The files in this folder are under this repository's licence. The machine they build holds other
people's programs under their own: Linux, BusyBox and Git (GPL 2), Bash, Make and Readline (GPL 3),
SeaBIOS (LGPL 3) and others. Their source code, with Alpine's recipes and patches, is in
`machine-sources.tar` on
[the machine's release](https://github.com/StartupBros-com/hov-guard/releases/tag/machine-1).
`sources.sh` gathers it again.
