//go:build windows

package update

import (
	"errors"
	"os"
	"os/exec"
)

// reexec runs exe in this console and exits with its code: Windows can't
// replace a running process.
func reexec(exe string, args, env []string) error {
	cmd := exec.Command(exe, args[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var e *exec.ExitError
		if errors.As(err, &e) {
			os.Exit(e.ExitCode())
		}
		return err
	}
	os.Exit(0)
	return nil
}
