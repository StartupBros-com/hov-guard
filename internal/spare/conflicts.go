package spare

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// ofGit marks the copies that are just what Git itself writes where a merge, rebase,
// cherry-pick, revert or stash does not go through: both sides, between its markers. That is
// nobody's work. Each is made again from the index and compared, so that a text a person or an
// agent has changed by hand is theirs. Both sides have to be in a commit or a stash as well:
// after `git checkout -m` one of them is only here. A rebase can stop at hundreds of files, so
// Git is asked once for all of them; those that are left when the time is over are told of.
func (c *checkout) ofGit(paths []string, start time.Time) {
	texts := map[string][]byte{}
	paths = slices.DeleteFunc(paths, func(path string) bool {
		text, err := read(c.copyOf(path))
		texts[path] = text
		return err != nil || !bytes.Contains(text, []byte("<<<<<<<")) || !bytes.Contains(text, []byte(">>>>>>>"))
	})
	if len(paths) == 0 {
		return
	}
	out, err := c.git(c.Top, "", "ls-files", "--unmerged", "-z")
	if err != nil {
		return
	}
	stages := map[string]map[string]string{} // the content of each side of each file
	for _, entry := range strings.Split(out, "\x00") {
		about, path, _ := strings.Cut(entry, "\t")
		if part := strings.Fields(about); len(part) == 3 {
			if stages[path] == nil {
				stages[path] = map[string]string{}
			}
			stages[path][part[2]] = part[1]
		}
	}
	// Ours is in HEAD, theirs in one of the others.
	commits := []string{"HEAD", "MERGE_HEAD", "REBASE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD^", "refs/stash"}
	var where strings.Builder
	for _, path := range paths {
		for _, commit := range commits {
			where.WriteString(commit + ":" + path + "\n")
		}
	}
	found, err := c.git(c.Top, where.String(), "cat-file", "--batch-check=%(objectname)")
	at := strings.Split(found, "\n")
	if err != nil || len(at) < len(paths)*len(commits) {
		return
	}
	var ids []string
	var kept []string
	for i, path := range paths {
		in := at[i*len(commits) : (i+1)*len(commits)]
		if side := stages[path]; side["2"] != "" && side["3"] != "" && in[0] == side["2"] && slices.Contains(in[1:], side["3"]) {
			kept = append(kept, path)
			for _, id := range side {
				ids = append(ids, id)
			}
		}
	}
	if len(kept) == 0 {
		return
	}
	out, err = c.git(c.Top, strings.Join(ids, "\n")+"\n", "cat-file", "--batch")
	if err != nil {
		return
	}
	blobs := map[string]string{}
	for _, id := range ids {
		head, rest, _ := strings.Cut(out, "\n")
		part := strings.Fields(head)
		if len(part) != 3 {
			return
		}
		size, err := strconv.Atoi(part[2])
		if err != nil || size >= len(rest) {
			return
		}
		blobs[id], out = rest[:size], rest[size+1:]
	}
	for _, path := range kept {
		if time.Since(start) > working || time.Now().After(c.until) {
			return
		}
		side := stages[path]
		if c.merged(texts[path], blobs[side["2"]], blobs[side["1"]], blobs[side["3"]]) {
			is := c.Files[path]
			is.Merge = true
			c.Files[path] = is
		}
	}
}

// merged reports a text that merge-file makes of these sides. base is empty for a file that
// both sides added.
func (c *checkout) merged(text []byte, ours, base, theirs string) bool {
	var sides []string
	for i, content := range []string{ours, base, theirs} {
		file := filepath.Join(c.dir, "side"+strconv.Itoa(i))
		if os.WriteFile(file, []byte(content), 0o600) != nil {
			return false
		}
		defer os.Remove(file)
		sides = append(sides, os.Native(file))
	}
	want, styles := unlabelled(text), []string{"merge"}
	if bytes.Contains(text, []byte("|||||||")) {
		styles = []string{"diff3", "zdiff3"}
	}
	for _, style := range styles {
		// A merge compares lines another way than merge-file does, which versions of Git since
		// 2.44 can be asked for. Both give the same text for most conflicts.
		for _, lines := range [][]string{nil, {"--diff-algorithm=histogram"}} {
			// It ends with the number of conflicts, so only what it printed counts.
			made, _ := c.git(c.Top, "", slices.Concat([]string{"-c", "merge.conflictStyle=" + style, "merge-file", "-p"}, lines, sides)...)
			if made != "" && bytes.Equal(unlabelled([]byte(made)), want) {
				return true
			}
		}
	}
	return false
}

// unlabelled is a text without the names that Git puts after its markers, which differ with
// the command, and with the line ends that Git keeps.
func unlabelled(text []byte) []byte {
	var out []byte
	for line := range bytes.Lines(plainEnds(text)) {
		for _, mark := range []string{"<<<<<<< ", "||||||| ", ">>>>>>> "} {
			if bytes.HasPrefix(line, []byte(mark)) {
				line = []byte(mark + "\n")
				break
			}
		}
		out = append(out, line...)
	}
	return out
}
