// hov-git is the stand-in for git as a program of its own: see package git.
package main

import (
	"github.com/StartupBros-com/hov-guard/internal/git"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

func main() { git.Main(os.Args[1:]) }
