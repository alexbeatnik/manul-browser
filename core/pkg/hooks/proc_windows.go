//go:build windows

package hooks

import (
	"os"
	"os/exec"
	"syscall"
)

// ownGroup starts the script in a process group of its own, which Ctrl+C in
// the console does not reach: the engine runs the after-all hooks the script
// still owes and then closes it.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// killGroup kills the script. A new process group on Windows is only what
// Ctrl+C reaches; it gives no way to kill what the script started.
func killGroup(p *os.Process) {
	_ = p.Kill()
}
