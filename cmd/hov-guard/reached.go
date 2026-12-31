//go:build !js

package main

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/StartupBros-com/hov-guard/internal/host"
	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// reached says whether the session's shells find the rm in its folder first.
func reached(folder string) bool {
	standIn := filepath.Join(folder, links, "rm")
	if real, err := filepath.EvalSymlinks(standIn + exe); err != nil || !isThisProgram(real) && !otherVersion(real) {
		return false
	}
	note, err := os.ReadFile(filepath.Join(folder, envNote))
	if err != nil {
		return false
	}
	// Claude Code keeps a file for each hook that sets variables, and every shell of the
	// session loads them all. Another one may put a folder ahead of this one, so ours is
	// loaded first here, whatever the real order is.
	ours := string(note)
	args := []string{"--noprofile", "--norc", "-c", `for f; do . "$f"; done >/dev/null 2>&1; type -P rm`, "bash", ours}
	others, _ := filepath.Glob(filepath.Join(filepath.Dir(ours), "*.sh"))
	for _, other := range others {
		if other != ours {
			args = append(args, other)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	found, err := exec.CommandContext(ctx, host.Shell(), os.Handed(args)...).Output()
	return err == nil && strings.TrimSpace(string(found)) == standIn
}
