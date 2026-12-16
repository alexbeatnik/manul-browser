package dsl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// importHunt writes lib.hunt and main.hunt into a fresh directory and returns
// main parsed, with its imports resolved and expanded.
func importHunt(t *testing.T, lib, main string) *Hunt {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"lib.hunt": lib, "main.hunt": main} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h, err := ParseFile(filepath.Join(dir, "main.hunt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ResolveImports(h); err != nil {
		t.Fatalf("imports: %v", err)
	}
	if err := h.Expand(); err != nil {
		t.Fatalf("expand: %v", err)
	}
	return h
}

const loginLibrary = "@var: {user} = ada\n" +
	"STEP LogIn:\n" +
	"    FILL 'Username' field with '{user}'\n"

// A library's @var: used to be written into its steps when it was read, so
// the hunt importing it could not change the value — 'grace' below logged in
// as 'ada'. It is a default at the import level now, as the contract says.
func TestImportedVarsAreDefaultsNotLiterals(t *testing.T) {
	for name, line := range map[string]string{
		"named":    "@import: LogIn from 'lib.hunt'\n",
		"wildcard": "@import: * from 'lib.hunt'\n",
	} {
		h := importHunt(t, loginLibrary, line+"@var: {user} = grace\nUSE LogIn\n")
		if len(h.Commands) != 1 {
			t.Fatalf("%s: got %d commands", name, len(h.Commands))
		}
		if got := h.Commands[0].Value; got != "{user}" {
			t.Errorf("%s: library step value = %q, want the {user} placeholder", name, got)
		}
		if got := h.ImportVars["user"]; got != "ada" {
			t.Errorf("%s: ImportVars[user] = %q, want ada", name, got)
		}
		if got := h.Vars["user"]; got != "grace" {
			t.Errorf("%s: Vars[user] = %q, want the importing hunt's own grace", name, got)
		}
	}
}

func TestImportedVarsReachThroughNestedImports(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("base.hunt", "@var: {site} = http://base\n@var: {user} = base-user\nSTEP Open:\n    NAVIGATE to {site}\n")
	write("lib.hunt", "@import: Open from 'base.hunt'\n@var: {user} = lib-user\nSTEP LogIn:\n    USE Open\n")
	write("main.hunt", "@import: LogIn from 'lib.hunt'\nUSE LogIn\n")

	h, err := ParseFile(filepath.Join(dir, "main.hunt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ResolveImports(h); err != nil {
		t.Fatal(err)
	}
	if h.ImportVars["site"] != "http://base" {
		t.Errorf("site = %q, want it inherited from base.hunt", h.ImportVars["site"])
	}
	if h.ImportVars["user"] != "lib-user" {
		t.Errorf("user = %q, want lib.hunt's own value over the one it imported", h.ImportVars["user"])
	}
}

// An imported REPEAT's count is left for the runtime, which has the library's
// @var: values at import level.
func TestImportedRepeatCountIsLeftForTheRuntime(t *testing.T) {
	lib := "@var: {n} = 3\nSTEP Loop:\n    REPEAT {n} TIMES:\n        PRINT 'x'\n"
	h := importHunt(t, lib, "@import: Loop from 'lib.hunt'\nUSE Loop\n")
	if len(h.Commands) != 1 || h.Commands[0].Type != CmdRepeat {
		t.Fatalf("got %+v", h.Commands)
	}
	if got := h.Commands[0].RepeatCountExpr; got != "{n}" {
		t.Errorf("REPEAT count = %q, want the placeholder", got)
	}
	if h.ImportVars["n"] != "3" {
		t.Errorf("n = %q, want lib.hunt's 3 at import level", h.ImportVars["n"])
	}
}

// filepath.Join put an absolute source under the importing file's directory,
// so an absolute @import: never found its file.
func TestAbsoluteImportPath(t *testing.T) {
	libDir := t.TempDir()
	lib := filepath.Join(libDir, "lib.hunt")
	if err := os.WriteFile(lib, []byte(loginLibrary), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	main := filepath.Join(dir, "main.hunt")
	body := "@import: LogIn from '" + filepath.ToSlash(lib) + "'\nUSE LogIn\n"
	if err := os.WriteFile(main, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := ParseFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if err := ResolveImports(h); err != nil {
		t.Fatalf("absolute import: %v", err)
	}
	if err := h.Expand(); err != nil {
		t.Fatal(err)
	}
	if len(h.Commands) != 1 || h.Commands[0].Type != CmdFill {
		t.Errorf("got %+v", h.Commands)
	}
}

// A block an import brings USEs the blocks of its own file: its own, and the
// ones that file imports. store.hunt's Buy USEs the Open it imports from
// common.hunt; imported into a hunt, that Open was lost, and when the hunt
// imported an Open of its own, Buy ran the hunt's.
func TestImport_ANestedUseIsBoundInItsOwnFile(t *testing.T) {
	files := map[string]string{
		"common.hunt": "STEP Open:\n    PRINT 'common open'\n",
		"other.hunt":  "STEP Open:\n    PRINT 'other open'\n",
		"store.hunt":  "@import: Open from 'common.hunt'\nSTEP Buy:\n    USE Open\n    PRINT 'bought'\n",
	}
	for name, main := range map[string]string{
		"alone":                   "@import: Buy from 'store.hunt'\nUSE Buy\n",
		"with an Open of its own": "@import: Open from 'other.hunt'\n@import: Buy from 'store.hunt'\nUSE Buy\nUSE Open\n",
	} {
		dir := t.TempDir()
		files["main.hunt"] = main
		for f, body := range files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		h, err := ParseFile(filepath.Join(dir, "main.hunt"))
		if err != nil {
			t.Fatal(err)
		}
		if err := ResolveImports(h); err != nil {
			t.Fatalf("%s: imports: %v", name, err)
		}
		if err := h.Expand(); err != nil {
			t.Fatalf("%s: expand: %v", name, err)
		}
		var printed []string
		for _, c := range h.Commands {
			printed = append(printed, c.PrintText)
		}
		want := "common open,bought"
		if name != "alone" {
			want += ",other open"
		}
		if got := strings.Join(printed, ","); got != want {
			t.Errorf("%s: ran %q, want %q", name, got, want)
		}
	}
}

// A block's name may be quoted, as a label is. USE 'LogIn' looked for a block
// named 'login' with its quotes, and the hunt failed to expand.
func TestUse_AQuotedNameIsTheBlocksName(t *testing.T) {
	h := importHunt(t, loginLibrary, "@import: LogIn from 'lib.hunt'\nUSE 'LogIn'\n")
	if len(h.Commands) != 1 || h.Commands[0].Type != CmdFill {
		t.Errorf("USE 'LogIn' expanded to %+v", h.Commands)
	}
}
