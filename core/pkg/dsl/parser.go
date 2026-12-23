// Package dsl implements the Manul Browser .hunt DSL parser.
//
// A .hunt file is a sequence of natural-language-style automation commands
// with optional @header directives, STEP blocks, and control-flow constructs.
//
// The grammar is intentionally flexible — the parser uses keyword matching
// rather than strict BNF, prioritising human-readability over rigidity.
package dsl

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ── Command types ──────────────────────────────────────────────────────────────

// CommandType is the DSL verb for a command.
type CommandType string

const (
	CmdNavigate    CommandType = "NAVIGATE"
	CmdOpenApp     CommandType = "OPEN_APP"
	CmdClick       CommandType = "CLICK"
	CmdDoubleClick CommandType = "DOUBLE_CLICK"
	CmdRightClick  CommandType = "RIGHT_CLICK"
	CmdFill        CommandType = "FILL"
	CmdType        CommandType = "TYPE"
	CmdSelect      CommandType = "SELECT"
	CmdCheck       CommandType = "CHECK"
	CmdUncheck     CommandType = "UNCHECK"
	CmdVerify      CommandType = "VERIFY"
	// CmdVerifyPage is VERIFY that the page is [NOT] '<name>': the page's
	// name in pages/, or its title, is the one given.
	CmdVerifyPage      CommandType = "VERIFY_PAGE"
	CmdVerifySoft      CommandType = "VERIFY_SOFT"
	CmdVerifyField     CommandType = "VERIFY_FIELD"
	CmdVerifyVisual    CommandType = "VERIFY_VISUAL"
	CmdExtract         CommandType = "EXTRACT"
	CmdScroll          CommandType = "SCROLL"
	CmdPress           CommandType = "PRESS"
	CmdWait            CommandType = "WAIT"
	CmdWaitFor         CommandType = "WAIT_FOR"
	CmdWaitForResponse CommandType = "WAIT_FOR_RESPONSE"
	CmdWaitForSelector CommandType = "WAIT_FOR_SELECTOR"
	CmdFullScan        CommandType = "FULL_SCAN"
	CmdScanPage        CommandType = "SCAN_PAGE"
	CmdHover           CommandType = "HOVER"
	CmdDrag            CommandType = "DRAG"
	CmdSet             CommandType = "SET"
	CmdPrint           CommandType = "PRINT"
	CmdScreenshot      CommandType = "SCREENSHOT"
	CmdHighlight       CommandType = "HIGHLIGHT"
	CmdRepeat          CommandType = "REPEAT"
	CmdForEach         CommandType = "FOR_EACH"
	CmdWhile           CommandType = "WHILE"
	CmdIf              CommandType = "IF"
	CmdElIf            CommandType = "ELIF"
	CmdElse            CommandType = "ELSE"
	CmdEndIf           CommandType = "END_IF"
	CmdEndFor          CommandType = "END_FOR"
	CmdEndWhile        CommandType = "END_WHILE"
	CmdEndRepeat       CommandType = "END_REPEAT"
	CmdCallGo          CommandType = "CALL_GO"
	CmdCallStep        CommandType = "CALL"
	CmdUse             CommandType = "USE"
	CmdUploadFile      CommandType = "UPLOAD_FILE"
	CmdUpload          CommandType = "UPLOAD_FILE" // alias for backward compatibility
	CmdPause           CommandType = "PAUSE"
	CmdDebugVars       CommandType = "DEBUG_VARS"
	CmdMock            CommandType = "MOCK"
	CmdSwitchTab       CommandType = "SWITCH_TAB"
	CmdUnknown         CommandType = "UNKNOWN"
)

// InteractionMode controls which elements are eligible for targeting.
type InteractionMode string

const (
	ModeClickable InteractionMode = "clickable"
	ModeInput     InteractionMode = "input"
	ModeCheckbox  InteractionMode = "checkbox"
	ModeSelect    InteractionMode = "select"
	ModeNone      InteractionMode = "none"
)

// ── Structures ─────────────────────────────────────────────────────────────────

// ImportSpec represents a single @import directive.
type ImportSpec struct {
	// Source is the .hunt file path (relative to the importing file).
	Source string
	// Names is the list of STEP block names to import. ["*"] means all.
	Names []string
	// Aliases maps importing name → local alias.
	Aliases map[string]string
}

// KeyPress is one key of a PRESS.
type KeyPress struct {
	// Key is the key or chord, as written.
	Key string
	// Times is how often it is pressed, as written: a number or a
	// {variable}. Empty is once.
	Times string
}

// Command is a single parsed DSL instruction.
type Command struct {
	// Type is the DSL verb.
	Type CommandType
	// Raw is the original unparsed DSL text.
	Raw string
	// Verb is the first word of the raw text (normalised lowercase).
	Verb string
	// LineNum is the 1-based source line number in the .hunt file.
	LineNum int

	// StepBlock is the STEP label this command belongs to (if any), or
	// "[SETUP]" / "[TEARDOWN]" for a line of those blocks.
	StepBlock string
	// Tags filters execution to specific @tag values.
	Tags []string

	// Target is the human-readable label of the element to interact with.
	Target string
	// TypeHint is the element-type keyword (button, link, field, …).
	TypeHint string
	// InteractionMode is the scoring mode for element disambiguation.
	InteractionMode InteractionMode

	// URL is the navigation destination for NAVIGATE commands.
	URL string
	// Value is the fill/select value.
	Value string

	// NearAnchor is the NEAR qualifier anchor label.
	NearAnchor string
	// OnRegion is the ON <region> qualifier, header or footer. Any other is an
	// error when the hunt is read.
	OnRegion string
	// InsideContainer is the INSIDE qualifier container label.
	InsideContainer string
	// InsideKind is the kind of container written after its label, lower
	// case: "dialog" in INSIDE 'Share the post' dialog. Empty when none is.
	InsideKind string
	// InsideRowText is the "with <text>" clarifier for INSIDE.
	InsideRowText string

	// VerifyFieldKind is the attribute to verify for CmdVerifyField: "text", "value", "placeholder".
	VerifyFieldKind string

	// VerifyText is the text to verify for VERIFY commands.
	VerifyText string
	// VerifyNegated is true for "VERIFY that X is NOT present".
	VerifyNegated bool
	// VerifyState is the element state to verify (checked, visible, …).
	VerifyState string
	// Soft is true for a VERIFY SOFTLY whose check is not CmdVerifySoft's —
	// the field form, VERIFY SOFTLY 'Email' has text 'x': a failure is
	// collected as a soft error and the hunt goes on.
	Soft bool

	// ExtractVar is the variable name to store EXTRACT results into.
	ExtractVar string

	// ScrollDirection is "up" or "down" for SCROLL commands.
	ScrollDirection string
	// ScrollContainer is the element label to scroll within.
	ScrollContainer string

	// PressKey is the key combination for PRESS commands: the first of
	// PressKeys.
	PressKey string
	// PressKeys are all the keys of a PRESS, in order: more than one when
	// THEN joins them.
	PressKeys []KeyPress

	// WaitSeconds is the duration in seconds for WAIT commands.
	WaitSeconds float64
	// WaitExpr is what stood where the number of seconds belongs when it did
	// not parse as one — a {variable} the runtime has to resolve, or a typo
	// it has to report. Empty when WaitSeconds was read.
	WaitExpr string
	// WaitForState is the element state for WAIT FOR commands.
	WaitForState string
	// WaitResponseURL is the URL pattern for WAIT FOR RESPONSE.
	WaitResponseURL string
	// Selector is a raw CSS selector, used by WAIT FOR SELECTOR. Unlike
	// Target it is not a human label and never reaches the scorer.
	Selector string
	// ScanOutput is the optional file SCAN PAGE writes its draft to.
	// Empty means console only.
	ScanOutput string

	// SetVar is the variable name for SET commands.
	SetVar string
	// SetValue is the value for SET commands.
	SetValue string

	// DragSource is the source element label for DRAG commands.
	DragSource string
	// DragTarget is the drop target element label for DRAG commands.
	DragTarget string

	// RepeatCount is the iteration count for REPEAT commands.
	RepeatCount int
	// RepeatCountExpr is what stood where the count belongs when it did not
	// parse as a number, for the runtime to resolve or report. Empty when
	// RepeatCount was read.
	RepeatCountExpr string
	// RepeatVar is the loop variable for REPEAT commands (default "i").
	RepeatVar string
	// ForEachVar is the loop variable for FOR EACH commands.
	ForEachVar string
	// ForEachCollection is the collection variable for FOR EACH commands.
	ForEachCollection string
	// WhileCondition is the condition expression for WHILE commands.
	WhileCondition string
	// IfCondition is the condition expression for IF/ELIF commands.
	IfCondition string

	// Condition is the generic condition string (used by IF/ELIF/WHILE).
	Condition string

	// PressTarget is the optional target element to focus before pressing the key.
	PressTarget string

	// UploadFile is the file path for UPLOAD commands (alias for UploadFilePath).
	UploadFile string

	// PrintText is the text to print for PRINT commands.
	PrintText string

	// ScreenshotName is the optional file label for SCREENSHOT commands.
	ScreenshotName string

	// CallStepName is the step block name to call for CALL_STEP commands.
	CallStepName string
	// GoCallName is the registered handler name for CALL GO commands.
	GoCallName string
	// GoCallArgs is the positional argument list for CALL GO commands.
	GoCallArgs []string
	// GoCallResultVar stores CALL GO results into {var} when provided.
	GoCallResultVar string

	// UploadFilePath is the file path for UPLOAD_FILE commands.
	UploadFilePath string

	// MockMethod is the HTTP method for MOCK commands (GET, POST, PUT, PATCH, DELETE).
	MockMethod string
	// MockPattern is the URL pattern for MOCK commands.
	MockPattern string
	// MockFile is the response file path for MOCK commands.
	MockFile string

	// Body is the block body for control-flow commands (REPEAT, FOR EACH, WHILE).
	Body []Command
	// Branches holds IF/ELIF/ELSE conditional branches.
	Branches []Branch
}

// Branch represents a single conditional path (IF, ELIF, ELSE).
type Branch struct {
	Kind      string
	Condition string
	Body      []Command
}

// Hunt is the fully parsed representation of a .hunt file.
type Hunt struct {
	// SourcePath is the absolute filesystem path to the .hunt file.
	SourcePath string
	// Title is the @title directive value.
	Title string
	// Context is the @context directive value.
	Context string
	// Tags are the file-level @tags.
	Tags []string
	// DataFile is the attached test data file (e.g., from @data_file).
	DataFile string
	// Schedule defines execution frequency (e.g., from @schedule).
	Schedule string
	// Page, PageURLs and PageExpect make the file a page: @page: <name>,
	// @url: <path, pattern or address>, as many as the page has, and
	// @expect: '<text the page shows>'. See pages.go.
	Page       string
	PageURLs   []string
	PageExpect []string
	// Exports holds names of variables exported across hunts (e.g., from @export).
	Exports []string
	// Vars holds @var declarations and runtime SET values.
	Vars map[string]string
	// RunVars are the variables the run gave (`manul run --var`,
	// MANUL_VAR_*): in Vars from the first line on, and not replaced by a
	// @var: of the same name.
	RunVars map[string]string
	// LazyVars names the @var: declarations that are left as {placeholders}
	// for the runtime to resolve instead of being written into each line at
	// parse time: the ones the hunt itself assigns to, and all of them when
	// the hunt is data-driven. See lazyVarNames.
	LazyVars map[string]bool
	// ImportVars holds the @var: declarations of the files this hunt imports,
	// directly or through another import. The runtime keeps them at the
	// import level, below every other scope, so they are defaults the
	// importing hunt, a data row or a global can override.
	ImportVars map[string]string
	// ScriptAliases maps @script: aliases to their full dotted paths.
	ScriptAliases map[string]string
	// Imports contains parsed @import directives.
	Imports []ImportSpec
	// Blueprints holds imported STEP blocks keyed by name.
	Blueprints map[string][]Command
	// Commands is the ordered list of top-level parsed commands.
	Commands []Command
	// SetupCommands holds commands inside [SETUP] ... [END SETUP].
	SetupCommands []Command
	// TeardownCommands holds commands inside [TEARDOWN] ... [END TEARDOWN].
	TeardownCommands []Command
}

// Expand replaces all CmdUse and CmdCallStep placeholders in the Hunt's
// top-level commands and nested blocks with the actual commands from
// hunt.Blueprints. It should be called after ResolveImports.
func (h *Hunt) Expand() error {
	expanded, err := expandCommands(h.Commands, h.Blueprints, make(map[string]bool))
	if err != nil {
		return err
	}
	h.Commands = expanded

	if len(h.SetupCommands) > 0 {
		expanded, err = expandCommands(h.SetupCommands, h.Blueprints, make(map[string]bool))
		if err != nil {
			return err
		}
		h.SetupCommands = expanded
	}

	if len(h.TeardownCommands) > 0 {
		expanded, err = expandCommands(h.TeardownCommands, h.Blueprints, make(map[string]bool))
		if err != nil {
			return err
		}
		h.TeardownCommands = expanded
	}

	return nil
}

func expandCommands(cmds []Command, blueprints map[string][]Command, visited map[string]bool) ([]Command, error) {
	var out []Command
	for _, cmd := range cmds {
		if cmd.Type == CmdUse || cmd.Type == CmdCallStep {
			name := strings.ToLower(cmd.CallStepName)
			if visited[name] {
				return nil, fmt.Errorf("recursion detected in USE/CALL expansion: %s", name)
			}
			block, found := blueprints[name]
			if !found {
				return nil, fmt.Errorf("USE/CALL: block %q not found in blueprints", name)
			}
			// Recursive expansion of the block itself.
			visited[name] = true
			expandedBody, err := expandCommands(block, blueprints, visited)
			delete(visited, name) // clean up for sister branches
			if err != nil {
				return nil, err
			}
			out = append(out, expandedBody...)
		} else {
			// Expand nested blocks (IF, REPEAT, etc.)
			if len(cmd.Body) > 0 {
				eb, err := expandCommands(cmd.Body, blueprints, visited)
				if err != nil {
					return nil, err
				}
				cmd.Body = eb
			}
			for i := range cmd.Branches {
				eb, err := expandCommands(cmd.Branches[i].Body, blueprints, visited)
				if err != nil {
					return nil, err
				}
				cmd.Branches[i].Body = eb
			}
			out = append(out, cmd)
		}
	}
	return out, nil
}

// ── Parser ─────────────────────────────────────────────────────────────────────

// Parse reads a .hunt file from r and returns the parsed Hunt.
// Variable substitution of @var declarations is applied during parsing.
func Parse(r io.Reader) (*Hunt, error) {
	return parse(r, false, nil)
}

// ParseWithVars is Parse with variables given for the whole run — `manul run
// --var`, MANUL_VAR_*. Each one is the value of its name from the first line
// on, and a @var: of the same name does not replace it: the file's own value
// is the default, used when the run gives none.
func ParseWithVars(r io.Reader, runVars map[string]string) (*Hunt, error) {
	return parse(r, false, runVars)
}

func parse(r io.Reader, library bool, runVars map[string]string) (*Hunt, error) {
	hunt := &Hunt{Vars: map[string]string{}, RunVars: runVars}
	for k, v := range runVars {
		hunt.Vars[k] = v
	}
	scanner := bufio.NewScanner(r)
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	// The byte order mark some Windows editors write is not part of the first
	// line, which was read as no directive and no step.
	if len(lines) > 0 {
		lines[0] = strings.TrimPrefix(lines[0], "\uFEFF")
	}
	if err := parseLines(hunt, lines, library); err != nil {
		return nil, err
	}
	return hunt, nil
}

// ParseFile reads a .hunt file from the filesystem and returns the parsed Hunt.
func ParseFile(path string) (*Hunt, error) {
	return parseFile(path, false, nil)
}

// ParseFileWithVars is ParseFile with variables given for the whole run; see
// ParseWithVars.
func ParseFileWithVars(path string, runVars map[string]string) (*Hunt, error) {
	return parseFile(path, false, runVars)
}

// parseLibrary reads a file another hunt imports. Its @var: values are left
// as {placeholders} in its steps rather than written into them: they are
// defaults, and written in they could no longer be overridden by the hunt
// that imports them.
func parseLibrary(path string) (*Hunt, error) {
	return parseFile(path, true, nil)
}

func parseFile(path string, library bool, runVars map[string]string) (*Hunt, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("parse %q: %w", path, err)
	}
	defer f.Close()
	hunt, err := parse(f, library, runVars)
	if err != nil {
		return nil, err
	}
	hunt.SourcePath = path
	return hunt, nil
}

// parseLines is the main parsing loop, implementing stack-based block AST building via indentation.
func parseLines(hunt *Hunt, lines []string, library bool) error {
	var currentStep string
	var currentTags []string
	var inSetup, inTeardown bool

	type stackFrame struct {
		cmd    *Command
		branch *Branch // For IF commands, points to the active branch
		indent int
	}
	var stack []stackFrame

	hunt.LazyVars = lazyVarNames(lines)
	if library {
		hunt.LazyVars["*"] = true
	}

	appendCmd := func(cmd Command) *Command {
		if len(stack) == 0 {
			if inSetup {
				hunt.SetupCommands = append(hunt.SetupCommands, cmd)
				return &hunt.SetupCommands[len(hunt.SetupCommands)-1]
			}
			if inTeardown {
				hunt.TeardownCommands = append(hunt.TeardownCommands, cmd)
				return &hunt.TeardownCommands[len(hunt.TeardownCommands)-1]
			}
			hunt.Commands = append(hunt.Commands, cmd)
			return &hunt.Commands[len(hunt.Commands)-1]
		}
		top := stack[len(stack)-1]
		if top.branch != nil {
			top.branch.Body = append(top.branch.Body, cmd)
			return &top.branch.Body[len(top.branch.Body)-1]
		}
		top.cmd.Body = append(top.cmd.Body, cmd)
		return &top.cmd.Body[len(top.cmd.Body)-1]
	}

	// lastCommand is the last command of whichever list the parser is
	// filling — not always the mission body — or nil.
	lastCommand := func() *Command {
		list := hunt.Commands
		if len(stack) > 0 {
			if top := stack[len(stack)-1]; top.branch != nil {
				list = top.branch.Body
			} else {
				list = top.cmd.Body
			}
		} else if inSetup {
			list = hunt.SetupCommands
		} else if inTeardown {
			list = hunt.TeardownCommands
		}
		if len(list) == 0 {
			return nil
		}
		return &list[len(list)-1]
	}

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		trimmed := strings.TrimSpace(raw)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		trimmed = stripInlineComment(trimmed)
		if trimmed == "" {
			continue
		}

		indent := 0
		for _, ch := range raw {
			if ch == ' ' {
				indent++
			} else if ch == '\t' {
				indent += 4
			} else {
				break
			}
		}

		upper := strings.ToUpper(trimmed)

		// SETUP / TEARDOWN block markers
		// A block marker ends every IF or loop still open: the IF of a
		// [SETUP] went on taking the mission's lines, indented under their
		// STEP, and a VERIFY that should have failed never ran.
		if upper == "[SETUP]" {
			inSetup = true
			inTeardown = false
			stack = nil
			continue
		}
		if upper == "[END SETUP]" || upper == "[END_SETUP]" {
			inSetup = false
			stack = nil
			continue
		}
		if upper == "[TEARDOWN]" {
			inTeardown = true
			inSetup = false
			stack = nil
			continue
		}
		if upper == "[END TEARDOWN]" || upper == "[END_TEARDOWN]" {
			inTeardown = false
			stack = nil
			continue
		}

		// In-line tags (apply to the NEXT command) - Case sensitive (@TAG vs @tags)
		if strings.HasPrefix(trimmed, "@TAG:") || strings.HasPrefix(trimmed, "@TAGS:") {
			parts := strings.SplitN(trimmed, ":", 2)
			if len(parts) == 2 {
				for _, t := range strings.Split(parts[1], ",") {
					currentTags = append(currentTags, strings.TrimSpace(t))
				}
			}
			continue
		}

		// Metadata headers (@context, @title, @var, @tags)
		if strings.HasPrefix(trimmed, "@") {
			if err := parseDirective(hunt, trimmed); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
			continue
		}

		// Logical steps (optionally numbered: "1. STEP 1: ..." or "STEP: Login")
		// A line may be numbered ("1. STEP 1: Login", "2. CLICK 'Save'"). The
		// number stays on a STEP label, which is shown as written, and comes
		// off a command, which is matched by its first word.
		// A STEP header, like a command, closes the blocks opened at its
		// indentation or deeper; the lines under it are the step's, not the
		// IF's before it.
		closeBlocks := func() {
			for len(stack) > 0 && indent <= stack[len(stack)-1].indent {
				stack = stack[:len(stack)-1]
			}
		}
		if body := stripListNumber(trimmed); body != trimmed {
			if isStepHeader(body, strings.ToUpper(body)) {
				closeBlocks()
				currentStep = strings.TrimSuffix(trimmed, ":")
				continue
			}
			trimmed = body
			upper = strings.ToUpper(body)
		}
		if isStepHeader(trimmed, upper) {
			closeBlocks()
			currentStep = strings.TrimSuffix(trimmed, ":")
			continue
		}
		if upper == "DONE." || upper == "DONE" {
			break
		}

		closeBlocks()

		// A REPEAT's count and a WAIT's seconds take @var: values here like
		// any line, but not one the hunt assigns to: REPEAT {n} TIMES after
		// SET {n} = 2 ran the @var:'s 0 times, and a data row's {n} gave way
		// to the @var: too. Both resolve what is left when they run.
		//
		// A condition is not expanded at all: it is read as written when it
		// is asked, so IF {role} == 'admin' still says which side is the
		// variable — expanded, it was admin == 'admin', a condition of no
		// known form.
		expanded := trimmed
		if !isConditionLine(upper) {
			expanded = applyVars(hunt, trimmed)
		}

		// An END line may close a block that its indentation has closed already.
		if opener, word := blockEnd(upper); opener != "" {
			if last := lastCommand(); last == nil || last.Type != opener {
				return fmt.Errorf("line %d: %s closes nothing: no %s at its indentation comes just before it, with its lines indented under it", i+1, strings.TrimSuffix(upper, ":"), word)
			}
			continue
		}

		if strings.HasPrefix(upper, "ELIF ") || strings.HasPrefix(upper, "ELSE IF ") || upper == "ELSE:" || upper == "ELSE" {
			lastCmd := lastCommand()
			if lastCmd == nil || lastCmd.Type != CmdIf {
				return fmt.Errorf("line %d: %q has no IF: one at the same indentation must come just before it, with its lines indented under it", i+1, trimmed)
			}
			if lastCmd.Branches[len(lastCmd.Branches)-1].Kind == "else" {
				return fmt.Errorf("line %d: %q comes after the ELSE of its IF and would never run", i+1, trimmed)
			}

			kind := "elif"
			cond := ""
			if strings.HasPrefix(upper, "ELIF ") || strings.HasPrefix(upper, "ELSE IF ") {
				// As written, as IF's condition is: the runtime puts in
				// the values when it asks.
				rest := stripPrefix(expanded, "ELSE IF ", "ELIF ")
				cond = strings.TrimSuffix(strings.TrimSpace(rest), ":")
			} else {
				kind = "else"
			}
			if err := checkCondition(cond); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}

			lastCmd.Branches = append(lastCmd.Branches, Branch{
				Kind:      kind,
				Condition: cond,
				Body:      []Command{},
			})

			stack = append(stack, stackFrame{
				cmd:    lastCmd,
				branch: &lastCmd.Branches[len(lastCmd.Branches)-1],
				indent: indent,
			})
			continue
		}

		cmd, said := readCommandLine(expanded)
		if cmd.Type == CmdVerify || cmd.Type == CmdVerifySoft || (cmd.Type == CmdVerifyField && cmd.VerifyFieldKind == "") {
			if err := checkVerifyLine(expanded); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
		}
		if cmd.Type == CmdVerifyPage {
			if err := checkPageIs(expanded); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
		}
		if cmd.Type == CmdExtract && strings.ContainsAny(cmd.ExtractVar, `{}'"`) {
			return fmt.Errorf("line %d: EXTRACT reads '…' into {variable}, with NEAR, ON or INSIDE before INTO or after the variable, not %q", i+1, cmd.ExtractVar)
		}
		if cmd.Type == CmdScroll {
			if err := checkScroll(expanded); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
		}
		if cmd.Type == CmdDrag {
			if err := checkDrag(expanded); err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
		}
		if err := checkRegion(cmd); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if err := checkPhrases(said); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if err := checkField(cmd); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if err := checkCondition(cmd.Condition); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		cmd.Raw = trimmed
		cmd.LineNum = i + 1
		cmd.StepBlock = currentStep
		// A line of [SETUP] or [TEARDOWN] belongs to that block, not to the
		// STEP before it. A teardown after STEP 1 reported "STEP 1: …", and
		// once a failed cleanup no longer failed the hunt, an editor showed
		// STEP 1 failed in a hunt that had passed.
		if inSetup {
			cmd.StepBlock = "[SETUP]"
		} else if inTeardown {
			cmd.StepBlock = "[TEARDOWN]"
		}
		cmd.Tags = append([]string{}, currentTags...)
		currentTags = nil

		rewriteScriptAlias(&cmd, hunt.ScriptAliases)

		ptr := appendCmd(cmd)

		if ptr.Type == CmdIf {
			ptr.Branches = append(ptr.Branches, Branch{
				Kind:      "if",
				Condition: ptr.Condition,
				Body:      []Command{},
			})
			stack = append(stack, stackFrame{
				cmd:    ptr,
				branch: &ptr.Branches[len(ptr.Branches)-1],
				indent: indent,
			})
		} else if ptr.Type == CmdRepeat || ptr.Type == CmdForEach || ptr.Type == CmdWhile {
			stack = append(stack, stackFrame{
				cmd:    ptr,
				branch: nil,
				indent: indent,
			})
		}
	}
	return nil
}

// blockEnd names the block an END line closes, and "" for any other line.
func blockEnd(upper string) (opener CommandType, word string) {
	switch parseCommandLine(upper).Type {
	case CmdEndIf:
		return CmdIf, "IF"
	case CmdEndFor:
		return CmdForEach, "FOR EACH"
	case CmdEndWhile:
		return CmdWhile, "WHILE"
	case CmdEndRepeat:
		return CmdRepeat, "REPEAT"
	}
	return "", ""
}

// parseDirective handles @key: value header lines.
func parseDirective(hunt *Hunt, line string) error {
	parts := strings.SplitN(line, ":", 2)
	if len(parts) < 2 {
		return nil
	}
	key := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(parts[0]), "@"))
	value := strings.TrimSpace(parts[1])

	switch key {
	case "title":
		hunt.Title = value
	case "context":
		hunt.Context = value
	case "tags", "tag":
		if value != "" {
			for _, t := range strings.Split(value, ",") {
				hunt.Tags = append(hunt.Tags, strings.TrimSpace(t))
			}
		}
	case "data", "data_file", "datafile":
		hunt.DataFile = strings.Trim(value, "'\"")
	case "schedule":
		hunt.Schedule = value
	case "page":
		hunt.Page = strings.Trim(value, "'\"")
	case "url":
		// An address has no spaces, so one line may hold several.
		for _, u := range strings.Fields(value) {
			if u = strings.Trim(u, "'\","); u != "" {
				hunt.PageURLs = append(hunt.PageURLs, u)
			}
		}
	case "expect":
		hunt.PageExpect = append(hunt.PageExpect, quotedOrWhole(value)...)
	case "export", "exports":
		for _, e := range strings.Split(value, ",") {
			hunt.Exports = append(hunt.Exports, strings.TrimSpace(e))
		}
	case "var":
		// @var: {name} = value
		eqIdx := strings.Index(value, "=")
		if eqIdx < 0 {
			return nil
		}
		varName := strings.Trim(strings.TrimSpace(value[:eqIdx]), "{}")
		// A value the run gave is not replaced by the file's default.
		if _, given := hunt.RunVars[varName]; given {
			return nil
		}
		// A value may be built from variables declared above it. Resolved
		// here, once and in file order, rather than left for whichever order
		// a later substitution happened to visit the names in.
		varValue := expandBraces(strings.TrimSpace(value[eqIdx+1:]), hunt.Vars, nil)
		hunt.Vars[varName] = varValue
	case "script":
		// @script: {alias} = path
		eqIdx := strings.Index(value, "=")
		if eqIdx < 0 {
			return nil
		}
		alias := strings.Trim(strings.TrimSpace(value[:eqIdx]), "{}")
		path := strings.TrimSpace(value[eqIdx+1:])
		if hunt.ScriptAliases == nil {
			hunt.ScriptAliases = make(map[string]string)
		}
		hunt.ScriptAliases[alias] = path
	case "import":
		imp, err := parseImportLine(value)
		if err != nil {
			return err
		}
		hunt.Imports = append(hunt.Imports, imp)
	}
	return nil
}

// parseImportLine parses "@import: Login, Register from 'auth.hunt'" variants.
func parseImportLine(value string) (ImportSpec, error) {
	imp := ImportSpec{Aliases: map[string]string{}}
	// Pattern: <names> from '<file>'
	fromIdx := strings.LastIndex(strings.ToLower(value), " from ")
	if fromIdx < 0 {
		// Bare: @import: 'file.hunt'
		imp.Source = strings.Trim(strings.TrimSpace(value), "'\"")
		imp.Names = []string{"*"}
		return imp, nil
	}
	namesPart := strings.TrimSpace(value[:fromIdx])
	filePart := strings.Trim(strings.TrimSpace(value[fromIdx+6:]), "'\"")
	imp.Source = filePart

	for _, n := range strings.Split(namesPart, ",") {
		n = strings.TrimSpace(n)
		// Check for "OldName as NewName" alias syntax.
		asIdx := strings.Index(strings.ToLower(n), " as ")
		if asIdx >= 0 {
			orig := strings.TrimSpace(n[:asIdx])
			alias := strings.TrimSpace(n[asIdx+4:])
			imp.Names = append(imp.Names, orig)
			imp.Aliases[orig] = alias
		} else {
			imp.Names = append(imp.Names, n)
		}
	}
	return imp, nil
}

// applyVars writes the value of every @var: declared so far into s, in place
// of its {name} — except the lazy ones, which stay as placeholders for the
// runtime (see lazyVarNames).
func applyVars(hunt *Hunt, s string) string {
	if hunt.LazyVars["*"] {
		return s
	}
	return expandBraces(s, hunt.Vars, hunt.LazyVars)
}

// expandBraces replaces each {name} in s that vars defines and skip does not
// name. It reads s once, left to right: a value that itself contains {braces}
// is not expanded again, so the result does not depend on the order a map
// happens to be walked in.
func expandBraces(s string, vars map[string]string, skip map[string]bool) string {
	if len(vars) == 0 || !strings.Contains(s, "{") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '{' {
			if end := strings.IndexByte(s[i+1:], '}'); end >= 0 {
				name := s[i+1 : i+1+end]
				if val, ok := vars[name]; ok && !skip[name] {
					b.WriteString(val)
					i += end + 2
					continue
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// Places a hunt writes a variable: SET {x} = …, … into {x}, … to {x},
// FOR EACH {x} IN …, REPEAT … as {x}.
var (
	assignedBySet     = regexp.MustCompile(`(?i)^SET\s+\{([^{}]+)\}\s*=`)
	assignedByInto    = regexp.MustCompile(`(?i)\sinto\s+\{([^{}]+)\}\s*$`)
	assignedByCallTo  = regexp.MustCompile(`(?i)^CALL\s.*\sto\s+\{([^{}]+)\}\s*$`)
	assignedByRepeat  = regexp.MustCompile(`(?i)^REPEAT\s.*\sas\s+\{([^{}]+)\}\s*:?\s*$`)
	assignedByForEach = regexp.MustCompile(`(?i)^FOR\s+EACH\s+\{([^{}]+)\}\s+IN\s`)
	dataDirective     = regexp.MustCompile(`(?i)^@data(?:_?file)?\s*:\s*\S`)
)

// lazyVarNames decides which @var: declarations must not be written into the
// lines at parse time.
//
// Substituting at parse time is what lets `REPEAT {n} TIMES` know its count,
// but it also freezes the value: a line that says {count} after
// `SET {count} = 5` had already become the old value, and the SET itself had
// become `SET 0 = 5` — an assignment to a variable called "0". So a name the
// hunt assigns to anywhere stays a placeholder everywhere, and the runtime
// resolves it, starting from the declared value.
//
// A data-driven hunt keeps every name lazy, signalled by "*": a column of the
// data file is meant to override the @var: default of the same name, and the
// columns are not known until the file is read.
func lazyVarNames(lines []string) map[string]bool {
	lazy := map[string]bool{}
	for _, raw := range lines {
		line := stripListNumber(stripInlineComment(strings.TrimSpace(raw)))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if dataDirective.MatchString(line) {
			lazy["*"] = true
			continue
		}
		for _, re := range []*regexp.Regexp{assignedBySet, assignedByInto, assignedByCallTo, assignedByRepeat, assignedByForEach} {
			if m := re.FindStringSubmatch(line); m != nil {
				lazy[strings.TrimSpace(m[1])] = true
			}
		}
	}
	return lazy
}

// isConditionLine reports whether a line opens a block with a condition: IF,
// ELIF, ELSE IF or WHILE. The runtime reads a condition as written.
func isConditionLine(upper string) bool {
	for _, p := range []string{"IF ", "ELIF ", "ELSE IF ", "WHILE "} {
		if strings.HasPrefix(upper, p) {
			return true
		}
	}
	return false
}

// parseCommand parses a single DSL line at the given line number.
// This is the exported form used by tests.
func parseCommand(line string, _ int) (Command, error) {
	return parseCommandLine(line), nil
}

// parseCommandLine is the internal parser.
func parseCommandLine(line string) Command {
	cmd, _ := readCommandLine(line)
	return cmd
}

// readCommandLine is the command of a line, and the parts of the line that
// name something, for checkPhrases to read to their end.
func readCommandLine(line string) (cmd Command, said []phrase) {
	upper := strings.ToUpper(line)
	// For keyword tests that must not fire on words inside a quoted label.
	maskedUpper := strings.ToUpper(maskQuoted(line))
	fields := strings.Fields(strings.ToLower(line))
	firstWord := ""
	if len(fields) > 0 {
		firstWord = fields[0]
	}
	cmd = Command{Verb: firstWord}

	switch {
	// ── NAVIGATE ──────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "NAVIGATE TO ") || strings.HasPrefix(upper, "NAVIGATE "):
		cmd.Type = CmdNavigate
		raw := stripPrefix(line, "NAVIGATE TO ", "NAVIGATE ")
		cmd.URL = unquote(raw)

	// ── OPEN APP ──────────────────────────────────────────────────────────────
	// Desktop/Electron entry point. The app window is already attached at
	// launch (--executable-path / --cdp), so OPEN APP is a readiness
	// checkpoint on the current window rather than a launch step.
	case upper == "OPEN APP" || strings.HasPrefix(upper, "OPEN APP "):
		cmd.Type = CmdOpenApp

	// ── DOUBLE CLICK ──────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "DOUBLE CLICK "), strings.HasPrefix(upper, "DOUBLECLICK "):
		cmd.Type = CmdDoubleClick
		rest := stripPrefix(line, "DOUBLE CLICK ", "DOUBLECLICK ")
		cmd.Target, cmd.TypeHint, cmd.InteractionMode = parseTarget(targetPart(rest))
		cmd = parseQualifiers(cmd, rest)
		said = append(said, targetPhrase(rest))

	// ── RIGHT CLICK ───────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "RIGHT CLICK "), strings.HasPrefix(upper, "RIGHTCLICK "):
		cmd.Type = CmdRightClick
		rest := stripPrefix(line, "RIGHT CLICK ", "RIGHTCLICK ")
		cmd.Target, cmd.TypeHint, cmd.InteractionMode = parseTarget(targetPart(rest))
		cmd = parseQualifiers(cmd, rest)
		said = append(said, targetPhrase(rest))

	// ── CLICK ─────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "CLICK "):
		cmd.Type = CmdClick
		rest := stripPrefix(line, "CLICK ")
		cmd.Target, cmd.TypeHint, cmd.InteractionMode = parseTarget(targetPart(rest))
		cmd = parseQualifiers(cmd, rest)
		said = append(said, targetPhrase(rest))

	// ── FILL ──────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "FILL ") || strings.HasPrefix(upper, "FILL THE "):
		cmd.Type = CmdFill
		cmd.InteractionMode = ModeInput
		rest := stripPrefix(line, "FILL THE ", "FILL ")
		// "FILL 'Target' field with 'Value'", qualifiers before WITH or after
		// a quoted value. After an unquoted one everything is the value:
		// "with see you on Monday" is not ON Monday.
		head := rest
		withIdx := keywordIndex(rest, " WITH ")
		if withIdx >= 0 {
			head = rest[:withIdx]
		}
		cmd.Target = extractFirstQuoted(head)
		if cmd.Target == "" {
			cmd.Target, _, _ = parseTarget(head[:qualifierStart(head)])
		}
		cmd = parseQualifiers(cmd, head)
		name := phrase{text: head}
		if withIdx >= 0 {
			val := strings.TrimSpace(rest[withIdx+6:])
			if q, after, ok := splitLeadingQuoted(val); ok {
				cmd.Value = q
				cmd = parseQualifiers(cmd, " "+after)
				name = phrase{text: head + " " + after, cut: len(head)}
			} else {
				cmd.Value = unquote(val)
			}
		}
		said = append(said, name)

	// ── TYPE ──────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "TYPE "):
		cmd.Type = CmdType
		cmd.InteractionMode = ModeInput
		rest := stripPrefix(line, "TYPE ") + " " // so that an INTO at the end is one
		// "TYPE 'value' into the 'target' field"
		firstQ := extractFirstQuoted(rest)
		cmd.Value = firstQ
		intoIdx := keywordIndex(rest, " INTO ")
		if intoIdx >= 0 {
			tail := rest[intoIdx+len(" INTO"):]
			cmd.Target, _, _ = parseTarget(strings.TrimSpace(tail[:qualifierStart(tail)]))
			said = append(said, phrase{text: rest[:intoIdx], bare: bareNever}, phrase{text: tail})
		} else {
			said = append(said, phrase{text: rest, bare: bareNever})
		}
		cmd = parseQualifiers(cmd, rest)

	// ── SELECT ────────────────────────────────────────────────────────────────
	// CHOOSE is the other spelling the contract gives this verb.
	case strings.HasPrefix(upper, "SELECT "), strings.HasPrefix(upper, "CHOOSE "):
		cmd.Type = CmdSelect
		cmd.InteractionMode = ModeSelect
		rest := stripPrefix(line, "SELECT ", "CHOOSE ") + " "
		// "SELECT 'value' from the 'target' dropdown"
		firstQ := extractFirstQuoted(rest)
		cmd.Value = firstQ
		fromIdx := keywordIndex(rest, " FROM ")
		if fromIdx >= 0 {
			tail := rest[fromIdx+len(" FROM"):]
			cmd.Target, cmd.TypeHint, _ = parseTarget(strings.TrimSpace(tail[:qualifierStart(tail)]))
			said = append(said, phrase{text: rest[:fromIdx], bare: bareNever}, phrase{text: tail})
		} else {
			said = append(said, phrase{text: rest, bare: bareNever})
		}
		cmd = parseQualifiers(cmd, rest)

	// ── CHECK ─────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "CHECK "):
		cmd.Type = CmdCheck
		cmd.InteractionMode = ModeCheckbox
		rest := stripPrefix(line, "CHECK ")
		// "CHECK the checkbox for 'target'"
		forIdx := keywordIndex(rest, " FOR ")
		if forIdx >= 0 {
			tail := rest[forIdx+5:]
			cmd.Target = firstQuotedOr(tail[:qualifierStart(tail)])
			if extractFirstQuoted(tail[:qualifierStart(tail)]) != "" {
				said = append(said, phrase{text: rest})
			} else {
				said = append(said, phrase{text: rest[:forIdx], bare: bareElsewhere}, phrase{text: tail, bare: bareAll})
			}
		} else {
			cmd.Target, cmd.TypeHint, _ = parseTarget(rest)
			said = append(said, targetPhrase(rest))
		}
		cmd = parseQualifiers(cmd, rest)

	// ── UNCHECK ───────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "UNCHECK "):
		cmd.Type = CmdUncheck
		cmd.InteractionMode = ModeCheckbox
		rest := stripPrefix(line, "UNCHECK ")
		forIdx := keywordIndex(rest, " FOR ")
		if forIdx >= 0 {
			tail := rest[forIdx+5:]
			cmd.Target = firstQuotedOr(tail[:qualifierStart(tail)])
			if extractFirstQuoted(tail[:qualifierStart(tail)]) != "" {
				said = append(said, phrase{text: rest})
			} else {
				said = append(said, phrase{text: rest[:forIdx], bare: bareElsewhere}, phrase{text: tail, bare: bareAll})
			}
		} else {
			cmd.Target, cmd.TypeHint, _ = parseTarget(rest)
			said = append(said, targetPhrase(rest))
		}
		cmd = parseQualifiers(cmd, rest)

	// ── VERIFY VISUAL ─────────────────────────────────────────────────────────
	// Ahead of every other VERIFY form: each of them would take the element
	// name for text to look for, and pass or fail on something nobody asked.
	case strings.HasPrefix(upper, "VERIFY VISUAL "):
		cmd.Type = CmdVerifyVisual
		rest := stripPrefix(line, "VERIFY VISUAL ")
		cmd.Target, cmd.TypeHint, _ = parseTarget(targetPart(rest))
		cmd.InteractionMode = ModeNone
		cmd = parseQualifiers(cmd, rest)
		said = append(said, targetPhrase(rest))

	// ── VERIFY that the page is 'X' ──────────────────────────────────────────
	// Ahead of the text forms, which would look for the name as text.
	case reVerifyPage.MatchString(maskedUpper):
		cmd.Type = CmdVerifyPage
		cmd.VerifyNegated = reVerifyPage.FindStringSubmatch(maskedUpper)[1] != ""
		cmd.VerifyText = extractFirstQuoted(stripPrefix(line, "VERIFY "))

	// ── VERIFY FIELD (has text/value/placeholder) ─────────────────────────────
	// Must come BEFORE the general VERIFY cases.
	case strings.HasPrefix(upper, "VERIFY ") &&
		(strings.Contains(maskedUpper, " HAS TEXT ") ||
			strings.Contains(maskedUpper, " HAS VALUE ") ||
			strings.Contains(maskedUpper, " HAS PLACEHOLDER ")):
		cmd.Type = CmdVerifyField
		// VERIFY SOFTLY 'Email' has text 'x' is still soft: it was read as
		// the hard check, and its failure stopped the hunt.
		cmd.Soft = strings.HasPrefix(upper, "VERIFY SOFTLY ")
		rest := stripPrefix(line, "VERIFY SOFTLY ", "VERIFY ")
		// The target is what comes before HAS, quoted or not: the first
		// quoted text of the line was the expected value when the target was
		// written bare (VERIFY Email has value "a@b.com").
		restUp := strings.ToUpper(maskQuoted(rest))
		for _, kind := range []string{"PLACEHOLDER", "VALUE", "TEXT"} {
			hasKind := " HAS " + kind + " "
			hasIdx := strings.Index(restUp, hasKind)
			if hasIdx >= 0 {
				cmd.VerifyFieldKind = strings.ToLower(kind)
				after := strings.TrimSpace(rest[hasIdx+len(hasKind):])
				before := stripPrefix(strings.TrimSpace(rest[:hasIdx]), "THAT THE ", "THAT ", "THE ")
				cmd.Target = extractFirstQuoted(before)
				if cmd.Target == "" {
					cmd.Target, _, _ = parseTarget(before[:qualifierStart(before)])
				}
				// Qualifiers as FILL takes them: before HAS, or after a quoted
				// value. 'M-Track Solo' NEAR 'Точність такту' was all value,
				// and NEAR was on nothing.
				cmd = parseQualifiers(cmd, before)
				name := phrase{text: before}
				if q, tail, ok := splitLeadingQuoted(after); ok {
					cmd.Value = q
					cmd = parseQualifiers(cmd, " "+tail)
					name = phrase{text: before + " " + tail, cut: len(before)}
				} else {
					cmd.Value = unquote(after)
				}
				said = append(said, name)
				break
			}
		}

	// ── VERIFY SOFTLY ─────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "VERIFY SOFTLY "):
		cmd.Type = CmdVerifySoft
		rest := stripPrefix(line, "VERIFY SOFTLY ")
		cmd.VerifyText = extractVerifyText(rest, &cmd.VerifyNegated, &cmd.VerifyState)
		cmd = parseQualifiers(cmd, withoutState(rest))

	// ── VERIFY ────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "VERIFY "):
		rest := stripPrefix(line, "VERIFY ")
		cmd.VerifyText = extractVerifyText(rest, &cmd.VerifyNegated, &cmd.VerifyState)
		cmd = parseQualifiers(cmd, withoutState(rest))
		if cmd.VerifyState != "" {
			cmd.Type = CmdVerifyField
		} else {
			cmd.Type = CmdVerify
		}

	// ── EXTRACT ───────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "EXTRACT "):
		cmd.Type = CmdExtract
		cmd.InteractionMode = ModeNone
		rest := stripPrefix(line, "EXTRACT ")
		// "EXTRACT the 'Target' into {var}"
		rest = stripPrefix(rest, "THE ", "the ")
		head, where := rest, ""
		intoIdx := keywordIndex(rest, " INTO ")
		if intoIdx >= 0 {
			head = rest[:intoIdx]
			// NEAR, ON and INSIDE may stand after the variable too. They
			// became a part of its name, and {total} was never set.
			into := rest[intoIdx+len(" INTO"):]
			at := qualifierStart(into)
			where = into[at:]
			cmd.ExtractVar = strings.Trim(strings.Trim(into[:at], " \t.,;:!?"), "{}")
		}
		cmd.Target = firstQuotedOr(head[:qualifierStart(head)])
		cmd = parseQualifiers(cmd, head+where)
		said = append(said, phrase{text: head + where, cut: len(head), bare: bareAll})

	// ── SCROLL ────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "SCROLL "):
		cmd.Type = CmdScroll
		rest := stripPrefix(line, "SCROLL ")
		upR := strings.ToUpper(rest)
		if strings.HasPrefix(upR, "UP") {
			cmd.ScrollDirection = "up"
			rest = strings.TrimSpace(rest[2:])
		} else {
			cmd.ScrollDirection = "down"
			// Only DOWN is a direction to drop: SCROLL INSIDE 'Sidebar' lost
			// its INSIDE as the first word, and scrolled the window.
			if strings.HasPrefix(upR, "DOWN") {
				rest = strings.TrimSpace(rest[4:])
			}
		}
		insideIdx := keywordIndex(" "+rest, " INSIDE ")
		if insideIdx >= 0 {
			rawContainer := strings.TrimSpace(rest[insideIdx+7:])
			container := extractFirstQuoted(rawContainer)
			if container == "" {
				container = unquote(stripPrefix(rawContainer, "THE ", "the ", "the"))
			}
			cmd.ScrollContainer = container
		}

	// ── PRESS ─────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "PRESS "):
		cmd.Type = CmdPress
		rest := strings.TrimSpace(line[6:])
		// PRESS Key [N TIMES] [THEN Key [N TIMES]]… with ON 'Target' after
		// any key: the target is focused once, before the first.
		if onIdx := keywordIndex(rest, " ON "); onIdx >= 0 {
			end := len(rest)
			if i := keywordIndex(rest[onIdx:], " THEN "); i >= 0 {
				end = onIdx + i
			}
			target, times := strings.TrimSpace(rest[onIdx+4:end]), ""
			if m := reTimes.FindStringSubmatch(target); m != nil {
				target, times = m[1], " "+m[2]+" TIMES"
			}
			cmd.PressTarget, _, _ = parseTarget(targetPart(target))
			if cmd.PressTarget == "" {
				cmd.PressTarget = unquote(target)
			}
			cmd.Target = cmd.PressTarget
			cmd = parseQualifiers(cmd, target)
			cmd.Target = ""
			said = append(said, targetPhrase(target))
			rest = strings.TrimSpace(rest[:onIdx]) + times + rest[end:]
		}
		for rest != "" {
			part := rest
			if i := keywordIndex(rest, " THEN "); i >= 0 {
				part, rest = rest[:i], strings.TrimSpace(rest[i+len(" THEN "):])
			} else {
				rest = ""
			}
			press := KeyPress{Key: strings.TrimSpace(part)}
			if m := reTimes.FindStringSubmatch(press.Key); m != nil {
				press.Key, press.Times = m[1], m[2]
			}
			cmd.PressKeys = append(cmd.PressKeys, press)
		}
		cmd.PressKey = cmd.PressKeys[0].Key

	// ── WAIT FOR SELECTOR ─────────────────────────────────────────────────────
	//
	// Checked before the other WAIT FOR forms, which would otherwise swallow
	// it: the target here is a CSS selector, not a human label, so it takes a
	// different path through the runtime.
	case strings.HasPrefix(upper, "WAIT FOR SELECTOR "):
		cmd.Type = CmdWaitForSelector
		cmd.Selector = unquote(strings.TrimSpace(stripPrefix(line, "WAIT FOR SELECTOR ")))

	// ── WAIT FOR RESPONSE ─────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "WAIT FOR RESPONSE "):
		cmd.Type = CmdWaitForResponse
		cmd.WaitResponseURL = unquote(strings.TrimSpace(line[18:]))

	// ── WAIT FOR ──────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "WAIT FOR ") || strings.HasPrefix(upper, "WAIT UNTIL "):
		cmd.Type = CmdWaitFor
		rest := stripPrefix(line, "WAIT FOR ", "WAIT UNTIL ")
		// "WAIT FOR 'Element' to be visible/hidden/enabled/disappear…"
		firstQ := extractFirstQuoted(rest)
		cmd.Target = firstQ
		// Qualifiers before the state or after it. After it they were part of
		// the state's name, and before it they were on nothing.
		if at := keywordIndex(rest, " TO BE "); at >= 0 {
			state := rest[at+6:]
			end := qualifierStart(state)
			cmd.WaitForState = strings.ToLower(strings.TrimSpace(state[:end]))
			rest = rest[:at] + state[end:]
		} else if at := keywordIndex(rest, " TO DISAPPEAR"); at >= 0 {
			cmd.WaitForState = "disappear"
			rest = rest[:at] + rest[at+len(" TO DISAPPEAR"):]
		}
		cmd = parseQualifiers(cmd, rest)
		// 'X' disappears is no name of X: the wait was over at once.
		said = append(said, phrase{text: rest, bare: bareNever, strict: true})

	// ── WAIT N ────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "WAIT "):
		cmd.Type = CmdWait
		rest := strings.TrimSpace(line[5:])
		// Strip optional "SECONDS" suffix.
		rest = strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(rest), " SECONDS"), " SECOND")
		rest = strings.ToLower(rest)
		if waitFields := strings.Fields(rest); len(waitFields) > 0 {
			if n, err := strconv.ParseFloat(waitFields[0], 64); err == nil && IsWaitSeconds(n) {
				cmd.WaitSeconds = n
			} else {
				// Not a number yet, or not a number at all: the runtime finds
				// out which, instead of this being a wait of no time.
				cmd.WaitExpr = strings.Fields(strings.TrimSpace(line[5:]))[0]
			}
		}

	// ── HOVER ─────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "HOVER "):
		cmd.Type = CmdHover
		rest := stripPrefix(line, "HOVER OVER THE ", "HOVER OVER ", "HOVER THE ", "HOVER ")
		cmd.Target, cmd.TypeHint, cmd.InteractionMode = parseTarget(targetPart(rest))
		cmd = parseQualifiers(cmd, rest)
		said = append(said, targetPhrase(rest))

	// ── DRAG ──────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "DRAG "):
		cmd.Type = CmdDrag
		rest := stripPrefix(line, "DRAG THE ELEMENT ", "DRAG THE ", "DRAG ")
		// "DRAG '<source>' and drop it into '<target>'"
		andIdx := keywordIndex(rest, " AND ")
		if andIdx >= 0 {
			cmd.DragSource = unquote(strings.TrimSpace(rest[:andIdx]))
			intoIdx := keywordIndex(rest[andIdx:], " INTO ")
			if intoIdx >= 0 {
				cmd.DragTarget = unquote(strings.TrimSpace(rest[andIdx+intoIdx+6:]))
			}
		}

	// ── SET ───────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "SET "):
		cmd.Type = CmdSet
		rest := strings.TrimSpace(line[4:])
		eqIdx := strings.Index(rest, "=")
		if eqIdx >= 0 {
			cmd.SetVar = strings.Trim(strings.TrimSpace(rest[:eqIdx]), "{}")
			cmd.SetValue = unquote(strings.TrimSpace(rest[eqIdx+1:]))
		}

	// ── PRINT ─────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "PRINT "):
		cmd.Type = CmdPrint
		cmd.PrintText = unquote(strings.TrimSpace(line[6:]))

	// ── SCREENSHOT ────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "SCREENSHOT"):
		cmd.Type = CmdScreenshot
		cmd.ScreenshotName = unquote(strings.TrimSpace(line[len("SCREENSHOT"):]))

	// ── FULL SCAN / SCAN PAGE ─────────────────────────────────────────────────
	case upper == "FULL SCAN":
		cmd.Type = CmdFullScan

	case upper == "SCAN PAGE" || strings.HasPrefix(upper, "SCAN PAGE "):
		cmd.Type = CmdScanPage
		rest := strings.TrimSpace(stripPrefix(line, "SCAN PAGE"))
		// Optional `into {filename}` / `to {filename}`; without one the draft
		// goes to the console only.
		if idx := indexAnyFold(rest, " into ", " to ", "into ", "to "); idx >= 0 {
			name := rest[idx:]
			name = stripPrefix(name, " into ", " to ", "into ", "to ")
			cmd.ScanOutput = strings.Trim(strings.TrimSpace(name), "{}'\"")
		}

	// ── HIGHLIGHT ─────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "HIGHLIGHT "):
		cmd.Type = CmdHighlight
		rest := stripPrefix(line, "HIGHLIGHT THE ", "HIGHLIGHT ")
		cmd.Target, cmd.TypeHint, cmd.InteractionMode = parseTarget(targetPart(rest))
		cmd = parseQualifiers(cmd, rest)
		said = append(said, targetPhrase(rest))

	// ── UPLOAD FILE ───────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "UPLOAD ") || strings.HasPrefix(upper, "UPLOAD_FILE "):
		cmd.Type = CmdUploadFile
		rest := stripPrefix(line, "UPLOAD FILE ", "UPLOAD_FILE ", "UPLOAD ")
		toIdx := keywordIndex(rest, " TO ")
		if toIdx >= 0 {
			cmd.UploadFilePath = unquote(strings.TrimSpace(rest[:toIdx]))
			cmd.UploadFile = cmd.UploadFilePath
			tail := rest[toIdx+4:]
			cmd.Target, cmd.TypeHint, cmd.InteractionMode = parseTarget(strings.TrimSpace(tail[:qualifierStart(tail)]))
			cmd = parseQualifiers(cmd, tail)
			said = append(said, phrase{text: tail})
		} else {
			cmd.UploadFilePath = unquote(rest)
			cmd.UploadFile = cmd.UploadFilePath
		}

	// ── FOR EACH ──────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "FOR EACH "):
		cmd.Type = CmdForEach
		rest := stripPrefix(line, "FOR EACH ")
		inIdx := strings.Index(strings.ToUpper(rest), " IN ")
		if inIdx >= 0 {
			cmd.ForEachVar = strings.Trim(strings.TrimSpace(rest[:inIdx]), "{}")
			cmd.ForEachCollection = strings.Trim(strings.TrimSpace(strings.TrimSuffix(rest[inIdx+4:], ":")), "{}")
		}

	// ── WHILE ─────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "WHILE "):
		cmd.Type = CmdWhile
		rest := stripPrefix(line, "WHILE ")
		cmd.WhileCondition = strings.TrimSuffix(strings.TrimSpace(rest), ":")
		cmd.Condition = cmd.WhileCondition

	// ── REPEAT ────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "REPEAT "):
		cmd.Type = CmdRepeat
		rest := stripPrefix(line, "REPEAT ")
		cmd.RepeatVar = "i" // default
		// "REPEAT N TIMES:" or "REPEAT N TIME:", optionally "... as {var}:"
		fields := strings.Fields(rest)
		if len(fields) >= 1 {
			if n, err := strconv.Atoi(fields[0]); err == nil {
				cmd.RepeatCount = n
			} else {
				cmd.RepeatCountExpr = fields[0]
			}
		}
		for i := 1; i+1 < len(fields); i++ {
			if strings.EqualFold(fields[i], "as") {
				if name := strings.Trim(fields[i+1], "{}:"); name != "" {
					cmd.RepeatVar = name
				}
				break
			}
		}

	// ── IF ────────────────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "IF "):
		cmd.Type = CmdIf
		rest := stripPrefix(line, "IF ")
		cmd.IfCondition = strings.TrimSuffix(strings.TrimSpace(rest), ":")
		cmd.Condition = cmd.IfCondition

	// ── ELIF / ELSE IF ────────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "ELIF ") || strings.HasPrefix(upper, "ELSE IF "):
		cmd.Type = CmdElIf
		rest := stripPrefix(line, "ELSE IF ", "ELIF ")
		cmd.IfCondition = strings.TrimSuffix(strings.TrimSpace(rest), ":")
		cmd.Condition = cmd.IfCondition

	// ── ELSE ──────────────────────────────────────────────────────────────────
	case upper == "ELSE:" || upper == "ELSE":
		cmd.Type = CmdElse

	// ── END markers ───────────────────────────────────────────────────────────
	case upper == "END IF" || upper == "END IF:" || upper == "ENDIF":
		cmd.Type = CmdEndIf
	case upper == "END FOR" || upper == "END FOR:" || upper == "ENDFOR" || upper == "END EACH":
		cmd.Type = CmdEndFor
	case upper == "END WHILE" || upper == "END WHILE:" || upper == "ENDWHILE":
		cmd.Type = CmdEndWhile
	case upper == "END REPEAT" || upper == "END REPEAT:" || upper == "ENDREPEAT":
		cmd.Type = CmdEndRepeat

	// ── CALL GO / CALL PYTHON / CALL HOST ───────────────────────────────────
	//
	// One command with three spellings. The handler does not live in the
	// engine — it lives in whatever host registered it, which is Go when the
	// engine is embedded and Python when it is driven through the binding.
	// CALL PYTHON and CALL GO are kept as spellings of it; CALL HOST is the
	// language-neutral name, and what new scripts should say.
	case strings.HasPrefix(upper, "CALL GO "),
		strings.HasPrefix(upper, "CALL PYTHON "),
		strings.HasPrefix(upper, "CALL HOST "):
		cmd.Type = CmdCallGo
		prefix := "CALL GO "
		switch {
		case strings.HasPrefix(upper, "CALL PYTHON "):
			prefix = "CALL PYTHON "
		case strings.HasPrefix(upper, "CALL HOST "):
			prefix = "CALL HOST "
		}
		rest := strings.TrimSpace(stripPrefix(line, prefix))
		cmd.GoCallName, cmd.GoCallArgs, cmd.GoCallResultVar = parseCallGo(rest)

	// ── USE / CALL STEP ──────────────────────────────────────────────────────
	case strings.HasPrefix(upper, "USE ") || strings.HasPrefix(upper, "CALL ") || strings.HasPrefix(upper, "RUN STEP "):
		if strings.HasPrefix(upper, "USE ") {
			cmd.Type = CmdUse
			cmd.CallStepName = stripPrefix(line, "USE ")
		} else {
			cmd.Type = CmdCallStep
			cmd.CallStepName = stripPrefix(line, "RUN STEP ", "CALL ")
		}
		// A block's name may be quoted, as a label is: USE 'Login' looked
		// for a block named 'login' with its quotes.
		cmd.CallStepName = unquote(strings.TrimSpace(cmd.CallStepName))

	// ── DEBUGGING ─────────────────────────────────────────────────────────────
	// DEBUG is the name the contract lists; PAUSE is its alias.
	case upper == "PAUSE" || upper == "DEBUG":
		cmd.Type = CmdPause
	case upper == "DEBUG VARS":
		cmd.Type = CmdDebugVars

	// ── SWITCH TO TAB ─────────────────────────────────────────────────────────
	// "SWITCH TO TAB 2" by position, "SWITCH TO TAB 'Checkout'" by title or
	// URL. The position goes to Value, a quoted text to Target.
	case strings.HasPrefix(upper, "SWITCH TO TAB ") || strings.HasPrefix(upper, "SWITCH TAB "):
		cmd.Type = CmdSwitchTab
		rest := strings.TrimSpace(stripPrefix(line, "SWITCH TO TAB", "SWITCH TAB"))
		if q := extractFirstQuoted(rest); q != "" {
			cmd.Target = q
		} else {
			cmd.Value = rest
		}

	// ── MOCK GET/POST/PUT/PATCH/DELETE ────────────────────────────────────────
	case strings.HasPrefix(upper, "MOCK "):
		cmd.Type = CmdMock
		rest := strings.TrimSpace(stripPrefix(line, "MOCK "))
		cmd.MockMethod, cmd.MockPattern, cmd.MockFile = parseMock(rest)

	default:
		cmd.Type = CmdUnknown
	}

	return cmd, said
}

func parseCallGo(rest string) (name string, args []string, resultVar string) {
	tokens := splitShellTokens(rest)
	if len(tokens) == 0 {
		return "", nil, ""
	}

	name = tokens[0]
	args = append([]string(nil), tokens[1:]...)

	if len(args) >= 2 && strings.EqualFold(args[0], "with") {
		argsKeyword := strings.TrimSuffix(strings.ToLower(args[1]), ":")
		if argsKeyword == "args" {
			args = args[2:]
		}
	}

	if len(args) >= 2 {
		assignKeyword := strings.ToLower(args[len(args)-2])
		if (assignKeyword == "into" || assignKeyword == "to") && isVariableToken(args[len(args)-1]) {
			resultVar = strings.Trim(args[len(args)-1], "{}")
			args = args[:len(args)-2]
		}
	}

	return name, args, resultVar
}

// parseMock extracts method, URL pattern, and response file from a MOCK command.
// Syntax: MOCK GET "/api/users" with 'mocks/users.json'
func parseMock(s string) (method, pattern, file string) {
	fields := strings.Fields(s)
	if len(fields) < 1 {
		return "", "", ""
	}
	method = strings.ToUpper(fields[0])
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
		// ok
	default:
		return "", "", ""
	}
	// Remainder after method: "/api/users" with 'mocks/users.json'
	rest := strings.TrimSpace(s[len(fields[0]):])
	pattern = extractFirstQuoted(rest)
	if pattern == "" {
		return method, "", ""
	}
	// Find "with" keyword
	withIdx := keywordIndex(rest, " WITH ")
	if withIdx >= 0 {
		file = extractFirstQuoted(rest[withIdx+6:])
	}
	return method, pattern, file
}

// ── Target parsing helpers ─────────────────────────────────────────────────────

// parseTarget extracts the quoted label, type-hint, and interaction mode
// from a command tail like: "the 'Submit' button", "'Login' link", "on 'Save'".
var targetLeads = []string{"THE ", "ON THE ", "ON ", "FOR THE ", "FOR ", "OVER THE ", "OVER "}

func parseTarget(s string) (target, typeHint string, mode InteractionMode) {
	mode = ModeClickable
	upper := strings.ToUpper(s)

	// Strip leading "THE ", "ON THE ", "ON ", "FOR THE ", "FOR ".
	s = stripPrefix(s, targetLeads...)

	// Extract first quoted string.
	target = extractFirstQuoted(s)
	if target == "" {
		// Unquoted: take text up to a keyword.
		fields := strings.Fields(s)
		if len(fields) > 0 {
			target = fields[0]
		}
	}

	// Detect type-hint keyword.
	_ = upper
	hintsClickable := []string{"button", "link", "tab", "menuitem", "option", "element", "icon", "image"}
	hintsInput := []string{"field", "input", "textbox", "textarea", "text field", "search", "email", "password"}
	hintsSelect := []string{"dropdown", "select", "combobox", "listbox"}
	hintsCheckbox := []string{"checkbox", "radio", "toggle", "switch"}

	// Hints live outside the quotes: 'Radio stations' is a label that happens to
	// contain the word, not a request for a radio button.
	sLower := strings.ToLower(maskQuoted(s))
	// matchHint returns true when h appears as a whole word in sLower —
	// at the start, after a space, or at the very end.
	matchHint := func(h string) bool {
		return strings.HasPrefix(sLower, h+" ") ||
			strings.Contains(sLower, " "+h+" ") ||
			strings.HasSuffix(sLower, " "+h) ||
			sLower == h
	}
	// Checkbox/radio hints are checked first: phrases like "radio button" or
	// "toggle switch" must resolve to the stateful control, not the generic
	// "button"/"switch" clickable. CLICK commands still override mode to
	// ModeClickable at dispatch time — only the typeHint differs.
	for _, h := range hintsCheckbox {
		if matchHint(h) {
			typeHint = h
			mode = ModeCheckbox
			return
		}
	}
	for _, h := range hintsClickable {
		if matchHint(h) {
			typeHint = h
			mode = ModeClickable
			return
		}
	}
	for _, h := range hintsInput {
		if matchHint(h) {
			typeHint = h
			mode = ModeInput
			return
		}
	}
	for _, h := range hintsSelect {
		if matchHint(h) {
			typeHint = h
			mode = ModeSelect
			return
		}
	}
	return
}

// qualifierKeywords are the qualifiers an action can carry, outside quotes.
var qualifierKeywords = []string{" NEAR ", " ON ", " INSIDE "}

// qualifierStart is where the first qualifier of rest begins, outside quotes,
// or len(rest) when it has none: where a target or a value ends.
func qualifierStart(rest string) int {
	masked := strings.ToUpper(maskQuoted(rest))
	start := len(rest)
	for _, kw := range qualifierKeywords {
		if i := strings.Index(masked, kw); i >= 0 && i < start {
			start = i
		}
	}
	return start
}

// targetPart is the part of rest that names the target: what stands before
// the first qualifier. The type word after a qualifier's label is that
// label's: CLICK 'Edit' NEAR 'Newsletter' checkbox looked for a checkbox
// called Edit. A line whose first quoted text comes after such a word
// (CLICK the button ON THE 'Login' panel) is read whole.
func targetPart(rest string) string {
	head := rest[:qualifierStart(rest)]
	if extractFirstQuoted(head) == "" && extractFirstQuoted(rest) != "" {
		return rest
	}
	return head
}

// parseQualifiers extracts NEAR / ON <region> / INSIDE qualifiers from a rest
// string, in any order, each one's argument ending where the next begins.
// NEAR and ON took the rest of the line: NEAR 'Row 1' ON main anchored on
// "'Row 1' ON main", and NEAR 'Cancel' button kept its quotes and the word.
func parseQualifiers(cmd Command, rest string) Command {
	masked := strings.ToUpper(maskQuoted(rest))
	type found struct {
		kw string
		at int
	}
	var qs []found
	for _, kw := range qualifierKeywords {
		if i := strings.Index(masked, kw); i >= 0 {
			qs = append(qs, found{kw, i})
		}
	}
	for a := 1; a < len(qs); a++ {
		for b := a; b > 0 && qs[b].at < qs[b-1].at; b-- {
			qs[b], qs[b-1] = qs[b-1], qs[b]
		}
	}
	for k, q := range qs {
		end := len(rest)
		if k+1 < len(qs) {
			end = qs[k+1].at
		}
		arg := strings.TrimSpace(rest[q.at+len(q.kw) : end])
		switch q.kw {
		case " NEAR ":
			cmd.NearAnchor = firstQuotedOr(arg)
		case " ON ":
			region, before := strings.TrimRight(arg, " \t.,;:!?"), strings.TrimSpace(rest[:q.at])
			label := extractFirstQuoted(region)
			if label != "" && label == cmd.Target && before != "" && extractFirstQuoted(before) == "" {
				// CLICK the button ON THE 'Login' panel names its target there.
				continue
			}
			if label != "" && !strings.HasPrefix(strings.ToUpper(region), "THE ") {
				region = label
			}
			if !strings.EqualFold(region, "THE PAGE") {
				cmd.OnRegion = strings.ToLower(region)
			}
		case " INSIDE ":
			after := stripPrefix(arg, "THE ")
			withIdx := keywordIndex(after, " ROW WITH ")
			if withIdx >= 0 {
				cmd.InsideContainer, cmd.InsideKind = insideContainer(after[:withIdx])
				cmd.InsideRowText = unquote(strings.TrimSpace(after[withIdx+10:]))
			} else {
				withIdx = keywordIndex(after, " WITH ")
				if withIdx >= 0 {
					cmd.InsideContainer, cmd.InsideKind = insideContainer(after[:withIdx])
					cmd.InsideRowText = unquote(strings.TrimSpace(after[withIdx+6:]))
				} else {
					cmd.InsideContainer, cmd.InsideKind = insideContainer(after)
				}
			}
		}
	}
	return cmd
}

// firstQuotedOr is the first quoted text of s, or s itself, unquoted, when it
// quotes none.
func firstQuotedOr(s string) string {
	if q := extractFirstQuoted(s); q != "" {
		return q
	}
	return unquote(strings.TrimSpace(s))
}

// splitLeadingQuoted splits s, which starts with a quoted text, into that text
// and what follows it; ok is false when s does not start with one. An empty
// quote is a quoted text: FILL 'Email' with ” NEAR 'Billing' typed
// "' NEAR 'Billing" and had no NEAR.
func splitLeadingQuoted(s string) (q, after string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || (s[0] != '\'' && s[0] != '"') {
		return "", "", false
	}
	if len(s) >= 2 && s[1] == s[0] {
		return "", s[2:], true
	}
	q = extractFirstQuoted(s)
	end := 1 + len(q)
	if q == "" || end >= len(s) || s[1:end] != q || s[end] != s[0] {
		return "", "", false
	}
	return q, s[end+1:], true
}

// reTimes splits "ArrowDown 3 TIMES" into the key and the number, which may be
// a {variable}.
var reTimes = regexp.MustCompile(`(?i)^(.*\S)\s+(\d+|\{[^{}]*\})\s+TIMES?$`)

// reVerifyPage matches VERIFY [that] [the] page is [NOT] '…' on the line with
// its quoted text masked; the group is the NOT.
var reVerifyPage = regexp.MustCompile(`^VERIFY\s+(?:THAT\s+)?(?:THE\s+)?PAGE\s+IS\s+(NOT\s+)?['"]`)

// verifyStates are the states VERIFY reads off an element. Present is not one
// of them: it asks about the text of the page.
var verifyStates = []string{"checked", "unchecked", "visible", "hidden", "enabled", "disabled", "selected", "focused"}

// kindWords name the kind of thing a quoted text is.
const kindWords = `the|a|an|text|label|title|heading|message|button|link|tab|menuitem|option|element|icon|image|field|input|textbox|textarea|search|email|password|dropdown|select|combobox|listbox|checkbox|radio|toggle|switch`

// What a VERIFY may say around its quoted text, on the line with that text
// masked: a word for the kind of thing it is before or after it, IS or ARE
// [NOT] and a state, and qualifiers. Between the text and IS any word may
// name the thing ('Pro' plan is selected), but one that turns the sentence
// round or adds a second text to it.
var (
	reVerifyKind   = regexp.MustCompile(`(?i)^(?:\s*(?:` + kindWords + `)(?:\s|$))*`)
	reVerifyState  = regexp.MustCompile(`(?i)\s(?:is|are)(?:\s+not)?(?:\s+(\S+)|\s*$)`)
	reVerifyTurn   = regexp.MustCompile(`(?i)(?:^|\s)(?:no|not|never|nor|neither|cannot|and|or|but|\S*n['’]t)(?:\s|$)|['"]`)
	reVerifySecond = regexp.MustCompile(`(?i)\s(?:and|or|but|is|are)\s`)
	// NEAR, INSIDE or a row WITH an empty label.
	reVerifyNowhere = regexp.MustCompile(`(?i)\s(?:near|inside(?:\s+the)?|with)\s+(?:''|"")`)
)

// checkVerifyLine is the error of a VERIFY of text or of a state that says
// something the parser does not read. What it did not know it left out: a page
// that showed "Error" passed VERIFY that 'Error' does not exist, any page
// passed VERIFY that Nonsense is present, and 'Save' is highlighted asked
// whether "Save" was on the page.
func checkVerifyLine(line string) error {
	rest := stripPrefix(strings.TrimSpace(stripPrefix(line, "VERIFY SOFTLY ", "VERIFY ")), "THAT ")
	from, to := quotedSpan(rest)
	if to <= from {
		return fmt.Errorf("VERIFY needs the text it looks for in quotes: VERIFY that 'text' is present")
	}
	masked := maskQuoted(rest)
	unread := func(start, end int) error {
		return fmt.Errorf("VERIFY does not understand %q; it reads VERIFY that 'text' is [NOT] present, %s, with NEAR, ON or INSIDE after it, and VERIFY 'field' has text, value or placeholder 'text'",
			strings.TrimSpace(rest[start:end]), strings.Join(verifyStates, ", "))
	}
	before := masked[:from-1]
	if n := readLead(before); strings.TrimSpace(before[n:]) != "" {
		return unread(n, from-1)
	}

	at := to + 1 // past the closing quote
	kind, tail := masked[at:], ""
	state := reVerifyState.FindStringSubmatchIndex(masked[at:])
	present := true
	if state != nil {
		kind = masked[at : at+state[0]]
		word := ""
		if state[2] >= 0 {
			word = strings.TrimRight(rest[at+state[2]:at+state[3]], ".,;:!?")
			tail = masked[at+state[3]:]
		}
		present = strings.EqualFold(word, "present")
		if !present && !slices.Contains(verifyStates, strings.ToLower(word)) {
			return fmt.Errorf("VERIFY knows no state %q; the states are present, %s", word, strings.Join(verifyStates, ", "))
		}
	}
	// A qualifier may stand before IS as well as after the state.
	kindEnd := qualifierStart(kind)
	if state == nil {
		if n := readKinds(kind[:kindEnd]); strings.Trim(kind[n:kindEnd], " \t.,;:!?") != "" {
			return unread(at+n, len(rest))
		}
	} else if m := reVerifyTurn.FindStringIndex(kind[:kindEnd]); m != nil {
		return unread(at+m[0], at+kindEnd)
	} else if n := readName(kind[:kindEnd]); strings.Trim(kind[n:kindEnd], " \t.,;:!?") != "" {
		return unread(at+n, at+kindEnd)
	}
	for _, q := range []struct{ at, end int }{{at + kindEnd, at + len(kind)}, {len(rest) - len(tail), len(rest)}} {
		text := strings.TrimLeft(masked[q.at:q.end], " \t.,;:!?")
		start := q.end - len(text)
		if text != "" && qualifierStart(" "+text) != 0 {
			return unread(start, len(rest))
		}
		if m := reVerifySecond.FindStringIndex(text); m != nil {
			return unread(start+m[0], len(rest))
		}
	}
	if state != nil {
		masked = masked[:at+state[0]] + strings.Repeat(" ", len(rest)-len(tail)-at-state[0]) + tail
	}
	if from, to := unreadWords(masked, 0, readLead, readName); from < to {
		return unread(from, to)
	}
	where := withoutState(rest)
	if m := reVerifyNowhere.FindStringIndex(maskQuoted(where)); present && m != nil {
		return fmt.Errorf("VERIFY names nothing to look by: %q", strings.TrimSpace(where[m[0]:m[1]]))
	}
	return nil
}

// checkRegion is the error of a step whose ON names no region there is. It was
// taken for the whole page, which is what ON THE PAGE says: CLICK 'Save' ON
// main clicked whichever 'Save' ranked first.
func checkRegion(cmd Command) error {
	switch cmd.OnRegion {
	case "", "header", "footer":
		return nil
	}
	return fmt.Errorf("ON HEADER and ON FOOTER are the regions a step knows, not ON %s; INSIDE '…' names any other part of the page", cmd.OnRegion)
}

// checkScroll is the error of a SCROLL that says where in a way it does not
// read. NEAR, ON and a table's row were left out, and the whole page or the
// whole table scrolled.
func checkScroll(line string) error {
	where := parseQualifiers(Command{}, line)
	if keywordIndex(line, " NEAR ") >= 0 || where.OnRegion != "" || where.InsideRowText != "" {
		return fmt.Errorf("SCROLL moves the page, or the box that INSIDE '…' names; it takes no NEAR, ON or row")
	}
	line = strings.TrimRight(line, " \t.,;:!?")
	masked := maskQuoted(line)
	from := len(reScroll.FindString(masked))
	to := max(from, qualifierStart(masked))
	if from < to && strings.TrimSpace(masked[from:to]) != "" {
		return fmt.Errorf("the step does not read %q; SCROLL DOWN and SCROLL UP move the page by one screen, and INSIDE '…' the box it names", strings.TrimSpace(line[from:to]))
	}
	if from, to := unreadWords(masked, 0, func(s string) int { return len(s) }, readName); from < to {
		return fmt.Errorf("the step does not read %q", line[from:to])
	}
	return nil
}

// What a condition asks of a text or an element, and what makes it a
// comparison instead, on the condition with its quoted text masked.
var (
	reConditionAsks    = regexp.MustCompile(`(?i)(?:^|\s)(?:(?:is|are)(?:\s+not)?\s+present|(?:(?:does\s+|do\s+)?(?:not\s+)?|\S*n['’]t\s+)exists?)(?:[\s.,;:!?]|$)`)
	reConditionCompare = regexp.MustCompile(`(?i) (?:==|!=|contains) `)
	reConditionPage    = regexp.MustCompile(`(?i)^(?:the\s+)?page\s+is\s+(?:not\s+)?['"]`)
	reConditionJoin    = regexp.MustCompile(`(?i)\s(?:and|or|but)\s|&&|\|\||,\s*['"]`)
)

// secondQuestion is what a condition goes on to ask after its first question,
// "" when it asks one thing. It was not read: 'A' is present and 'B' is present
// held with no B, and {x} == 'a' and {y} == 'b' never did, for all that stands
// after the == was one value. A value without quotes may hold the words:
// {pair} == salt and pepper, {pair} == {x} and {y}.
func secondQuestion(cond string) string {
	masked := maskQuoted(cond)
	asks := reConditionAsks.FindAllStringIndex(masked, 2)
	op := reConditionCompare.FindStringIndex(masked)
	_, to := quotedSpan(cond)
	ofText := to > 0 && len(asks) > 0 && (op == nil || asks[0][0] < op[0])
	from := func(at int) string { return strings.Trim(cond[at:], " \t.,;:!?") }
	for _, join := range reConditionJoin.FindAllStringIndex(masked, -1) {
		if op == nil || join[0] < op[0] {
			if ofText && join[0] > to {
				return from(join[0])
			}
			continue
		}
		value, rest := strings.TrimSpace(masked[op[1]:join[0]]), masked[join[0]:]
		if strings.HasPrefix(value, "'") || strings.HasPrefix(value, `"`) || reConditionCompare.MatchString(rest) ||
			reConditionAsks.MatchString(rest) && strings.ContainsAny(rest, `'"`) ||
			reConditionPage.MatchString(strings.TrimSpace(masked[join[1]:])) {
			return from(join[0])
		}
	}
	if ofText && op == nil && len(asks) == 2 {
		return from(asks[0][1])
	}
	return ""
}

// What may stand around a quoted text, on the line with that text masked, in a
// condition and in an action: words for the kind of thing it is. More of them
// than a VERIFY takes: IF dialog 'Cookies' is present was read as if dialog
// were not there, rightly.
const moreKindWords = kindWords + `|menu|item|list|row|cell|column|table|card|section|form|dialog|modal|popup|window|panel|banner|paragraph|box|area|file|picker`

var (
	reConditionKind = regexp.MustCompile(`(?i)^(?:\s*(?:` + moreKindWords + `|\S*[{$]\S*)(?:\s|$))*`)
	reConditionTurn = regexp.MustCompile(`(?i)(?:^|\s)(?:no|not|never|cannot|without|\S*n['’]t)(?:\s|$)`)
	reKinds         = regexp.MustCompile(`(?i)^(?:\s*(?:` + moreKindWords + `)(?:[\s.,;:!?]+|$))*`)
	// Before the text of an action also what leads up to it: over the 'Menu',
	// the radio button for 'Card', the link called 'Terms'.
	reLead = regexp.MustCompile(`(?i)^(?:\s*(?:(?:text|value) of|` + moreKindWords + `|on|over|for|called|named|label+ed|titled|with|says|saying)(?:[\s.,;:!?]+|$))*`)
	// After it one word more may name the thing: the 'Pro' plan, INSIDE
	// 'Prices' widget. Not one that says how often, which, where or what else.
	reNameWord = regexp.MustCompile(`^\s*[\p{L}\p{M}][\p{L}\p{M}\p{N}-]*(?:[\s.,;:!?]+|$)`)
	reNoName   = regexp.MustCompile(`(?i)^\s*(?:no|not|never|cannot|without|is|are|as|it|if|when|until|unless|and|or|but|then|once|twice|thrice|again|now|here|there|first|second|third|last|next|previous|only|all|every|each|both|above|below|under|over|behind|beside|inside|outside|before|after|in|on|at|to|into|onto|from|of|by|with|for|near)(?:[\s.,;:!?]|$)`)
	// A NOT beside what is compared: not {x} == 'a', {x} is not == 'a' and
	// {x} == not 'a', whose sides are not text of their own.
	reNotOperand = regexp.MustCompile(`(?i)^(?:(not|no|never)\s+)?('[^']*'|"[^"]*"|\{[^{}]*\}|\$\w+)(?:\s+((?:(?:is|are|does|do)\s+)?(?:not|never)|\S*n['’]t))?$`)
	reDrag       = regexp.MustCompile(`(?i)^DRAG\s+(?:THE\s+ELEMENT\s+|THE\s+)?(.+?)\s+AND\s+DROP(?:\s+IT)?\s+INTO\s+(.+)$`)
	reScroll     = regexp.MustCompile(`(?i)^SCROLL(?:\s+(?:UP|DOWN)(?:\s+(?:THE\s+)?(?:PAGE|WINDOW))?(?:\s|$))?`)
	reNotValue   = regexp.MustCompile(`(?i)^(not)\s+(?:'[^']*'|"[^"]*")$`)
)

// readKinds, readLead and readName are how much of s, from its start, is words
// that may stand beside a quoted text.
func readKinds(s string) int { return len(reKinds.FindString(s)) }
func readLead(s string) int  { return len(reLead.FindString(s)) }
func readName(s string) int {
	n := readKinds(s)
	word := reNameWord.FindString(s[n:])
	if word == "" || reNoName.MatchString(s[n:]) {
		return n
	}
	if end := n + len(word); end+readKinds(s[end:]) == len(s) {
		return len(s)
	}
	return n
}

// phrase is a part of a line that names something: the thing, and with NEAR,
// ON and INSIDE its place.
type phrase struct {
	text   string
	cut    int  // where something else stood in it, the value of a FILL, or 0
	bare   int  // what its name is when it has no quotes
	strict bool // no word but a kind may follow the name
}

const (
	bareWord      = iota // its first word
	bareAll              // all of it
	bareElsewhere        // nothing: what is named stands in the place, the button ON THE 'Login' panel
	bareNever            // nothing: it has to stand in quotes
)

// targetPhrase is the phrase of an action that is all target, as targetPart
// and parseTarget read it.
func targetPhrase(rest string) phrase {
	if extractFirstQuoted(rest[:qualifierStart(rest)]) == "" && extractFirstQuoted(rest) != "" {
		return phrase{text: rest, bare: bareElsewhere}
	}
	return phrase{text: rest}
}

// checkPhrases is the error of an action with words that it does not read. They
// were left out: CLICK 'Remove' in the footer clicked one in the page, CLICK
// Sign in looked for "Sign" and found 'Sign up', and the second 'Edit' was the
// first.
func checkPhrases(said []phrase) error {
	for _, p := range said {
		text := strings.TrimRight(p.text, " \t.,;:!?")
		masked := maskQuoted(text)
		head := masked[:qualifierStart(masked)]
		if _, end := quotedSpan(head); end == 0 {
			from, to, hint := 0, len(head), ""
			switch p.bare {
			case bareAll:
				to = 0
			case bareElsewhere:
				from = readLead(head)
				hint = ": a name stands in quotes"
			case bareNever:
				hint = ": the text stands in quotes"
			default:
				name := strings.TrimLeft(stripPrefix(strings.TrimLeft(head, " "), targetLeads...), " ")
				from = len(head) - len(name) + len(name[:strings.IndexAny(name+" ", " \t")])
				from += readKinds(head[from:])
				hint = ": a name of more than one word stands in quotes"
			}
			if unread := strings.Trim(text[from:to], " \t.,;:!?"); unread != "" {
				if p.bare == bareWord {
					unread = strings.Fields(unread)[0]
				}
				return fmt.Errorf("the step does not read %q%s", unread, hint)
			}
		}
		after := readName
		if p.strict {
			after = readKinds
		}
		if from, to := unreadWords(masked, p.cut, readLead, after); from < to {
			hint := "it does one thing to what it names in quotes, and NEAR, ON HEADER, ON FOOTER or INSIDE says where that is"
			if p.strict {
				hint = "it waits for 'text' to be visible, hidden, enabled or disabled, or to disappear, and NEAR, ON HEADER, ON FOOTER or INSIDE says where that is"
			}
			return fmt.Errorf("the step does not read %q; %s", text[from:to], hint)
		}
	}
	return nil
}

// checkField is the error of a TYPE or a SELECT that names no field. They took
// one themselves: TYPE 'x' typed into whichever field ranked first.
func checkField(cmd Command) error {
	if strings.TrimSpace(unquote(cmd.Target)) != "" {
		return nil
	}
	switch cmd.Type {
	case CmdType:
		return fmt.Errorf("TYPE names no field: write TYPE %s into 'Email'", Quote(cmd.Value))
	case CmdSelect:
		return fmt.Errorf("SELECT names no list: write SELECT %s from 'Country'", Quote(cmd.Value))
	}
	return nil
}

// checkDrag is the error of a DRAG that does not name both its ends in full.
// DRAG 'A' to 'B' named neither, and dragged whatever ranked first.
func checkDrag(line string) error {
	masked := maskQuoted(line)
	if m := reDrag.FindStringSubmatch(masked); m != nil {
		whole := true
		for _, end := range m[1:] {
			end = strings.TrimRight(end, " \t.,;:!?")
			whole = whole && (!strings.ContainsAny(end, `'"`) || unquote(end) != end && !strings.ContainsAny(unquote(end), `'"`))
		}
		if whole {
			return nil
		}
	}
	return fmt.Errorf("DRAG reads DRAG 'one thing' and drop it into 'another', and no other words")
}

// checkComparison is the error of a comparison with words that are no part of
// what it compares: a NOT, which was taken for text, so {x} not contains 'a'
// held when x had an a; and a question about the page with an operator after
// it, 'A' is present == true, which compared the question itself.
func checkComparison(cond, masked string, op []int) error {
	_, to := quotedSpan(cond)
	if ask := reConditionAsks.FindStringIndex(masked); ask != nil && to > 0 && to < ask[0] && ask[0] < op[0] {
		return fmt.Errorf("a condition does not read %q: %s is asked by itself", strings.TrimSpace(cond[op[0]:]), strings.TrimSpace(cond[:op[0]]))
	}
	left, right := strings.TrimSpace(cond[:op[0]]), strings.TrimRight(strings.TrimSpace(cond[op[1]:]), " \t.,;:!?")
	unread, value := "", right
	if m := reNotOperand.FindStringSubmatchIndex(maskQuoted(left)); m != nil && (m[2] >= 0) != (m[6] >= 0) {
		if m[2] >= 0 {
			unread = left[m[2]:m[3]]
		} else {
			unread = left[m[6]:m[7]]
		}
		left = left[m[4]:m[5]]
	} else if m := reNotValue.FindStringSubmatchIndex(maskQuoted(right)); m != nil {
		unread, value = right[:m[3]], strings.TrimSpace(right[m[3]:])
	}
	if unread == "" {
		return nil // what a variable is compared with is free text
	}
	hint := "put what is for the opposite under ELSE"
	switch strings.TrimSpace(masked[op[0]:op[1]]) {
	case "==":
		hint = fmt.Sprintf("for the opposite write %s != %s", left, value)
	case "!=":
		hint = fmt.Sprintf("for the opposite write %s == %s", left, value)
	}
	return fmt.Errorf("a condition does not read %q; %s", unread, hint)
}

// unreadInCondition is where a question about the page says what the engine
// does not read, from and to equal when it reads all of it: a word for the
// kind of thing, the quoted text, what is asked and the place. The rest was
// left out: not 'A' exists held when A was there, and 'A' is present in the
// basket wherever A was.
func unreadInCondition(masked string, ask []int) (from, to int) {
	cut := 0
	if ask != nil {
		masked, cut = masked[:ask[0]]+strings.Repeat(" ", ask[1]-ask[0])+masked[ask[1]:], ask[0]
	}
	kinds := func(s string) int { return len(reConditionKind.FindString(s)) }
	return unreadWords(masked, cut, kinds, kinds)
}

// unreadWords is where a text with its quotes masked has words beside its first
// quoted text that before and after do not read, or beside the label of a place.
// cut is where something was taken out of it, and what is found ends there.
func unreadWords(masked string, cut int, before, after func(string) int) (from, to int) {
	// rest is the first of what reads leaves of masked[from:to].
	rest := func(from, to int, reads func(string) int) (int, int) {
		from += reads(masked[from:to])
		text := strings.TrimLeft(masked[from:to], " \t.,;:!?")
		from = to - len(text)
		if from < cut && cut < to {
			to = cut
		}
		return from, from + len(strings.TrimRight(masked[from:to], " \t.,;:!?"))
	}
	the := func(s string) int { return len(s) - len(stripPrefix(strings.TrimLeft(s, " "), "THE ")) }
	none := func(string) int { return 0 }
	// around reads the words on both sides of the first quoted text.
	around := func(from, to int, before, after func(string) int) (int, int) {
		open, end := quotedSpan(masked[from:to])
		if end == 0 {
			return 0, 0 // free text: NEAR Bob
		}
		if a, b := rest(from, from+open-1, before); a < b {
			return a, b
		}
		return rest(from+end+1, to, after)
	}

	at := qualifierStart(masked)
	if a, b := around(0, at, before, after); a < b {
		return a, b
	}
	seen := map[string]bool{}
	for at < len(masked) {
		kw := ""
		for _, q := range qualifierKeywords {
			if len(masked)-at >= len(q) && strings.EqualFold(masked[at:at+len(q)], q) {
				kw = q
			}
		}
		from := at + len(kw)
		to := from + qualifierStart(masked[from:])
		if seen[kw] {
			return at + 1, to // NEAR 'B' NEAR 'C': the first is the place
		}
		seen[kw], at = true, to
		row := -1
		if kw == " INSIDE " {
			row = keywordIndex(masked[from:to], " WITH ")
		}
		if row >= 0 {
			with := from + row + len(" WITH ")
			if a, b := around(with, to, none, none); a < b {
				return a, b
			}
			to = from + row
			if n := len(masked[from:to]) - len(" ROW"); n >= 0 && strings.EqualFold(masked[from+n:to], " ROW") {
				to = from + n
			}
		}
		lead := the
		if kw == " NEAR " {
			lead = readLead
		}
		if a, b := around(from, to, lead, readName); a < b {
			return a, b
		}
	}
	return 0, 0
}

// checkQuestion is the error of a question about the page that is not read
// whole.
func checkQuestion(cond, masked string) error {
	ask := reConditionAsks.FindStringIndex(masked)
	from, to := unreadInCondition(masked, ask)
	if from == to {
		return nil
	}
	unread := cond[from:to]
	what, negated := ConditionAsks(cond)
	open, end := quotedSpan(cond)
	if ask != nil && !negated && reConditionTurn.MatchString(masked[from:to]) {
		var named []string
		for _, word := range strings.Fields(cond[:open-1]) {
			if reConditionKind.FindString(word) != "" {
				named = append(named, word)
			}
		}
		named = append(named, cond[open-1:end+1], map[string]string{"exists": "not exists", "present": "is NOT present"}[what])
		return fmt.Errorf("a condition does not read %q; for the opposite write %s", unread, strings.Join(named, " "))
	}
	return fmt.Errorf("a condition does not read %q; it asks 'text' is [NOT] present or button 'name' [not] exists, with NEAR, ON or INSIDE for the place", unread)
}

// ConditionAsks is what a condition asks about the page, "exists" or
// "present", and whether for its absence; "" when it asks neither. The words
// were looked for one by one, and doesn’t exist, with a printed apostrophe, was
// exists.
func ConditionAsks(cond string) (what string, negated bool) {
	ask := strings.ToLower(reConditionAsks.FindString(maskQuoted(cond)))
	switch {
	case strings.Contains(ask, "exist"):
		what = "exists"
	case ask != "":
		what = "present"
	}
	return what, reConditionTurn.MatchString(ask)
}

// checkPageIs is the error of a VERIFY or a condition that the page is one,
// with anything after its name. It was not read: the page is 'Basket' NEAR
// 'Nobody', and 'Basket' and 'Zed' is present, held wherever Basket was open.
func checkPageIs(s string) error {
	_, to := quotedSpan(s)
	if to == 0 {
		return nil // no name; the step says so
	}
	if after := strings.Trim(s[to+1:], " \t.,;:!?"); after != "" {
		return fmt.Errorf("the page is '…' ends at the name and does not read %q; ask anything else in a line of its own", after)
	}
	return nil
}

// ConditionWhere is where a condition that asks for a text or an element, 'X'
// is [not] present or 'X' [not] exists, looks: its NEAR, ON and INSIDE, before
// or after what it asks.
func ConditionWhere(cond string) Command {
	target := extractFirstQuoted(cond)
	if m := reConditionAsks.FindStringIndex(maskQuoted(cond)); m != nil {
		cond = cond[:m[0]] + " " + cond[m[1]:]
	}
	where := parseQualifiers(Command{Target: target}, strings.TrimRight(cond, " \t.,;:!?"))
	where.Target = ""
	return where
}

// checkCondition is the error of an IF, ELIF or WHILE that says where to look
// and names no such place, or nothing to look for there.
func checkCondition(cond string) error {
	masked := maskQuoted(cond)
	if reConditionPage.MatchString(masked) {
		return checkPageIs(cond)
	}
	if second := secondQuestion(cond); second != "" {
		return fmt.Errorf("a condition asks one thing and does not read %q; ask it in an IF of its own", second)
	}
	if op := reConditionCompare.FindStringIndex(masked); op != nil {
		return checkComparison(cond, masked, op)
	}
	if m := reVerifyNowhere.FindStringIndex(masked); m != nil {
		return fmt.Errorf("the condition names nothing to look by: %q", strings.TrimSpace(cond[m[0]:m[1]]))
	}
	where := ConditionWhere(cond)
	if (where.NearAnchor != "" || where.InsideContainer != "") && extractFirstQuoted(cond[:qualifierStart(cond)]) == "" {
		return fmt.Errorf("the condition needs the text it looks for in quotes before NEAR, ON or INSIDE: %q", cond)
	}
	if err := checkRegion(where); err != nil {
		return err
	}
	return checkQuestion(cond, masked)
}

// withoutState is a VERIFY without its IS [NOT] and state, and without the full
// stop a sentence may end with: what is left are its text and its qualifiers.
// The state may stand after them, and 'X' ON HEADER is present looked ON
// "header is present".
func withoutState(rest string) string {
	if m := reVerifyState.FindStringIndex(maskQuoted(rest)); m != nil {
		rest = rest[:m[0]] + rest[m[1]:]
	}
	return strings.TrimRight(rest, " \t.,;:!?")
}

// extractVerifyText parses "that 'X' is [NOT] present/checked/visible/…".
func extractVerifyText(rest string, negated *bool, state *string) string {
	rest = stripPrefix(rest, "THAT ", "that ")
	q := extractFirstQuoted(rest)
	upper := strings.Join(strings.Fields(strings.ToUpper(maskQuoted(rest))), " ")
	if strings.Contains(upper, " IS NOT ") || strings.Contains(upper, " ARE NOT ") {
		*negated = true
	}
	for _, st := range append([]string{"disappear"}, verifyStates...) {
		stateToken := strings.ToUpper(st)
		if strings.Contains(upper, " IS "+stateToken) ||
			strings.Contains(upper, " IS NOT "+stateToken) ||
			strings.Contains(upper, " ARE "+stateToken) ||
			strings.Contains(upper, " ARE NOT "+stateToken) ||
			strings.Contains(upper, " TO "+strings.ToUpper(st)) {
			*state = st
			break
		}
	}
	return q
}

// rewriteScriptAlias rewrites CALL GO commands that use a @script: alias
// to their full dotted path. It handles both {alias} and {alias}.func forms.
func rewriteScriptAlias(cmd *Command, aliases map[string]string) {
	if cmd.Type != CmdCallGo || len(aliases) == 0 {
		return
	}
	name := cmd.GoCallName
	if !strings.HasPrefix(name, "{") {
		return
	}
	closeIdx := strings.Index(name, "}")
	if closeIdx < 0 {
		return
	}
	alias := name[1:closeIdx]
	rest := name[closeIdx+1:]
	if path, ok := aliases[alias]; ok {
		cmd.GoCallName = path + rest
	}
}

// ── String utilities ───────────────────────────────────────────────────────────

// stripPrefix removes the first matching prefix (case-insensitive) from s.
func stripPrefix(s string, prefixes ...string) string {
	upper := strings.ToUpper(s)
	for _, p := range prefixes {
		if strings.HasPrefix(upper, strings.ToUpper(p)) {
			return s[len(p):]
		}
	}
	return s
}

// unquote removes surrounding single or double quotes from s.
// insideContainer splits what INSIDE names into the container's label and the
// kind of container written after it: 'Share the post' dialog is the label
// "Share the post" and the kind "dialog". Taken whole, as unquote took it,
// the quotes and the kind were part of the label, and INSIDE failed with
// "inside container not found" on every container written that way.
func insideContainer(s string) (label, kind string) {
	if q, after, ok := splitLeadingQuoted(s); ok {
		return q, strings.ToLower(strings.TrimSpace(after))
	}
	return unquote(strings.TrimSpace(s)), ""
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') ||
			(s[0] == '"' && s[len(s)-1] == '"') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// extractFirstQuoted returns the content of the first single- or double-quoted
// substring in s, or empty string if none.
//
// Quotes are found by the rule maskQuoted uses: an opening quote has no letter
// or digit before it, and a closing one none after it. So the apostrophe in
// 'It's Only the Himalayas' is part of the label. Taking the first quote
// character as the end made the target 'It', which matched the link
// "Spirituality" — CLICK passed on the wrong page, and VERIFY that 'It's …'
// checked for "It" and passed on almost any page.
func extractFirstQuoted(s string) string {
	from, to := quotedSpan(s)
	return s[from:to]
}

// quotedSpan is where the first quoted text of s begins and ends, without its
// quotes; both are 0 when there is none.
func quotedSpan(s string) (from, to int) {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		q := b[i]
		if q != '\'' && q != '"' {
			continue
		}
		if i > 0 && isWordByte(b[i-1]) {
			continue
		}
		for j := i + 1; j < len(b); j++ {
			if b[j] == q && (j+1 == len(b) || !isWordByte(b[j+1])) {
				return i + 1, j
			}
		}
		return 0, 0
	}
	return 0, 0
}

func splitShellTokens(s string) []string {
	var tokens []string
	var current strings.Builder
	var quote rune

	flush := func() {
		if current.Len() == 0 {
			return
		}
		tokens = append(tokens, current.String())
		current.Reset()
	}

	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			current.WriteRune(r)
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return tokens
}

func isVariableToken(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) >= 3 && strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")
}

// indexAnyFold returns the index of the earliest of subs in s, case-insensitively,
// or -1 when none appear.
func indexAnyFold(s string, subs ...string) int {
	lower := strings.ToLower(s)
	best := -1
	for _, sub := range subs {
		if i := strings.Index(lower, strings.ToLower(sub)); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

// maskQuoted returns s with the contents of every quoted span overwritten by
// underscores, byte for byte, so an index found in the result is valid in s.
//
// The grammar is keyword matching, and a label is free text: 'Pay with card',
// 'Stores near me' and 'Sign up for news' all contain a word some verb splits
// on. Searching the masked copy keeps those words where they belong.
//
// A quote opens only at the start of a word and closes only at the end of one,
// which is what lets an apostrophe sit inside a label ('Don't show again')
// without ending it early. A quote that never closes masks nothing.
func maskQuoted(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		q := b[i]
		if q != '\'' && q != '"' {
			continue
		}
		if i > 0 && isWordByte(b[i-1]) {
			continue
		}
		end := -1
		for j := i + 1; j < len(b); j++ {
			if b[j] == q && (j+1 == len(b) || !isWordByte(b[j+1])) {
				end = j
				break
			}
		}
		if end < 0 {
			continue
		}
		for j := i + 1; j < end; j++ {
			b[j] = '_'
		}
		i = end
	}
	return string(b)
}

// isWordByte reports whether c continues a word. Bytes of a multi-byte
// character count, so an apostrophe inside "п'ять" is inside a word too.
func isWordByte(c byte) bool {
	return c == '_' || c >= 0x80 ||
		(c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// keywordIndex finds an upper-case keyword in s, skipping quoted text.
func keywordIndex(s, keyword string) int {
	return strings.Index(strings.ToUpper(maskQuoted(s)), keyword)
}

// stripInlineComment drops a trailing "# comment". Only a '#' that stands
// alone — whitespace before it and after it — and sits outside quotes
// counts, so URL fragments, CSS ids and colours are left intact. A '#' that
// ends the line with nothing after it is not a comment either: it is the key
// in `PRESS #`, which used to be stripped and leave a step that parsed as
// nothing.
func stripInlineComment(line string) string {
	masked := maskQuoted(line)
	start := 1
	// The key of PRESS # stands alone too; it is never the comment.
	if up := strings.ToUpper(line); strings.HasPrefix(up, "PRESS # ") || up == "PRESS #" {
		start = len("PRESS #")
	}
	for i := start; i < len(masked); i++ {
		if masked[i] != '#' || (masked[i-1] != ' ' && masked[i-1] != '\t') {
			continue
		}
		if i+1 < len(masked) && (masked[i+1] == ' ' || masked[i+1] == '\t') {
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

// stripListNumber removes the optional "1. " a line may be numbered with.
func stripListNumber(line string) string {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) || line[i] != '.' || (line[i+1] != ' ' && line[i+1] != '\t') {
		return line
	}
	return strings.TrimSpace(line[i+1:])
}

// isStepHeader reports whether a line is a STEP label rather than a command.
//
// A line that begins with STEP always is. Anything else that merely mentions
// "STEP " is one only when it is not a command in its own right — otherwise
// `USE Checkout step two` or `PRINT next step done` would be swallowed as a
// label and silently never run.
func isStepHeader(line, upper string) bool {
	if upper == "STEP" || strings.HasPrefix(upper, "STEP ") || strings.HasPrefix(upper, "STEP:") {
		return true
	}
	if !strings.Contains(upper, "STEP ") || strings.ContainsAny(upper, "'\"") {
		return false
	}
	return parseCommandLine(line).Type == CmdUnknown
}

// MaskQuoted is maskQuoted for callers outside the parser: s with the contents
// of every quoted span overwritten, so a keyword search cannot match inside a
// label.
func MaskQuoted(s string) string { return maskQuoted(s) }

// IsWaitSeconds reports whether n is a time WAIT can wait: not negative, and
// neither NaN nor infinite, which ParseFloat reads too — WAIT inf never ended.
func IsWaitSeconds(n float64) bool { return n >= 0 && n <= 1e9 }

// Quote writes s as a quoted text that the parser reads back as s: in single
// quotes, or in double quotes when an apostrophe in s would end a
// single-quoted one — a text ending in an apostrophe, single-quoted, was read
// back without it. Text with both kinds of such quote cannot be written
// either way, and is single-quoted.
func Quote(s string) string {
	for _, q := range []string{"'", `"`} {
		if quoted := q + s + q; extractFirstQuoted(quoted) == s {
			return quoted
		}
	}
	return "'" + s + "'"
}

// FirstQuoted returns the contents of the first quoted span in s — single or
// double quotes, an apostrophe inside a word not ending it — or "" when there
// is none.
func FirstQuoted(s string) string {
	masked := maskQuoted(s)
	for i := 0; i < len(masked); i++ {
		if q := masked[i]; (q == '\'' || q == '"') && (i == 0 || !isWordByte(masked[i-1])) {
			for j := i + 1; j < len(masked); j++ {
				if masked[j] == q && (j+1 == len(masked) || !isWordByte(masked[j+1])) {
					return s[i+1 : j]
				}
			}
		}
	}
	return ""
}
