//go:build !windows

package initialization

import "syscall"

var stdinFD = syscall.Stdin
