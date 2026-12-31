package standin

import "os"

// In a browser there are no programs to stand in for: the build for one only answers what
// hov-guard says of a command.

func Next(string, string, []string) { os.Exit(126) }

func Run(string, string, []string) (end func()) { return func() { os.Exit(126) } }

func Named(path string) string { return path }

func mayRun(string) bool { return false }
