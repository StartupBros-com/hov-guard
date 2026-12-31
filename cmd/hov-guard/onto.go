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
// the last file alone, under that name. It speaks only where all of that is certain.
func (d *decider) ontoOneName(loop *syntax.ForClause, sh *shell) {
	each, ok := loop.Loop.(*syntax.WordIter)
	if !ok || !each.InPos.IsValid() || d.away || d.box || sh.cwd == "" {
		return
	}
	var call *syntax.CallExpr
	for _, st := range loop.Do {
		c, ok := st.Cmd.(*syntax.CallExpr)
		if !ok || len(c.Args) == 0 {
			return // something else decides what is moved, or how often
		}
		switch c.Args[0].Lit() {
		case "cd", "pushd", "break", "exit", "return", "mkdir":
			return
		case "mv":
			if call == nil && len(c.Assigns) == 0 {
				call = c
			}
		}
	}
	if call == nil {
		return
	}
	var operands []*syntax.Word
	for _, arg := range call.Args[1:] {
		switch option := arg.Lit(); {
		case option == "-f" || option == "-v" || option == "-u" || option == "-fv" || option == "-vf" || option == "--":
		case strings.HasPrefix(option, "-"):
			return // -n, -i and -b take nothing; -t names a folder, or fails
		default:
			operands = append(operands, arg)
		}
	}
	if len(operands) != 2 || !holds(operands[0], each.Name.Value) {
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
	if info, err := os.Stat(name); err == nil && info.IsDir() {
		return
	}
	if info, err := os.Stat(filepath.Dir(name)); err != nil || !info.IsDir() {
		return // mv fails
	}
	// Anything else in the command that speaks of the name may make the folder.
	if base := filepath.Base(name); strings.Count(d.typed, base) > 1 {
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
		"If it should be a folder, make it first: mkdir -p "+quoted(name)+" && ... . Otherwise give each file a name of its own.")
}

// holds reports a word with that variable in it.
func holds(word *syntax.Word, name string) (found bool) {
	syntax.Walk(word, func(node syntax.Node) bool {
		if p, ok := node.(*syntax.ParamExp); ok && p.Param != nil && p.Param.Value == name {
			found = true
		}
		return !found
	})
	return found
}
