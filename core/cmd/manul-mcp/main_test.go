package main

import (
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

// moduleDeps lists the packages of this module that the package in dir is
// built from, itself included.
func moduleDeps(t *testing.T, dir string) []string {
	t.Helper()
	gobin := filepath.Join(goruntime.GOROOT(), "bin", "go")
	if _, err := os.Stat(gobin); err != nil {
		if gobin, err = exec.LookPath("go"); err != nil {
			t.Skip("no go command to list dependencies with")
		}
	}
	cmd := exec.Command(gobin, "list", "-deps", "-f", "{{.ImportPath}}", ".")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	const module = "github.com/alexbeatnik/manul-browser/core/"
	var deps []string
	for _, p := range strings.Fields(string(out)) {
		if strings.HasPrefix(p, module) {
			deps = append(deps, strings.TrimPrefix(p, module))
		}
	}
	return deps
}

// manul-mcp is built from the MCP front, the outcome types and the logger,
// and from nothing else of the repository: no runtime, no browser, no CDP or
// BiDi, no scorer. A policy that blocks it blocks no engine, and one that
// allows it allows none.
func TestManulMCPCarriesNoEngine(t *testing.T) {
	allowed := map[string]bool{"cmd/manul-mcp": true, "pkg/mcp": true, "pkg/outcome": true, "pkg/utils": true}
	for _, p := range moduleDeps(t, ".") {
		if !allowed[p] {
			t.Errorf("manul-mcp is built with %s", p)
		}
	}
}

// And the engine carries no MCP server.
func TestManulCarriesNoMCPServer(t *testing.T) {
	deps := moduleDeps(t, filepath.Join("..", "manul"))
	if len(deps) < 10 {
		t.Fatalf("listed only %v", deps)
	}
	for _, p := range deps {
		if p == "pkg/mcp" {
			t.Error("manul is built with pkg/mcp")
		}
	}
}

func TestFindEngine(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "manul-somewhere")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "not-there")
	t.Setenv("PATH", "")

	t.Setenv("MANUL_BINARY", "")
	if got, err := findEngine(fake); err != nil || got != fake {
		t.Errorf("--engine: %q %v", got, err)
	}
	// A candidate that is not there is passed over, as the bindings do.
	t.Setenv("MANUL_BINARY", fake)
	if got, err := findEngine(missing); err != nil || got != fake {
		t.Errorf("MANUL_BINARY after a missing --engine: %q %v", got, err)
	}
	t.Setenv("MANUL_BINARY", missing)
	_, err := findEngine("")
	if err == nil {
		t.Skip("a manul sits beside the test binary")
	}
	for _, want := range []string{missing, "manul on PATH", "--engine"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not name %q: %v", want, err)
		}
	}
}
