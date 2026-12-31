package spare

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
)

// In a browser there is nothing to keep copies of.

const plainly, atOnce = 0, 0

func shared() string                                { return "/var/tmp" }
func account() string                               { return "" }
func create(string) error                           { return errors.ErrUnsupported }
func own(string, fs.FileInfo) bool                  { return false }
func hold(*os.File) bool                            { return false }
func record(fs.FileInfo) (changed int64, id uint64) { return 0, 0 }
func disk(fs.FileInfo) uint64                       { return 0 }
func left(string) (int64, error)                    { return 0, errors.ErrUnsupported }
func apart(*exec.Cmd)                               {}
func yield()                                        {}
