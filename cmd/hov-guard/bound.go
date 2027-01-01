package main

import (
	"regexp"
	"slices"
	"strings"
)

// Code often puts the folder in a variable first, or calls the delete by a name of its own.
// Both are followed where the code says in plain words what they stand for.

var (
	// A name that is given something: d = ..., const d = ..., d: str = ..., d += ...
	given = regexp.MustCompile(`\b([A-Za-z_]\w*)[ \t]*(?::[ \t]*[\w.\[\] |]*?)?[ \t]*([-+*/%&|^:?]{0,2})=`)
	// The other ways to give a name something, after which it is not followed.
	rebound = []*regexp.Regexp{
		regexp.MustCompile(`\bfor\b[ \t]*\(?[ \t]*(?:const |let |var )?([\w, \t()\[\]{}]+?)[ \t]+(?:in|of)\b`),
		regexp.MustCompile(`\bas[ \t]+([A-Za-z_]\w*)`),
		regexp.MustCompile(`\b(?:def|function)\b[^\n(]*\(([^)]*)\)`),
		regexp.MustCompile(`\blambda\b([^:\n]*):`),
		regexp.MustCompile(`\(([^()\n]*)\)[ \t]*=>`),
		regexp.MustCompile(`\b([A-Za-z_]\w*)[ \t]*=>`),
		regexp.MustCompile(`(?m)(?:^|;)[ \t]*([A-Za-z_*][\w \t*]*(?:,[ \t]*[\w \t*]*)+)=[^=]`),
		regexp.MustCompile(`(?:\b(?:const|let|var)[ \t]*|(?m:^|;)[ \t]*)[\[{(]([^\]})\n]*)[\]})][ \t]*=[^=>]`),
	}
	// A method takes its parameters without a word in front: { clean(d) { ... } }
	method     = regexp.MustCompile(`\b(\w+)[ \t]*\(([^()\n]*)\)[ \t]*\{`)
	identifier = regexp.MustCompile(`[A-Za-z_]\w*`)

	pythonImport = regexp.MustCompile(`\bfrom[ \t]+(?:shutil|distutils\.dir_util)[ \t]+import[ \t]*(\([^)]*\)|[^\n;]+)`)
	importedAs   = regexp.MustCompile(`\b(rmtree|remove_tree)\s+as\s+([A-Za-z_]\w*)`)
	pythonAssign = regexp.MustCompile(`\b([A-Za-z_]\w*)[ \t]*=[ \t]*[A-Za-z_]\w*\.(rmtree|remove_tree)\b(?:[ \t]*(?:$|[\n;#]))`)

	fsModule   = `(?:require\(\s*["'](?:node:)?fs(?:/promises)?["']\s*\)|\bfsp?\b)(?:\.promises)?`
	nodeTaken  = regexp.MustCompile(`\{([^{}]*)\}\s*(?:=\s*(?:await\s+)?` + fsModule + `|from\s*["'](?:node:)?fs(?:/promises)?["'])`)
	takenAs    = regexp.MustCompile(`\b(rm|rmSync|rmdir|rmdirSync)(?:\s*:\s*|\s+as\s+)([A-Za-z_]\w*)`)
	nodeAssign = regexp.MustCompile(`\b([A-Za-z_]\w*)[ \t]*=[ \t]*` + fsModule + `\.(rm|rmSync|rmdir|rmdirSync)\b(?:[ \t]*(?:$|[\n;]|//))`)
)

// found gives each match of what that starts neither in a string nor in a comment, with its groups.
func found(code string, python bool, what *regexp.Regexp) (all [][]int) {
	matches := what.FindAllStringSubmatchIndex(code, -1)
	for i := 0; i < len(code) && len(matches) > 0; {
		if end := skipped(code, i, python); end > i {
			i = end
			continue
		}
		for len(matches) > 0 && matches[0][0] < i {
			matches = matches[1:]
		}
		if len(matches) > 0 && matches[0][0] == i {
			all = append(all, matches[0])
		}
		i++
	}
	return all
}

// renamed writes the calls of a delete function under another name back to its own.
func renamed(code, language string) string {
	python := strings.HasPrefix(language, "python")
	names, assigned := map[string]string{}, []string(nil)
	imports, taken, assigns := pythonImport, importedAs, pythonAssign
	if !python {
		if language == "ruby" || language == "perl" || language == "php" || rProgram.MatchString(language) {
			return code
		}
		imports, taken, assigns = nodeTaken, takenAs, nodeAssign
	}
	for _, m := range found(code, python, imports) {
		for _, one := range taken.FindAllStringSubmatch(code[m[2]:m[3]], -1) {
			names[one[2]] = one[1]
		}
	}
	for _, m := range found(code, python, assigns) {
		names[code[m[2]:m[3]]] = code[m[4]:m[5]]
		assigned = append(assigned, code[m[2]:m[3]])
	}
	for name, own := range names {
		// One that is defined or given something again is a function of the code's own.
		again := regexp.MustCompile(`\b(?:def|function|class)[ \t]+` + name + `\b|\b` + name + `[ \t]*=[^=>]`)
		if n := len(found(code, python, again)); name == own || n > 1 || n == 1 && !slices.Contains(assigned, name) {
			continue
		}
		calls := found(code, python, regexp.MustCompile(`\b`+name+`\(`))
		for _, m := range slices.Backward(calls) {
			if m[0] == 0 || code[m[0]-1] != '.' {
				code = code[:m[0]] + own + "(" + code[m[1]:]
			}
		}
	}
	return code
}

// bindings gives what each variable of the code stands for, for the names that are given
// something once. One that is given something twice, or in another way, is not followed.
func bindings(code string, python bool) map[string]string {
	times, values := map[string]int{}, map[string]string{}
	for _, m := range found(code, python, given) {
		name, end := code[m[2]:m[3]], m[1]
		if end < len(code) && (code[end] == '=' || code[end] == '>') {
			continue // ==, =>
		}
		value := statement(code[end:], python)
		if value == name || m[0] > 0 && code[m[0]-1] == '.' {
			continue // path=path, or an attribute
		}
		times[name]++
		if m[4] == m[5] {
			values[name] = value
		}
	}
	for _, what := range rebound {
		for _, m := range found(code, python, what) {
			for _, name := range identifier.FindAllString(code[m[2]:m[3]], -1) {
				times[name] += 2
			}
		}
	}
	for _, m := range found(code, python, method) {
		if word := code[m[2]:m[3]]; !python && word != "if" && word != "while" && word != "switch" {
			for _, name := range identifier.FindAllString(code[m[4]:m[5]], -1) {
				times[name] += 2
			}
		}
	}
	for name := range values {
		if times[name] != 1 {
			delete(values, name)
		}
	}
	return values
}

// statement gives the value at the start of code, up to where its statement ends.
func statement(code string, python bool) string {
	code = code[:min(len(code), 512)]
	depth := 0
	for i := 0; i < len(code); {
		if end := skipped(code, i, python); end > i {
			switch rest := code[i:]; {
			case code[i] == '#' || strings.HasPrefix(rest, "//"):
				_, rest, more := strings.Cut(rest, "\n")
				if code = code[:i]; more {
					code += "\n" + rest
				}
			case strings.HasPrefix(rest, "/*"):
				code = code[:i] + code[end:]
			default:
				i = end
			}
			continue
		}
		switch code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return strings.TrimSpace(code[:i])
			}
			depth--
		case '\n':
			// JavaScript goes on where a line ends in an operator, or the next starts with one.
			next, before := uncommented(code[i:]), strings.TrimSpace(code[:i])
			goes := !python && (before == "" || strings.HasSuffix(before, "+") || next != "" && strings.ContainsRune("+-*/%.?:&|^<>=,([", rune(next[0])))
			if depth == 0 && !goes {
				return before
			}
		case ';', ',':
			if depth == 0 {
				return strings.TrimSpace(code[:i])
			}
		}
		i++
	}
	return strings.TrimSpace(code)
}

// uncommented is JavaScript from its next word on.
func uncommented(code string) string {
	for {
		code = strings.TrimLeft(code, " \t\r\n")
		ok := false
		if strings.HasPrefix(code, "//") {
			_, code, ok = strings.Cut(code, "\n")
		} else if strings.HasPrefix(code, "/*") {
			_, code, ok = strings.Cut(code, "*/")
		}
		if !ok {
			return code
		}
	}
}
