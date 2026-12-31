package host

import "syscall"

// A browser has neither.
const (
	BrokenPipe = syscall.SIGTERM
	NoWait     = 0
)
