// Manul Browser driver — CLI entry point.
//
// Usage:
//
//	manul <hunt-file>                 run a single hunt file
//	manul <directory>                 run all .hunt files in the directory
//	manul .                           run all .hunt files in the current directory
//	manul run <hunt-file> [flags]     explicit run subcommand (same as above)
//	manul run-step '<DSL command>'    execute a single DSL command
//
// Examples:
//
//	manul examples/saucedemo.hunt
//	manul examples/saucedemo.hunt --headless
//	manul examples/
//	manul .
//	manul run examples/saucedemo.hunt --cdp http://127.0.0.1:9222
//	manul run-step "Click the 'Login' button" --cdp http://127.0.0.1:9222
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/alexbeatnik/manul-browser/core/pkg/agent"
	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/daemon"
	"github.com/alexbeatnik/manul-browser/core/pkg/data"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/hooks"
	"github.com/alexbeatnik/manul-browser/core/pkg/lifecycle"
	"github.com/alexbeatnik/manul-browser/core/pkg/pages"
	"github.com/alexbeatnik/manul-browser/core/pkg/record"
	"github.com/alexbeatnik/manul-browser/core/pkg/report"
	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
	"github.com/alexbeatnik/manul-browser/core/pkg/scan"
	"github.com/alexbeatnik/manul-browser/core/pkg/serve"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
	"github.com/alexbeatnik/manul-browser/core/pkg/worker"
)

// version is the single source of truth for the engine version. Reported by
// `manul --version` and emitted in the agent schema, so it is kept WITHOUT a
// `v` prefix to match the contracts (contracts/*.md `"version": "0.2.4"`). The
// git module tag adds the prefix Go requires (`go get ...@v0.2.4`). Bump this
// together with the tag.
const version = "0.2.4"

// afterAllTimeout bounds the after-all hooks of a run that was interrupted
// or has finished: they run whatever happened, but not for ever.
const afterAllTimeout = time.Minute

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	firstArg := os.Args[1]

	if firstArg == "--version" || firstArg == "-version" || firstArg == "-v" {
		fmt.Printf("manul %s\n", version)
		os.Stdout.Sync()
		return
	}

	// If the first arg is a flag (starts with -), or it's a known target-like string,
	// treat the whole execution as an implicit "run".
	if isImplicitRun(firstArg) {
		if err := cmdRun(os.Args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	switch firstArg {
	case "run":
		if err := cmdRun(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "run-step":
		if err := cmdRunStep(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "read":
		if err := cmdRead(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "read-text":
		if err := cmdReadText(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "map":
		if err := cmdMap(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "schema":
		if err := cmdSchema(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "serve":
		if err := cmdServe(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "mcp":
		// The MCP server is a program of its own, so that a policy can allow
		// one and block the other. It takes the same flags.
		fmt.Fprintf(os.Stderr, "error: the MCP server is no longer part of manul: run manul-mcp, which ships beside it, with the same flags\n")
		os.Exit(2)
	case "scan":
		if err := cmdScan(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "record":
		if err := cmdRecord(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "daemon":
		if err := cmdDaemon(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "pages":
		if err := cmdPages(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "controls":
		if err := cmdControls(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "help", "--help", "-help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %q\n\n", firstArg)
		printUsage()
		os.Exit(1)
	}
}

// listPages writes every address the pages/ registry names, site by site:
// the JSON fragments' and the page files'. It printed the directory and a
// hint to cat the fragments, whatever they held.
func listPages(w io.Writer, reg *pages.Registry) {
	entries := reg.Entries()
	if len(entries) == 0 {
		fmt.Fprintf(w, "No pages under %s: add a <site>.json fragment or a page file with @page:.\n", reg.Dir())
		return
	}
	fmt.Fprintf(w, "Pages under %s:\n", reg.Dir())
	for i := 0; i < len(entries); {
		site := entries[i].Site
		j, width := i, 0
		for ; j < len(entries) && entries[j].Site == site; j++ {
			width = max(width, utf8.RuneCountInString(entries[j].Key))
		}
		label := site
		if site == pages.AnySite {
			label = "any site"
		}
		fmt.Fprintf(w, "\n%s\n", label)
		for _, e := range entries[i:j] {
			fmt.Fprintf(w, "  %s%s  → %s\n", e.Key, strings.Repeat(" ", width-utf8.RuneCountInString(e.Key)), e.Name)
		}
		i = j
	}
}

// subcommands are the words that always mean a subcommand, even when the
// working directory has a directory of the same name. The registry itself lives
// in pages/, so letting the directory win made `manul pages list` unreachable
// from exactly the place it is meant to be run. `manul run pages/` or
// `manul ./pages` still runs such a directory.
var subcommands = map[string]bool{
	"run": true, "run-step": true, "read": true, "read-text": true, "map": true, "schema": true,
	"serve": true, "mcp": true, "scan": true, "record": true, "daemon": true, "pages": true,
	"controls": true, "help": true,
}

// isImplicitRun reports whether the first argument starts a run with no `run`
// subcommand: a flag, or a target that is not also a subcommand's name.
func isImplicitRun(arg string) bool {
	if helpFlags[arg] {
		return false
	}
	return strings.HasPrefix(arg, "-") || (!subcommands[arg] && looksLikeTarget(arg))
}

// helpFlags ask for the usage of every subcommand. They start with "-" as a
// flag of run does, and were taken for one: `manul --help` printed run's
// flags alone, and the case in main that prints the usage was never reached.
var helpFlags = map[string]bool{"--help": true, "-help": true, "-h": true}

// looksLikeTarget returns true if the argument appears to be a .hunt file,
// a directory path, or "." — i.e. something to run directly.
func looksLikeTarget(arg string) bool {
	if arg == "." {
		return true
	}
	if strings.HasSuffix(arg, ".hunt") {
		return true
	}
	// Check if it's an existing directory.
	info, err := os.Stat(arg)
	if err == nil && info.IsDir() {
		return true
	}
	return false
}

// ── run subcommand ────────────────────────────────────────────────────────────

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cdpEndpoint := fs.String("cdp", "", "CDP endpoint URL (if set, skip auto-launch and connect to existing browser)")
	verbose := fs.Bool("verbose", false, "enable verbose logging")
	jsonOut := fs.Bool("json", false, "print JSON result to stdout")
	jsonlOut := fs.Bool("jsonl", false, "stream per-step JSON Lines + final HuntResult to stdout (implies -json semantics)")
	targetSelector := fs.String("target", "", "CDP tab selector, e.g. 'url=youtube.com' to pick the most recently active tab whose URL contains 'youtube.com'")
	timeout := fs.Duration("timeout", 0, "how long a step waits for its target, e.g. 10s (default: the configured value, 5s); WAIT FOR waits 15s, or this when it is longer or under 5s")
	userDataDir := fs.String("user-data-dir", "", "browser profile directory (empty = unique temp dir per run)")
	headless := fs.Bool("headless", false, "run the browser in headless mode")
	isolate := fs.Bool("isolate", true, "give every run of a hunt a browser context of its own; --isolate=false shares one tab and its cookies across the run")
	debug := fs.Bool("debug", false, "enable debug mode (pause on each step)")
	explainMode := fs.Bool("explain", false, "enable explain mode (show targeting candidates)")
	screenshot := fs.String("screenshot", "on-fail", "screenshot mode: none, on-fail, always")
	htmlReport := fs.Bool("html-report", false, "generate HTML report after run (default off; opt-in)")
	executablePath := fs.String("executable-path", "", "absolute path to a custom browser or Electron app executable")
	channel := fs.String("channel", "", "browser channel to launch (chrome, chrome-beta, chromium, msedge, firefox, firefox-esr, firefox-dev, firefox-nightly)")
	locale := fs.String("locale", "", "language the browser uses and asks pages for, e.g. en-US or uk-UA (default en-US)")
	tags := fs.String("tags", "", "comma-separated tags to filter hunt files")
	retries := fs.Int("retries", 0, "number of retries for failed steps")
	disableCache := fs.Bool("disable-cache", false, "disable DOM snapshot caching")
	workers := fs.Int("workers", 1, "number of parallel hunt workers (pool mode for multi-file/dir runs)")
	browserType := fs.String("browser", "", "browser engine: chromium (CDP) or firefox (WebDriver BiDi)")
	breakLinesStr := fs.String("break-lines", "", "comma-separated line numbers to pause on (debugging)")
	hooksScript := fs.String("hooks", "", "path to a hook script (.py, .js, or an executable) providing custom controls, CALL HOST handlers and suite hooks")
	showVersion := fs.Bool("version", false, "show engine version and exit")
	var flagVars runVarFlag
	fs.Var(&flagVars, "var", "set a variable for every hunt, replacing a hunt's @var of that name: --var site=https://staging.example.com (repeatable; MANUL_VAR_<name> does the same from the environment)")

	// Every positional is a target. Only the first used to count, so
	// `manul run tests/*.hunt` ran one file and said nothing of the rest.
	var targets []string
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: manul <hunt-file|directory|-> [more files or directories] [flags]\n\n  Use '-' as target to read the hunt script from stdin.\n\nFlags:\n")
		fs.PrintDefaults()
	}

	remaining := args
	for len(remaining) > 0 {
		if err := fs.Parse(remaining); err != nil {
			return err
		}
		if fs.NArg() > 0 {
			targets = append(targets, fs.Arg(0))
			remaining = fs.Args()[1:]
		} else {
			remaining = nil
		}
	}

	if *showVersion {
		fmt.Printf("manul %s\n", version)
		os.Stdout.Sync()
		return nil
	}

	if len(targets) == 0 {
		fs.Usage()
		return fmt.Errorf("hunt file or directory path is required")
	}
	for _, t := range targets {
		if t == "-" && len(targets) > 1 {
			return fmt.Errorf("'-' reads one hunt from stdin and cannot be combined with other targets")
		}
	}
	runVars, err := collectRunVars(flagVars, os.Environ())
	if err != nil {
		return err
	}

	// stdinHunt is populated when target is "-": read the .hunt script from
	// stdin instead of a file. Imports resolve relative to the current
	// working directory in that mode (no source path to anchor against).
	var stdinHunt *dsl.Hunt
	var huntFiles []string
	if targets[0] == "-" {
		h, perr := dsl.ParseWithVars(os.Stdin, runVars)
		if perr != nil {
			return fmt.Errorf("parse stdin: %w", perr)
		}
		h.SourcePath = "<stdin>"
		stdinHunt = h
	} else {
		// Collect .hunt files from every target, each file once.
		seenFile := map[string]bool{}
		for _, t := range targets {
			files, err := collectHuntFiles(t)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return fmt.Errorf("no .hunt files found in %q", t)
			}
			for _, f := range files {
				if !seenFile[f] {
					seenFile[f] = true
					huntFiles = append(huntFiles, f)
				}
			}
		}
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// CLI --cdp wins over JSON/env. Without this override, runSequential
	// receives the right cdpEndpoint argument but cfg.CDPEndpoint stays
	// at config.Default() (""), and the per-hunt CDP banner / NewCDPBrowser
	// call see an empty endpoint — which downstream resolves to the bogus
	// "http://json/list" URL.
	if *cdpEndpoint != "" {
		cfg.CDPEndpoint = *cdpEndpoint
	}

	// A flag overrides config and env only when it was actually passed. Copying
	// every flag's default across instead silently undid whatever
	// manul.config.json or MANUL_* had set — MANUL_VERBOSE, MANUL_DEBUG,
	// MANUL_RETRIES and MANUL_DISABLE_CACHE never took effect, and
	// `--screenshot none` could not turn a configured mode off.
	passed := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { passed[f.Name] = true })

	if passed["verbose"] {
		cfg.Verbose = *verbose
	}
	if passed["timeout"] {
		cfg.DefaultTimeout = *timeout
	}
	if passed["debug"] {
		cfg.DebugMode = *debug
	}
	if passed["explain"] {
		cfg.ExplainMode = *explainMode
	}
	if passed["screenshot"] {
		cfg.Screenshot = *screenshot
	}
	if passed["html-report"] {
		cfg.HTMLReport = *htmlReport
	}
	if passed["retries"] {
		cfg.Retries = *retries
	}
	if passed["disable-cache"] {
		cfg.DisableCache = *disableCache
	}
	// CLI --browser wins over JSON/env (MANUL_BROWSER). Validate here so an
	// unsupported engine is rejected before any hunt is parsed, rather than at
	// launch time with the run half set up.
	if *browserType != "" {
		if _, err := browser.NormalizeEngine(*browserType); err != nil {
			return err
		}
		cfg.Browser = *browserType
	}
	// CLI --channel wins over JSON/env (MANUL_CHANNEL).
	if *channel != "" {
		c := *channel
		cfg.Channel = &c
	}
	if *locale != "" {
		cfg.Locale = *locale
	}
	// CLI --workers wins over JSON/env (MANUL_WORKERS). Default 1 = sequential;
	// >1 routes multi-file/dir runs through runParallel + pkg/worker.WorkerPool.
	if passed["workers"] {
		cfg.Workers = *workers
	}
	// How the browser is launched is the same question in both modes, so it is
	// settled here, on the config both read. Left to the sequential path alone,
	// `--workers 4 --headless` opened four windows.
	// --headless=false turns off a configured headless too: copied across
	// only when true, the flag could switch it on and never off.
	if passed["headless"] {
		cfg.Headless = *headless
	}
	if passed["isolate"] {
		cfg.Isolate = *isolate
	}
	if *executablePath != "" {
		cfg.ExecutablePath = executablePath
	}
	if *tags != "" {
		cfg.Tags = strings.Split(*tags, ",")
		for i := range cfg.Tags {
			cfg.Tags[i] = strings.TrimSpace(cfg.Tags[i])
		}
	}
	if *breakLinesStr != "" {
		lines, err := parseBreakLines(*breakLinesStr)
		if err != nil {
			return err
		}
		cfg.DebugMode = true
		cfg.BreakLines = lines
	}

	// A debug prompt reads one stdin; several workers cannot share it.
	if cfg.DebugMode {
		cfg.Workers = 1
	}

	logLevel := utils.LogLevelInfo
	if cfg.Verbose {
		logLevel = utils.LogLevelDebug
	}
	// When emitting JSON, keep stdout exclusively for the structured
	// payload — route human-readable logs to stderr so callers can
	// `json.Unmarshal(stdout)` directly. -jsonl shares the same routing
	// rule: stdout is reserved for the streamed payload + final summary.
	jsonStdout := *jsonOut || *jsonlOut
	var logger *utils.Logger
	if jsonStdout {
		logger = utils.NewLoggerTo(os.Stderr, nil).WithLevel(logLevel)
	} else {
		logger = utils.NewLogger(nil).WithLevel(logLevel)
	}

	// Ctrl+C cancels the run rather than killing the process: steps stop at
	// their next browser call, and every deferred Close — the browser of a
	// sequential run, each worker's in a parallel one — still gets to run.
	// Browsers are started in their own process group, so a process that
	// simply died left them running, with their temp profiles on disk.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		// A second signal is not waited out.
		stop()
	}()

	var hunts []*dsl.Hunt
	parseFailed := 0

	if stdinHunt != nil {
		fmt.Fprintf(os.Stderr, "🐾 Manul: reading hunt from stdin\n")
		if err := dsl.ResolveImports(stdinHunt); err != nil {
			return fmt.Errorf("imports: %w", err)
		}
		if err := stdinHunt.Expand(); err != nil {
			return fmt.Errorf("expand: %w", err)
		}
		hunts = []*dsl.Hunt{stdinHunt}
	} else {
		fmt.Fprintf(os.Stderr, "🐾 Manul: found %d hunt file(s)\n", len(huntFiles))
		// Pre-parse all hunts so we can decide between sequential and parallel modes.
		for _, huntFile := range huntFiles {
			hunt, err := dsl.ParseFileWithVars(huntFile, runVars)
			if err != nil {
				logger.Error("parse %q: %v", huntFile, err)
				parseFailed++
				continue
			}
			if err := dsl.ResolveImports(hunt); err != nil {
				logger.Error("imports %q: %v", huntFile, err)
				parseFailed++
				continue
			}
			if err := hunt.Expand(); err != nil {
				logger.Error("expand %q: %v", huntFile, err)
				parseFailed++
				continue
			}
			hunts = append(hunts, hunt)
		}
	}

	if len(hunts) == 0 {
		return fmt.Errorf("no hunt files could be parsed")
	}

	// A script piped in on stdin is the one thing asked for, tags or not.
	if len(cfg.Tags) > 0 && stdinHunt == nil {
		selected := filterByTags(hunts, cfg.Tags)
		fmt.Fprintf(os.Stderr, "🐾 Manul: %d of %d hunt file(s) match tags %s\n",
			len(selected), len(hunts), strings.Join(cfg.Tags, ", "))
		if len(selected) == 0 {
			return fmt.Errorf("no hunt files carry any of the tags %s", strings.Join(cfg.Tags, ", "))
		}
		hunts = selected
	}

	opts := outputOpts{json: *jsonOut, jsonl: *jsonlOut}
	tabURLSubstr, terr := parseTargetSelector(*targetSelector)
	if terr != nil {
		return terr
	}

	// A hook script registers its controls, calls and suite hooks before
	// anything else happens, because the worker pool reads those registries
	// without synchronising against late arrivals. Until --hooks existed this
	// binary had no way to register anything, so every branch below that asks
	// whether extensions are present was unreachable.
	if *hooksScript != "" {
		host, herr := hooks.Start(ctx, *hooksScript, serve.Options{
			EngineVersion: version,
			Config:        cfg,
			Logger:        logger,
		})
		if herr != nil {
			return fmt.Errorf("--hooks: %w", herr)
		}
		// Registered first, so it runs last: after-all hooks below are deferred
		// afterwards and must still reach the script when they fire.
		defer func() { _ = host.Close() }()
	}

	// Suite-level hooks bracket the whole run. A before-all failure aborts
	// before any browser is launched — its job is to establish preconditions,
	// and running twenty hunts without them only wastes time. after-all runs
	// all the same: a before-all that got halfway may have left something to
	// clean up, as manul serve already assumed.
	var gctx *lifecycle.GlobalContext
	if !lifecycle.IsEmpty() {
		gctx = lifecycle.NewGlobalContext()
		defer func() {
			// Teardown runs whatever happened above, including a panic path
			// and Ctrl+C — which has cancelled ctx, so it gets one of its own.
			teardown, done := context.WithTimeout(context.WithoutCancel(ctx), afterAllTimeout)
			defer done()
			for _, hookErr := range lifecycle.RunAfterAll(teardown, gctx) {
				logger.Warn("%v", hookErr)
			}
		}()
		if err := lifecycle.RunBeforeAll(ctx, gctx); err != nil {
			return fmt.Errorf("suite aborted: %w", err)
		}
	}

	// Launch or attach as the configuration resolves it: --cdp, then
	// browser_mode / MANUL_BROWSER_MODE and cdp_endpoint / MANUL_CDP_ENDPOINT.
	// Only the flag was read, so a config that said attach launched a browser
	// of its own and drove that.
	attachTo := ""
	if *cdpEndpoint != "" {
		attachTo = *cdpEndpoint
	} else if cfg.ResolveBrowserMode() == config.ModeAttach {
		attachTo = cfg.AttachEndpoint()
		if cfg.BrowserModeIsDeprecatedSpelling() {
			logger.Warn(`config: browser "electron" is a deprecated spelling of browser_mode "attach"`)
		}
	}

	var totalFailed, notRun int
	if cfg.Workers > 1 && len(hunts) > 1 {
		// Parallel execution via worker pool.
		if tabURLSubstr != "" {
			logger.Warn("-target is ignored in --workers >1 (each worker spawns its own Chrome)")
		}
		if attachTo != "" {
			logger.Warn("attaching (--cdp, browser_mode attach) is ignored in --workers >1 (each worker launches its own browser)")
		}
		if *userDataDir != "" {
			logger.Warn("--user-data-dir is ignored in --workers >1 (browsers cannot share a profile; each worker uses a temp one)")
		}
		totalFailed, notRun = runParallel(ctx, cfg, hunts, opts, logger, gctx)
	} else {
		// Sequential execution.
		totalFailed, notRun = runSequential(ctx, cfg, hunts, opts, attachTo, *userDataDir, tabURLSubstr, logger, gctx)
	}

	totalFailed += parseFailed
	// Use hunts (not huntFiles) so stdin runs report "1/1" instead of "1/0",
	// and count the files that did not parse on both sides: they were added
	// to the failures only, and one unparsable file and one failed run read
	// "2/1".
	total := len(hunts) + parseFailed
	if err := runSummaryErr(totalFailed, notRun, total); err != nil {
		return err
	}
	// Only a run with a failure counted its files; one that passed ended with
	// the last file's own result.
	if total > 1 {
		fmt.Fprintf(os.Stderr, "\n🐾 Manul: %d/%d hunt file(s) passed\n", total, total)
	}
	return nil
}

// runSummaryErr is what a run reports when not every hunt passed. A hunt
// that never ran is not a failed one: a browser that never answered kept
// thirty hunts from starting, and the run said "30/30 hunt file(s) failed".
func runSummaryErr(failed, notRun, total int) error {
	switch {
	case failed > 0 && notRun > 0:
		return fmt.Errorf("%d/%d hunt file(s) failed, %d not run", failed, total, notRun)
	case failed > 0:
		return fmt.Errorf("%d/%d hunt file(s) failed", failed, total)
	case notRun > 0:
		return fmt.Errorf("%d/%d hunt file(s) not run", notRun, total)
	}
	return nil
}

// filterByTags keeps the hunts whose @tags: header names at least one of the
// wanted tags, compared the way group hooks compare them: ignoring case and
// surrounding whitespace.
func filterByTags(hunts []*dsl.Hunt, wanted []string) []*dsl.Hunt {
	want := map[string]bool{}
	for _, t := range wanted {
		if key := strings.ToLower(strings.TrimSpace(t)); key != "" {
			want[key] = true
		}
	}
	var out []*dsl.Hunt
	for _, h := range hunts {
		for _, t := range h.Tags {
			if want[strings.ToLower(strings.TrimSpace(t))] {
				out = append(out, h)
				break
			}
		}
	}
	return out
}

// outputOpts decides how the CLI emits results to stdout. -json prints a
// single HuntResult at the end; -jsonl streams per-step JSON Lines plus
// a final HuntResult line. Either flag routes the logger to stderr so
// stdout stays clean for the structured payload.
type outputOpts struct {
	json  bool // print final HuntResult as indented JSON
	jsonl bool // stream per-step ExecutionResult lines + final HuntResult
}

func (o outputOpts) anyJSON() bool { return o.json || o.jsonl }

// parseTargetSelector decodes the -target flag value. Currently only
// "url=<substring>" is recognized — it asks the CDP backend to pick the
// most-recently-active page whose URL contains <substring>. Empty input
// is valid and means "fall back to first-page semantics".
func parseTargetSelector(raw string) (urlSubstr string, err error) {
	if raw == "" {
		return "", nil
	}
	const prefix = "url="
	if !strings.HasPrefix(raw, prefix) {
		return "", fmt.Errorf("--target: unsupported selector %q (expected 'url=<substring>')", raw)
	}
	v := strings.TrimSpace(strings.TrimPrefix(raw, prefix))
	if v == "" {
		return "", fmt.Errorf("--target: empty 'url=' value")
	}
	return v, nil
}

// newRuntimeWithStreaming wires runtime.New with an onStep callback when
// -jsonl is active. Each step's ExecutionResult is encoded as a single
// compact JSON line tagged with `"event":"step"` so consumers can tell
// streaming rows apart from the final HuntResult.
func newRuntimeWithStreaming(cfg config.Config, page browser.Page, logger *utils.Logger, opts outputOpts, gctx *lifecycle.GlobalContext) *runtime.Runtime {
	rt := runtime.New(cfg, page, logger)
	// Suite-level hooks publish at global scope, so a hunt's own values and
	// per-row data still shadow them.
	if gctx != nil {
		rt.SetGlobalVars(gctx.Vars())
	}
	if opts.jsonl {
		enc := json.NewEncoder(os.Stdout)
		var streamMu sync.Mutex // workers may share stdout
		rt.SetOnStep(func(r explain.ExecutionResult) {
			streamMu.Lock()
			defer streamMu.Unlock()
			// Wrap in an envelope so the line is self-describing.
			_ = enc.Encode(map[string]any{
				"event": "step",
				"data":  r,
			})
			os.Stdout.Sync()
		})
	}
	return rt
}

// runSequential executes hunts one at a time, launching a single Chrome when needed.
//
// tabURLSubstr, when non-empty, asks the CDP backend to attach to the
// page whose URL contains this substring (case-insensitive). Empty means
// "first available page", which matches Chrome's most-recently-active
// tab in practice.
//
// It returns how many hunts failed and how many never ran: no page could be
// opened for them, or the run ended before they began.
func runSequential(ctx context.Context, cfg config.Config, hunts []*dsl.Hunt, opts outputOpts, cdpEndpoint, userDataDir, tabURLSubstr string, logger *utils.Logger, gctx *lifecycle.GlobalContext) (int, int) {
	// Every run of a hunt — each @data: row, each retry — gets a browser
	// context of its own. The hunts of a run shared one tab and one profile,
	// so a cookie or a sign-in one left behind was there for the next, and
	// a test passed or failed by the order it ran in. A browser the run
	// attached to, a profile it was given and a tab it was pointed at are the
	// person's, and are used as they are.
	isolated := cfg.Isolate && cdpEndpoint == "" && userDataDir == "" && tabURLSubstr == ""
	// launched is the browser this run started, if it started one.
	var launched *launchedBrowser
	if cdpEndpoint == "" {
		opts := browser.DefaultLaunchOptions()
		opts.Browser = cfg.Browser
		opts.UserDataDir = userDataDir
		opts.Headless = cfg.Headless
		if cfg.ExecutablePath != nil && *cfg.ExecutablePath != "" {
			opts.ExecutablePath = *cfg.ExecutablePath
		}
		if cfg.Channel != nil && *cfg.Channel != "" {
			opts.Channel = *cfg.Channel
		}
		opts.Locale = cfg.Locale
		opts.PlayAudio = !cfg.MuteAudio
		opts.Args = cfg.BrowserArgs
		engine, err := browser.NormalizeEngine(opts.Browser)
		if err != nil {
			logger.Error("%v", err)
			return 0, len(hunts)
		}
		proc, err := browser.Launch(ctx, opts)
		if err != nil {
			logger.Error("launch %s: %v", engine, err)
			return 0, len(hunts)
		}
		logger.Info("Launched %s", browser.Describe(proc))
		launched = &launchedBrowser{opts: opts, proc: proc, logger: logger}
		defer func() {
			logger.Debug("Closing %s…", engine)
			launched.close()
		}()
		cfg.CDPEndpoint = proc.Endpoint()
	} else {
		cfg.CDPEndpoint = cdpEndpoint
	}

	// openPage opens a page with open. A browser the run launched that does
	// not answer is launched again and asked again; one that still does not
	// answer ends the run, and what is left is not run. Neither was done: a
	// Chrome that never answered held a run for two and a half hours.
	unresponsive := false
	openPage := func(open func(browser.Backend) (browser.Page, error)) (browser.Page, error) {
		page, err := open(browser.Connect(cfg.CDPEndpoint))
		if err == nil || launched == nil || !browser.Unanswered(err) || ctx.Err() != nil {
			return page, err
		}
		endpoint, rerr := launched.relaunch(ctx)
		if rerr != nil {
			unresponsive = true
			return nil, fmt.Errorf("%w; launching it again: %v", err, rerr)
		}
		cfg.CDPEndpoint = endpoint
		page, err = open(browser.Connect(endpoint))
		if browser.Unanswered(err) {
			unresponsive = true
		}
		return page, err
	}

	// openTab opens the tab a hunt runs on when it gets none of its own: the
	// one --target names, else the one the run began on while it is open,
	// else the first. Each hunt took the first, and an app lists its pages
	// in an order of its own: an Electron app that opened a second view had
	// that one first, and the next hunts ran on it (found testing Krok).
	tab := ""
	openTab := func() (browser.Page, error) {
		page, err := openPage(func(b browser.Backend) (browser.Page, error) {
			if tabURLSubstr != "" {
				return b.PageMatching(ctx, tabURLSubstr)
			}
			if tab != "" {
				page, err := b.PageByID(ctx, tab)
				if err == nil || browser.Unanswered(err) {
					return page, err
				}
				logger.Warn("the page the run was on is gone, going on with the first one open: %v", err)
			}
			return b.FirstPage(ctx)
		})
		if err != nil {
			return nil, err
		}
		if t, ok := page.(browser.Tabbed); ok {
			tab, _ = t.TabID(ctx)
		}
		at, _ := page.CurrentURL(ctx)
		logger.Info("Page: %.120s (%s)", at, tab)
		return page, nil
	}

	var totalFailed, notRun int
	for i, hunt := range hunts {
		if ctx.Err() != nil || unresponsive {
			// Interrupted, or the browser does not answer. What has not
			// started does not start, and is not run.
			if unresponsive {
				logger.Error("the browser does not answer, launched again or not: %d hunt file(s) not run", len(hunts)-i)
			} else {
				logger.Warn("interrupted: %d hunt file(s) not run", len(hunts)-i)
			}
			notRun += len(hunts) - i
			break
		}
		filename := filepath.Base(hunt.SourcePath)
		if len(hunts) > 1 {
			fmt.Fprintf(os.Stderr, "\n%s\n📜 [%d/%d] %s\n%s\n",
				strings.Repeat("=", 60), i+1, len(hunts), filename, strings.Repeat("=", 60))
		} else {
			fmt.Fprintf(os.Stderr, "\n%s\n📜 %s\n%s\n",
				strings.Repeat("=", 60), filename, strings.Repeat("=", 60))
		}

		logger.Info("Manul Browser — %s", hunt.SourcePath)
		if hunt.Title != "" {
			logger.Info("Title: %s", hunt.Title)
		}
		logger.Info("Commands: %d", len(hunt.Commands))
		logger.Info("CDP: %s", cfg.CDPEndpoint)

		// Group hooks run before a page is even opened: if the group's
		// precondition is broken there is no point connecting a browser to it.
		// Only this hunt is skipped — the rest of the suite is unaffected.
		if gctx != nil {
			if hookErr := lifecycle.RunBeforeGroup(ctx, hunt.Tags, gctx); hookErr != nil {
				logger.Error("skipping %q: %v", hunt.SourcePath, hookErr)
				totalFailed++
				continue
			}
		}

		var page browser.Page
		var err error
		// An isolated run opens a page of its own for each attempt, below.
		if !isolated {
			page, err = openTab()
		}
		// Teardown for the group runs whether the hunt passed, failed or
		// never got a page, and a failure here is reported without changing
		// the hunt's result. A page that could not be opened skipped it,
		// after the group's before hook had run.
		afterGroup := func() {
			if gctx != nil {
				for _, hookErr := range lifecycle.RunAfterGroup(ctx, hunt.Tags, gctx) {
					logger.Warn("%v", hookErr)
				}
			}
		}
		if err != nil {
			logger.Error("connect to browser at %q: %v", cfg.CDPEndpoint, err)
			notRun++
			afterGroup()
			continue
		}
		func() {
			defer func() {
				if page != nil {
					page.Close()
				}
			}()

			// One pass per @data: row; a hunt without a data file is a single
			// row with nothing in it.
			rows, dErr := data.RowsFor(hunt.DataFile, hunt.SourcePath)
			if dErr != nil {
				logger.Error("load data file %q: %v", hunt.DataFile, dErr)
				totalFailed++
				return
			}
			if hunt.DataFile != "" {
				if len(rows) == 1 && rows[0] == nil {
					logger.Warn("data file %q is empty — running once with no extra vars", hunt.DataFile)
				} else {
					logger.Info("📊 Data-Driven: %d rows loaded from %q", len(rows), hunt.DataFile)
				}
			}

			allOk, ran := true, false
			for rowIdx, row := range rows {
				if len(rows) > 1 {
					fmt.Fprintf(os.Stderr, "\n%s\n📊 Data row %d/%d: %v\n%s\n",
						strings.Repeat("-", 40), rowIdx+1, len(rows), row, strings.Repeat("-", 40))
				}
				// A fresh Runtime per attempt: a retry is the same hunt run
				// again, not a continuation of the attempt that failed.
				result, runErr := runtime.RunWithRetries(ctx, cfg.Retries, func(attempt int) (*explain.HuntResult, error) {
					if attempt > 1 {
						fmt.Fprintf(os.Stderr, "\n🔄 RETRY %d/%d for %s\n", attempt-1, cfg.Retries, filename)
					}
					on := page
					if isolated {
						fresh, err := openPage(func(b browser.Backend) (browser.Page, error) { return b.IsolatedPage(ctx) })
						if err != nil {
							return nil, fmt.Errorf("%w: open a browser context for the hunt: %w", runtime.ErrNotRun, err)
						}
						defer fresh.Close()
						on = fresh
					} else if t, ok := page.(browser.Tabbed); ok && t.TabClosed(ctx) {
						// The attempt or row before this one lost the
						// connection, or closed the tab: every step of this
						// one would fail on it the same way.
						fresh, err := openTab()
						if err != nil {
							return nil, fmt.Errorf("open a page again for the hunt: %w", err)
						}
						page.Close()
						page, on = fresh, fresh
					}
					rt := newRuntimeWithStreaming(cfg, on, logger, opts, gctx)
					defer rt.Close()
					return rt.RunHunt(ctx, hunt, row)
				})
				if runErr != nil {
					if len(rows) > 1 {
						logger.Error("hunt %q row %d failed: %v", hunt.SourcePath, rowIdx+1, runErr)
					} else {
						logger.Error("hunt %q failed: %v", hunt.SourcePath, runErr)
					}
				}
				// RunHunt returns a partial *HuntResult even on failure; it is
				// recorded either way, so downstream consumers can read
				// per-step errors instead of being limited to "exit 1".
				recordResult(result, opts, cfg, logger)
				if runErr != nil || result == nil || !result.Success {
					allOk = false
				}
				ran = ran || result != nil || !errors.Is(runErr, runtime.ErrNotRun)
			}
			switch {
			case !ran:
				notRun++
			case !allOk:
				totalFailed++
			}
		}()

		afterGroup()
	}
	return totalFailed, notRun
}

// launchedBrowser is the browser a run started, with what it was started
// with, so that it can be started again when it stops answering.
type launchedBrowser struct {
	opts   browser.LaunchOptions
	proc   browser.Process
	logger *utils.Logger
}

// relaunch closes the browser and launches one like it, returning where the
// new one answers.
func (l *launchedBrowser) relaunch(ctx context.Context) (string, error) {
	l.logger.Warn("the browser does not answer; launching it again")
	l.close()
	proc, err := browser.Launch(ctx, l.opts)
	if err != nil {
		return "", err
	}
	l.proc = proc
	l.logger.Info("Launched %s", browser.Describe(proc))
	return proc.Endpoint(), nil
}

func (l *launchedBrowser) close() {
	if l.proc != nil {
		_ = l.proc.Close()
		l.proc = nil
	}
}

// parseBreakLines reads --break-lines: line numbers, comma-separated. One
// that is not a number is refused: it was skipped, and a list of nothing but
// typos turned the debugger on with no breakpoint, pausing at every step.
func parseBreakLines(s string) ([]int, error) {
	var lines []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		ln, err := strconv.Atoi(part)
		if err != nil || ln < 1 {
			return nil, fmt.Errorf("--break-lines: %q is not a line number", part)
		}
		lines = append(lines, ln)
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("--break-lines: no line numbers in %q", s)
	}
	return lines, nil
}

// runParallel executes hunts across a worker pool.
func runParallel(ctx context.Context, cfg config.Config, hunts []*dsl.Hunt, opts outputOpts, logger *utils.Logger, gctx *lifecycle.GlobalContext) (int, int) {
	if opts.jsonl {
		// pkg/worker spins its own runtime.Runtime per hunt; per-step
		// streaming would need a worker-level callback we haven't
		// surfaced yet. Degrade gracefully to whole-hunt JSON envelopes.
		fmt.Fprintln(os.Stderr, "warning: -jsonl per-step streaming is not yet supported with --workers >1; emitting hunt-level events only")
	}
	fmt.Fprintf(os.Stderr, "🐾 Running %d hunts in parallel (workers: %d)\n", len(hunts), cfg.Workers)
	results, err := worker.RunHuntsInParallel(ctx, cfg, hunts, cfg.Workers, logger, gctx)
	if err != nil {
		logger.Error("parallel run failed: %v", err)
	}
	var totalFailed, notRun int
	for _, pr := range results {
		filename := filepath.Base(pr.Hunt.SourcePath)
		fmt.Fprintf(os.Stderr, "\n%s\n📜 %s (worker %d)\n%s\n",
			strings.Repeat("=", 60), filename, pr.WorkerID, strings.Repeat("=", 60))
		if pr.Err != nil {
			logger.Error("hunt %q failed: %v", filename, pr.Err)
		}
		// A failed hunt still has a result — the steps that ran and the one
		// that did not pass — and a data-driven hunt has one per row.
		if len(pr.Rows) > 0 {
			for _, row := range pr.Rows {
				recordResult(row, opts, cfg, logger)
			}
		} else {
			recordResult(pr.Result, opts, cfg, logger)
		}
		switch {
		case pr.Result == nil && errors.Is(pr.Err, runtime.ErrNotRun):
			notRun++
		case pr.Err != nil || pr.Result == nil || !pr.Result.Success:
			totalFailed++
		}
	}
	return totalFailed, notRun
}

// recordResult prints one hunt result and files it: the run history always,
// the HTML report when asked for. A nil result — a hunt that never got as far
// as running — has nothing to record.
func recordResult(result *explain.HuntResult, opts outputOpts, cfg config.Config, logger *utils.Logger) {
	if result == nil {
		return
	}
	printResult(result, opts, logger)
	if hErr := report.AppendRunHistory("reports", result); hErr != nil {
		logger.Warn("run_history append failed: %v", hErr)
	}
	if cfg.HTMLReport {
		reportPath, rErr := report.GenerateHTML(result, "reports")
		if rErr != nil {
			logger.Warn("HTML report generation failed: %v", rErr)
		} else {
			logger.Info("📊 HTML report: %s", reportPath)
		}
	}
}

// collectHuntFiles resolves a target path to a list of .hunt files.
func collectHuntFiles(target string) ([]string, error) {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return nil, fmt.Errorf("resolve path %q: %w", target, err)
	}

	info, err := os.Stat(absTarget)
	if err != nil {
		return nil, fmt.Errorf("path not found: %s", target)
	}

	if !info.IsDir() {
		if !strings.HasSuffix(absTarget, ".hunt") {
			return nil, fmt.Errorf("not a .hunt file: %s", target)
		}
		return []string{absTarget}, nil
	}

	// Collect all .hunt files in the directory (non-recursive).
	entries, err := os.ReadDir(absTarget)
	if err != nil {
		return nil, fmt.Errorf("read directory %q: %w", target, err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".hunt") {
			files = append(files, filepath.Join(absTarget, e.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

// ── run-step subcommand ───────────────────────────────────────────────────────

// parseInterleaved parses a flag set over args where flags may appear before
// or after positional arguments (Go's flag package stops at the first
// non-flag, so both orders have to be handled here).
// Mirrors cmdRun's re-parse loop; returns the positionals in order.
// flagsOnly parses the flags of a command that takes no positional argument,
// in any order, and refuses one. map, schema and serve parsed up to the first
// word that was not a flag and dropped the rest without a word: `manul map
// extra --tab shop` attached to the first tab.
func flagsOnly(fs *flag.FlagSet, args []string) error {
	positionals, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) > 0 {
		return fmt.Errorf("%s: unexpected argument %q", fs.Name(), positionals[0])
	}
	return nil
}

func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var positionals []string
	remaining := args
	for len(remaining) > 0 {
		if err := fs.Parse(remaining); err != nil {
			return nil, err
		}
		if fs.NArg() > 0 {
			positionals = append(positionals, fs.Arg(0))
			remaining = fs.Args()[1:]
		} else {
			remaining = nil
		}
	}
	return positionals, nil
}

func cmdRunStep(args []string) error {
	fs := flag.NewFlagSet("run-step", flag.ExitOnError)
	cdpEndpoint := fs.String("cdp", "http://127.0.0.1:9222", "CDP endpoint URL")
	urlSubstr := fs.String("tab", "", "attach to the page whose URL contains this substring")
	verbose := fs.Bool("verbose", false, "enable verbose logging")
	jsonOut := fs.Bool("json", false, "print the full ExecutionResult as JSON instead of the compact StepOutcome")
	_ = fs.Bool("compact", false, "emit the compact agent StepOutcome (default; flag accepted for symmetry)")
	// As run takes it: gryf's suite passed --timeout to run-step and was
	// told the flag does not exist.
	timeout := fs.Duration("timeout", 0, "how long a step waits for its target, e.g. 10s (default: the configured value, 5s); WAIT FOR waits 15s, or this when it is longer or under 5s")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: driver run-step '<command>' [flags]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	positionals, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}

	var step string
	if len(positionals) > 0 {
		step = positionals[0]
	}
	if step == "" {
		fs.Usage()
		return fmt.Errorf("DSL command is required")
	}

	cfg, err := agentConfig(fs, *cdpEndpoint)
	if err != nil {
		return err
	}
	if *verbose {
		cfg.Verbose = true
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "timeout" {
			cfg.DefaultTimeout = *timeout
		}
	})

	// Default output is the compact agent StepOutcome via pkg/agent, as the
	// agent contract specifies; --json opts into the full ExecutionResult below.
	if !*jsonOut {
		return runStepCompact(cfg, *urlSubstr, step)
	}

	logLevel := utils.LogLevelInfo
	if *verbose {
		logLevel = utils.LogLevelDebug
	}
	// Keep stdout clean for the JSON payload; logs go to stderr.
	logger := utils.NewLoggerTo(os.Stderr, nil).WithLevel(logLevel)

	ctx := context.Background()

	b := browser.Connect(cfg.CDPEndpoint)
	page, err := b.PageMatching(ctx, *urlSubstr)
	if err != nil {
		return fmt.Errorf("connect to browser at %q: %w", cfg.CDPEndpoint, err)
	}
	defer page.Close()

	rt := runtime.New(cfg, page, logger)
	defer rt.Close()
	// A failed step still has a result, and it is the one a caller asked to
	// see as JSON: print it, then let the error set the exit code.
	result, err := rt.RunStep(ctx, step)
	if result != nil {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(result)
		os.Stdout.Sync()
	}
	return err
}

// runStepCompact executes one step via pkg/agent and emits the compact
// StepOutcome JSON (ok/action/value/url/reason/score/near). On a failed step
// it still prints the outcome but returns an error so the process exits
// non-zero — letting a caller branch on exit code without parsing.
func runStepCompact(cfg config.Config, urlSubstr, step string) error {
	ctx := context.Background()
	sess, err := agent.Attach(ctx, cfg.CDPEndpoint, urlSubstr, agent.Options{Config: &cfg})
	if err != nil {
		return err
	}
	defer sess.Close()

	out, stepErr := sess.Step(ctx, step)
	if jErr := emitJSON(out); jErr != nil {
		return jErr
	}
	if stepErr != nil {
		// The outcome (with reason + near) is already on stdout; signal
		// failure via exit code without duplicating the message.
		return fmt.Errorf("step failed: %s", out.Reason)
	}
	return nil
}

// cmdRead implements `manul read "<target>" [--cdp ...] [--selector ...] [--json]`.
//
// It is the CLI face of agent.Session.Read / ReadText — a zero-scan way to pull
// one value (or a region's text) off the page an agent already has open. With
// --selector it returns the sanitized visible text of that CSS region (ReadText);
// without it, it resolves the human-labelled target and extracts its value (Read).
func cmdRead(args []string) error {
	fs := flag.NewFlagSet("read", flag.ExitOnError)
	cdpEndpoint := fs.String("cdp", "http://127.0.0.1:9222", "CDP endpoint URL")
	selector := fs.String("selector", "", "CSS selector for region text (uses ReadText instead of targeted Read)")
	urlSubstr := fs.String("tab", "", "attach to the page whose URL contains this substring")
	maxChars := fs.Int("max-chars", 0, "truncate --selector region text to this many characters (0 = no limit)")
	_ = fs.Bool("json", false, "emit JSON (default; flag accepted for symmetry)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: manul read '<target>' [flags]\n\n"+
			"  Reads one value off an already-open page (no full scan).\n"+
			"  With --selector, returns the sanitized text of that CSS region.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	positionals, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}

	var target string
	if len(positionals) > 0 {
		target = positionals[0]
	}
	if target == "" && *selector == "" {
		fs.Usage()
		return fmt.Errorf("a target label or --selector is required")
	}

	cfg, err := agentConfig(fs, *cdpEndpoint)
	if err != nil {
		return err
	}
	ctx := context.Background()
	sess, err := agent.Attach(ctx, cfg.CDPEndpoint, *urlSubstr, agent.Options{Config: &cfg})
	if err != nil {
		return err
	}
	defer sess.Close()

	// Output is always JSON, as the agent
	// contract — a driver pipes the payload without needing --json.
	if *selector != "" {
		text, terr := sess.ReadText(ctx, *selector)
		if terr != nil {
			return terr
		}
		text = agent.TruncateText(text, *maxChars)
		return emitJSON(map[string]any{"text": text, "selector": *selector})
	}

	v, rerr := sess.Read(ctx, target)
	if rerr != nil {
		return rerr
	}
	return emitJSON(map[string]any{"value": v.Text, "found": v.Found, "reason": string(v.Reason)})
}

// cmdReadText reads the visible text of the open page, or of the CSS region a
// selector names: what the MCP server's read_text tool returns, under its
// name. The CLI had it only as read --selector, which needed a selector, and
// someone who knew read_text looked for it and did not find it (found testing
// Freetter).
func cmdReadText(args []string) error {
	fs := flag.NewFlagSet("read-text", flag.ExitOnError)
	cdpEndpoint := fs.String("cdp", "http://127.0.0.1:9222", "CDP endpoint URL")
	urlSubstr := fs.String("tab", "", "attach to the page whose URL contains this substring")
	maxChars := fs.Int("max-chars", 0, "truncate the text to this many characters (0 = no limit)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: manul read-text ['<css selector>'] [flags]\n\n"+
			"  The visible text of an already-open page, or of the region the selector names\n"+
			"  (the MCP tool read_text; read --selector is the same with a selector).\n\nFlags:\n")
		fs.PrintDefaults()
	}
	positionals, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) > 1 {
		fs.Usage()
		return fmt.Errorf("read-text takes one selector at most")
	}
	selector := ""
	if len(positionals) == 1 {
		selector = positionals[0]
	}

	cfg, err := agentConfig(fs, *cdpEndpoint)
	if err != nil {
		return err
	}
	ctx := context.Background()
	sess, err := agent.Attach(ctx, cfg.CDPEndpoint, *urlSubstr, agent.Options{Config: &cfg})
	if err != nil {
		return err
	}
	defer sess.Close()
	text, err := sess.ReadText(ctx, selector)
	if err != nil {
		return err
	}
	return emitJSON(map[string]any{"text": agent.TruncateText(text, *maxChars), "selector": selector})
}

// agentConfig is what an agent command (run-step, read, read-text, map) runs
// with: manul.config.json and MANUL_*, as run reads them, and the browser at
// --cdp, else cdp_endpoint / MANUL_CDP_ENDPOINT, else http://127.0.0.1:9222.
// They ran with the defaults and on 127.0.0.1:9222 whatever the configuration
// said, timeouts and response_timeout included. The debugger stays off: it
// would prompt on the stdout the JSON goes to.
func agentConfig(fs *flag.FlagSet, cdpFlag string) (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, fmt.Errorf("load config: %w", err)
	}
	cfg.DebugMode = false
	cfg.BreakLines = nil
	cfg.CDPEndpoint = cfg.AttachEndpoint()
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "cdp" {
			cfg.CDPEndpoint = cdpFlag
		}
	})
	return cfg, nil
}

// emitJSON writes v as indented JSON to stdout, keeping the payload clean.
func emitJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	os.Stdout.Sync()
	return nil
}

// ── Output helpers ────────────────────────────────────────────────────────────

func printResult(result any, opts outputOpts, logger *utils.Logger) {
	if opts.jsonl {
		// Streaming: per-step events were already emitted via the
		// runtime callback. Close out the stream with a single envelope
		// line carrying the aggregate HuntResult.
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(map[string]any{
			"event": "result",
			"data":  result,
		})
		os.Stdout.Sync()
		return
	}
	if opts.json {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		os.Stdout.Sync()
		return
	}

	data, _ := json.Marshal(result)
	var s struct {
		TotalSteps      int   `json:"total_steps"`
		Passed          int   `json:"passed"`
		Failed          int   `json:"failed"`
		TotalDurationMS int64 `json:"total_duration_ms"`
		Success         bool  `json:"success"`
		Flaky           bool  `json:"flaky"`
		Attempts        int   `json:"attempts"`
	}
	json.Unmarshal(data, &s)

	if s.Success {
		logger.Info("✓ All %d steps passed (%dms)", s.TotalSteps, s.TotalDurationMS)
		if s.Flaky {
			logger.Warn("⚠ passed on attempt %d — marked FLAKY", s.Attempts)
		}
		fmt.Fprintln(os.Stderr, "RESULT: PASS")
	} else {
		logger.Error("✗ %d/%d steps failed (%dms)", s.Failed, s.TotalSteps, s.TotalDurationMS)
		fmt.Fprintln(os.Stderr, "RESULT: FAIL")
	}
}

// cmdDaemon handles the `daemon` subcommand.
func cmdDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ExitOnError)
	headless := fs.Bool("headless", false, "run browser in headless mode")
	isolate := fs.Bool("isolate", true, "give every run of a hunt a browser context of its own")
	verbose := fs.Bool("verbose", false, "enable verbose logging")
	browserType := fs.String("browser", "chromium", "browser engine: chromium (CDP) or firefox (WebDriver BiDi)")
	screenshot := fs.String("screenshot", "on-fail", "screenshot mode: none, on-fail, always")
	htmlReport := fs.Bool("html-report", false, "generate HTML report after each run")
	var flagVars runVarFlag
	fs.Var(&flagVars, "var", "set a variable for every hunt, replacing a hunt's @var of that name (repeatable; MANUL_VAR_<name> does the same from the environment)")
	positionals, perr := parseInterleaved(fs, args)
	if perr != nil {
		return perr
	}
	runVars, err := collectRunVars(flagVars, os.Environ())
	if err != nil {
		return err
	}
	var dir string
	if len(positionals) > 0 {
		dir = positionals[0]
	}
	if dir == "" {
		fs.Usage()
		return fmt.Errorf("directory path is required")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	// A flag overrides config and env only when it was passed, as for `manul
	// run`: copying every default across undid "headless": true and
	// "browser": "firefox" from manul.config.json and MANUL_*.
	passed := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { passed[f.Name] = true })
	if passed["headless"] {
		cfg.Headless = *headless
	}
	if passed["isolate"] {
		cfg.Isolate = *isolate
	}
	if passed["verbose"] {
		cfg.Verbose = *verbose
	}
	if passed["browser"] {
		cfg.Browser = *browserType
	}
	if passed["screenshot"] {
		cfg.Screenshot = *screenshot
	}
	if passed["html-report"] {
		cfg.HTMLReport = *htmlReport
	}
	// An engine the daemon cannot launch is refused now, as by run. It was
	// found at each scheduled time, an error in the log and the daemon
	// still up, running nothing.
	if _, err := browser.NormalizeEngine(cfg.Browser); err != nil {
		return err
	}
	logLevel := utils.LogLevelInfo
	if cfg.Verbose {
		logLevel = utils.LogLevelDebug
	}
	logger := utils.NewLogger(nil).WithLevel(logLevel)
	// Ctrl+C stops it, and once it has returned the signals are the
	// process's again.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return daemon.RunWithVars(ctx, dir, cfg, logger, runVars)
}

// cmdRecord handles the `record` subcommand.
func cmdRecord(args []string) error {
	fs := flag.NewFlagSet("record", flag.ExitOnError)
	output := fs.String("output", "tests/recorded_mission.hunt", "output file path")
	headless := fs.Bool("headless", false, "run browser in headless mode")
	browserType := fs.String("browser", "", "browser engine: chromium (CDP) or firefox (WebDriver BiDi)")
	positionals, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	outputPassed := false
	fs.Visit(func(f *flag.Flag) { outputPassed = outputPassed || f.Name == "output" })
	url, out, err := recordArgs(positionals, *output, outputPassed)
	if err != nil {
		fs.Usage()
		return err
	}
	// Ctrl+C stops the recording and closes the browser and its profile,
	// rather than killing the engine with them still there.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return record.Run(ctx, url, out, *headless, *browserType)
}

// recordArgs reads `manul record <URL> [output_file]`: the contract's second
// argument is the file, as --output is. It was ignored, and the recording went
// to tests/recorded_mission.hunt whatever was named.
func recordArgs(positionals []string, output string, outputPassed bool) (url, out string, err error) {
	switch {
	case len(positionals) == 0 || positionals[0] == "":
		return "", "", fmt.Errorf("URL is required")
	case len(positionals) > 2:
		return "", "", fmt.Errorf("record takes a URL and an output file, got %d arguments", len(positionals))
	case len(positionals) == 2 && outputPassed && positionals[1] != output:
		return "", "", fmt.Errorf("two output files: %q and --output %q", positionals[1], output)
	case len(positionals) == 2:
		return positionals[0], positionals[1], nil
	}
	return positionals[0], output, nil
}

// cmdScan handles the `scan` subcommand.
func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	output := fs.String("output", "draft.hunt", "output file for the draft (ignored in -json mode)")
	headless := fs.Bool("headless", false, "run browser in headless mode (ignored when --cdp is set)")
	full := fs.Bool("full", false, "full-page scan: group elements by semantic region (form, nav, main, shadow…)")
	browserType := fs.String("browser", "", "browser engine: chromium (CDP) or firefox (WebDriver BiDi)")
	cdpEndpoint := fs.String("cdp", "", "scan an already-loaded page via this CDP endpoint instead of launching Chrome (URL arg becomes optional)")
	jsonOut := fs.Bool("json", false, "emit the grouped scan result as JSON on stdout instead of writing a .hunt draft")
	positionals, perr := parseInterleaved(fs, args)
	if perr != nil {
		return perr
	}

	// Ctrl+C closes the browser the scan launched, as for record: it is in a
	// process group of its own, and was left running.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// CDP path: probe an existing Chrome's current page. Used by external
	// drivers (e.g. OS-Manul) that own the browser lifecycle. URL arg is
	// optional because we don't navigate — we read whatever's loaded.
	if *cdpEndpoint != "" {
		if !*full {
			return fmt.Errorf("scan --cdp currently only supports --full mode")
		}
		groups, err := scan.ScanPageFullCDP(ctx, *cdpEndpoint)
		if err != nil {
			return err
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(compactScanGroups(groups))
		}
		// CDP + non-JSON: still write the .hunt draft so the human-driven
		// flow stays useful. URL isn't known at the CLI level, fall back
		// to a placeholder.
		huntText := scan.BuildHuntFull("about:current", groups)
		absOut, _ := filepath.Abs(*output)
		_ = os.MkdirAll(filepath.Dir(absOut), 0755)
		if err := os.WriteFile(absOut, []byte(huntText), 0644); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		fmt.Fprintf(os.Stderr, "✅ Draft saved → %s\n", absOut)
		return nil
	}

	var url string
	if len(positionals) > 0 {
		url = positionals[0]
	}
	if url == "" {
		fs.Usage()
		return fmt.Errorf("URL is required (or pass --cdp to scan an already-open page)")
	}

	if *jsonOut {
		// JSON over the launch-Chrome path: do the scan, emit JSON, skip
		// the .hunt write. Keeps stdout clean for downstream consumers.
		if !*full {
			return fmt.Errorf("scan -json currently only supports --full mode")
		}
		groups, err := scan.ScanPageFull(ctx, url, *headless, *browserType)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(compactScanGroups(groups))
	}

	if *full {
		return scan.RunFull(ctx, url, *output, *headless, *browserType)
	}
	return scan.Run(ctx, url, *output, *headless, *browserType)
}

// cmdPages handles the `pages` subcommand.
func cmdPages(args []string) error {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "Usage:\n  manul pages list\n  manul pages migrate <legacy-pages.json>\n")
		return fmt.Errorf("subcommand required")
	}
	switch args[0] {
	case "list":
		listPages(os.Stdout, pages.NewRegistry(""))
	case "migrate":
		if len(args) < 2 {
			fmt.Fprintf(os.Stderr, "Usage: manul pages migrate <legacy-pages.json>\n")
			return fmt.Errorf("legacy pages.json path required")
		}
		outDir := "pages"
		if err := pages.MigrateLegacyJSON(args[1], outDir); err != nil {
			return err
		}
		fmt.Printf("Migrated %s → %s/\n", args[1], outDir)
	default:
		fmt.Fprintf(os.Stderr, "unknown pages subcommand: %q\n\n", args[0])
		fmt.Fprintf(os.Stderr, "Usage:\n  manul pages list\n  manul pages migrate <legacy-pages.json>\n")
		return fmt.Errorf("unknown pages subcommand")
	}
	return nil
}

// cmdControls handles the `controls` subcommand.
func cmdControls(args []string) error {
	// list is the default, as the CLI contract says; with no subcommand this
	// failed with "subcommand required".
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		return listControls(os.Stdout, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown controls subcommand: %q\n\n", args[0])
		fmt.Fprintf(os.Stderr, "Usage:\n  manul controls list [--hooks <file>]\n")
		return fmt.Errorf("unknown controls subcommand")
	}
}

// listControls writes the custom controls registered in this process, and
// with --hooks those a hook script registers. This binary registers none of
// its own — they come from a hook script or a program that embeds the engine
// — so without --hooks the list was always empty, and said nothing of why.
func listControls(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("controls list", flag.ContinueOnError)
	script := fs.String("hooks", "", "hook script whose controls to list (manul_hooks.py, manul_hooks.mjs, or an executable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("controls list: unexpected argument %q", fs.Arg(0))
	}
	if *script != "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		host, err := hooks.Start(context.Background(), *script, serve.Options{EngineVersion: version, Config: cfg})
		if err != nil {
			return fmt.Errorf("--hooks: %w", err)
		}
		defer func() { _ = host.Close() }()
	}
	list := runtime.ListCustomControls()
	if len(list) == 0 {
		if *script != "" {
			fmt.Fprintf(w, "%s registers no custom controls.\n", *script)
		} else {
			fmt.Fprintln(w, "No custom controls registered. This binary has none of its own: pass the hook script that registers them with --hooks.")
		}
		return nil
	}
	fmt.Fprintf(w, "Registered custom controls (%d):\n", len(list))
	for _, entry := range list {
		fmt.Fprintf(w, "  %-30s → %s\n", entry.Page, entry.Target)
	}
	return nil
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `Manul — deterministic DSL-first browser automation

Usage:
  manul <target>... [flags]            Run .hunt files in each target (file or directory)
  manul - [flags]                      Read a single hunt script from stdin
  manul run <target> [flags]           Explicit run subcommand
  manul run-step '<command>' [flags]   Execute a single DSL command (--compact for agent StepOutcome)
  manul read '<target>' [flags]        Read one value off an open page (zero-scan; --selector for region text)
  manul read-text ['<css>'] [flags]    The visible text of an open page, or of one CSS region (MCP: read_text)
  manul map [flags]                    Compact landmark-grouped JSON map of the open page (for LLM agents)
  manul schema [--json]                Emit the DSL grammar + agent JSON shapes as an LLM contract
  manul scan <URL> [flags]             Scan a URL and generate a draft .hunt file (--full for grouped scan)
  manul record <URL> [flags]           Record interactions and generate a .hunt file
  manul daemon <directory> [flags]     Run scheduled .hunt files continuously
  manul pages list                     List every site → pattern → label mapping under pages/
  manul pages migrate <file>           Split a legacy pages.json into pages/<site>.json fragments
  manul controls list [--hooks <file>] List the custom controls a hook script registers

Core Flags:
  --browser ENGINE    Browser engine: chromium (CDP, default) or firefox (WebDriver BiDi)
  --cdp URL           Connect to a running browser (skip auto-launch): http://host:port
                      for CDP, ws://host:port/session for WebDriver BiDi
  --target SELECTOR   Tab to use in that browser: url=TEXT takes the most recently
                      active one whose URL contains TEXT
  --user-data-dir DIR Browser profile directory (default: unique temp dir per run)
  --headless          Run the browser in headless mode
  --isolate=false     Share one tab, its cookies and storage across the run's hunts
                      (default: each run of a hunt gets a browser context of its own)
  --verbose           Enable verbose debug logging
  --json              Output structured JSON result to stdout
  --jsonl             Stream each step as a JSON line, then the result, to stdout
  --timeout DURATION  How long a step waits for its target, and a VERIFY for what it
                      checks (default: 5s). WAIT FOR waits 15s, longer when this is
                      longer, and only this long when it is under 5s
  --tags TAGS         Filter hunt files by tags (comma-separated)
  --var NAME=VALUE    Set {NAME} for every hunt, over its @var (repeatable;
                      MANUL_VAR_NAME in the environment does the same)
  --retries N         Retry failed hunt files up to N times (pass on retry = flaky)
  --screenshot MODE   Save a page screenshot under screenshots/ per step:
                      on-fail (default), always, none
  --html-report       Generate HTML report after the run (default: off)
  --explain           Show targeting candidates (explain mode)
  --executable-path   Absolute path to a custom browser or Electron app executable
  --channel           Browser channel to launch (chrome, chrome-beta, chromium, msedge,
                      firefox, firefox-esr, firefox-dev, firefox-nightly)
  --locale TAG        Language the browser uses and asks pages for (default: en-US)
  --hooks FILE        Hook script (.py, .js or an executable) with custom controls,
                      CALL HOST handlers and suite hooks
  --debug             Pause before each step
  --version           Show the engine version and exit

Daemon Flags:
  --headless          Run browser in headless mode
  --browser ENGINE    Browser engine: chromium (default) or firefox
  --screenshot MODE   Screenshot mode for scheduled runs: on-fail, always, none
  --html-report       Generate HTML report after each scheduled run

Compatibility Flags:
  --workers N         Parallel workers (default: 1)
  --break-lines L     Pause at specified line numbers (debugging)
  --disable-cache     Probe the page afresh for every command, reusing no snapshot

Examples:
  manul examples/saucedemo.hunt
  manul examples/saucedemo.hunt --headless
  manul examples/saucedemo.hunt --browser firefox
  manul examples/
  manul .
  manul --workers 4 tests/
  manul --tags smoke tests/
  manul tests/ --var site=https://staging.example.com
  manul run-step "Click the 'Login' button" --cdp http://127.0.0.1:9222
  manul run-step "Click 'Checkout'" --compact --cdp http://127.0.0.1:9222
  manul read "Order total" --cdp http://127.0.0.1:9222
  manul read --selector "#answer" --max-chars 2000 --cdp http://127.0.0.1:9222
  manul map --cdp http://127.0.0.1:9222
  manul schema
`)
}
