// Command manul-mcp serves Manul to MCP clients — Claude Desktop, Claude Code
// and anything else that speaks the Model Context Protocol — over stdio.
//
// It carries no engine. Each browser session is a `manul serve --stdio`
// child process, spoken to over the session protocol as the Python and Node
// bindings speak to it, so an organisation can allow the engine and block the
// MCP server, or the other way round: they are two programs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"syscall"

	"github.com/alexbeatnik/manul-browser/core/pkg/mcp"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// version is the release manul-mcp ships in, which is the engine's: the
// release workflow checks that it matches cmd/manul's.
const version = "0.1.9"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "manul-mcp: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("manul-mcp", flag.ContinueOnError)
	enginePath := fs.String("engine", "", "path of the manul binary (default: $MANUL_BINARY, then manul beside manul-mcp, then manul on PATH)")
	browserName := fs.String("browser", "", "browser engine to launch: chromium (CDP, default) or firefox (WebDriver BiDi)")
	headless := fs.Bool("headless", false, "run a launched browser without a window")
	cdpEndpoint := fs.String("cdp", "", "drive an already-running browser at this endpoint instead of launching one; implies --attach")
	attach := fs.Bool("attach", false, "drive an already-running browser (at --cdp, or the configured endpoint)")
	channel := fs.String("channel", "", "browser channel to launch (chrome, chrome-beta, chromium, msedge, firefox, firefox-esr, …)")
	executablePath := fs.String("executable-path", "", "absolute path of the browser to launch")
	userDataDir := fs.String("user-data-dir", "", "browser profile directory, kept between sessions (default: a fresh temp profile each time)")
	locale := fs.String("locale", "", "language the browser uses and asks pages for, e.g. en-US or uk-UA (default en-US)")
	verbose := fs.Bool("verbose", false, "verbose logging on stderr, the engine's included")
	showVersion := fs.Bool("version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: manul-mcp [flags]\n\n"+
			"  Serves Manul to MCP clients (Claude Desktop, Claude Code, …) over stdio.\n"+
			"  Each browser session is a `manul serve --stdio` it starts with the first tool\n"+
			"  call; the browser closes when the client goes away.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (manul-mcp takes flags only; see --help)", fs.Arg(0))
	}
	if *showVersion {
		fmt.Println("manul-mcp " + version)
		return nil
	}

	open := mcp.OpenArgs{
		Browser:        *browserName,
		CDP:            *cdpEndpoint,
		ExecutablePath: *executablePath,
		Channel:        *channel,
		UserDataDir:    *userDataDir,
		Locale:         *locale,
	}
	if *cdpEndpoint != "" || *attach {
		open.Mode = "attach"
	}
	// Sent when passed, either way: --headless=false turns off a configured
	// headless, as under manul run.
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "headless" {
			h := *headless
			open.Headless = &h
		}
	})

	level := utils.LogLevelInfo
	if *verbose {
		level = utils.LogLevelDebug
	}
	logger := utils.NewLoggerTo(os.Stderr, nil).WithLevel(level)

	// A missing engine is told at the first tool call that needs a browser,
	// where the client shows it; suite_guide works without one.
	var opener mcp.Opener
	if binary, err := findEngine(*enginePath); err != nil {
		logger.Warn("manul-mcp: %v", err)
		opener = func(context.Context) (mcp.Backend, error) { return nil, err }
	} else {
		logger.Info("manul-mcp %s: engine %s", version, binary)
		opener = mcp.EngineOpener(mcp.EngineOptions{Binary: binary, Verbose: *verbose, Open: open, Stderr: os.Stderr})
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return mcp.Serve(ctx, os.Stdin, os.Stdout, mcp.Options{Version: version, Open: opener, Logger: logger})
}

// findEngine finds the manul binary: the --engine flag, then MANUL_BINARY,
// then manul beside this executable, where a release archive puts it, then
// manul on PATH — the order the bindings search in. A candidate that is not
// there is passed over, and the error names every place that was looked in.
func findEngine(explicit string) (string, error) {
	name := "manul"
	if goruntime.GOOS == "windows" {
		name += ".exe"
	}
	var searched []string
	try := func(path string) bool {
		if path == "" {
			return false
		}
		searched = append(searched, path)
		info, err := os.Stat(path)
		return err == nil && !info.IsDir()
	}
	if try(explicit) {
		return explicit, nil
	}
	if env := os.Getenv("MANUL_BINARY"); try(env) {
		return env, nil
	}
	if self, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(self); err == nil {
			self = resolved
		}
		if sibling := filepath.Join(filepath.Dir(self), name); try(sibling) {
			return sibling, nil
		}
	}
	if path, err := exec.LookPath("manul"); err == nil {
		return path, nil
	}
	searched = append(searched, "manul on PATH")
	return "", fmt.Errorf("the manul engine was not found (looked at: %s); install manul, or give its path with --engine or MANUL_BINARY",
		strings.Join(searched, ", "))
}
