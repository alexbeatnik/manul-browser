//go:build windows

package hooks

import (
	"os/exec"
	"syscall"
)

// ownGroup starts the script in a process group of its own, which Ctrl+C in
// the console does not reach: the engine runs the after-all hooks the script
// still owes and then closes it.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
