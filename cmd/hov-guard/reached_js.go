package main

import (
	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

// A browser has no shell to ask. Its files were written down in a session whose shells do
// find the rm there first.
func reached(folder string) bool {
	_, err := os.Lstat(filepath.Join(folder, links, "rm"))
	return err == nil
}
