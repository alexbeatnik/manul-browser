package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Every contract, and each binding, carries the engine's version: a release
// bumps them together. The debug contract said 0.2.1 from 0.1.3 to 0.2.0,
// a version no engine had, and nothing noticed.
func TestVersion_TheContractsAndBindingsCarryTheEngines(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	contracts, err := filepath.Glob(filepath.Join(root, "spec", "contracts", "MANUL_*_CONTRACT.md"))
	if err != nil || len(contracts) == 0 {
		t.Fatalf("no contracts found: %v", err)
	}
	jsonBlock := regexp.MustCompile("(?s)```json\n(.*?)```")
	for _, path := range contracts {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m := jsonBlock.FindSubmatch(raw)
		if m == nil {
			t.Errorf("%s: no JSON block", filepath.Base(path))
			continue
		}
		var c struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(m[1], &c); err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
			continue
		}
		if c.Version != version {
			t.Errorf("%s says %q, the engine is %q", filepath.Base(path), c.Version, version)
		}
	}

	py, err := os.ReadFile(filepath.Join(root, "bindings", "python", "manul", "__init__.py"))
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`__version__ = "([^"]+)"`).FindSubmatch(py); m == nil || string(m[1]) != version {
		t.Errorf("the Python binding's __version__ is not %q", version)
	}
	pkg, err := os.ReadFile(filepath.Join(root, "bindings", "node", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var node struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(pkg, &node); err != nil || node.Version != version {
		t.Errorf("the Node binding's package.json says %q, the engine is %q (%v)", node.Version, version, err)
	}
}
