package dsl

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// A page file is a library hunt that says which page it is:
//
//	@page: Login
//	@url: /login.html /login/*
//	@expect: 'Sign in'
//	@export: SignIn
//
//	STEP SignIn:
//	    FILL 'Username' field with '{user}'
//	    …
//
// It lives in pages/ beside the registry's JSON fragments. Its name and
// address join the registry, so NAVIGATE to 'Login' and VERIFY that the page
// is 'Login' know it; its @expect lines are what VERIFY looks for to tell the
// page is open, which is how two views a single-page app keeps at one address
// are told apart; and its blocks are the page's actions, used from any hunt
// as USE Login.SignIn with no @import.

// PagesDir is where page files are looked for: pages/ under the working
// directory, as the registry is.
var PagesDir = "pages"

// PageHeader is what a page file says about the page.
type PageHeader struct {
	// Name is @page.
	Name string
	// URLs is every @url, in the order written: a path ("/login.html",
	// "{site}/login.html"), a whole address, or either with a '*' in its
	// path ("/catalogue/*/index.html"), which stands for any text within one
	// segment. The first that has no '*' is where NAVIGATE goes.
	URLs []string
	// Expect is every @expect: text the page shows when it is open.
	Expect []string
	// Path is the file.
	Path string
}

// ReadPageHeaders reads every page file in dir — a .hunt with @page: — and
// returns what each says, sorted by file. A file that does not parse, or is
// not a page, is left out.
func ReadPageHeaders(dir string) []PageHeader {
	var out []PageHeader
	for _, h := range loadPages(dir) {
		out = append(out, PageHeader{Name: h.Page, URLs: h.PageURLs, Expect: h.PageExpect, Path: h.SourcePath})
	}
	return out
}

func loadPages(dir string) []*Hunt {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".hunt") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []*Hunt
	for _, n := range names {
		h, err := parseLibrary(filepath.Join(dir, n))
		if err != nil || strings.TrimSpace(h.Page) == "" {
			continue
		}
		out = append(out, h)
	}
	return out
}

// resolvePageUses makes USE <Page>.<Block> work without an @import: the
// block is taken from the page file whose @page is <Page>. Each of that
// page's blocks is added as <page>.<block>, and a USE inside one of them of
// another block of the same page is made to name it the same way, so a
// page's actions may use each other as they are written in the file.
//
// It goes on until nothing more is wanted: a page's block may itself USE
// another page's (Login.SignIn → Common.Open), which was collected only from
// the hunt and its imports, before any page was read. A page file's own
// @import is resolved, relative to the page file: the blocks it brings are
// the page's, <page>.<block> like its own, and the @var: values with them.
func resolvePageUses(hunt *Hunt) error {
	wanted := map[string]string{} // lower-cased qualified name → as written
	var walk func(cmds []Command)
	walk = func(cmds []Command) {
		for _, c := range cmds {
			if (c.Type == CmdUse || c.Type == CmdCallStep) && strings.Contains(c.CallStepName, ".") {
				wanted[strings.ToLower(c.CallStepName)] = c.CallStepName
			}
			walk(c.Body)
			for _, b := range c.Branches {
				walk(b.Body)
			}
		}
	}
	walk(hunt.Commands)
	walk(hunt.SetupCommands)
	walk(hunt.TeardownCommands)
	for _, cmds := range hunt.Blueprints {
		walk(cmds)
	}

	var pages []*Hunt
	loaded := false
	imported := map[*Hunt]bool{}
	for {
		var pending []string
		for key := range wanted {
			if _, ok := hunt.Blueprints[key]; !ok {
				pending = append(pending, key)
			}
		}
		if len(pending) == 0 {
			return nil
		}
		sort.Strings(pending)
		for _, key := range pending {
			if _, ok := hunt.Blueprints[key]; ok {
				continue // a page added earlier in this round had it
			}
			written := wanted[key]
			if !loaded {
				pages, loaded = loadPages(PagesDir), true
			}
			pageName, block, _ := strings.Cut(written, ".")
			var page *Hunt
			for _, p := range pages {
				if strings.EqualFold(strings.TrimSpace(p.Page), strings.TrimSpace(pageName)) {
					page = p
					break
				}
			}
			if page == nil {
				return fmt.Errorf("USE %s: no page in %s/ has @page: %s", written, PagesDir, pageName)
			}
			if !imported[page] {
				imported[page] = true
				visited := map[string]bool{}
				if abs, err := filepath.Abs(page.SourcePath); err == nil {
					visited[abs] = true
				}
				if err := resolveImports(page, visited); err != nil {
					return fmt.Errorf("page %q (%s): %w", page.Page, page.SourcePath, err)
				}
			}
			// The page's blocks are its own and the ones it imports; its own
			// win a name they share.
			blocks := map[string][]Command{}
			for name, cmds := range page.Blueprints {
				blocks[name] = cmds
			}
			for name, cmds := range extractStepBlocks(page.Commands) {
				blocks[name] = cmds
			}
			if _, ok := blocks[strings.ToLower(strings.TrimSpace(block))]; !ok {
				return fmt.Errorf("USE %s: the page %q (%s) has no block %q", written, page.Page, page.SourcePath, block)
			}
			if hunt.Blueprints == nil {
				hunt.Blueprints = map[string][]Command{}
			}
			if hunt.ImportVars == nil {
				hunt.ImportVars = map[string]string{}
			}
			// Every one as <page>.<block>, and a USE in one of them of
			// another made to name it so. What a page imported was added
			// under its own name, so two pages that each import an Open
			// shared whichever was read first.
			prefix := strings.ToLower(strings.TrimSpace(page.Page)) + "."
			for name, cmds := range blocks {
				qualified := qualifyUses(cmds, prefix, blocks)
				hunt.Blueprints[prefix+name] = qualified
				walk(qualified)
			}
			// The page's @var: values, then those of the files it imports.
			inheritVars(hunt.ImportVars, page.Vars)
			inheritVars(hunt.ImportVars, page.ImportVars)
		}
	}
}

// qualifyUses copies cmds with every USE of one of the page's own blocks
// written as <page>.<block>.
func qualifyUses(cmds []Command, prefix string, own map[string][]Command) []Command {
	out := make([]Command, len(cmds))
	for i, c := range cmds {
		if (c.Type == CmdUse || c.Type == CmdCallStep) && !strings.Contains(c.CallStepName, ".") {
			if _, ok := own[strings.ToLower(c.CallStepName)]; ok {
				c.CallStepName = prefix + strings.ToLower(c.CallStepName)
			}
		}
		if len(c.Body) > 0 {
			c.Body = qualifyUses(c.Body, prefix, own)
		}
		if len(c.Branches) > 0 {
			branches := make([]Branch, len(c.Branches))
			copy(branches, c.Branches)
			for j := range branches {
				branches[j].Body = qualifyUses(branches[j].Body, prefix, own)
			}
			c.Branches = branches
		}
		out[i] = c
	}
	return out
}

// quotedOrWhole is every quoted text in s, or s itself when it quotes none:
// @expect: 'Sign in', 'Username' or @expect: Sign in.
func quotedOrWhole(s string) []string {
	var out []string
	rest := s
	for {
		q := extractFirstQuoted(rest)
		if q == "" {
			break
		}
		out = append(out, q)
		// Past the quote itself, not the first place its words occur: a bare
		// word before it (Welcome back 'Welcome') was taken for it, and the
		// quote was read again.
		at := -1
		for _, quote := range []string{"'", `"`} {
			if i := strings.Index(rest, quote+q+quote); i >= 0 && (at < 0 || i < at) {
				at = i
			}
		}
		if at < 0 {
			break
		}
		rest = rest[at+len(q)+2:]
	}
	if len(out) == 0 {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
