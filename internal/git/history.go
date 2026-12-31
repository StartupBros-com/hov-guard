package git

// `git filter-repo` writes every commit anew, then empties the reflog and prunes what nothing
// leads to any more. So the old history goes into the hold first: the objects as second names
// for the same files, which takes no time and no room, and the branches, the reflog and the
// settings as copies.

import (
	"errors"
	"fmt"
	"io/fs"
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

// stands is where every branch, tag and other ref is.
func (h *hold) stands() (string, error) {
	out, err := h.aside.git("", "for-each-ref", "--format=%(objectname) %(refname)")
	at, _ := h.aside.git("", "rev-parse", "-q", "--verify", "HEAD")
	return at + "\n" + out, err
}

// back is the part of the way back that puts the history where it was.
func (h *hold) back(s *strings.Builder, git string) {
	fmt.Fprintf(s, `# The history as it was. It stops here when a file that was changed since would be lost.
common=%s was=%s instead="$kept/rewritten-$$"
cd "$kept/history/objects"
find . -type f ! -path './info/*' ! -name 'multi-pack-index*' -exec sh -ec '
  for file; do
    [ -e "$0/objects/$file" ] || { mkdir -p "$0/objects/${file%%/*}" && cp -p "$file" "$0/objects/$file"; }
  done' "$common" {} +
cd "$top"
`, quoted(h.common), quoted(h.head))
	if h.head != "" {
		fmt.Fprintf(s, `now=$(%[1]s rev-parse -q --verify 'HEAD^{tree}' || %[1]s hash-object -t tree /dev/null)
%[1]s update-index -q --refresh || true
%[1]s read-tree -m -u "$now" "$was"
`, git)
	}
	fmt.Fprintf(s, `mkdir -p "$instead"
for name in %s; do
  if [ -e "$common/$name" ]; then mv "$common/$name" "$instead/$name"; fi
  if [ -e "$kept/history/$name" ]; then cp -Rp "$kept/history/$name" "$common/$name"; fi
done
instead="$kept/replaced-$$"
`, strings.Join(recorded, " "))
	if h.head != "" && h.branch == "" {
		fmt.Fprintf(s, "%s update-ref --no-deref HEAD \"$was\"\n", git)
	}
}
