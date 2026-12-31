package main

import (
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// ontoOneName refuses a loop that moves one file after another to the same name, where that
// name is no folder: `for f in *.csv; do mv "$f" archive; done` with no folder archive leaves
// the last file alone, under that name. It speaks only where all of that is certain, so not
// when another command comes before the moves or between them: it can make the folder, or be
// done with the file by the time the next one takes its place.
func (d *decider) ontoOneName(loop *syntax.ForClause, sh *shell) {
	each, ok := loop.Loop.(*syntax.WordIter)
	if !ok || !each.InPos.IsValid() || d.away || d.box || d.acted || sh.cwd == "" {
		return
	}
	var call *syntax.CallExpr
	for _, st := range loop.Do {
		c, ok := st.Cmd.(*syntax.CallExpr)
		if !ok || len(c.Args) == 0 {
			return // something else decides what is moved, or how often
		}
		if call == nil && len(c.Assigns) == 0 && c.Args[0].Lit() == "mv" {
			call = c
		}
	}
	busy := false
	// In the loop a cd goes elsewhere, and a sleep can be for a program that reads each file.
	syntax.Walk(loop, func(node syntax.Node) bool {
		if c, ok := node.(*syntax.CallExpr); ok && c != call {
			busy = busy || !idle(c) || slices.Contains([]string{"cd", "pushd", "popd", "sleep"}, called(c))
		}
		return !busy
	})
	if call == nil || busy {
		return
	}
	var operands []*syntax.Word
	for _, arg := range call.Args[1:] {
		switch option := arg.Lit(); {
		case option == "-f" || option == "-v" || option == "-fv" || option == "-vf" || option == "--":
		case strings.HasPrefix(option, "-"):
			return // -n, -i, -u and -b can spare a file; -t names a folder, or fails
		default:
			operands = append(operands, arg)
		}
	}
	if len(operands) != 2 || !justThat(operands[0], each.Name.Value) {
		return
	}
	to := d.read(operands[1])
	if !to.known || to.all || to.text == "" || strings.HasSuffix(to.text, "/") || strings.HasPrefix(to.text, "/dev/") {
		return
	}
	from := func(path string) string {
		if filepath.IsAbs(path) {
			return filepath.Clean(path)
		}
		return filepath.Join(sh.cwd, path)
	}
	name := from(to.text)
	info, err := os.Stat(name)
	if err == nil && info.IsDir() {
		return
	}
	instead := "Give each file a name of its own, or name a folder."
	if err != nil {
		instead = "If it should be a folder, make it first: mkdir -p " + quoted(name) + " && ... . Otherwise give each file a name of its own."
	}
	if info, err := os.Stat(filepath.Dir(name)); err != nil || !info.IsDir() {
		return // mv fails
	}
	// A test for the folder that comes first decides whether any of this runs.
	if to := int(loop.End().Offset()); to > len(sh.src) || strings.Count(sh.src[:to], filepath.Base(name)) > 1 {
		return
	}
	var files []string
	for _, item := range each.Items {
		pattern := item.Lit()
		if pattern == "" {
			if pattern, ok = literal(item.Parts, false); !ok {
				return // nobody can say how many there are
			}
		}
		if strings.ContainsAny(pattern, `{\`) {
			return
		}
		if rest, home := strings.CutPrefix(pattern, "~/"); home {
			pattern = filepath.Join(d.where.Home, rest)
		}
		found := []string{from(pattern)}
		if strings.ContainsAny(item.Lit(), "*?[") {
			found, _ = filepath.Glob(from(pattern))
		}
		for _, one := range found {
			if info, err := os.Lstat(one); err == nil && !info.IsDir() && !slices.Contains(files, one) {
				files = append(files, one)
			}
		}
	}
	if len(files) < 2 || !slices.ContainsFunc(files, func(one string) bool { return !d.where.Temporary(one) }) {
		return
	}
	d.refuse(answer{Rule: ruleOnto, Fixed: true}, refused,
		"This loop moves "+strconv.Itoa(len(files))+" files one after another to "+name+", which is not a folder: each takes the place of the one before, and only the last is left.",
		instead)
}

// idle reports a command that makes no folder and reads no file.
func idle(c *syntax.CallExpr) bool {
	switch called(c) {
	case "", ":", "true", "echo", "printf", "pwd", "ls", "test", "[", "sleep", "date", "set", "shopt", "unset", "cd", "pushd", "popd":
		return true
	}
	return false
}

// called is the command as it is written, "" for one that only sets variables.
func called(c *syntax.CallExpr) string {
	if len(c.Args) == 0 {
		return ""
	}
	if name := c.Args[0].Lit(); name != "" {
		return name
	}
	return "?"
}

// justThat reports a word that is that variable and nothing else.
func justThat(word *syntax.Word, name string) bool {
	parts := word.Parts
	if len(parts) == 1 {
		if quotes, ok := parts[0].(*syntax.DblQuoted); ok {
			parts = quotes.Parts
		}
	}
	if len(parts) != 1 {
		return false
	}
	p, ok := parts[0].(*syntax.ParamExp)
	return ok && p.Param != nil && p.Param.Value == name && !p.Excl && !p.Length && !p.Width &&
		p.Index == nil && p.Slice == nil && p.Repl == nil && p.Exp == nil
}
