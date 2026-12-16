//go:build !windows

package hooks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Ctrl+C in a terminal signals the foreground process group. The script was
// in the engine's, so it died with the keypress, and the after-all hooks the
// engine ran next found it gone.
func TestTheScriptIsNotInTheEnginesProcessGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	host, err := startScript(t, ctx, "normal")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer host.Close()
	pgid, err := syscall.Getpgid(host.cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if pgid == syscall.Getpgrp() {
		t.Fatal("the hook script shares the engine's process group, so Ctrl+C kills it")
	}
}

// A script given up on is killed with what it started. The script has a
// process group of its own, and only its pid was killed: a child it had
// started — a shell script's interpreter, a wrapper's node — ran on.
func TestAScriptGivenUpOnIsKilledWithItsChildren(t *testing.T) {
	old := handshakeTimeout
	handshakeTimeout = 500 * time.Millisecond
	defer func() { handshakeTimeout = old }()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv(childPidEnv, pidFile)

	if _, err := startScript(t, context.Background(), "spawn"); err == nil || !strings.Contains(err.Error(), "did not announce ready") {
		t.Fatalf("got %v", err)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the script did not start its child: %v", err)
	}
	pid, err := strconv.Atoi(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
	}
	t.Errorf("the script's child %d is still running", pid)
}

// A script whose handshake failed is waited for. It was killed and left
// unreaped, a zombie for as long as the engine ran.
func TestAFailedHandshakeLeavesNoZombie(t *testing.T) {
	if _, err := startScript(t, context.Background(), "silent"); err == nil {
		t.Fatal("a script that never announced ready started")
	}
	var status syscall.WaitStatus
	pid, err := syscall.Wait4(-1, &status, syscall.WNOHANG, nil)
	if err == nil && pid > 0 {
		t.Errorf("process %d was left for the engine to reap", pid)
	}
}
