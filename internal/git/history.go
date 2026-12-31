package git

// `git filter-repo` writes every commit anew, then empties the reflog and prunes what nothing
// leads to any more. So the old history goes into the hold first: the objects as second names
// for the same files, which takes no time and no room, and the branches, the reflog and the
// settings as copies.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// What says where a repository's history stands. filter-repo is its own note of an earlier run.
var recorded = []string{"refs", "reftable", "packed-refs", "logs", "HEAD", "config", "filter-repo"}

// rewrites reports a call that writes the history anew.
func (c call) rewrites() bool {
	if c.command != "filter-repo" {
		return false
	}
	o := options(c.rest, "")
	return !o.dry && !o.has("--analyze") && !o.has("--help") && !o.short['h'] && !o.has("--version")
}

// history puts the repository as it is into the hold.
func (h *hold) history() error {
	to := filepath.Join(h.dir, "history")
	for _, name := range append([]string{"objects"}, recorded...) {
		err := filepath.WalkDir(filepath.Join(h.common, name), func(full string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			} else if err != nil {
				return err
			}
			path, err := filepath.Rel(h.common, full)
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return os.MkdirAll(filepath.Join(to, path), 0o700)
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			// git writes an object once and never into it again.
			if name == "objects" && os.Link(full, filepath.Join(to, path)) == nil {
				return nil
			}
			return copyFile(full, filepath.Join(to, path), info.Mode().Perm())
		})
		if err != nil {
			return fmt.Errorf("the history could not be kept: %w", err)
		}
	}
	var err error
	h.refs, err = h.stands()
	return err
}

// stands is where HEAD, every branch, tag and other ref, and each stash is. The way back asks
// the same (back).
func (h *hold) stands() (string, error) {
	out, err := h.aside.git("", "for-each-ref", "--format=%(objectname) %(refname)")
	at, _ := h.aside.git("", "rev-parse", "-q", "--verify", "HEAD")
	stashes, _ := h.aside.git("", "rev-list", "-g", "refs/stash", "--")
	all := at + " HEAD\n" + out + "\n"
	for _, hash := range strings.Fields(stashes) {
		all += hash + " refs/stashed/" + hash + "\n"
	}
	return all, err
}

// untouched reports that the call changed nothing of what is kept: not where the refs are, no
// reflog and no setting, and that every object is where it was.
func (h *hold) untouched(now string) bool {
	kept := filepath.Join(h.dir, "history")
	return now == h.refs && filepath.WalkDir(kept, func(full string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		path, err := filepath.Rel(kept, full)
		if err != nil {
			return err
		}
		switch first, _, _ := strings.Cut(path, "/"); first {
		case "filter-repo":
			return nil
		case "objects":
			_, err = os.Lstat(filepath.Join(h.common, path))
			return err
		}
		was, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		is, err := os.ReadFile(filepath.Join(h.common, path))
		if err == nil && !bytes.Equal(was, is) {
			err = errors.New("changed")
		}
		return err
	}) == nil
}

// objects is the first part of the way back: what the rewrite pruned is there again.
func (h *hold) objects(s *strings.Builder) {
	fmt.Fprintf(s, `common=%s was=%s rewritten="$kept/rewritten-$$"
cd "$kept/history/objects"
find . -type f ! -path './info/*' ! -name 'multi-pack-index*' -exec sh -ec '
  for file; do
    [ -e "$0/objects/$file" ] || { mkdir -p "$0/objects/${file%%/*}" && cp -p "$file" "$0/objects/$file"; }
  done' "$common" {} +
`, quoted(h.common), quoted(h.head))
}

// back is the part of the way back that puts the history where it was.
func (h *hold) back(s *strings.Builder, git string) {
	fmt.Fprintf(s, `# The history as it was. It stops here when a file that was changed since would be lost.
cd "$top"
stands() {
  %[1]s symbolic-ref -q HEAD >/dev/null || echo "$(%[1]s rev-parse -q --verify HEAD) HEAD"
  %[1]s for-each-ref --format='%%(objectname) %%(refname)'
  %[1]s rev-list -g refs/stash -- 2>/dev/null | sed 's|.*|& refs/stashed/&|'
}
since=$(stands | while read -r line; do grep -qxF -e "$line" "$kept/left" || echo "$line"; done)
`, git)
	if h.head != "" {
		fmt.Fprintf(s, `now=$(%[1]s rev-parse -q --verify 'HEAD^{tree}' || %[1]s hash-object -t tree /dev/null)
%[1]s update-index -q --refresh || true
%[1]s read-tree -n -m "$now" "$was"
%[1]s diff-tree -r -z --name-only --diff-filter=A "$now" "$was" >"$kept/coming"
if [ -s "$kept/coming" ]; then # but not what is staged as it was
  xargs -0 %[1]s --literal-pathspecs diff-index --cached -z --name-only --diff-filter=D "$was" -- <"$kept/coming" |
    xargs -0 sh -ec "$aside"'
      for file; do
        if [ ! -e "$top/$file/.git" ]; then room "$file"; fi
      done' sh
fi
%[1]s read-tree -m -u "$now" "$was"
`, git)
	}
	names := recorded
	if h.linked { // that HEAD is the main worktree's, which may be elsewhere by now
		names = slices.DeleteFunc(slices.Clone(recorded), func(name string) bool { return name == "HEAD" })
	}
	fmt.Fprintf(s, `mkdir -p "$rewritten"
for name in %s; do
  if [ -e "$common/$name" ]; then mv "$common/$name" "$rewritten/$name"; fi
  if [ -e "$kept/history/$name" ]; then cp -Rp "$kept/history/$name" "$common/$name"; fi
done
`, strings.Join(names, " "))
	if h.head != "" && h.branch == "" {
		fmt.Fprintf(s, "%s update-ref --no-deref HEAD \"$was\"\n", git)
	} else if h.linked {
		fmt.Fprintf(s, `branch=%[2]s
if [ "$(%[1]s symbolic-ref -q HEAD)" = "$branch" ]; then :
elif %[1]s worktree list --porcelain | grep -qxF "branch $branch"; then %[1]s update-ref --no-deref HEAD "$was" # it is in use elsewhere by now
else %[1]s symbolic-ref HEAD "$branch"; fi
`, git, quoted("refs/heads/"+h.branch))
	}
	fmt.Fprintf(s, `if [ -n "$since" ]; then
  echo "$since" | while read -r hash ref; do
    case $ref in refs/hov-guard/*) ;; *) ref=refs/hov-guard/since-$$/${ref#refs/} ;; esac
    %[1]s update-ref "$ref" "$hash"
  done
  echo "What was committed or stashed since the rewrite is kept under refs/hov-guard; git log --all shows it."
fi
stands | grep -v ' refs/hov-guard/' >"$kept/left" || true # for the next time
`, git)
}
