//go:build !js

package host

import "syscall"

// BrokenPipe is sent to a writer whose reader has gone, and NoWait opens a pipe without
// waiting for its other end.
const (
	BrokenPipe = syscall.SIGPIPE
	NoWait     = syscall.O_NONBLOCK
)
