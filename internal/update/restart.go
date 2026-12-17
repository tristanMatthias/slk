package update

import (
	"os"
	"path/filepath"
	"strconv"
)

// ResumeEnv carries the page you were on into the restarted slk.
const ResumeEnv = "SLK_RESUME_PAGE"

// Restart replaces this process with the slk just installed, in the same
// terminal, asking it to open on page.
func Restart(page int) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	env := append(os.Environ(), ResumeEnv+"="+strconv.Itoa(page))
	return reexec(exe, os.Args, env)
}

// ResumePage is the page a restart asked for, or -1, and forgets it so a
// later launch from this shell starts fresh.
func ResumePage() int {
	v, ok := os.LookupEnv(ResumeEnv)
	_ = os.Unsetenv(ResumeEnv)
	n, err := strconv.Atoi(v)
	if !ok || err != nil {
		return -1
	}
	return n
}
