# hov-guard

A guard for coding agents: it refuses the few commands nothing can bring back, keeps copies of what a command throws away, and lets everything else through. Two things are worth the same here: a loss it lets through, and an ordinary command it stops.

## Where things are

- `cmd/hov-guard`: the check. `decide.go` answers for one command, `hook.go` speaks each agent's hook format.
- `cmd/hov-rm`, `cmd/hov-git`: stand-ins for `rm` and `git`, for a harness that installs them itself.
- `internal`: `rm`, `git` (the stand-ins), `keep` (what must not go), `spare` (the copies before and after a command), `host` (Windows paths).
- `plugin`: what is installed. `hooks/run.sh` fetches the program of its version and starts it. `gemini-extension.json`, `hooks` and `package.json` at the root lead Gemini CLI, OpenCode and Pi to it, which install a whole repository. Hermes Agent installs the folder `plugin` and loads its `__init__.py`. Muse Code reads `.agents/plugins/marketplace.json` and `plugin/.muse-plugin`. Leave its hooks and `plugin/hooks/muse-*.sh` as they are: after a change there it checks nothing, without a word, until each user approves the plugin again. Crush takes only `hov-guard.sh`, which `release/crush.sh` makes from `plugin`: run `bash release/crush.sh >hov-guard.sh` after a change there.
- `compare`: hov-guard, DCG and others on the same invented commands. `directory`: the edition for Anthropic's plugin directory.
- `docs/how-it-works.md`: every check, its limits and the numbers behind it. Change it with the code.

## Test

```bash
go vet ./... && go test ./...
bash tests/run.test.sh && node --test tests/*.test.js && python3 tests/hermes_test.py
bash directory/test.sh
```

- To ask it about a command without running anything: `printf '%s\n' '{"command":"terraform destroy","cwd":"/tmp"}' | go run ./cmd/hov-guard --decide`
- Never run a command from the tests or from `compare` on a machine you use. `compare/compare.py` and `TestIncidentInAThrowawayRoot` build an empty root with bubblewrap first.
- Test lines use invented names (`shop`, `example.com`, `/home/user`): no real hosts, paths or keys.
- DCG's licence does not allow its code, rules or tests to be copied here. `compare/third.py` fetches its tests at a pinned commit and runs them.
- A new refusal needs the command that lost something, and a look at the ordinary commands it would stop too.

## Release

One pull request carries a release:

1. Write what is new for a user in `docs/release-notes/v<version>.md`.
2. `bash release/prepare.sh <version>` writes the version and the hashes of the programs.
3. Commit both with the change, or on their own.

When it lands on `main` and the tests pass, CI builds the programs again, compares them with the hashes, publishes the release and moves the branch `stable` to it. Every install follows `stable`, so `main` can be ahead.

The branch `codex` is a marketplace of its own for Codex, which refuses every command after a plugin changes until the person approves it again. It moves only for a fix that matters in Codex. Never delete it or push over it.
