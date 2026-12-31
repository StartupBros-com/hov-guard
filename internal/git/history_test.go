//go:build unix

package git

import (
	"regexp"
	"strings"
	"testing"

	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// A stand-in for git-filter-repo with its effect: history without secret.txt, no remote, no
// reflog, and every object nothing leads to pruned.
const filterRepo = `#!/bin/sh
set -e
case "$*" in *--analyze*) exit 0 ;; *nothing*) exit 0 ;; esac
tree=$(export GIT_INDEX_FILE="$PWD/.git/fake-index" && git read-tree HEAD && git rm -q --cached --ignore-unmatch secret.txt >/dev/null && git write-tree)
rm .git/fake-index
new=$(echo rewritten | git commit-tree "$tree")
git for-each-ref --format='%(refname)' | while read -r ref; do git update-ref -d "$ref"; done
git update-ref refs/heads/main "$new"
git remote remove origin
git reflog expire --expire=now --all
git reset -q --hard
git gc -q --prune=now
`

var putBack = regexp.MustCompile(`To get it back: sh '([^']+)'`)

func TestARewrittenHistoryComesBack(t *testing.T) {
	b := setUp(t, "-X github.com/StartupBros-com/hov-guard/internal/git.everywhere=yes")
	if err := os.WriteFile(b.root+"/bin/git-filter-repo", []byte(filterRepo), 0o755); err != nil {
		t.Fatal(err)
	}
	b.sh(b.repo, `echo s >secret.txt && git add secret.txt && git commit -qm two && git branch side &&
		git remote add origin https://example.invalid/app.git &&
		echo lost >lost.txt && git add lost.txt && git commit -qm three && git reset -q --hard HEAD~1 &&
		echo st >tracked.txt && git stash -q &&
		echo staged >new.txt && git add new.txt && echo edited >tracked.txt`)
	state := `git for-each-ref; git reflog; git stash list; git remote -v; git status --porcelain; cat tracked.txt new.txt secret.txt; git rev-parse HEAD`
	before, _ := b.sh(b.repo, state)
	lost, _ := b.sh(b.repo, "git log -g --format=%H --grep-reflog=three | head -1")

	for _, call := range []string{"git filter-repo --analyze", "git filter-repo --force --nothing"} {
		if _, said := b.sh(b.repo, call); said != "" {
			t.Errorf("%s: %q", call, said)
		}
	}
	_, said := b.sh(b.repo, "git filter-repo --force")
	found := putBack.FindStringSubmatch(said)
	if found == nil || !strings.Contains(said, "meant to remove") {
		t.Fatalf("no way back in %q", said)
	}
	if after, _ := b.sh(b.repo, "git stash list; git remote; ls; git cat-file -e "+strings.TrimSpace(lost)+" 2>/dev/null || echo gone"); !strings.HasSuffix(after, "gone\n") || strings.Contains(after, "secret.txt") {
		t.Fatalf("the stand-in for filter-repo left %q", after)
	}
	b.sh(b.root, "sh '"+found[1]+"'")
	if now, _ := b.sh(b.repo, state); now != before {
		t.Errorf("after the way back:\n%s\nbefore:\n%s", now, before)
	}
	b.sh(b.repo, "git fsck --no-progress && git cat-file -e "+strings.TrimSpace(lost))
	if _, err := os.Stat(filepath.Dir(found[1]) + "/history/HEAD"); err != nil {
		t.Error(err)
	}
}
