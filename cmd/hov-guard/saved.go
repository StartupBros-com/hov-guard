package main

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/StartupBros-com/hov-guard/internal/keep"
)

// A table may go when the same line has just saved the database it is in:
//
//	f=~/shop.dump; pg_dump -Fc "$DATABASE_URL" > "$f" && test -s "$f" && psql "$DATABASE_URL" -c "TRUNCATE orders"
//
// The copy is the permission, so there is no variable to set. It has to be the whole
// database: rows of other tables go with a cascade, and a copy of the one table does not
// bring them back. pg_dump stops when it cannot read a table, and && stops with it.

// pgAddress says which database a client of PostgreSQL opens, in the words of the command.
type pgAddress struct {
	in                   string // what the client is started through: docker exec shop-db
	set                  string // PGHOST=... in front of it
	host, port, user, db string
}

// pgOption is an option of a client: whether a value follows, and the address it is a part of.
type pgOption struct {
	valued bool
	part   func(*pgAddress) *string
}

var (
	pgLogin = map[string]pgOption{
		"-h": {true, func(a *pgAddress) *string { return &a.host }}, "--host": {true, func(a *pgAddress) *string { return &a.host }},
		"-p": {true, func(a *pgAddress) *string { return &a.port }}, "--port": {true, func(a *pgAddress) *string { return &a.port }},
		"-U": {true, func(a *pgAddress) *string { return &a.user }}, "--username": {true, func(a *pgAddress) *string { return &a.user }},
		"-d": {true, func(a *pgAddress) *string { return &a.db }}, "--dbname": {true, func(a *pgAddress) *string { return &a.db }},
	}
	psqlOptions = pgOptions("-1 -a -b -A -e -E -n -q -s -S -t -w -W -x -X "+strings.Join(sqlSwitches["psql"], " "),
		"-c --command -f --file -v --set --variable -P --pset -o --output -L --log-file -F --field-separator -R --record-separator -T --table-attr")
	// All that leave nothing out of the copy. With another one, it may lack a table or all rows.
	pgDumpOptions = pgOptions("-b --blobs --large-objects -c --clean -C --create -O --no-owner -v --verbose -w --no-password -W --password "+
		"-x --no-acl --no-privileges --if-exists --inserts --column-inserts --no-comments --no-publications --no-subscriptions "+
		"--no-security-labels --no-tablespaces --no-table-access-method --no-toast-compression --quote-all-identifiers "+
		"--serializable-deferrable --disable-triggers --load-via-partition-root",
		"-F --format -f --file -Z --compress -j --jobs -E --encoding --lock-wait-timeout --rows-per-insert --role --extra-float-digits")
)

func pgOptions(switches, valued string) map[string]pgOption {
	all := map[string]pgOption{}
	for name, option := range pgLogin {
		all[name] = option
	}
	for _, name := range strings.Fields(switches) {
		all[name] = pgOption{}
	}
	for _, name := range strings.Fields(valued) {
		all[name] = pgOption{valued: true}
	}
	return all
}

// pgServerSet is a setting in front of a client that says which database it opens.
var pgServerSet = regexp.MustCompile(`^(?:PG(?:HOST|HOSTADDR|PORT|USER|DATABASE|SERVICE|SERVICEFILE|SYSCONFDIR)|DOCKER_\w+|CONTAINER_\w+)$`)

// clientOf reads a call of psql or pg_dump: the database it opens and the values of its other
// options. It is not ok when a word is there whose meaning is not known.
func clientOf(st *syntax.Stmt, client string, options map[string]pgOption, sh *shell) (to pgAddress, given map[string]string, ok bool) {
	c, call := st.Cmd.(*syntax.CallExpr)
	if !call {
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
		if a.Name != nil && pgServerSet.MatchString(a.Name.Value) {
			to.set += sh.written(a) + " "
		}
	}
	before := pastClocks(words[:at])
	if tool := slices.IndexFunc(before, func(word string) bool { return dockerLike[path.Base(word)] != "" }); tool >= 0 {
		// A terminal or an open input changes nothing about which container it is.
		before = slices.DeleteFunc(slices.Clone(before), func(word string) bool { return ttyFlags.MatchString(word) })
	}
	to.in = strings.Join(before, " ")
	given = map[string]string{}
	var operands []string
	for args := words[at+1:]; len(args) > 0; {
		word := args[0]
		args = args[1:]
		if word == "" || word[0] != '-' || word == "-" {
			operands = append(operands, word)
			continue
		}
		name, value, attached := word, "", false
		if strings.HasPrefix(word, "--") {
			name, value, attached = strings.Cut(word, "=")
		} else if len(word) > 2 {
			name, value, attached = word[:2], word[2:], true
		}
		option, known := options[name]
		if !known || attached && !option.valued && word[1] == '-' {
			return to, nil, false
		}
		if !option.valued {
			if attached { // -xO is -x -O
				args = append([]string{"-" + value}, args...)
			}
			given[name] = ""
			continue
		}
		if !attached {
			if len(args) == 0 {
				return to, nil, false
			}
			value, args = args[0], args[1:]
		}
		if option.part != nil {
			*option.part(&to) = value
		} else {
			given[name] = value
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

// pastClocks drops the words that only time a command or limit how long it takes.
func pastClocks(words []string) []string {
	for len(words) > 0 {
		switch words[0] {
		case "time", "command", "nohup":
			words = words[1:]
		case "timeout":
			for words = words[1:]; len(words) > 0 && strings.HasPrefix(words[0], "-"); {
				words = words[1:]
			}
			words = words[min(1, len(words)):]
		default:
			return words
		}
	}
	return nil
}

var ttyFlags = regexp.MustCompile(`^(?:-[itT]+|--interactive|--tty|--no-TTY)$`)

// asWritten gives a word without the quotes that change nothing about it. A variable keeps
// its name.
func asWritten(parts []syntax.WordPart, sh *shell) string {
	var text strings.Builder
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			text.WriteString(p.Value)
		case *syntax.DblQuoted:
			text.WriteString(asWritten(p.Parts, sh))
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

// wholeCopy gives the database that a statement copies as a whole into a file, nil when it does
// not, or when that is not sure.
func (d *decider) wholeCopy(st *syntax.Stmt, sh *shell) *pgAddress {
	from, given, ok := clientOf(st, "pg_dump", pgDumpOptions, sh)
	if !ok || d.box || st.Negated || st.Background || st.Coprocess {
		return nil // in a container the file would go with it
	}
	file := given["-f"] + given["--file"]
	if file != "" && slices.ContainsFunc(strings.Fields(from.in), func(word string) bool { return dockerLike[path.Base(word)] != "" }) {
		return nil
	}
	for _, r := range st.Redirs {
		if r.Op == syntax.RdrOut && (r.N == nil || r.N.Value == "1") && file == "" {
			file = asWritten(r.Word.Parts, sh)
		} else if r.N == nil || r.N.Value != "2" {
			return nil
		}
	}
	if file == "" || strings.HasPrefix(file, "/dev/") {
		return nil
	}
	if full, ok := spot(sh.cwd, file); ok && !strings.ContainsAny(file, "$`~") && d.where.Temporary(full) {
		return nil // it goes at the next start of the machine
	}
	return &from
}

// looksOn reports a statement between the copy and the removal that changes neither.
func looksOn(st *syntax.Stmt, sh *shell) bool {
	for _, r := range st.Redirs {
		if r.Op != syntax.DplOut && asWritten(r.Word.Parts, sh) != "/dev/null" {
			return false
		}
	}
	switch c := st.Cmd.(type) {
	case *syntax.TestClause:
		return true
	case *syntax.BinaryCmd:
		return c.Op == syntax.Pipe && looksOn(c.X, sh) && looksOn(c.Y, sh)
	case *syntax.CallExpr:
		if len(c.Args) == 0 || len(c.Assigns) > 0 {
			return false
		}
		switch asWritten(c.Args[0].Parts, sh) {
		case "test", "[", "ls", "stat", "du", "wc", "file", "echo", "printf", "date", "grep", "head", "tail":
			return true
		case "pg_restore":
			return slices.ContainsFunc(c.Args[1:], func(w *syntax.Word) bool {
				word := asWritten(w.Parts, sh)
				return word == "-l" || word == "--list"
			})
		}
	}
	return false
}

// keepsFor follows the copy along a && b && c: which database is saved when the next part
// starts, given what was before this one.
func (d *decider) keepsFor(st *syntax.Stmt, saved *pgAddress, sh *shell) *pgAddress {
	if now := d.wholeCopy(st, sh); now != nil {
		return now
	}
	if saved == nil || looksOn(st, sh) {
		return saved
	}
	if to, _, ok := clientOf(st, "psql", psqlOptions, sh); ok && to == *saved {
		return saved
	}
	return nil
}

// isSaved reports that the line has saved the database that this psql opens.
func (d *decider) isSaved(st *syntax.Stmt, sh *shell) bool {
	saved := d.saved[st]
	if saved == nil {
		return false
	}
	to, _, ok := clientOf(st, "psql", psqlOptions, sh)
	return ok && to == *saved
}

// saveFirst words the way past a refused removal of tables or rows, nil when no line can be
// given that is right for this database.
func (d *decider) saveFirst(st *syntax.Stmt, sh *shell) []string {
	to, _, ok := clientOf(st, "psql", psqlOptions, sh)
	if !ok || d.box || d.native || sh.written(st) == "" {
		return nil
	}
	copies := ""
	for _, a := range st.Cmd.(*syntax.CallExpr).Assigns {
		copies += sh.written(a) + " "
	}
	if to.in != "" {
		copies += to.in + " "
	}
	copies += "pg_dump -Fc"
	for _, part := range [][2]string{{"-h", to.host}, {"-p", to.port}, {"-U", to.user}, {"-d", to.db}} {
		if part[1] != "" {
			copies += " " + part[0] + " " + pasted(part[1])
		}
	}
	name, then := to.db, sh.written(st)
	if !nameable.MatchString(name) {
		name = "database"
	}
	if strings.Contains(then, "\n") || len(then) > 400 {
		then = "<this psql command as it is>"
	}
	return []string{
		"Do this only when you were asked to remove exactly that. Needing an empty table for something else is not being asked: tell the person you work for instead.",
		"If you were asked, put this where the psql command stands. It saves the whole database first, since a cascade empties other tables too, and removes nothing when the copy fails:",
		keep.CopyTo(name, "dump") + copies + ` > "$f" && test -s "$f" && ` + then,
		"Then tell the person you work for where the copy is. If the database is too large to copy, stop and ask them.",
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
