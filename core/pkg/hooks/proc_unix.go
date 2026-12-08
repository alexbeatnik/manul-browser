//go:build !windows

package hooks

import (
	"os/exec"
	"syscall"
)

// ownGroup starts the script in a process group of its own. Ctrl+C in a
// terminal signals the whole foreground group, and a script in the engine's
// died with it, before the after-all hooks the engine still owed it.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
