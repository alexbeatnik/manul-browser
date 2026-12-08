//go:build !windows

package hooks

import (
	"context"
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
