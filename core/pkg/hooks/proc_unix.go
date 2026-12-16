//go:build !windows

package hooks

import (
	"os"
	"os/exec"
	"syscall"
)

// ownGroup starts the script in a process group of its own. Ctrl+C in a
// terminal signals the whole foreground group, and a script in the engine's
// died with it, before the after-all hooks the engine still owed it.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup kills the script and every process it started: the group is the
// script's own, so its id is the script's pid. Killing the pid alone left a
// script's children running — a shell script's interpreter, a wrapper's
// node — after the engine had given up on it.
func killGroup(p *os.Process) {
	_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
	_ = p.Kill()
}
