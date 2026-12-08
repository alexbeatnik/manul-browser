package dsl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const loginPage = `@page: Login
@url: /login.html
@expect: 'Sign in', 'Username'
@export: SignIn, Open
@var: {user} = ada

STEP Open:
    NAVIGATE to 'Login'

STEP SignIn:
    USE Open
    FILL 'Username' field with '{user}'
    CLICK the 'Sign in' button
`

func withPages(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	pages := filepath.Join(dir, "pages")
	if err := os.MkdirAll(pages, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(pages, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := PagesDir
	PagesDir = pages
	t.Cleanup(func() { PagesDir = old })
	return dir
}

func TestPageHeaders(t *testing.T) {
	withPages(t, map[string]string{"login.hunt": loginPage, "notes.hunt": "@title: not a page\nSTEP 1: X\n    PRINT \"x\"\n"})
	got := ReadPageHeaders(PagesDir)
	if len(got) != 1 {
		t.Fatalf("headers = %+v, want the one page", got)
	}
	h := got[0]
	if h.Name != "Login" || strings.Join(h.URLs, " ") != "/login.html" || strings.Join(h.Expect, "|") != "Sign in|Username" {
		t.Errorf("header = %+v", h)
	}
}

// A page's actions are used from any hunt as USE <Page>.<Block>, with no
// @import, and a block of the page that uses another of its own still finds
// it.
func TestUse_APagesBlockByThePagesName(t *testing.T) {
	dir := withPages(t, map[string]string{"login.hunt": loginPage})
	path := filepath.Join(dir, "t.hunt")
	_ = os.WriteFile(path, []byte("STEP 1: In\n    USE Login.SignIn\n    VERIFY that 'Welcome, {user}' is present\nDONE.\n"), 0o644)
	h, err := ParseFile(path)
	if err == nil {
		err = ResolveImports(h)
	}
	if err == nil {
		err = h.Expand()
	}
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, c := range h.Commands {
		steps = append(steps, c.Raw)
	}
	want := "NAVIGATE to 'Login' | FILL 'Username' field with '{user}' | CLICK the 'Sign in' button | VERIFY that 'Welcome, {user}' is present"
	if got := strings.Join(steps, " | "); got != want {
		t.Errorf("expanded:\n %s\nwant\n %s", got, want)
	}
	if h.ImportVars["user"] != "ada" {
		t.Errorf("the page's @var is not a default: %v", h.ImportVars)
	}
}

func TestUse_APageThatIsNotThere(t *testing.T) {
	dir := withPages(t, map[string]string{"login.hunt": loginPage})
	for src, want := range map[string]string{
		"STEP 1: X\n    USE Checkout.Pay\n":   "no page in",
		"STEP 1: X\n    USE Login.Register\n": `has no block "Register"`,
	} {
		path := filepath.Join(dir, "t.hunt")
		_ = os.WriteFile(path, []byte(src), 0o644)
		h, _ := ParseFile(path)
		if err := ResolveImports(h); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", src, err, want)
		}
	}
}

// A page's block may use another page's block and a block its page file
// imports. USE <Page>.<Block> was collected once, before any page was read,
// so Login.SignIn's USE Common.Open found no block; and a page file's @import
// was never read.
func TestUse_APageBlockUsesAnotherPageAndItsImports(t *testing.T) {
	dir := withPages(t, map[string]string{
		"login.hunt":  "@page: Login\n@import: Credentials from '../lib/forms.hunt'\n\nSTEP SignIn:\n    USE Common.Open\n    USE Credentials\n    CLICK the 'Sign in' button\n",
		"common.hunt": "@page: Common\n\nSTEP Open:\n    NAVIGATE to 'Home'\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "lib", "forms.hunt"), []byte("STEP Credentials:\n    FILL 'Username' field with 'ada'\n"), 0o644)
	path := filepath.Join(dir, "t.hunt")
	_ = os.WriteFile(path, []byte("STEP 1: In\n    USE Login.SignIn\nDONE.\n"), 0o644)
	h, err := ParseFile(path)
	if err == nil {
		err = ResolveImports(h)
	}
	if err == nil {
		err = h.Expand()
	}
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, c := range h.Commands {
		steps = append(steps, c.Raw)
	}
	want := "NAVIGATE to 'Home' | FILL 'Username' field with 'ada' | CLICK the 'Sign in' button"
	if got := strings.Join(steps, " | "); got != want {
		t.Errorf("expanded:\n %s\nwant\n %s", got, want)
	}
}

// @expect: takes each quoted text once. A bare word before it that the quote
// also held was taken for the quote, and what followed cut at the wrong place.
func TestQuotedOrWhole_TakesEachQuoteOnce(t *testing.T) {
	for in, want := range map[string]string{
		"Welcome back 'Welcome'":    "Welcome",
		"'Sign in', 'Username'":     "Sign in|Username",
		"in the box 'in' and 'Box'": "in|Box",
		"Sign in":                   "Sign in",
		`Total "Total: 3" 'Total'`:  "Total: 3|Total",
	} {
		if got := strings.Join(quotedOrWhole(in), "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// expandWithPages parses the hunt at path with the page files in place, and
// returns what it expands to, step by step.
func expandWithPages(t *testing.T, path string) (*Hunt, string) {
	t.Helper()
	h, err := ParseFile(path)
	if err == nil {
		err = ResolveImports(h)
	}
	if err == nil {
		err = h.Expand()
	}
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, c := range h.Commands {
		steps = append(steps, c.Raw)
	}
	return h, strings.Join(steps, " | ")
}

// Each page's block uses what that page imports. Two pages that each import
// a block called Open shared the first one read: the page's imports were
// added to the hunt under their own names, and USE Open in Beta's block ran
// Alpha's.
func TestUse_EachPageUsesItsOwnImports(t *testing.T) {
	dir := withPages(t, map[string]string{
		"alpha.hunt": "@page: Alpha\n@import: Open from '../lib/alpha.hunt'\n\nSTEP Visit:\n    USE Open\n",
		"beta.hunt":  "@page: Beta\n@import: Open from '../lib/beta.hunt'\n\nSTEP Visit:\n    USE Open\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "lib", "alpha.hunt"), []byte("STEP Open:\n    NAVIGATE to 'alpha'\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "lib", "beta.hunt"), []byte("STEP Open:\n    NAVIGATE to 'beta'\n"), 0o644)
	path := filepath.Join(dir, "t.hunt")
	_ = os.WriteFile(path, []byte("STEP 1: Both\n    USE Alpha.Visit\n    USE Beta.Visit\nDONE.\n"), 0o644)
	if _, got := expandWithPages(t, path); got != "NAVIGATE to 'alpha' | NAVIGATE to 'beta'" {
		t.Errorf("expanded: %s", got)
	}
}

// A library a page imports brings its @var: values along, as it does to a
// hunt that imports it. Through a page the block ran with "{item}" as it was
// written.
func TestUse_APageImportBringsItsVars(t *testing.T) {
	dir := withPages(t, map[string]string{
		"shop.hunt": "@page: Shop\n@import: Pick from '../lib/pick.hunt'\n\nSTEP Choose:\n    USE Pick\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "lib", "pick.hunt"), []byte("@var: {item} = pencil\n\nSTEP Pick:\n    FILL 'Item' field with '{item}'\n"), 0o644)
	path := filepath.Join(dir, "t.hunt")
	_ = os.WriteFile(path, []byte("STEP 1: Buy\n    USE Shop.Choose\nDONE.\n"), 0o644)
	h, _ := expandWithPages(t, path)
	if h.ImportVars["item"] != "pencil" {
		t.Errorf("item = %q, want pencil; import vars %v", h.ImportVars["item"], h.ImportVars)
	}
}
