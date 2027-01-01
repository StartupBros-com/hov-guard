# hov-guard

Stops an agent from destroying what you cannot get back, and stays out of the way of everything else.

An agent runs `make clean`. Three scripts down, a variable is empty:

```text
rm: hov-guard refused this rm. Nothing was removed.
rm: /home/user is the home folder, or a folder that holds it.
rm: If a variable was empty or a path came out wrong, print the path and name the folder you meant.
```

A check that reads only the command an agent types sees `make clean`. This one also stands in for `rm`, `git`, `terraform`, `kubectl`, `aws` and most of the big cloud tools, so it sees what a script really calls, with the paths filled in. Smaller tools, such as `supabase` and `wrangler`, are checked only when the agent types them. A script may still delete a single server or disk at AWS, Google, Azure or DigitalOcean.

We made it after two losses of our own. A test script with an empty variable ran `rm -rf /home` on our main machine. Months before that, a push took a production server's block out of our Terraform files, and the pipeline deleted the server. Nobody had typed a destructive command either time. Run again in sealed containers with hov-guard, the home folder is still there and the push is refused. [How we ran them, and the scores](https://houseofvibe.ai/blog/hov-guard-vs-dcg?utm_source=github&utm_medium=repo&utm_campaign=hov-guard).

It works in Claude Code, Codex, GitHub Copilot CLI, the chat of VS Code, Gemini CLI, OpenCode, Pi, Hermes Agent, Grok, Crush, Posit Assistant, Muse Code, Reasonix, omp and Antigravity CLI, in every permission mode, `bypassPermissions` included.

[Try to break a computer](https://houseofvibe.ai/hov-guard?utm_source=github&utm_medium=repo&utm_campaign=hov-guard#try) with hov-guard on it, in your browser.

## Install

Install it in each agent you use, then open a new session there.

**Claude Code** 2.1.295 or later:

```text
/plugin marketplace add StartupBros-com/hov-guard
/plugin install hov-guard@hov-guard
```

**Codex:**

```bash
codex plugin marketplace add StartupBros-com/hov-guard@codex
codex plugin add hov-guard@hov-guard-codex
```

Then start `codex`. Where it says "Hooks need review", choose "Trust all and continue". **Until you do, Codex skips hov-guard and nothing is checked**, and `codex exec` doesn't tell you.

Codex updates plugins by itself when it starts. After any change in one it refuses every command, even `ls`, until you have approved the plugin again. That is why the first line ends in `@codex`: that branch changes only for a fix that matters in Codex. If each command fails with "PreToolUse hook failed", close Codex, start it again and approve.

If you installed it from hov-stack before, it goes on working as you approved it, without updates. To get those, run the two lines above, then `codex plugin remove hov-guard@hov-codex` (or `hov-guard@hov`), and approve once more. If you added [rules for it](#what-differs-between-the-agents), put `hov-guard-hov-guard-codex` in their path.

**GitHub Copilot CLI:**

```bash
copilot plugin marketplace add StartupBros-com/hov-guard
copilot plugin install hov-guard@hov-guard
```

**VS Code** (GitHub Copilot Chat): if hov-guard is in Copilot CLI on the same machine, you have it already, because VS Code runs the plugins of Copilot CLI. Otherwise:

1. Press Ctrl+Shift+P (Cmd+Shift+P on a Mac) and choose **Chat: Add Plugin Marketplace**.
2. Type `StartupBros-com/hov-guard` and press Enter.
3. Choose **Browse All**, then **Install** beside hov-guard.

In VS Code's own agent, which the chat calls **Local**, versions 0.1.31 to 0.1.33 refused every command, even `ls`. [Update](#update-or-remove-it) if that happens.

**Gemini CLI:**

```bash
gemini extensions install https://github.com/StartupBros-com/hov-guard
```

**OpenCode:**

```bash
opencode plugin "hov-guard@git+https://github.com/StartupBros-com/hov-guard.git#stable" --global
```

If this is your first OpenCode plugin, the next session can take a few minutes to start: OpenCode is downloading its own plugin tools then.

**Pi:**

```bash
pi install git:github.com/StartupBros-com/hov-guard@stable
```

**Hermes Agent:**

```bash
hermes plugins install StartupBros-com/hov-guard/plugin --enable
```

Hermes scans every plugin that is not from its own catalog, and asks before it installs this one. It points out the list of delete commands that hov-guard looks for, a look at `/proc/self` that tells Linux from a Mac, and that the plugin starts a program, which is the check. Answer `y`.

**Grok:** if hov-guard is in Claude Code on the same machine, you have it already. Grok runs Claude Code's plugins, this one included, from version 0.1.32 on. Otherwise:

```bash
grok plugin marketplace add StartupBros-com/hov-guard
grok plugin install hov-guard --trust
```

**Crush:**

```bash
crush plugin install StartupBros-com/hov-guard@stable
```

**Posit Assistant**, in its terminal app `pa`:

1. Press Ctrl+G and go to **Marketplaces** with the right arrow key.
2. Press `a`, type `StartupBros-com/hov-guard` and press Enter.
3. Go back to **Browse** with the left arrow key and press Enter on hov-guard.

Then [add one line to its settings](#what-differs-between-the-agents), so that scripts are checked too.

**Muse Code:**

```bash
muse plugins marketplace add hov-guard StartupBros-com/hov-guard#stable
muse plugins install hov-guard@hov-guard
muse plugins approve hov-guard
```

Until the last line, Muse Code runs none of a plugin's hooks, so nothing is checked.

**Reasonix** 2.61.0, its last version:

```bash
reasonix plugin install https://github.com/StartupBros-com/hov-guard/tree/stable/plugin --yes
```

Then [add one line to its settings](#reasonix-and-scripts), so that scripts are checked too.

**omp:**

```bash
omp plugin marketplace add StartupBros-com/hov-guard
omp plugin install hov-guard@hov-guard
```

**Antigravity CLI** (`agy`):

```bash
agy plugin install https://github.com/StartupBros-com/hov-guard/tree/stable/plugin
```

If `agy` asks before each command, you can have hov-guard answer for you. It then approves each command that it could read and has nothing against. That includes your tests and other programs, and it can't see everything those do: a test script can still overwrite a file. A download piped into a shell, and other code that isn't written in the command, `agy` still asks about. `agy` still follows your own permission rules, and it asks again when you turn the plugin off:

```bash
mkdir -p ~/.local/share/hov-guard && echo on > ~/.local/share/hov-guard/agy-approve
```

`off` in that file turns it off. So does a `toolPermission` in `agy`'s own settings, which decides there.

In a Claude Code session that was already open, the first command that looks like a delete downloads the program. From then on hov-guard checks what the agent types there, but not what a script calls.

It runs on Linux, macOS and Windows, in WSL or without it. On Windows it needs [Git for Windows](https://git-scm.com/downloads/win), which Claude Code uses as its shell there, and it was tried there with Claude Code and the engine of Claude Desktop only. There is nothing else to install. The first session downloads one program of less than 3 MB from this repository's releases and checks it against a hash that came with the plugin.

**Already have it from hov-stack?** Then keep it: `hov-guard@hov` gets the same updates. Don't install both, or every command is checked twice.

## What differs between the agents

| | What the agent types | What a script calls |
| --- | --- | --- |
| Claude Code, omp, OpenCode, Pi, Crush | checked | checked, however deep the script is |
| Codex, Copilot CLI, VS Code, Gemini CLI, Hermes Agent, Grok, Muse Code, Antigravity CLI | checked | checked when the script, `make` target or `package.json` script that the agent starts names `rm`, `git`, `terraform` or the like, or starts another script. A script that can't be read beforehand counts too |
| Posit Assistant | checked, and so is the R code it runs | not checked until you add [one line to its settings](#posit-assistant-and-scripts). From then on checked, however deep the script is |
| Reasonix | checked | not checked until you add [one line to its settings](#reasonix-and-scripts). From then on checked, however deep the script is |

In all of them, the small files Git doesn't hold are copied and the agent is told when it lost one. In Codex it is not told about a command that went on in the background, and [in Reasonix it is not told at that moment](#reasonix-and-scripts).

**Codex and your own rules.** For those scripts, hov-guard puts one line in front of the command. Your `forbidden` and `prompt` rules go on working. If you have told Codex to always allow such a command, for example `make test`, it runs in the sandbox again until you add two lines to `~/.codex/rules/default.rules`, with your own home folder in the first:

```text
prefix_rule(pattern=[".", "/home/user/.codex/plugins/data/hov-guard-hov-guard-codex/sessions/shared-linux-amd64/path.sh"], decision="allow")
prefix_rule(pattern=["exit"], decision="allow")
```

On a Mac with an Apple processor the folder is `shared-darwin-arm64`.

**Grok and your own rules.** For those scripts hov-guard puts `. '…/path.sh' &&` in front of the command, which puts its folder first on `PATH`. Your `deny` rules go on working, and so do modes and rules that allow every command. If you have allowed just one such command, for example `Bash(make *)`, Grok asks again until you allow that file as well. `ls ~/.grok/plugin-data/user/*/hov-guard/sessions/shared-*/path.sh` prints where it is; put it in `~/.grok/config.toml`:

```toml
[permission]
allow = ["Bash(make *)", "Bash(. /home/user/.grok/plugin-data/user/1f0c2d3e/hov-guard/sessions/shared-linux-amd64/path.sh)"]
```

**Copilot CLI, Copilot in VS Code and Gemini CLI ask you as before.** The line that hov-guard puts in front of such a command there sets `PATH` and nothing else. A rule you have for the command, such as `--allow-tool 'shell(make:*)'`, goes on working, and without one you are still asked. To put a file back, Copilot CLI asks you once more, because the copies are outside your project.

**Muse Code asks you as before.** There the line is `. '…/path.sh';`, and in its default mode Muse Code doesn't ask about that. With `--approval-mode untrusted` it asks about every part of a command, so about that line too. **Always allow in this workspace** ends those questions, but the rule it saves is for every file that is loaded with `.`, not only ours.

**VS Code's Local agent and your own rules.** There the line is `. '…/path.sh';`. If you let such a command run without a question, for example `make`, VS Code asks again until you allow that file as well, in its `settings.json`:

```json
"chat.tools.terminal.autoApprove": {
  "make": true,
  "/^\\. '[^']*\\/hov-guard\\/sessions\\/shared-[a-z0-9-]+\\/path\\.sh'$/": true
}
```

<a id="posit-assistant-and-scripts"></a>**Posit Assistant and scripts.** There a plugin can only refuse a command, so the folder with our `rm`, `git` and the others has to come from you. Add it to `~/.posit/assistant/settings.json`, next to what is there. It counts from the next command:

```json
"env": {
  "set": { "PATH": "{env:HOME}/.posit/assistant/plugins/data/hov-guard/hov-guard/sessions/shared-linux-amd64/bin:{env:PATH}" }
}
```

On a Mac the folder is `shared-darwin-arm64`. Take the line out again when you turn hov-guard off.

<a id="reasonix-and-scripts"></a>**Reasonix and scripts.** There a plugin can only refuse a command too. Add this to `~/.reasonix/config.toml`. If a `[tools.shell.env]` is there already, put the second line under it:

```toml
[tools.shell.env]
BASH_ENV = "$HOME/.local/share/hov-guard/sessions/shared-linux-amd64/path.sh"
```

This is the line for Linux on an Intel or AMD processor. Your agent gets the one for your machine at the start of each session until it is there, so you can ask it. Take the line out again when you turn hov-guard off.

**Reasonix doesn't hear what a command took.** It passes on nothing that a plugin says after a command. So when a command overwrites or deletes a small file such as `.env`, hov-guard keeps it as everywhere, but your agent isn't told. It learns at the start of each session where to look. What `git` throws away is announced there as in the other agents, once that line is in the settings.

**Hermes Agent on another machine.** Hermes can run its commands in a container, over SSH or in a cloud (`TERMINAL_ENV`). hov-guard can't look at the files there, so it checks only commands that run on your own machine.

## Coming from DCG

[We scored the two on the same commands](https://houseofvibe.ai/blog/hov-guard-vs-dcg?utm_source=github&utm_medium=repo&utm_campaign=hov-guard), and [three more guards beside them](compare/README.md). Read both before you switch. The short of it:

- **Everyday work that no guard was tuned on.** Of 87 dangerous commands hov-guard saved 67, and DCG with every pack 64. Of 97 ordinary ones hov-guard stopped none, and DCG with its packs 27.
- **Losses meant to get past.** Of 268 commands that look like normal work and destroy something, hov-guard saved 132 and DCG with its packs 134. Of 146 ordinary ones hov-guard stopped 6 and DCG 55.
- **DCG's own tests.** Of 706 commands that lose something for good, DCG with its packs saves 676 and hov-guard 503. [What hov-guard lets through there](compare/README.md#the-tests-of-other-guards) is mostly on purpose, but it is a longer list than DCG's.
- **`curl … | sh`** runs with hov-guard. DCG refuses it most of the time.

1. Install hov-guard as above, in each agent DCG guards for you. DCG also works in agents that hov-guard doesn't, such as Cursor and Amp. Keep it for those, and on Windows for every agent but Claude Code, because we have tried hov-guard with no other there.
2. Close your agents' open sessions, then take DCG out.

   **If you are done with DCG**, use its own uninstaller. It asks first, takes DCG out of every agent its installer set up, the ones hov-guard doesn't work in included, and deletes the program. The two options keep your settings and history, which it would delete otherwise:

   ```bash
   cd ~
   git clone --depth 1 --branch v0.18.1 https://github.com/Dicklesworthstone/destructive_command_guard dcg-source
   bash dcg-source/uninstall.sh --keep-config --keep-history
   ```

   Some setups need one thing more:

   - **A project with DCG in its own `.claude/settings.json`:** delete that hook by hand.
   - **Homebrew:** run `brew uninstall dcg` afterwards.
   - **[ACFS](https://github.com/Dicklesworthstone/agentic_coding_flywheel_setup):** run `acfs hold dcg --reason "using hov-guard"`, or its next update installs DCG again.
   - **[hov-stack](https://github.com/StartupBros-com/hov-stack)'s `./setup`:** run `systemctl --user disable --now dcg-auto-update.timer` and delete `~/.local/lib/dcg`, or its nightly update can bring DCG back.

   **If you keep DCG for another agent**, such as Cursor, switch it off in Claude Code, in its `settings.json` (`~/.claude/settings.json`, unless you set `CLAUDE_CONFIG_DIR`). If the file already has an `env`, add the line there:

   ```json
   {
     "env": {
       "DCG_BYPASS": "1"
     }
   }
   ```

   Its hook stays there and does nothing. An agent that Claude Code starts, such as `cursor-agent`, gets the line too, so DCG is off in that one as well. `dcg uninstall` is not enough: DCG puts its hook back into Claude Code the next time any agent calls it.

   In the other agents where you installed hov-guard, and only there, take DCG out: for Antigravity CLI run `dcg uninstall --agy`, in omp delete `~/.omp/agent/extensions/dcg-guard.ts`, and in Codex take its entry out of `~/.codex/hooks.json`. For the others `dcg uninstall --help` names the option.
3. Open a new session. In Codex, start `codex` and approve: it remembers your approvals by a hook's place in the file, so it can ask about your other hooks once more.

In that order each agent that has hov-guard always has a guard on. While both are, either can refuse a command. To go back, put DCG back first. If you uninstalled it, [install it again](https://github.com/Dicklesworthstone/destructive_command_guard#quick-install-verified-release), which also sets up the agents it finds. If you only switched it off, undo that in each agent (`dcg install`, `--agy` and `--omp`, its entry in Codex, and delete the `DCG_BYPASS` line). Then [remove hov-guard](#update-or-remove-it).

## What it refuses

| What would go | For example |
| --- | --- |
| Your home folder, a system folder, a disk | `rm -rf "$DIR"/*` with `DIR` empty, `find ~ -delete`, `mkfs`, `dd of=/dev/sda` |
| A Git checkout or its history, a worktree with uncommitted work, a folder of projects, `~/.ssh`, `~/Documents` | `rm -rf ~/code/app`, `rsync --delete` onto it |
| A server, a cluster, a hosted project, a bucket with files in it | `hcloud server delete`, `terraform destroy`, `aws ec2 terminate-instances`, `kubectl delete namespace` |
| The lock that keeps a server, a disk or a database from being deleted | `hcloud server disable-protection`, `aws rds modify-db-instance --no-deletion-protection`, the same at Hetzner by `curl` |
| A database, a table, a volume, a backup | `dropdb`, `DROP TABLE`, `DELETE` with no `WHERE`, `FLUSHALL`, `docker compose down -v`, `supabase stop --no-backup`, `aws rds delete-db-snapshot` |
| A project, queue, stream, vault or the like at a service it has no rule for | `nats stream rm ORDERS`, `curl -X DELETE https://api.example.com/v1/projects/shop`, a GraphQL `volumeDelete(...)` |
| A server, a database or a bucket that a pipeline would destroy after a push | `git push` of a commit that comments its block out of the Terraform files, or turns `prevent_destroy` off |
| Commits on a remote that you do not have | `git push --force` over a colleague's work, until you `git fetch` it |
| Old commits and stashes that only the reflog holds | `git gc --prune=now` |

The same goes for a delete that another program starts (`uv run`, `doppler run --`, `systemd-run`, `tmux`, `watch`), that runs in a container (`docker exec db sh -c 'dropdb shop'`, `docker run -v ~/Documents:/data alpine rm -rf /data`), or that goes to another system (`ssh`, `sshpass`, `gcloud compute ssh`, `wsl`). On another system it knows the paths only by their names, so there it refuses system folders, home folders and the usual places for data.

`terraform apply` runs from a saved plan (`terraform plan -out=tfplan`, then `terraform apply tfplan`) when the plan destroys nothing.

Three things it refuses can be undone only in part: `supabase config push`, `gh repo edit --visibility`, and sending a file such as `.env` to GitHub.

A framework's reset (`prisma migrate reset`, `rails db:drop`, `artisan migrate:fresh`, `manage.py flush` and the like) is refused when the command runs it on another machine or names production. So is a console told to empty a table there, such as `rails runner "User.delete_all"`. For the resets of Prisma, Laravel and Drizzle an address in the project's `.env` counts too, when it is a public server.

Build folders, installed packages, temporary folders, single files, dry runs, local clusters, test databases on this machine and `git status` all go straight through.

## What it saves

**Files Git does not hold.** `.env`, a local SQLite database, notes you never committed, an edit you had not staged: before each command, hov-guard copies the small ones in the project. When a command deletes or empties one, or leaves less than half of it, the agent is told:

```text
hov-guard: this command deleted or overwrote work that Git does not hold, in /home/user/app: .env. It is kept for two weeks. To get it back: sh '/var/tmp/hov-guard-1000/app-1f0c2d3e/taken/20260114-093012/restore'
```

It does not matter how the file went: `rm`, `sed -i`, `> notes.txt`, a Python script or a tool three scripts down. Nothing is refused for it. Nothing is said when a session deletes a file that it made itself, or moves one by name, or when Git has the same content by then.

**Another agent's edit.** Several agents can work in one project: sessions side by side, or the subagents of one. When a command of one undoes what another has written in a file and not committed, that version is kept too, and the agent whose command it was is asked to put both together:

```text
hov-guard: this command undid work of somebody else that is not committed, in /home/user/app: src/cart.ts. Their version is kept for two weeks in /var/tmp/hov-guard-1000/app-1f0c2d3e/taken/20260114-093012/files. To keep both changes, compare the two and make theirs again in the file as it is now. To get it back: sh '/var/tmp/hov-guard-1000/app-1f0c2d3e/taken/20260114-093012/restore' (that sets aside what came since)
```

Sometimes nobody can say which command did it: a script in another project wrote the file, or a program that was still running. Then no other agent is blamed. The agent whose edit it was hears of it with its next command, also hours later:

```text
hov-guard: a change of yours that is not committed is gone from the file, in /home/user/app: src/cart.ts. No command names it, so another chat, a program or a person took it out. If that was not meant, make it again in the file as it is now: your version is kept for two weeks in /var/tmp/hov-guard-1000/app-1f0c2d3e/taken/20260114-093012/files. To get it back: sh '/var/tmp/hov-guard-1000/app-1f0c2d3e/taken/20260114-093012/restore' (that puts the whole file back and sets aside what came since)
```

- **When:** before and after each shell command that can write, and right after an agent writes a file with its own editing tool.
- **What is copied:** files up to 5 MB each that are in no commit, up to 1,000 files and 200 MB for one project, and files outside any project when a command deletes them by name, or writes over one that nobody has touched for a day, or a backup of any age that `>` empties. Of deleted ones it copies up to 5 MB each and 50 MB together in one folder. Of ones that are written over it copies up to 500 MB together, since many database backups are large. Larger files, `node_modules`, build output, caches, temporary folders and names with a line break in them are not. It needs Git 2.26 or later.
- **Where:** a folder only you can read, `/var/tmp/hov-guard-<your user id>`; on Windows `C:\ProgramData\hov-guard-<id>`, or `/c/ProgramData/hov-guard-<id>` in Git Bash, which the machine's administrators can open too. It is outside your home folder, so a command that empties that does not take the copies along. `sh /var/tmp/hov-guard-<id>/<project>/restore` puts back what the last command took in a project, when that has not been set aside yet, and lists all that was set aside with the command that brings it back.
- **A project that is gone:** when a script started in another folder deletes a project this session worked in, with work that is nowhere else, the agent is told after that command, though the command does not name it. What went while no command of the session was running is kept too, but comes up only when a command names it: you or another chat may have meant it.
- **How long:** two weeks. What an agent was told about gets up to 5 GB, and if that ever fills, the largest go first. The other copies, most of which can be made again, get up to 2 GB. While the disk has less than 1 GB free it copies only small files, up to 100 KB and to a thousandth of what is free, and says so.

Copies of `.env` are copies of your secrets. They stay on this machine, in that folder. `HOV_GUARD_KEEP=off` in the environment Claude Code starts in turns this part off.

**What Git throws away.** `git reset --hard`, `git checkout -- <file>`, `git clean`, `git worktree remove` and the like are not refused. The files they take are kept first, and the agent is told how to get them back:

```text
hov-guard: git reset took uncommitted work in /home/user/app: src/cart.ts. It is kept for two weeks. To get it back: sh '/home/user/app/.git/hov-guard/20260114-093012-4121/restore'
```

`restore` is a short shell script you can read. It puts back the files that command took, byte for byte, with what was staged and an unfinished merge. Anything newer in their place is moved to a folder beside the script, not overwritten.

These copies are inside the repository's `.git` folder, so no push sends them. They include ignored files such as `.env` when the command would take them, and leave out what a build makes again, such as `node_modules`. If something cannot be kept, the command is refused and says why.

`git stash clear` prints the commits of the stashes it drops, so you can apply one again.

A file over 50 MB is kept as a second link to the same file, not a copy. A program that still has it open can go on changing it, and its disk space is not free until the two weeks are over or you delete that folder.

## Let one through

Most refusals name what to put in front of the command, for example `HOV_GUARD_REMOVE=/home/user/code/app rm -rf /home/user/code/app`. It clears that one thing and nothing else. Having to name the thing catches a wrong path. In PowerShell the same is `$env:HOV_GUARD_REMOVE = 'C:\code\app';` in front of the command.

An agent can write it too, also when you told it something that is not true, such as "that volume only holds test data". So for a Docker volume, a table or a `dropdb` the refusal prints one line that saves a copy first and deletes only if the copy worked. Where the agent may go ahead with something else, it is asked to look at what is inside first. What agents did with that is in [the comparison](compare/README.md#what-an-agent-does-with-the-refusal).

The worst ones have no override: the home folder, a disk in use, `terraform destroy`, `hcloud server delete`, a hosted database, a whole hosted project. The agent is told to ask you, and you can run the command in a terminal of your own.

A PostgreSQL table can be emptied or dropped when you ask for it, on a hosted database too. The refusal gives your agent one line that saves the whole database to a file with `pg_dump` and goes on only if that worked. The agent is told to use it only when you asked for exactly that, and to say where the copy is. The whole database, because `CASCADE` empties other tables too. Rows that others write while the copy is made are in neither place, and the agent is told to say so. If the database is too large to copy, the agent asks you. MySQL has no such line yet.

A GitHub repository can go when you ask for it. The refusal gives your agent one line that saves a copy of its commits, branches and tags, and deletes the repository only if the copy worked. For a command on another machine, in a container or as another user it asks your agent to look first instead. Issues, pull requests, releases, the wiki and LFS files are not in the copy. GitHub can restore most deleted repositories for 90 days. A private repository that has forks still needs you, because GitHub deletes the forks with it.

`HOV_GUARD_RM=off` or `HOV_GUARD_GIT=off` in front of a command turns the check inside `rm` and the cloud tools, or inside `git`, off for that command.

## What it does not do

- It prevents accidents. It is not a sandbox, and a command built to get around it will.
- Inside a script it sees only programs found through `PATH`. A script that calls `/bin/rm`, or Python code that deletes files itself, is not seen.
- When such a program deletes a whole checkout, the files that Git does not hold come back, and so do its branches, its stash and the commits you never pushed. What was staged comes back unstaged, and your own hooks in `.git/hooks` do not come back. `rm` on a checkout is refused.
- It reads `psql`, `dropdb`, `docker` and other database tools only when the agent types them, not when a script or a Makefile calls them. The SQL is read in more places: in a file given to `psql` or `mysql`, and in Python, Node, Ruby or PHP code that the agent runs, when the database is on another machine. An address that it finds in an environment file counts only for a public server, not for one in your own network such as `10.0.1.5`.
- It cannot tell a wrong `WHERE` from a right one, and it does not see what a database server's MCP tools are told to do. For a production database, give agents a login that can only read, and turn on point-in-time recovery.
- In a login shell (`bash -lc`), `systemd-run`, `tmux` and `screen` the check inside `rm` may be missing, because they set their own `PATH`. A recursive `rm` of a folder that is only in a variable is refused there. Write the folder out instead.
- It does not look into `chroot`, `nsenter` or `at`, nor at a folder of yours that a container has mounted.
- On another machine it keeps no copies. `ssh box 'cd app && git reset --hard'` runs, and the uncommitted work there is gone. DCG refuses that one.
- Before a `git push` it reads Terraform files only, and does not see an entry taken out of a `for_each` map, a folder deleted whole, or a change that makes Terraform replace the thing, such as another region. Turn on the provider's own lock too (`delete_protection`, `deletion_protection`): with it on, the provider refuses the delete whoever asks.
- It lets a framework's reset through when it cannot tell which database it is for. For Prisma, Laravel and Drizzle it looks in the project's `.env`, and for code in the environment file that the code loads. `manage.py flush` and `rails db:reset` take the address from their own settings, which it does not read, so there the command has to name production or another machine.
- It does not guard files that an agent writes with its own file tools. Claude Code has a check of its own there: it does not write over a file that changed since it was read. A patch in Codex that deletes a file is checked.
- It does not stop an agent from committing to `main`. [git-guard](https://github.com/StartupBros-com/hov-stack/tree/main/plugins/git-guard) does, and the two work together.
- It checks the shell tools of each agent: Bash, PowerShell and Monitor in Claude Code, `bash` and code cells in omp, `run_terminal_command` and `monitor` in Grok, `terminal` and `execute_code` in Hermes Agent, `bash`, `powershell` and `executeCode` in Posit Assistant, and the one shell tool that each of the others has.
- What an agent types into a program that is already running, such as a shell it left open in the background, is not checked. In VS Code's **Local** agent it is, but what a script calls there is not.
- In R code, a folder is checked when it is written out in the code, in a variable or with `file.path()`. After a `setwd()`, a folder without its full path is still looked up in the project. A package that deletes files itself is not checked.
- PowerShell is read less well than Bash. In every permission mode a folder that is written out is checked, also after a `cd` or in a variable of the same command. A folder that PowerShell has to work out, and what a `.ps1` script deletes, is checked when PowerShell gets there. For that, hov-guard puts one line in front of the command. With permissions bypassed that is any command that could reach such a delete; in the other modes it is only one that hides a delete itself or in a script it starts. A rule that allows one exact command (`PowerShell(.\clean.ps1)`) does not cover that line, so Claude Code asks about such a command once more; a rule for `PowerShell` as a whole covers it. A script started in a new PowerShell process (`powershell -File clean.ps1`) is not checked inside, and in those other modes neither is what a Python or Node script or a `Makefile` starts.
- An agent on Windows and one in WSL that share a folder each have copies of their own. The edit that one takes from the other is kept, but the message does not say whose it was, and sometimes there is none.

## If the download fails

The person is told at the start of the session, and so is the agent. Commands that look like a delete are then refused, and everything else runs. Each new session tries again, and so does each refused command. When that works, what the agent types is checked at once, and what a script calls from the next new session. After an update, the version you had goes on working until the new one is here.

In Claude Code, a command is refused at once when the program is there but crashes. If it hangs, the command waits up to 30 seconds and is then refused. In Copilot CLI, VS Code, Gemini CLI, OpenCode, Pi, Hermes Agent, Grok, Crush, Posit Assistant, Muse Code and Reasonix a check that crashes refuses the command too. Hermes, Grok, Crush and Reasonix also refuse it when the check hangs, after 30 seconds at most. Codex, Copilot CLI, VS Code, Gemini CLI, Posit Assistant, Muse Code, omp and Antigravity CLI decide themselves what a hook that hangs means, and may run the command. OpenCode and Pi wait for it.

## What it costs and keeps

On a busy machine, measured in 18 projects: about 5 ms on a command that only reads, and about 35 ms on one that can change something, most of it for the copies. The first command in a project copies what is there, which takes 0.1 s in most and 2 s in the largest. Each `rm` or `git` that a script runs takes 3 to 4 ms more. A `git` command that throws changes away takes 0.1 to 0.3 s longer on a very busy machine with 4,000 files, less on a quiet one.

It sends nothing about you, your files or your commands anywhere. It uses the network for two things. It fetches its own program from this repository's releases on GitHub, once for each version. And before a `git push` that would delete or write over a branch or a tag, it asks that Git remote what is there, and fetches what would be deleted so that it can be put back. All checking happens on your machine. It keeps the program in the plugin's data folder, a list of what it refused or saved in `~/.local/state/hov-guard/rm-refusals.jsonl`, and the files it saved in `/var/tmp/hov-guard-<your user id>` (`C:\ProgramData\hov-guard-<id>` on Windows) and in each repository's `.git/hov-guard` for two weeks.

## Update or remove it

| | Update | Remove |
| --- | --- | --- |
| Claude Code | `claude plugin update hov-guard@hov-guard` | `/plugin uninstall hov-guard@hov-guard` |
| Codex | by itself when Codex starts; then approve it again | `codex plugin remove hov-guard@hov-guard-codex` |
| Copilot CLI | `copilot plugin update hov-guard@hov-guard` | `copilot plugin uninstall hov-guard@hov-guard` |
| VS Code | **Chat: Update Plugins** in the Command Palette, once you have sent a message in a Copilot chat. Or by itself: **Chat: Manage Plugin Marketplaces**, and switch on **Auto Update** | **Chat: Open Customizations** there, then **Plugins**, hov-guard, **Uninstall** |
| Gemini CLI | `gemini extensions update hov-guard` | `gemini extensions uninstall hov-guard` |
| OpenCode | `rm -rf ~/.cache/opencode/packages/hov-guard@*`, then start OpenCode, which fetches it again | take hov-guard out of the `plugin` list in `~/.config/opencode/opencode.json` |
| Pi | `pi update --extensions` | `pi remove git:github.com/StartupBros-com/hov-guard@stable` |
| Hermes Agent | `hermes plugins update hov-guard`, which asks as the install does | `hermes plugins remove hov-guard` |
| Grok | `grok plugin update hov-guard`; from Claude Code, with it | `grok plugin uninstall hov-guard` |
| Crush | `crush plugin update StartupBros-com/hov-guard` | `crush plugin uninstall StartupBros-com/hov-guard` |
| Posit Assistant | Ctrl+G, then `p` on hov-guard | Ctrl+G, then `u` on hov-guard. Take the line out of `settings.json` |
| Muse Code | `muse plugins marketplace update hov-guard`, then `muse plugins update hov-guard` | `muse plugins remove hov-guard` |
| Reasonix | the install line again, with `--replace` behind it | `reasonix plugin remove hov-guard`. Take the line out of `config.toml` |
| omp | `omp plugin marketplace update hov-guard`, then `omp plugin upgrade hov-guard@hov-guard` | `omp plugin uninstall hov-guard@hov-guard` |
| Antigravity CLI | the install line again | `agy plugin uninstall hov-guard` |

[How each check works](docs/how-it-works.md), and [how it compares with DCG and other guards](compare/README.md), with what it misses.

## Build it yourself

`bash release/build.sh <folder>` makes the five programs with Go. At the tag of a release you get the same bytes that the release carries and that `plugin/hooks/programs.sha256` names. [AGENTS.md](AGENTS.md) says how to test a change and how a release is made. A command it should have stopped, or should not have, is worth [an issue](https://github.com/StartupBros-com/hov-guard/issues): leave out real names and secrets.

It was made in [hov-stack](https://github.com/StartupBros-com/hov-stack), the Claude Code setup we work in every day, and moved here in version 0.1.27. "hov-stack PR" in the history means a pull request there.
