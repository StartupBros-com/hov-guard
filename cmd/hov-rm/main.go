// hov-rm is the stand-in for rm as a program of its own: see package rm.
package main

import (
	"github.com/StartupBros-com/hov-guard/internal/host/filepath"
	"github.com/StartupBros-com/hov-guard/internal/host/os"
	"github.com/StartupBros-com/hov-guard/internal/rm"
)

func main() { rm.Main(filepath.Base(os.Args[0]), os.Args[1:]) }
