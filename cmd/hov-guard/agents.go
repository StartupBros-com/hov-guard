package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/StartupBros-com/hov-guard/internal/host"
	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
	"github.com/StartupBros-com/hov-guard/internal/spare"
)

// The plugin also runs in other agents. Codex and Copilot CLI hand its hooks what Claude Code
// does, or nearly. agy (Antigravity CLI) and Gemini CLI have forms of their own, which are
// turned into Claude Code's here and back. So has VS Code's own agent, and takes its answer. omp, OpenCode, Pi and Hermes Agent have no hooks but
// extensions: the plugin's (plugin/hooks/omp.js and its neighbours, plugin/__init__.py) send
// Claude Code's form and apply the answer.

const (
	agy       = "agy"
	codex     = "codex"
	copilot   = "copilot"
	crush     = "crush"
	gemini    = "gemini"
	grok      = "grok"
	hermes    = "hermes"
	muse      = "muse"
	posit     = "posit"
	reasonix  = "reasonix"
	vscode    = "vscode"      // its own agent: the one of Copilot CLI, which it has too, is "copilot"
	patchTool = "apply_patch" // how Codex edits, makes and deletes files
)

// ownForm holds the agents whose events a program from before their time reads as nothing to
// check. run.sh asks an earlier version whether it knows them (--knows) before it falls back on it.
var ownForm = []string{gemini, grok, crush, vscode, posit, muse, reasonix}

// foreign reports an agent other than Claude Code: one that gives a hook no file with which
// to change the PATH of its shells.
func (ev event) foreign() bool { return ev.Host != "" }

// onPath reports an agent whose extension puts the stand-ins on the PATH of every shell.
// Crush has hooks, and a script it loads at the start, which does the same.
func (ev event) onPath() bool {
	return slices.Contains([]string{"omp", "opencode", "pi", crush}, ev.Host)
}

// onlyRefuses reports an agent that takes no other command from a hook.
func (ev event) onlyRefuses() bool { return ev.Host == posit || ev.Host == reasonix }

// hostOf is the agent whose hook this is, when what it hands over does not tell. run.sh names
// most of them. Codex, Copilot CLI and Grok run the hooks of Claude Code: each names the plugin's
// data folder a second time, in a variable of its own.
func hostOf() string {
	name, data := os.Getenv("HOV_GUARD_AGENT"), os.Getenv("CLAUDE_PLUGIN_DATA")
	switch {
	case name != "" || data == "":
	case strings.Contains(strings.ReplaceAll(data, `\`, "/"), "/.posit/"):
		return posit
	case data == os.Getenv("PLUGIN_DATA"):
		return codex
	case data == os.Getenv("COPILOT_PLUGIN_DATA"):
		return copilot
	case data == os.Getenv("GROK_PLUGIN_DATA"):
		return grok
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
	Work   string `json:"working_dir"`   // Crush: the same as dir_path

	Later bool   `json:"runInBackground"` // Posit Assistant
	Diff  string `json:"patch"`           // Posit Assistant
	Code  string `json:"code"`            // Posit Assistant, with the next one
	In    string `json:"language"`

	Place string `json:"workdir"` // Muse Code: the same as dir_path

	Named    string `json:"filePath"` // VS Code
	Patch    string `json:"input"`    // VS Code: what apply_patch is given
	Replaces []struct {
		File string `json:"filePath"`
	} `json:"replacements"` // VS Code
	Task struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"task"` // VS Code
	into bool // VS Code: a task, or a text for a terminal where something may be running
}

func (in *input) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &in.Command) == nil {
		return nil
	}
	type plain input
	return json.Unmarshal(raw, (*plain)(in))
}

// asClaude puts what Copilot CLI, Grok, Crush and Gemini CLI hand a hook into the words of Claude Code.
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
	case grok:
		ev.Tool = cmp.Or(map[string]string{"run_terminal_command": "Bash", "monitor": "Monitor", "search_replace": "Edit", "write": "Write"}[ev.Tool], ev.Tool)
		if host.Windows && (ev.Tool == "Bash" || ev.Tool == "Monitor") { // its shell there
			ev.Input.Goes = ev.Input.Goes || ev.Tool == "Monitor"
			ev.Tool = powerShell
		}
		ev.Input.Goes = ev.Input.Goes || bytes.Contains(ev.Response, []byte(`"type":"BackgroundTaskStarted"`)) || bytes.Contains(ev.Response, []byte(`"signal":"backgrounded"`))
	case crush:
		ev.Tool = cmp.Or(map[string]string{"bash": "Bash", "edit": "Edit", "multiedit": "MultiEdit", "write": "Write"}[ev.Tool], ev.Tool)
		// After a minute, or what the agent asked for, a command goes on in the background.
		ev.Input.Goes = ev.Input.Goes || bytes.HasPrefix(ev.Response, []byte(`"Command is taking longer than expected and has been moved to background.`))
		ev.Input.File = ev.inside(ev.Input.File)
		ev.Cwd = ev.inside(ev.Input.Work)
	case muse:
		ev.Input.Goes = ev.Input.Goes || bytes.Contains(ev.Response, []byte(`\"execution_state\":\"background_running\"`))
		ev.Input.File = ev.inside(ev.Input.Path)
		ev.Cwd = ev.inside(ev.Input.Place)
		ev.Tool = cmp.Or(map[string]string{"bash": "Bash", "edit_file": "Edit", "write_file": "Write"}[ev.Tool], ev.Tool)
		if host.Windows && ev.Tool == "Bash" { // its shell there
			ev.Tool = powerShell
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
	case posit:
		ev.Input.Goes = ev.Input.Later
		switch ev.Tool {
		case "executeCode": // as the command that would run it
			ev.Tool, ev.Input.Command = "Bash", "python3 -c "+quoted(ev.Input.Code)
			if !strings.EqualFold(ev.Input.In, "python") {
				ev.Input.Command = "Rscript -e " + quoted(ev.Input.Code)
			}
		case patchTool:
			ev.Input.Command = ev.Input.Diff
		default:
			ev.Tool = cmp.Or(map[string]string{"bash": "Bash", "powershell": powerShell, "edit": "Edit", "write": "Write", "notebookEdit": "NotebookEdit"}[ev.Tool], ev.Tool)
		}
	case vscode:
		ev.Input.File = ev.Input.Named
		switch ev.Tool {
		case "run_in_terminal", "send_to_terminal":
			ev.Input.into = ev.Tool == "send_to_terminal"
			ev.Tool = "Bash"
			if host.Windows {
				ev.Tool = powerShell
			}
			ev.Input.Goes = ev.Input.Mode == "async" || stillRuns.Match(ev.Response)
			ev.follow()
		case "create_and_run_task":
			ev.Tool, ev.Input.into, ev.Input.Command = "Bash", true, ev.Input.Task.Command
			for _, arg := range ev.Input.Task.Args {
				if strings.ContainsAny(arg, " \t\n") {
					arg = quoted(arg)
				}
				ev.Input.Command += " " + arg
			}
		case patchTool:
			ev.Input.Command = ev.Input.Patch
		case "create_file", "insert_edit_into_file", "replace_string_in_file":
			ev.Tool = "Write"
		case "multi_replace_string_in_file":
			ev.Tool = "MultiEdit"
		case "edit_notebook_file":
			ev.Tool = "NotebookEdit"
		}
	}
}

// VS Code's own agent keeps one terminal for the commands of a chat, which stays in the folder
// that a command went to. A hook is only told the folder of the project. So the hook before a
// command notes the folder that the command ends in (ends), and the one after it that it ran.
const (
	folderNow  = "folder"
	folderNext = "folder-after-"
)

// stays reports a command that runs in that terminal.
func (ev event) stays() bool {
	return ev.Host == vscode && ev.Tool == "Bash" && ev.Input.Mode != "async" && !ev.Input.into && sessionFolder(ev.Session) != ""
}

// What VS Code says of a command that still runs, which leaves its terminal to it, and of one
// that has ended its shell. The next command gets a new terminal, in the folder of the project.
var (
	stillRuns = regexp.MustCompile(`(?:running in terminal with ID=|was moved to the background using the ID )[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
	endedIt   = regexp.MustCompile(`(?:^"|\\n)exit\\n\\nCommand exited with code \d+"$`)
	edited    = regexp.MustCompile(`^"Note: The user manually edited the command to `)
)

// whereabouts is what is known of that terminal: where it can be, the likeliest first and "" for a folder
// that nothing names, and where it has been, which is where a `cd -` or a popd can lead.
type whereabouts struct{ Folders, Seen []string }

func (ev event) whereabouts() (at whereabouts) {
	text, err := os.ReadFile(filepath.Join(sessionFolder(ev.Session), folderNow))
	if err != nil || json.Unmarshal(text, &at) != nil || len(at.Folders) == 0 {
		return whereabouts{Folders: []string{ev.Cwd}}
	}
	return at
}

// follow puts the folder where the terminal is in place of the project's, and the others where it
// can be in also. VS Code does not say whether a command failed, so a cd behind a && may not have run.
func (ev *event) follow() {
	if !ev.stays() {
		return
	}
	now, at, project := filepath.Join(sessionFolder(ev.Session), folderNow), ev.whereabouts(), ev.Cwd
	var end stop
	if stillRuns.Match(ev.Response) || endedIt.Match(ev.Response) {
		os.Remove(now)
		at = whereabouts{Folders: []string{project}}
	} else if text, err := os.ReadFile(ev.ending()); ev.Name == "PostToolUse" && (err == nil && json.Unmarshal(text, &end) == nil || edited.Match(ev.Response)) {
		next := whereabouts{Seen: once(slices.Concat(end.Folders, at.Folders, at.Seen))}
		next.Seen = next.Seen[:min(len(next.Seen), 12)]
		for _, one := range end.Folders {
			if info, err := os.Stat(one); one == "" || err == nil && info.IsDir() {
				next.Folders = append(next.Folders, one)
			}
		}
		if end.Guess || len(next.Folders) == 0 || edited.Match(ev.Response) {
			next.Folders = slices.Concat(next.Folders, next.Seen, []string{project, ""})
		}
		next.Folders = once(next.Folders)
		if text, err := json.Marshal(next); err == nil && os.MkdirAll(filepath.Dir(now), 0o700) == nil && os.WriteFile(now, text, 0o600) == nil {
			at = next
		}
	}
	if ev.Name == "PostToolUse" {
		os.Remove(ev.ending())
	}
	if len(at.Folders) > 1 || at.Folders[0] != project {
		ev.project, ev.Cwd, ev.also = project, at.Folders[0], at.Folders[1:]
	}
}

// once is a list with each folder in it once, and "" last.
func once(folders []string) (list []string) {
	for _, one := range folders {
		if one != "" && !slices.Contains(list, one) {
			list = append(list, one)
		}
	}
	if slices.Contains(folders, "") {
		list = append(list, "")
	}
	return list
}

// ending is the note of where this call leaves the terminal.
func (ev event) ending() string {
	return filepath.Join(sessionFolder(ev.Session), fmt.Sprintf("%s%x", folderNext, sha256.Sum256([]byte(ev.ID)))[:len(folderNext)+16])
}

// ends writes that note, when the terminal is not only where it was.
func (ev event) ends(end *stop) {
	if note := ev.ending(); ev.stays() && end != nil && (end.Guess || !slices.Equal(once(end.Folders), once(append([]string{ev.Cwd}, ev.also...)))) {
		if text, err := json.Marshal(end); err == nil && os.MkdirAll(filepath.Dir(note), 0o700) == nil {
			os.WriteFile(note, text, 0o600)
		}
	}
}

// elsewhere reports a command with an rm, or a git that can throw something away, while the
// terminal is thought to be in another folder than the project's. That can be wrong, and VS Code
// can have started a new terminal since. So those look for themselves. VS Code runs a git that
// only reads without a question, and would ask about our line.
func (ev event) elsewhere() bool {
	if !ev.stays() || ev.project == "" {
		return false
	}
	for _, found := range rmOrGit.FindAllStringSubmatch(ev.Input.Command, -1) {
		if !slices.Contains([]string{"status", "log", "show", "diff", "grep", "blame", "ls-files", "rev-parse", "add", "commit"}, found[1]) {
			return true
		}
	}
	return false
}

var rmOrGit = regexp.MustCompile(`(?:^|[^\w.-])(?:rm|git(?:\s+-C\s+\S+|\s+-\S+)*(?:\s+([a-z-]+))?)\b`)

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
	if json.Unmarshal(raw, &in) != nil || in.Name == "" || in.Session == "" { // Grok has a hookEventName too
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

// putOnPath reports that the user's settings put the stand-ins first on the PATH of the agent's
// shells. Nothing else can where a hook only refuses.
func (ev event) putOnPath() bool {
	if ev.Host == reasonix {
		return loadedByReasonix()
	}
	var has struct {
		Env struct {
			Set struct{ PATH string } `json:"set"`
		} `json:"env"`
	}
	assistant := filepath.Join(os.Getenv("CLAUDE_PLUGIN_DATA"), "..", "..", "..", "..")
	text, err := os.ReadFile(filepath.Join(assistant, "settings.json"))
	if err != nil || json.Unmarshal(text, &has) != nil {
		return false
	}
	first, _, _ := strings.Cut(strings.ReplaceAll(has.Env.Set.PATH, "{env:HOME}", os.Getenv("HOME")), string(filepath.ListSeparator))
	folder := sharedFolder()
	_, err = os.Stat(filepath.Join(folder, "rm"))
	return err == nil && filepath.Clean(first) == folder
}

// bring is the command with a first line that puts the stand-ins first on its PATH, "" when
// an rm in it would not reach them all the same. The line loads a file: Codex holds a command
// against the user's own rules only while every word of it is plain, which "$PATH" is not.
func (ev event) bring() string {
	command, bin := ev.Input.Command, sharedFolder()
	if ev.Tool != "Bash" && ev.Tool != "Monitor" || ev.Input.into || bin == "" || os.Getenv("HOV_GUARD_RM") == "off" || movesRm(command) || standIns(bin) != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(filepath.Join(bin, "rm")); err != nil || !isThisProgram(real) {
		return ""
	}
	if !writePathFile(bin) {
		return ""
	}
	return ev.front(bin, command) + command
}

func writePathFile(bin string) bool {
	file, line := pathFile(bin), pathLine(filepath.Dir(bin))
	if text, err := os.ReadFile(file); err == nil && string(text) == line {
		return true
	}
	staged := fmt.Sprintf("%s.%d", file, os.Getpid())
	return os.WriteFile(staged, []byte(line), 0o600) == nil && os.Rename(staged, file) == nil
}

// startReasonix tells the agent what no hook can tell it later: after a command Reasonix hands on
// nothing. And it gives the line for the settings, whose path differs from machine to machine.
func startReasonix(out io.Writer, bin string) error {
	if !writePathFile(bin) {
		return errors.New("the file for its shells to load could not be written")
	}
	if store := spare.Store(); store != "" {
		fmt.Fprintf(out, "hov-guard: before each command it copies small files that Git does not hold, such as .env. Here it cannot tell you when a command deleted or overwrote one. "+
			"If one is gone or changed that should not be, look for it here, the newest first: ls -dt %s/*/taken/*\n"+
			"Each of these folders has the name of a checkout, the files that one command took, and a script that puts them back: sh <folder>/restore\n", store)
	}
	if !loadedByReasonix() {
		fmt.Fprintf(out, "hov-guard: only the commands you type are checked, and not what a script calls. For that the user adds this to %s, which you can tell them once:\n[tools.shell.env]\nBASH_ENV = '%s'\n",
			filepath.Join(reasonixHome(), "config.toml"), pathFile(bin))
	}
	return nil
}

func reasonixHome() string {
	user, _ := os.UserHomeDir()
	return cmp.Or(os.Getenv("REASONIX_HOME"), filepath.Join(user, ".reasonix"))
}

// loadedByReasonix reports that BASH_ENV in its settings names that file, which every bash then
// loads. Settings that it cannot be sure about count as none: then a command is refused when it
// deletes something that only shows once it runs.
func loadedByReasonix() bool {
	text, err := os.ReadFile(filepath.Join(reasonixHome(), "config.toml"))
	if err != nil {
		return false
	}
	for _, name := range []string{"reasonix.toml", ".reasonix/reasonix.toml"} { // which go before the user's
		its, err := os.ReadFile(filepath.Join(os.Getenv("REASONIX_WORKSPACE_ROOT"), name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if named, sure := bashEnv(string(its)); named != "" || !sure {
			return false
		}
	}
	named, sure := bashEnv(string(text))
	user, _ := os.UserHomeDir()
	for _, short := range []string{"~/", "$HOME/", "${HOME}/"} {
		if rest, ok := strings.CutPrefix(named, short); ok {
			named = filepath.Join(user, rest)
		}
	}
	bin := sharedFolder()
	_, err = os.Stat(filepath.Join(bin, "rm"))
	return err == nil && sure && named != "" && filepath.Clean(named) == pathFile(bin) && writePathFile(bin)
}

// bashEnv reads what Reasonix settings have as BASH_ENV. It is not sure of them when they name a
// shell that is not bash, or are written in a way that it does not read.
func bashEnv(settings string) (named string, sure bool) {
	table := ""
	for line := range strings.Lines(settings) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, `"""`) || strings.Contains(line, "'''") {
			return "", false
		}
		if strings.HasPrefix(line, "[") {
			name, _, _ := strings.Cut(strings.TrimLeft(line, "["), "]")
			table = plainKey(name) + "."
			continue
		}
		key, rest, _ := strings.Cut(line, "=")
		key = plainKey(table + key)
		if key != "tools" && key != "tools.shell" && !strings.HasPrefix(key, "tools.shell.") {
			continue
		}
		m := aText.FindStringSubmatch(strings.TrimSpace(rest))
		switch key {
		case "tools", "tools.shell", "tools.shell.env": // all in one line
			return "", false
		case "tools.shell.env.BASH_ENV", "tools.shell.prefer", "tools.shell.path":
			if m == nil {
				return "", false
			}
			value := cmp.Or(m[1], m[2])
			switch {
			case key == "tools.shell.env.BASH_ENV":
				named = value
			case value != "" && !slices.Contains([]string{"auto", "bash"}, strings.TrimSuffix(filepath.Base(value), ".exe")):
				return "", false
			}
		}
	}
	return named, true
}

// plainKey is a key of TOML without the quotes and spaces that it may have around its parts.
func plainKey(key string) string {
	return strings.NewReplacer(" ", "", "\t", "", `"`, "", "'", "").Replace(key)
}

var aText = regexp.MustCompile(`^(?:"([^"\\]*)"|'([^']*)')\s*(?:#.*)?$`)

func pathFile(bin string) string { return filepath.Join(filepath.Dir(bin), "path.sh") }

// front is what goes before a command. It loads that file in the agents that have done so from
// the start, and in Grok, where a rule that allows every command covers that and not a changed
// PATH, and where a rule for the file and one for the command cover both when "&&" joins them. That
// would leave what follows a "&" without the stand-ins, so there it is a line of its own too. The
// other agents hold each part of a command against the user's rules, and know a changed PATH for
// what it is.
func (ev event) front(bin, command string) string {
	load := ". " + quoted(pathFile(bin))
	switch ev.Host {
	case codex, agy, "omp", hermes:
		return load + " || exit\n"
	case grok:
		if strings.Contains(strings.NewReplacer("&&", "", ">&", "", "&>", "").Replace(command), "&") {
			return load + " || exit\n"
		}
		return load + " && "
	case muse: // which asks the user about each part that changes a variable, and not about this one
		return load + "; "
	case vscode: // whose terminal keeps its PATH, and that file adds to it once
		if filepath.Base(os.Getenv("SHELL")) != "fish" {
			return load + "; "
		}
	}
	return "export PATH=" + quoted(bin) + ":\"$PATH\"\n"
}

// asTyped takes that off again: after a command, these agents hand over what ran.
func (ev *event) asTyped() {
	if bin := sharedFolder(); ev.foreign() && ev.runs() && ev.Tool != patchTool && bin != "" {
		for _, typed := range []string{"", "&"} {
			ev.Input.Command = strings.TrimPrefix(ev.Input.Command, ev.front(bin, typed))
		}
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
