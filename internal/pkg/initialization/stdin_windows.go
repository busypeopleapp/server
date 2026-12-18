//go:build windows

package initialization

import "syscall"

var stdinFD = int(syscall.Stdin)
