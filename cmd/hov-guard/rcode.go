package main

import (
	"regexp"
	"strings"
)

// Code for R, typed after Rscript -e or handed to it on its input, or run by Posit Assistant in the
// session of R that it has open. It is written so that the check for the other languages reads it.

var (
	rProgram = regexp.MustCompile(`^(?:Rscript|R)$`)

	rRaw   = regexp.MustCompile(`^[rR](["'])(-*)([(\[{])`)
	rName  = regexp.MustCompile(`^[A-Za-z.][\w.]*(?:::+[\w.]+)?`)
	rText  = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	rArg   = regexp.MustCompile(`^([A-Za-z.][\w.]*)\s*=\s*((?s:[^=].*))$`)
	rCalls = regexp.MustCompile(`\b(?:unlink|dir_delete|system2?)\(`)
	rNames = []struct {
		is *regexp.Regexp
		as string
	}{
		{regexp.MustCompile(`\bSys\.getenv\(\s*"HOME"\s*\)`), `getenv("HOME")`},
		{regexp.MustCompile(`\b(?:fs::)?path_home\(\s*\)`), "Path.home()"},
		{regexp.MustCompile(`\b(?:path\.expand|normalizePath|(?:fs::)?path_expand)\(`), "expanduser("},
		{regexp.MustCompile(`\b(?:file\.path|fs::path)\(`), "path.join("},
	}
)

// rPlain is code of R without its comments, with each text on one line in double quotes, = for <-
// and no dot in the name of a variable.
func rPlain(code string) string {
	var out strings.Builder
	text := func(s string) { out.WriteString(`"` + rText.Replace(s) + `"`) }
	for i := 0; i < len(code); {
		rest := code[i:]
		if m := rRaw.FindStringSubmatch(rest); m != nil {
			ends := map[string]string{"(": ")", "[": "]", "{": "}"}[m[3]] + m[2] + m[1]
			inside, _, _ := strings.Cut(rest[len(m[0]):], ends)
			text(inside)
			i += len(m[0]) + len(inside) + len(ends)
			continue
		}
		if name := rName.FindString(rest); name != "" {
			if i += len(name); !strings.HasPrefix(strings.TrimLeft(code[i:], " \t"), "(") {
				name = strings.ReplaceAll(name, ".", "_")
			}
			out.WriteString(name)
			continue
		}
		switch q := rest[0]; {
		case q == '#':
			line, _, _ := strings.Cut(rest, "\n")
			i += len(line)
		case q == '"' || q == '\'' || q == '`':
			var inside strings.Builder
			for i++; i < len(code) && code[i] != q; i++ {
				if code[i] == '\\' && i+1 < len(code) {
					i++
					if code[i] == 'n' || code[i] == 't' {
						inside.WriteByte(map[byte]byte{'n': '\n', 't': '\t'}[code[i]])
						continue
					}
				}
				inside.WriteByte(code[i])
			}
			i++
			text(inside.String())
		case strings.HasPrefix(rest, "<<-"):
			out.WriteByte('=')
			i += 3
		case strings.HasPrefix(rest, "<-"):
			out.WriteByte('=')
			i += 2
		case q >= '0' && q <= '9': // 1.5, x2
			n := len(rest) - len(strings.TrimLeft(rest, "0123456789.eExXLabcdefABCDEF_"))
			out.WriteString(rest[:n])
			i += n
		default:
			out.WriteByte(q)
			i++
		}
	}
	return out.String()
}

// rGiven puts what a call is given in the order of these parameters: first what has a name, which
// R lets be cut short, then the rest.
func rGiven(args []string, names ...string) []string {
	given, rest := make([]string, len(names)), []string(nil)
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		m := rArg.FindStringSubmatch(arg)
		if m == nil {
			rest = append(rest, arg)
			continue
		}
		for i, name := range names {
			if strings.HasPrefix(name, m[1]) && given[i] == "" {
				given[i] = m[2]
				break
			}
		}
	}
	for i := range given {
		if given[i] == "" && len(rest) > 0 {
			given[i], rest = rest[0], rest[1:]
		}
	}
	return given
}

// rEach gives the values in a c(...), also of one that a variable holds.
func rEach(value string, bound map[string]string, depth int) (all []string) {
	if to, ok := bound[value]; ok && depth < 8 && strings.HasPrefix(to, "c(") {
		return rEach(to, bound, depth+1)
	}
	list, ok := strings.CutPrefix(value, "c(")
	if !ok || !strings.HasSuffix(list, ")") || depth > 8 {
		return []string{value}
	}
	for _, one := range arguments(list, true) {
		all = append(all, rEach(strings.TrimSpace(one), bound, depth+1)...)
	}
	return all
}

// rWords is what system2 puts behind the program. It quotes nothing, so a shell reads it all. What
// is not written out is left out.
func rWords(value string, bound map[string]string) (words []string) {
	for _, one := range rEach(value, bound, 0) {
		if to, ok := bound[one]; ok {
			one = to
		}
		if inside, ok := strings.CutPrefix(one, "shQuote("); ok {
			if args := arguments(inside, true); len(args) > 0 {
				for _, word := range rWords(strings.TrimSpace(args[0]), bound) {
					words = append(words, quoted(word))
				}
			}
			continue
		}
		if inside, ok := strings.CutPrefix(one, "expanduser("); ok {
			one = strings.TrimSuffix(inside, ")")
		}
		if m := quotedText.FindStringSubmatch(one); m != nil {
			words = append(words, escaped.Replace(m[4]))
		}
	}
	return words
}

// fromR gives such code with what it deletes, and what it has a shell do, as the calls that the
// check knows.
func fromR(code string) string {
	code = rPlain(code)
	for _, one := range rNames {
		code = one.is.ReplaceAllString(code, one.as)
	}
	bound := bindings(code, true)
	var found strings.Builder
	calls(code, true, rCalls, func(name string, args []string) {
		switch name {
		case "system(":
			if text := rGiven(args, "command")[0]; text != strings.TrimSpace(args[0]) {
				found.WriteString("\nsystem(" + text + ")")
			}
		case "system2(":
			given := rGiven(args, "command", "args")
			if program := rWords(given[0], bound); len(program) == 1 {
				line := strings.Join(append([]string{quoted(program[0])}, rWords(given[1], bound)...), " ")
				found.WriteString("\nsystem(\"" + rText.Replace(line) + "\")")
			}
		default:
			given := rGiven(args, "x", "recursive", "force", "expand")
			if name == "dir_delete(" {
				given = []string{rGiven(args, "path")[0], "TRUE"}
			}
			if given[1] != "TRUE" && given[1] != "T" {
				return // one file, or an empty folder
			}
			for _, path := range rEach(given[0], bound, 0) {
				found.WriteString("\nrmtree(" + path + ")")
			}
		}
	})
	return code + found.String()
}

// rCode is what a call of R is told to run, and whether that is on its input.
func rCode(args []string) (code string, input bool) {
	var texts []string
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "-e" && i+1 < len(args):
			i++
			texts = append(texts, args[i])
		case arg == "-":
			return strings.Join(texts, "\n"), len(texts) == 0
		case !strings.HasPrefix(arg, "-"): // a file, and what is for it
			return strings.Join(texts, "\n"), false
		}
	}
	return strings.Join(texts, "\n"), len(texts) == 0
}
