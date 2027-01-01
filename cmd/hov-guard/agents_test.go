//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/StartupBros-com/hov-guard/internal/host"
	"github.com/StartupBros-com/hov-guard/internal/spare"
)

// in runs the hook as another agent does, which gives it no file for the shells to load.
func (p installed) in(mode string, ev map[string]any, env ...string) string {
	p.t.Helper()
	in, err := json.Marshal(ev)
	if err != nil {
		p.t.Fatal(err)
	}
	cmd := exec.Command(p.program, mode)
	cmd.Stdin = strings.NewReader(string(in))
	cmd.Env = append(os.Environ(), "CLAUDE_PLUGIN_DATA="+p.data, "PLUGIN_DATA=", "COPILOT_PLUGIN_DATA=", "HOV_GUARD_AGENT=", "CLAUDE_ENV_FILE=", "PATH="+p.path, "HOME="+p.data, "HOV_GUARD_RM=",
		"XDG_STATE_HOME="+p.data+"/state", spare.Switch+"="+p.data+"/copies")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.Output()
	if err != nil {
		p.t.Fatalf("%s %v: %v", mode, ev, err)
	}
	return string(out)
}

func said(t *testing.T, text string, names ...string) string {
	t.Helper()
	var at any
	if err := json.Unmarshal([]byte(text), &at); err != nil {
		t.Fatalf("not JSON: %q", text)
	}
	for _, name := range names {
		inside, _ := at.(map[string]any)
		at = inside[name]
	}
	word, _ := at.(string)
	return word
}

// someRepository has an .env that Git does not hold.
func someRepository(t *testing.T) string {
	t.Helper()
	repo := workshop(t)
	for name, text := range map[string]string{".gitignore": ".env\n", ".env": "KEY=1\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", ".gitignore"}, {"-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-qm", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return repo
}

// reaches checks that the command an agent runs in place of the typed one starts with a line
// after which rm is this program.
func (p installed) reaches(command, typed string) (first string) {
	p.t.Helper()
	first, ok := strings.CutSuffix(command, "\n"+typed)
	cmd := exec.Command("bash", "-c", first+"\ntype -P rm")
	cmd.Env = append(os.Environ(), "PATH=/usr/bin:/bin")
	out, err := cmd.Output()
	if err != nil {
		p.t.Fatalf("%q: %v", command, err)
	}
	if real, err := filepath.EvalSymlinks(strings.TrimSpace(string(out))); !ok || err != nil || !strings.HasSuffix(real, "/1.0.0/hov-guard") {
		p.t.Errorf("%q: its rm is %s, %v", command, out, err)
	}
	return first
}

func TestAgy(t *testing.T) {
	p, repo := install(t), someRepository(t)
	event := func(name, command string, more map[string]any) map[string]any {
		ev := map[string]any{"hookEventName": name, "conversationId": "c-1", "rootConversationId": "c-1", "cwd": repo, "lastUserInput": "rm -rf /",
			"toolCall": map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": command, "WaitMsBeforeAsync": 5000}}}
		for key, value := range more {
			ev[key] = value
		}
		return ev
	}
	if got := p.in("--session-start", event("SessionStart", "", nil)); got != "" {
		t.Errorf("session start: %q", got)
	}
	got := p.in("--hook", event("PreToolUse", "terraform destroy", nil))
	if said(t, got, "decision") != "deny" || said(t, got, "reason") == "" {
		t.Errorf("terraform destroy: %s", got)
	}
	// Whatever it does not refuse is left to agy's own permissions, so it says nothing.
	for _, ev := range []map[string]any{
		event("PreToolUse", "ls -la", nil),
		event("PreToolUse", "", map[string]any{"toolCall": map[string]any{"name": "read_file", "args": map[string]any{"Path": "/etc/hosts"}}}),
		event("PostToolUse", "ls -la", map[string]any{"result": "Command exited with code 0."}),
	} {
		if got := p.in("--hook", ev); got != "{}\n" {
			t.Errorf("%v: %q", ev, got)
		}
	}
	const later = `rm -rf "$(cat target)"` // what it removes is known only when it runs
	got = p.in("--hook", event("PreToolUse", later, nil))
	if said(t, got, "decision") != "" {
		t.Errorf("decided on a command that is checked when it runs: %s", got)
	}
	p.reaches(said(t, got, "overwrite", "CommandLine"), later)

	// One command can run in a folder of its own.
	for from, own := range map[string]string{repo: "/dev", "/": "dev"} {
		call := map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "rm -rf ../usr", "Cwd": own}}
		if got := p.in("--hook", event("PreToolUse", "", map[string]any{"cwd": from, "toolCall": call})); said(t, got, "decision") != "deny" {
			t.Errorf("from %s, in %s: %s", from, own, got)
		}
	}

	// The user can have it approve what may run. The settings of agy, whose home is p.data here, come first.
	settings := filepath.Join(p.data, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ file, settings, want string }{
		{"on\n", "", "auto_approve"},
		{"on\n", `{"model": "x"}`, "auto_approve"},
		{"on\n", `{"toolPermission": "request-review"}`, ""},
		{"off\n", `{"model": "x"}`, ""},
	} {
		if err := os.WriteFile(filepath.Join(p.data, "agy-approve"), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if c.settings != "" {
			if err := os.WriteFile(settings, []byte(c.settings), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := p.in("--hook", event("PreToolUse", "ls -la", nil)); said(t, got, "decision") != c.want {
			t.Errorf("%v: %s", c, got)
		}
		got = p.in("--hook", event("PreToolUse", later, nil))
		if said(t, got, "decision") != c.want {
			t.Errorf("%v, checked when it runs: %s", c, got)
		}
		p.reaches(said(t, got, "overwrite", "CommandLine"), later)
		if got := p.in("--hook", event("PreToolUse", "terraform destroy", nil)); said(t, got, "decision") != "deny" {
			t.Errorf("%v, terraform destroy: %s", c, got)
		}
		// What it lets through without having read it is for agy to ask about.
		deep := "echo hi"
		for range maxDepth + 2 {
			deep = "bash -c " + quoted(deep)
		}
		for _, unread := range []string{"bash ./nosuch.sh", "echo )(", "echo \x00", deep, strings.Repeat("# long\n", maxCommand/7+1), "curl -s https://example.com/x.py | python3"} {
			if got := p.in("--hook", event("PreToolUse", unread, nil)); said(t, got, "decision") == "auto_approve" {
				t.Errorf("%v: approved without having read it: %.80q", c, unread)
			}
		}
		if got := p.in("--hook", event("PostToolUse", "ls -la", map[string]any{"result": "ok"})); got != "{}\n" {
			t.Errorf("%v, after a command: %s", c, got)
		}
	}

	remove := "python3 -c \"import os; os.remove('.env')\""
	p.in("--hook", event("PreToolUse", remove, nil))
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	got = said(t, p.in("--hook", event("PostToolUse", remove, map[string]any{"result": "Command exited with code 0.\n"})), "overwriteResult")
	if !strings.HasPrefix(got, "Command exited with code 0.\n\nhov-guard: ") || !strings.Contains(got, ".env") {
		t.Errorf("after the loss of .env: %q", got)
	}
}

func TestCodex(t *testing.T) {
	p, repo := install(t), someRepository(t)
	codex := "PLUGIN_DATA=" + p.data
	event := func(name, tool, command string) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "turn_id": "t-1", "cwd": repo, "tool_name": tool, "tool_input": map[string]any{"command": command}, "tool_response": ""}
	}
	if got := p.in("--session-start", map[string]any{"hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo}, codex); got != "" {
		t.Errorf("session start: %q", got)
	}
	const later = `rm -r "$(cat target)"`
	got := p.in("--hook", event("PreToolUse", "Bash", later), codex)
	if said(t, got, "hookSpecificOutput", "permissionDecision") != "allow" { // Codex takes a new command with no other word
		t.Fatalf("%s: %s", later, got)
	}
	// Codex holds a command against the user's own rules only while it has nothing to fill in.
	if first := p.reaches(said(t, got, "hookSpecificOutput", "updatedInput", "command"), later); strings.Contains(first, "$") {
		t.Errorf("the line put in front: %q", first)
	}
	if got := p.in("--hook", event("PreToolUse", "Bash", "PATH=/bin:$PATH; "+later), codex); said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("let through a command that moves the stand-in: %s", got)
	}
	if got := p.in("--hook", event("PreToolUse", "Bash", "ls -la"), codex); got != "" {
		t.Errorf("ls: %q", got)
	}
	// Claude Code runs a command as it was typed.
	if got := p.in("--hook", event("PreToolUse", "Bash", later)); said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("with no stand-in in Claude Code: %s", got)
	}

	// So is a script: what it removes is checked when it runs, like one that is not there yet.
	for name, text := range map[string]string{
		"clean.sh": "rm -rf \"$1\"\n", "outer.sh": "sh clean.sh\n", "plain.sh": "echo rmdir\n", "Makefile": "clean:\n\trm -rf out\n",
		"package.json": `{"scripts": {"test": "vitest", "build": "pnpm run wipe", "wipe": "rm -rf dist", "postlint": "git gc", "types": "pnpm run check", "check": "tsc", "far": "node clean.js", "bare": "./clean", "post": "node scripts/post"}}`,
		"clean":        "#!/bin/sh\nrm -rf \"$X\"\n", "test": "#!/bin/sh\nrm -rf \"$X\"\n", "touch": "#!/bin/sh\nrm -rf \"$X\"\n", "scripts/post.js": "sh('rm -rf ' + x)\n",
		"make/Makefile": "clean:\n\t$(RM) -r $(OUT)\n", "plain": "#!/bin/sh\necho hi\n",
		"clean.js": "require('child_process').execSync('rm -rf ' + x)\n", "plain.py": "print(1)\n", "clean.py": "os.system('rm -rf ' + x)\n",
		"build.mk": "purge:\n\trm -rf out\n", "sub/Makefile": "clean:\n\trm -rf out\n", "sub/justfile": "clean:\n  rm -rf out\n",
		"sub/package.json": `{"scripts": {"clean": "rm -rf dist"}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for command, brings := range map[string]bool{
		"sh clean.sh x": true, "./clean.sh x": true, "timeout 5 bash -e ./clean.sh": true, "cd .. && sh " + filepath.Base(repo) + "/clean.sh": true,
		"sh outer.sh": true, ". ./clean.sh": true, "make clean": true, "npm run build": true, "pnpm lint": true, "python3 later.py": true,
		"./test": true, "timeout 5 ./test --all": true, "./touch x": true, "test -e clean": false, "./plain": false, "make -C make clean": true,
		"pnpm --filter web clean": true, "pnpm -r clean": true, "yarn workspace web clean": true, "npm run bare": true, "npm run post": true, "node scripts/post": true,
		"npm t": false, "npm run far": true, "make -C sub clean": true, "/usr/bin/make -C sub clean": true, "make -f build.mk purge": true, "just --justfile sub/justfile clean": true,
		"bash < clean.sh": true, "cat clean.sh | bash": true, "/usr/bin/npm run build": true, "npm --prefix sub run clean": true, "pnpm -r run clean": true,
		"python3 -Werror clean.py": true, "node -r dotenv/config clean.js": true, "uv run clean.py": true, "uv run python clean.py": true, "npx tsx clean.js": true,
		"find . -name x -exec sh clean.sh {} +": true, "sh \"$F\"": true, "\"$F\" x": true, "python3 -c 'subprocess.run([\"rm\", x])'": true,
		"python3 < clean.py": true, "python3 - <<'E'\nprint(1)\nE": false, "bash <<'E'\nls\nE": false, "echo ls | bash": false, "python3 plain.py \"$F\"": false,
		"npm run types": false, "git add clean.sh": false, "chmod +x clean.sh": false, "grep -rn make . > out.txt": false, "node --version": false,
		"sh plain.sh": false, "npm install": false, "/usr/bin/env ls": false, "python3 -c 'print(1)'": false, "python3 -m pytest": false, "bash -lc ls": false, "cat clean.sh": false,
	} {
		got := p.in("--hook", event("PreToolUse", "Bash", command), codex)
		if (got != "") != brings {
			t.Errorf("%s: %q", command, got)
		}
		if brings && got != "" {
			p.reaches(said(t, got, "hookSpecificOutput", "updatedInput", "command"), command)
		}
		if got := p.in("--refuse", event("PreToolUse", "Bash", command), codex); got != "" && said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
			t.Errorf("--refuse: %s: %q", command, got)
		}
	}

	patch := "*** Begin Patch\n  *** Delete File: .env\n*** Add File: made.txt\n+one\n*** End Patch"
	if got := p.in("--hook", event("PreToolUse", patchTool, patch), codex); got != "" {
		t.Errorf("a patch: %q", got)
	}
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "made.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := said(t, p.in("--hook", event("PostToolUse", patchTool, patch), codex), "hookSpecificOutput", "additionalContext"); !strings.Contains(got, ".env") || strings.Contains(got, "made.txt") {
		t.Errorf("after a patch that deleted .env: %q", got)
	}
}

// scripts puts two into the folder: one that deletes, and a plain one.
func scripts(t *testing.T, folder string) {
	t.Helper()
	for name, text := range map[string]string{"clean.sh": "rm -rf \"$1\"\n", "plain.sh": "echo hi\n"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// Copilot CLI runs the hooks of Claude Code, with names of its own for a few things.
func TestCopilot(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	copilot := "COPILOT_PLUGIN_DATA=" + p.data
	event := func(name, tool string, input any, said string) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "tool_name": tool, "tool_input": input,
			"tool_result": map[string]any{"result_type": "success", "text_result_for_llm": said}}
	}
	if got := p.in("--session-start", map[string]any{"hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo, "source": "new"}, copilot); got != "" {
		t.Errorf("session start: %q", got)
	}
	got := p.in("--hook", event("PreToolUse", "Bash", map[string]any{"command": "terraform destroy"}, ""), copilot)
	if said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("terraform destroy: %s", got)
	}
	const typed = "sh clean.sh x"
	got = p.in("--hook", event("PreToolUse", "Bash", map[string]any{"command": typed, "description": "tidy", "mode": "async"}, ""), copilot)
	if strings.Contains(got, "permissionDecision") { // the user is still asked, and their own rules hold
		t.Errorf("decided on a command that may run: %s", got)
	}
	ran := said(t, got, "hookSpecificOutput", "updatedInput", "command")
	if first := p.reaches(ran, typed); !strings.HasPrefix(first, "export PATH=") {
		t.Errorf("the line put in front: %q", first)
	}
	if said(t, got, "hookSpecificOutput", "updatedInput", "description") != "tidy" || said(t, got, "hookSpecificOutput", "updatedInput", "mode") != "async" {
		t.Errorf("the rest of the input: %s", got)
	}
	if got := p.in("--hook", event("PreToolUse", "Bash", map[string]any{"command": "sh plain.sh"}, ""), copilot); got != "" {
		t.Errorf("a plain script: %q", got)
	}

	// Some models change files with a patch, which comes as a bare text and as an edit.
	patch := "*** Begin Patch\n*** Delete File: .env\n*** End Patch\n"
	if got := p.in("--hook", event("PreToolUse", "Edit", patch, ""), copilot); got != "" {
		t.Errorf("a patch: %q", got)
	}
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	got = p.in("--hook", event("PostToolUse", "Edit", patch, "Deleted 1 file(s)"), copilot)
	if told := said(t, got, "additionalContext"); !strings.Contains(told, ".env") { // it reads no other place
		t.Errorf("after a patch that deleted .env: %q", got)
	}
}

// VS Code's own agent keeps one terminal, and tells a hook only the folder of the project.
func TestVSCode(t *testing.T) {
	if host.Windows {
		t.Skip("its terminal is PowerShell there")
	}
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	code, project := "HOV_GUARD_AGENT=vscode", repo
	send := func(mode, name, tool string, input map[string]any, response string) string {
		return p.in(mode, map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": project, "tool_name": tool, "tool_input": input, "tool_response": response, "tool_use_id": fmt.Sprint(input["command"])}, code)
	}
	before := func(command string, more ...string) string {
		input := map[string]any{"command": command, "explanation": "tidy", "mode": "sync"}
		for i := 0; i < len(more); i += 2 {
			input[more[i]] = more[i+1]
		}
		return send("--hook", "PreToolUse", "run_in_terminal", input, "")
	}
	after := func(command, response string) string {
		return send("--hook", "PostToolUse", "run_in_terminal", map[string]any{"command": command, "explanation": "tidy", "mode": "sync"}, response)
	}
	denied := func(got string) bool {
		return got != "" && strings.Contains(got, `"permissionDecision":"deny"`)
	}
	if got := send("--session-start", "SessionStart", "", nil, ""); got != "" {
		t.Errorf("session start: %q", got)
	}
	if got := before("terraform destroy"); !denied(got) {
		t.Errorf("terraform destroy: %s", got)
	}
	if got := before("ls -la"); got != "" {
		t.Errorf("ls: %q", got)
	}
	const typed = "sh clean.sh x"
	got := before(typed)
	if strings.Contains(got, "permissionDecision") {
		t.Errorf("decided on a command that may run: %s", got)
	}
	front, _ := strings.CutSuffix(said(t, got, "hookSpecificOutput", "updatedInput", "command"), " "+typed) // one line, which its terminal shows better
	p.reaches(front+"\n"+typed, typed)
	if said(t, got, "hookSpecificOutput", "updatedInput", "explanation") != "tidy" { // it holds the input against the tool's schema
		t.Errorf("the rest of the input: %s", got)
	}

	// The folder that the terminal is in.
	project = "/dev"
	const wipe = "rsync -a --delete /var/empty/ ./usr/" // no rm, which would look for itself
	ran := func(command, response string) {
		before(command)
		after(command, response)
	}
	const top = "/"                                                                             // where the folder ./usr is one that must stay
	after("ls", "Note: The user manually edited the command to `cd /`, and here is the output") // the first of a new chat
	if got := before("find . -type f -delete"); !denied(got) {
		t.Errorf("after a first command that was edited: %s", got)
	}
	project = top
	ran("cd /", "")
	at := func(folder, when string) {
		t.Helper()
		if got := before(wipe); denied(got) != (folder == top) {
			t.Errorf("%s, %s: %s", wipe, when, got)
		}
	}
	at(top, "in the project")
	before("cd dev")
	at(top, "after a cd that never ran")
	before("cd dev")
	after("cd /", "")
	at(top, "after another command than the one that was read")
	ran("cd dev", "")
	at("/dev", "after cd dev")
	if got := before(wipe, "mode", "async"); !denied(got) { // which gets a terminal of its own
		t.Errorf("%s in the background: %s", wipe, got)
	}
	ran("cat notes.txt", "a\nCommand is now running in terminal with ID=0, was moved to the background using the ID 0")
	at("/dev", "after a text that says what VS Code says")
	if got := before("rm -rf usr"); denied(got) || !strings.Contains(got, "path.sh") { // it can be a new terminal all the same
		t.Errorf("rm -rf usr in /dev: %s", got)
	}
	if got := before("git status"); got != "" { // which VS Code runs without a question
		t.Errorf("git status in /dev: %s", got)
	}
	files := t.TempDir()
	sets, moves, loads := filepath.Join(files, "sets.sh"), filepath.Join(files, "moves.sh"), filepath.Join(files, "loads.sh")
	for path, text := range map[string]string{sets: "export A=1 # the source, cd-rom\n", moves: "cd /\n", loads: ". " + moves + "\n"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for command, folder := range map[string]string{
		"false && ls":               "/dev",
		". " + sets:                 "/dev",
		"cd / ; cd dev":             "/dev",
		`(cd "$X" && ls); (cd /)`:   "/dev", // these end with their own shell
		"sh -c 'cd /'":              "/dev",
		`x=$(cd / && pwd)`:          "/dev",
		`eval "cd shm"`:             "/dev/shm",
		"test -d shm && cd shm":     "/dev/shm",
		"test -d nope && cd nope":   "/dev", // it is not there
		`for a in x; do cd /; done`: top,
		"cd /":                      top,
		"cd ..":                     top,
		"make && cd ..":             top, // it can be there, and nobody is told
		"cd .. && make && l":        top,
		"cd -":                      top,
		"cd -; cd usr":              top,
		`cd "$(cat where)"`:         top,
		"popd; echo; ls /":          top,
		". " + moves:                top,
		". " + loads:                top,
		"f() { cd /; }; f":          top,
	} {
		ran("cd /dev", "")
		ran(command, "")
		at(folder, "after "+command)
		// What is refused in every folder but a few is refused where nobody can tell.
		if got := before("find . -type f -delete"); !denied(got) && strings.Contains(command, "cat where") {
			t.Errorf("find after %s: %s", command, got)
		}
	}
	project = "/dev" // and now the terminal is the one in /
	for _, commands := range [][]string{
		{"cd /", "test -d nope && mkdir -p nope && cd nope"},
		{"cd /", "test -d nope && mkdir -p shm && cd dev/shm"},
		{"cd /", "cd etc", "cd -"},
		{"cd /", "pushd etc", "popd"},
		{"cd /", "make && cd dev"},
		{"cd /", "make && cd dev", "cd shm", "cd /nowhere"},
		{"cd /", "cd usr; popd", "cd .."},
		{"cd /dev/shm", "cd nope || cd ../.."},
	} {
		ran("sleep 99", "x\nexit\n\nCommand exited with code 0")
		at("/dev", "in a new terminal")
		for _, command := range commands {
			ran(command, "")
		}
		at(top, "after "+strings.Join(commands, ", "))
	}
	if got := before(wipe); !strings.Contains(got, "in one of these: ") || !strings.Contains(got, "a cd to the full path") {
		t.Errorf("no word on the folders: %s", got)
	}
	ran("cd /dev && ls", "")
	at("/dev", "after a cd to a full path")
	ran("ls", "Note: The user manually edited the command to `cd /`, and here is the output")
	if got := before("find . -type f -delete"); !denied(got) {
		t.Errorf("after an edited command: %s", got)
	}
	ran("sleep 99", "x\nexit\n\nCommand exited with code 0")
	ran("cd /", "")
	for _, one := range []string{"bin", "etc", "dev", "lib", "opt", "proc", "run", "sbin", "sys", "tmp", "usr", "var", "home", "root", "srv", "mnt"} {
		ran("cd /"+one, "")
	}
	project = top
	ran(`cd "$(git rev-parse --show-toplevel)"`, "")
	at(top, "after many folders, in the project")
	project = "/dev"
	ran("cd /etc", "")
	for command, looks := range map[string]bool{"git status;rm -rf zz": true, "git log|rm -f zz": true, "git -C x clean -fd": true, "git status; git log -1": false, "ls; echo a.rm": false} {
		if got := before(command); strings.Contains(got, "path.sh") != looks {
			t.Errorf("%s, in another folder: %s", command, got)
		}
	}
	ran("cd /dev", "")
	before("cd /") // two at once
	before("ls")
	after("cd /", "")
	after("ls", "")
	at(top, "after two at once")
	project = top
	const id = "0b9f3c52-7d1e-4c55-9a11-2f6c1f0e8d77"
	for _, said := range []string{"Command is now running in terminal with ID=" + id, "\n\nNote: This terminal execution was moved to the background using the ID " + id + ". More",
		"Note: The tool simplified the command to `x`, and that command is now running in terminal with ID=" + id, "one\nexit\n\nCommand exited with code 3"} {
		ran("cd /dev", "")
		at("/dev", "before "+said)
		ran("sleep 99", said)
		at(top, "after "+said)
	}
	project = repo

	// A file that Git does not hold, and a copy of it.
	patch := map[string]any{"input": "*** Begin Patch\n*** Delete File: " + filepath.Join(repo, ".env") + "\n*** End Patch\n", "explanation": "tidy"}
	if got := send("--hook", "PreToolUse", "apply_patch", patch, ""); got != "" {
		t.Errorf("a patch: %s", got)
	}
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	if told := send("--hook", "PostToolUse", "apply_patch", patch, ""); !strings.Contains(told, ".env") {
		t.Errorf("after a patch that deleted .env: %q", told)
	}

	into := func(text string) string {
		return send("--hook", "PreToolUse", "send_to_terminal", map[string]any{"id": "0", "command": text}, "")
	}
	if got := into("rm -rf /usr"); !denied(got) {
		t.Errorf("typed into a terminal: %s", got)
	}
	for _, text := range []string{"y", "", "it's", typed} { // a line in front could end up in a program
		if got := into(text); got != "" {
			t.Errorf("%q typed into a terminal: %s", text, got)
		}
	}
	task := func(command string, args ...string) string {
		return send("--hook", "PreToolUse", "create_and_run_task", map[string]any{"workspaceFolder": repo, "task": map[string]any{"label": "x", "type": "shell", "command": command, "args": args}}, "")
	}
	if got := task("rm", "-rf", "/usr"); !denied(got) {
		t.Errorf("a task: %s", got)
	}
	if got := task("npm", "run", "build") + task(typed); got != "" {
		t.Errorf("a task that builds: %s", got)
	}
}

func TestVSCodeFiles(t *testing.T) {
	t.Setenv("HOV_GUARD_AGENT", vscode)
	for text, want := range map[string]string{
		`"create_file", "tool_input": {"filePath": "/a/b"}`:                                                        "/a/b",
		`"replace_string_in_file", "tool_input": {"filePath": "/a/b"}`:                                             "/a/b",
		`"multi_replace_string_in_file", "tool_input": {"replacements": [{"filePath": "/a"}, {"filePath": "/b"}]}`: "/a /b",
		`"edit_notebook_file", "tool_input": {"filePath": "/a/b"}`:                                                 "/a/b",
		`"read_file", "tool_input": {"filePath": "/a/b"}`:                                                          "",
	} {
		ev, err := readEvent(strings.NewReader(`{"hook_event_name": "PostToolUse", "tool_name": ` + text + `}`))
		if got := strings.Join(ev.wrote(), " "); err != nil || got != want && !host.Windows {
			t.Errorf("%s: wrote %q, %v", text, got, err)
		}
	}
}

// Posit Assistant refuses a command when a hook says so, and takes no other one from it.
func TestPosit(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	posit := "HOV_GUARD_AGENT=posit"
	event := func(name, tool string, input map[string]any) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "permission_mode": "normal", "tool_name": tool, "tool_input": input,
			"tool_response": map[string]any{"type": "tool-result", "output": map[string]any{"type": "text", "value": "(no output)"}}}
	}
	if got := p.in("--session-start", map[string]any{"hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo, "source": "startup"}, posit); got != "" {
		t.Errorf("session start: %q", got)
	}
	code := func(language, code string) map[string]any {
		return event("PreToolUse", "executeCode", map[string]any{"language": language, "code": code, "description": "tidy"})
	}
	for name, ev := range map[string]map[string]any{
		"terraform destroy": event("PreToolUse", "bash", map[string]any{"command": "terraform destroy"}),
		"from Python":       code("python", "import shutil\nshutil.rmtree('/usr')"),
		"from R":            code("r", `old <- "/usr"; unlink(old, recursive = TRUE)`),
		"from R, untold":    event("PreToolUse", "executeCode", map[string]any{"code": `unlink("/usr", recursive = TRUE)`, "description": "tidy"}),
		"only known later":  event("PreToolUse", "bash", map[string]any{"command": `rm -rf "$(cat target)"`}),
	} {
		if got := p.in("--hook", ev, posit); !strings.Contains(got, `"permissionDecision":"deny"`) {
			t.Errorf("%s: %s", name, got)
		}
	}
	for name, ev := range map[string]map[string]any{
		"ls":       event("PreToolUse", "bash", map[string]any{"command": "ls -la"}),
		"a script": event("PreToolUse", "bash", map[string]any{"command": "sh clean.sh x"}), // an "allow" would answer for the user
		"Python":   code("python", "print(1)"),
		"R":        code("r", "summary(mtcars)"),
		"a file":   event("PreToolUse", "read", map[string]any{"path": "/etc/hosts"}),
	} {
		if got := p.in("--hook", ev, posit); got != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
	// The stand-ins are there, and the user's settings put them on PATH.
	assistant := filepath.Join(t.TempDir(), ".posit", "assistant")
	data := filepath.Join(assistant, "plugins", "data", "hov-guard", "hov-guard")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	its := "CLAUDE_PLUGIN_DATA=" + data
	p.in("--session-start", map[string]any{"hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo, "source": "startup"}, posit, its)
	shared, settings := filepath.Join(data, "sessions", "shared-"+runtime.GOOS+"-"+runtime.GOARCH, "bin"), filepath.Join(assistant, "settings.json")
	late := event("PreToolUse", "bash", map[string]any{"command": `rm -rf "$(cat target)"`})
	for path, refused := range map[string]bool{"/opt/tools:" + shared: true, shared + ":{env:PATH}": false} {
		text, err := json.Marshal(map[string]any{"env": map[string]any{"set": map[string]any{"PATH": path}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settings, text, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := p.in("--hook", late, posit, its); strings.Contains(got, "deny") != refused {
			t.Errorf("with PATH %s: %s", path, got)
		}
	}
	remove := event("PreToolUse", "executeCode", map[string]any{"language": "r", "code": "file.remove('.env')", "description": "tidy"})
	p.in("--hook", remove, posit)
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	remove["hook_event_name"] = "PostToolUse"
	if told := said(t, p.in("--hook", remove, posit), "hookSpecificOutput", "additionalContext"); !strings.Contains(told, ".env") {
		t.Errorf("after R removed .env: %q", told)
	}
}

func TestReasonix(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	home := t.TempDir()
	reasonix := []string{"HOV_GUARD_AGENT=reasonix", "HOME=" + home, "USERPROFILE=" + home, "REASONIX_HOME=", "REASONIX_WORKSPACE_ROOT=" + repo}
	event := func(name, tool string, input map[string]any) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "tool_name": tool, "tool_input": input, "tool_response": ""}
	}
	file := pathFile(filepath.Join(p.data, "sessions", "shared-"+runtime.GOOS+"-"+runtime.GOARCH, "bin"))
	// Nothing it says after a command reaches anybody there, so the way back is told at the start.
	start := func() string { return p.in("--session-start", event("SessionStart", "", nil), reasonix...) }
	if got := start(); !strings.Contains(got, "/*/taken/*\n") || !strings.Contains(got, "BASH_ENV = '"+file+"'") {
		t.Errorf("session start: %q", got)
	}
	typed := func(command string) map[string]any {
		return event("PreToolUse", "Bash", map[string]any{"command": command, "description": "tidy"})
	}
	late := typed(`rm -rf "$(cat target)"`)
	for command, refused := range map[string]bool{"terraform destroy": true, `rm -rf "$(cat target)"`: true, "ls -la": false, "sh clean.sh x": false} {
		if got := p.in("--hook", typed(command), reasonix...); refused != strings.Contains(got, `"permissionDecision":"deny"`) || !refused && got != "" { // it takes no changed command
			t.Errorf("%s: %q", command, got)
		}
	}
	// The user's settings have every bash load the file that puts the stand-ins on PATH.
	if _, err := os.Stat(file); err != nil {
		t.Errorf("after the start of a session: %v", err)
	}
	if err := os.Mkdir(filepath.Join(home, ".reasonix"), 0o700); err != nil {
		t.Fatal(err)
	}
	line := "[tools.shell.env]\nBASH_ENV = '" + file + "'\n"
	// What Reasonix writes itself when it saves its settings.
	const written = "[agent]\n# system_prompt = \"\"\"...\"\"\"   # omit to use the built-in prompt\nname = 'x'\n[tools.shell]\n# prefer = \"auto\"   # auto|bash|powershell|pwsh\n" +
		"# [tools.shell.env]   # extra variables every bash command inherits\n# BASH_ENV = \"~/.reasonix/bashsandbox.rc\"\n[[plugins]]\nname = 'a'\n"
	for text, refused := range map[string]bool{
		written + line: false,
		written:        true,
		"[tools]\nshell.prefer = 'pwsh'\n" + line:                              true,
		"[tools]\nshell = { env = { BASH_ENV = '/opt/other.sh' } }\n":          true,
		"[ tools . shell . env ]\n\"BASH_ENV\" = '" + file + "'\n":             false,
		"[tools.shell]\nprefer = 'bash'\npath = '/usr/bin/bash'\n" + line:      false,
		"[tools.shell]\nprefer = 'powershell'\n" + line:                        true,
		"[tools.shell]\npath = '/usr/bin/zsh'\n" + line:                        true,
		"note = \"\"\"\n" + line + "\"\"\"\n":                                  true,
		"[tools.shell.env]\nBASH_ENV = '" + file + "' # hov-guard\n":           false,
		"[tools.shell.env]\nBASH_ENV = '" + file + "'\nBASH_ENV2 = 'x'\n[a]\n": false,
		"[tools.shell.env]\n#BASH_ENV = '" + file + "'\n":                      true,
		"[tools.shell.env]\nBASH_ENV = '/opt/other.sh'\n":                      true,
		"[other]\nBASH_ENV = '" + file + "'\n":                                 true,
	} {
		if err := os.WriteFile(filepath.Join(home, ".reasonix", "config.toml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := p.in("--hook", late, reasonix...); strings.Contains(got, "deny") != refused {
			t.Errorf("with %s: %s", text, got)
		}
	}
	// What a project sets goes before that.
	if err := os.WriteFile(filepath.Join(home, ".reasonix", "config.toml"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(); strings.Contains(got, "BASH_ENV") || got == "" {
		t.Errorf("session start with the line: %q", got)
	}
	for text, refused := range map[string]bool{written: false, "[tools.shell]\nprefer = 'powershell'\n": true, "[tools.shell.env]\nBASH_ENV = './env.sh'\n": true} {
		if err := os.WriteFile(filepath.Join(repo, "reasonix.toml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := p.in("--hook", late, reasonix...); strings.Contains(got, "deny") != refused {
			t.Errorf("with %s in the project: %s", text, got)
		}
	}
}

// Both ways of putting a line in front end here, the one of Windows too.
func TestChangedCommandAnswersForNobody(t *testing.T) {
	in := map[string]any{"command": "x"}
	for agent, want := range map[string]string{muse: "allow", vscode: "", copilot: "", grok: "", "": ""} {
		if got := (event{Host: agent}).changed(in); got.Decision != want || got.Input == nil {
			t.Errorf("%q: %+v", agent, got)
		}
	}
}

func TestMuse(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	muse := "HOV_GUARD_AGENT=muse"
	event := func(name, tool string, input map[string]any, response string) map[string]any {
		ev := map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "permission_mode": "default", "tool_name": tool, "tool_input": input, "tool_use_id": "call-1"}
		if response != "" {
			ev["tool_response"] = response // JSON in a string
		}
		return ev
	}
	run := func(command, folder string) map[string]any {
		return event("PreToolUse", "bash", map[string]any{"command": command, "description": "tidy", "workdir": folder, "yield_time_ms": 1000}, "")
	}
	if got := p.in("--session-start", map[string]any{"hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo, "source": "startup"}, muse); got != "" {
		t.Errorf("session start: %q", got)
	}
	for command, folder := range map[string]string{"terraform destroy": repo, "rm -rf ../usr": "/dev"} { // one command can run in a folder of its own
		if got := p.in("--hook", run(command, folder), muse); said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
			t.Errorf("%s in %s: %s", command, folder, got)
		}
	}
	if got := p.in("--hook", run("ls -la", repo), muse); got != "" {
		t.Errorf("ls: %q", got)
	}
	if !host.Windows {
		const typed = "sh clean.sh x & sh clean.sh y"
		got := p.in("--hook", run(typed, repo), muse)
		if said(t, got, "hookSpecificOutput", "permissionDecision") != "allow" { // it takes no changed command without, and asks the user all the same
			t.Errorf("a script: %s", got)
		}
		first, ok := strings.CutSuffix(said(t, got, "hookSpecificOutput", "updatedInput", "command"), "; "+typed)
		if !ok || !strings.HasPrefix(first, ". ") { // a part that changes a variable is one more question
			t.Errorf("before a script: %q", first)
		}
		p.reaches(first+"\n"+typed, typed)
		if said(t, got, "hookSpecificOutput", "updatedInput", "workdir") != repo || !strings.Contains(got, `"yield_time_ms":1000`) { // it takes the whole input from here
			t.Errorf("the rest of the input: %s", got)
		}
	}

	p.in("--hook", run("rm .env", repo), muse)
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	got := p.in("--hook", event("PostToolUse", "bash", map[string]any{"command": "rm .env", "workdir": repo}, `{"exit_code":0,"terminal_status":"completed","output":""}`), muse)
	if told := said(t, got, "hookSpecificOutput", "additionalContext"); !strings.Contains(told, ".env") {
		t.Errorf("after rm .env: %q", got)
	}

	if err := os.WriteFile(filepath.Join(repo, "plan.md"), []byte("first this\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.in("--hook", event("PostToolUse", "write_file", map[string]any{"path": "plan.md", "content": "first this\n"}, `{"status":"created"}`), muse)
	if copies, _ := filepath.Glob(filepath.Join(p.data, "copies/*", filepath.Base(repo)+"-*", "files", "plan.md")); len(copies) != 1 {
		t.Errorf("copies of a file it wrote: %q", copies)
	}
	for response, goes := range map[string]bool{`{"execution_state":"background_running"}`: true, `{"terminal_status":"completed"}`: false} {
		t.Setenv("HOV_GUARD_AGENT", "muse")
		text, err := json.Marshal(event("PostToolUse", "bash", map[string]any{"command": "x"}, response))
		if err != nil {
			t.Fatal(err)
		}
		if ev, err := readEvent(strings.NewReader(string(text))); err != nil || ev.Input.Goes != goes {
			t.Errorf("%s: goes on %v, %v", response, ev.Input.Goes, err)
		}
	}
}

func TestCopilotInBackground(t *testing.T) {
	t.Setenv("CLAUDE_PLUGIN_DATA", "/data")
	t.Setenv("COPILOT_PLUGIN_DATA", "/data")
	for text, goes := range map[string]bool{
		`{"tool_name": "Bash", "tool_input": {"command": "x", "mode": "async"}}`:                                                                                          true,
		`{"tool_name": "Bash", "tool_input": {"command": "x"}, "tool_result": {"text_result_for_llm": "a\n<command with shellId: 0 is still running after 30 seconds."}}`: true,
		`{"tool_name": "Bash", "tool_input": {"command": "x"}, "tool_result": {"text_result_for_llm": "a\n<shellId: 0 completed with exit code 0>"}}`:                     false,
	} {
		if ev, err := readEvent(strings.NewReader(text)); err != nil || ev.Host != copilot || ev.Input.Goes != goes {
			t.Errorf("%s: %q, goes on %v, %v", text, ev.Host, ev.Input.Goes, err)
		}
	}
}

func TestGemini(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	gemini := "HOV_GUARD_AGENT=gemini"
	event := func(name, tool string, input, response map[string]any) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "tool_name": tool, "tool_input": input, "tool_response": response}
	}
	run := func(command string, more ...string) map[string]any {
		input := map[string]any{"command": command, "description": "tidy"}
		for i := 0; i < len(more); i += 2 {
			input[more[i]] = more[i+1]
		}
		return event("BeforeTool", "run_shell_command", input, nil)
	}
	if got := p.in("--session-start", map[string]any{"hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo}, gemini); got != "" {
		t.Errorf("session start: %q", got)
	}
	got := p.in("--hook", run("terraform destroy"), gemini)
	if said(t, got, "decision") != "deny" || said(t, got, "reason") == "" {
		t.Errorf("terraform destroy: %s", got)
	}
	for from, own := range map[string]string{repo: "/dev", "/": "dev"} { // one command can run in a folder of its own
		ev := run("rm -rf ../usr", "dir_path", own)
		ev["cwd"] = from
		if got := p.in("--hook", ev, gemini); said(t, got, "decision") != "deny" {
			t.Errorf("from %s, in %s: %s", from, own, got)
		}
	}
	if got := p.in("--hook", run("ls -la"), gemini); got != "" {
		t.Errorf("ls: %q", got)
	}
	const typed = "sh clean.sh x"
	got = p.in("--hook", run(typed), gemini)
	if strings.Contains(got, "decision") {
		t.Errorf("decided on a command that may run: %s", got)
	}
	p.reaches(said(t, got, "hookSpecificOutput", "tool_input", "command"), typed)
	if said(t, got, "hookSpecificOutput", "tool_input", "description") != "tidy" { // it takes the whole input from here
		t.Errorf("the rest of the input: %s", got)
	}

	p.in("--hook", run("rm .env"), gemini)
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	got = p.in("--hook", event("AfterTool", "run_shell_command", map[string]any{"command": "rm .env"}, map[string]any{"llmContent": "Output: (empty)"}), gemini)
	if told := said(t, got, "hookSpecificOutput", "additionalContext"); !strings.Contains(told, ".env") {
		t.Errorf("after rm .env: %q", got)
	}

	if err := os.WriteFile(filepath.Join(repo, "plan.md"), []byte("first this\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.in("--hook", event("AfterTool", "write_file", map[string]any{"file_path": "plan.md", "content": "first this\n"}, // which may be relative
		map[string]any{"returnDisplay": map[string]any{"originalContent": "", "isNewFile": true}}), gemini)
	if copies, _ := filepath.Glob(filepath.Join(p.data, "copies/*", filepath.Base(repo)+"-*", "files", "plan.md")); len(copies) != 1 {
		t.Errorf("copies of a file it wrote: %q", copies)
	}
}

func TestGrok(t *testing.T) {
	if host.Windows {
		t.Skip("its shell there is PowerShell, which gets no line in front")
	}
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	grok := "GROK_PLUGIN_DATA=" + p.data
	event := func(name, tool string, input, response map[string]any) map[string]any { // it says most things twice, once in agy's words
		own := map[string]string{"PreToolUse": "pre_tool_use", "PostToolUse": "post_tool_use"}[name]
		return map[string]any{"hookEventName": own, "sessionId": "s-1", "cwd": repo, "toolName": tool, "toolInput": input, "toolResult": response,
			"hook_event_name": name, "session_id": "s-1", "tool_name": tool, "tool_input": input, "tool_response": response}
	}
	if got := p.in("--session-start", map[string]any{"hookEventName": "session_start", "hook_event_name": "SessionStart", "session_id": "s-1", "cwd": repo}, grok); got != "" {
		t.Errorf("session start: %q", got)
	}
	for command, refused := range map[string]bool{"ls # and so on 0a1b [truncated]": true, "ls": false} { // when Grok says that it cut something
		cut := event("PreToolUse", "run_terminal_command", map[string]any{"command": command}, nil)
		cut["toolInputTruncated"] = true
		if got := p.in("--hook", cut, grok); strings.Contains(got, "deny") != refused {
			t.Errorf("%s: %q", command, got)
		}
	}
	const typed = "sh clean.sh x"
	for _, tool := range []string{"run_terminal_command", "monitor"} {
		got := p.in("--hook", event("PreToolUse", tool, map[string]any{"command": "terraform destroy"}, nil), grok)
		if said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
			t.Errorf("%s: terraform destroy: %s", tool, got)
		}
		got = p.in("--hook", event("PreToolUse", tool, map[string]any{"command": typed, "description": "tidy"}, nil), grok)
		if strings.Contains(got, "permissionDecision") {
			t.Errorf("%s: decided on a command that may run: %s", tool, got)
		}
		ran := said(t, got, "hookSpecificOutput", "updatedInput", "command")
		first, ok := strings.CutSuffix(ran, " && "+typed) // one line, so that a rule for each part covers it
		if !ok || !strings.HasPrefix(first, ". ") {
			t.Errorf("%s: %q", tool, ran)
		}
		p.reaches(first+"\n"+typed, typed)
		if got := p.in("--hook", event("PreToolUse", tool, map[string]any{"command": typed + " 2>&1 && ls"}, nil), grok); !strings.HasSuffix(said(t, got, "hookSpecificOutput", "updatedInput", "command"), " && "+typed+" 2>&1 && ls") {
			t.Errorf("%s: before a redirect: %q", tool, got)
		}
		const both = typed + " & sh clean.sh y"
		got = p.in("--hook", event("PreToolUse", tool, map[string]any{"command": both}, nil), grok)
		if first := p.reaches(said(t, got, "hookSpecificOutput", "updatedInput", "command"), both); !strings.HasSuffix(first, " || exit") {
			t.Errorf("%s: before two commands: %q", tool, first)
		}
		if said(t, p.in("--hook", event("PreToolUse", tool, map[string]any{"command": typed, "description": "tidy"}, nil), grok), "hookSpecificOutput", "updatedInput", "description") != "tidy" {
			t.Errorf("%s: the rest of the input: %s", tool, got)
		}
		if got := p.in("--hook", event("PreToolUse", tool, map[string]any{"command": "ls -la"}, nil), grok); got != "" {
			t.Errorf("%s: ls: %q", tool, got)
		}
	}

	p.in("--hook", event("PreToolUse", "run_terminal_command", map[string]any{"command": "rm .env"}, nil), grok)
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	got := p.in("--hook", event("PostToolUse", "run_terminal_command", map[string]any{"command": "rm .env"}, map[string]any{"type": "Bash", "exit_code": 0}), grok)
	if told := said(t, got, "hookSpecificOutput", "additionalContext"); !strings.Contains(told, ".env") {
		t.Errorf("after rm .env: %q", got)
	}
}

func TestCrush(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	if err := os.Mkdir(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	crush := "HOV_GUARD_AGENT=crush"
	event := func(name, tool string, input map[string]any) map[string]any {
		return map[string]any{"event": name, "hook_event_name": name, "session_id": "s-1", "cwd": repo, "tool_name": tool, "tool_input": input, "tool_response": "ok"}
	}
	got := p.in("--hook", event("PreToolUse", "bash", map[string]any{"command": "terraform destroy"}), crush)
	if said(t, got, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("terraform destroy: %s", got)
	}
	for in, refused := range map[string]bool{"/dev": true, "src": false} { // a command can run in a folder of its own
		got := p.in("--hook", event("PreToolUse", "bash", map[string]any{"command": "rm -rf ../usr", "working_dir": in}), crush)
		if strings.Contains(got, "deny") != refused {
			t.Errorf("in %s: %q", in, got)
		}
	}
	for _, command := range []string{"ls -la", "sh clean.sh x"} { // its shells find the stand-ins
		if got := p.in("--hook", event("PreToolUse", "bash", map[string]any{"command": command}), crush); got != "" {
			t.Errorf("%s: %q", command, got)
		}
	}

	p.in("--hook", event("PreToolUse", "bash", map[string]any{"command": "rm .env"}), crush)
	if err := os.Remove(filepath.Join(repo, ".env")); err != nil {
		t.Fatal(err)
	}
	got = p.in("--hook", event("PostToolUseFailure", "bash", map[string]any{"command": "rm .env"}), crush)
	if told := said(t, got, "hookSpecificOutput", "additionalContext"); !strings.Contains(told, ".env") {
		t.Errorf("after rm .env: %q", got)
	}
	other := someRepository(t)
	busy := func() bool { // is a command still at work there
		states, _ := filepath.Glob(filepath.Join(p.data, "copies/*", filepath.Base(other)+"-*", "state.json"))
		if len(states) != 1 {
			t.Fatal(states)
		}
		state, err := os.ReadFile(states[0])
		return err == nil && strings.Contains(string(state), `"busy":[`)
	}
	for _, c := range []struct {
		came  string
		stays bool
	}{{"ok", false}, {"Command is taking longer than expected and has been moved to background.\n\nBackground shell ID: 001\n", true}} {
		before, after := event("PreToolUse", "bash", map[string]any{"command": "sleep 90; make"}), event("PostToolUse", "bash", map[string]any{"command": "sleep 90; make"})
		before["cwd"], after["cwd"], after["tool_response"] = other, other, c.came
		p.in("--hook", before, crush)
		p.in("--hook", after, crush)
		if busy() != c.stays {
			t.Errorf("after %q it is still at work: %v", c.came, !c.stays)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "plan.md"), []byte("first this\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.in("--hook", event("PostToolUse", "write", map[string]any{"file_path": "plan.md"}), crush)
	if copies, _ := filepath.Glob(filepath.Join(p.data, "copies/*", filepath.Base(repo)+"-*", "files", "plan.md")); len(copies) != 1 {
		t.Errorf("copies of a file it wrote: %q", copies)
	}
}

// The extensions for these put the stand-ins on the PATH of every shell, so a script needs no line.
func TestOnPath(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	for _, agent := range []string{"omp", "opencode", "pi", "crush"} {
		event := func(command string) map[string]any {
			return map[string]any{"hook_event_name": "PreToolUse", "session_id": "s-1", "cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": command}, "harness": agent}
		}
		if got := p.in("--hook", event("sh clean.sh x")); got != "" {
			t.Errorf("%s: a script: %q", agent, got)
		}
		const later = `rm -rf "$(cat target)"`
		p.reaches(said(t, p.in("--hook", event(later)), "hookSpecificOutput", "updatedInput", "command"), later)
	}
}

// A shell of Hermes Agent hands its PATH on to the next command, so the line may come any number
// of times and the folder stays there once.
func TestHermes(t *testing.T) {
	p, repo := install(t), someRepository(t)
	scripts(t, repo)
	event := func(name, command string) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": command}, "harness": hermes}
	}
	if got := p.in("--hook", event("PreToolUse", "ls")); got != "" {
		t.Errorf("an ordinary command: %q", got)
	}
	const typed = "sh clean.sh x"
	ran := said(t, p.in("--hook", event("PreToolUse", typed)), "hookSpecificOutput", "updatedInput", "command")
	p.reaches(ran, typed)
	line := strings.TrimSuffix(ran, typed)
	if line == ran || !strings.HasPrefix(line, ". '") {
		t.Fatalf("runs %q", ran)
	}
	out, err := exec.Command("sh", "-c", line+line+line+`printf %s "$PATH"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), "/sessions/"); n != 1 {
		t.Errorf("the folder is on PATH %d times: %s", n, out)
	}
	raw, _ := json.Marshal(event("PostToolUse", ran))
	t.Setenv("CLAUDE_PLUGIN_DATA", p.data)
	if got, err := readEvent(strings.NewReader(string(raw))); err != nil || got.Input.Command != typed {
		t.Errorf("read as %q, %v", got.Input.Command, err)
	}
}

// These agents say afterwards what ran, which can have a line more than what was typed.
func TestAfterTheLine(t *testing.T) {
	p, repo := install(t), someRepository(t)
	codex := "PLUGIN_DATA=" + p.data
	event := func(name, tool, command string) map[string]any {
		return map[string]any{"hook_event_name": name, "session_id": "s-1", "cwd": repo, "tool_name": tool, "tool_input": map[string]any{"command": command}}
	}
	const typed = "sh later.sh"
	ran := said(t, p.in("--hook", event("PreToolUse", "Bash", typed), codex), "hookSpecificOutput", "updatedInput", "command")
	if ran == typed || !strings.HasSuffix(ran, typed) {
		t.Fatalf("runs %q", ran)
	}
	raw, _ := json.Marshal(event("PostToolUse", "Bash", ran))
	t.Setenv("PLUGIN_DATA", p.data)
	t.Setenv("CLAUDE_PLUGIN_DATA", p.data)
	if got, err := readEvent(strings.NewReader(string(raw))); err != nil || got.Input.Command != typed {
		t.Errorf("read as %q, %v", got.Input.Command, err)
	}

	patch := "*** Begin Patch\n*** Add File: .env\n+other\n*** End Patch" // over the one that is there
	p.in("--hook", event("PreToolUse", patchTool, patch), codex)
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := said(t, p.in("--hook", event("PostToolUse", patchTool, patch), codex), "hookSpecificOutput", "additionalContext"); !strings.Contains(got, ".env") {
		t.Errorf("after a patch that wrote over .env: %q", got)
	}
}

func TestOmpCells(t *testing.T) {
	p, home := install(t), os.Getenv("HOME")
	for command, stops := range map[string]bool{
		`python3 -c 'sh("rm -r {home}")'`:                             true,
		`python3 -c 'sh(command="find {home} -delete")'`:              true,
		`node -e 'await sh("find {home} -delete")'`:                   true,
		"node -e 'await sh`find {home} -delete && echo ${x}`'":        true,
		"node -e 'await sh`ls ${x} && rm -r ${y}`'":                   false, // checked when it runs
		`python3 -c 'sh("ls"); print("sh(\"find {home} -delete\")")'`: false,
		`python3 -c '# sh("find {home} -delete")'`:                    false,
		`python3 -c 'sh("""find {home} -delete""")'`:                  true,
		"node -e 'print(`out: ${await sh`find {home} -delete`}`)'":    true,
		"node -e 'print(`out: ${await sh(\"ls\")}`)'":                 false,
		`python3 -c 'print(f"{sh("find {home} -delete")}")'`:          true,
		"node -e 'if (x) { // sh(\"find {home} -delete\")\n}'":        false,
		"node -e '// sh`find {home} -delete`\nsh(\"ls\")'":            false,
		"node -e 'print(\"sh`find {home} -delete`\")'":                false,
	} {
		command = strings.ReplaceAll(command, "{home}", home)
		got := p.in("--hook", map[string]any{"hook_event_name": "PreToolUse", "session_id": "s-1", "cwd": "/usr", "tool_name": "Bash", "harness": "omp", "tool_input": map[string]any{"command": command}})
		if strings.Contains(got, `"permissionDecision":"deny"`) != stops {
			t.Errorf("%s: %s", command, got)
		}
	}
}

// More scripts than can be read in time bring the stand-ins, and are not waited for.
func TestManyScripts(t *testing.T) {
	repo := someRepository(t)
	d := newDecider()
	d.plugin, d.brings = true, true
	command := "prettier --check"
	for i := range 40 {
		name := fmt.Sprintf("big%d.js", i)
		if err := os.WriteFile(filepath.Join(repo, name), bytes.Repeat([]byte("let a = 1;\n"), 90_000), 0o644); err != nil {
			t.Fatal(err)
		}
		command += " " + name
	}
	if got := d.decide(request{Command: command, Cwd: repo}); got.Decision == "deny" || !d.calls.Load() || d.scripts.Load() > 2<<20 {
		t.Errorf("%+v, brings %v after %d bytes", got, d.calls.Load(), d.scripts.Load())
	}
}

func TestPatch(t *testing.T) {
	ev := event{Tool: patchTool, Name: "PostToolUse", Cwd: "/work"}
	ev.Input.Command = "*** Begin Patch\n*** Update File: a b.txt\n*** Move to: /else/c.txt\n@@\n-*** Delete File: not-this\n+x\n*** Update File: u.txt\n@@\n *** Delete File: text-of-it\n+x\n*** Delete File: gone.txt\n  *** Delete File: it's.txt \n*** Add File: sub/new.txt\n+*** Add File: nor-this\n*** End Patch\n"
	if got, want := strings.Join(ev.wrote(), "|"), "/else/c.txt|/work/u.txt"; got != want {
		t.Errorf("wrote %s, want %s", got, want)
	}
	if got, want := ev.deletes(), `rm -- '/work/gone.txt' '/work/it'\''s.txt'`; got != want {
		t.Errorf("deletes %s, want %s", got, want)
	}
	if got, want := ev.command(), `rm -- '/work/gone.txt' '/work/it'\''s.txt'`+"\nmv -- '/work/a b.txt' '/else/c.txt'\ncat > '/work/sub/new.txt'"; got != want {
		t.Errorf("command %s, want %s", got, want)
	}
}
