package dsl

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveImports loads and resolves all @import directives for a Hunt.
// It reads the imported .hunt files relative to the source file's directory,
// and merges imported STEP blocks (or all commands for wildcard imports)
// into the Hunt's available blueprints.
//
// Blueprint blocks are stored in hunt.Blueprints keyed by their STEP name.
// If aliases are specified, the alias name is used as the key.
//
// Circular imports are detected and reported as an error.
func ResolveImports(hunt *Hunt) error {
	visited := map[string]bool{}
	if hunt.SourcePath != "" {
		resolved, err := filepath.Abs(hunt.SourcePath)
		if err == nil {
			visited[resolved] = true
		}
	}
	if err := resolveImports(hunt, visited); err != nil {
		return err
	}
	return resolvePageUses(hunt)
}

// resolveImports is the internal recursive implementation with cycle detection.
func resolveImports(hunt *Hunt, visited map[string]bool) error {
	if len(hunt.Imports) == 0 {
		return nil
	}

	if hunt.Blueprints == nil {
		hunt.Blueprints = make(map[string][]Command)
	}

	baseDir := filepath.Dir(hunt.SourcePath)
	if baseDir == "" {
		baseDir = "."
	}

	if hunt.ImportVars == nil {
		hunt.ImportVars = make(map[string]string)
	}

	for _, imp := range hunt.Imports {
		// filepath.Join does not stop at an absolute second argument: it
		// would put C:\lib\auth.hunt or /lib/auth.hunt under baseDir.
		importPath := imp.Source
		if !filepath.IsAbs(importPath) {
			importPath = filepath.Join(baseDir, importPath)
		}

		// Resolve to absolute path for reliable cycle detection.
		absImportPath, err := filepath.Abs(importPath)
		if err != nil {
			absImportPath = importPath
		}

		if visited[absImportPath] {
			return fmt.Errorf("circular import detected: %s imports %s which creates a cycle",
				hunt.SourcePath, imp.Source)
		}

		if _, err := os.Stat(importPath); err != nil {
			return fmt.Errorf("import %q: file not found: %s", imp.Source, importPath)
		}

		imported, err := parseLibrary(importPath)
		if err != nil {
			return fmt.Errorf("import %q: %w", imp.Source, err)
		}

		// Recurse with the visited set extended by the newly imported path.
		visitedChild := make(map[string]bool, len(visited)+1)
		for k, v := range visited {
			visitedChild[k] = v
		}
		visitedChild[absImportPath] = true
		if err := resolveImports(imported, visitedChild); err != nil {
			return fmt.Errorf("import %q: %w", imp.Source, err)
		}

		// The imported file's @var: values, then those it imported in turn.
		// Whichever import declared a name first keeps it.
		inheritVars(hunt.ImportVars, imported.Vars)
		inheritVars(hunt.ImportVars, imported.ImportVars)

		// Extract STEP blocks by their label.
		stepBlocks := extractStepBlocks(imported.Commands)

		// What a block of this file USEs is a block of this file: its own,
		// or one it imports, its own winning a shared name. Bound here,
		// before the block leaves it. Left to the importing hunt, store.hunt's
		// Buy lost the Open it imported from common.hunt, and ran the hunt's
		// own Open when the hunt imported one.
		scope := map[string][]Command{}
		for name, cmds := range imported.Blueprints {
			scope[name] = cmds
		}
		for name, cmds := range stepBlocks {
			scope[name] = cmds
		}
		bind := func(name string, cmds []Command) ([]Command, error) {
			bound, err := bindUses(cmds, scope, map[string]bool{strings.ToLower(name): true})
			if err != nil {
				return nil, fmt.Errorf("import %q: %w", imp.Source, err)
			}
			return bound, nil
		}

		if len(imp.Names) == 1 && imp.Names[0] == "*" {
			// Wildcard import: import all step blocks.
			for name, cmds := range stepBlocks {
				bound, err := bind(name, cmds)
				if err != nil {
					return err
				}
				hunt.Blueprints[name] = bound
			}
		} else {
			// Named imports: only import specified blocks.
			for _, name := range imp.Names {
				cmds, found := stepBlocks[name]
				if !found {
					// Try case-insensitive match.
					for k, v := range stepBlocks {
						if strings.EqualFold(k, name) {
							cmds = v
							found = true
							break
						}
					}
				}
				if !found {
					return fmt.Errorf("import %q: step block %q not found in %s",
						imp.Source, name, importPath)
				}

				key := name
				if alias, ok := imp.Aliases[name]; ok {
					key = alias
				}
				bound, err := bind(name, cmds)
				if err != nil {
					return err
				}
				// Expand looks blocks up by lower-cased name, which is how
				// wildcard imports already store them.
				hunt.Blueprints[strings.ToLower(key)] = bound
			}
		}
	}
	return nil
}

// bindUses copies cmds with every USE of a block that scope has replaced by
// that block's commands, as Expand would put them, bound the same way in turn.
// A USE scope does not have — a page's block, or one the importing hunt
// defines — is left for the hunt to resolve. visiting holds the blocks being
// bound, to refuse a block that USEs itself.
func bindUses(cmds []Command, scope map[string][]Command, visiting map[string]bool) ([]Command, error) {
	out := make([]Command, 0, len(cmds))
	for _, cmd := range cmds {
		if cmd.Type == CmdUse || cmd.Type == CmdCallStep {
			name := strings.ToLower(strings.TrimSpace(cmd.CallStepName))
			if block, ok := scope[name]; ok && !strings.Contains(name, ".") {
				if visiting[name] {
					return nil, fmt.Errorf("recursion detected in USE/CALL expansion: %s", name)
				}
				visiting[name] = true
				inner, err := bindUses(block, scope, visiting)
				delete(visiting, name)
				if err != nil {
					return nil, err
				}
				out = append(out, inner...)
				continue
			}
		}
		if len(cmd.Body) > 0 {
			body, err := bindUses(cmd.Body, scope, visiting)
			if err != nil {
				return nil, err
			}
			cmd.Body = body
		}
		if len(cmd.Branches) > 0 {
			branches := make([]Branch, len(cmd.Branches))
			copy(branches, cmd.Branches)
			for i := range branches {
				body, err := bindUses(branches[i].Body, scope, visiting)
				if err != nil {
					return nil, err
				}
				branches[i].Body = body
			}
			cmd.Branches = branches
		}
		out = append(out, cmd)
	}
	return out, nil
}

// inheritVars copies into dst every variable of src that dst does not have.
func inheritVars(dst, src map[string]string) {
	for k, v := range src {
		if _, exists := dst[k]; !exists {
			dst[k] = v
		}
	}
}

// extractStepBlocks groups commands by their StepBlock label.
// It normalizes labels (e.g., "STEP 1: Login" -> "login") as keys.
func extractStepBlocks(cmds []Command) map[string][]Command {
	blocks := make(map[string][]Command)
	for _, cmd := range cmds {
		label := cmd.StepBlock
		if label == "" {
			continue
		}
		norm := normalizeStepName(label)
		blocks[norm] = append(blocks[norm], cmd)
	}
	return blocks
}

// normalizeStepName strips leading numbering and "STEP :" prefix, e.g.:
// "1. STEP 1: Login" -> "login"
// "STEP: Finalize" -> "finalize"
func normalizeStepName(s string) string {
	s = strings.ToUpper(s)
	// Strip "STEP"
	idx := strings.Index(s, "STEP")
	if idx >= 0 {
		s = s[idx+4:]
	}
	// Strip colon
	idx = strings.Index(s, ":")
	if idx >= 0 {
		s = s[idx+1:]
	}
	// Strip leading numbers/dots/whitespace
	s = strings.TrimLeft(s, " 0123456789.")
	return strings.ToLower(strings.TrimSpace(s))
}
