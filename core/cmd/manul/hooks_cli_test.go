package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/lifecycle"
	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
)

// The hook script of these tests is this test binary run again with
// hookScriptEnv set: a real process on real pipes, with nothing installed.
const hookScriptEnv = "MANUL_TEST_CLI_HOOK_SCRIPT"

func TestMain(m *testing.M) {
	if os.Getenv(hookScriptEnv) != "" {
		os.Exit(failingSetupScript(os.Getenv("MANUL_TEST_MARKER")))
	}
	if log := os.Getenv(fakeChromeEnv); log != "" {
		os.Exit(fakeChrome(log, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// failingSetupScript declares a before-all that fails and an after-all that
// writes marker, as a setup that got halfway and its cleanup would.
func failingSetupScript(marker string) int {
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"id": 1, "cmd": "register", "args": map[string]any{
		"hooks": []map[string]string{{"kind": "before_all"}, {"kind": "after_all"}},
	}})
	if !in.Scan() {
		return 1
	}
	_ = out.Encode(map[string]any{"id": 2, "cmd": "ready"})
	if !in.Scan() {
		return 1
	}
	for in.Scan() {
		var req struct {
			Invoke int    `json:"invoke"`
			Hook   string `json:"hook"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil {
			return 1
		}
		if req.Hook == "before_all" {
			_ = out.Encode(map[string]any{"invoke": req.Invoke, "ok": false, "error": map[string]string{"code": "hook_failed", "message": "the database is half made"}})
			continue
		}
		_ = os.WriteFile(marker, []byte("cleaned"), 0o644)
		_ = out.Encode(map[string]any{"invoke": req.Invoke, "ok": true})
	}
	return 0
}

// A before-all that fails still gets its after-all. It may have made half of
// what the suite needs, and the cleanup is what takes it away; manul run
// returned before the after-all was set up, as manul serve does not.
func TestRun_AfterAllRunsWhenBeforeAllFails(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "cleaned")
	t.Setenv(hookScriptEnv, "1")
	t.Setenv("MANUL_TEST_MARKER", marker)
	t.Chdir(dir)
	runtime.ResetRuntimeRegistries()
	lifecycle.Reset()
	t.Cleanup(func() {
		runtime.ResetRuntimeRegistries()
		lifecycle.Reset()
	})
	if err := os.WriteFile("a.hunt", []byte("STEP 1: x\n    PRINT 'x'\nDONE.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdRun([]string{"a.hunt", "--hooks", os.Args[0]}); err == nil {
		t.Fatal("the run went on after its before-all failed")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("the after-all hook did not run after the before-all failed")
	}
}
