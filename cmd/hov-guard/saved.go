package main

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/keep"
)

// Tables and rows may go when the same script has just saved the database they are in:
//
//	f=~/shop.dump; test ! -e "$f" && pg_dump -Fc "$DATABASE_URL" > "$f" && test -s "$f" && psql "$DATABASE_URL" -c "TRUNCATE orders"
//
// The copy is the permission, so there is no variable to set. It has to be the whole
// database: rows of other tables go with a cascade, and a copy of the one table does not
// bring them back. pg_dump stops when it cannot read a table, and && stops with it.
//
// Only this shape counts, with a word for word reading of every part. What stands in front of
// it can be anything, since the file is not there yet. Behind it nothing may run that could
// touch the file.

// pgAddress says which database a client of PostgreSQL opens, in the words of the command.
type pgAddress struct {
	in                   string // what the client is started through: docker exec shop-db
	set                  string // PGHOST=... in front of it
	host, port, user, db string
}

// savedIn is a database that a script has saved, and the folder its copy is in.
type savedIn struct {
	database pgAddress
	folder   string
}

var pgLogin = map[string]func(*pgAddress) *string{
	"-h": func(a *pgAddress) *string { return &a.host }, "--host": func(a *pgAddress) *string { return &a.host },
	"-p": func(a *pgAddress) *string { return &a.port }, "--port": func(a *pgAddress) *string { return &a.port },
	"-U": func(a *pgAddress) *string { return &a.user }, "--username": func(a *pgAddress) *string { return &a.user },
	"-d": func(a *pgAddress) *string { return &a.db }, "--dbname": func(a *pgAddress) *string { return &a.db },
}

// The other options that a client may have here: whether a value follows.
var (
	psqlOptions = map[string]bool{"-c": true, "--command": true, "-v": true, "--set": true, "--variable": true, "-P": true, "--pset": true,
		"-1": false, "--single-transaction": false, "-A": false, "--no-align": false, "-a": false, "--echo-all": false, "-b": false, "--echo-errors": false,
		"-e": false, "--echo-queries": false, "-q": false, "--quiet": false, "-t": false, "--tuples-only": false, "-w": false, "--no-password": false,
		"-x": false, "--expanded": false, "-X": false, "--no-psqlrc": false, "--csv": false}
	// None that leaves something out of the copy, or writes it elsewhere.
	pgDumpOptions = map[string]bool{"-F": true, "--format": true, "-Z": true, "--compress": true,
		"-v": false, "--verbose": false, "-w": false, "--no-password": false}
)

// A terminal or an open input changes nothing about which container it is.
var (
	ttyFlags = regexp.MustCompile(`^(?:-i|-t|-it|-ti|--interactive|--tty)$`)
	terminal = regexp.MustCompile(`^(?:-[a-z]*t[a-z]*|--tty)$`) // it changes the ends of lines, in a dump too
	stamp    = regexp.MustCompile(`\$\(date (?:-u )?["']?\+[\w%:.-]+["']?\)`)
	oneName  = regexp.MustCompile(`^\$([A-Za-z_]\w*)$`)
	otherDB  = regexp.MustCompile(`(?i)\\|\b(?:database|dblink\w*)\b`) // psql's own commands can open another one
	shortFor = regexp.MustCompile(`^(?:/private)?/(?:tmp|dev|proc|run|var/tmp|var/run|var/folders)(?:/|$)`)
)

// plainCall gives a command with words, and nothing when its end does not count or is turned round.
func plainCall(st *syntax.Stmt) *syntax.CallExpr {
	c, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || st.Negated || st.Background || st.Coprocess || len(c.Args) == 0 {
		return nil
	}
	return c
}

// fixedText reports a word that runs nothing and says what it says. With vars it may hold
// plain variables.
func fixedText(parts []syntax.WordPart, vars bool, sh *shell) bool {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
		case *syntax.SglQuoted:
			if p.Dollar {
				return false
			}
		case *syntax.DblQuoted:
			if p.Dollar || !fixedText(p.Parts, vars, sh) {
				return false
			}
		case *syntax.ParamExp:
			if !vars || p.Param == nil {
				return false
			}
			if whole := sh.written(p); whole != "$"+p.Param.Value && whole != "${"+p.Param.Value+"}" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// clientOf reads a call of psql or pg_dump: the database it opens and its other options. It is
// not ok when a word is there whose meaning is not known.
func clientOf(st *syntax.Stmt, client string, options map[string]bool, sh *shell) (to pgAddress, given [][2]string, ok bool) {
	c := plainCall(st)
	if c == nil {
		return to, nil, false
	}
	words := make([]string, len(c.Args))
	for i, w := range c.Args {
		words[i] = asWritten(w.Parts, sh)
	}
	at := slices.IndexFunc(words, func(word string) bool { return path.Base(word) == client })
	if at < 0 {
		return to, nil, false
	}
	for _, a := range c.Assigns {
		to.set += sh.written(a) + " "
	}
	before := pastClocks(words[:at])
	if client == "pg_dump" && slices.ContainsFunc(before, terminal.MatchString) {
		return to, nil, false
	}
	to.in = strings.Join(slices.DeleteFunc(slices.Clone(before), ttyFlags.MatchString), " ")
	var operands []string
	for i := at + 1; i < len(words); i++ {
		word, fixed := words[i], fixedText(c.Args[i].Parts, false, sh)
		if word == "" || word[0] != '-' {
			operands = append(operands, word)
			continue
		}
		for {
			name, value, attached := word, "", false
			if strings.HasPrefix(word, "--") {
				name, value, attached = strings.Cut(word, "=")
			} else if len(word) > 2 {
				name, value, attached = word[:2], word[2:], true
			}
			login := pgLogin[name]
			valued, known := options[name]
			if login == nil && !known {
				return to, nil, false
			}
			if login == nil && !valued {
				if attached && strings.HasPrefix(name, "--") {
					return to, nil, false
				}
				given = append(given, [2]string{name})
				if attached { // -Atc is -A -t -c
					word = "-" + value
					continue
				}
				break
			}
			if !attached {
				if i++; i >= len(words) {
					return to, nil, false
				}
				value, fixed = words[i], fixedText(c.Args[i].Parts, false, sh)
			}
			if login != nil {
				*login(&to) = value
			} else if given = append(given, [2]string{name, value}); !fixed {
				return to, nil, false
			}
			break
		}
	}
	for _, word := range operands {
		switch {
		case to.db == "":
			to.db = word
		case to.user == "" && client == "psql":
			to.user = word
		default:
			return to, nil, false
		}
	}
	return to, given, true
}

// writtenOut reads a psql whose SQL is all there to read, and that stays in its database.
func writtenOut(st *syntax.Stmt, sh *shell) (to pgAddress, ok bool) {
	to, given, ok := clientOf(st, "psql", psqlOptions, sh)
	if !ok {
		return to, false
	}
	var queries []string
	for _, option := range given {
		if option[0] == "-c" || option[0] == "--command" {
			queries = append(queries, option[1])
		}
	}
	for _, r := range st.Redirs {
		switch r.Op {
		case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			text := r.Hdoc
			if r.Op == syntax.WordHdoc {
				text = r.Word
			}
			if r.N != nil || text == nil || !fixedText(text.Parts, false, sh) {
				return to, false
			}
			queries = append(queries, sh.written(text))
		default:
			if !toNowhere(r, sh) {
				return to, false
			}
		}
	}
	return to, len(queries) > 0 && !slices.ContainsFunc(queries, otherDB.MatchString)
}

// toNowhere reports a redirect that writes no file: >/dev/null, 2>&1.
func toNowhere(r *syntax.Redirect, sh *shell) bool {
	to := asWritten(r.Word.Parts, sh)
	switch r.Op {
	case syntax.RdrOut, syntax.RdrAll, syntax.AppOut:
		return to == "/dev/null"
	case syntax.DplOut:
		return to == "1" || to == "2"
	}
	return false
}

// pastClocks drops the words that only time a command or limit how long it takes.
func pastClocks(words []string) []string {
	for len(words) > 0 {
		switch words[0] {
		case "time", "command", "nohup":
			words = words[1:]
		case "timeout":
			for words = words[1:]; len(words) > 0 && strings.HasPrefix(words[0], "-"); {
				if words[0] == "-k" || words[0] == "-s" || words[0] == "--kill-after" || words[0] == "--signal" {
					words = words[min(1, len(words)-1):]
				}
				words = words[1:]
			}
			words = words[min(1, len(words)):]
		default:
			return words
		}
	}
	return nil
}

// asWritten gives a word without the quotes that change nothing about it. A variable keeps
// its name.
func asWritten(parts []syntax.WordPart, sh *shell) string {
	var text strings.Builder
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			text.WriteString(p.Value)
		case *syntax.DblQuoted:
			text.WriteString(strings.ReplaceAll(asWritten(p.Parts, sh), `\"`, `"`))
		case *syntax.SglQuoted:
			if p.Dollar || strings.ContainsAny(p.Value, "$`\\") {
				text.WriteString(sh.written(p))
			} else {
				text.WriteString(p.Value)
			}
		case *syntax.ParamExp:
			if whole := sh.written(p); p.Param != nil && whole == "${"+p.Param.Value+"}" {
				text.WriteString("$" + p.Param.Value)
			} else {
				text.WriteString(whole)
			}
		default:
			text.WriteString(sh.written(p))
		}
	}
	return text.String()
}

// tested gives the file that `test <how> <file>` is about.
func tested(st *syntax.Stmt, how string, sh *shell) string {
	c := plainCall(st)
	if c == nil || len(c.Assigns)+len(st.Redirs) > 0 {
		return ""
	}
	words := make([]string, len(c.Args))
	for i, w := range c.Args {
		words[i] = asWritten(w.Parts, sh)
	}
	if words[0] == "[" && words[len(words)-1] == "]" {
		words[0], words = "test", words[:len(words)-1]
	}
	if len(words) < 3 || strings.Join(words[:len(words)-1], " ") != "test "+how {
		return ""
	}
	return words[len(words)-1]
}

// dumpsInto gives the database that a statement copies as a whole into file.
func dumpsInto(st *syntax.Stmt, file string, sh *shell) *pgAddress {
	from, given, ok := clientOf(st, "pg_dump", pgDumpOptions, sh)
	if !ok || len(st.Redirs) != 1 {
		return nil
	}
	if r := st.Redirs[0]; r.Op != syntax.RdrOut || r.N != nil && r.N.Value != "1" || asWritten(r.Word.Parts, sh) != file {
		return nil
	}
	custom := false
	for _, option := range given {
		if option[0] == "-F" || option[0] == "--format" {
			custom = option[1] == "c" || option[1] == "custom"
		}
	}
	if !custom {
		return nil
	}
	return &from
}

// folderOf gives the folder of the file that the word names, "" when nobody can say or when what
// is in it does not stay. set is the statement in front, which gives the variable its value.
func folderOf(file string, set *syntax.Stmt, sh *shell) string {
	if name := oneName.FindStringSubmatch(file); name != nil {
		c, ok := (*syntax.CallExpr)(nil), false
		if set != nil {
			c, ok = set.Cmd.(*syntax.CallExpr)
		}
		if !ok || len(c.Args) > 0 {
			return ""
		}
		file = ""
		for _, a := range c.Assigns {
			if a.Name != nil && a.Name.Value == name[1] {
				if a.Append || a.Index != nil || a.Value == nil {
					return ""
				}
				file = asWritten(a.Value.Parts, sh)
			}
		}
	}
	file = stamp.ReplaceAllString(file, "now")
	if rest, ok := strings.CutPrefix(file, "$HOME/"); ok {
		file = "~/" + rest
	}
	if strings.ContainsAny(file, "$`\\*?[]{}\"'") || strings.Contains(file, "..") || file == "" || strings.HasSuffix(file, "/") {
		return ""
	}
	if !strings.HasPrefix(file, "~/") && !filepath.IsAbs(file) {
		return "" // it could be anywhere by now
	}
	folder := path.Dir(path.Clean(file))
	if shortFor.MatchString(folder) {
		return ""
	}
	return folder
}

// looks reports a statement that reads and prints, and does nothing else.
func looks(st *syntax.Stmt, file string, sh *shell) bool {
	if st.Negated || st.Background || st.Coprocess || slices.ContainsFunc(st.Redirs, func(r *syntax.Redirect) bool { return !toNowhere(r, sh) }) {
		return false
	}
	if b, ok := st.Cmd.(*syntax.BinaryCmd); ok {
		return b.Op == syntax.Pipe && looks(b.X, file, sh) && looks(b.Y, file, sh)
	}
	c := plainCall(st)
	if c == nil || len(c.Assigns) > 0 || slices.ContainsFunc(c.Args, func(w *syntax.Word) bool { return !fixedText(w.Parts, true, sh) }) {
		return false
	}
	switch words := c.Args; asWritten(words[0].Parts, sh) {
	case "test", "[", "ls", "stat", "du", "wc", "echo", "cat", "grep", "head", "tail", "true":
		return true
	case "pg_restore":
		how := ""
		if len(words) == 3 {
			how = asWritten(words[1].Parts, sh)
		}
		return (how == "-l" || how == "--list") && asWritten(words[2].Parts, sh) == file
	}
	return false
}

// savedParts finds the statements of a script that run only when it has saved the database they
// are about, and after which nothing can happen to the copy. A script that another command runs
// does not count: what stands behind that command is not in it.
func savedParts(file *syntax.File, sh *shell) map[*syntax.Stmt]savedIn {
	if sh.depth > 0 || !strings.Contains(sh.src, "pg_dump") || !strings.Contains(sh.src, "psql") {
		return nil
	}
	trusted := true // a function can be called pg_dump, and a trap can remove the file at the end
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.FuncDecl:
			trusted = false
		case *syntax.Stmt:
			trusted = trusted && !n.Background && !n.Coprocess
		case *syntax.CallExpr:
			for _, w := range n.Args {
				switch strings.ReplaceAll(asWritten(w.Parts, sh), `\`, "") { // also behind command or builtin
				case "trap", "alias", "eval", "HOME":
					trusted = false
				}
			}
		case *syntax.Assign:
			trusted = trusted && (n.Name == nil || n.Name.Value != "HOME")
		}
		return trusted
	})
	if !trusted {
		return nil
	}
	var before *syntax.Stmt
	for i, st := range file.Stmts {
		parts := chain(st)
		for j, part := range parts {
			name := tested(part, "! -e", sh)
			if name == "" || len(parts) < j+4 || tested(parts[j+2], "-s", sh) != name {
				before = part
				continue
			}
			from, folder := dumpsInto(parts[j+1], name, sh), folderOf(name, before, sh)
			if from == nil || folder == "" {
				return nil
			}
			rest := parts[j+3:]
			for _, later := range file.Stmts[i+1:] {
				rest = append(rest, chain(later)...)
			}
			found := map[*syntax.Stmt]savedIn{}
			for i, later := range rest {
				client := later // psql, with its output through tail or not
				for {
					b, ok := client.Cmd.(*syntax.BinaryCmd)
					if !ok || b.Op != syntax.Pipe || client.Negated || len(client.Redirs) > 0 || !looks(b.Y, name, sh) {
						break
					}
					client = b.X
				}
				if to, ok := writtenOut(client, sh); ok && to == *from {
					if i < len(parts)-j-3 {
						found[client] = savedIn{*from, folder}
					}
				} else if !looks(later, name, sh) {
					return nil
				}
			}
			return found
		}
	}
	return nil
}

// isSaved reports that the script has saved the database that this psql opens.
func (d *decider) isSaved(st *syntax.Stmt, run running, sh *shell) bool {
	saved, ok := d.saved[st]
	if !ok || d.box || d.native {
		return false // in a container the file would go with it
	}
	if run.away {
		return true
	}
	folder := saved.folder
	if rest, ok := strings.CutPrefix(folder, "~"); ok {
		folder = d.where.Home + rest
	}
	return !d.where.Temporary(folder)
}

const spellOut = "If you were asked to remove exactly that, write the psql command out: psql itself and not a variable, not inside another command such as bash -c or ssh, with the SQL in -c or a here-document, no variable in it, and without psql's own backslash commands. " +
	"The refusal then gives a line that saves the whole database first."

// saveFirst words the way past a refused removal of tables or rows.
func (d *decider) saveFirst(st *syntax.Stmt, sh *shell) []string {
	if d.box || d.native {
		return nil
	}
	to, ok := writtenOut(st, sh)
	then := sh.written(st)
	if !ok || then == "" || sh.depth > 0 {
		return []string{spellOut, "Otherwise stop and ask the person you work for."}
	}
	copies := to.set
	if to.in != "" {
		copies += to.in + " "
	}
	copies += "pg_dump -Fc"
	for _, part := range [][2]string{{"-h", to.host}, {"-p", to.port}, {"-U", to.user}, {"-d", to.db}} {
		if part[1] != "" {
			copies += " " + part[0] + " " + pasted(part[1])
		}
	}
	name := to.db
	if !nameable.MatchString(name) {
		name = "database"
	}
	if strings.Contains(then, "\n") || len(then) > 400 {
		then = "<this psql command as it is>"
	}
	return []string{
		"Do this only when you were asked to remove exactly that. Needing an empty table for something else is not being asked: tell the person you work for instead.",
		"If you were asked, run this. It saves the whole database first, since a cascade empties other tables too, and removes nothing when the copy fails:",
		keep.CopyTo(name, "dump") + copies + ` > "$f" && test -s "$f" && ` + then,
		"What it needs, such as a variable, may stand in front. Behind it only psql and commands that look, such as ls, may follow.",
		"Then tell the person you work for where the copy is, and that rows others wrote while it was made are in neither place. If the database is too large to copy, stop and ask them.",
	}
}

// pasted gives a word as a shell reads it back.
func pasted(word string) string {
	switch {
	case unquoted.MatchString(word):
		return word
	case strings.ContainsAny(word, "$`") && !strings.ContainsAny(word, `"'\`):
		return `"` + word + `"`
	case strings.ContainsAny(word, "$`"):
		return word
	}
	return quoted(word)
}
