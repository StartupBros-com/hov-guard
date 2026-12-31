package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"runtime"
	"slices"
	"strings"

	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// The plugin also runs in other agents. Codex and Copilot CLI hand its hooks what Claude Code
// does, or nearly. agy (Antigravity CLI) and Gemini CLI have forms of their own, which are
// turned into Claude Code's here and back. omp, OpenCode and Pi have no hooks but extensions:
// the plugin's (plugin/hooks/omp.js and its neighbours) send Claude Code's form and apply the
// answer.

const (
	agy       = "agy"
	codex     = "codex"
	copilot   = "copilot"
	gemini    = "gemini"
	patchTool = "apply_patch" // how Codex edits, makes and deletes files
)

// ownForm holds the agents whose events a program from before their time reads as nothing to
// check. run.sh asks an earlier version whether it knows them (--knows) before it falls back on it.
var ownForm = []string{gemini}

// foreign reports an agent other than Claude Code: one that gives a hook no file with which
// to change the PATH of its shells.
func (ev event) foreign() bool { return ev.Host != "" }

// onPath reports an agent whose extension puts the stand-ins on the PATH of every shell.
func (ev event) onPath() bool { return slices.Contains([]string{"omp", "opencode", "pi"}, ev.Host) }

// hostOf is the agent whose hook this is, when what it hands over does not tell. run.sh names
// most of them. Codex and Copilot CLI run the hooks of Claude Code: each names the plugin's data
// folder a second time, in a variable of its own.
func hostOf() string {
	name, data := os.Getenv("HOV_GUARD_AGENT"), os.Getenv("CLAUDE_PLUGIN_DATA")
	switch {
	case name != "" || data == "":
	case data == os.Getenv("PLUGIN_DATA"):
		return codex
	case data == os.Getenv("COPILOT_PLUGIN_DATA"):
		return copilot
	}
	return name
}

// input is what the tool of an agent is given, by the names that Claude Code has for it and the
// ones that others have. Copilot CLI hands a patch over as a bare text.
type input struct {
	Command string `json:"command"`
	Goes    bool   `json:"run_in_background"`
	File    string `json:"file_path"`
	Book    string `json:"notebook_path"`

	Path   string `json:"path"`          // Copilot CLI
	Mode   string `json:"mode"`          // Copilot CLI: "async"
	Dir    string `json:"dir_path"`      // Gemini CLI: where this one runs, when that is not the agent's folder
	Behind bool   `json:"is_background"` // Gemini CLI
}

func (in *input) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &in.Command) == nil {
		return nil
	}
	type plain input
	return json.Unmarshal(raw, (*plain)(in))
}

// asClaude puts what Copilot CLI and Gemini CLI hand a hook into the words of Claude Code.
func (ev *event) asClaude() {
	switch ev.Host {
	case copilot:
		ev.Response = ev.Result
		ev.Input.File = cmp.Or(ev.Input.File, ev.Input.Path)
		// A command that takes longer than the agent waits for goes on in the background too.
		ev.Input.Goes = ev.Input.Mode == "async" || bytes.Contains(ev.Result, []byte("<command with shellId: "))
		if ev.Tool == "Edit" && strings.HasPrefix(strings.TrimSpace(ev.Input.Command), "*** Begin Patch") {
			ev.Tool = patchTool
		}
		if ev.Parent != "" { // a helper has a session of its own, and names the agent that started it
			ev.Session = ev.Parent
		}
	case gemini:
		ev.Name = cmp.Or(map[string]string{"BeforeTool": "PreToolUse", "AfterTool": "PostToolUse"}[ev.Name], ev.Name)
		ev.Input.Goes = ev.Input.Behind
		switch ev.Tool {
		case "run_shell_command":
			ev.Tool = "Bash"
			ev.Cwd = ev.inside(ev.Input.Dir)
		case "write_file", "replace":
			ev.Tool, ev.Input.File = "Write", ev.inside(ev.Input.File)
		}
	}
}

// inside is a path as the agent means it: from the folder it works in.
func (ev event) inside(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(ev.Cwd, path)
}

// toGemini is the answer in Gemini CLI's form. It takes the tool's input whole, and an "allow"
// is left out: the user's own rules decide about a command that may run.
func (r reply) toGemini() map[string]any {
	said, more := map[string]any{}, map[string]any{}
	if r.Decision == "deny" {
		said["decision"], said["reason"] = "deny", r.Reason
	}
	if r.Input != nil {
		more["tool_input"] = r.Input
	}
	if r.Context != "" {
		more["additionalContext"] = r.Context
	}
	if len(more) > 0 {
		more["hookEventName"] = map[string]string{"PreToolUse": "BeforeTool", "PostToolUse": "AfterTool"}[r.Event]
		said["hookSpecificOutput"] = more
	}
	return said
}

// whole is the input of the tool as the agent gave it, with this command in it.
func (ev event) whole(command string) map[string]any {
	var asked struct {
		Input map[string]any `json:"tool_input"`
	}
	if json.Unmarshal(ev.raw, &asked) != nil || asked.Input == nil {
		asked.Input = map[string]any{}
	}
	asked.Input["command"] = command
	return asked.Input
}

// fromAgy reads what agy hands a hook.
func fromAgy(raw []byte) (ev event, ok bool) {
	var in struct {
		Name    string `json:"hookEventName"`
		Session string `json:"conversationId"`
		Root    string `json:"rootConversationId"`
		Cwd     string `json:"cwd"`
		Call    struct {
			Name string `json:"name"`
			Args struct {
				Command string `json:"CommandLine"`
				Cwd     string `json:"Cwd"` // where this one runs, when that is not the agent's folder
				Daemon  bool   `json:"IsDaemon"`
				Path    string `json:"Path"`
			} `json:"args"`
		} `json:"toolCall"`
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if json.Unmarshal(raw, &in) != nil || in.Name == "" {
		return ev, false
	}
	ev = event{Name: in.Name, Session: cmp.Or(in.Root, in.Session), Cwd: in.Cwd, Response: in.Result, Error: in.Error, Host: agy}
	if in.Session != ev.Session { // a helper is a conversation of its own
		ev.Agent = in.Session
	}
	switch in.Call.Name {
	case "run_command":
		ev.Tool, ev.Input.Command, ev.Input.Goes = "Bash", in.Call.Args.Command, in.Call.Args.Daemon
		if filepath.IsAbs(in.Call.Args.Cwd) {
			ev.Cwd = in.Call.Args.Cwd
		} else {
			ev.Cwd = filepath.Join(ev.Cwd, in.Call.Args.Cwd)
		}
	case "write_file", "edit_file":
		ev.Tool, ev.Input.File = "Write", in.Call.Args.Path
	}
	return ev, true
}

// toAgy is the answer in agy's form. A command that may run is left to agy's own permissions,
// or approved where the user has asked for that.
func (ev event) toAgy(r reply) map[string]any {
	said := map[string]any{}
	if ev.approved {
		said["decision"] = "auto_approve"
	}
	switch {
	case r.Decision == "deny":
		said["decision"], said["reason"] = "deny", r.Reason
	case r.Input != nil:
		said["overwrite"] = map[string]any{"CommandLine": r.Input["command"]}
	case r.Context != "": // it hears of nothing but the result of the command
		var result string
		if json.Unmarshal(ev.Response, &result) != nil {
			result = string(ev.Response)
		}
		said["overwriteResult"] = strings.TrimLeft(strings.TrimRight(result, "\r\n")+"\n\n"+r.Context, "\n")
	}
	return said
}

// hunk is one file in a patch of Codex: the word its heading starts with, and where the
// file is, and goes.
type hunk struct{ does, path, to string }

// patch reads the headings, which Codex takes with space around them too. Inside an update,
// a line that starts with a space is text of the file.
func (ev event) patch() (all []hunk) {
	if ev.Tool != patchTool {
		return nil
	}
	for _, line := range strings.Split(ev.Input.Command, "\n") {
		if len(all) == 0 || all[len(all)-1].does != "Update" {
			line = strings.TrimSpace(line)
		}
		heading, found := strings.CutPrefix(line, "*** ")
		does, path, ok := strings.Cut(heading, ": ")
		if !found || !ok {
			continue
		}
		if path = strings.TrimSpace(path); !filepath.IsAbs(path) {
			path = filepath.Join(ev.Cwd, path)
		}
		switch does {
		case "Add File", "Update File", "Delete File":
			all = append(all, hunk{does: does[:strings.Index(does, " ")], path: path})
		case "Move to":
			if len(all) > 0 {
				all[len(all)-1].to = path
			}
		}
	}
	return all
}

// deletes is the rm that stands for what a patch deletes, "" when it deletes nothing.
func (ev event) deletes() string {
	command := ""
	for _, one := range ev.patch() {
		if one.does == "Delete" {
			command += " " + quoted(one.path)
		}
	}
	if command == "" {
		return ""
	}
	return "rm --" + command
}

// command is what the shell was given, or what does the same as a patch.
func (ev event) command() string {
	if ev.Tool != patchTool {
		return ev.Input.Command
	}
	lines := []string{ev.deletes()}
	for _, one := range ev.patch() {
		switch {
		case one.does == "Add":
			lines = append(lines, "cat > "+quoted(one.path))
		case one.to != "":
			lines = append(lines, "mv -- "+quoted(one.path)+" "+quoted(one.to))
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// sharedFolder holds the stand-ins of an agent whose sessions have no folder of their own.
func sharedFolder() string {
	folder := sessionFolder("shared-" + runtime.GOOS + "-" + runtime.GOARCH)
	if folder == "" {
		return ""
	}
	return filepath.Join(folder, links)
}

// bring is the command with a first line that puts the stand-ins first on its PATH, "" when
// an rm in it would not reach them all the same. The line loads a file: Codex holds a command
// against the user's own rules only while every word of it is plain, which "$PATH" is not.
func (ev event) bring() string {
	command, bin := ev.Input.Command, sharedFolder()
	if ev.Tool != "Bash" || bin == "" || os.Getenv("HOV_GUARD_RM") == "off" || movesRm(command) || standIns(bin) != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(filepath.Join(bin, "rm")); err != nil || !isThisProgram(real) {
		return ""
	}
	file, line := pathFile(bin), pathLine(filepath.Dir(bin))
	if text, err := os.ReadFile(file); err != nil || string(text) != line {
		staged := fmt.Sprintf("%s.%d", file, os.Getpid())
		if os.WriteFile(staged, []byte(line), 0o600) != nil || os.Rename(staged, file) != nil {
			return ""
		}
	}
	return ev.firstLine(bin) + command
}

func pathFile(bin string) string { return filepath.Join(filepath.Dir(bin), "path.sh") }

// firstLine loads that file in the agents that have done so from the start. The others hold each
// part of a command against the user's rules, and know a changed PATH for what it is.
func (ev event) firstLine(bin string) string {
	if slices.Contains([]string{codex, agy, "omp"}, ev.Host) {
		return ". " + quoted(pathFile(bin)) + " || exit\n"
	}
	return "export PATH=" + quoted(bin) + ":\"$PATH\"\n"
}

// asTyped takes that line off again: after a command, these agents hand over what ran.
func (ev *event) asTyped() {
	if bin := sharedFolder(); ev.foreign() && ev.Tool == "Bash" && bin != "" {
		ev.Input.Command = strings.TrimPrefix(ev.Input.Command, ev.firstLine(bin))
	}
	if ev.inWindowsShell() && strings.Contains(ev.Input.Command, "remove-item.ps1") {
		ev.Input.Command = strings.TrimPrefix(strings.TrimPrefix(ev.Input.Command, ev.winFront()), removeItemLine())
	}
}

// silent is the answer of a hook with nothing to say. agy wants JSON all the same.
func (ev event) silent(out io.Writer) error {
	if ev.Host != agy {
		return nil
	}
	return json.NewEncoder(out).Encode(ev.toAgy(reply{}))
}

// approves is whether agy shall not ask about a command that was read and may run: there is an
// "on" in this file, and agy's own settings, where the user can choose too, hold no toolPermission.
func approves() bool {
	on, err := os.ReadFile(filepath.Join(os.Getenv("CLAUDE_PLUGIN_DATA"), "agy-approve"))
	if err != nil || strings.TrimSpace(string(on)) != "on" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	settings, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"))
	return errors.Is(err, fs.ErrNotExist) || err == nil && !bytes.Contains(settings, []byte(`"toolPermission"`))
}
