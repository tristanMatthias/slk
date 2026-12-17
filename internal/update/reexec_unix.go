//go:build !windows

package update

import "syscall"

// reexec swaps this process for exe in place: same PID, same terminal.
func reexec(exe string, args, env []string) error { return syscall.Exec(exe, args, env) }
