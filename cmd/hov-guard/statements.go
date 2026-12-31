package main

import (
	"regexp"
	"slices"
	"strings"
)

// ownLine is a line for psql itself, after which the SQL goes on. It may open another database or
// run a file. Every dump has \restrict near its top since August 2025.
var ownLine = regexp.MustCompile(`^\\(?:(?:restrict|unrestrict|set|unset|echo|qecho|warn|timing|pset|x|t|a|encoding|if|elif|else|endif|d\w*|c|connect|conninfo|i|ir|include|include_relative|o|out|cd|l|prompt|password)\b[^\\\n]*|![^\n]*)(?:\n|$)`)

// sends is how psql's own commands end a statement in place of the semicolon.
var sends = regexp.MustCompile(`^\\(?:g\w*|crosstabview|watch|;)[^\n;]*`)

// copyLine copies rows between a table and a file of the client. It ends with its line, and
// not at a semicolon. A query in it can do more than read, so that one is left alone.
var (
	copyLine = regexp.MustCompile(`(?i)^\\copy[ \t]+(?:\([ \t]*(?:select|table|values)\b|[\w."])`)
	copyRows = regexp.MustCompile(`(?i)^\\copy[ \t]+[\w."]+[ \t]*(?:\([^)\n]*\))?[ \t]*from[ \t]+stdin(?:[\s;]|$)`)
	lastRow  = regexp.MustCompile(`\n\\\.\r?(?:\n|$)`)
	blank    = regexp.MustCompile(`^\s*(?:--|$)`)
	copyMore = regexp.MustCompile(`^(?:[^;'"-]|-[^;'"-]|'[^']*'|"[^"]*")*;`) // psql sends the server what follows
)

// A string between $$ and $$, or $body$ and $body$: what a function or a DO block runs.
var (
	dollars = regexp.MustCompile(`^\$(?:[A-Za-z_][A-Za-z0-9_]*)?\$`)
	builds  = regexp.MustCompile(`(?i)^\s*(?:drop\s+(?:table|schema)|truncate)\b`) // a statement that a block puts together
	begun   = regexp.MustCompile(`^\s*(?:/\*[^*]*\*/\s*)?[(\pL]`)                  // the start of any statement
	openEnd = regexp.MustCompile(`;\s*(?:%|$)`)                                    // and of the next one
)

// What a statement does to the data that is there.
type loss int

const (
	sqlNoLoss   loss = iota
	sqlEveryRow      // overwrites a value in every row
	sqlRemoval       // removes a table, a column or its rows
)

// Recognize a narrow statement grammar, not SQL substrings. Stop rather
// than resynchronize inside unfamiliar client directives, escapes, dollar
// strings or bulk input. Non-matches remain review, not a read-only verdict.
//
// A temporary table holds nothing but what the same script put there.
func sqlLoss(text, tool string, strict bool) loss { return statementLoss(text, tool, strict, false) }

// statementLoss does that. In a block, such as the body of a DO, a statement can also follow a
// BEGIN, a THEN, an ELSE or a LOOP, and EXECUTE runs a string.
func statementLoss(text, tool string, strict, block bool) (found loss) {
	cases := 0     // CASE ... END in a value has a THEN and an ELSE too
	ended := false // the statement ends here, without a semicolon
	var made []string
	mysql := tool == "mysql" || tool == "mariadb"
	inDefinition := false
	// What a transaction does is held back until it is clear whether it is undone.
	open, before := false, sqlNoLoss
	var stmt []string
	// executes reports a removal in a string of an EXECUTE. Once its first one has begun another
	// statement, the later ones are only parts of that; behind USING they are values, and behind
	// = or <> something to compare with.
	handed := false
	executes := func(text string) bool {
		if !block || handed || len(stmt) == 0 || stmt[0] != "EXECUTE" || slices.Contains([]string{"=", ">"}, stmt[len(stmt)-1]) {
			return false
		}
		first := !slices.ContainsFunc(stmt[1:], func(word string) bool { return word != "(" && word != "FORMAT" && word != "CONCAT" })
		handed = first && begun.MatchString(text) && !openEnd.MatchString(text)
		return builds.MatchString(text)
	}
	for {
		text = strings.TrimLeft(text, " \n\t\r\f")
		switch {
		case ended || text == "" || text[0] == ';':
			cases = 0
			if len(stmt) > 0 {
				if stmt[0] == "COPY" || stmt[0] == "DELIMITER" {
					return found
				}
				// A stored body has its own semicolons. Resume top-level
				// checks after its standalone END, not after the first one.
				if inDefinition {
					inDefinition = len(stmt) != 1 || stmt[0] != "END"
				} else if strict && storedBody(stmt, tool) {
					inDefinition = true
				} else if name := temporary(stmt); strict && !mysql && name != "" {
					made = append(made, name)
				} else if strict && !mysql && onlyMade(stmt, made) {
					if stmt[0] == "DROP" { // the next one of that name is another table
						made = slices.DeleteFunc(made, func(name string) bool { return slices.Contains(stmt, name) })
					}
				} else if filterUnread(stmt) {
					// nobody can say
				} else if destructiveStatement(stmt, tool, strict) || strict && dropsColumn(stmt) {
					// MySQL cannot take back a DROP or a TRUNCATE.
					if !open || mysql && stmt[0] != "DELETE" {
						return sqlRemoval
					}
					found = sqlRemoval
				} else if strict && updatesEveryRow(stmt, tool) {
					found = max(found, sqlEveryRow)
				} else if strict {
					switch {
					case !open && begins(stmt):
						open, before = true, found
					case open && undoes(stmt, tool):
						made = nil
						open, found = strings.HasSuffix(strings.Join(stmt, " "), "AND CHAIN"), before
					case open && (slices.Contains([]string{"COMMIT", "END", "BEGIN", "START", "PREPARE"}, stmt[0]) || mysql && commits(stmt)):
						open = false
						if found == sqlRemoval {
							return found
						}
					}
				}
				stmt, handed = stmt[:0], false
			}
			if ended {
				ended = false
				continue
			}
			if text == "" {
				return found
			}
			text = text[1:]
		case strings.HasPrefix(text, "--") || mysql && text[0] == '#':
			if mysql && text[0] == '-' && len(text) > 2 && text[2] > ' ' {
				return found
			}
			_, text, _ = strings.Cut(text, "\n")
		case strings.HasPrefix(text, "/*"):
			comment, rest, ok := strings.Cut(text[2:], "*/")
			executable := mysql && (strings.HasPrefix(comment, "!") || strict && strings.HasPrefix(comment, "M!"))
			if !ok || strings.Contains(comment, "/*") || executable {
				return found
			}
			text = rest
		case strings.ContainsRune("'\"`", rune(text[0])):
			quote := text[0]
			text = text[1:]
			whole := text
			for {
				end := strings.IndexByte(text, quote)
				if end < 0 || strings.ContainsAny(text[:end], `\`) {
					return found
				}
				text = text[end+1:]
				if len(text) == 0 || text[0] != quote {
					break
				}
				text = text[1:]
			}
			if quote == '\'' && executes(whole[:len(whole)-len(text)-1]) {
				return sqlRemoval
			}
			if quote == '\'' || mysql && quote == '"' {
				stmt = append(stmt, "?")
			} else {
				stmt = append(stmt, "_quoted")
			}
		case strict && tool == "psql" && (strings.HasPrefix(text, "::") || text[0] == '['):
			n := len("::")
			if text[0] == '[' {
				n = 1
			}
			stmt, text = append(stmt, text[:n]), text[n:]
		case strict && tool == "psql" && len(stmt) == 0 && ownLine.MatchString(text): // \set ON_ERROR_STOP on
			_, text, _ = strings.Cut(text, "\n")
		case strict && tool == "psql" && len(stmt) > 0 && sends.MatchString(text):
			ended, text = true, text[len(sends.FindString(text)):]
		case strict && tool == "psql" && len(stmt) == 0 && copyLine.MatchString(text):
			line, rest, _ := strings.Cut(text, "\n")
			if more := line[len(copyMore.FindString(line)):]; more != line && !blank.MatchString(more) {
				return max(found, sqlLoss(more, tool, strict))
			}
			if copyRows.MatchString(line) { // they follow, up to a line with \.
				rest = ""
				if end := lastRow.FindStringIndex(text[len(line):]); end != nil {
					rest = text[len(line)+end[1]:]
				}
			}
			text = rest
		case strict && tool == "psql" && dollars.MatchString(text):
			mark := dollars.FindString(text)
			body, rest, ok := strings.Cut(text[len(mark):], mark)
			if !ok {
				return found
			}
			if executes(body) {
				return sqlRemoval
			}
			if len(stmt) > 0 && stmt[0] == "DO" {
				does := statementLoss(body, tool, strict, true)
				if does == sqlRemoval && !open {
					return does
				}
				found = max(found, does)
			}
			stmt, text = append(stmt, "?"), rest
		case text[0] == '\\' || !block && (text[0] == '$' || text[0] == '[' || text[0] == ':'):
			return found
		case sqlLetter(text[0]):
			i := 1
			for i < len(text) && (sqlLetter(text[i]) || text[i] >= '0' && text[i] <= '9' || text[i] == '$' && strict && tool == "psql") {
				i++
			}
			word, rest := strings.ToUpper(text[:i]), text[i:]
			if block {
				switch word {
				case "CASE": // as the first word it is a statement, which has others inside
					if len(stmt) > 0 && stmt[0] != "END" {
						cases++
					}
				case "END":
					cases = max(0, cases-1)
				case "USING": // not the one of a JOIN in brackets
					handed = handed || strings.Count(strings.Join(stmt, ""), "(") == strings.Count(strings.Join(stmt, ""), ")")
				case "BEGIN", "THEN", "ELSE", "LOOP":
					if cases == 0 && (len(stmt) == 0 || stmt[0] != "MERGE" && stmt[0] != "WITH") { // MERGE ... WHEN MATCHED THEN UPDATE
						ended, text = true, rest
						continue
					}
				}
			}
			stmt, text = append(stmt, word), rest
		default:
			stmt, text = append(stmt, text[:1]), text[1:]
		}
	}
}

// filterUnread reports a DELETE or an UPDATE that has its WHERE in a variable, as far as can be told.
func filterUnread(s []string) bool {
	if s[0] != "DELETE" && s[0] != "UPDATE" {
		return false
	}
	for i := 2; i < len(s); i++ {
		if s[i] == unread && !slices.Contains([]string{"FROM", "ONLY", ".", "=", ","}, s[i-1]) {
			return true
		}
	}
	return false
}

// temporary gives the name of the temporary table that a statement makes. One that lasts is
// no use here: psql goes on after a CREATE TABLE that found the table there.
func temporary(s []string) string {
	if len(s) < 4 || s[0] != "CREATE" || s[1] != "TEMP" && s[1] != "TEMPORARY" || s[2] != "TABLE" {
		return ""
	}
	if at := slices.Index(s, "COMMIT"); at > 0 && at+1 < len(s) && s[at+1] == "DROP" {
		return "" // it goes at the end of the transaction, wherever that is
	}
	name := s[3:]
	if len(name) > 3 && name[0] == "IF" && name[2] == "EXISTS" {
		name = name[3:]
	}
	if name[0] == "_quoted" {
		return ""
	}
	return name[0]
}

// onlyMade reports a DROP, a TRUNCATE or a DELETE of one temporary table of the script.
func onlyMade(s []string, made []string) bool {
	s = slices.DeleteFunc(slices.Clone(s), func(word string) bool { return word == "IF" || word == "EXISTS" })
	if len(s) < 2 {
		return false
	}
	at := 1
	switch s[0] {
	case "DROP":
		if s[1] != "TABLE" {
			return false
		}
		at = 2
	case "TRUNCATE":
		if s[1] == "TABLE" {
			at = 2
		}
	case "DELETE", "ALTER":
		at = 2
	default:
		return false
	}
	return at < len(s) && slices.Contains(made, s[at]) && (at+1 == len(s) || s[at+1] != "," && s[at+1] != ".")
}

// begins reports the start of a transaction, whatever kind it asks for.
func begins(s []string) bool {
	return s[0] == "BEGIN" && !slices.Contains(s, "ATOMIC") || s[0] == "START" && len(s) > 1 && s[1] == "TRANSACTION"
}

// undoes reports the end of one that takes everything in it back.
func undoes(s []string, tool string) bool {
	return s[0] == "ROLLBACK" && !slices.Contains(s, "TO") && !slices.Contains(s, "PREPARED") || s[0] == "ABORT" && tool == "psql"
}

// commits reports a statement that MySQL may commit the open transaction at. All but these
// do, or can.
func commits(s []string) bool {
	switch s[0] {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "WITH", "VALUES", "SHOW", "EXPLAIN", "DESCRIBE", "DESC", "DO", "USE", "SAVEPOINT", "RELEASE", "ROLLBACK":
		return false
	case "SET":
		return slices.Contains(s, "AUTOCOMMIT") || slices.Contains(s, "PASSWORD")
	}
	return true
}

func storedBody(stmt []string, tool string) bool {
	if len(stmt) < 2 || stmt[0] != "CREATE" {
		return false
	}
	switch tool {
	case "sqlite3":
		return stmt[1] == "TRIGGER" || len(stmt) > 2 && (stmt[1] == "TEMP" || stmt[1] == "TEMPORARY") && stmt[2] == "TRIGGER"
	case "psql":
		if len(stmt) > 3 && stmt[1] == "OR" && stmt[2] == "REPLACE" {
			stmt = stmt[2:]
		}
		if stmt[1] == "PROCEDURE" || stmt[1] == "FUNCTION" {
			for i := 2; i+1 < len(stmt); i++ {
				if stmt[i] == "BEGIN" && stmt[i+1] == "ATOMIC" {
					return true
				}
			}
		}
	}
	return false
}

func sqlLetter(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func destructiveStatement(s []string, tool string, strict bool) bool {
	if tool == "sqlite3" && (s[0] == "TRUNCATE" || s[0] == "DROP" && len(s) > 1 && s[1] != "TABLE") {
		return false
	}
	var target []string
	switch {
	case len(s) >= 3 && s[0] == "DROP":
		switch s[1] {
		case "TABLE", "SCHEMA", "DATABASE", "KEYSPACE":
			target = s[2:]
		default:
			return false
		}
		if target[0] == "IF" {
			if len(target) < 3 || target[1] != "EXISTS" {
				return false
			}
			target = target[2:]
		}
		if s[1] == "DATABASE" && forTests(strings.ReplaceAll(target[0], unread, "1")) {
			return false
		}
		if len(target) == 5 && s[1] == "DATABASE" && strings.Join(target[1:], " ") == "WITH ( FORCE )" {
			target = target[:1]
		}
	case len(s) >= 2 && s[0] == "TRUNCATE":
		target = s[1:]
		if target[0] == "TABLE" {
			target = target[1:]
		}
	case len(s) >= 3 && s[0] == "DELETE" && s[1] == "FROM":
		target = s[2:]
	default:
		return false
	}
	if !strict && s[0] != "DELETE" {
		return len(target) > 0 && sqlLetter(target[0][0])
	}
	for {
		if len(target) == 0 || !sqlLetter(target[0][0]) {
			return false
		}
		target = target[1:]
		if len(target) == 0 {
			return true
		}
		if target[0] == "." || target[0] == "," && s[0] != "DELETE" && tool != "sqlite3" {
			target = target[1:]
			continue
		}
		break
	}
	if s[0] == "DELETE" && target[0] == "RETURNING" { // it empties the table and lists what was in it
		return true
	}
	if s[0] == "DELETE" || tool == "sqlite3" {
		return false
	}
	if s[0] == "TRUNCATE" && tool == "psql" && len(target) >= 2 && (target[0] == "RESTART" || target[0] == "CONTINUE") && target[1] == "IDENTITY" {
		target = target[2:]
	}
	return len(target) == 0 || len(target) == 1 && (target[0] == "CASCADE" || target[0] == "RESTRICT")
}

// What ALTER TABLE can drop that holds no data. Anything else after DROP is a column,
// with or without the word, or in MySQL a partition with its rows.
var dropsNoData = map[string]bool{"CONSTRAINT": true, "DEFAULT": true, "NOT": true, "INDEX": true, "KEY": true, "PRIMARY": true,
	"FOREIGN": true, "CHECK": true, "IDENTITY": true, "EXPRESSION": true}

// dropsColumn reports ALTER TABLE ... DROP of something that holds data.
func dropsColumn(s []string) bool {
	if len(s) < 5 || s[0] != "ALTER" || s[1] != "TABLE" {
		return false
	}
	for i := 3; i+1 < len(s); i++ {
		if s[i] != "DROP" {
			continue
		}
		what := s[i+1]
		if what == "IF" && i+3 < len(s) && s[i+2] == "EXISTS" {
			what = s[i+3]
		}
		if sqlLetter(what[0]) && !dropsNoData[what] {
			return true
		}
	}
	return false
}

// updatesEveryRow reports an UPDATE that nothing narrows: no WHERE of its own, and in
// MySQL no LIMIT. One inside brackets belongs to a query in the statement. A SQLite file
// is mostly an agent's own, and is left alone.
func updatesEveryRow(s []string, tool string) bool {
	if s[0] != "UPDATE" || tool == "sqlite3" {
		return false
	}
	depth, sets := 0, false
	for _, word := range s[1:] {
		switch word {
		case "(":
			depth++
		case ")":
			depth--
		case "SET":
			sets = sets || depth == 0
		case "WHERE", "LIMIT":
			if depth == 0 {
				return false
			}
		}
	}
	return sets
}
