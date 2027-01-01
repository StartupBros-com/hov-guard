package main

import (
	"regexp"
	"strings"
)

// Code for R, typed after Rscript -e or handed to it on its input, or run by Posit Assistant in the
// session of R that it has open. It is written so that the check for the other languages reads it.

var (
	rProgram = regexp.MustCompile(`^(?:Rscript|R)$`)

	rGives    = regexp.MustCompile(`<?<-`)
	rDeletes  = regexp.MustCompile(`\b(?:unlink|dir_delete)\(`)
	rWhole    = regexp.MustCompile(`^(?:recursive\s*=\s*)?T(?:RUE)?$`)
	rNamed    = regexp.MustCompile(`^(?:x|path)\s*=\s*`)
	rList     = regexp.MustCompile(`^c\(((?s:.*))\)$`)
	rProgWord = regexp.MustCompile(`\bsystem2\(\s*(?:command\s*=\s*)?(["'][^"'\n]+["'])\s*,\s*(?:args\s*=\s*)?c\(([^()]*)\)`)
	rProgText = regexp.MustCompile(`\bsystem2\(\s*(?:command\s*=\s*)?["']([^"'\n]+)["']\s*,\s*(?:args\s*=\s*)?["']([^"'\n]*)["']`)
	rNames    = []struct {
		is *regexp.Regexp
		as string
	}{
		{rGives, "="},
		{regexp.MustCompile(`\bSys\.getenv\(\s*(["'])HOME["']\s*\)`), `getenv("HOME")`},
		{regexp.MustCompile(`\b(?:path\.expand|normalizePath)\(`), "expanduser("},
		{regexp.MustCompile(`\bfile\.path\(`), "path.join("},
		{rProgWord, "system($1, [$2]"},
		{rProgText, `system("$1 $2"`},
	}
)

// fromR gives such code with what it deletes as the calls that deletes knows.
func fromR(code string) string {
	for _, one := range rNames {
		code = one.is.ReplaceAllString(code, one.as)
	}
	var found strings.Builder
	calls(code, true, rDeletes, func(name string, args []string) {
		whole := name == "dir_delete("
		for _, arg := range args[1:] {
			whole = whole || rWhole.MatchString(strings.TrimSpace(arg))
		}
		if !whole {
			return // one file, or an empty folder
		}
		paths := []string{rNamed.ReplaceAllString(strings.TrimSpace(args[0]), "")}
		if m := rList.FindStringSubmatch(paths[0]); m != nil {
			paths = arguments(m[1]+")", true)
		}
		for _, path := range paths {
			found.WriteString("\nrmtree(" + strings.TrimSpace(path) + ")")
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
