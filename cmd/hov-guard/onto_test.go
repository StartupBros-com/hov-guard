package main

import (
	"testing"

	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

func TestDecideLoopOntoOneName(t *testing.T) {
	l := newLab(t)
	for _, name := range []string{"a.csv", "b.csv", "notes.md", "only.log"} {
		if err := os.WriteFile(l.repo+"/"+name, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l.check(t, []decideCase{
		{"a folder that is not there", "{repo}", `for f in *.csv; do mv "$f" archive; done`, ruleOnto, "", "fixed"},
		{"files by name", "{repo}", `for f in a.csv notes.md; do mv -v "$f" ~/archive; done`, ruleOnto, "", "fixed"},
		{"onto a file", "{repo}", `for f in *.csv; do mv "$f" notes.md; done`, ruleOnto, "", "fixed"},
		{"the folder made first", "{repo}", `mkdir -p archive && for f in *.csv; do mv "$f" archive; done`, "", "", ""},
		{"a folder that is there", "{repo}", `for f in *.csv; do mv "$f" src; done`, "", "", ""},
		{"with a slash, which fails", "{repo}", `for f in *.csv; do mv "$f" archive/; done`, "", "", ""},
		{"a name of its own each", "{repo}", `for f in *.csv; do mv "$f" "$f.bak"; done`, "", "", ""},
		{"a name from the variable", "{repo}", `for f in *.csv; do mv "$f" "old-$f"; done`, "", "", ""},
		{"one match", "{repo}", `for f in *.log; do mv "$f" latest; done`, "", "", ""},
		{"no clobber", "{repo}", `for f in *.csv; do mv -n "$f" archive; done`, "", "", ""},
		{"stopped after one", "{repo}", `for f in *.csv; do mv "$f" newest; break; done`, "", "", ""},
		{"only where a test holds", "{repo}", `for f in *.csv; do if [ "$f" = a.csv ]; then mv "$f" newest; fi; done`, "", "", ""},
		{"files nobody can count", "{repo}", `for f in $(ls -t *.csv | head -1); do mv "$f" newest; done`, "", "", ""},
		{"the source is another", "{repo}", `for f in *.csv; do mv draft newest; done`, "", "", ""},
		{"a folder nobody knows", "{repo}", `cd "$D"; for f in *.csv; do mv "$f" archive; done`, "", "", ""},
	})
}
