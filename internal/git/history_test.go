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
case "$*" in
*--analyze* | *nothing*) exit 0 ;;
*matched-none*) git reflog expire --expire=now --all && exec git gc -q --prune=now ;;
esac
tree=$(export GIT_INDEX_FILE="$PWD/.git/fake-index" && git read-tree HEAD && git rm -q --cached --ignore-unmatch secret.txt >/dev/null && git write-tree)
rm .git/fake-index
new=$(echo rewritten | git commit-tree "$tree")
git for-each-ref --format='%(refname)' | while read -r ref; do git update-ref -d "$ref"; done
git update-ref refs/heads/main "$new"
for name in $(git remote); do git remote remove "$name"; done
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

// What was made after the rewrite outlives the way back, and so does what only the reflog led to
// when the rewrite itself found nothing to change.
func TestTheWayBackTakesNothing(t *testing.T) {
	b := setUp(t, "-X github.com/StartupBros-com/hov-guard/internal/git.everywhere=yes")
	if err := os.WriteFile(b.root+"/bin/git-filter-repo", []byte(filterRepo), 0o755); err != nil {
		t.Fatal(err)
	}
	b.sh(b.repo, `mkdir conf && echo old >conf/key && echo s >secret.txt && git add conf secret.txt && git commit -qm two &&
		echo lost >lost.txt && git add lost.txt && git commit -qm three && git reset -q --hard HEAD~1`)
	lost, _ := b.sh(b.repo, "git log -g --format=%H --grep-reflog=three | head -1")
	lost = strings.TrimSpace(lost)

	_, said := b.sh(b.repo, "git filter-repo --force --matched-none")
	found := putBack.FindStringSubmatch(said)
	if found == nil || strings.Contains(said, "rewrote") {
		t.Fatalf("no way back in %q", said)
	}
	if gone, _ := b.sh(b.repo, "git cat-file -e "+lost+" 2>/dev/null || echo gone"); gone != "gone\n" {
		t.Fatal("the stand-in for filter-repo left the commit")
	}
	if _, said := b.sh(b.repo, "sh '"+found[1]+"' && git log -g --format=%H | grep "+lost); strings.Contains(said, "fatal") {
		t.Error(said)
	}

	_, said = b.sh(b.repo, "git filter-repo --force")
	if found = putBack.FindStringSubmatch(said); found == nil {
		t.Fatalf("no way back in %q", said)
	}
	b.sh(b.repo, `echo secret.txt >>.git/info/exclude && echo mine >secret.txt && git rm -qr conf && echo now-a-file >conf &&
		git add conf && git commit -qm later && git tag -a -m x v9 && git branch later-branch &&
		echo 1 >tracked.txt && git stash -q && echo 2 >tracked.txt && git stash -q`)
	made, _ := b.sh(b.repo, "git rev-parse HEAD v9 stash@{0} stash@{1}")
	out, _ := b.sh(b.repo, "sh '"+found[1]+"'")
	aside := regexp.MustCompile(`in its place is in (\S+)`).FindStringSubmatch(out)
	if !strings.Contains(out, "refs/hov-guard") || aside == nil {
		t.Fatalf("the way back said %q", out)
	}
	b.sh(b.repo, "sh '"+found[1]+"'") // a second time takes nothing either
	refs, _ := b.sh(b.repo, "git for-each-ref --format='%(objectname)' refs/hov-guard")
	for _, hash := range strings.Fields(made) {
		if !strings.Contains(refs, hash) {
			t.Errorf("%s is under no ref:\n%s", hash, refs)
		}
	}
	if now, _ := b.sh(b.repo, "cat secret.txt conf/key "+aside[1]+"/secret.txt; git status --porcelain; git log --format=%s"); !strings.HasPrefix(now, "s\nold\nmine\ntwo\n") {
		t.Errorf("after the way back: %q", now)
	}

	// Something staged since stops it, with everything where it was.
	_, said = b.sh(b.repo, "git filter-repo --force")
	if found = putBack.FindStringSubmatch(said); found == nil {
		t.Fatalf("no way back in %q", said)
	}
	b.sh(b.repo, "echo staged >secret.txt && git add -f secret.txt")
	before, _ := b.sh(b.repo, "git for-each-ref; cat secret.txt")
	b.sh(b.repo, "! sh '"+found[1]+"' 2>/dev/null")
	if after, _ := b.sh(b.repo, "git for-each-ref; cat secret.txt"); after != before {
		t.Errorf("a way back that stopped left\n%s\nfrom\n%s", after, before)
	}
}

// What stands where a file three folders down goes is moved aside, and nothing else is.
func TestTheWayBackMakesRoom(t *testing.T) {
	for _, c := range []struct{ name, since, look, want string }{
		{"a link to elsewhere", "mv one ../there && mkdir -p ../there/two && echo theirs >../there/two/f && ln -s ../there one",
			"cat one/two/f; cat ../there/two/f", "mine\ntheirs\n"},
		{"a file for a folder", "rm -r one && echo new >one", "cat one/two/f; cat \"$aside/one\"", "mine\nnew\n"},
		{"a file by the folder's name", "echo new >one/two/two", "cat one/two/f one/two/two", "mine\nnew\n"},
		{"a folder for the file", "rm one/two/f && mkdir one/two/f && echo new >one/two/f/g", "cat one/two/f; cat \"$aside/one/two/f/g\"", "mine\nnew\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := alone(t)
			b.sh(b.repo, "mkdir -p one/two && echo old >one/two/f && git add one && git commit -qm deep && echo mine >one/two/f")
			_, said := b.sh(b.repo, "git reset -q --hard")
			found := putBack.FindStringSubmatch(said)
			if found == nil {
				t.Fatalf("no way back in %q", said)
			}
			b.sh(b.repo, c.since)
			out, _ := b.sh(b.repo, "sh '"+found[1]+"'")
			aside := regexp.MustCompile(`in its place is in (\S+)`).FindStringSubmatch(out)
			if aside == nil {
				aside = []string{"", "none"}
			}
			if got, _ := b.sh(b.repo, "aside="+aside[1]+"; "+c.look); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// The way back from a worktree leaves the others where they are.
func TestAHistoryPutBackFromAWorktree(t *testing.T) {
	b := setUp(t, "-X github.com/StartupBros-com/hov-guard/internal/git.everywhere=yes")
	// It rewrites the branch of the worktree it is called in alone.
	rewrite := "#!/bin/sh\nset -e\ngit rm -q --cached secret.txt && rm secret.txt && git commit -q --amend -m rewritten && git reflog expire --expire=now --all && git gc -q --prune=now\n"
	if err := os.WriteFile(b.root+"/bin/git-filter-repo", []byte(rewrite), 0o755); err != nil {
		t.Fatal(err)
	}
	b.sh(b.repo, "git branch other && git worktree add -q ../side -b side && cd ../side && echo s >secret.txt && echo k >keep.cfg && git add . && git commit -qm two")
	side := filepath.Join(filepath.Dir(b.repo), "side")
	was, _ := b.sh(side, "git rev-parse HEAD")
	_, said := b.sh(side, "git filter-repo --force")
	found := putBack.FindStringSubmatch(said)
	if found == nil {
		t.Fatalf("no way back in %q", said)
	}
	b.sh(b.repo, "git checkout -q --detach && echo later >later.txt && git add later.txt && git commit -qm later")
	b.sh(side, "git checkout -q --detach && git rm -q --cached keep.cfg && echo mine >keep.cfg")
	const main = "git rev-parse HEAD; git symbolic-ref -q HEAD; git status --porcelain"
	before, _ := b.sh(b.repo, main+"; true")
	out, _ := b.sh(side, "sh '"+found[1]+"'")
	if after, _ := b.sh(b.repo, main+"; true"); after != before {
		t.Errorf("the main worktree went from\n%s\nto\n%s", before, after)
	}
	if now, _ := b.sh(side, "git rev-parse HEAD; git symbolic-ref HEAD; cat secret.txt keep.cfg"); now != was+"refs/heads/side\ns\nmine\n" {
		t.Errorf("the worktree is at %q, not at %s: %s", now, was, out)
	}
	// Once more changes nothing, and says nothing of work that was not done.
	if again, _ := b.sh(side, "sh '"+found[1]+"'"); strings.Contains(again, "since") {
		t.Errorf("the second time: %q", again)
	}
	// Nor when the worktree is gone, or its branch is in use in another.
	b.sh(b.repo, "git worktree remove --force ../side && git checkout -q side")
	out, _ = b.sh(b.repo, "sh '"+found[1]+"'")
	if now, _ := b.sh(b.repo, "git symbolic-ref HEAD; git -C ../side rev-parse HEAD; ! git -C ../side symbolic-ref -q HEAD; cat ../side/secret.txt"); now != "refs/heads/side\n"+was+"s\n" {
		t.Errorf("the worktree that was gone is at %q, not at %s: %s", now, was, out)
	}
}
